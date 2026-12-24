package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"go-server/internal/domain/curation"
)

func (d *Database) Workspaces() ([]curation.Workspace, error) {
	rows, err := d.rdb.Query("SELECT id,name,goal,feed,archived,daily_at,brief FROM workspaces ORDER BY archived,id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []curation.Workspace{}
	for rows.Next() {
		var w curation.Workspace
		var brief string
		if err := rows.Scan(&w.ID, &w.Name, &w.Goal, &w.Feed, &w.Archived, &w.DailyAt, &brief); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(brief), &w.Brief); err != nil {
			return nil, err
		}
		list = append(list, w)
	}
	return list, rows.Err()
}

func (d *Database) SaveWorkspace(w curation.Workspace) (curation.Workspace, error) {
	raw, err := json.Marshal(w.Brief)
	if err != nil {
		return w, err
	}
	if w.ID == 0 {
		r, err := d.db.Exec("INSERT INTO workspaces(name,goal,feed,daily_at,brief) VALUES(?,?,?,?,?)", w.Name, w.Goal, w.Feed, w.DailyAt, string(raw))
		if err != nil {
			return w, err
		}
		w.ID, err = r.LastInsertId()
		return w, err
	}
	r, err := d.db.Exec("UPDATE workspaces SET name=?,goal=?,feed=?,archived=?,daily_at=?,brief=? WHERE id=?", w.Name, w.Goal, w.Feed, w.Archived, w.DailyAt, string(raw), w.ID)
	if err != nil {
		return w, err
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return w, fmt.Errorf("workspace not found")
	}
	return w, nil
}

func (d *Database) SaveWorkspaceResult(id int64, r *curation.Result) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var active int
	if err := tx.QueryRow("SELECT 1 FROM workspaces WHERE id=? AND archived=0", id).Scan(&active); err != nil {
		return err
	}
	for _, e := range r.Evidence {
		var exists int
		if err := tx.QueryRow("SELECT 1 FROM scraped_items WHERE id=? AND url=?", e.ID, e.URL).Scan(&exists); err != nil {
			return err
		}
	}
	res, err := tx.Exec("INSERT INTO workspace_results(workspace_id,payload) VALUES(?,?)", id, string(b))
	if err != nil {
		return err
	}
	r.ID, err = res.LastInsertId()
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (d *Database) WorkspaceResults(id int64) ([]curation.Result, error) {
	rows, err := d.rdb.Query("SELECT id,payload FROM workspace_results WHERE workspace_id=? ORDER BY id DESC", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []curation.Result{}
	for rows.Next() {
		var b string
		var rowID int64
		var r curation.Result
		if err := rows.Scan(&rowID, &b); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(b), &r); err != nil {
			return nil, err
		}
		r.ID = rowID
		list = append(list, r)
	}
	return list, rows.Err()
}

// WorkspaceMaterials keeps unanalysed items eligible and fetches existing
// scores in one batch. Full article text stays local until generation.
func (d *Database) WorkspaceMaterials(id int64) ([]ScrapedItemWithAI, error) {
	items, _, err := d.workspaceMaterialsWithMore(id, false)
	return items, err
}
func (d *Database) WorkspaceMaterialsWithMore(id int64) ([]ScrapedItemWithAI, bool, error) {
	return d.workspaceMaterialsWithMore(id, false)
}
func (d *Database) BenchmarkWeek(id int64) ([]ScrapedItemWithAI, error) {
	items, _, err := d.workspaceMaterialsWithMore(id, true)
	return items, err
}

