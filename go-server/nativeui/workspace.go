package nativeui

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"

	"go-server/internal/application/workspace"
	"go-server/internal/domain/curation"
)

type workspaceState struct {
	pages                              map[string]deskPosition
	docs                               map[int64]*richtext.Document
	sourceSort                         *ui.Signal[ui.SortOrder]
	creatorSort                        *ui.Signal[ui.SortOrder]
	creators                           []curation.CreatorSummary
	creatorPlatform                    string
	marking                            bool
	undoTopic                          *topicChange
	trash, managing                    bool
	weekly                             bool
	benchmarks                         []Item
	allTopics, published, archiveView  bool
	target                             string
	tone                               string
	templateID                         string
	templates                          []curation.PostTemplate
	cardMode                           bool
	cards                              map[int64][]curation.DraftCard
	saves                              map[int64]*draftSave
	platform                           string
	onlyIdeas                          bool
	angle                              string
	angleID                            int64
	notes                              map[int64]*topicNote
	advanced, scopeAdvanced, quickPaid bool
	setupTab                           string // "", "sources", "config", "ops", "audit"
	audit                              *curation.SelectionAudit
	auditLoading                       bool
	auditErr                           string
	auditFilter                        string
	auditSaving                        bool
	mergeTargetID                      int64
	onboardGoal                        string
	onboardAudience                    string
	onboardPlatform                    string
	previewKey, previewText, quickCost string
	previewTimer                       *time.Timer
	readyID                            int64
	seq                                int
	busy, editing, history, detail     bool
	collecting, clustering             bool
	generating                         bool
	clusteredCount                     int
	activity                           workspace.ActivitySnapshot
	showActivity                       bool
	pollingActivity                    bool
	statusNote                         string
	collectSummary                     string
	showSources                        bool
	addingSource                       bool
	quickMode, quickQuery, quickName   string
	quickKey, quickSchedule            string
	sources                            []curation.WorkspaceSourceStatus
	suggestedSources                   []curation.WorkspaceSourceStatus
	allSources                         []Source
	active, draft                      curation.Workspace
	list                               []curation.Workspace
	feeds                              []CustomFeed
	topics                             []deskTopic
	results                            []curation.Result
	selected, filter, format, output   int
	count                              int
	err                                string
	updated                            time.Time
	runs                               []curation.Snapshot
	chat, showRuns, showComments       bool
	stage                              int
	question, comments                 string
	commentTopic                       int64
	dailyBoards                        []curation.DailyBoard
	persistentTopics                   []curation.PersistentTopic
	freshness                          *curation.DataFreshness
	historyDay                         string
	showRules                          bool
	syncing                            bool
	lastSyncWS                         int64
	lastSyncAt                         time.Time
	// visibleLimit caps how many topic cards "All topics" builds per render;
	// the rest load on demand so hundreds of topics don't freeze the UI.
	visibleLimit int
	// metrics memoizes parsed item metadata by metadata+URL so render loops
	// (platform cards, editorial rows, benchmark lists) avoid re-parsing JSON
	// and URLs for every topic on every frame.
	metrics map[string]curation.Metrics
	// dailyPicks cache keyed by a fingerprint of topics/results state.
	picksKey   uint64
	picksValid bool
	picksCache []int
}

// readMetrics parses an item's metrics once per distinct metadata/URL pair.
func (d *workspaceState) readMetrics(it Item) curation.Metrics {
	key := it.Metadata + "\x00" + it.URL
	if m, ok := d.metrics[key]; ok {
		return m
	}
	m := curation.ReadMetrics(it.Metadata, it.URL)
	if d.metrics == nil {
		d.metrics = make(map[string]curation.Metrics, 64)
	}
	d.metrics[key] = m
	return m
}

type deskTopic struct {
	awaitingSample                                       bool
	firstPublished                                       time.Time
	estimated, accelerating                              bool
	platforms, risingPlatforms                           []string
	sourceScore, crossScore                              int
	growth                                               []curation.Growth
	momentum                                             int
	engagement                                           int
	velocity                                             int
	boost                                                int
	items                                                []Item
	sources, independentSources, score, quality, recency int
	rawQuality                                           int
	primaryPlatform                                      string
	noise                                                bool
	starred                                              bool
	latest                                               time.Time
	status                                               string
	comparison                                           *curation.TopicSample
	rank                                                 int
}

