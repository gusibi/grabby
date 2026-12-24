package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"go-server/internal/domain/curation"
	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
)

type auditCandidate struct {
	itemID        int64
	sourceID      string
	sourceName    string
	sourceType    string
	sourceCat     string
	title         string
	url           string
	summary       string
	category      string
	publishedAt   *time.Time
	fetchedAt     *time.Time
	readStatus    int
	starred       int
	qualityScore  int
	aiCategory    string
	hasItemRow    bool
	fetchStatus   string
	fetchReason   string
	fromLatestRun bool
}

// WorkspaceSelectionAudit inspects items from the latest fetch run of each
// bound source plus recent stored items from those sources, and explains why
// each item was selected into or excluded from the workspace's candidate pool.
func (d *Database) WorkspaceSelectionAudit(id int64, now time.Time) (curation.SelectionAudit, error) {
	audit := curation.SelectionAudit{
		WorkspaceID:  id,
		GeneratedAt:  now,
		ReasonCounts: []curation.SelectionReasonCount{},
		Items:        []curation.SelectionAuditItem{},
	}

	var feed, rawBrief string
	if err := d.rdb.QueryRow("SELECT feed,brief FROM workspaces WHERE id=? AND archived=0", id).Scan(&feed, &rawBrief); err != nil {
		return audit, err
	}
	var brief curation.Brief
	if err := json.Unmarshal([]byte(rawBrief), &brief); err != nil {
		return audit, err
	}
	var feedFilter curation.CustomFeedFilter
	if feed != "" {
		var raw string
		if err := d.rdb.QueryRow("SELECT filter_json FROM custom_feeds WHERE id=?", feed).Scan(&raw); err == nil {
			_ = json.Unmarshal([]byte(raw), &feedFilter)
		}
	}

	audit.Hours = brief.Hours
	audit.Include = strings.TrimSpace(brief.Include)
	audit.Exclude = strings.TrimSpace(brief.Exclude)
	audit.FeedID = feed

	included, _, err := d.WorkspaceSources(id)
	if err != nil {
		return audit, err
	}
	audit.BoundSources = len(included)
	if len(included) == 0 {
		return audit, nil
	}

	sourceInfo := make(map[string]curation.WorkspaceSourceStatus, len(included))
	sourceIDs := make([]string, 0, len(included))
	for _, s := range included {
		sourceInfo[s.ID] = s
		sourceIDs = append(sourceIDs, s.ID)
	}

	selectedItems, _, err := d.WorkspaceMaterialsWithMore(id)
	if err != nil {
		return audit, err
	}
	selectedIDs := make(map[int64]bool, len(selectedItems))
	for _, it := range selectedItems {
		selectedIDs[it.ID] = true
	}
	states, _ := d.WorkspaceStates(id)
	overrides, _ := d.WorkspaceItemOverrides(id)

	candidates := make([]*auditCandidate, 0, 128)
	byItemID := map[int64]*auditCandidate{}
	byURL := map[string]*auditCandidate{}

	// 1. Collect items from the latest fetch run of each bound source so the user
	// can see every item that was just updated, skipped, failed, or stored.
	encodedSources, _ := json.Marshal(sourceIDs)
	logRows, err := d.rdb.Query(`
		SELECT fl.source_id, MAX(fl.id)
		FROM fetch_logs fl
		WHERE fl.source_id IN (SELECT value FROM json_each(?))
		GROUP BY fl.source_id
	`, string(encodedSources))
	var latestLogIDs []int64
	if err == nil {
		for logRows.Next() {
			var sid string
			var lid int64
			if logRows.Scan(&sid, &lid) == nil && lid > 0 {
				latestLogIDs = append(latestLogIDs, lid)
			}
		}
		logRows.Close()
	}

	if len(latestLogIDs) > 0 {
		encodedLogs, _ := json.Marshal(latestLogIDs)
		rows, qerr := d.rdb.Query(`
			SELECT fli.source_id, COALESCE(fli.item_id, 0), COALESCE(fli.title, ''), COALESCE(fli.url, ''),
			       COALESCE(fli.category, ''), COALESCE(fli.status, ''), COALESCE(fli.reason, '')
			FROM fetch_log_items fli
			WHERE fli.log_id IN (SELECT value FROM json_each(?))
			ORDER BY fli.id DESC
			LIMIT 200
		`, string(encodedLogs))
		if qerr == nil {
			for rows.Next() {
				var fli source.FetchLogItem
				if rows.Scan(&fli.SourceID, &fli.ItemID, &fli.Title, &fli.URL, &fli.Category, &fli.Status, &fli.Reason) != nil {
					continue
				}
				if fli.ItemID > 0 && byItemID[fli.ItemID] != nil {
					continue
				}
				if fli.URL != "" && byURL[fli.URL] != nil {
					continue
				}
				st := sourceInfo[fli.SourceID]
				cand := &auditCandidate{
					itemID:        fli.ItemID,
					sourceID:      fli.SourceID,
					sourceName:    st.Name,
					sourceType:    st.Type,
					sourceCat:     st.Category,
					title:         fli.Title,
					url:           fli.URL,
					category:      fli.Category,
					fetchStatus:   fli.Status,
					fetchReason:   fli.Reason,
					fromLatestRun: true,
				}
				candidates = append(candidates, cand)
				if cand.itemID > 0 {
					byItemID[cand.itemID] = cand
				}
				if cand.url != "" {
					byURL[cand.url] = cand
				}
			}
			rows.Close()
		}
	}

	// 2. Hydrate candidates from scraped_items + ai_analyses (matching by item_id or url),
	// and also add recent stored items from bound sources that weren't in fetch_log_items.
	hydrateFromRow := func(cand *auditCandidate, itemID int64, sourceID, title, url, summary, category, sourceCat string, pubAt sql.NullTime, fetchedAt time.Time, readStatus, starred int, qScore sql.NullInt64, aiCat sql.NullString) {
		cand.itemID = itemID
		cand.hasItemRow = true
		if cand.sourceID == "" {
			cand.sourceID = sourceID
		}
		if st, ok := sourceInfo[cand.sourceID]; ok {
			cand.sourceName = st.Name
			cand.sourceType = st.Type
			cand.sourceCat = st.Category
		} else if cand.sourceCat == "" {
			cand.sourceCat = sourceCat
		}
		if title != "" {
			cand.title = title
		}
		if url != "" {
			cand.url = url
		}
		cand.summary = summary
		if category != "" {
			cand.category = category
		}
		if pubAt.Valid {
			t := pubAt.Time
			cand.publishedAt = &t
		}
		if !fetchedAt.IsZero() {
			t := fetchedAt
			cand.fetchedAt = &t
		}
		cand.readStatus = readStatus
		cand.starred = starred
		if qScore.Valid {
			cand.qualityScore = int(qScore.Int64)
		}
		if aiCat.Valid {
			cand.aiCategory = aiCat.String
		}
	}

	// Hydrate by item_id / url for candidates discovered in latest fetch logs.
	var lookupIDs []int64
	var lookupURLs []string
	for _, c := range candidates {
		if c.itemID > 0 {
			lookupIDs = append(lookupIDs, c.itemID)
		} else if c.url != "" {
			lookupURLs = append(lookupURLs, c.url)
		}
	}
	if len(lookupIDs) > 0 {
		encIDs, _ := json.Marshal(lookupIDs)
		rows, qerr := d.rdb.Query(`
			SELECT i.id, i.source_id, i.title, i.url, COALESCE(i.summary, ''), COALESCE(i.category, ''), COALESCE(s.category, ''),
			       i.published_at, i.fetched_at, i.read_status, i.starred, a.quality_score, a.ai_category
			FROM scraped_items i
			LEFT JOIN sources s ON i.source_id = s.id
			LEFT JOIN ai_analyses a ON i.id = a.item_id
			WHERE i.id IN (SELECT value FROM json_each(?))
		`, string(encIDs))
		if qerr == nil {
			for rows.Next() {
				var itemID int64
				var sourceID, title, url, summary, cat, srcCat string
				var pubAt sql.NullTime
				var fetchedAt time.Time
				var readStatus, starred int
				var qScore sql.NullInt64
				var aiCat sql.NullString
				if rows.Scan(&itemID, &sourceID, &title, &url, &summary, &cat, &srcCat, &pubAt, &fetchedAt, &readStatus, &starred, &qScore, &aiCat) == nil {
					if cand := byItemID[itemID]; cand != nil {
						hydrateFromRow(cand, itemID, sourceID, title, url, summary, cat, srcCat, pubAt, fetchedAt, readStatus, starred, qScore, aiCat)
						if url != "" {
							byURL[url] = cand
						}
					}
				}
			}
			rows.Close()
		}
	}
	if len(lookupURLs) > 0 {
		encURLs, _ := json.Marshal(lookupURLs)
		rows, qerr := d.rdb.Query(`
			SELECT i.id, i.source_id, i.title, i.url, COALESCE(i.summary, ''), COALESCE(i.category, ''), COALESCE(s.category, ''),
			       i.published_at, i.fetched_at, i.read_status, i.starred, a.quality_score, a.ai_category
			FROM scraped_items i
			LEFT JOIN sources s ON i.source_id = s.id
			LEFT JOIN ai_analyses a ON i.id = a.item_id
			WHERE i.url IN (SELECT value FROM json_each(?))
		`, string(encURLs))
		if qerr == nil {
			for rows.Next() {
				var itemID int64
				var sourceID, title, url, summary, cat, srcCat string
				var pubAt sql.NullTime
				var fetchedAt time.Time
				var readStatus, starred int
				var qScore sql.NullInt64
				var aiCat sql.NullString
				if rows.Scan(&itemID, &sourceID, &title, &url, &summary, &cat, &srcCat, &pubAt, &fetchedAt, &readStatus, &starred, &qScore, &aiCat) == nil {
					if cand := byURL[url]; cand != nil {
						hydrateFromRow(cand, itemID, sourceID, title, url, summary, cat, srcCat, pubAt, fetchedAt, readStatus, starred, qScore, aiCat)
						byItemID[itemID] = cand
					}
				}
			}
			rows.Close()
		}
	}

	// Also include recent stored items from bound sources so sources without
	// fetch_log_items (or older runs) still have full visibility.
	recentRows, err := d.rdb.Query(`
		SELECT i.id, i.source_id, i.title, i.url, COALESCE(i.summary, ''), COALESCE(i.category, ''), COALESCE(s.category, ''),
		       i.published_at, i.fetched_at, i.read_status, i.starred, a.quality_score, a.ai_category
		FROM scraped_items i
		LEFT JOIN sources s ON i.source_id = s.id
		LEFT JOIN ai_analyses a ON i.id = a.item_id
		WHERE i.source_id IN (SELECT value FROM json_each(?))
		ORDER BY COALESCE(i.published_at, i.fetched_at) DESC, i.id DESC
		LIMIT 120
	`, string(encodedSources))
	if err == nil {
		for recentRows.Next() {
			var itemID int64
			var sourceID, title, url, summary, cat, srcCat string
			var pubAt sql.NullTime
			var fetchedAt time.Time
			var readStatus, starred int
			var qScore sql.NullInt64
			var aiCat sql.NullString
			if recentRows.Scan(&itemID, &sourceID, &title, &url, &summary, &cat, &srcCat, &pubAt, &fetchedAt, &readStatus, &starred, &qScore, &aiCat) != nil {
				continue
			}
			if byItemID[itemID] != nil || (url != "" && byURL[url] != nil) {
				continue
			}
			cand := &auditCandidate{sourceID: sourceID}
			hydrateFromRow(cand, itemID, sourceID, title, url, summary, cat, srcCat, pubAt, fetchedAt, readStatus, starred, qScore, aiCat)
			candidates = append(candidates, cand)
			byItemID[itemID] = cand
			if url != "" {
				byURL[url] = cand
			}
		}
		recentRows.Close()
	}

	includeTerms := item.Terms(brief.Include)
	excludeTerms := item.Terms(brief.Exclude)
	reasonOrder := []string{
		"outside_time_window",
		"missing_include_keyword",
		"matched_exclude_keyword",
		"feed_filter_mismatch",
		"fetch_skipped",
		"fetch_failed",
		"fetch_pending",
		"over_candidate_limit",
		"unmatched",
		"ignored",
		"muted",
		"manual_restore",
		"selected",
	}
	reasonLabels := map[string]string{
		"outside_time_window":     "超出时间窗口",
		"missing_include_keyword": "未命中包含关键词",
		"matched_exclude_keyword": "命中排除关键词",
		"feed_filter_mismatch":    "不符合绑定频道条件",
		"fetch_skipped":           "抓取阶段跳过",
		"fetch_failed":            "抓取失败",
		"fetch_pending":           "异步采集中",
		"over_candidate_limit":    "超出候选上限",
		"unmatched":               "未满足筛选规则",
		"ignored":                 "已手动忽略",
		"muted":                   "已标记不再推荐",
		"manual_restore":          "手动恢复到候选池",
		"selected":                "已入选",
	}
	counts := map[string]int{}

	for _, c := range candidates {
		res := evaluateAuditCandidate(c, now, brief, feed, feedFilter, includeTerms, excludeTerms, selectedIDs, states, overrides, len(selectedItems))
		audit.Items = append(audit.Items, res)
		counts[res.ReasonCode]++
		switch res.Status {
		case "selected":
			audit.SelectedCount++
		case "ignored":
			audit.IgnoredCount++
		default:
			audit.ExcludedCount++
		}
	}

	// Sort: excluded first (latest run first, newest first), then ignored, then selected.
	statusRank := func(st string) int {
		switch st {
		case "excluded":
			return 0
		case "ignored":
			return 1
		default:
			return 2
		}
	}
	effTime := func(it curation.SelectionAuditItem) time.Time {
		if it.PublishedAt != nil && !it.PublishedAt.IsZero() {
			return *it.PublishedAt
		}
		if it.FetchedAt != nil && !it.FetchedAt.IsZero() {
			return *it.FetchedAt
		}
		return time.Time{}
	}
	sort.SliceStable(audit.Items, func(i, j int) bool {
		a, b := audit.Items[i], audit.Items[j]
		if statusRank(a.Status) != statusRank(b.Status) {
			return statusRank(a.Status) < statusRank(b.Status)
		}
		if a.FromLatestRun != b.FromLatestRun {
			return a.FromLatestRun
		}
		ta, tb := effTime(a), effTime(b)
		if !ta.Equal(tb) {
			return ta.After(tb)
		}
		return a.ItemID > b.ItemID
	})

	audit.TotalChecked = len(audit.Items)
	for _, code := range reasonOrder {
		if n := counts[code]; n > 0 {
			audit.ReasonCounts = append(audit.ReasonCounts, curation.SelectionReasonCount{
				Code:  code,
				Label: reasonLabels[code],
				Count: n,
			})
		}
	}
	return audit, nil
}

