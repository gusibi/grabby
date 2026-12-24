package sqlite

import (
	"encoding/json"
	"go-server/internal/domain/curation"
	"time"
)

// Only store public counters. A repeated fetch may update them even if the
// article text didn't change. Opening a workspace never creates observations.
func (d *Database) migrateObservations(version int) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS item_observations(
 item_id INTEGER NOT NULL REFERENCES scraped_items(id) ON DELETE CASCADE,
 stamp INTEGER NOT NULL, counters TEXT NOT NULL, PRIMARY KEY(item_id,stamp)
 ) WITHOUT ROWID;`); err != nil {
		return err
	}
	for _, event := range []string{"INSERT", "UPDATE OF metadata"} {
		name := "observe_insert"
		if event != "INSERT" {
			name = "observe_update"
		}
		_, err = tx.Exec(`DROP TRIGGER IF EXISTS ` + name + `; CREATE TRIGGER ` + name + ` AFTER ` + event + ` ON scraped_items
 WHEN CASE WHEN json_valid(NEW.metadata) THEN coalesce(NEW.metadata->>'share_count',NEW.metadata->>'retweet_count',NEW.metadata->>'quote_count',NEW.metadata->>'bookmark_count',NEW.metadata->>'view_count',NEW.metadata->>'collected_count',NEW.metadata->>'score',NEW.metadata->>'liked_count',NEW.metadata->>'favorite_count',NEW.metadata->>'like_count',NEW.metadata->>'comment_count',NEW.metadata->>'reply_count',NEW.metadata->>'num_comments') IS NOT NULL ELSE 0 END
 BEGIN
 INSERT INTO item_observations VALUES(NEW.id,unixepoch(),json_object(
 'share_count',NEW.metadata->>'share_count','retweet_count',NEW.metadata->>'retweet_count',
 'quote_count',NEW.metadata->>'quote_count','bookmark_count',NEW.metadata->>'bookmark_count',
 'view_count',NEW.metadata->>'view_count','score',NEW.metadata->>'score','collected_count',NEW.metadata->>'collected_count',
 'liked_count',NEW.metadata->>'liked_count','favorite_count',NEW.metadata->>'favorite_count','like_count',NEW.metadata->>'like_count',
 'reply_count',NEW.metadata->>'reply_count','comment_count',NEW.metadata->>'comment_count','num_comments',NEW.metadata->>'num_comments'))
 ON CONFLICT(item_id,stamp) DO UPDATE SET counters=excluded.counters;
 DELETE FROM item_observations WHERE item_id=NEW.id AND stamp<unixepoch()-2592000;
 END;`)
		if err != nil {
			return err
		}
	}
	pragma := "PRAGMA user_version=15"
	if version == 19 {
		pragma = "PRAGMA user_version=19"
	}
	if _, err = tx.Exec(pragma); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *Database) Observations(ids []int64, since time.Time) (map[int64][]curation.Observation, error) {
	out := map[int64][]curation.Observation{}
	if len(ids) == 0 {
		return out, nil
	}
	data, _ := json.Marshal(ids)
	rows, err := d.rdb.Query(`SELECT item_id,stamp,counters FROM item_observations WHERE item_id IN(SELECT value FROM json_each(?)) AND stamp>=? ORDER BY item_id,stamp DESC`, string(data), since.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, stamp int64
		var counters string
		if err = rows.Scan(&id, &stamp, &counters); err != nil {
			return nil, err
		}
		var m curation.Metrics
		if json.Unmarshal([]byte(curation.PublicMetrics(counters)), &m) != nil {
			continue
		}
		out[id] = append(out[id], curation.Observation{At: time.Unix(stamp, 0).UTC(), Metrics: m})
	}
	return out, rows.Err()
}

// Attach publication counters at read time. Only exact URLs from this
// workspace are eligible. No requests are made to the submitted links.
func (d *Database) AttachPublicationStats(list []curation.Result) error {
	links := map[string][]int{}
	for i, r := range list {
		if r.Link != "" {
			links[r.Link] = append(links[r.Link], i)
		}
	}
	if len(links) == 0 {
		return nil
	}
	var urls []string
	for link := range links {
		urls = append(urls, link)
	}
	raw, _ := json.Marshal(urls)
	rows, err := d.rdb.Query("SELECT id,url FROM scraped_items WHERE url IN(SELECT value FROM json_each(?))", string(raw))
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	lookup := map[int64]string{}
	for rows.Next() {
		var id int64
		var url string
		if err = rows.Scan(&id, &url); err != nil {
			return err
		}
		ids = append(ids, id)
		lookup[id] = url
	}
	if err = rows.Err(); err != nil {
		return err
	}
	history, err := d.Observations(ids, time.Now().Add(-30*24*time.Hour))
	if err != nil {
		return err
	}
	for id, obs := range history {
		for _, i := range links[lookup[id]] {
			list[i].Captured = obs[:min(30, len(obs))]
		}
	}
	return nil
}