func deskTopics(items []Item, groups []curation.TopicSample) []deskTopic {
	byID := map[int64]Item{}
	for _, it := range items {
		byID[it.ID] = it
	}
	var topics []deskTopic
	for _, g := range groups {
		t := deskTopic{awaitingSample: g.AwaitingSample, firstPublished: g.FirstPublished, estimated: g.Estimated, accelerating: g.Accelerating, platforms: g.Platforms, risingPlatforms: g.RisingPlatforms, sourceScore: g.SourceScore, crossScore: g.CrossScore, growth: g.Growth, momentum: g.Momentum, engagement: g.Engagement, velocity: g.Velocity, boost: g.Boost, rank: g.Rank, latest: g.Latest, quality: g.Quality, rawQuality: g.RawQuality, primaryPlatform: g.PrimaryPlatform, noise: g.Noise, recency: g.Recency, sources: g.Sources, independentSources: g.IndependentSources, score: g.Score}
		for _, id := range g.IDs {
			if it, ok := byID[id]; ok {
				t.items = append(t.items, it)
				t.starred = t.starred || it.Starred != 0
			}
		}
		if len(t.items) > 0 {
			topics = append(topics, t)
		}
	}
	return topics
}

func (t deskTopic) independent() int {
	if t.independentSources > 0 {
		return t.independentSources
	}
	return t.sources
}

func (s *workspaceState) hasDrafts() bool {
	for _, r := range s.results {
		if r.IsDraft() && !r.Trashed {
			return true
		}
	}
	return false
}

func (s *workspaceState) freshHome() bool {
	return !s.allTopics && !s.history && !s.active.Archived && !s.hasDrafts() && strings.TrimSpace(s.active.Brief.Platform) != ""
}

func (s *workspaceState) visible() []int {
	var out []int
	for i, t := range s.topics {
		if s.stage == 0 && t.status == "ignored" || s.platform != "" && !s.onPlatform(t, s.platform) || s.onlyIdeas && s.pitch(t) == nil {
			continue
		}
		if s.filter == 1 && !t.rising() || s.filter == 2 && t.sources < 2 || s.filter == 3 && t.boost == 0 || s.filter == 4 && s.written(t) || s.filter == 6 && !t.starred || s.filter == 7 && len(t.platforms) < 2 || s.filter == 8 && !t.accelerating || s.filter == 9 && !s.newTopic(t) {
			continue
		}
		if s.stage > 0 && t.status != deskStatuses[s.stage-1] {
			continue
		}
		out = append(out, i)
	}
	if s.filter == 5 {
		sort.SliceStable(out, func(i, j int) bool { return s.topics[out[i]].latest.After(s.topics[out[j]].latest) })
	}
	return out
}