// WorkspaceCreators aggregates captured authors/channels across the workspace's
// bound sources over the last 30 days, grouped by (platform, author).
func (d *Database) WorkspaceCreators(id int64) ([]curation.CreatorSummary, error) {
	var feed, rawBrief string
	if err := d.rdb.QueryRow("SELECT feed,brief FROM workspaces WHERE id=? AND archived=0", id).Scan(&feed, &rawBrief); err != nil {
		return nil, err
	}
	var brief curation.Brief
	if err := json.Unmarshal([]byte(rawBrief), &brief); err != nil {
		return nil, err
	}
	scope := curation.Brief{}
	scope.Groups = brief.Groups
	scope.SourceIDs = brief.SourceIDs
	scope.Hours = 24 * 30
	items, _, err := d.previewMaterialsLimit(feed, scope, 1000)
	if err != nil {
		return nil, err
	}
	type key struct{ platform, lower string }
	byKey := map[key]*curation.CreatorSummary{}
	for _, it := range items {
		m := curation.ReadMetrics(it.Metadata, it.URL)
		author := strings.TrimPrefix(strings.TrimSpace(m.Author), "@")
		if author == "" {
			continue
		}
		k := key{platform: m.Platform, lower: strings.ToLower(author)}
		entry := byKey[k]
		if entry == nil {
			entry = &curation.CreatorSummary{
				Author:    author,
				Platform:  m.Platform,
				Benchmark: brief.Matches(author),
			}
			byKey[k] = entry
		}
		entry.Posts++
		val, unit := m.Views, "views"
		switch m.Platform {
		case "小红书":
			if m.Saves > 0 {
				val, unit = m.Saves, "saves"
			} else if m.Likes > 0 {
				val, unit = m.Likes, "likes"
			}
		case "Reddit":
			val, unit = m.Score, "score"
		}
		if val > entry.PeakMetric {
			entry.PeakMetric = val
			entry.MetricUnit = unit
		}
		at := it.FetchedAt
		if it.PublishedAt != nil && !it.PublishedAt.IsZero() {
			at = *it.PublishedAt
		}
		if !at.IsZero() && (entry.LatestAt == nil || at.After(*entry.LatestAt)) {
			t := at
			entry.LatestAt = &t
		}
	}
	out := make([]curation.CreatorSummary, 0, len(byKey))
	for _, c := range byKey {
		out = append(out, *c)
	}
	slices.SortFunc(out, func(a, b curation.CreatorSummary) int {
		if a.Benchmark != b.Benchmark {
			if a.Benchmark {
				return -1
			}
			return 1
		}
		if a.Posts != b.Posts {
			return b.Posts - a.Posts
		}
		if a.PeakMetric != b.PeakMetric {
			return b.PeakMetric - a.PeakMetric
		}
		if a.LatestAt != nil && b.LatestAt != nil && !a.LatestAt.Equal(*b.LatestAt) {
			if a.LatestAt.After(*b.LatestAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Author), strings.ToLower(b.Author))
	})
	if len(out) > 120 {
		out = out[:120]
	}
	return out, nil
}
func (d *Database) workspaceMaterialsWithMore(id int64, weekly bool) ([]ScrapedItemWithAI, bool, error) {
	var feed, rawBrief string
	if err := d.rdb.QueryRow("SELECT feed,brief FROM workspaces WHERE id=? AND archived=0", id).Scan(&feed, &rawBrief); err != nil {
		return nil, false, err
	}
	var brief curation.Brief
	if err := json.Unmarshal([]byte(rawBrief), &brief); err != nil {
		return nil, false, err
	}
	if weekly {
		if brief.Accounts == "" {
			return nil, false, nil
		}
		brief.Authors = brief.Accounts
		brief.Hours = 168
	}
	items, hasMore, err := d.previewMaterialsLimit(feed, brief, curation.DefaultWorkspaceCandidateLimit)
	if err != nil {
		return nil, false, err
	}
	if weekly {
		return items, hasMore, nil
	}
	return d.applyWorkspaceItemOverrides(id, items, hasMore, curation.DefaultWorkspaceCandidateLimit)
}
func (d *Database) PreviewMaterials(feed string, brief curation.Brief) ([]ScrapedItemWithAI, error) {
	items, _, err := d.previewMaterialsLimit(feed, brief, curation.DefaultWorkspaceCandidateLimit)
	return items, err
}

