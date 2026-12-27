package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go-server/internal/domain/curation"
	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
)

const userInterestProfileKey = "user_interest_profile"

// --- Custom Feeds ---

func (d *Database) ListCustomFeeds() ([]curation.CustomFeed, error) {
	rows, err := d.rdb.Query(`
		SELECT id, name, icon, filter_json, sort_order, created_at, updated_at
		FROM custom_feeds
		ORDER BY sort_order ASC, created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]curation.CustomFeed, 0)
	for rows.Next() {
		var f curation.CustomFeed
		if err := rows.Scan(&f.ID, &f.Name, &f.Icon, &f.FilterJSON, &f.SortOrder, &f.CreatedAt, &f.UpdatedAt); err != nil {
			return nil, err
		}
		if strings.TrimSpace(f.FilterJSON) != "" {
			_ = json.Unmarshal([]byte(f.FilterJSON), &f.Filter)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (d *Database) UpsertCustomFeed(f curation.CustomFeed) (*curation.CustomFeed, error) {
	if strings.TrimSpace(f.ID) == "" {
		return nil, fmt.Errorf("custom feed id is required")
	}
	if strings.TrimSpace(f.Name) == "" {
		return nil, fmt.Errorf("custom feed name is required")
	}
	raw, err := json.Marshal(f.Filter)
	if err != nil {
		return nil, err
	}
	now := utcTimestamp(time.Now())
	_, err = d.db.Exec(`
		INSERT INTO custom_feeds (id, name, icon, filter_json, sort_order, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			icon = excluded.icon,
			filter_json = excluded.filter_json,
			sort_order = excluded.sort_order,
			updated_at = excluded.updated_at
	`, f.ID, f.Name, f.Icon, string(raw), f.SortOrder, now, now)
	if err != nil {
		return nil, err
	}
	f.FilterJSON = string(raw)
	f.UpdatedAt = time.Now()
	return &f, nil
}

func (d *Database) DeleteCustomFeed(id string) error {
	_, err := d.db.Exec(`DELETE FROM custom_feeds WHERE id = ?`, id)
	return err
}

// --- Curation Rules ---

func (d *Database) ListCurationRules() ([]curation.CurationRule, error) {
	rows, err := d.rdb.Query(`
		SELECT id, name, enabled, priority, match_type, match_value, action, action_value, created_at, updated_at
		FROM curation_rules
		ORDER BY priority DESC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]curation.CurationRule, 0)
	for rows.Next() {
		var r curation.CurationRule
		var enabledInt int
		if err := rows.Scan(&r.ID, &r.Name, &enabledInt, &r.Priority, &r.MatchType, &r.MatchValue, &r.Action, &r.ActionValue, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Enabled = enabledInt != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

func (d *Database) CreateCurationRule(r curation.CurationRule) (*curation.CurationRule, error) {
	if strings.TrimSpace(r.MatchType) == "" || strings.TrimSpace(r.MatchValue) == "" || strings.TrimSpace(r.Action) == "" {
		return nil, fmt.Errorf("match_type, match_value, and action are required")
	}
	if strings.TrimSpace(r.Name) == "" {
		r.Name = fmt.Sprintf("%s: %s", r.Action, r.MatchValue)
	}
	enabledInt := 1
	if !r.Enabled {
		enabledInt = 0
	}
	now := utcTimestamp(time.Now())
	res, err := d.db.Exec(`
		INSERT INTO curation_rules (name, enabled, priority, match_type, match_value, action, action_value, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, r.Name, enabledInt, r.Priority, r.MatchType, r.MatchValue, r.Action, r.ActionValue, now, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	r.ID = id
	r.CreatedAt = time.Now()
	r.UpdatedAt = r.CreatedAt
	return &r, nil
}

func (d *Database) UpdateCurationRule(r curation.CurationRule) error {
	enabledInt := 0
	if r.Enabled {
		enabledInt = 1
	}
	_, err := d.db.Exec(`
		UPDATE curation_rules
		SET name = ?, enabled = ?, priority = ?, match_type = ?, match_value = ?, action = ?, action_value = ?, updated_at = ?
		WHERE id = ?
	`, r.Name, enabledInt, r.Priority, r.MatchType, r.MatchValue, r.Action, r.ActionValue, utcTimestamp(time.Now()), r.ID)
	return err
}

func (d *Database) DeleteCurationRule(id int64) error {
	_, err := d.db.Exec(`DELETE FROM curation_rules WHERE id = ?`, id)
	return err
}

// --- User Feedback ---

func (d *Database) InsertUserFeedback(fb curation.UserFeedback) (*curation.UserFeedback, error) {
	now := utcTimestamp(time.Now())
	res, err := d.db.Exec(`
		INSERT INTO user_feedback (item_id, action, target_value, created_at)
		VALUES (?, ?, ?, ?)
	`, fb.ItemID, fb.Action, fb.TargetValue, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	fb.ID = id
	fb.CreatedAt = time.Now()
	return &fb, nil
}

func (d *Database) ListRecentFeedback(limit int) ([]curation.UserFeedback, error) {
	if limit <= 0 {
		limit = 30
	}
	rows, err := d.rdb.Query(`
		SELECT f.id, f.item_id, f.action, f.target_value,
		       COALESCE(i.title, ''), COALESCE(i.origin_source, ''), f.created_at
		FROM user_feedback f
		LEFT JOIN scraped_items i ON i.id = f.item_id
		ORDER BY f.id DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]curation.UserFeedback, 0)
	for rows.Next() {
		var fb curation.UserFeedback
		if err := rows.Scan(&fb.ID, &fb.ItemID, &fb.Action, &fb.TargetValue, &fb.ItemTitle, &fb.ItemSource, &fb.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, fb)
	}
	return out, rows.Err()
}

// --- User Interest Profile ---

func (d *Database) GetUserInterestProfile() (curation.UserInterestProfile, error) {
	var p curation.UserInterestProfile
	raw, err := d.GetSetting(userInterestProfileKey, "")
	if err != nil {
		return p, err
	}
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &p)
	}
	return p, nil
}