func (c *Client) deskData(id int64) (workspaceState, error) { return c.readDesk(id, true) }
func (c *Client) readDesk(id int64, refresh bool) (workspaceState, error) {
	var s workspaceState
	if err := c.get("/api/workspaces", &s.list); err != nil {
		return s, err
	}
	feeds, err := c.listCustomFeeds()
	if err != nil {
		return s, err
	}
	s.feeds = feeds
	if srcs, serr := c.sources(); serr == nil {
		s.allSources = srcs
	}
	if len(s.list) == 0 {
		s.draft = newEditorialDesk()
		return s, nil
	}
	s.active = s.list[0]
	for _, w := range s.list {
		if w.ID == id {
			s.active = w
		}
	}
	if err = c.get(fmt.Sprintf("/api/workspaces/%d/results", s.active.ID), &s.results); err != nil {
		return s, err
	}
	_ = c.get(fmt.Sprintf("/api/workspaces/%d/templates", s.active.ID), &s.templates)
	if s.active.Archived {
		s.history = true
		return s, nil
	}
	var notes map[int64]string
	if err = c.get(fmt.Sprintf("/api/workspaces/%d/notes", s.active.ID), &notes); err != nil {
		return s, err
	}
	s.notes = map[int64]*topicNote{}
	for id, body := range notes {
		s.notes[id] = &topicNote{body: body}
	}
	var board struct {
		Benchmarks       []Item
		Items            []Item
		Runs             []curation.Snapshot
		States           map[int64]string
		Sources          []curation.WorkspaceSourceStatus
		SuggestedSources []curation.WorkspaceSourceStatus
		Creators         []curation.CreatorSummary  `json:"creators"`
		ClusteredCount   int                        `json:"clustered_count"`
		DailyBoards      []curation.DailyBoard      `json:"daily_boards"`
		PersistentTopics []curation.PersistentTopic `json:"persistent_topics"`
		Freshness        *curation.DataFreshness    `json:"freshness"`
	}
	path := fmt.Sprintf("/api/workspaces/%d/run", s.active.ID)
	if !refresh {
		path += "?view=1"
	}
	if err = c.post(path, nil, &board); err != nil {
		return s, err
	}
	s.benchmarks = board.Benchmarks
	s.sources = board.Sources
	s.suggestedSources = board.SuggestedSources
	s.creators = board.Creators
	s.clusteredCount = board.ClusteredCount
	s.dailyBoards = board.DailyBoards
	s.persistentTopics = board.PersistentTopics
	s.freshness = board.Freshness
	_ = c.get(fmt.Sprintf("/api/workspaces/%d/activity", s.active.ID), &s.activity)
	items := board.Items
	s.runs = board.Runs
	s.updated = time.Now()
	s.count = len(items)
	if len(s.runs) > 0 {
		s.topics = deskTopics(items, s.runs[0].Groups)
	}
	s.applySamples(board.States)
	return s, nil
}

// Do not replace an editor, a conversation or an unfinished comment import.
func (s *workspaceState) refreshDue(now time.Time) bool {
	if s.busy || s.weekly || s.editing || s.setupTab != "" || s.chat || s.history || s.showComments || s.err != "" || s.comments != "" || s.question != "" || s.updated.IsZero() || s.active.Archived {
		return false
	}
	clock, err := time.Parse("15:04", s.active.DailyAt)
	if err != nil {
		return false
	}
	at := time.Date(now.Year(), now.Month(), now.Day(), clock.Hour(), clock.Minute(), 0, 0, now.Location())
	return !now.Before(at.Add(5*time.Second)) && s.updated.Before(at)
}

func (a *App) loadDesk(id int64) { a.openDesk(id, false) }
func (a *App) openDesk(id int64, refresh bool) {
	s := &a.desk
	if s.savingDrafts() {
		a.notifyErr(tr("Wait for drafts to save."))
		return
	}
	s.seq++
	seq := s.seq
	s.busy = true
	s.err = ""
	a.reader.Open = false
	go func() {
		next, err := a.client.readDesk(id, refresh)
		a.post(func() {
			if s.seq != seq {
				return
			}
			if s.savingDrafts() {
				s.busy = false
				a.notifyErr(tr("Wait for drafts to save."))
				return
			}
			next.seq = seq
			if s.active.ID == id && id != 0 && s.active.Scope() == next.active.Scope() && s.active.Goal == next.active.Goal {
				if !next.active.Archived && !s.active.Archived {
					s.rememberPage()
					next.pages = s.pages
					next.restorePage(s.currentTab())
				}
				if s.active.ID == next.active.ID {
					next.target = s.target
				} else {
					next.target = next.active.Brief.Platform
				}
				next.tone = s.tone
				next.templateID = s.templateID
				next.cardMode = s.cardMode

				next.showSources = s.showSources
				next.showActivity = s.showActivity
				next.collectSummary = s.collectSummary
				next.format = s.format
				next.question = s.question
				next.readyID = s.readyID
				next.historyDay = s.historyDay
				next.lastSyncWS = s.lastSyncWS
				next.lastSyncAt = s.lastSyncAt
				for _, topic := range next.topics {
					if topic.items[0].ID == s.commentTopic {
						next.comments, next.commentTopic = s.comments, s.commentTopic
						break
					}
				}
			}
			if err != nil {
				next.err = err.Error()
			}
			*s = next
			if err == nil && s.currentTab() == "audit" && s.active.ID != 0 {
				a.loadSelectionAudit(s.active.ID)
			}
			if err == nil && !refresh && s.active.ID != 0 && !s.active.Archived {
				a.triggerBackgroundSync(s.active.ID, seq)
			}
		})
	}()
}