func (d *Database) previewMaterialsLimit(feed string, brief curation.Brief, limit int) ([]ScrapedItemWithAI, bool, error) {
	var f curation.CustomFeedFilter
	if feed != "" {
		var raw string
		if err := d.rdb.QueryRow("SELECT filter_json FROM custom_feeds WHERE id=?", feed).Scan(&raw); err != nil {
			return nil, false, err
		}
		if err := json.Unmarshal([]byte(raw), &f); err != nil {
			return nil, false, err
		}
	}
	filter := ItemsFilter{Editorial: brief.EditorialFilter, SourceID: f.SourceID, SourceCategory: f.SourceCategory, ContentType: f.ContentType, Q: f.Query, Limit: limit}
	if f.OnlyToday {
		now := time.Now()
		filter.Since = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	}
	zero, one, two := 0, 1, 2
	switch f.Mode {
	case "unread":
		filter.ReadStatus = &zero
	case "read_later":
		filter.ReadStatus = &two
	case "starred":
		filter.Starred = &one
	case "quality":
		score := f.ScoreMin
		if score <= 0 {
			score = 7
		}
		list, nextCursor, err := d.GetScrapedItemsWithAI(AIItemsFilter{OmitContent: true, Editorial: brief.EditorialFilter, SourceID: f.SourceID, SourceCategory: f.SourceCategory, ContentType: f.ContentType, AICategory: f.AICategory, Since: filter.Since, ScoreMin: score, Limit: filter.Limit})
		if err != nil {
			return nil, false, err
		}
		for i := range list {
			list[i].Content = ""
			list[i].Metadata = curation.PublicMetrics(list[i].Metadata)
		}
		d.attachEventKeys(list)
		return list, nextCursor != "", nil
	}
	filter.OmitContent = true
	items, nextCursor, err := d.GetScrapedItems(filter)
	if err != nil || len(items) == 0 {
		return nil, false, err
	}
	out := make([]ScrapedItemWithAI, len(items))
	ids := make([]int64, len(items))
	index := map[int64]int{}
	for i, it := range items {
		ids[i] = it.ID
		index[it.ID] = i
		it.Content = ""
		it.Metadata = curation.PublicMetrics(it.Metadata)
		out[i].ScrapedItem = it
	}
	encoded, _ := json.Marshal(ids)
	rows, err := d.rdb.Query(`SELECT item_id,COALESCE(quality_score,0),COALESCE(relevance_score,0),COALESCE(rule_flags,''),COALESCE(ai_summary,'')
 FROM ai_analyses WHERE item_id IN (SELECT value FROM json_each(?))`, string(encoded))
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var itemID int64
		var a ScrapedItemWithAI
		if err := rows.Scan(&itemID, &a.QualityScore, &a.RelevanceScore, &a.RuleFlags, &a.AISummary); err != nil {
			return nil, false, err
		}
		i := index[itemID]
		a.ScrapedItem = out[i].ScrapedItem
		out[i] = a
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	d.attachEventKeys(out)
	return out, nextCursor != "", nil
}

func (d *Database) attachEventKeys(items []ScrapedItemWithAI) {
	if len(items) == 0 {
		return
	}
	ids := make([]int64, len(items))
	index := make(map[int64]int, len(items))
	for i, it := range items {
		ids[i] = it.ID
		index[it.ID] = i
	}
	encoded, _ := json.Marshal(ids)
	rows, err := d.rdb.Query(`SELECT item_id, event_key, COALESCE(parent_key,'') FROM item_topic_keys WHERE item_id IN (SELECT value FROM json_each(?))`, string(encoded))
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var key, parent string
		if rows.Scan(&id, &key, &parent) == nil {
			if idx, ok := index[id]; ok {
				items[idx].EventKey = key
				items[idx].ParentKey = parent
			}
		}
	}
}

