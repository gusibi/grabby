package nativeui

import (
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/labstack/echo/v4"
	"go.uber.org/zap"

	"go-server/internal/application/ai"
	"go-server/internal/application/workspace"
	domainai "go-server/internal/domain/ai"
	"go-server/internal/domain/curation"
	"go-server/internal/infrastructure/sqlite"
	httpiface "go-server/internal/interfaces/http"
)

func TestWorkspaceView(t *testing.T) {
	a := fixtureApp()
	a.reader.Open = false
	a.view = "workspace"
	now := time.Now()
	items := append([]Item{}, a.items...)
	other := items[0]
	other.ID = 999
	other.SourceID = "other"
	other.OriginSource = "Other"
	items = append(items, other)
	w := curation.Workspace{ID: 1, Name: "每周选题", Goal: "面向开发者的工具实战教程"}
	a.desk = workspaceState{active: w, list: []curation.Workspace{w}, count: len(items), topics: rankTopics(items, now), updated: now}
	a.desk.filter = 2
	if len(a.desk.visible()) != 1 {
		t.Fatal("cross-source cluster missing")
	}
	a.desk.filter = 0
	tester := ui.NewTester(a.View, 1280, 820)
	tester.Frame()
	if dir := os.Getenv("GRABBY_UI_SHOTS"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "workspace.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tester.Image()); err != nil {
			t.Fatal(err)
		}
	}
	if !tester.HasText("写短帖") {
		t.Fatal("missing detail")
	}
	if err := tester.Click(a.desk.topics[1].items[0].Title); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !a.desk.detail {
		t.Fatal("selection failed")
	}
}