func (a *App) saveDesk(w curation.Workspace) {
	s := &a.desk
	if s.savingDrafts() {
		a.notifyErr(tr("Wait for drafts to save."))
		return
	}
	if s.busy {
		return
	}
	if w.Brief.Total() < 1 || w.Brief.Total() > 10 {
		a.notifyErr(tr("Choose 1 to 10 ideas."))
		return
	}
	if strings.TrimSpace(w.Name) == "" {
		a.notifyErr(tr("A name is required"))
		return
	}
	s.busy = true
	seq := s.seq
	go func() {
		var saved curation.Workspace
		err := a.client.post("/api/workspaces", w, &saved)
		a.post(func() {
			if s.seq != seq {
				return
			}
			s.busy = false
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			a.loadDesk(saved.ID)
		})
	}()
}

func (a *App) writeDesk(t deskTopic, format string) {
	d := &a.desk
	ids := t.ids()
	if _, fresh := d.coverage(t); fresh != 0 {
		for i, id := range ids {
			if id == fresh {
				ids[0], ids[i] = ids[i], ids[0]
				break
			}
		}
	}
	g := curation.Generation{Platform: orDefault(orDefault(d.target, d.active.Brief.Platform), "X"), Tone: d.tone, TemplateID: d.templateID, WorkspaceID: d.active.ID, Format: format, ItemIDs: ids[:min(8, len(ids))]}
	if p := d.pitch(t); p != nil {
		g.Angle = p.Title + " · " + p.Hook
	}
	if d.angleID == t.items[0].ID {
		g.Angle += " " + d.angle
	}
	_, n := d.noteFor(t)
	g.Notes = strings.TrimSpace(n.body)
	a.submitDesk(g)
}

func (a *App) submitDesk(g curation.Generation) {
	s := &a.desk
	if s.taskBusy() {
		a.notifyErr(tr("Wait for the current workspace task."))
		return
	}
	s.generating = true
	if g.Format == "ideas" {
		s.statusNote = tr("Generating ideas with AI…")
	} else if g.Format == "chat" {
		s.statusNote = tr("Asking AI…")
	} else if g.Format == "needs" {
		s.statusNote = tr("Extracting comment insights…")
	} else {
		s.statusNote = tr("Drafting with AI…")
	}
	seq := s.seq
	wsID := g.WorkspaceID
	a.startDeskActivityPoll(wsID, seq)
	go func() {
		var r curation.Result
		err := a.client.postLong("/api/workspaces/generate", g, &r)
		a.post(func() {
			if seq != s.seq {
				return
			}
			s.generating = false
			s.statusNote = ""
			a.refreshDeskActivity(wsID, seq)
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			if len(s.results) > 0 {
				s.output++
			}
			s.results = append([]curation.Result{r}, s.results...)
			if g.Format == "chat" {
				if s.question == g.Question {
					s.question = ""
				}
				return
			}
			if g.Format == "needs" && s.comments == g.Comments && len(g.ItemIDs) > 0 && s.commentTopic == g.ItemIDs[0] {
				s.comments = ""
			}
			if r.IsDraft() {
				if s.docs != nil {
					delete(s.docs, r.ID)
				}
				if s.cards != nil {
					delete(s.cards, r.ID)
				}
				s.readyID = 0
				s.navigate("history")
				s.output = 0
				s.detail = true
				a.notify(tr("Draft ready"))
				return
			}
			s.readyID = r.ID
			if g.Format == "ideas" {
				a.notify(tr("%d ideas saved", len(r.Pitches)))
			} else {
				a.notify(tr("Saved. Open when ready."))
			}
		})
	}()
}