// SaveTopicKeys persists both the exact clustering key and its display-only
// parent roll-up. The legacy string map helper stays for callers that only
// need an event key.
func (d *Database) SaveTopicKeys(keys map[int64]curation.TopicKey) error {
	if len(keys) == 0 {
		return nil
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	stmt, err := tx.Prepare(`INSERT INTO item_topic_keys(item_id, event_key, parent_key, updated_at) VALUES(?,?,?,?)
		ON CONFLICT(item_id) DO UPDATE SET event_key=excluded.event_key, parent_key=excluded.parent_key, updated_at=excluded.updated_at`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for id, topic := range keys {
		key := strings.TrimSpace(strings.ToLower(topic.Key))
		if id <= 0 || key == "" {
			continue
		}
		parent := strings.TrimSpace(strings.ToLower(topic.ParentKey))
		if _, err := stmt.Exec(id, key, parent, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (d *Database) SaveItemTopicKeys(keys map[int64]string) error {
	topicKeys := make(map[int64]curation.TopicKey, len(keys))
	for id, key := range keys {
		topicKeys[id] = curation.TopicKey{Key: key}
	}
	return d.SaveTopicKeys(topicKeys)
}

// WorkspaceSources inspects all configured sources and classifies which ones
// feed this workspace vs. active sources that are currently excluded (e.g. a
// newly created Monid source in a different category).
func (d *Database) WorkspaceSources(id int64) ([]curation.WorkspaceSourceStatus, []curation.WorkspaceSourceStatus, error) {
	var feed, rawBrief string
	if err := d.rdb.QueryRow("SELECT feed,brief FROM workspaces WHERE id=? AND archived=0", id).Scan(&feed, &rawBrief); err != nil {
		return nil, nil, err
	}
	var brief curation.Brief
	if err := json.Unmarshal([]byte(rawBrief), &brief); err != nil {
		return nil, nil, err
	}
	var feedFilter curation.CustomFeedFilter
	if feed != "" {
		var raw string
		if err := d.rdb.QueryRow("SELECT filter_json FROM custom_feeds WHERE id=?", feed).Scan(&raw); err != nil {
			return nil, nil, err
		}
		if err := json.Unmarshal([]byte(raw), &feedFilter); err != nil {
			return nil, nil, err
		}
	}
	sources, err := d.GetSources()
	if err != nil {
		return nil, nil, err
	}
	recent := map[string]int{}
	rows, err := d.rdb.Query(`SELECT source_id, COUNT(*) FROM scraped_items WHERE datetime(fetched_at) >= datetime('now', '-7 days') GROUP BY source_id`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var sid string
			var cnt int
			if rows.Scan(&sid, &cnt) == nil {
				recent[sid] = cnt
			}
		}
	}
	lastSuccess := map[string]time.Time{}
	if succRows, qerr := d.rdb.Query(`SELECT source_id, CAST(MAX(finished_at) AS TEXT) FROM fetch_logs WHERE finished_at IS NOT NULL AND status NOT IN ('error','pending','running','skipped') GROUP BY source_id`); qerr == nil {
		defer succRows.Close()
		for succRows.Next() {
			var sid string
			var finished sql.NullString
			if succRows.Scan(&sid, &finished) == nil && finished.Valid && finished.String != "" {
				t, err := time.Parse(sqliteTimeLayout, finished.String)
				if err != nil {
					t, err = time.Parse(time.RFC3339Nano, finished.String)
				}
				if err == nil {
					lastSuccess[sid] = t
				}
			}
		}
	}

	var included, suggested []curation.WorkspaceSourceStatus
	for _, s := range sources {
		direct := slices.Contains(brief.SourceIDs, s.ID)
		inScope := (len(brief.Groups)+len(brief.SourceIDs) == 0 || direct || slices.Contains(brief.Groups, s.Category)) && (feedFilter.SourceID == "" || feedFilter.SourceID == s.ID) && (feedFilter.SourceCategory == "" || feedFilter.SourceCategory == s.Category)
		lastErr := ""
		if s.HealthState != "" && s.HealthState != "ok" {
			lastErr = s.HealthMessage
		} else if s.LastFetchStatus != nil && (*s.LastFetchStatus == "error" || *s.LastFetchStatus == "partial") {
			lastErr = s.HealthMessage
		}
		if lastErr == "" && s.HealthState != "" && s.HealthState != "ok" {
			if s.HealthState == "auth_expired" {
				lastErr = "login expired"
			} else {
				lastErr = "fetch error"
			}
		}
		st := curation.WorkspaceSourceStatus{
			ID:            s.ID,
			Name:          s.Name,
			Type:          s.Type,
			Category:      s.Category,
			Enabled:       s.Enabled != 0,
			Included:      inScope,
			Direct:        direct,
			RecentItems:   recent[s.ID],
			LastFetchedAt: s.LastFetchAt,
			LastError:     lastErr,
		}
		if t, ok := lastSuccess[s.ID]; ok {
			tt := t
			st.LastSuccessAt = &tt
		}
		if lastErr != "" {
			st.ErrorKind = classifyFetchError(lastErr)
		}
		if inScope {
			included = append(included, st)
		} else if st.Enabled && (st.RecentItems > 0 || s.Type == "monid") {
			suggested = append(suggested, st)
		}
	}
	return included, suggested, nil
}

func (d *Database) WorkspaceNotes(id int64) (map[int64]string, error) {
	rows, err := d.rdb.Query("SELECT item_id,body FROM workspace_notes WHERE workspace_id=?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var item int64
		var body string
		if err := rows.Scan(&item, &body); err != nil {
			return nil, err
		}
		out[item] = body
	}
	return out, rows.Err()
}
func (d *Database) SaveWorkspaceNote(id, item int64, body string) error {
	if body == "" {
		_, err := d.db.Exec("DELETE FROM workspace_notes WHERE workspace_id=? AND item_id=? AND workspace_id IN (SELECT id FROM workspaces WHERE archived=0)", id, item)
		return err
	}
	r, err := d.db.Exec(`INSERT INTO workspace_notes(workspace_id,item_id,body) SELECT id,?,? FROM workspaces WHERE id=? AND archived=0 AND EXISTS(SELECT 1 FROM scraped_items WHERE id=?) ON CONFLICT(workspace_id,item_id) DO UPDATE SET body=excluded.body`, item, body, id, item)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// classifyFetchError maps raw fetch errors to a small set of user-facing
// categories so the UI can explain what went wrong and how to recover.
func classifyFetchError(raw string) string {
	m := strings.ToLower(strings.TrimSpace(raw))
	if m == "" {
		return "unknown"
	}
	switch {
	case strings.Contains(m, "401") || strings.Contains(m, "unauthorized") || strings.Contains(m, "cookie") || strings.Contains(m, "login") || strings.Contains(m, "auth") || strings.Contains(m, "invalid token") || strings.Contains(m, "api key"):
		return "auth"
	case strings.Contains(m, "403") || strings.Contains(m, "forbidden") || strings.Contains(m, "permission") || strings.Contains(m, "access denied"):
		return "permission"
	case strings.Contains(m, "404") || strings.Contains(m, "not found") || strings.Contains(m, "410"):
		return "not_found"
	case strings.Contains(m, "429") || strings.Contains(m, "rate limit") || strings.Contains(m, "too many requests") || strings.Contains(m, "quota"):
		return "rate_limit"
	case strings.Contains(m, "timeout") || strings.Contains(m, "timed out") || strings.Contains(m, "deadline exceeded"):
		return "timeout"
	case strings.Contains(m, "no such host") || strings.Contains(m, "connection") || strings.Contains(m, "network") || strings.Contains(m, "dns") || strings.Contains(m, "refused") || strings.Contains(m, "reset by peer") || strings.Contains(m, "tls") || strings.Contains(m, "certificate"):
		return "network"
	case strings.Contains(m, "parse") || strings.Contains(m, "unmarshal") || strings.Contains(m, "invalid character") || strings.Contains(m, "xml") || strings.Contains(m, "json") || strings.Contains(m, "unexpected") || strings.Contains(m, "decode"):
		return "parse"
	case strings.Contains(m, "http error code: 5") || strings.Contains(m, "bad gateway") || strings.Contains(m, "service unavailable") || strings.Contains(m, "gateway timeout") || strings.Contains(m, "internal server error"):
		return "source_down"
	case strings.Contains(m, "http error code:"):
		return "http"
	default:
		return "unknown"
	}
}
