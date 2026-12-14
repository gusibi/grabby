package workspace

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go-server/internal/domain/curation"
	"go-server/internal/infrastructure/sqlite"
)

func TestActivityRewardsEngagementBeyondViews(t *testing.T) {
	items := make([]sqlite.ScrapedItemWithAI, 2)
	for index := range items {
		items[index].ID = int64(index + 1)
		items[index].URL = "https://x.com/test"
	}
	items[0].Metadata = curation.PublicMetrics(`{"view_count":100000,"favorite_count":20,"reply_count":1}`)
	items[1].Metadata = curation.PublicMetrics(`{"view_count":20000,"favorite_count":500,"reply_count":50}`)
	if scores := activity(items); scores[2] <= scores[1] {
		t.Fatal(scores)
	}
	items[0].Metadata = curation.PublicMetrics(`{"view_count":100000,"reply_count":0}`)
	items[1].Metadata = curation.PublicMetrics(`{"view_count":100000,"reply_count":15}`)
	if scores := activity(items); scores[2] <= scores[1] {
		t.Fatal(scores)
	}
	for index := range items {
		items[index].URL = "https://www.xiaohongshu.com/explore/test"
	}
	items[0].Metadata = curation.PublicMetrics(`{"liked_count":"500","collected_count":"5","comment_count":"1"}`)
	items[1].Metadata = curation.PublicMetrics(`{"liked_count":"100","collected_count":"300","comment_count":"55"}`)
	if scores := activity(items); scores[2] <= scores[1] {
		t.Fatal(scores)
	}
}