func (a *App) rewriteDeskDraft(draftID int64, instruction, targetPlatform, targetFormat string) {
	d := &a.desk
	if d.taskBusy() || d.active.ID == 0 || draftID <= 0 {
		return
	}
	var current *curation.Result
	for i := range d.results {
		if d.results[i].ID == draftID {
			current = &d.results[i]
			break
		}
	}
	if current == nil {
		return
	}
	if st := d.saves[draftID]; st != nil && (st.pending || st.saving) {
		a.notifyErr(tr("Wait for drafts to save."))
		return
	}
	instruction = strings.TrimSpace(instruction)
	if instruction == "" {
		a.notifyErr(tr("Enter a rewrite instruction."))
		return
	}
	req := curation.RewriteRequest{
		ID:          current.ID,
		Revision:    current.Revision,
		Title:       current.Title,
		Draft:       current.Draft,
		Platform:    targetPlatform,
		Format:      targetFormat,
		Instruction: instruction,
	}
	d.generating = true
	d.statusNote = tr("Rewriting draft with AI…")
	seq := d.seq
	wsID := d.active.ID
	a.startDeskActivityPoll(wsID, seq)
	go func() {
		var saved curation.Result
		err := a.client.postLong(fmt.Sprintf("/api/workspaces/%d/rewrite", wsID), req, &saved)
		a.post(func() {
			if d.seq != seq {
				return
			}
			d.generating = false
			d.statusNote = ""
			a.refreshDeskActivity(wsID, seq)
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			for i := range d.results {
				if d.results[i].ID != draftID {
					continue
				}
				d.results[i] = saved
				break
			}
			if d.docs != nil {
				delete(d.docs, draftID)
			}
			if d.cards != nil {
				delete(d.cards, draftID)
			}
			if st := d.saves[draftID]; st != nil {
				st.failed = false
				st.conflict = false
				st.err = ""
				if targetPlatform == "" && instruction != "humanize" && instruction != "hook" && instruction != "shorter" && instruction != "fit" {
					st.rewrite = ""
				}
			}
			a.notify(tr("Draft rewritten"))
		})
	}()
}

func (a *App) rewriteDeskCard(draftID int64, cardIdx int, instruction string) {
	d := &a.desk
	if d.taskBusy() || d.active.ID == 0 || draftID <= 0 {
		return
	}
	var current *curation.Result
	for i := range d.results {
		if d.results[i].ID == draftID {
			current = &d.results[i]
			break
		}
	}
	if current == nil {
		return
	}
	if st := d.saves[draftID]; st != nil && (st.pending || st.saving) {
		a.notifyErr(tr("Wait for drafts to save."))
		return
	}
	instruction = strings.TrimSpace(instruction)
	if instruction == "" {
		instruction = "humanize"
	}
	cards := d.cardsFor(current)
	idx := cardIdx
	req := curation.RewriteRequest{
		ID:          current.ID,
		Revision:    current.Revision,
		Title:       current.Title,
		Draft:       current.Draft,
		Instruction: instruction,
		CardIndex:   &idx,
		Cards:       cards,
	}
	d.generating = true
	d.statusNote = tr("Rewriting card %d…", cardIdx+1)
	seq := d.seq
	wsID := d.active.ID
	go func() {
		var saved curation.Result
		err := a.client.postLong(fmt.Sprintf("/api/workspaces/%d/rewrite", wsID), req, &saved)
		a.post(func() {
			if d.seq != seq {
				return
			}
			d.generating = false
			d.statusNote = ""
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			for i := range d.results {
				if d.results[i].ID == draftID {
					d.results[i] = saved
					break
				}
			}
			if d.docs != nil {
				delete(d.docs, draftID)
			}
			if d.cards != nil {
				delete(d.cards, draftID)
			}
			a.notify(tr("Card rewritten"))
		})
	}()
}

