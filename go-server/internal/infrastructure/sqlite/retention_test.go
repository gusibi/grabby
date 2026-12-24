package sqlite

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"go-server/internal/domain/curation"
)

func TestCleanupOldDataConfigurableRetention(t *testing.T) {
	db := newTestDB(t)
	src := Source{ID: "ret-src", Name: "Retention Source", Type: "rss", URL: "https://example.com/feed", Schedule: "0 * * * *", Enabled: 1, DefaultCategory: "article", Config: "{}"}
	if err := db.InsertSource(src); err != nil {
		t.Fatal(err)
	}
	insertOld := func(name string, daysAgo int) int64 {
		t.Helper()
		id, err := db.InsertScrapedItem(ScrapedItem{
			SourceID: src.ID, Title: name, URL: "https://example.com/" + name, Category: "article",
		})
		if err != nil || id == 0 {
			t.Fatalf("insert %s: id=%d err=%v", name, id, err)
		}
		if err := db.InsertAIAnalysis(AIAnalysis{ItemID: id, AICategory: "tech", QualityScore: 8}); err != nil {
			t.Fatal(err)
		}
		at := time.Now().AddDate(0, 0, -daysAgo)
		if _, err := db.db.Exec(`UPDATE scraped_items SET fetched_at=? WHERE id=?`, utcTimestamp(at), id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	item20 := insertOld("twenty", 20)
	item40 := insertOld("forty", 40)
	recent := insertOld("recent", 0)

	mustExist := func(id int64, want bool) {
		t.Helper()
		item, err := db.GetScrapedItem(id)
		if err != nil {
			t.Fatal(err)
		}
		if (item != nil) != want {
			t.Fatalf("item %d exists=%v want %v", id, item != nil, want)
		}
		analysis, err := db.GetAIAnalysis(id)
		if err != nil {
			t.Fatal(err)
		}
		if (analysis != nil) != want {
			t.Fatalf("analysis %d exists=%v want %v", id, analysis != nil, want)
		}
	}

	if err := db.CleanupOldDataWithRetention(50); err != nil {
		t.Fatal(err)
	}
	mustExist(item20, true)
	mustExist(item40, true)
	mustExist(recent, true)

	if err := db.CleanupOldDataWithRetention(30); err != nil {
		t.Fatal(err)
	}
	mustExist(item20, true)
	mustExist(item40, false)
	mustExist(recent, true)

	if err := db.CleanupOldDataWithRetention(10); err != nil {
		t.Fatal(err)
	}
	mustExist(item20, false)
	mustExist(recent, true)
}

func TestCleanupOldDataProtectsWorkspaceDataAndLinkedItems(t *testing.T) {
	db := newTestDB(t)
	t.Setenv("GRABBY_DESKTOP_DATA_DIR", t.TempDir())
	src := Source{ID: "ws-cleanup", Name: "Cleanup", Type: "rss", URL: "https://example.com/feed", Schedule: "0 * * * *", Enabled: 1, DefaultCategory: "article", Config: "{}"}
	if err := db.InsertSource(src); err != nil {
		t.Fatal(err)
	}
	createItem := func(name string) (int64, string) {
		t.Helper()
		url := "https://example.com/" + name
		id, err := db.InsertScrapedItem(ScrapedItem{SourceID: src.ID, Title: name, URL: url, Category: "article"})
		if err != nil || id == 0 {
			t.Fatalf("insert %s: id=%d err=%v", name, id, err)
		}
		return id, url
	}

	staleID, _ := createItem("stale")
	staleRunID, _ := createItem("stale-run")
	ignoredID, _ := createItem("ignored")
	muteID, _ := createItem("muted")
	unusedBoardID, _ := createItem("unused-board")
	starredID, _ := createItem("starred")
	starredPeerID, _ := createItem("starred-peer")
	resultEvidenceID, resultURL := createItem("result-evidence")
	resultPeerID, _ := createItem("result-peer")
	noteID, _ := createItem("note")
	adoptedID, _ := createItem("adopted")
	includeID, _ := createItem("include")
	topicOverrideID, _ := createItem("topic-override")
	worthBoardID, worthURL := createItem("worth-board")
	verdictBoardID, verdictURL := createItem("verdict-board")
	feedbackBoardID, feedbackURL := createItem("feedback-board")
	recentID, _ := createItem("recent")

	ws, err := db.SaveWorkspace(curation.Workspace{Name: "Keep", Goal: "research", Feed: ""})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.ToggleItemStarred(starredID, 1); err != nil {
		t.Fatal(err)
	}
	linkTopic := func(key string, ids ...int64) {
		t.Helper()
		for _, id := range ids {
			if _, err := db.db.Exec(`INSERT INTO item_topic_keys(item_id,event_key,parent_key,updated_at) VALUES(?,?,?,?)`, id, key, "", time.Now().Unix()); err != nil {
				t.Fatalf("link topic %s: %v", key, err)
			}
		}
	}
	linkTopic("evt-star", starredID, starredPeerID)
	linkTopic("evt-result", resultEvidenceID, resultPeerID)

	result := &curation.Result{
		Title: "Draft", Draft: "Body", Format: "post",
		Evidence: []curation.Evidence{{ID: resultEvidenceID, Title: "result", URL: resultURL}},
	}
	if err := db.SaveWorkspaceResult(ws.ID, result); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveWorkspaceNote(ws.ID, noteID, "keep me"); err != nil {
		t.Fatal(err)
	}
	if err := db.MarkWorkspaceTopic(ws.ID, curation.TopicUpdate{IDs: []int64{adoptedID}, State: "adopted"}); err != nil {
		t.Fatal(err)
	}
	if err := db.MarkWorkspaceTopic(ws.ID, curation.TopicUpdate{IDs: []int64{ignoredID}, State: "ignored"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetWorkspaceItemOverride(ws.ID, includeID, "include"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetWorkspaceItemOverride(ws.ID, muteID, "mute"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetWorkspaceTopicGroup(ws.ID, []int64{topicOverrideID}, "manual:keep"); err != nil {
		t.Fatal(err)
	}

	oldDay := func(days int) string { return time.Now().AddDate(0, 0, -days).Format("2006-01-02") }
	board := func(day string, picks ...curation.DailyPick) {
		t.Helper()
		if _, err := db.SaveDailyBoard(curation.DailyBoard{WorkspaceID: ws.ID, Day: day, Picks: picks}); err != nil {
			t.Fatalf("SaveDailyBoard %s: %v", day, err)
		}
	}
	dayAdopted := oldDay(40)
	board(dayAdopted, curation.DailyPick{
		TopicID: "topic-adopted", ItemIDs: []int64{worthBoardID}, Status: "adopted",
		Evidence: []curation.Evidence{{ID: worthBoardID, URL: worthURL}},
	})
	dayVerdict := oldDay(41)
	board(dayVerdict, curation.DailyPick{
		TopicID: "topic-verdict", ItemIDs: []int64{verdictBoardID}, Verdict: "worth",
		Evidence: []curation.Evidence{{ID: verdictBoardID, URL: verdictURL}},
	})
	dayFeedback := oldDay(42)
	board(dayFeedback, curation.DailyPick{
		TopicID: "topic-feedback", ItemIDs: []int64{feedbackBoardID},
		Evidence: []curation.Evidence{{ID: feedbackBoardID, URL: feedbackURL}},
	})
	if err := db.SaveTopicFeedback(ws.ID, dayFeedback, "topic-feedback", "worth"); err != nil {
		t.Fatal(err)
	}
	dayUnused := oldDay(43)
	board(dayUnused, curation.DailyPick{
		TopicID: "topic-unused", ItemIDs: []int64{unusedBoardID},
	})

	oldAt := time.Now().AddDate(0, 0, -40)
	insertRun := func(slot string, ids []int64) int64 {
		t.Helper()
		raw, err := json.Marshal(curation.Snapshot{At: oldAt, Groups: []curation.TopicSample{{IDs: ids}}})
		if err != nil {
			t.Fatal(err)
		}
		res, err := db.db.Exec(`INSERT INTO workspace_runs(workspace_id,feed,slot,payload) VALUES(?,?,?,?)`, ws.ID, "", slot, string(raw))
		if err != nil {
			t.Fatalf("insert run %s: %v", slot, err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	runKeepID := insertRun(oldDay(40), []int64{starredID})
	runDropID := insertRun(oldDay(41), []int64{staleRunID})

	age := func(id int64) {
		t.Helper()
		if _, err := db.db.Exec(`UPDATE scraped_items SET fetched_at=? WHERE id=?`, utcTimestamp(oldAt), id); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []int64{
		staleID, staleRunID, ignoredID, muteID, unusedBoardID,
		starredID, starredPeerID, resultEvidenceID, resultPeerID,
		noteID, adoptedID, includeID, topicOverrideID,
		worthBoardID, verdictBoardID, feedbackBoardID,
	} {
		age(id)
	}

	if err := db.CleanupOldDataWithRetention(30); err != nil {
		t.Fatal(err)
	}

	mustExist := func(id int64, want bool, label string) {
		t.Helper()
		item, err := db.GetScrapedItem(id)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if (item != nil) != want {
			t.Fatalf("%s exists=%v want %v", label, item != nil, want)
		}
	}
	mustExist(staleID, false, "unreferenced stale item")
	mustExist(staleRunID, false, "unused run item")
	mustExist(ignoredID, false, "ignored recommendation")
	mustExist(muteID, false, "muted override item")
	mustExist(unusedBoardID, false, "unused board item")
	for label, id := range map[string]int64{
		"starred": starredID, "starred topic peer": starredPeerID,
		"workspace result evidence": resultEvidenceID, "result topic peer": resultPeerID,
		"workspace note item": noteID, "adopted item": adoptedID,
		"include override item": includeID, "topic override item": topicOverrideID,
		"adopted board item": worthBoardID, "worth verdict board item": verdictBoardID,
		"worth feedback board item": feedbackBoardID, "recent item": recentID,
	} {
		mustExist(id, true, label)
	}

	results, err := db.WorkspaceResults(ws.ID)
	if err != nil || len(results) != 1 {
		t.Fatalf("workspace results = %d err=%v", len(results), err)
	}
	notes, err := db.WorkspaceNotes(ws.ID)
	if err != nil || notes[noteID] != "keep me" {
		t.Fatalf("workspace notes = %+v err=%v", notes, err)
	}
	states, err := db.WorkspaceStates(ws.ID)
	if err != nil || states[adoptedID] != "adopted" {
		t.Fatalf("workspace states = %+v err=%v", states, err)
	}
	overrides, err := db.WorkspaceItemOverrides(ws.ID)
	if err != nil || overrides[includeID] != "include" {
		t.Fatalf("workspace item overrides = %+v err=%v", overrides, err)
	}
	topicOverrides, err := db.WorkspaceTopicOverrides(ws.ID)
	if err != nil || topicOverrides[topicOverrideID] != "manual:keep" {
		t.Fatalf("workspace topic overrides = %+v err=%v", topicOverrides, err)
	}
	for _, day := range []string{dayAdopted, dayVerdict, dayFeedback} {
		var n int
		if err := db.db.QueryRow(`SELECT COUNT(*) FROM workspace_daily_boards WHERE workspace_id=? AND day=?`, ws.ID, day).Scan(&n); err != nil || n != 1 {
			t.Fatalf("used board %s count=%d err=%v", day, n, err)
		}
	}
	var n int
	if err := db.db.QueryRow(`SELECT COUNT(*) FROM workspace_daily_boards WHERE workspace_id=? AND day=?`, ws.ID, dayUnused).Scan(&n); err != nil || n != 0 {
		t.Fatalf("unused board count=%d err=%v", n, err)
	}
	if err := db.db.QueryRow(`SELECT COUNT(*) FROM workspace_runs WHERE id=?`, runKeepID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("run with protected item count=%d err=%v", n, err)
	}
	if err := db.db.QueryRow(`SELECT COUNT(*) FROM workspace_runs WHERE id=?`, runDropID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("unused run count=%d err=%v", n, err)
	}
}

func TestCleanupOldDataPrunesOperationalHistoryAndCaches(t *testing.T) {
	db := newTestDB(t)
	src := Source{ID: "hist-src", Name: "History", Type: "rss", URL: "https://example.com/feed", Schedule: "0 * * * *", Enabled: 1, DefaultCategory: "article", Config: "{}"}
	if err := db.InsertSource(src); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	old := now.AddDate(0, 0, -40)
	mid := now.AddDate(0, 0, -10)

	oldLog, err := db.InsertFetchLog(FetchLog{SourceID: src.ID, StartedAt: old, Status: "success"})
	if err != nil {
		t.Fatal(err)
	}
	midLog, err := db.InsertFetchLog(FetchLog{SourceID: src.ID, StartedAt: mid, Status: "success"})
	if err != nil {
		t.Fatal(err)
	}
	recentLog, err := db.InsertFetchLog(FetchLog{SourceID: src.ID, StartedAt: now, Status: "success"})
	if err != nil {
		t.Fatal(err)
	}
	for _, logID := range []int64{oldLog, midLog, recentLog} {
		if _, err := db.InsertFetchLogItem(FetchLogItem{LogID: logID, SourceID: src.ID, Status: "stored", URL: fmt.Sprintf("https://example.com/log/%d", logID)}); err != nil {
			t.Fatal(err)
		}
	}

	for _, at := range []time.Time{old, now} {
		if _, err := db.db.Exec(`INSERT INTO task_logs(task_type,target,trigger_type,status,started_at) VALUES('daily_report','t','manual','success',?)`, utcTimestamp(at)); err != nil {
			t.Fatal(err)
		}
	}

	if err := db.InsertAIDailyReport(AIDailyReport{ReportDate: "2025-01-01", ReportType: "daily", Title: "old", Content: "old"}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertAIDailyReport(AIDailyReport{ReportDate: "2025-01-02", ReportType: "daily", Title: "published", Content: "published"}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertAIDailyReport(AIDailyReport{ReportDate: now.Format("2006-01-02"), ReportType: "daily", Title: "recent", Content: "recent"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`UPDATE ai_daily_reports SET generated_at=? WHERE report_date IN ('2025-01-01','2025-01-02')`, utcTimestamp(old)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`UPDATE ai_daily_reports SET published_at=? WHERE report_date='2025-01-02'`, utcTimestamp(old)); err != nil {
		t.Fatal(err)
	}

	oldURL := "https://example.com/old-page"
	recentURL := "https://example.com/recent-page"
	if err := db.SaveExtractCache(oldURL, "Old", "old"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveExtractCache(recentURL, "Recent", "recent"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`UPDATE extract_cache SET updated_at=? WHERE url=?`, utcTimestamp(old), oldURL); err != nil {
		t.Fatal(err)
	}

	if err := db.SaveTweets([]TweetRecord{
		{ID: "old-tweet", Text: "old", Source: "search", FetchedAt: old},
		{ID: "recent-tweet", Text: "recent", Source: "search", FetchedAt: now},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveRedditPosts([]RedditPost{
		{ID: "old-reddit", Title: "old", Subreddit: "r", FetchedAt: old},
		{ID: "recent-reddit", Title: "recent", Subreddit: "r", FetchedAt: now},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveXhsNotes([]XhsNote{
		{ID: "old-xhs", Title: "old", FetchedAt: old},
		{ID: "recent-xhs", Title: "recent", FetchedAt: now},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertCaptureLog(CaptureLog{Action: "extract", Status: "success", CreatedAt: old}); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertCaptureLog(CaptureLog{Action: "extract", Status: "success", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.gorm.Create(&AIUsageRecord{ConnectionID: "c", ModelID: "m", Task: "t", Status: "ok", CreatedAt: old}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.gorm.Create(&AIUsageRecord{ConnectionID: "c", ModelID: "m", Task: "t", Status: "ok", CreatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}

	if err := db.CleanupOldDataWithRetention(30); err != nil {
		t.Fatal(err)
	}

	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := db.db.QueryRow(query, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return n
	}
	if n := count(`SELECT COUNT(*) FROM fetch_logs WHERE id=?`, oldLog); n != 0 {
		t.Fatalf("old fetch log rows=%d", n)
	}
	if n := count(`SELECT COUNT(*) FROM fetch_logs WHERE id IN (?,?)`, midLog, recentLog); n != 2 {
		t.Fatalf("recent fetch logs rows=%d", n)
	}
	if n := count(`SELECT COUNT(*) FROM fetch_log_items WHERE log_id=?`, midLog); n != 0 {
		t.Fatalf("mid fetch log items rows=%d", n)
	}
	if n := count(`SELECT COUNT(*) FROM fetch_log_items WHERE log_id=?`, recentLog); n != 1 {
		t.Fatalf("recent fetch log items rows=%d", n)
	}
	if n := count(`SELECT COUNT(*) FROM task_logs`); n != 1 {
		t.Fatalf("task logs rows=%d, want 1", n)
	}
	if n := count(`SELECT COUNT(*) FROM ai_daily_reports WHERE report_date='2025-01-01'`); n != 0 {
		t.Fatalf("old unpublished report rows=%d", n)
	}
	if n := count(`SELECT COUNT(*) FROM ai_daily_reports WHERE report_date IN ('2025-01-02',?)`, now.Format("2006-01-02")); n != 2 {
		t.Fatalf("published/recent report rows=%d", n)
	}
	if cached, err := db.GetExtractCache(oldURL); err != nil || cached != nil {
		t.Fatalf("old extract cache=%v err=%v", cached, err)
	}
	if cached, err := db.GetExtractCache(recentURL); err != nil || cached == nil {
		t.Fatalf("recent extract cache=%v err=%v", cached, err)
	}
	if n := count(`SELECT COUNT(*) FROM tweets WHERE id='old-tweet'`); n != 0 {
		t.Fatalf("old tweets rows=%d", n)
	}
	if n := count(`SELECT COUNT(*) FROM tweets WHERE id='recent-tweet'`); n != 1 {
		t.Fatalf("recent tweets rows=%d", n)
	}
	if n := count(`SELECT COUNT(*) FROM reddit_posts WHERE id='old-reddit'`); n != 0 {
		t.Fatalf("old reddit rows=%d", n)
	}
	if n := count(`SELECT COUNT(*) FROM reddit_posts WHERE id='recent-reddit'`); n != 1 {
		t.Fatalf("recent reddit rows=%d", n)
	}
	if n := count(`SELECT COUNT(*) FROM xhs_notes WHERE id='old-xhs'`); n != 0 {
		t.Fatalf("old xhs rows=%d", n)
	}
	if n := count(`SELECT COUNT(*) FROM xhs_notes WHERE id='recent-xhs'`); n != 1 {
		t.Fatalf("recent xhs rows=%d", n)
	}
	if n := count(`SELECT COUNT(*) FROM capture_logs`); n != 1 {
		t.Fatalf("capture logs rows=%d, want 1", n)
	}
	if n := count(`SELECT COUNT(*) FROM ai_usage`); n != 1 {
		t.Fatalf("ai usage rows=%d, want 1", n)
	}
}
