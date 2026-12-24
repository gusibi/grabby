package sqlite

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// --- Scraped Items ---

func encodeCursor(t time.Time, id int64) string {
	str := fmt.Sprintf("%s|%d", t.Format(time.RFC3339Nano), id)
	return base64.StdEncoding.EncodeToString([]byte(str))
}

func decodeCursor(cursorStr string) (time.Time, int64, error) {
	if cursorStr == "" {
		return time.Time{}, 0, nil
	}
	b, err := base64.StdEncoding.DecodeString(cursorStr)
	if err != nil {
		return time.Time{}, 0, err
	}
	parts := strings.SplitN(string(b), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, 0, fmt.Errorf("invalid cursor format")
	}
	id, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return time.Time{}, 0, fmt.Errorf("invalid cursor ID: %w", err)
	}
	t, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, 0, fmt.Errorf("invalid cursor time: %w", err)
	}
	return t, id, nil
}

func (d *Database) GetScrapedItems(f ItemsFilter) ([]ScrapedItem, string, error) {
	if f.Limit <= 0 {
		f.Limit = 20
	}

	contentCol := "i.content"
	if f.OmitContent {
		contentCol = "''"
	}
	query := `
		SELECT i.id, i.source_id, i.origin_source, i.title, i.url, i.summary, ` + contentCol + `, i.category, s.category, i.published_at, i.fetched_at, i.read_status, i.starred, i.tags, COALESCE(i.metadata, '{}')
		FROM scraped_items i
		JOIN sources s ON i.source_id = s.id
		WHERE COALESCE(i.muted, 0) = 0
	`
	var args []any
	if sources, scopeArgs := subscriptionSourceQuery(f.SubscriptionScope); sources != "" {
		query += " AND i.source_id IN (" + sources + ")"
		args = append(args, scopeArgs...)
	}

	if f.Category != "" && f.Category != "all" {
		query += " AND i.category = ?"
		args = append(args, f.Category)
	}

	if f.SourceCategory != "" && f.SourceCategory != "all" {
		query += " AND s.category = ?"
		args = append(args, f.SourceCategory)
	}

	if f.SourceID != "" {
		query += " AND i.source_id = ?"
		args = append(args, f.SourceID)
	}

	if f.ContentType != "" && f.ContentType != "all" {
		query, args = appendContentTypeFilter(query, args, f.ContentType)
	}

	if f.Origin != "" {
		query += " AND i.origin_source = ?"
		args = append(args, f.Origin)
	}

	if f.Q != "" {
		query += " AND (i.title LIKE ? OR i.summary LIKE ? OR i.content LIKE ?)"
		likeArg := "%" + f.Q + "%"
		args = append(args, likeArg, likeArg, likeArg)
	}

	if f.Starred != nil {
		query += " AND i.starred = ?"
		args = append(args, *f.Starred)
	}

	if f.ReadStatus != nil {
		query += " AND i.read_status = ?"
		args = append(args, *f.ReadStatus)
	}

	if f.Days > 0 {
		query += " AND datetime(COALESCE(i.published_at, i.fetched_at)) >= datetime('now', ?)"
		args = append(args, fmt.Sprintf("-%d days", f.Days))
	}

	if !f.Since.IsZero() {
		query += " AND datetime(i.fetched_at) >= datetime(?)"
		args = append(args, utcTimestamp(f.Since))
	}

	// Cursor clause
	query, args = editorialScope(query, args, f.Editorial)
	if f.Cursor != "" {
		cursorTime, cursorID, err := decodeCursor(f.Cursor)
		if err == nil {
			timeStr := utcTimestamp(cursorTime)
			query += " AND (COALESCE(i.published_at, i.fetched_at) < ? OR (COALESCE(i.published_at, i.fetched_at) = ? AND i.id < ?))"
			args = append(args, timeStr, timeStr, cursorID)
		}
	}

	// Order by COALESCE(published_at, fetched_at) DESC, id DESC
	query += " ORDER BY COALESCE(i.published_at, i.fetched_at) DESC, i.id DESC LIMIT ?"
	args = append(args, f.Limit+1) // fetch one extra to see if there is a next page

	rows, err := d.rdb.Query(query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()

	var list []ScrapedItem
	for rows.Next() {
		var item ScrapedItem
		var pubAt sql.NullTime
		err := rows.Scan(
			&item.ID, &item.SourceID, &item.OriginSource, &item.Title, &item.URL, &item.Summary, &item.Content,
			&item.Category, &item.SourceCategory, &pubAt, &item.FetchedAt, &item.ReadStatus, &item.Starred, &item.Tags, &item.Metadata,
		)
		if err != nil {
			return nil, "", err
		}
		if pubAt.Valid {
			item.PublishedAt = &pubAt.Time
		}
		list = append(list, item)
	}

	nextCursor := ""
	if len(list) > f.Limit {
		nextItem := list[f.Limit]
		sortTime := nextItem.FetchedAt
		if nextItem.PublishedAt != nil {
			sortTime = *nextItem.PublishedAt
		}
		nextCursor = encodeCursor(sortTime, nextItem.ID)
		list = list[:f.Limit]
	}

	return list, nextCursor, nil
}

func (d *Database) GetScrapedItem(id int64) (*ScrapedItem, error) {
	var item ScrapedItem
	var pubAt sql.NullTime
	err := d.rdb.QueryRow(`
		SELECT i.id, i.source_id, i.origin_source, i.title, i.url, i.summary, i.content, i.category, s.category, i.published_at, i.fetched_at, i.read_status, i.starred, i.tags, COALESCE(i.metadata, '{}')
		FROM scraped_items i
		JOIN sources s ON i.source_id = s.id
		WHERE i.id = ?
	`, id).Scan(
		&item.ID, &item.SourceID, &item.OriginSource, &item.Title, &item.URL, &item.Summary, &item.Content,
		&item.Category, &item.SourceCategory, &pubAt, &item.FetchedAt, &item.ReadStatus, &item.Starred, &item.Tags, &item.Metadata,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if pubAt.Valid {
		item.PublishedAt = &pubAt.Time
	}
	return &item, nil
}

func (d *Database) InsertScrapedItem(item ScrapedItem) (int64, error) {
	metadata := item.Metadata
	if metadata == "" {
		metadata = "{}"
	}
	res, err := d.db.Exec(`
		INSERT OR IGNORE INTO scraped_items (source_id, origin_source, title, url, summary, content, category, published_at, fetched_at, read_status, starred, tags, metadata)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, 0, 0, ?, ?)
	`, item.SourceID, item.OriginSource, item.Title, item.URL, item.Summary, item.Content, item.Category, utcTimestampArg(item.PublishedAt), item.Tags, metadata)
	if err != nil {
		return 0, err
	}
	rows, err := res.RowsAffected()
	if err == nil && rows == 0 && metadata != "{}" {
		// Merge only counters supplied by this source, retaining richer text and metadata.
		var incoming map[string]any
		if json.Unmarshal([]byte(metadata), &incoming) == nil {
			patch := map[string]any{}
			for _, k := range []string{"view_count", "share_count", "retweet_count", "quote_count", "bookmark_count", "collected_count", "score", "liked_count", "favorite_count", "like_count", "reply_count", "comment_count", "num_comments"} {
				switch v := incoming[k].(type) {
				case float64:
					patch[k] = v
				case string:
					if len(v) > 0 && len(v) < 32 {
						patch[k] = v
					}
				}
			}
			if len(patch) > 0 {
				raw, _ := json.Marshal(patch)
				_, err = d.db.Exec("UPDATE scraped_items SET metadata=json_patch(CASE WHEN json_valid(metadata) THEN metadata ELSE '{}' END,?) WHERE url=? AND source_id=?", string(raw), item.URL, item.SourceID)
			}
		}
	}
	if err != nil || rows == 0 {
		return 0, err
	}
	return res.LastInsertId()
}

// PatchItemCounters merges fresh public engagement counters onto an existing
// scraped_items row so SQLite's observe_update trigger records a new
// item_observations sample without re-triggering AI analysis or overwriting
// richer content/metadata.
func (d *Database) PatchItemCounters(itemID int64, counters map[string]any) error {
	if itemID <= 0 || len(counters) == 0 {
		return nil
	}
	patch := map[string]any{}
	for _, k := range []string{"view_count", "share_count", "retweet_count", "quote_count", "bookmark_count", "collected_count", "score", "liked_count", "favorite_count", "like_count", "reply_count", "comment_count", "num_comments"} {
		v, ok := counters[k]
		if !ok || v == nil {
			continue
		}
		switch n := v.(type) {
		case int:
			if n > 0 || (k == "score" && n != 0) {
				patch[k] = n
			}
		case int64:
			if n > 0 || (k == "score" && n != 0) {
				patch[k] = n
			}
		case float64:
			if n > 0 || (k == "score" && n != 0) {
				patch[k] = n
			}
		case string:
			s := strings.TrimSpace(n)
			if len(s) > 0 && len(s) < 32 {
				patch[k] = s
			}
		}
	}
	if len(patch) == 0 {
		return nil
	}
	raw, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	_, err = d.db.Exec(
		"UPDATE scraped_items SET metadata=json_patch(CASE WHEN json_valid(metadata) THEN metadata ELSE '{}' END,?) WHERE id=?",
		string(raw), itemID,
	)
	return err
}

// PatchItemPublishedAt stores a verified publication time without touching user
// state, and records it in metadata so later runs know the timestamp was checked.
func (d *Database) PatchItemPublishedAt(itemID int64, publishedAt time.Time) error {
	if itemID <= 0 || publishedAt.IsZero() {
		return nil
	}
	_, err := d.db.Exec(`
		UPDATE scraped_items
		SET published_at = ?,
		    metadata = json_patch(
			    CASE WHEN json_valid(metadata) THEN metadata ELSE '{}' END,
			    json_object('publish_time', ?)
		    )
		WHERE id = ?
	`, utcTimestampArg(&publishedAt), publishedAt.UnixMilli(), itemID)
	return err
}

// UpsertScrapedItem inserts a new scraped item or updates an existing item with the
// same URL when the incoming content is richer (longer). It returns (id, created, err).
func (d *Database) UpsertScrapedItem(item ScrapedItem) (int64, bool, error) {
	id, err := d.InsertScrapedItem(item)
	if err != nil {
		return 0, false, err
	}
	if id > 0 {
		return id, true, nil
	}

	var existingID int64
	var existingContent string
	err = d.rdb.QueryRow("SELECT id, COALESCE(content, '') FROM scraped_items WHERE url = ?", item.URL).Scan(&existingID, &existingContent)
	if err != nil {
		return 0, false, err
	}

	if len([]rune(strings.TrimSpace(item.Content))) > len([]rune(strings.TrimSpace(existingContent))) {
		metadata := item.Metadata
		if metadata == "" {
			metadata = "{}"
		}
		_, err = d.db.Exec(`
			UPDATE scraped_items
			SET title = CASE WHEN ? != '' THEN ? ELSE title END,
			    summary = CASE WHEN ? != '' THEN ? ELSE summary END,
			    content = ?,
			    category = CASE WHEN ? != '' THEN ? ELSE category END,
			    metadata = CASE WHEN ? != '{}' AND ? != '' THEN ? ELSE metadata END
			WHERE id = ?
		`, item.Title, item.Title, item.Summary, item.Summary, item.Content, item.Category, item.Category, metadata, metadata, metadata, existingID)
		if err != nil {
			return existingID, false, err
		}
	}
	return existingID, false, nil
}

// UpsertProviderItem applies explicit provider write semantics for plugin and
// adapter items. Unlike UpsertScrapedItem, a non-empty title/summary/content/
// category/origin in the incoming item always replaces the existing value (even
// when shorter), and metadata is merged key by key so refreshed counters and
// partial updates accumulate. Metadata keys set to null are removed; empty
// string metadata values are ignored so a partial payload cannot wipe fields.
// User state (read, starred, tags) is never touched.
//
// When allowCreate is false (action "update") a missing URL is not inserted;
// the method returns (0, false, false, nil).
func (d *Database) UpsertProviderItem(item ScrapedItem, allowCreate bool) (id int64, created bool, updated bool, err error) {
	if strings.TrimSpace(item.URL) == "" {
		return 0, false, false, fmt.Errorf("item url is required")
	}

	var existingID int64
	var existingOrigin, existingTitle, existingSummary, existingContent, existingCategory, existingMeta string
	var existingPub sql.NullTime
	query := func() error {
		return d.rdb.QueryRow(`
			SELECT id, COALESCE(origin_source, ''), title, COALESCE(summary, ''), COALESCE(content, ''),
			       COALESCE(category, ''), published_at, COALESCE(metadata, '{}')
			FROM scraped_items WHERE url = ?
		`, item.URL).Scan(&existingID, &existingOrigin, &existingTitle, &existingSummary, &existingContent,
			&existingCategory, &existingPub, &existingMeta)
	}
	err = query()
	if err == sql.ErrNoRows {
		if !allowCreate {
			return 0, false, false, nil
		}
		if strings.TrimSpace(item.Title) == "" {
			return 0, false, false, fmt.Errorf("item title is required to create %s", item.URL)
		}
		insertID, insertErr := d.InsertScrapedItem(item)
		if insertErr != nil {
			return 0, false, false, insertErr
		}
		if insertID > 0 {
			return insertID, true, false, nil
		}
		// A concurrent writer inserted the same URL first; fall through and update it.
		if err = query(); err != nil {
			return 0, false, false, err
		}
	} else if err != nil {
		return 0, false, false, err
	}

	newOrigin := existingOrigin
	if s := strings.TrimSpace(item.OriginSource); s != "" {
		newOrigin = item.OriginSource
	}
	newTitle := existingTitle
	if s := strings.TrimSpace(item.Title); s != "" {
		newTitle = item.Title
	}
	newSummary := existingSummary
	if s := strings.TrimSpace(item.Summary); s != "" {
		newSummary = item.Summary
	}
	newContent := existingContent
	if s := strings.TrimSpace(item.Content); s != "" {
		newContent = item.Content
	}
	newCategory := existingCategory
	if s := strings.TrimSpace(item.Category); s != "" {
		newCategory = item.Category
	}
	newPub := existingPub
	if item.PublishedAt != nil && !item.PublishedAt.IsZero() {
		if !existingPub.Valid || !existingPub.Time.Equal(*item.PublishedAt) {
			newPub = sql.NullTime{Time: *item.PublishedAt, Valid: true}
		}
	}
	newMeta, metaChanged := mergeItemMetadata(existingMeta, item.Metadata)
	metaChanged = metaChanged || (newMeta != existingMeta && !sameJSON(newMeta, existingMeta))

	changed := newOrigin != existingOrigin || newTitle != existingTitle ||
		newSummary != existingSummary || newContent != existingContent ||
		newCategory != existingCategory || newPub != existingPub || metaChanged
	if !changed {
		return existingID, false, false, nil
	}

	if newMeta == "" {
		newMeta = "{}"
	}
	_, err = d.db.Exec(`
		UPDATE scraped_items
		SET origin_source = ?, title = ?, summary = ?, content = ?, category = ?,
		    published_at = ?, metadata = ?
		WHERE id = ?
	`, newOrigin, newTitle, newSummary, newContent, newCategory, utcTimestampArg(timeArg(newPub)), newMeta, existingID)
	if err != nil {
		return existingID, false, false, err
	}
	return existingID, false, true, nil
}

func timeArg(v sql.NullTime) *time.Time {
	if !v.Valid {
		return nil
	}
	t := v.Time
	return &t
}

func sameJSON(a, b string) bool {
	var av, bv any
	if json.Unmarshal([]byte(a), &av) != nil || json.Unmarshal([]byte(b), &bv) != nil {
		return strings.TrimSpace(a) == strings.TrimSpace(b)
	}
	ab, _ := json.Marshal(av)
	bb, _ := json.Marshal(bv)
	return string(ab) == string(bb)
}

func mergeItemMetadata(existingRaw, incomingRaw string) (string, bool) {
	if strings.TrimSpace(incomingRaw) == "" {
		return existingRaw, false
	}
	incoming := map[string]any{}
	if err := json.Unmarshal([]byte(incomingRaw), &incoming); err != nil || len(incoming) == 0 {
		return existingRaw, false
	}
	existing := map[string]any{}
	if strings.TrimSpace(existingRaw) != "" {
		_ = json.Unmarshal([]byte(existingRaw), &existing)
	}
	if existing == nil {
		existing = map[string]any{}
	}
	before, _ := json.Marshal(existing)
	for k, v := range incoming {
		if v == nil {
			delete(existing, k)
			continue
		}
		if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
			continue
		}
		existing[k] = v
	}
	after, _ := json.Marshal(existing)
	if string(before) == string(after) {
		return existingRaw, false
	}
	return string(after), true
}

// DeleteScrapedItemByURLForSource removes an item owned by a source (URL is
// unique). Associated observations and AI analyses are removed with it, while
// fetch log rows keep their historical reports. Returns the deleted item id.
func (d *Database) DeleteScrapedItemByURLForSource(sourceID, itemURL string) (int64, bool, error) {
	itemURL = strings.TrimSpace(itemURL)
	if itemURL == "" {
		return 0, false, nil
	}
	tx, err := d.db.Begin()
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()

	var id int64
	if strings.TrimSpace(sourceID) == "" {
		err = tx.QueryRow("SELECT id FROM scraped_items WHERE url = ?", itemURL).Scan(&id)
	} else {
		err = tx.QueryRow("SELECT id FROM scraped_items WHERE url = ? AND source_id = ?", itemURL, sourceID).Scan(&id)
	}
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	if _, err = tx.Exec("DELETE FROM item_observations WHERE item_id = ?", id); err != nil {
		return 0, false, err
	}
	if _, err = tx.Exec("DELETE FROM ai_analyses WHERE item_id = ?", id); err != nil {
		return 0, false, err
	}
	if _, err = tx.Exec("DELETE FROM scraped_items WHERE id = ?", id); err != nil {
		return 0, false, err
	}
	if err = tx.Commit(); err != nil {
		return 0, false, err
	}
	return id, true, nil
}

// UpdateSourceItemMedia upgrades an existing item with audio metadata captured
// from its feed enclosure, without disturbing the fetched content or other
// metadata keys (full-text status, transcripts, ...).
func (d *Database) UpdateSourceItemMedia(sourceID, url, category, metadata string) error {
	if metadata == "" || metadata == "{}" {
		return nil
	}
	var existingRaw string
	err := d.rdb.QueryRow(
		`SELECT COALESCE(metadata, '{}') FROM scraped_items WHERE source_id = ? AND url = ? LIMIT 1`,
		sourceID, url,
	).Scan(&existingRaw)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	merged := map[string]any{}
	if existingRaw != "" {
		_ = json.Unmarshal([]byte(existingRaw), &merged)
	}
	incoming := map[string]any{}
	_ = json.Unmarshal([]byte(metadata), &incoming)
	for k, v := range incoming {
		if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
			continue
		}
		merged[k] = v
	}
	raw, err := json.Marshal(merged)
	if err != nil {
		raw = []byte(metadata)
	}
	_, err = d.db.Exec(
		`UPDATE scraped_items SET category = ?, metadata = ? WHERE source_id = ? AND url = ?`,
		category, string(raw), sourceID, url,
	)
	return err
}