func (a *App) extractTemplateFromItem(itemID int64, platform, format string) {
	d := &a.desk
	if d.taskBusy() || d.active.ID == 0 || itemID <= 0 {
		return
	}
	d.generating = true
	d.statusNote = tr("Extracting reusable template…")
	seq := d.seq
	wsID := d.active.ID
	go func() {
		var saved curation.PostTemplate
		err := a.client.postLong(fmt.Sprintf("/api/workspaces/%d/templates/extract", wsID), map[string]any{
			"item_id":  itemID,
			"platform": platform,
			"format":   format,
		}, &saved)
		a.post(func() {
			if d.seq != seq {
				return
			}
			d.generating = false
			d.statusNote = ""
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			d.templates = append([]curation.PostTemplate{saved}, d.templates...)
			d.target = saved.Platform
			d.templateID = saved.ID
			a.notify(tr("Template saved: %s", saved.Name))
		})
	}()
}

func (d *workspaceState) cardsFor(r *curation.Result) []curation.DraftCard {
	if d.cards == nil {
		d.cards = map[int64][]curation.DraftCard{}
	}
	if list, ok := d.cards[r.ID]; ok && len(list) > 0 {
		return list
	}
	plat := orDefault(r.Platform, "X")
	list := curation.SplitDraftCards(r.Title, r.Draft, plat, r.Format)
	d.cards[r.ID] = list
	return list
}

func (a *App) collectDesk() {
	d := &a.desk
	if d.taskBusy() || d.active.ID == 0 || d.active.Archived {
		return
	}
	d.collecting = true
	d.collectSummary = ""
	d.statusNote = tr("Collecting from bound sources…")
	id := d.active.ID
	seq := d.seq
	a.startDeskActivityPoll(id, seq)
	go func() {
		var resp struct {
			Results []curation.CollectSourceResult `json:"results"`
			Board   struct {
				Benchmarks       []Item
				Items            []Item
				Runs             []curation.Snapshot
				States           map[int64]string
				Sources          []curation.WorkspaceSourceStatus
				SuggestedSources []curation.WorkspaceSourceStatus
				Creators         []curation.CreatorSummary `json:"creators"`
				ClusteredCount   int                       `json:"clustered_count"`
			} `json:"board"`
		}
		err := a.client.postLong(fmt.Sprintf("/api/workspaces/%d/collect", id), nil, &resp)
		a.post(func() {
			if d.seq != seq {
				return
			}
			d.collecting = false
			d.statusNote = ""
			a.refreshDeskActivity(id, seq)
			if err != nil {
				a.notifyErr(err.Error())
				return
			}
			added, updated, failed, pending := 0, 0, 0, 0
			var firstErr string
			for _, r := range resp.Results {
				if r.Status == "pending" {
					pending++
				}
				added += r.Added
				updated += r.Updated
				if r.Error != "" || r.Status == "error" {
					failed++
					if firstErr == "" {
						firstErr = r.Name + ": " + orDefault(r.Error, r.Summary)
					}
				}
			}
			summary := tr("Collected %d sources · +%d new · %d updated", len(resp.Results), added, updated)
			if pending > 0 {
				summary += " · " + tr("%d pending, collect again to check", pending)
			}
			if failed > 0 {
				summary += " · " + tr("%d failed (%s)", failed, truncate(firstErr, 60))
			}
			d.collectSummary = summary
			d.benchmarks = resp.Board.Benchmarks
			d.sources = resp.Board.Sources
			d.suggestedSources = resp.Board.SuggestedSources
			d.creators = resp.Board.Creators
			d.clusteredCount = resp.Board.ClusteredCount
			d.runs = resp.Board.Runs
			d.updated = time.Now()
			d.count = len(resp.Board.Items)
			if len(d.runs) > 0 {
				d.topics = deskTopics(resp.Board.Items, d.runs[0].Groups)
			} else {
				d.topics = nil
			}
			d.applySamples(resp.Board.States)
			a.notify(summary)
		})
	}()
}

type clusterBoardPayload struct {
	Benchmarks       []Item
	Items            []Item
	Runs             []curation.Snapshot
	States           map[int64]string
	Sources          []curation.WorkspaceSourceStatus
	SuggestedSources []curation.WorkspaceSourceStatus
	Creators         []curation.CreatorSummary `json:"creators"`
	ClusteredCount   int                       `json:"clustered_count"`
}

type clusterResponse struct {
	Clustered      int                 `json:"clustered"`
	Remaining      int                 `json:"remaining"`
	Total          int                 `json:"total"`
	ClusteredTotal int                 `json:"clustered_total"`
	Topics         int                 `json:"topics"`
	Board          clusterBoardPayload `json:"board"`
}