func TestDailyBoardPersistenceStreakAndFollowUp(t *testing.T) {
	db, err := sqlite.NewDatabase(filepath.Join(t.TempDir(), "streak.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	w, err := db.SaveWorkspace(curation.Workspace{Name: "ai-desk", DailyAt: "08:30"})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.InsertSource(sqlite.Source{ID: "s1", Name: "S1", Type: "rss", URL: "https://example.org/s1", Schedule: "0 * * * *", Enabled: 1, Config: "{}"}); err != nil {
		t.Fatal(err)
	}

	day1 := time.Date(2026, 12, 11, 8, 30, 0, 0, time.Local)
	day2 := day1.AddDate(0, 0, 1)
	day3 := day1.AddDate(0, 0, 2)

	// Day 1: story about Anthropic Claude 4 agent workflows + an unrelated Anthropic funding story
	p1 := day1.Add(-2 * time.Hour)
	id1, err := db.InsertScrapedItem(sqlite.ScrapedItem{
		SourceID: "s1", OriginSource: "Blog A", Title: "Anthropic launches Claude 4 with agent workflows",
		URL: "https://x.com/alice/status/1", PublishedAt: &p1, FetchedAt: p1,
		Metadata: `{"view_count":1000}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.InsertScrapedItem(sqlite.ScrapedItem{
		SourceID: "s1", OriginSource: "Blog B", Title: "Anthropic raises series E funding round",
		URL: "https://example.org/funding", PublishedAt: &p1, FetchedAt: p1,
		Metadata: `{}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Run(db, w.ID, "scheduled", day1); err != nil {
		t.Fatal(err)
	}

	// Day 2: different author, different URL, rewritten headline for the SAME event
	p2 := day2.Add(-2 * time.Hour)
	_, err = db.InsertScrapedItem(sqlite.ScrapedItem{
		SourceID: "s1", OriginSource: "Blog C", Title: "Claude 4 agent workflows released by Anthropic",
		URL: "https://x.com/bob/status/2", PublishedAt: &p2, FetchedAt: p2,
		Metadata: `{"view_count":2500}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Run(db, w.ID, "scheduled", day2); err != nil {
		t.Fatal(err)
	}

	// Simulate post-hoc counter growth on Day 1's item (observed after day1)
	if err = db.PatchItemCounters(id1, map[string]any{"view_count": 3200}); err != nil {
		t.Fatal(err)
	}

	// Day 3: user changes workspace scope (adds benchmark account) and runs 35 manual refreshes!
	w.Brief.Accounts = "alice"
	if _, err = db.SaveWorkspace(w); err != nil {
		t.Fatal(err)
	}
	p3 := day3.Add(-2 * time.Hour)
	_, err = db.InsertScrapedItem(sqlite.ScrapedItem{
		SourceID: "s1", OriginSource: "Blog D", Title: "Anthropic Claude 4 agent workflows hands-on review",
		URL: "https://x.com/carol/status/3", PublishedAt: &p3, FetchedAt: p3,
		Metadata: `{"view_count":4100}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Run(db, w.ID, "scheduled", day3); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 35; i++ {
		if _, err = Run(db, w.ID, "manual", day3.Add(time.Duration(i+1)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}

	// Open board on Day 3: all 3 daily boards must survive scope change & 35 refreshes!
	board, err := Run(db, w.ID, "view", day3.Add(40*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(board.DailyBoards) != 3 {
		t.Fatalf("daily boards=%d want 3", len(board.DailyBoards))
	}

	// Verify 3-day streak todo exists and merges the 3 rewritten headlines into ONE TopicID,
	// while keeping the Anthropic funding story separate.
	todos := curation.UnwrittenPersistentTodos(board.PersistentTopics)
	var claudeTodo *curation.PersistentTopic
	for i := range todos {
		if todos[i].StreakDays == 3 && strings.Contains(todos[i].Title, "Claude 4") {
			claudeTodo = &todos[i]
			break
		}
	}
	if claudeTodo == nil {
		t.Fatalf("expected 3-day streak todo, got %+v", todos)
	}

	// Verify Day 1 follow-up detects next-day rank, scope change, and counter growth!
	day1Board := board.DailyBoards[2] // DESC order: day3, day2, day1
	if day1Board.Day != "2026-12-11" {
		t.Fatalf("expected 2026-12-11 got %s", day1Board.Day)
	}
	var foundFollowUp bool
	for _, p := range day1Board.Picks {
		if p.TopicID == claudeTodo.TopicID && p.FollowUp != nil {
			foundFollowUp = true
			if p.FollowUp.NextDayRank <= 0 || p.FollowUp.Day3Rank <= 0 {
				t.Fatalf("expected nextDay & day3 ranks > 0, got %+v", p.FollowUp)
			}
			if !p.FollowUp.ScopeChanged {
				t.Fatalf("expected ScopeChanged=true after editing benchmark accounts")
			}
			if len(p.FollowUp.Counters) == 0 || p.FollowUp.Counters[0].SampleNote != "growing" || p.FollowUp.Counters[0].Delta != 2200 {
				t.Fatalf("expected growing counter delta 2200, got %+v", p.FollowUp.Counters)
			}
		}
	}
	if !foundFollowUp {
		t.Fatalf("did not find follow-up for topic %s in day1Board", claudeTodo.TopicID)
	}

	// Save feedback verdict and verify it persists.
	if err = db.SaveTopicFeedback(w.ID, "2026-12-11", claudeTodo.TopicID, "worth"); err != nil {
		t.Fatal(err)
	}
	boardsAfter, err := db.DailyBoards(w.ID)
	if err != nil {
		t.Fatal(err)
	}
	verdictOK := false
	for _, p := range boardsAfter[2].Picks {
		if p.TopicID == claudeTodo.TopicID && p.Verdict == "worth" {
			verdictOK = true
		}
	}
	if !verdictOK {
		t.Fatal("expected saved feedback verdict 'worth' to persist")
	}

	// Create a draft linked to TopicID -> topic exits UnwrittenPersistentTodos!
	draft := curation.Result{Format: "article", Title: "My Claude 4 Post", TopicID: claudeTodo.TopicID, Created: day3}
	if err = db.SaveWorkspaceResult(w.ID, &draft); err != nil {
		t.Fatal(err)
	}
	boardAfterDraft, err := Run(db, w.ID, "view", day3.Add(45*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for _, td := range curation.UnwrittenPersistentTodos(boardAfterDraft.PersistentTopics) {
		if td.TopicID == claudeTodo.TopicID {
			t.Fatalf("drafted topic should exit unwritten todos")
		}
	}

	// Trash the only draft -> topic returns to UnwrittenPersistentTodos!
	trash := true
	if _, err = db.EditDraft(w.ID, curation.DraftEdit{ID: draft.ID, Revision: draft.Revision, Trash: &trash}); err != nil {
		t.Fatal(err)
	}
	boardAfterTrash, err := Run(db, w.ID, "view", day3.Add(50*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	restored := false
	for _, td := range curation.UnwrittenPersistentTodos(boardAfterTrash.PersistentTopics) {
		if td.TopicID == claudeTodo.TopicID {
			restored = true
		}
	}
	if !restored {
		t.Fatalf("trashing the only draft should restore topic to unwritten todos")
	}
}