func TestWorkspaceFlow(t *testing.T) {
	db, err := sqlite.NewDatabase(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.InsertSource(sqlite.Source{ID: "feed", Name: "Feed", Type: "rss", URL: "https://example.com/rss", Schedule: "0 * * * *", Enabled: 1, Config: "{}", Category: "Tech"}); err != nil {
		t.Fatal(err)
	}
	id, err := db.InsertScrapedItem(sqlite.ScrapedItem{SourceID: "feed", URL: "https://example.com/1", Title: "Topic", Content: "unique evidence", FetchedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.InsertAIAnalysis(sqlite.AIAnalysis{ItemID: id, QualityScore: 9, AISummary: "verified summary"}); err != nil {
		t.Fatal(err)
	}
	if _, err = db.InsertScrapedItem(sqlite.ScrapedItem{SourceID: "feed", URL: "https://example.com/2", Title: "Unscored", Content: "extra", FetchedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	var styleSeen bool
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "style_sample_abc") {
			styleSeen = true
			if strings.Contains(string(body), "pitches") {
				t.Error("writing sample sent to idea generation")
			}
		}
		if !strings.Contains(string(body), "unique evidence") || !strings.Contains(string(body), "our goal") {
			t.Error("missing evidence or goal")
		}
		if strings.Contains(string(body), "follow up") && !strings.Contains(string(body), "first question") {
			t.Error("missing prior turn")
		}
		if strings.Contains(string(body), "pitches") {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"pitches\":[{\"title\":\"New tool\",\"format\":\"post\",\"reason\":\"B\",\"citation\":1,\"angles\":[\"Test\"],\"hook\":\"Hook\"}]}"}}]}`)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"title\":\"A\",\"reason\":\"B\",\"draft\":\"C\",\"citations\":[1]}"}}]}`)
	}))
	defer model.Close()
	engine, err := ai.NewAIEngine(domainai.AISettings{Enabled: true, ActiveProfileID: "local", Profiles: []domainai.AIProviderProfile{{ID: "local", Provider: "lmstudio", Model: "demo", BaseURL: model.URL}}}, db, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	e := echo.New()
	deps := httpiface.Dependencies{DB: db, AIEngine: engine, Logger: zap.NewNop()}
	api, open := e.Group("/api"), e.Group("/open/api")
	httpiface.RegisterHandlers(open, api, deps)
	httpiface.RegisterCurationHandlers(open, api, deps)
	server := httptest.NewServer(e)
	defer server.Close()
	c := NewClient(server.URL)
	f, err := c.saveCustomFeed(CustomFeed{Name: "Feed", Filter: CustomFeedFilter{SourceID: "feed"}})
	if err != nil {
		t.Fatal(err)
	}
	w := curation.Workspace{Brief: curation.Brief{Samples: []string{"style_sample_abc"}}, Name: "Test", Goal: "our goal", Feed: f.ID}
	if err = c.post("/api/workspaces", w, &w); err != nil {
		t.Fatal(err)
	}
	other := w
	other.ID = 0
	other.Name = "Other"
	other.Brief.Groups = []string{"Other"}
	other, err = db.SaveWorkspace(other)
	if err != nil {
		t.Fatal(err)
	}
	if inc, _, err := db.WorkspaceSources(other.ID); err != nil || len(inc) != 0 {
		t.Fatal("feed widened collection", err)
	}
	var blank curation.Result
	if err = c.post(fmt.Sprintf("/api/workspaces/%d/drafts", other.ID), nil, &blank); err != nil || !blank.IsDraft() {
		t.Fatal("blank", err)
	}
	otherPath := fmt.Sprintf("/api/workspaces/%d/edit", other.ID)
	changeDraft := curation.DraftEdit{ID: blank.ID, Draft: "keep this"}
	if err = c.post(otherPath, changeDraft, &blank); err != nil {
		t.Fatal(err)
	}
	trash := true
	move := curation.DraftEdit{ID: blank.ID, Revision: blank.Revision, Trash: &trash}
	if err = c.post(otherPath, move, &blank); err != nil || !blank.Trashed || blank.Draft != "keep this" {
		t.Fatal("trash", err)
	}
	if err = c.post(otherPath, changeDraft, &blank); err == nil {
		t.Fatal("stale update accepted")
	}
	trash = false
	move.Revision = blank.Revision
	blank = curation.Result{}
	if err = c.post(otherPath, move, &blank); err != nil || blank.Trashed || blank.Draft != "keep this" {
		t.Fatal("restore", err)
	}
	var preview struct{ Items, Sources int }
	scope := w
	scope.Brief.Groups = []string{"Other"}
	if err = c.post("/api/workspaces/preview", scope, &preview); err != nil || preview.Items != 0 {
		t.Fatal("scope leaked", preview, err)
	}
	if err = c.post("/api/workspaces/preview", w, &preview); err != nil || preview.Items != 2 || preview.Sources != 1 {
		t.Fatal("preview mismatch", preview, err)
	}
	notePath := fmt.Sprintf("/api/workspaces/%d/notes", w.ID)
	if err = c.post(notePath, map[string]any{"item": id, "body": "my test"}, nil); err != nil {
		t.Fatal(err)
	}
	fresh, err := c.readDesk(w.ID, false)
	if err != nil || fresh.notes[id] == nil || fresh.notes[id].body != "my test" {
		t.Fatal("missing note", err)
	}
	if err = c.post(notePath, map[string]any{"item": id, "body": ""}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = c.readDesk(w.ID, false); err != nil {
		t.Fatal(err)
	}
	if runs, err := db.WorkspaceRuns(w.ID, w.Scope()); err != nil || len(runs) != 0 {
		t.Fatal("opening a workspace persisted a snapshot", err)
	}
	d, err := c.deskData(w.ID)
	if err != nil || len(d.topics) != 2 || d.topics[1].quality != 0 || d.topics[0].items[0].ID != id || d.topics[0].quality != 22 {
		t.Fatalf("load %v, count %d", err, d.count)
	}
	if len(d.runs) != 1 || d.runs[0].Groups[0].Rank != 1 || d.runs[0].Groups[0].IDs[0] != id {
		t.Fatal("missing first snapshot")
	}
	if err = c.post(fmt.Sprintf("/api/workspaces/%d/state", w.ID), curation.TopicUpdate{IDs: []int64{id}, State: "adopted"}, nil); err != nil {
		t.Fatal(err)
	}
	d, err = c.deskData(w.ID)
	if err != nil || len(d.runs) != 1 || d.topics[0].status != "adopted" {
		t.Fatal("lost status or redundant snapshot", err)
	}
	if _, err = db.InsertScrapedItem(sqlite.ScrapedItem{SourceID: "feed", URL: "https://example.com/3", Title: "Another topic", FetchedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	d, err = c.deskData(w.ID)
	if err != nil || len(d.runs) != 2 || d.runs[0].Count != 3 || d.topics[0].comparison == nil {
		t.Fatal("snapshot comparison failed", err)
	}
	g := curation.Generation{WorkspaceID: w.ID, ItemIDs: []int64{id}, Format: "post"}
	var result curation.Result
	if err = c.postLong("/api/workspaces/generate", g, &result); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"first question", "follow up"} {
		req := g
		req.Format = "chat"
		req.Question = q
		if err = c.postLong("/api/workspaces/generate", req, &result); err != nil || result.Question != q {
			t.Fatal("chat", err)
		}
	}
	req := g
	req.Format = "needs"
	req.Comments = "example comment"
	if err = c.postLong("/api/workspaces/generate", req, &result); err != nil || result.Format != "needs" {
		t.Fatal("needs", err)
	}
	for _, format := range []string{"ideas", "article"} {
		req := g
		req.Format = format
		var out curation.Result
		if err = c.postLong("/api/workspaces/generate", req, &out); err != nil || out.Format != format {
			t.Fatal(format, err)
		}
		if format == "ideas" && (len(out.Pitches) != 1 || out.Pitches[0].ItemID != id) {
			t.Fatal("missing cited pitch")
		}
	}
	d, err = c.deskData(w.ID)
	if err != nil || d.results[0].ID == 0 {
		t.Fatal("missing result ID", err)
	}
	change := curation.DraftEdit{ID: d.results[0].ID, Title: "edited", Draft: "new body", Link: "javascript:bad"}
	path := fmt.Sprintf("/api/workspaces/%d/edit", w.ID)
	if c.post(path, change, nil) == nil {
		t.Fatal("unsafe URL accepted")
	}
	change.Link = "https://example.org/published"
	var saved curation.Result
	if err = c.post(path, change, &saved); err != nil || saved.Revision != 1 || saved.PublishedAt == nil {
		t.Fatal("publish failed", err)
	}
	if c.post(path, change, nil) == nil {
		t.Fatal("stale edit accepted")
	}
	if c.post(fmt.Sprintf("/api/workspaces/%d/edit", w.ID+1), change, nil) == nil {
		t.Fatal("wrong workspace")
	}
	if !styleSeen {
		t.Fatal("missing writing style")
	}
	change.Revision = saved.Revision
	change.Feedback = &curation.Metrics{Views: 123, Likes: 8}
	if err = c.post(path, change, &saved); err != nil || len(saved.Records) != 1 || saved.Records[0].Metrics.Views != 123 {
		t.Fatal("missing publication history", err)
	}
	w.Archived = true
	if err = c.post("/api/workspaces", w, &w); err != nil {
		t.Fatal(err)
	}
	d, err = NewClient(server.URL).deskData(w.ID)
	if err != nil || !d.history || len(d.results) != 6 || len(d.results[0].Records) != 1 || d.results[0].Evidence[0].ID != id || d.results[0].Draft != "new body" || d.results[0].Link != change.Link || d.results[0].ID != change.ID {
		t.Fatalf("missing saved result %v", err)
	}
	if c.post("/api/workspaces/generate", g, &result) == nil {
		t.Fatal("archived workspace allowed generation")
	}
	if err = db.WipeContent(); err != nil {
		t.Fatal(err)
	}
	d, err = c.deskData(w.ID)
	if err != nil || len(d.results) != 0 || d.active.ID != w.ID {
		t.Fatal("wipe failed")
	}
}

func TestWorkspaceNarrow(t *testing.T) {
	a := fixtureApp()
	a.reader.Open = false
	a.view = "workspace"
	w := curation.Workspace{ID: 1, Name: "Test"}
	a.desk = workspaceState{active: w, list: []curation.Workspace{w}, topics: rankTopics(a.items, time.Now()), updated: time.Now()}
	tester := ui.NewTester(a.View, 860, 760)
	tester.Frame()
	if err := tester.Click(a.desk.topics[1].items[0].Title); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("写短帖") {
		t.Fatal("missing compact detail")
	}
	if err := tester.Click("返回列表"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if a.desk.detail {
		t.Fatal("failed to return to list")
	}
}

func TestWorkspaceComparisonAndComments(t *testing.T) {
	d := workspaceState{runs: []curation.Snapshot{{}, {Groups: []curation.TopicSample{{IDs: []int64{1}, Sources: 1}}}}, topics: []deskTopic{{items: []Item{{ID: 2}, {ID: 1}}, sources: 2}, {items: []Item{{ID: 3}}}}}
	d.applySamples(map[int64]string{1: "ignored"})
	if d.topics[0].comparison == nil || d.topics[1].comparison != nil || d.topics[0].status != "ignored" {
		t.Fatal("lead replacement lost status or baseline")
	}
	if ids := d.chatIDs(); len(ids) != 1 || ids[0] != 3 {
		t.Fatal("ignored topic used")
	}
	d.stage = 4
	if len(d.visible()) != 1 || d.visible()[0] != 0 {
		t.Fatal("status filter")
	}
	link := redditThreadURL(deskTopic{items: []Item{{URL: "https://notreddit.com/r/go/comments/1"}, {URL: "https://www.reddit.com/r/go/comments/2/?ref=a"}}})
	if link != "https://www.reddit.com/r/go/comments/2/" {
		t.Fatal(link)
	}
	lines := commentLines([]deskComment{{Body: "a\nb", Replies: []deskComment{{Body: "[deleted]"}, {Body: "nested"}}}})
	if lines != "a b\nnested" {
		t.Fatal(lines)
	}
}

func TestWorkspacePanels(t *testing.T) {
	a := fixtureApp()
	a.reader.Open = false
	a.view = "workspace"
	w := curation.Workspace{ID: 1, Name: "每周选题", Goal: "面向开发者的工具实战教程", DailyAt: "08:30"}
	now := time.Now()
	it := a.items[0]
	it.ID = 1000
	it.SourceID = "other"
	it.OriginSource = "开发者周刊"
	it.URL = "https://www.reddit.com/r/go/comments/2/"
	items := append([]Item{it}, a.items...)
	groups := []curation.TopicSample{{IDs: []int64{1}, Sources: 1, Title: it.Title, Rank: 1}}
	a.desk = workspaceState{active: w, list: []curation.Workspace{w}, count: len(items), topics: rankTopics(items, now), updated: now, runs: []curation.Snapshot{{At: now, Count: len(items), Trigger: "scheduled", Groups: groups}, {At: now.Add(-24 * time.Hour), Count: 1, Groups: groups}}}
	a.desk.applySamples(map[int64]string{1: "adopted"})
	tt := ui.NewTester(a.View, 1280, 870)
	tt.Frame()
	save := func(name string) {
		if dir := os.Getenv("GRABBY_UI_SHOTS"); dir != "" {
			f, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err = png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
	}
	save("workspace-p1")
	if err := tt.Click("全部话题"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Font metrics can put the comment button below the detail scroll viewport.
	reason, ok := tt.Find("推荐理由")
	if !ok {
		t.Fatal("missing 推荐理由")
	}
	tt.Scroll(reason.Center(), 0, 160)
	tt.Frame()
	for _, step := range [][2]string{
		{"评论需求", "读取 Reddit 评论"},
		{"AI 讨论", "提问"},
		{"4. 数据与配置", "工作台数据源"},
		{"运行与日志", "定时快照"},
		{"1. 发现选题", "写短帖"},
	} {
		if err := tt.Click(step[0]); err != nil {
			t.Fatal(step[0], err)
		}
		tt.Frame()
		if !strings.Contains(strings.Join(tt.Texts(), " "), step[1]) {
			t.Fatal("missing", step[1])
		}
		if step[0] == "评论需求" {
			save("comments")
		}
	}
}

func rankTopics(items []Item, now time.Time) []deskTopic {
	var records []sqlite.ScrapedItemWithAI
	for _, it := range items {
		records = append(records, sqlite.ScrapedItemWithAI{ScrapedItem: sqlite.ScrapedItem{ID: it.ID, SourceID: it.SourceID, OriginSource: it.OriginSource, Title: it.Title, URL: it.URL, FetchedAt: it.FetchedAt, PublishedAt: it.PublishedAt}, QualityScore: it.QualityScore})
	}
	return deskTopics(items, workspace.Rank(records, now))
}

func TestWorkspaceRefreshDue(t *testing.T) {
	at := time.Date(2026, 12, 13, 8, 30, 0, 0, time.Local)
	d := workspaceState{active: curation.Workspace{DailyAt: "08:30"}, updated: at.Add(-time.Hour)}
	if d.refreshDue(at.Add(-time.Second)) || !d.refreshDue(at.Add(time.Minute)) {
		t.Fatal("wrong local refresh time")
	}
	d.editing = true
	if d.refreshDue(at.Add(time.Minute)) {
		t.Fatal("editor would be replaced")
	}
	d.editing = false
	d.updated = at.Add(time.Second)
	if d.refreshDue(at.Add(time.Minute)) {
		t.Fatal("unnecessary second refresh")
	}
}

func TestEditorialDesk(t *testing.T) {
	a := fixtureApp()
	a.reader.Open = false
	a.view = "workspace"
	a.stats.SourceCategories = []string{"AI", "体育", "最新工具"}
	w := newEditorialDesk()
	w.ID = 1
	w.Name = "AI 工具日报"
	w.Goal = "AI 工具实测 · 开源 · Agent 搭建"
	w.Brief.Accounts = "@demo"
	w.Brief.Groups = []string{"AI", "最新工具"}
	now := time.Now()
	var items []Item
	for i, title := range []string{"开源字幕工具支持离线识别和双语导出", "用 Agent 自动整理会议纪要", "视频工作流新增逐帧编辑", "零基础搭建本地知识库", "让代码助手读懂项目文档", "一键清理播客背景噪声", "浏览器插件自动生成网页摘要"} {
		host := []string{"x.com", "youtube.com", "tiktok.com", "reddit.com", "github.com", "xiaohongshu.com", "douyin.com"}[i]
		items = append(items, Item{ID: int64(i + 1), SourceID: host, OriginSource: host, URL: "https://" + host + "/demo", Title: title, FetchedAt: now.Add(-time.Duration(i+1) * time.Hour), QualityScore: 10 - i, Metadata: curation.PublicMetrics(`{"author":"demo","view_count":12800}`)})
	}
	a.desk = workspaceState{active: w, list: []curation.Workspace{w}, topics: rankTopics(items, now), updated: now, count: len(items), results: []curation.Result{{Format: "ideas", Goal: w.Goal, Feed: w.Scope(), Pitches: []curation.Pitch{{ItemID: 1, Title: "离线做双语字幕，普通笔记本够用吗？", Reason: "新版本支持离线识别和双语导出。可以用一段访谈核对识别准确率和耗时。", Format: "article", Angles: []string{"实测中文和英文混说时的识别效果", "对比本地与在线转写的耗时", "从导入视频到导出双语字幕"}, Hook: "断开网络，一段十分钟的访谈能多快做完字幕？"}}}}}
	tt := ui.NewTester(a.View, 1550, 1050)
	tt.Frame()
	if dir := os.Getenv("GRABBY_UI_SHOTS"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "editorial.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click("4. 数据与配置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("关注范围与目标"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if dir := os.Getenv("GRABBY_UI_SHOTS"); dir != "" {
		if f, err := os.Create(filepath.Join(dir, "setup-config.png")); err == nil {
			_ = png.Encode(f, tt.Image())
			f.Close()
		}
	}
	if err := tt.Click("套用 AI 工具预设"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if strings.Join(a.desk.draft.Brief.Groups, ",") != "AI,最新工具" || a.desk.draft.Brief.Include == "" {
		t.Fatal("preset failed")
	}
}

func TestDailyWorkflow(t *testing.T) {
	now := time.Now()
	w := newEditorialDesk()
	w.ID = 1
	w.Name = "每日创作"
	d := workspaceState{active: w, list: []curation.Workspace{w}, updated: now, results: []curation.Result{{ID: 1, Title: "离线字幕工具使用指南", Format: "article", Platform: "公众号", Draft: "打开一段访谈，试试离线识别。", Created: now.Add(-time.Hour), Evidence: []curation.Evidence{{ID: 1, URL: "https://example.org/a", Title: "工具发布"}}}}}
	for i := 1; i <= 9; i++ {
		d.topics = append(d.topics, deskTopic{items: []Item{{ID: int64(i), Title: fmt.Sprint(i)}}, score: 100 - i})
	}
	d.topics[1].items[0].URL = "https://example.org/a"
	d.topics[2].status = "ignored"
	if picks := d.dailyPicks(); len(picks) != 5 || picks[0] != 3 {
		t.Fatal(picks)
	}
	d.topics[0].items = append(d.topics[0].items, Item{ID: 11, Title: "新增功能", PublishedAt: &now})
	if d.dailyPicks()[0] != 0 || d.candidates()[0] != 11 {
		t.Fatal("follow-up missing")
	}
	a := fixtureApp()
	a.view = "workspace"
	a.reader.Open = false
	a.desk = d
	tt := ui.NewTester(a.View, 1350, 960)
	tt.Frame()
	if err := tt.Click("2. 创作工坊"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if dir := os.Getenv("GRABBY_UI_SHOTS"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "writing.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click("稿件正文"); err != nil {
		t.Fatal(err)
	}
	tt.Type("jsx")
	tt.Frame()
	if !strings.Contains(a.desk.results[0].Draft, "jsx") || !a.desk.savingDrafts() {
		t.Fatal("draft typing did not queue save")
	}
	a.desk.saves[1].timer.Stop()
}

func TestPerformanceView(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sample.md")
	if err := os.WriteFile(p, []byte(strings.Repeat("写作", 900)), 0600); err != nil {
		t.Fatal(err)
	}
	if text, err := readSample(p); err != nil || len([]rune(text)) != 1200 {
		t.Fatal(err)
	}
	now := time.Now()
	w := newEditorialDesk()
	w.ID = 1
	w.Name = "AI 工具日报"
	w.Brief.Accounts = "@demo"
	a := fixtureApp()
	a.view = "workspace"
	a.reader.Open = false
	a.desk = workspaceState{active: w, list: []curation.Workspace{w}, results: []curation.Result{{ID: 1, Title: "离线字幕工具实测", Draft: "离线识别适合哪些场景？", Platform: "X", Format: "post", Link: "https://example.org/post", Created: now, PublishedAt: &now, Records: []curation.Observation{{At: now, Metrics: curation.Metrics{Views: 1680, Likes: 60, Saves: 35, Replies: 14}}, {At: now.Add(-time.Hour), Metrics: curation.Metrics{Views: 820, Likes: 22, Saves: 8, Replies: 7}}}}}}
	a.desk.setTab("published")
	tt := ui.NewTester(a.View, 1450, 1100)
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), " "), "+860") {
		t.Fatal("missing feedback delta")
	}
	if dir := os.Getenv("GRABBY_UI_SHOTS"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "performance.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click("1. 发现选题"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("对标动态"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.desk.weekly {
		t.Fatal("missing weekly view")
	}
}

func TestQuickBudgetAndTopicNotes(t *testing.T) {
	d := workspaceState{quickCost: "0.01"}
	if _, ok := d.quickBudget("x"); ok {
		t.Fatal("missing confirmation")
	}
	d.quickPaid = true
	if cost, ok := d.quickBudget("youtube"); !ok || cost != "0" {
		t.Fatal("free source inherited budget")
	}
	if cost, ok := d.quickBudget("x"); !ok || cost != "0.01" {
		t.Fatal("paid budget lost")
	}
	for _, v := range []string{"", "0", "0.0000001", "NaN", "-1", "1e6"} {
		d.quickCost = v
		if _, ok := d.quickBudget("douyin"); ok {
			t.Fatal(v)
		}
	}
	_, n := d.noteFor(deskTopic{items: []Item{{ID: 1}}})
	n.body = "original"
	_, other := d.noteFor(deskTopic{items: []Item{{ID: 3}}})
	other.body = "separate"
	if _, back := d.noteFor(deskTopic{items: []Item{{ID: 2}, {ID: 1}}}); back.body != "original" {
		t.Fatal("lost after regroup")
	}
}

func TestTopicActionSelectionAndUndo(t *testing.T) {
	d := workspaceState{selected: 1, topics: []deskTopic{{score: 20, items: []Item{{ID: 1}}}, {score: 10, items: []Item{{ID: 2}}}}}
	d.applyTopicChange(topicChange{ids: []int64{2}, after: "adopted"}, false)
	if d.selected != 0 || d.dailyPicks()[d.selected] != 1 {
		t.Fatal("adoption changed focus")
	}
	d.applyTopicChange(topicChange{ids: []int64{2}, before: "adopted", after: "ignored"}, false)
	if d.undoTopic == nil || len(d.dailyPicks()) != 1 {
		t.Fatal("missing undo")
	}
	d.applyTopicChange(*d.undoTopic, true)
	if d.undoTopic != nil || d.topics[1].status != "adopted" || d.dailyPicks()[d.selected] != 1 {
		t.Fatal("undo failed")
	}
	d.allTopics = true
	d.stage = 2
	d.applyTopicChange(topicChange{ids: []int64{2}, before: "adopted", after: ""}, false)
	if d.undoTopic == nil || len(d.visible()) != 0 {
		t.Fatal("filtered action must be reversible")
	}
}

func TestTopicStageNavigation(t *testing.T) {
	d := workspaceState{allTopics: true, selected: 2, topics: []deskTopic{
		{items: []Item{{ID: 1}}}, {status: "adopted", items: []Item{{ID: 2}}}, {status: "adopted", items: []Item{{ID: 3}}}, {status: "ignored", items: []Item{{ID: 4}}}}}
	d.openStage(2)
	if d.selected != 1 || len(d.visible()) != 2 {
		t.Fatal("lost selected topic")
	}
	d.platform = "X"
	d.onlyIdeas = true
	d.filter = 4
	d.openStage(4)
	if got := d.visible(); len(got) != 1 || got[0] != 3 {
		t.Fatal("ignored topic hidden", got)
	}
	d.applyTopicChange(topicChange{ids: []int64{4}, before: "ignored"}, false)
	if len(d.visible()) != 0 || d.undoTopic == nil {
		t.Fatal("restore missing undo")
	}
	d.openStage(0)
	if len(d.visible()) != 4 {
		t.Fatal("restored topic missing")
	}
}

func TestFreshRecommendations(t *testing.T) {
	now := time.Now()
	d := workspaceState{updated: now, topics: []deskTopic{
		{score: 20, firstPublished: now.Add(-48 * time.Hour), latest: now, items: []Item{{ID: 1}}, growth: []curation.Growth{{Hours: 6, Delta: 900}, {Hours: 1, Delta: 0}}},
		{score: 65, firstPublished: now.Add(-2 * time.Hour), items: []Item{{ID: 2}, {ID: 3}}, platforms: []string{"X", "YouTube"}, momentum: 10, growth: []curation.Growth{{Hours: 1, Delta: 100, ItemID: 3}}},
	}, results: []curation.Result{{Format: "ideas", Created: now, Pitches: []curation.Pitch{{ItemID: 1, Title: "previous idea"}}}}}
	if d.dailyPicks()[0] != 1 || d.candidates()[0] != 3 {
		t.Fatal("old pitch beat fresh evidence")
	}
	for _, f := range []int{1, 7, 9} {
		d.filter = f
		if got := d.visible(); len(got) != 1 || got[0] != 1 {
			t.Fatal("incorrect signal filter", f, got)
		}
	}
	d.results[0].Created = now.Add(-25 * time.Hour)
	if d.pitch(d.topics[0]) != nil {
		t.Fatal("stale pitch still promoted")
	}
}

func TestWorkspaceFixedNavigation(t *testing.T) {
	for _, width := range []int{860, 1280, 1550} {
		a := fixtureApp()
		a.reader.Open = false
		a.view = "workspace"
		w := curation.Workspace{ID: 1, Name: "Test"}
		a.desk = workspaceState{active: w, list: []curation.Workspace{w}, topics: rankTopics(a.items, time.Now()), updated: time.Now()}
		tt := ui.NewTester(a.View, float32(width), 870)
		tt.Frame()
		labels := []string{"1. 发现选题", "2. 创作工坊", "3. 发布复盘", "4. 数据与配置"}
		positions := map[string]ui.Rect{}
		for _, label := range labels {
			rect, ok := tt.Find(label)
			if !ok {
				t.Fatal("missing menu", label)
			}
			positions[label] = rect
		}
		for _, label := range labels {
			if err := tt.Click(label); err != nil {
				t.Fatal(width, label, err)
			}
			tt.Frame()
			for name, initial := range positions {
				if rect, ok := tt.Find(name); !ok || rect != initial {
					t.Fatal(width, label, name, initial, rect)
				}
			}
		}
	}
}

func TestWorkspaceOnboardingAndChecklist(t *testing.T) {
	a := fixtureApp()
	a.reader.Open = false
	a.view = "workspace"
	a.desk = workspaceState{}
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Frame()
	if !tt.HasText("欢迎来到创作工作台") {
		t.Fatal("missing welcome screen")
	}
	if dir := os.Getenv("GRABBY_UI_SHOTS"); dir != "" {
		if f, err := os.Create(filepath.Join(dir, "welcome.png")); err == nil {
			_ = png.Encode(f, tt.Image())
			f.Close()
		}
	}
	a.desk.onboardGoal = "AI 工具与实战工作流"
	a.desk.onboardAudience = "开发者"
	a.desk.onboardPlatform = "小红书"
	tt.Frame()
	if err := tt.Click("更多设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.desk.editing || a.desk.draft.Name == "" || a.desk.draft.Brief.Platform != "小红书" {
		t.Fatal("onboarding did not open prefilled editor")
	}

	// Empty workspace checklist when workspace exists with 0 topics
	w := newEditorialDesk()
	w.ID = 1
	w.Name = "AI 工具日报"
	a.desk = workspaceState{active: w, list: []curation.Workspace{w}, updated: time.Now()}
	tt2 := ui.NewTester(a.View, 1280, 820)
	tt2.Frame()
	if !tt2.HasText("3 步开启你的创作工作台") {
		t.Fatal("missing 3-step checklist")
	}
	if dir := os.Getenv("GRABBY_UI_SHOTS"); dir != "" {
		if f, err := os.Create(filepath.Join(dir, "checklist.png")); err == nil {
			_ = png.Encode(f, tt2.Image())
			f.Close()
		}
	}
}

func TestDeskPageMemory(t *testing.T) {
	d := workspaceState{topics: []deskTopic{{items: []Item{{ID: 1}}, status: "adopted"}, {items: []Item{{ID: 2}}, status: "adopted"}}, selected: 1, results: []curation.Result{{ID: 10, Format: "post"}, {ID: 11, Format: "post"}}}
	d.navigate("topics")
	if d.selected != 1 {
		t.Fatal("first visit lost selected topic")
	}
	d.stage = 2
	d.filter = 5
	d.detail = true
	d.navigate("history")
	d.output = 1
	d.navigate("chat")
	d.results = append([]curation.Result{{ID: 12, Format: "post"}}, d.results...)
	d.topics[0], d.topics[1] = d.topics[1], d.topics[0]
	d.navigate("topics")
	if d.stage != 2 || d.filter != 5 || d.selected != 0 || !d.detail {
		t.Fatal("lost topic or filter after reorder")
	}
	d.navigate("history")
	if d.output != 2 {
		t.Fatal("lost draft after background result")
	}
	d.navigate("today")
	if d.stage != 0 || d.filter != 0 || d.selected != 0 {
		t.Fatal("topic filters leaked into today")
	}
}