func (d *workspaceState) applyClusterBoard(b clusterBoardPayload) int {
	before := len(d.topics)
	d.benchmarks = b.Benchmarks
	d.sources = b.Sources
	d.suggestedSources = b.SuggestedSources
	d.creators = b.Creators
	d.clusteredCount = b.ClusteredCount
	d.runs = b.Runs
	d.updated = time.Now()
	d.count = len(b.Items)
	if len(d.runs) > 0 {
		d.topics = deskTopics(b.Items, d.runs[0].Groups)
	} else {
		d.topics = nil
	}
	d.applySamples(b.States)
	return before
}

func (a *App) clusterDesk() {
	d := &a.desk
	if d.taskBusy() || d.active.ID == 0 || d.active.Archived {
		return
	}
	d.clustering = true
	d.statusNote = tr("Clustering topics with AI…")
	id := d.active.ID
	seq := d.seq
	beforeTopics := len(d.topics)
	a.startDeskActivityPoll(id, seq)
	go func() {
		totalClustered := 0
		applied := false
		var last clusterResponse
		for batch := 0; batch < 60; batch++ {
			var resp clusterResponse
			err := a.client.postLong(fmt.Sprintf("/api/workspaces/%d/cluster", id), nil, &resp)
			if err != nil {
				errCopy := err
				a.post(func() {
					if d.seq != seq {
						return
					}
					d.clustering = false
					d.statusNote = ""
					a.refreshDeskActivity(id, seq)
					a.notifyErr(errCopy.Error())
				})
				return
			}
			last = resp
			applied = true
			totalClustered += resp.Clustered
			batchResp := resp
			a.post(func() {
				if d.seq != seq {
					return
				}
				d.applyClusterBoard(batchResp.Board)
				if batchResp.Remaining > 0 {
					d.statusNote = tr("Clustering with AI: %d/%d grouped · %d remaining (up to 60 per batch, ~20-40s, 1 model call per batch)…", batchResp.ClusteredTotal, batchResp.Total, batchResp.Remaining)
				}
			})
			if resp.Remaining <= 0 || resp.Clustered == 0 {
				break
			}
		}
		a.post(func() {
			if d.seq != seq {
				return
			}
			d.clustering = false
			d.statusNote = ""
			a.refreshDeskActivity(id, seq)
			if !applied {
				return
			}
			d.applyClusterBoard(last.Board)
			if totalClustered == 0 {
				if last.Remaining > 0 {
					a.notify(tr("AI returned no new groups · %d items still ungrouped. Retry later.", last.Remaining))
				} else {
					a.notify(tr("All current items are already semantically clustered."))
				}
			} else if last.Remaining > 0 {
				a.notify(tr("Clustered %d new items · topics %d → %d · %d still ungrouped", totalClustered, beforeTopics, len(d.topics), last.Remaining))
			} else {
				a.notify(tr("Clustered %d new items · topics %d → %d", totalClustered, beforeTopics, len(d.topics)))
			}
		})
	}()
}

func (a *App) addSourceToDesk(sourceID string) {
	d := &a.desk
	if d.active.ID == 0 || sourceID == "" {
		return
	}
	w := d.active
	if len(w.Brief.Groups)+len(w.Brief.SourceIDs) == 0 {
		a.loadDesk(w.ID)
		return
	}
	w.Brief.Groups = append([]string(nil), w.Brief.Groups...)
	w.Brief.SourceIDs = append([]string(nil), w.Brief.SourceIDs...)
	for _, existing := range w.Brief.SourceIDs {
		if existing == sourceID {
			return
		}
	}
	w.Brief.SourceIDs = append(w.Brief.SourceIDs, sourceID)
	a.saveDesk(w)
}