func evaluateAuditCandidate(
	c *auditCandidate,
	now time.Time,
	brief curation.Brief,
	feedID string,
	feedFilter curation.CustomFeedFilter,
	includeTerms, excludeTerms []string,
	selectedIDs map[int64]bool,
	states map[int64]string,
	overrides map[int64]string,
	selectedTotal int,
) curation.SelectionAuditItem {
	out := curation.SelectionAuditItem{
		ItemID:        c.itemID,
		SourceID:      c.sourceID,
		SourceName:    c.sourceName,
		SourceType:    c.sourceType,
		Title:         c.title,
		URL:           c.url,
		Category:      c.category,
		PublishedAt:   c.publishedAt,
		FetchedAt:     c.fetchedAt,
		FetchStatus:   c.fetchStatus,
		FromLatestRun: c.fromLatestRun,
		Override:      overrides[c.itemID],
	}
	if out.SourceName == "" {
		out.SourceName = c.sourceID
	}
	if out.Title == "" {
		out.Title = out.URL
	}

	switch overrides[c.itemID] {
	case "mute":
		out.Status = "excluded"
		out.ReasonCode = "muted"
		out.Reason = "已标记为不再推荐（静音），后续抓取也不会进入候选池，可随时取消"
		return out
	case "include":
		out.Status = "selected"
		out.ReasonCode = "manual_restore"
		out.Reason = "你已手动恢复到候选池，后续刷新会继续保留"
		return out
	}

	if c.itemID > 0 && selectedIDs[c.itemID] {
		if states[c.itemID] == "ignored" {
			out.Status = "ignored"
			out.ReasonCode = "ignored"
			out.Reason = "已在工作台中手动标记为忽略，默认不显示在今日推荐中"
			return out
		}
		out.Status = "selected"
		out.ReasonCode = "selected"
		out.Reason = "已入选当前工作台素材池"
		return out
	}

	out.Status = "excluded"

	// 1. Fetch-level exclusion when not stored in scraped_items.
	if !c.hasItemRow {
		switch c.fetchStatus {
		case "failed":
			out.ReasonCode = "fetch_failed"
			if c.fetchReason != "" {
				out.Reason = "抓取失败：" + c.fetchReason
			} else {
				out.Reason = "抓取失败，未能入库"
			}
			return out
		case "pending":
			out.ReasonCode = "fetch_pending"
			out.Reason = "仍在异步采集中，尚未入库"
			return out
		case "skipped", "no_public_text":
			out.ReasonCode = "fetch_skipped"
			if c.fetchReason != "" {
				out.Reason = "抓取阶段跳过：" + c.fetchReason
			} else {
				out.Reason = "抓取阶段跳过，未入库"
			}
			return out
		}
	}

	var primaryCode string
	var reasons []string
	addReason := func(code, msg string) {
		if primaryCode == "" {
			primaryCode = code
		}
		reasons = append(reasons, msg)
	}

	// 2. Time window check (mirrors editorialScope: COALESCE(published_at, fetched_at) >= now - Hours).
	if brief.Hours > 0 {
		var eff time.Time
		timeLabel := "入库时间"
		if c.publishedAt != nil && !c.publishedAt.IsZero() {
			eff = *c.publishedAt
			timeLabel = "发布时间"
		} else if c.fetchedAt != nil && !c.fetchedAt.IsZero() {
			eff = *c.fetchedAt
		}
		cutoff := now.Add(-time.Duration(brief.Hours) * time.Hour)
		if !eff.IsZero() && eff.Before(cutoff) {
			ts := eff.Local().Format("2006-01-02 15:04")
			if c.fetchStatus == "updated" || c.fetchStatus == "kept_existing" {
				addReason("outside_time_window", fmt.Sprintf("本次仅更新了已有条目的数据，但原%s为 %s，超出当前 %d 小时时间窗口", timeLabel, ts, brief.Hours))
			} else {
				addReason("outside_time_window", fmt.Sprintf("%s为 %s，超出当前 %d 小时时间窗口", timeLabel, ts, brief.Hours))
			}
		}
	}

	// 3. Include / Exclude keyword checks (mirrors editorialScope title + summary match).
	haystack := strings.ToLower(c.title + " " + c.summary)
	if len(includeTerms) > 0 {
		matched := false
		for _, term := range includeTerms {
			if strings.Contains(haystack, strings.ToLower(term)) {
				matched = true
				break
			}
		}
		if !matched {
			preview := strings.Join(includeTerms[:min(5, len(includeTerms))], "、")
			if len(includeTerms) > 5 {
				preview += " 等"
			}
			addReason("missing_include_keyword", fmt.Sprintf("标题与摘要未包含任一包含关键词（%s）", preview))
		}
	}
	if len(excludeTerms) > 0 {
		for _, term := range excludeTerms {
			if strings.Contains(haystack, strings.ToLower(term)) {
				addReason("matched_exclude_keyword", fmt.Sprintf("命中排除关键词「%s」", term))
				break
			}
		}
	}

	// 4. Custom feed filter checks when workspace binds a custom feed.
	if feedID != "" {
		if feedFilter.OnlyToday && c.fetchedAt != nil && !c.fetchedAt.IsZero() {
			todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
			if c.fetchedAt.In(now.Location()).Before(todayStart) {
				addReason("feed_filter_mismatch", fmt.Sprintf("绑定频道仅限今日入库，该条目入库于 %s", c.fetchedAt.Local().Format("2006-01-02 15:04")))
			}
		}
		switch feedFilter.Mode {
		case "unread":
			if c.readStatus != 0 {
				addReason("feed_filter_mismatch", "绑定频道仅限未读内容，该条目已读")
			}
		case "read_later":
			if c.readStatus != 2 {
				addReason("feed_filter_mismatch", "绑定频道仅限稍后读内容")
			}
		case "starred":
			if c.starred != 1 {
				addReason("feed_filter_mismatch", "绑定频道仅限已收藏内容")
			}
		case "quality":
			scoreMin := feedFilter.ScoreMin
			if scoreMin <= 0 {
				scoreMin = 7
			}
			if c.qualityScore < scoreMin {
				if c.qualityScore == 0 {
					addReason("feed_filter_mismatch", fmt.Sprintf("绑定频道要求 AI 评分 ≥ %d，该条目尚未评分", scoreMin))
				} else {
					addReason("feed_filter_mismatch", fmt.Sprintf("绑定频道要求 AI 评分 ≥ %d，当前评分为 %d", scoreMin, c.qualityScore))
				}
			}
			if feedFilter.AICategory != "" && !strings.EqualFold(c.aiCategory, feedFilter.AICategory) {
				addReason("feed_filter_mismatch", fmt.Sprintf("绑定频道限制 AI 分类为「%s」", feedFilter.AICategory))
			}
		}
		if feedFilter.ContentType != "" && feedFilter.ContentType != "all" && !strings.EqualFold(c.category, feedFilter.ContentType) {
			addReason("feed_filter_mismatch", fmt.Sprintf("绑定频道限制内容类型为「%s」，当前为「%s」", feedFilter.ContentType, c.category))
		}
		if feedFilter.SourceID != "" && c.sourceID != feedFilter.SourceID {
			addReason("feed_filter_mismatch", "不在绑定频道指定的数据源内")
		}
		if feedFilter.SourceCategory != "" && feedFilter.SourceCategory != "all" && c.sourceCat != feedFilter.SourceCategory {
			addReason("feed_filter_mismatch", fmt.Sprintf("不在绑定频道指定的分组「%s」内", feedFilter.SourceCategory))
		}
		if q := strings.TrimSpace(feedFilter.Query); q != "" {
			if !strings.Contains(haystack, strings.ToLower(q)) {
				addReason("feed_filter_mismatch", fmt.Sprintf("未命中绑定频道搜索词「%s」", q))
			}
		}
	}

	// 5. Candidate cap check.
	if len(reasons) == 0 && selectedTotal >= curation.DefaultWorkspaceCandidateLimit {
		addReason("over_candidate_limit", fmt.Sprintf("超出候选池上限（最多 %d 条），因时间较早未进入本批候选", curation.DefaultWorkspaceCandidateLimit))
	}

	if len(reasons) == 0 {
		addReason("unmatched", "未满足当前工作台筛选条件")
	}

	out.ReasonCode = primaryCode
	out.Reason = reasons[0]
	if len(reasons) > 1 {
		out.Reasons = reasons
	}
	return out
}