// SetSourceItemsCategory rewrites the content type of every item that belongs
// to a source. A source type or default content type change must be reflected
// immediately, not only for items scraped after the change.
func (d *Database) SetSourceItemsCategory(sourceID, category string) error {
	category = strings.TrimSpace(category)
	if sourceID == "" || category == "" || category == "auto" {
		return nil
	}
	_, err := d.db.Exec(
		`UPDATE scraped_items SET category = ? WHERE source_id = ?`,
		category, sourceID,
	)
	return err
}

// UpdateScrapedItemContent backfills full extracted content and metadata for an existing item.
func (d *Database) UpdateScrapedItemContent(id int64, content string, metadata string) error {
	if metadata != "" && metadata != "{}" {
		_, err := d.db.Exec("UPDATE scraped_items SET content = ?, metadata = ? WHERE id = ?", content, metadata, id)
		return err
	}
	_, err := d.db.Exec("UPDATE scraped_items SET content = ? WHERE id = ?", content, id)
	return err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanScrapedItemWithAI(s rowScanner) (ScrapedItemWithAI, error) {
	var it ScrapedItemWithAI
	var pubAt sql.NullTime
	var aiCat, aiSub, aiSummary, aiComment, aiTags, aiModel sql.NullString
	var aiScore sql.NullInt64
	var aiProcessed sql.NullTime

	err := s.Scan(
		&it.ID, &it.SourceID, &it.OriginSource, &it.Title, &it.URL, &it.Summary, &it.Content,
		&it.Category, &it.SourceCategory, &pubAt, &it.FetchedAt, &it.ReadStatus, &it.Starred, &it.Tags, &it.Metadata,
		&aiCat, &aiSub, &aiScore, &aiSummary, &aiComment, &aiTags, &aiModel, &aiProcessed,
	)
	if err != nil {
		return it, err
	}
	if pubAt.Valid {
		it.PublishedAt = &pubAt.Time
	}
	if aiCat.Valid {
		it.AICategory = aiCat.String
	}
	if aiSub.Valid {
		it.AISubcategory = aiSub.String
	}
	if aiScore.Valid {
		it.QualityScore = int(aiScore.Int64)
	}
	if aiSummary.Valid {
		it.AISummary = aiSummary.String
	}
	if aiComment.Valid {
		it.AIComment = aiComment.String
	}
	if aiTags.Valid {
		it.AITags = aiTags.String
	}
	if aiModel.Valid {
		it.AIModelUsed = aiModel.String
	}
	if aiProcessed.Valid {
		t := aiProcessed.Time
		it.AIProcessedAt = &t
	}
	return it, nil
}

func appendContentTypeFilter(query string, args []any, contentType string) (string, []any) {
	if contentType == "" || strings.EqualFold(contentType, "all") {
		return query, args
	}
	switch strings.ToLower(contentType) {
	case "rss":
		query += " AND i.category IN ('article', 'news', 'blog') AND s.type NOT IN ('podcast', 'youtube')"
	case "podcast":
		query += " AND (i.category = 'podcast' OR s.type = 'podcast')"
	case "youtube":
		query += " AND (i.category = 'youtube' OR s.type = 'youtube')"
	case "news":
		query += " AND i.category IN ('article', 'news')"
	case "blog":
		query += " AND i.category IN ('blog', 'article')"
	default:
		query += " AND i.category = ?"
		args = append(args, strings.ToLower(contentType))
	}
	return query, args
}

// QueryUnifiedFeed queries items across all source types with optional AI analysis joined.
func (d *Database) QueryUnifiedFeed(f ItemsFilter) ([]ScrapedItemWithAI, string, error) {
	if f.Limit <= 0 {
		f.Limit = 20
	}
	if f.Limit > 100 {
		f.Limit = 100
	}

	contentCol := "i.content"
	if f.OmitContent {
		contentCol = "''"
	}
	query := `
		SELECT i.id, i.source_id, i.origin_source, i.title, i.url, i.summary, ` + contentCol + `, i.category, s.category, i.published_at, i.fetched_at, i.read_status, i.starred, i.tags, COALESCE(i.metadata, '{}'),
		       a.ai_category, a.ai_subcategory, a.quality_score, a.ai_summary, a.ai_comment, a.ai_tags, a.model_used, a.processed_at
		FROM scraped_items i
		JOIN sources s ON i.source_id = s.id
		LEFT JOIN ai_analyses a ON i.id = a.item_id
		WHERE 1=1
	`
	var args []any

	if f.ContentType != "" && f.ContentType != "all" {
		query, args = appendContentTypeFilter(query, args, f.ContentType)
	}

	if f.Category != "" && f.Category != "all" {
		query += " AND (s.category = ? OR a.ai_category = ? OR i.category = ?)"
		args = append(args, f.Category, f.Category, f.Category)
	}

	if f.SourceCategory != "" && f.SourceCategory != "all" {
		query += " AND s.category = ?"
		args = append(args, f.SourceCategory)
	}

	if f.SourceID != "" {
		query += " AND i.source_id = ?"
		args = append(args, f.SourceID)
	}

	if f.Origin != "" {
		query += " AND i.origin_source = ?"
		args = append(args, f.Origin)
	}

	if f.ScoreMin > 0 {
		query += " AND COALESCE(a.quality_score, 0) >= ?"
		args = append(args, f.ScoreMin)
	}

	if f.Days > 0 {
		query += " AND datetime(COALESCE(i.published_at, i.fetched_at)) >= datetime('now', ?)"
		args = append(args, fmt.Sprintf("-%d days", f.Days))
	}

	if f.Q != "" {
		query += " AND (i.title LIKE ? OR i.summary LIKE ? OR i.content LIKE ?)"
		likeArg := "%" + f.Q + "%"
		args = append(args, likeArg, likeArg, likeArg)
	}

	if f.Starred != nil {
		query += " AND i.starred = ?"
		args = append(args, *f.Starred)
	}

	if f.ReadStatus != nil {
		query += " AND i.read_status = ?"
		args = append(args, *f.ReadStatus)
	}

	if f.Cursor != "" {
		cursorTime, cursorID, err := decodeCursor(f.Cursor)
		if err == nil {
			timeStr := utcTimestamp(cursorTime)
			query += " AND (COALESCE(i.published_at, i.fetched_at) < ? OR (COALESCE(i.published_at, i.fetched_at) = ? AND i.id < ?))"
			args = append(args, timeStr, timeStr, cursorID)
		}
	}

	query += " ORDER BY COALESCE(i.published_at, i.fetched_at) DESC, i.id DESC LIMIT ?"
	args = append(args, f.Limit+1)

	rows, err := d.rdb.Query(query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()

	var list []ScrapedItemWithAI
	for rows.Next() {
		it, err := scanScrapedItemWithAI(rows)
		if err != nil {
			return nil, "", err
		}
		list = append(list, it)
	}

	nextCursor := ""
	if len(list) > f.Limit {
		nextItem := list[f.Limit]
		sortTime := nextItem.FetchedAt
		if nextItem.PublishedAt != nil {
			sortTime = *nextItem.PublishedAt
		}
		nextCursor = encodeCursor(sortTime, nextItem.ID)
		list = list[:f.Limit]
	}

	return list, nextCursor, nil
}

// GetScrapedItemWithAI fetches a single item along with optional AI analysis.
func (d *Database) GetScrapedItemWithAI(id int64) (*ScrapedItemWithAI, error) {
	row := d.rdb.QueryRow(`
		SELECT i.id, i.source_id, i.origin_source, i.title, i.url, i.summary, i.content, i.category, s.category, i.published_at, i.fetched_at, i.read_status, i.starred, i.tags, COALESCE(i.metadata, '{}'),
		       a.ai_category, a.ai_subcategory, a.quality_score, a.ai_summary, a.ai_comment, a.ai_tags, a.model_used, a.processed_at
		FROM scraped_items i
		JOIN sources s ON i.source_id = s.id
		LEFT JOIN ai_analyses a ON i.id = a.item_id
		WHERE i.id = ?
	`, id)
	it, err := scanScrapedItemWithAI(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &it, nil
}

func (d *Database) MarkItemRead(id int64, readStatus int) error {
	_, err := d.db.Exec("UPDATE scraped_items SET read_status = ? WHERE id = ?", readStatus, id)
	return err
}

func (d *Database) ToggleItemStarred(id int64, starred int) error {
	_, err := d.db.Exec("UPDATE scraped_items SET starred = ? WHERE id = ?", starred, id)
	return err
}

// --- Item Stats helpers ---

func (d *Database) CountItems() (int, error) {
	var count int
	err := d.rdb.QueryRow("SELECT COUNT(*) FROM scraped_items").Scan(&count)
	return count, err
}

func (d *Database) CountUnreadItems() (int, error) {
	var count int
	err := d.rdb.QueryRow("SELECT COUNT(*) FROM scraped_items WHERE read_status = 0").Scan(&count)
	return count, err
}

func (d *Database) CountReadLaterItems() (int, error) {
	var count int
	err := d.rdb.QueryRow("SELECT COUNT(*) FROM scraped_items WHERE read_status = 2 AND COALESCE(muted, 0) = 0").Scan(&count)
	return count, err
}

func (d *Database) CountStarredItems() (int, error) {
	var count int
	err := d.rdb.QueryRow("SELECT COUNT(*) FROM scraped_items WHERE starred = 1").Scan(&count)
	return count, err
}

// CountItemsSince counts the items fetched at or after t.
func (d *Database) CountItemsSince(t time.Time) (int, error) {
	var count int
	err := d.rdb.QueryRow("SELECT COUNT(*) FROM scraped_items WHERE datetime(fetched_at) >= datetime(?)", utcTimestamp(t)).Scan(&count)
	return count, err
}

func (d *Database) CountItemsByCategory() (map[string]int, error) {
	rows, err := d.rdb.Query("SELECT category, COUNT(*) FROM scraped_items GROUP BY category")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]int)
	for rows.Next() {
		var category string
		var count int
		if err := rows.Scan(&category, &count); err != nil {
			return nil, err
		}
		result[category] = count
	}
	return result, rows.Err()
}

func (d *Database) CountItemsBySourceCategory() (map[string]int, error) {
	rows, err := d.rdb.Query(`
		SELECT s.category, COUNT(*) 
		FROM scraped_items si 
		JOIN sources s ON si.source_id = s.id 
		WHERE si.read_status = 0
		GROUP BY s.category
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]int)
	for rows.Next() {
		var category string
		var count int
		if err := rows.Scan(&category, &count); err != nil {
			return nil, err
		}
		result[category] = count
	}
	return result, rows.Err()
}

func (d *Database) GetDistinctSourceCategories() ([]string, error) {
	rows, err := d.rdb.Query(`
		SELECT DISTINCT s.category 
		FROM scraped_items si 
		JOIN sources s ON si.source_id = s.id 
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var categories []string
	for rows.Next() {
		var category string
		if err := rows.Scan(&category); err != nil {
			return nil, err
		}
		categories = append(categories, category)
	}
	return categories, rows.Err()
}

func (d *Database) CountItemsBySource() ([]SourceCount, error) {
	rows, err := d.rdb.Query(`
		SELECT s.id, s.name, COUNT(i.id) AS total,
		       COALESCE(SUM(CASE WHEN i.read_status = 0 THEN 1 ELSE 0 END), 0) AS unread
		FROM sources s
		LEFT JOIN scraped_items i ON i.source_id = s.id
		GROUP BY s.id, s.name
		ORDER BY unread DESC, total DESC, s.name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var counts []SourceCount
	for rows.Next() {
		var c SourceCount
		if err := rows.Scan(&c.ID, &c.Name, &c.Total, &c.Unread); err != nil {
			return nil, err
		}
		counts = append(counts, c)
	}
	return counts, rows.Err()
}

// ItemStats is the aggregate payload for GET /open/api/stats. Collecting it
// in one repo call lets the handler use the reader pool and drops the 9
// sequential count queries to three scans.
type ItemStats struct {
	TotalCount           int
	UnreadCount          int
	ReadLaterCount       int
	StarredCount         int
	TodayCount           int
	Categories           map[string]int
	SourceCategories     []string
	SourceCategoryUnread map[string]int
	SourceCounts         []SourceCount
}

func (d *Database) GetStats(dayStart time.Time) (*ItemStats, error) {
	s := &ItemStats{Categories: map[string]int{}, SourceCategoryUnread: map[string]int{}}

	// One pass over scraped_items for the five counters.
	if err := d.rdb.QueryRow(`
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN read_status = 0 THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN read_status = 2 AND COALESCE(muted, 0) = 0 THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN starred = 1 THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN datetime(fetched_at) >= datetime(?) THEN 1 ELSE 0 END), 0)
		FROM scraped_items
	`, utcTimestamp(dayStart)).Scan(
		&s.TotalCount, &s.UnreadCount, &s.ReadLaterCount, &s.StarredCount, &s.TodayCount,
	); err != nil {
		return nil, err
	}

	rows, err := d.rdb.Query("SELECT category, COUNT(*) FROM scraped_items GROUP BY category")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var category string
		var count int
		if err := rows.Scan(&category, &count); err != nil {
			rows.Close()
			return nil, err
		}
		s.Categories[category] = count
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// One source scan yields per-source totals plus the source-category unread
	// map and distinct categories that previously took three separate queries.
	rows, err = d.rdb.Query(`
		SELECT s.id, s.name, s.category, COUNT(i.id) AS total,
		       COALESCE(SUM(CASE WHEN i.read_status = 0 THEN 1 ELSE 0 END), 0) AS unread
		FROM sources s
		LEFT JOIN scraped_items i ON i.source_id = s.id
		GROUP BY s.id, s.name, s.category
		ORDER BY unread DESC, total DESC, s.name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seenCategory := map[string]bool{}
	for rows.Next() {
		var c SourceCount
		var sourceCategory string
		if err := rows.Scan(&c.ID, &c.Name, &sourceCategory, &c.Total, &c.Unread); err != nil {
			return nil, err
		}
		s.SourceCounts = append(s.SourceCounts, c)
		if c.Unread > 0 {
			s.SourceCategoryUnread[sourceCategory] += c.Unread
		}
		if c.Total > 0 && !seenCategory[sourceCategory] {
			seenCategory[sourceCategory] = true
			s.SourceCategories = append(s.SourceCategories, sourceCategory)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return s, nil
}

func (d *Database) GetLatestScrapedItem() (int64, string, error) {
	var id int64
	var title string
	err := d.rdb.QueryRow("SELECT id, title FROM scraped_items ORDER BY id DESC LIMIT 1").Scan(&id, &title)
	return id, title, err
}

func (d *Database) GetScrapedItemByURL(url string) (int64, string, error) {
	var id int64
	var title string
	err := d.rdb.QueryRow("SELECT id, title FROM scraped_items WHERE url = ?", url).Scan(&id, &title)
	return id, title, err
}

func (d *Database) ItemExistsByURL(url string) (bool, error) {
	var exists bool
	err := d.rdb.QueryRow("SELECT EXISTS(SELECT 1 FROM scraped_items WHERE url = ?)", url).Scan(&exists)
	return exists, err
}

// GetScrapedItemFullByURL loads an item by its stored URL, including source
// category and metadata. Unlike GetScrapedItemByURL it returns the whole row.
func (d *Database) GetScrapedItemFullByURL(url string) (*ScrapedItem, error) {
	var it ScrapedItem
	var pubAt sql.NullTime
	err := d.rdb.QueryRow(`
		SELECT i.id, i.source_id, i.origin_source, i.title, i.url, i.summary, i.content, i.category,
		       COALESCE(s.category, ''), i.published_at, i.fetched_at, i.read_status, i.starred, i.tags,
		       COALESCE(i.metadata, '{}')
		FROM scraped_items i
		LEFT JOIN sources s ON i.source_id = s.id
		WHERE i.url = ?
		LIMIT 1
	`, url).Scan(
		&it.ID, &it.SourceID, &it.OriginSource, &it.Title, &it.URL, &it.Summary, &it.Content, &it.Category,
		&it.SourceCategory, &pubAt, &it.FetchedAt, &it.ReadStatus, &it.Starred, &it.Tags, &it.Metadata,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if pubAt.Valid {
		it.PublishedAt = &pubAt.Time
	}
	return &it, nil
}

// FindScrapedItemByURLPrefix finds an existing item whose URL equals prefix or
// starts with prefix + "?" (e.g. Xiaohongshu notes whose stored URL carries
// rotating xsec_token query parameters).
func (d *Database) FindScrapedItemByURLPrefix(prefix string) (*ScrapedItem, error) {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return nil, nil
	}
	var it ScrapedItem
	var pubAt sql.NullTime
	err := d.rdb.QueryRow(`
		SELECT i.id, i.source_id, i.origin_source, i.title, i.url, i.summary, i.content, i.category,
		       COALESCE(s.category, ''), i.published_at, i.fetched_at, i.read_status, i.starred, i.tags,
		       COALESCE(i.metadata, '{}')
		FROM scraped_items i
		LEFT JOIN sources s ON i.source_id = s.id
		WHERE i.url = ? OR i.url LIKE ? || '?%'
		ORDER BY i.id DESC
		LIMIT 1
	`, prefix, prefix).Scan(
		&it.ID, &it.SourceID, &it.OriginSource, &it.Title, &it.URL, &it.Summary, &it.Content, &it.Category,
		&it.SourceCategory, &pubAt, &it.FetchedAt, &it.ReadStatus, &it.Starred, &it.Tags, &it.Metadata,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if pubAt.Valid {
		it.PublishedAt = &pubAt.Time
	}
	return &it, nil
}

// UpdateScrapedItemURL updates an existing item's URL (for example to refresh
// a Xiaohongshu note's xsec_token query parameter so the link stays openable).
func (d *Database) UpdateScrapedItemURL(id int64, newURL string) error {
	newURL = strings.TrimSpace(newURL)
	if id <= 0 || newURL == "" {
		return nil
	}
	_, err := d.db.Exec(`UPDATE OR IGNORE scraped_items SET url = ? WHERE id = ?`, newURL, id)
	return err
}

// FindScrapedItemByVideoID resolves a YouTube video by identity, not just by
// URL spelling: youtu.be/ID, watch?v=ID&t=..., shorts/ID and the canonical watch
// URL all land on the same item. Older rows carried video_id in metadata, which
// keeps them reachable too.
func (d *Database) FindScrapedItemByVideoID(videoID string) (*ScrapedItem, error) {
	videoID = strings.TrimSpace(videoID)
	if videoID == "" {
		return nil, nil
	}
	canonical := "https://www.youtube.com/watch?v=" + videoID
	var id int64
	err := d.rdb.QueryRow(`
		SELECT id FROM scraped_items
		WHERE url = ? OR url = ? OR (COALESCE(metadata, '') LIKE ?)
		ORDER BY id ASC LIMIT 1
	`, canonical, "https://youtu.be/"+videoID, `%"video_id":"`+videoID+`"%`).Scan(&id)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return d.GetScrapedItem(id)
}

// ListSourceItems returns every item that belongs to a source. Used for
// backfilling entries stored before full-text/transcript capture was enabled.
func (d *Database) ListSourceItems(sourceID string) ([]ScrapedItem, error) {
	rows, err := d.rdb.Query(`
		SELECT i.id, i.source_id, i.origin_source, i.title, i.url, i.summary, i.content, i.category,
		       COALESCE(s.category, ''), i.published_at, i.fetched_at, i.read_status, i.starred, i.tags,
		       COALESCE(i.metadata, '{}')
		FROM scraped_items i
		LEFT JOIN sources s ON i.source_id = s.id
		WHERE i.source_id = ?
		ORDER BY COALESCE(i.published_at, i.fetched_at) DESC, i.id DESC
	`, sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []ScrapedItem
	for rows.Next() {
		var it ScrapedItem
		var pubAt sql.NullTime
		if err := rows.Scan(&it.ID, &it.SourceID, &it.OriginSource, &it.Title, &it.URL, &it.Summary,
			&it.Content, &it.Category, &it.SourceCategory, &pubAt, &it.FetchedAt, &it.ReadStatus,
			&it.Starred, &it.Tags, &it.Metadata); err != nil {
			return nil, err
		}
		if pubAt.Valid {
			it.PublishedAt = &pubAt.Time
		}
		list = append(list, it)
	}
	return list, rows.Err()
}

// UpdateScrapedItemFromScrape writes refreshed scrape fields without touching
// user state (read_status, starred, tags). The item ID is stable, so bookmarks,
// read markers and AI analyses keep pointing at the same row.
func (d *Database) UpdateScrapedItemFromScrape(id int64, title, summary, content, category, metadata string, publishedAt *time.Time) error {
	if metadata == "" {
		metadata = "{}"
	}
	_, err := d.db.Exec(`
		UPDATE scraped_items
		SET title = CASE WHEN ? != '' THEN ? ELSE title END,
		    summary = CASE WHEN ? != '' THEN ? ELSE summary END,
		    content = CASE WHEN ? != '' THEN ? ELSE content END,
		    category = CASE WHEN ? != '' THEN ? ELSE category END,
		    metadata = ?,
		    published_at = COALESCE(?, published_at)
		WHERE id = ?
	`, title, title, summary, summary, content, content, category, category, metadata,
		utcTimestampArg(publishedAt), id)
	return err
}

// ExecRaw is a narrow escape hatch for tests and one-off maintenance commands.
func (d *Database) ExecRaw(query string, args ...any) (sql.Result, error) {
	return d.db.Exec(query, args...)
}