func (a *App) createQuickMonidSource() {
	d := &a.desk
	mode := orDefault(strings.TrimSpace(d.quickMode), "youtube")
	query := strings.TrimSpace(d.quickQuery)
	if query == "" {
		a.notifyErr(tr("Enter a keyword, channel, account, or community."))
		return
	}
	name := strings.TrimSpace(d.quickName)
	if name == "" {
		name = fmt.Sprintf("Monid · %s · %s", mode, query)
	}
	schedule := orDefault(strings.TrimSpace(d.quickSchedule), "0 * * * *")
	sharedKey := strings.TrimSpace(d.quickKey)
	cat := "AI"
	if len(d.active.Brief.Groups) > 0 {
		cat = d.active.Brief.Groups[0]
	}
	if d.active.Feed != "" {
		i := slices.IndexFunc(d.feeds, func(f CustomFeed) bool { return f.ID == d.active.Feed })
		if i < 0 || d.feeds[i].Filter.SourceID != "" {
			a.notifyErr(tr("Change the single-source channel before adding a subscription."))
			return
		}
		if category := d.feeds[i].Filter.SourceCategory; category != "" {
			cat = category
		}
	}
	sourceID := fmt.Sprintf("monid-%s-%d", mode, time.Now().UnixNano())
	budget, ok := d.quickBudget(mode)
	if !ok {
		a.notifyErr(tr("Enter a positive USD limit and confirm recurring charges."))
		return
	}
	if sharedKey == "" && !a.hasMonidSharedKey() {
		a.notifyErr(tr("Enter Monid API Key"))
		return
	}
	seq := d.seq
	raw, _ := json.Marshal(map[string]any{"mode": mode, "query": query, "limit": 10, "max_cost": budget})
	cfgJSON := string(raw)
	form := SourceForm{
		ID:              sourceID,
		Name:            name,
		Type:            "monid",
		URL:             "",
		Schedule:        schedule,
		DefaultCategory: "discussion",
		Category:        cat,
		Config:          cfgJSON,
	}
	d.addingSource = false
	d.quickQuery = ""
	d.quickName = ""
	d.quickKey = ""
	d.statusNote = tr("Creating source…")
	go func() {
		if sharedKey != "" {
			if _, err := a.client.savePluginSecrets("monid", map[string]string{"api_key": sharedKey}); err != nil {
				a.post(func() {
					d.statusNote = ""
					a.notifyErr(err.Error())
				})
				return
			}
		}
		if err := a.client.saveSource(form, false); err != nil {
			a.post(func() {
				d.statusNote = ""
				a.notifyErr(err.Error())
			})
			return
		}
		a.post(func() {
			if d.seq != seq {
				return
			}
			d.statusNote = ""
			a.notify(tr("Created source · %s", name))
			a.addSourceToDesk(sourceID)
		})
	}()
}

func (a *App) refreshDeskActivity(wsID int64, seq int) {
	if wsID == 0 {
		return
	}
	go func() {
		var snap workspace.ActivitySnapshot
		if err := a.client.get(fmt.Sprintf("/api/workspaces/%d/activity", wsID), &snap); err != nil {
			return
		}
		a.postActivity(func() bool {
			if a.desk.seq != seq || a.desk.active.ID != wsID {
				return false
			}
			if reflect.DeepEqual(a.desk.activity, snap) {
				return false
			}
			a.desk.activity = snap
			return true
		})
	}()
}

func (a *App) startDeskActivityPoll(wsID int64, seq int) {
	d := &a.desk
	if wsID == 0 || d.pollingActivity {
		return
	}
	d.pollingActivity = true
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for range ticker.C {
			var snap workspace.ActivitySnapshot
			err := a.client.get(fmt.Sprintf("/api/workspaces/%d/activity", wsID), &snap)
			done := make(chan bool, 1)
			a.postActivity(func() bool {
				if a.desk.seq != seq || a.desk.active.ID != wsID {
					a.desk.pollingActivity = false
					done <- true
					return false
				}
				changed := false
				if err == nil && !reflect.DeepEqual(a.desk.activity, snap) {
					a.desk.activity = snap
					changed = true
				}
				stillRunning := a.desk.collecting || a.desk.clustering || a.desk.generating || (snap.Active != nil && snap.Active.Running)
				if !stillRunning {
					a.desk.pollingActivity = false
					done <- true
					return changed
				}
				done <- false
				return changed
			})
			if <-done {
				return
			}
		}
	}()
}
