package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"go-server/internal/domain/curation"
)

// WorkspaceItemOverrides returns manual include/mute decisions keyed by item ID.
func (d *Database) WorkspaceItemOverrides(id int64) (map[int64]string, error) {
	rows, err := d.rdb.Query("SELECT item_id, action FROM workspace_item_overrides WHERE workspace_id=?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var itemID int64
		var action string
		if err := rows.Scan(&itemID, &action); err != nil {
			return nil, err
		}
		out[itemID] = action
	}
	return out, rows.Err()
}

// SetWorkspaceItemOverride persists a manual restore ("include") or mute
// ("mute") decision. An empty action clears the override.
func (d *Database) SetWorkspaceItemOverride(workspaceID, itemID int64, action string) error {
	action = strings.TrimSpace(action)
	if action != "" && action != "include" && action != "mute" {
		return fmt.Errorf("unknown override action")
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var one int
	if err := tx.QueryRow("SELECT 1 FROM workspaces WHERE id=? AND archived=0", workspaceID).Scan(&one); err != nil {
		return fmt.Errorf("workspace not found")
	}
	if err := tx.QueryRow("SELECT 1 FROM scraped_items WHERE id=?", itemID).Scan(&one); err != nil {
		return fmt.Errorf("item not found")
	}
	if action == "" {
		if _, err := tx.Exec("DELETE FROM workspace_item_overrides WHERE workspace_id=? AND item_id=?", workspaceID, itemID); err != nil {
			return err
		}
	} else {
		if _, err := tx.Exec(`INSERT INTO workspace_item_overrides(workspace_id,item_id,action,updated_at) VALUES(?,?,?,?)
 ON CONFLICT(workspace_id,item_id) DO UPDATE SET action=excluded.action, updated_at=excluded.updated_at`, workspaceID, itemID, action, time.Now().Unix()); err != nil {
			return err
		}
	}
	if action == "include" {
		// Restoring an explicitly ignored item should make it eligible again.
		if _, err := tx.Exec("DELETE FROM workspace_states WHERE workspace_id=? AND item_id=? AND state='ignored'", workspaceID, itemID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// WorkspaceTopicOverrides returns manual topic grouping keys keyed by item ID.
func (d *Database) WorkspaceTopicOverrides(id int64) (map[int64]string, error) {
	rows, err := d.rdb.Query("SELECT item_id, group_key FROM workspace_topic_overrides WHERE workspace_id=?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var itemID int64
		var key string
		if err := rows.Scan(&itemID, &key); err != nil {
			return nil, err
		}
		out[itemID] = key
	}
	return out, rows.Err()
}

// SetWorkspaceTopicGroup persists a manual topic split/merge. The supplied
// item IDs share groupKey; an empty groupKey clears their manual override.
func (d *Database) SetWorkspaceTopicGroup(workspaceID int64, itemIDs []int64, groupKey string) error {
	groupKey = strings.TrimSpace(strings.ToLower(groupKey))
	if len(itemIDs) == 0 {
		return fmt.Errorf("no items supplied")
	}
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var one int
	if err := tx.QueryRow("SELECT 1 FROM workspaces WHERE id=? AND archived=0", workspaceID).Scan(&one); err != nil {
		return fmt.Errorf("workspace not found")
	}
	now := time.Now().Unix()
	for _, itemID := range itemIDs {
		if itemID <= 0 {
			return fmt.Errorf("invalid item id")
		}
		if err := tx.QueryRow("SELECT 1 FROM scraped_items WHERE id=?", itemID).Scan(&one); err != nil {
			return fmt.Errorf("item not found")
		}
		if groupKey == "" {
			if _, err := tx.Exec("DELETE FROM workspace_topic_overrides WHERE workspace_id=? AND item_id=?", workspaceID, itemID); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.Exec(`INSERT INTO workspace_topic_overrides(workspace_id,item_id,group_key,updated_at) VALUES(?,?,?,?)
 ON CONFLICT(workspace_id,item_id) DO UPDATE SET group_key=excluded.group_key, updated_at=excluded.updated_at`, workspaceID, itemID, groupKey, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (d *Database) applyWorkspaceItemOverrides(id int64, items []ScrapedItemWithAI, hasMore bool, limit int) ([]ScrapedItemWithAI, bool, error) {
	overrides, err := d.WorkspaceItemOverrides(id)
	if err != nil {
		return nil, false, err
	}
	// Apply topic overrides first so newly restored items receive them too.
	topicOverrides, _ := d.WorkspaceTopicOverrides(id)
	applyTopic := func(list []ScrapedItemWithAI) {
		if len(topicOverrides) == 0 {
			return
		}
		for i := range list {
			if key, ok := topicOverrides[list[i].ID]; ok && strings.TrimSpace(key) != "" {
				list[i].EventKey = key
				list[i].ParentKey = ""
			}
		}
	}
	if len(overrides) == 0 {
		applyTopic(items)
		return items, hasMore, nil
	}
	filtered := make([]ScrapedItemWithAI, 0, len(items))
	present := make(map[int64]bool, len(items))
	var restoreIDs []int64
	for _, it := range items {
		if overrides[it.ID] == "mute" {
			continue
		}
		filtered = append(filtered, it)
		present[it.ID] = true
	}
	for itemID, action := range overrides {
		if action == "include" && !present[itemID] {
			restoreIDs = append(restoreIDs, itemID)
		}
	}
	if len(restoreIDs) > 0 {
		sort.Slice(restoreIDs, func(i, j int) bool { return restoreIDs[i] < restoreIDs[j] })
		restored, err := d.workspaceItemsByIDs(restoreIDs)
		if err != nil {
			return nil, false, err
		}
		filtered = append(filtered, restored...)
	}
	// Keep chronological order newest first to match the base query.
	sort.SliceStable(filtered, func(i, j int) bool {
		a, b := filtered[i], filtered[j]
		ta := a.FetchedAt
		if a.PublishedAt != nil && !a.PublishedAt.IsZero() {
			ta = *a.PublishedAt
		}
		tb := b.FetchedAt
		if b.PublishedAt != nil && !b.PublishedAt.IsZero() {
			tb = *b.PublishedAt
		}
		if !ta.Equal(tb) {
			return ta.After(tb)
		}
		return a.ID > b.ID
	})
	if limit > 0 && len(filtered) > limit+len(restoreIDs) {
		filtered = filtered[:limit+len(restoreIDs)]
	}
	applyTopic(filtered)
	return filtered, hasMore, nil
}

func (d *Database) workspaceItemsByIDs(ids []int64) ([]ScrapedItemWithAI, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	encoded, _ := json.Marshal(ids)
	rows, err := d.rdb.Query(`
		SELECT i.id, i.source_id, i.origin_source, i.title, i.url, i.summary, '' AS content, i.category, s.category, i.published_at, i.fetched_at, i.read_status, i.starred, i.tags, COALESCE(i.metadata, '{}')
		FROM scraped_items i
		JOIN sources s ON i.source_id = s.id
		WHERE COALESCE(i.muted, 0) = 0 AND i.id IN (SELECT value FROM json_each(?))`, string(encoded))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ScrapedItemWithAI
	idsFound := []int64{}
	index := map[int64]int{}
	for rows.Next() {
		var it ScrapedItemWithAI
		var pubAt sql.NullTime
		if err := rows.Scan(&it.ID, &it.SourceID, &it.OriginSource, &it.Title, &it.URL, &it.Summary, &it.Content, &it.Category, &it.SourceCategory, &pubAt, &it.FetchedAt, &it.ReadStatus, &it.Starred, &it.Tags, &it.Metadata); err != nil {
			return nil, err
		}
		if pubAt.Valid {
			it.PublishedAt = &pubAt.Time
		}
		it.Metadata = curation.PublicMetrics(it.Metadata)
		index[it.ID] = len(out)
		idsFound = append(idsFound, it.ID)
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	encIDs, _ := json.Marshal(idsFound)
	aiRows, err := d.rdb.Query(`SELECT item_id,COALESCE(quality_score,0),COALESCE(relevance_score,0),COALESCE(rule_flags,''),COALESCE(ai_summary,'') FROM ai_analyses WHERE item_id IN (SELECT value FROM json_each(?))`, string(encIDs))
	if err == nil {
		defer aiRows.Close()
		for aiRows.Next() {
			var itemID int64
			var a ScrapedItemWithAI
			if err := aiRows.Scan(&itemID, &a.QualityScore, &a.RelevanceScore, &a.RuleFlags, &a.AISummary); err != nil {
				continue
			}
			i, ok := index[itemID]
			if !ok {
				continue
			}
			base := out[i].ScrapedItem
			out[i] = a
			out[i].ScrapedItem = base
		}
	}
	d.attachEventKeys(out)
	return out, nil
}