func (d *Database) SaveUserInterestProfile(p curation.UserInterestProfile) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return d.SaveSetting(userInterestProfileKey, string(raw))
}

// --- Item Mute & Batch Read ---

func (d *Database) SetItemMuted(id int64, muted bool) error {
	v := 0
	if muted {
		v = 1
	}
	_, err := d.db.Exec(`UPDATE scraped_items SET muted = ? WHERE id = ?`, v, id)
	return err
}

func (d *Database) UpdateItemTags(id int64, tags string) error {
	_, err := d.db.Exec(`UPDATE scraped_items SET tags = ? WHERE id = ?`, tags, id)
	return err
}

// MarkItemsReadBatch marks unread items matching optional scope filters as read (1).
func (d *Database) MarkItemsReadBatch(sourceID, sourceCategory string, since time.Time, scope item.SubscriptionScope) (int64, error) {
	ids, err := d.MarkItemsReadBatchIDs(sourceID, sourceCategory, since, scope)
	return int64(len(ids)), err
}

// MarkItemsReadBatchIDs marks unread items matching the scope as read and
// returns their IDs so the UI can offer a one-tap undo.
func (d *Database) MarkItemsReadBatchIDs(sourceID, sourceCategory string, since time.Time, scope item.SubscriptionScope) ([]int64, error) {
	where := []string{"read_status = 0", "COALESCE(muted, 0) = 0"}
	args := []any{}
	if sources, scopeArgs := subscriptionSourceQuery(scope); sources != "" {
		where = append(where, "source_id IN ("+sources+")")
		args = append(args, scopeArgs...)
	}
	if strings.TrimSpace(sourceID) != "" {
		where = append(where, "source_id = ?")
		args = append(args, sourceID)
	}
	if strings.TrimSpace(sourceCategory) != "" {
		where = append(where, "source_category = ?")
		args = append(args, sourceCategory)
	}
	if !since.IsZero() {
		where = append(where, "fetched_at >= ?")
		args = append(args, utcTimestamp(since))
	}
	cond := strings.Join(where, " AND ")
	rows, err := d.rdb.Query("SELECT id FROM scraped_items WHERE "+cond, args...)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()
	if len(ids) == 0 {
		return nil, nil
	}
	if err := d.SetItemsReadStatus(ids, true); err != nil {
		return nil, err
	}
	return ids, nil
}

// SetItemsReadStatus sets read_status for an explicit set of item IDs. Used
// both by batch read and by its undo.
func (d *Database) SetItemsReadStatus(ids []int64, read bool) error {
	if len(ids) == 0 {
		return nil
	}
	v := 0
	if read {
		v = 1
	}
	const chunk = 400
	for start := 0; start < len(ids); start += chunk {
		end := min(start+chunk, len(ids))
		part := ids[start:end]
		placeholders := make([]string, len(part))
		args := make([]any, 0, len(part)+1)
		args = append(args, v)
		for i, id := range part {
			placeholders[i] = "?"
			args = append(args, id)
		}
		if _, err := d.db.Exec("UPDATE scraped_items SET read_status = ? WHERE id IN ("+strings.Join(placeholders, ",")+")", args...); err != nil {
			return err
		}
	}
	return nil
}

// DeleteUserFeedback removes a feedback entry of the given action so an
// explicit undo can restore the item's original state.
func (d *Database) DeleteUserFeedback(itemID int64, action string) error {
	_, err := d.db.Exec(`DELETE FROM user_feedback WHERE item_id = ? AND action = ?`, itemID, action)
	return err
}

// --- Source Health Tracking ---

// UpdateSourceHealth updates consecutive_failures, health_state, and health_message
// based on the latest scrape run status and error text.
func (d *Database) UpdateSourceHealth(sourceID, status, errMsg string) error {
	switch status {
	case "success", "not_modified", "no_new_items":
		_, err := d.db.Exec(`
			UPDATE sources
			SET consecutive_failures = 0, health_state = 'ok', health_message = ''
			WHERE id = ?
		`, sourceID)
		return err
	case "running", "skipped":
		return nil
	default:
		// Determine whether this looks like a login/cookie expiry issue.
		lower := strings.ToLower(errMsg)
		state := "warning"
		if strings.Contains(lower, "not_logged_in") ||
			strings.Contains(lower, "login") ||
			strings.Contains(lower, "unauthorized") ||
			strings.Contains(lower, "cookie") ||
			strings.Contains(lower, "401") ||
			strings.Contains(lower, "403") {
			state = "auth_expired"
		}
		var prev int
		_ = d.rdb.QueryRow(`SELECT COALESCE(consecutive_failures, 0) FROM sources WHERE id = ?`, sourceID).Scan(&prev)
		next := prev + 1
		if state != "auth_expired" && next >= 2 {
			state = "error"
		}
		_, err := d.db.Exec(`
			UPDATE sources
			SET consecutive_failures = ?, health_state = ?, health_message = ?
			WHERE id = ?
		`, next, state, errMsg, sourceID)
		return err
	}
}

// ListUnhealthySources returns enabled sources whose health_state is not 'ok'.
func (d *Database) ListUnhealthySources() ([]source.Source, error) {
	rows, err := d.rdb.Query(`
		SELECT id, name, type, url, schedule, enabled, default_category, config,
		       last_etag, last_modified, last_fetch_at, last_fetch_status,
		       COALESCE(consecutive_failures, 0), COALESCE(health_state, 'ok'), COALESCE(health_message, ''),
		       COALESCE(category, ''), created_at, updated_at
		FROM sources
		WHERE enabled = 1 AND COALESCE(health_state, 'ok') != 'ok'
		ORDER BY consecutive_failures DESC, updated_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]source.Source, 0)
	for rows.Next() {
		var s source.Source
		var lastFetch sql.NullTime
		if err := rows.Scan(
			&s.ID, &s.Name, &s.Type, &s.URL, &s.Schedule, &s.Enabled, &s.DefaultCategory, &s.Config,
			&s.LastETag, &s.LastModified, &lastFetch, &s.LastFetchStatus,
			&s.ConsecutiveFailures, &s.HealthState, &s.HealthMessage,
			&s.Category, &s.CreatedAt, &s.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if lastFetch.Valid {
			t := lastFetch.Time
			s.LastFetchAt = &t
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
