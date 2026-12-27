package nativeui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go-server/internal/config"
	"go-server/internal/domain/item"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
	"github.com/egoist/mygo/ui/editor"
)

// Filter is the per-view feed filter, mirroring the web UI's state.
type Filter struct {
	item.SubscriptionScope
	Mode           string // all, unread, starred, quality
	Query          string
	Category       string
	ContentType    string
	SourceCategory string
	SourceID       string
	AICategory     string
	ScoreMin       int
	Since          string // RFC3339 cutoff; today's feed starts at midnight
	pageSize       int
}

const itemPageSize = 60

func (f *Filter) limit() int {
	if f.pageSize > 0 {
		return f.pageSize
	}
	return itemPageSize
}

func newFilter() *Filter { return &Filter{Mode: "all", ScoreMin: 7} }

// startOfToday is midnight local time, in RFC3339, the cutoff of today's feed.
func startOfToday() string {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Format(time.RFC3339)
}

// Reader is the reading pane's state.
type Reader struct {
	Open     bool
	Item     *Item
	Analysis *Analysis
	Loading  bool
	Err      string
	seq      int

	// Reader enhancements. Blocks are the translatable paragraphs of the
	// current document, aligned with Translation.Translations.
	Blocks        []string
	detail        ItemDetail
	Translation   *TranslationResult
	Translating   bool
	TranslateErr  string
	TranslateMode string // off, replace, bilingual, hover
	translateSeq  int
}

type Confirm struct {
	Open        bool
	Title       string
	Message     string
	ActionLabel string
	Run         func() error
}

// ChatSession is the conversation about one article. It outlives the dialog so
// reopening the reader keeps the follow-up thread.
type ChatSession struct {
	Messages  []ChatMessage
	ModelUsed string
	Streaming bool
	Err       string
	seq       int
	cancel    context.CancelFunc
}

// ChatState is the dialog's open state and its current draft.
type ChatState struct {
	Open       bool
	ItemID     int64
	Draft      string
	ScrollNext bool
}

type toastMsg struct {
	Text        string
	Description string
	Error       bool
	Action      string
	OnAction    func()
}

type viewData struct {
	health      *Health
	categories  []AICategory
	dailyList   []ReportListItem
	sources     []Source
	providers   []ProviderDescriptor
	feeds       []CustomFeed
	unhealthy   []Source
	captures    []ExtractRecord
	captureLogs []CaptureLog
	aiSettings  *AISettings
	aiStats     *AIStats
	aiUsage     *AIUsage
	desktop     *DesktopSettings
	asrEnv      *ASREnv
	daily       *DailyReport
	taskLogs    []TaskLog
	todayDaily  *DailyReport
	todayPicks  []Item
	err         error
}

// App is the native UI's root state and view.
type App struct {
	desk   workspaceState
	client *Client
	win    *mygo.Window

	uiContext        *ui.Context
	viewRevision     *ui.Signal[uint64]
	pageRevision     *ui.Signal[uint64]
	activityRevision *ui.Signal[uint64]
	logsRevision     *ui.Signal[uint64]
	chatRevision     *ui.Signal[uint64]
	pageDispatch     func(func())
	sidebarDispatch  func(func())
	logsDispatch     func(func())
	postFn           func(func())
	sidebarRevision  *ui.Signal[uint64]
	splitSignal      *ui.Signal[float32]
	scrollPositions  map[string]*ui.ScrollState
	cancelPoll       func()
	pageRefreshTimer func()

	view                string
	loadedView          string
	loading             string
	seq                 int
	pageRefreshAt       time.Time
	pageRefreshRevision uint64
	listRequests        map[string]itemListRequest
	listErr             string

	health                     Health
	stats                      Stats
	items                      []Item
	cursor                     string
	viewItems                  map[string][]Item
	viewCursors                map[string]string
	filters                    map[string]*Filter
	searchDraft                string
	cancelSearch               func()
	browsers                   []Browser
	aiCategories               []AICategory
	dailyList                  []ReportListItem
	sources                    []Source
	fetchingAllSources         bool
	fetchingAllProgress        string
	fetchingSourceID           string
	expandedSubscriptionGroups map[string]bool
	showSidebarTools           bool
	providers                  []ProviderDescriptor
	customFeeds                []CustomFeed
	unhealthySources           []Source
	readLaterItems             []Item
	activeCustomFeedID         string
	saveFeedDialogOpen         bool
	saveFeedFromView           string
	saveFeedName               string
	clusterStories             bool
	expandedClusters           map[int64]bool
	selectedItemID             int64
	curationLoaded             bool
	interestFocus              string
	interestTracking           string
	interestMuted              string
	interestPref               string
	curationRules              []CurationRule
	newRuleMatchType           string
	newRuleMatchValue          string
	newRuleAction              string
	newRuleActionValue         string
	pluginsLoaded              bool
	plugins                    []PluginInfo
	pluginsDir                 string
	pluginSampleCode           string
	pluginEditorOpen           bool
	pluginDraftFile            string
	pluginDraftCode            string
	pluginCodeEditor           *editor.State
	cmdPalette                 *command.State
	pluginDryRunTarget         string
	pluginDryRunResult         *PluginDryRunResult
	pluginSecretDraft          map[string]string
	todayTab                   int
	todayDaily                 *DailyReport
	todayPicks                 []Item
	todayExpanded              map[string]bool
	captures                   []ExtractRecord
	captureLogs                []CaptureLog
	captureLogsOpen            bool
	captureLogFilter           string
	aiSettings                 *AISettings
	aiStats                    AIStats
	aiUsage                    *AIUsage
	desktop                    DesktopSettings
	asrEnv                     *ASREnv
	errText                    string

	layout          int // 0 grid, 1 list
	feedLayoutSeen  bool
	shownFeedLayout int

	// First-run guide and the AI data-processing consent it records.
	onboardingOpen bool
	onboardingStep int
	onboardingDone bool
	aiConsent      bool
	// langPref is the interface language preference; "auto" follows the
	// system. uiLanguage in i18n.go resolves it for the frame.
	langPref Language
	// wsTimeoutSeconds is the live browser WebSocket timeout (5-300s, default 30s).
	wsTimeoutSeconds int
	wsTimeoutInput   string
	// retentionDays is how long collected content and history are kept.
	retentionDays  int
	retentionInput string
	// fxEmbedEnabled / fxEmbedAPIBase mirror the free FxEmbed/FxTwitter API
	// preference; the server reads the same desktop settings per request.
	fxEmbedEnabled bool
	fxEmbedAPIBase string
	// consentAsk is shown when the user enables AI without having agreed to
	// send content to their model provider yet.
	consentAsk bool

	// focusSearch asks the next search field built to take the focus, set
	// by Cmd+F and cleared by the field that takes it.
	focusSearch bool

	// onboardingStepShown remembers the step on screen so the next or
	// previous step can slide in from the direction it came from.
	onboardingStepShown int

	// dataBusy guards the data export and wipe actions, which can run for a
	// while and must not be started twice.
	dataBusy bool

	// TTS / R2 test & podcast action state
	ttsTesting          bool
	ttsTestMsg          string
	ttsTestErr          bool
	r2Testing           bool
	r2TestMsg           string
	r2TestErr           bool
	podcastBusy         bool
	taskLogs            []TaskLog
	taskLogFilter       string
	dailyLogsOpen       bool
	dailyLogsAllReports bool

	reader     Reader
	readerWV   *mygo.WebView
	readerDocs *readerServer
	appIcon    ui.ImageSource

	// Card studio is rendered as a full-window in-app view while open, with
	// its WebView kept alive hidden between openings.
	cardStudio   CardStudio
	cardStudioWV *mygo.WebView

	// Reader enhancement results are cached per item in memory so switching
	// back to an article does not spend tokens again.
	translations map[int64]*TranslationResult

	// Reader AI conversations are kept per item, so the dialog can be closed
	// and reopened without losing the thread.
	chat  ChatState
	chats map[int64]*ChatSession

	dailyDate      string
	dailyDateDraft string
	dailyType      string
	daily          *DailyReport
	dailyBusy      bool
	dailyPicked    bool // the user chose a day and type; stop following the newest

	sourceToggles         map[string]bool
	sourceDialogOpen      bool
	sourceEditing         *SourceForm
	sourceIsEdit          bool
	sourceLogOpen         bool
	sourceLogs            []FetchLog
	sourceLogTitle        string
	sourceLogDetail       *FetchLogDetail
	sourceLogLoading      int64
	sourceLogDetailCancel func()

	browserRefresh    sidebarRefresh
	statsRefresh      sidebarRefresh
	sourceLogsRefresh sidebarRefresh
	sourceLogsID      string
	asrInstalling     bool

	sourceScheduleByField bool

	sourceFullContent     bool
	sourceCrawlLinks      bool
	sourceAdvancedOpen    bool
	sourceListSelector    string
	sourceArticleSelector string
	sourceArticlePattern  string
	sourceMaxItems        string
	sourceMaxBackfill     string
	sourceMinLikes        string
	sourceMinViews        string
	sourceConfigExtra     map[string]any
	sourceDynStrings      map[string]*string
	sourceDynBools        map[string]*bool
	sourceFilterQuery     string
	sourceFilterStatus    string
	sourceFilterCategory  string
	sourceFilterType      string
	alertSourceIDs        map[string]struct{}

	aiDraft        *AISettings
	aiProfileIndex int
	aiProfileOpen  bool
	aiAdvancedOpen bool
	aiBusy         bool
	aiTestMsg      string
	aiTestErr      bool
	aiDiscoverBusy bool
	aiDiscoverMsg  string
	aiDiscoverErr  bool

	// The model picker builds its checkboxes from the cached models.dev
	// catalog plus any list the provider itself returned. Both are keyed by
	// endpoint so switching provider or base URL does not show stale entries.
	aiCatalog         []CatalogProvider
	aiCatalogLoaded   bool
	aiCatalogTried    bool
	aiCatalogBusy     bool
	aiCatalogMsg      string
	aiCatalogErr      bool
	aiDiscovered      map[string][]string
	aiModelSearch     string
	aiModelPickerOpen bool
	aiManualModel     string
	aiManualOpen      bool

	settingsTab string

	tokenDraft      string
	tokenPrevious   string
	externalDraft   bool
	apiEnabledDraft bool
	mcpEnabledDraft bool
	tokenReveal     bool
	promptSystem    string
	promptDaily     string
	promptPodcast   string
	settingsBusy    bool
	update          updateState

	adapter       string
	adapterValue  string
	adapterBusy   bool
	adapterResult string

	confirm *Confirm

	pendingImport []byte

	toasts []toastMsg

	splitPct float32
}

func New(client *Client) *App {
	today := time.Now().Format("2006-01-02")
	a := &App{
		client:         client,
		view:           "today",
		viewItems:      map[string][]Item{},
		viewCursors:    map[string]string{},
		filters:        map[string]*Filter{},
		layout:         0,
		dailyDate:      today,
		dailyDateDraft: today,
		dailyType:      "daily",
		adapter:        "extract",
		confirm:        &Confirm{},
		splitPct:       52,

		settingsTab:     "general",
		aiDiscovered:    map[string][]string{},
		apiEnabledDraft: true,
		mcpEnabledDraft: true,

		translations: map[int64]*TranslationResult{},
		chats:        map[int64]*ChatSession{},
	}
	for _, v := range []string{"today", "library", "subscriptions", "ai"} {
		a.filters[v] = newFilter()
	}
	// The AI page opens on its quality feed, not the unfiltered library.
	a.filters["ai"].Mode = "quality"
	a.filters["subscriptions"].Only = true
	return a
}

// SetIconPNG hands the app icon (a PNG bitmap) to the sidebar. Decoding it is
// best-effort: the native window can still draw without one.
func (a *App) SetIconPNG(data []byte) {
	if len(data) == 0 {
		return
	}
	src, err := ui.DecodeImage(data)
	if err != nil {
		return
	}
	a.appIcon = src
}

// Start attaches the app to its window, making the embedded reading web view.
// It runs on the UI thread, after NewWindow returned.
func (a *App) Start(win *mygo.Window) {
	a.win = win
	a.cardStudio = CardStudio{}
	a.cardStudioWV = nil
	defer a.invalidateView()
	win.OnShow(func() {
		a.browserRefresh.invalidate()
		a.statsRefresh.invalidate()
		a.pageRefreshAt = time.Time{}
		a.invalidateView()
	})
	cfg := config.LoadDesktopSettings()
	a.expandedSubscriptionGroups = make(map[string]bool, len(cfg.ExpandedSubscriptionGroups))
	for _, group := range cfg.ExpandedSubscriptionGroups {
		a.expandedSubscriptionGroups[group] = true
	}
	a.onboardingDone = cfg.OnboardingDone
	a.aiConsent = cfg.AIConsent
	a.langPref = normalizeLanguage(cfg.Language)
	a.wsTimeoutSeconds = cfg.WebsocketTimeout()
	a.wsTimeoutInput = fmt.Sprintf("%d", a.wsTimeoutSeconds)
	a.retentionDays = cfg.RetentionDaysValue()
	a.retentionInput = fmt.Sprintf("%d", a.retentionDays)
	a.fxEmbedEnabled = cfg.FxEmbedEnabled
	a.fxEmbedAPIBase = config.NormalizeFxEmbedAPIBase(cfg.FxEmbedAPIBase)
	a.applyLanguage()
	// Keep MyGO's own menus and controls on the same language the interface
	// files choose, even when the choice came from desktop-settings.json rather
	// than this launch's settings page.
	if a.langPref != LanguageAuto {
		mygo.App.SetLocale(string(a.langPref))
	}
	a.onboardingOpen = !cfg.OnboardingDone
	wv, err := win.NewWebView(mygo.WebViewOptions{
		BackgroundColor:   "light-dark(#ffffff, #1c1c1e)",
		ScrollToContainer: false,
	})
	if err != nil {
		a.notifyErr(tr("Could not create the reading view: %s", err.Error()))
		return
	}
	a.readerWV = wv
	a.readerDocs = newReaderServer()
	wv.Page().OnWillNavigate(func(e *mygo.NavigateEvent) {
		if e.URL == "" || strings.HasPrefix(e.URL, "about:") {
			return
		}
		if e.UserInitiated {
			e.PreventDefault()
			_ = mygo.Shell.OpenExternal(e.URL)
		}
	})
}

// View mounts the shell once. The sidebar, header, page and overlays
// follow published state changes while retaining the app's Go model.
func (a *App) View() {
	c := ui.Current()
	a.uiContext = c
	a.viewRevision = ui.NewSignal(uint64(0))
	a.pageRevision = ui.NewSignal(uint64(0))
	a.activityRevision = ui.NewSignal(uint64(0))
	a.logsRevision = ui.NewSignal(uint64(0))
	a.chatRevision = ui.NewSignal(uint64(0))
	a.sidebarRevision = ui.NewSignal(uint64(0))
	a.applyLanguage()
	c.SetThemes(themeFor(false), themeFor(true))
	ui.Watch(c.Locale, func(_, _ string) { a.invalidateView() })
	a.schedulePoll()
	ui.OnCleanup(func() {
		a.stopPolling()
		a.uiContext = nil
	})
	a.bindShortcuts()
	toastViewport()
	ui.DynamicOn(a.shellKey, func(key shellViewKey) {
		if key.studio {
			a.cardStudioPage(key.title)
			return
		}
		a.shell()
	})
	ui.Dynamic(func() {
		a.viewRevision.Get()
		a.applyLanguage()
		a.dialogs()
	})
}

// shell draws the normal sidebar, header and page.
func (a *App) shell() {
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
		a.sidebar()
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Background(canvasBg())).Children(func() {
			a.header()
			a.pageArea()
		})
	})
}

func (a *App) invalidateView() {
	if a.viewRevision != nil {
		a.applyLanguage()
		a.viewRevision.Update(func(revision uint64) uint64 { return revision + 1 })
	}
	a.schedulePoll()
}

func (a *App) action(fn func()) func() {
	return func() {
		fn()
		a.invalidateView()
	}
}

// pageAction updates only the page region. Use it for local interactions
// (selecting a topic, changing a filter) that cannot affect the sidebar or
// window chrome, so the shell is not rebuilt on every click.
func (a *App) pageAction(fn func()) func() {
	return func() {
		fn()
		if a.pageRevision != nil {
			a.pageRevision.Update(func(revision uint64) uint64 { return revision + 1 })
		}
	}
}

// postActivity publishes a workspace activity snapshot without invalidating
// the whole view. fn reports whether the snapshot actually changed; only then
// is activityRevision bumped, so the activity banner re-renders alone.
func (a *App) postActivity(fn func() bool) {
	apply := func() {
		if fn() && a.activityRevision != nil {
			a.activityRevision.Update(func(revision uint64) uint64 { return revision + 1 })
		}
	}
	if a.postFn != nil {
		a.postFn(apply)
		return
	}
	if a.win != nil {
		a.win.Update(apply)
	}
}

func (a *App) post(fn func()) {
	if a.postFn != nil {
		a.postFn(func() {
			fn()
			a.invalidateView()
		})
		return
	}
	if a.win != nil {
		a.win.Update(func() {
			fn()
			a.invalidateView()
		})
	}
}

func (a *App) schedulePoll() {
	if a.uiContext == nil || a.cancelPoll != nil ||
		(a.win == nil && a.pageDispatch == nil && a.sidebarDispatch == nil && a.logsDispatch == nil) {
		return
	}
	a.cancelPoll = a.uiContext.After(0, func() {
		a.cancelPoll = nil
		a.drainToasts()
		a.ensureData()
		if a.pageDispatch != nil {
			a.refreshPage(a.pageDispatch)
		} else if a.win != nil {
			a.refreshPage(a.postPage)
		}
		if a.sidebarDispatch != nil {
			a.refreshSidebar(a.sidebarDispatch)
		} else if a.win != nil {
			a.refreshSidebar(a.postSidebar)
		}
		if a.logsDispatch != nil {
			a.refreshSourceLogs(a.logsDispatch)
		} else if a.win != nil {
			a.refreshSourceLogs(a.postLogs)
		}
	})
}

func (a *App) postPage(fn func()) {
	a.postRegion(func() {
		fn()
		a.schedulePoll()
	}, func() *ui.Signal[uint64] { return a.pageRevision })
}

func (a *App) postLogs(fn func()) {
	a.postRegion(fn, func() *ui.Signal[uint64] { return a.logsRevision })
}

func (a *App) postChat(fn func()) {
	a.postRegion(fn, func() *ui.Signal[uint64] { return a.chatRevision })
}

func (a *App) postRegion(fn func(), currentRevision func() *ui.Signal[uint64]) {
	if a.win != nil {
		a.win.Update(func() {
			fn()
			if revision := currentRevision(); revision != nil {
				revision.Update(func(value uint64) uint64 { return value + 1 })
			}
		})
	}
}

func (a *App) stopPolling() {
	a.cancelLogDetailRefresh()
	for _, cancel := range []func(){a.cancelPoll, a.pageRefreshTimer, a.cancelSearch,
		a.browserRefresh.cancel, a.statsRefresh.cancel, a.sourceLogsRefresh.cancel} {
		if cancel != nil {
			cancel()
		}
	}
	a.cancelPoll, a.pageRefreshTimer, a.cancelSearch = nil, nil, nil
	a.browserRefresh.cancel, a.statsRefresh.cancel, a.sourceLogsRefresh.cancel = nil, nil, nil
}

func (a *App) postSidebar(fn func()) {
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		fn()
		if a.sidebarRevision != nil {
			a.sidebarRevision.Update(func(revision uint64) uint64 { return revision + 1 })
		}
		if a.view == "devices" && a.viewRevision != nil {
			a.viewRevision.Update(func(revision uint64) uint64 { return revision + 1 })
		}
	})
}

func (a *App) splitPosition() *ui.Signal[float32] {
	if a.splitSignal == nil {
		a.splitSignal = ui.NewSignal(a.splitPct)
	}
	return a.splitSignal
}

func (a *App) scrollState(key string) *ui.ScrollState {
	if a.scrollPositions == nil {
		a.scrollPositions = make(map[string]*ui.ScrollState)
	}
	state := a.scrollPositions[key]
	if state == nil {
		state = ui.NewScrollState()
		a.scrollPositions[key] = state
	}
	return state
}

func (a *App) dialogOpen(open *bool) *ui.Signal[bool] {
	signal := ui.NewSignal(*open)
	ui.Watch(signal.Get, func(value, _ bool) {
		if value != *open {
			*open = value
			a.invalidateView()
		}
	})
	return signal
}

func (a *App) modal(open *bool, content func()) {
	ui.DialogBase(a.dialogOpen(open), func(backdrop, panel ui.Element) {
		dialogBackdrop(backdrop)
		dialogChrome(panel)
		content()
	})
}

func readerEligible(view string) bool {
	return view == "workspace" || view == "today" || view == "library" || view == "subscriptions" || view == "readlater" || view == "ai"
}

// pageMaxWidth caps the page column on large screens, where a card or a line
// of text stretched across the window stops reading as a composed page.
const pageMaxWidth = 1280

// pageWidth is the width of the page column. A reader pane keeps its split;
// without one, a wide window gets a capped, centered column.
func (a *App) pageWidth() float32 {
	c := a.uiContext
	winW := c.Size().Get().Width
	usable := winW - sidebarWidth
	if a.reader.Open && readerEligible(a.view) {
		return usable
	}
	limit := float32(pageMaxWidth)
	switch a.view {
	case "settings":
		// A form reads best at a narrower measure than a feed.
		limit = 920
	case "ai":
		limit = 1040
	}
	if usable > limit {
		return limit
	}
	return usable
}

// pageArea places the page, or the page and the reader beside it, centered
// when the window is wider than the page column.
//
// The view-keyed group is what plays the page's cross-fade: a page change
// remounts it, while data refreshes inside the view keep it and only rebuild
// the page body, so a click never replays the page transition. The reader
// split is keyed separately so opening the reader leaves the page in place
// and only brings the reader pane in.
func (a *App) pageArea() ui.Element {
	return ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Stretch), s.Justify(s.Center)).Children(func() {
		ui.Column().Style(s.Width(func() float32 {
			a.viewRevision.Get()
			return a.pageWidth()
		}), s.MinWidth(0)).Children(func() {
			ui.DynamicOn(func() string {
				a.viewRevision.Get()
				return a.view
			}, func(view string) {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), ui.Animate(pageTransition()), pageEnter).Children(func() {
					ui.DynamicOn(func() bool {
						a.viewRevision.Get()
						a.pageRevision.Get()
						return a.reader.Open && readerEligible(a.view)
					}, func(withReader bool) {
						page := func() {
							ui.Dynamic(func() {
								a.viewRevision.Get()
								a.pageRevision.Get()
								a.applyLanguage()
								a.page().Style(s.Grow(1))
							})
						}
						if withReader {
							ui.SplitPercent(a.splitPosition(), page, func() {
								a.readerPane()
							}).Style(s.Grow(1), ui.Animate(pageTransition()), pageEnter)
						} else {
							page()
						}
					})
				})
			})
		})
	})
}

// page renders the current view in the content column.
func (a *App) page() ui.Element {
	// These feed pages have no search field to own the bindings.
	if a.view == "readlater" || (a.view == "today" && a.todayTab == 0) {
		a.bindTriageShortcuts()
	}
	switch a.view {
	case "workspace":
		return a.workspacePage()
	case "library", "subscriptions":
		return a.library(a.view)
	case "readlater":
		return a.readLaterView()
	case "sources":
		return a.sourcesView()
	case "news":
		return a.news()
	case "ai":
		return a.aiView()
	case "daily":
		return a.dailyView()
	case "devices":
		return a.devicesView()
	case "apihub":
		return a.apiHub()
	case "settings":
		return a.settingsView()
	default:
		return a.today()
	}
}

func (a *App) drainToasts() {
	c := ui.Current()
	for _, t := range a.toasts {
		typ := "info"
		timeout := 2500 * time.Millisecond
		if t.Error {
			typ = "error"
			timeout = 5500 * time.Millisecond
		}
		if t.Action != "" {
			timeout = 4500 * time.Millisecond
		}
		// Same text replaces the toast already showing instead of stacking
		// duplicates, so a repeated click never buries the window in copies.
		c.AddToast(ui.Toast{
			ID: t.Text, Title: t.Text, Description: t.Description, Type: typ,
			Timeout: timeout, Action: t.Action, OnAction: t.OnAction,
		})
	}
	a.toasts = nil
}

func (a *App) notify(text string) {
	a.pushToast(toastMsg{Text: text})
}

func (a *App) notifyErr(text string) {
	a.pushToast(toastMsg{Text: text, Error: true})
}

func (a *App) pushToast(t toastMsg) {
	if a.win == nil {
		return
	}
	a.post(func() { a.toasts = append(a.toasts, t) })
}

func (a *App) port() int {
	if a.desktop.Port > 0 {
		return a.desktop.Port
	}
	if a.client != nil {
		return a.client.port()
	}
	return 0
}

// --- navigation ---

const sidebarWidth = 232

func (a *App) sidebar() {
	c := ui.Current()
	ui.Column().Style(s.Width(sidebarWidth), s.NoShrink(true), s.Background(sidebarBg()), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 1, 0, 0)).Children(func() {
		// Room for the macOS traffic lights; the whole strip drags the window.
		ui.Row().Style(s.Height(func() float32 {
			if height := c.TitleBar().Get().Height; height > 34 {
				return height
			}
			return 34
		}), s.Padding(0, 14)).DragWindow()
		ui.Row().Style(s.Padding(6, 16, 16, 16), s.Gap(10), s.Align(s.Center)).Children(func() {
			a.brandMark()
			ui.Text("Grabby").Style(s.FontSize(15.5), s.FontWeight(650), s.LetterSpacing(-0.2))
		})

		ui.ScrollView().TrackScroll(a.scrollState("sidebar")).Style(s.Grow(1)).Children(func() {
			ui.Column().Style(s.Padding(0, 12, 12, 12), s.Gap(2)).Children(func() {
				a.navItemLive("today", iconToday, "Today", nil, 9)
				a.navItemLive("library", iconLibrary, "Library", func() int { return a.stats.UnreadCount }, 9)
				a.navItemLive("workspace", iconWorkspace, "Workspace", nil, 9)
				a.navItemLive("readlater", iconReadLater, "Read Later", func() int { return a.stats.ReadLaterCount }, 9)
				a.navItemLive("daily", iconDaily, "AI Digest", nil, 9)
				ui.Dynamic(func() {
					a.viewRevision.Get()
					a.pageRevision.Get()
					a.sidebarRevision.Get()
					a.applyLanguage()
					a.sidebarSubscriptions()
					a.sidebarChannels()
				})
			})
		})

		ui.Show(func() bool {
			a.viewRevision.Get()
			a.sidebarRevision.Get()
			return a.statsRefresh.failed
		}, func() {
			ui.Text(func() string {
				a.viewRevision.Get()
				a.applyLanguage()
				return tr("Counts may be out of date")
			}).Style(s.FontSize(11), s.TextColor(textSoft()), s.Padding(5, 16))
		})
		ui.Divider()
		a.sidebarTools()
	})
}

// brandMark shows the app icon, falling back to a red monogram tile when no
// bitmap was handed in (as in the headless tests).
func (a *App) brandMark() {
	if a.appIcon != nil {
		ui.Image(func() ui.ImageSource { return a.appIcon }).Style(s.Width(28), s.Height(28))
		return
	}
	ui.Box().Style(s.Width(28), s.Height(28), s.Radius(8), ui.GradientFill(ui.LinearGradient{From: s.Palette.Accent, To: s.Hex("#ff7b89"), Angle: 135}), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Text("G").Style(s.FontSize(14), s.FontWeight(800), s.TextColor(s.Hex("#ffffff")))
	})
}

func (a *App) navSection(title string, fn func()) {
	ui.Column().Style(s.Gap(1)).Children(func() {
		ui.Text(title).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(textFaint()), s.LetterSpacing(0.6), s.Padding(16, 13, 5, 13))
		fn()
	})
}

// navItemLive draws one persistent navigation row. The chosen row gets the
// app's gray pill (with a red icon), not the theme's accent fill. Because the
// row stays mounted while data refreshes, its selected background, icon color
// and unread count transition in place instead of snapping in a rebuilt
// sidebar. ButtonBase keeps the rows reachable with Tab and Enter, as the
// sidebar of a Mac app.
func (a *App) navItemLive(id string, icon *ui.SVG, msg string, badge func() int, inset float32) {
	selected := func() bool {
		a.viewRevision.Get()
		return a.view == id && (id != "library" || a.activeCustomFeedID == "")
	}
	label := func() string {
		a.viewRevision.Get()
		a.sidebarRevision.Get()
		a.applyLanguage()
		return tr(msg)
	}
	row := ui.ButtonBase().Style(
		s.Height(30), s.Padding(0, 9, 0, inset), s.Radius(7), s.NoShrink(true), s.Cursor(s.CursorPointer),
		ui.Animate(navTransition()),
		s.Background(func() s.Color {
			if selected() {
				return navActive()
			}
			return s.RGBA(0, 0, 0, 0)
		}),
		s.Hover(s.Background(navActive())),
	)
	row.Label(label).Tooltip(label).OnClick(a.action(func() { a.navigateFromSidebar(id) }))
	row.Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.Icon(icon).Style(s.Width(15), s.Height(15),
				s.TextColor(func() s.Color {
					if selected() {
						return s.Palette.Accent
					}
					return s.Palette.Text.Alpha(0.62)
				}),
				ui.Animate(microTransition()))
			ui.Text(label).Style(s.FontSize(13),
				s.FontWeight(func() s.Weight {
					if selected() {
						return 600
					}
					return 500
				}),
				s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0), s.MaxLines(1))
			if badge != nil {
				ui.Text(func() string {
					a.viewRevision.Get()
					a.sidebarRevision.Get()
					if n := badge(); n > 0 {
						return countLabel(n)
					}
					return ""
				}).Style(s.FontSize(10.5), s.TextColor(textFaint()), s.MaxLines(1)).
					ContentTransition(ui.ContentTransition{Numeric: true, Animation: ui.Animation{Duration: motionControl, Ease: easeMicro}})
			}
		})
	})
}

// sidebarRow draws a built row for the dynamic lists of subscription groups,
// sources and channels, where the surrounding ui.Dynamic remakes the rows.
func (a *App) sidebarRow(icon *ui.SVG, label, badge string, selected bool, inset float32, click func()) {
	row := ui.ButtonBase().Style(s.Height(30), s.Padding(0, 9, 0, inset), s.Radius(7), s.NoShrink(true), s.Cursor(s.CursorPointer), ui.Animate(navTransition()))
	row.Style(s.Hover(s.Background(navActive())))
	if selected {
		row.Style(s.Background(navActive()))
	}
	row.Label(label).Tooltip(label).OnClick(a.action(click))
	row.Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(9)).Children(func() {
			iconColor := s.Palette.Text.Alpha(0.62)
			if selected {
				iconColor = s.Palette.Accent
			}
			ui.Icon(icon).Style(s.Width(15), s.Height(15), s.TextColor(iconColor))
			weight := 500
			if selected {
				weight = 600
			}
			ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Weight(weight)), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0), s.MaxLines(1))
			if badge != "" {
				ui.Text(badge).Style(s.FontSize(10.5), s.TextColor(textFaint()), s.MaxLines(1))
			}
		})
	})
}

func countLabel(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprint(n)
}

func (a *App) navigateFromSidebar(view string) {
	if view == "library" && a.activeCustomFeedID != "" {
		a.activeCustomFeedID = ""
		a.filters[view] = newFilter()
		a.navigate(view)
		a.reloadItems(view)
		return
	}
	a.navigate(view)
}

func (a *App) navigate(view string) {
	if a.cardStudio.Open {
		a.closeCardStudio()
	}
	switch view {
	case "news", "ai", "apihub":
		a.showSidebarTools = true
	}
	if a.view != view {
		if a.view == "sources" {
			a.alertSourceIDs = nil
		}
		a.selectedItemID = 0
		a.seq++
		a.loading = ""
		a.loadedView = ""
		a.errText = ""
		a.listErr = ""
		if a.cancelSearch != nil {
			a.cancelSearch()
			a.cancelSearch = nil
		}
	}
	if !readerEligible(view) {
		a.reader.Open = false
		a.chat.Open = false
	}
	a.view = view
	if view == "workspace" && a.win != nil && !a.desk.busy {
		a.loadDesk(a.desk.active.ID)
	}
	if f := a.filters[view]; f != nil {
		a.searchDraft = f.Query
	}
	if view == "daily" && a.dailyDate == "" {
		a.dailyDate = time.Now().Format("2006-01-02")
		a.dailyDateDraft = a.dailyDate
	}
}

// --- header ---

func (a *App) header() {
	// The whole header strip moves the window, like the sidebar's top strip;
	// buttons in headerActions still take their own clicks. The title and
	// subtitle stay mounted and read signals, so changing view cross-fades the
	// words in place instead of snapping in a rebuilt header.
	ui.Row().Style(s.Height(60), s.NoShrink(true), s.BorderColor(s.Palette.Border), s.Align(s.Stretch), s.BorderWidth(0, 0, 1, 0)).DragWindow().Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Justify(s.Center)).Children(func() {
			ui.Row().Style(s.Width(func() float32 {
				a.viewRevision.Get()
				return a.pageWidth()
			}), s.Padding(0, 30), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Gap(1), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text(func() string {
						a.viewRevision.Get()
						a.pageRevision.Get()
						a.sidebarRevision.Get()
						a.applyLanguage()
						return a.headerTitle()
					}).Style(s.FontSize(21), s.FontWeight(700), s.LetterSpacing(-0.4), s.MaxLines(1)).
						ContentTransition(ui.ContentTransition{Animation: ui.Animation{Duration: motionMicro, Ease: easeMicro}})
					sub := func() string {
						a.viewRevision.Get()
						a.pageRevision.Get()
						a.sidebarRevision.Get()
						a.applyLanguage()
						return a.headerSubtitle()
					}
					ui.Show(func() bool { return sub() != "" }, func() {
						ui.Text(sub).Style(s.FontSize(11.5), s.TextColor(textSoft()), s.MaxLines(1)).
							ContentTransition(ui.ContentTransition{Animation: ui.Animation{Duration: motionMicro, Ease: easeMicro}})
					})
				})
				ui.Dynamic(func() {
					a.viewRevision.Get()
					a.pageRevision.Get()
					if a.view == "devices" {
						a.sidebarRevision.Get()
					}
					a.applyLanguage()
					a.headerActions()
				})
			})
		})
	})
}

func (a *App) headerTitle() string {
	titles := map[string]string{
		"workspace": tr("Workspace"), "today": tr("Today"), "library": tr("Library"), "readlater": tr("Read Later"), "sources": tr("RSS Feeds"), "news": tr("News"),
		"ai": tr("AI Analysis"), "daily": tr("AI Digest"), "devices": tr("Browsers"),
		"apihub": tr("API Access"), "settings": tr("Settings"),
	}
	if a.view == "subscriptions" {
		titles[a.view] = a.subscriptionTitle()
	}
	return titles[a.view]
}

func (a *App) headerSubtitle() string {
	if f := a.filters[a.view]; f != nil && f.SourceID != "" && a.view != "subscriptions" {
		sub := tr("Source: %s", a.sourceDisplayName(f.SourceID))
		if total, unread := a.sourceContentCount(f.SourceID); total > 0 {
			sub += fmt.Sprintf(trn(total, " · %d item", " · %d items"), total)
			if unread > 0 {
				sub += fmt.Sprintf(tr(", %d unread"), unread)
			}
		}
		return sub
	}
	switch a.view {
	case "today":
		return dateLong(time.Now()) + " · " + tr("A local-first reading desk")
	case "library":
		return tr("Filter, search and revisit everything you've archived")
	case "sources":
		return fmt.Sprintf(trn(len(a.sources), "%d feed", "%d feeds"), len(a.sources))
	case "news":
		return tr("Browse sources by topic and capture platform content through the browser extension")
	case "ai":
		return tr("Scores, categories and summaries, with the best content surfaced automatically")
	case "daily":
		return tr("Revisit AI morning and evening digests by date and type")
	case "devices":
		return tr("One server can serve several Chrome browsers and route captures by name")
	case "apihub":
		return tr("HTTP, WebSocket and MCP from one process — a relay for browser automation")
	case "settings":
		return tr("Service, models, prompts, security and data")
	}
	return ""
}

func (a *App) headerActions() {
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		switch a.view {
		case "today", "library", "subscriptions":
			seg := a.layout
			segmentedInput(&seg, tr("Grid"), tr("List")).OnChange(a.action(func() {
				a.layout = seg
			}))
			if sourceID := a.currentSourceID(); sourceID != "" {
				currentLabel := tr("Fetch current source")
				if a.fetchingSourceID != "" {
					currentLabel = tr("Fetching…")
				}
				iconTextButton(iconRefresh, currentLabel).Disabled(a.fetchingSources()).Tooltip(tr("Fetch and update the selected subscription source now")).OnClick(a.action(func() {
					a.runCurrentSource(sourceID)
				}))
			}
			fetchLabel := tr("Fetch all")
			if a.fetchingAllSources {
				fetchLabel = orDefault(a.fetchingAllProgress, tr("Fetching…"))
			}
			iconTextButton(iconRefresh, fetchLabel).Disabled(a.fetchingSources()).Tooltip(tr("Fetch and update all enabled subscription sources now")).OnClick(a.action(func() {
				a.runAllSources()
			}))
		case "sources":
			iconTextButton(iconPlus, tr("Add source")).OnClick(a.action(func() {
				a.openSourceDialog(nil)
			}))
			iconButton(iconRefresh, tr("Refresh")).OnClick(a.action(func() { a.reloadView("sources") }))
		case "ai":
			iconTextButton(iconSettings, tr("Model settings")).OnClick(a.action(func() {
				a.settingsTab = "models"
				a.navigate("settings")
			}))
			iconTextButton(iconBolt, tr("Run evaluation")).OnClick(a.action(func() {
				a.runAsync(tr("Evaluation started"), func() error {
					if err := a.client.startEvaluation(); err != nil {
						return err
					}
					a.post(a.refreshContentAfterWrite)
					return nil
				})
			}))
			iconButton(iconRefresh, tr("Refresh")).OnClick(a.action(func() { a.reloadView("ai") }))
		case "devices":
			iconButton(iconRefresh, tr("Refresh")).OnClick(a.action(func() { a.reloadView("devices") }))
		case "settings":
			iconTextButton(iconCheck, tr("Refresh")).OnClick(a.action(func() {
				a.reloadView("settings")
			}))
			// One commit point for the AI draft, shown only on the tabs that
			// edit it. Other settings tabs save their own forms directly.
			switch a.settingsTab {
			case "models", "reading", "prompts":
				ready := a.aiDraft != nil || a.aiSettings != nil
				primaryButton(tr("Save AI settings"), a.aiBusy || !ready).OnClick(a.action(a.saveAIDraft))
			}
		}
	})
}

// --- data loading ---

const pageRefreshInterval = 15 * time.Second

type pageRequest struct {
	view, date, reportType, logFilter string
	scopedLogs                        bool
	background                        bool
}

func (a *App) ensureData() {
	if a.win == nil || a.loadedView == a.view || a.loading == a.view {
		return
	}
	a.loadPage(false, a.uiContext.Now(), a.postPage)
}

func (a *App) refreshPage(update func(func())) {
	a.pageDispatch = update
	c := ui.Current()
	if a.pageRefreshTimer != nil {
		a.pageRefreshTimer()
		a.pageRefreshTimer = nil
	}
	switch a.view {
	case "workspace":
		if a.desk.active.DailyAt == "" || a.desk.active.Archived {
			return
		}
		a.pageRefreshTimer = c.After(pageRefreshInterval, func() {
			if a.view != "workspace" {
				return
			}
			if !a.reader.Open && a.desk.refreshDue(time.Now()) {
				a.loadDesk(a.desk.active.ID)
			}
			a.refreshPage(update)
		})
		return
	case "today", "library", "subscriptions", "readlater", "sources", "news", "ai", "daily":
	default:
		return
	}
	if a.loadedView != a.view || a.loading == a.view {
		return
	}
	remaining := a.pageRefreshAt.Sub(c.Now())
	if remaining <= 0 {
		a.loadPage(true, c.Now(), update)
		remaining = pageRefreshInterval
	}
	a.pageRefreshTimer = c.After(remaining, func() { a.refreshPage(update) })
}

func (a *App) loadPage(background bool, now time.Time, update func(func())) {
	request := pageRequest{
		view: a.view, date: a.dailyDate, reportType: a.dailyType,
		logFilter: a.taskLogFilter, scopedLogs: !a.dailyLogsAllReports, background: background,
	}
	a.loading = request.view
	a.pageRefreshAt = now.Add(pageRefreshInterval)
	a.seq++
	seq := a.seq
	revision := a.pageRefreshRevision
	// Lists have their own version so a page refresh cannot overwrite a
	// more recent search or filter, or restart pagination.
	a.requestItemWindow(request.view, false, background, update)
	go func() {
		d := a.fetch(request)
		update(func() {
			if seq != a.seq || request.view != a.view {
				return
			}
			a.loading = ""
			if revision != a.pageRefreshRevision {
				return
			}
			a.loadedView = request.view
			a.errText = ""
			if d.err != nil {
				a.errText = d.err.Error()
			}
			a.applyData(request.view, d)
		})
	}()
}

func (a *App) fetch(request pageRequest) viewData {
	var d viewData
	recordError := func(err error) {
		if err != nil && d.err == nil {
			d.err = err
		}
	}

	h, err := a.client.health()
	if err != nil {
		d.err = err
		return d
	}
	d.health = &h

	switch request.view {
	case "today", "library", "subscriptions":
		if !request.background {
			d.categories, err = a.client.aiCategories()
			recordError(err)
			d.feeds, err = a.client.listCustomFeeds()
			recordError(err)
		}
		if request.view == "today" {
			today := time.Now().Format("2006-01-02")
			var reports []ReportListItem
			reports, err = a.client.dailyList(2)
			recordError(err)
			if err == nil {
				d.todayDaily = &DailyReport{}
				for _, report := range reports {
					if report.ReportDate == today {
						digest, err := a.client.daily(report.ReportDate, report.ReportType)
						recordError(err)
						if err == nil {
							d.todayDaily = &digest
						} else {
							d.todayDaily = nil
						}
						break
					}
				}
			}
			picks, err := a.client.qualityItems(Filter{Mode: "quality", ScoreMin: 7, Since: startOfToday()}, "")
			recordError(err)
			if err == nil {
				d.todayPicks = append([]Item{}, picks.Items...)
			}
			d.unhealthy, err = a.client.listUnhealthySources()
			recordError(err)
			if err == nil && d.unhealthy == nil {
				d.unhealthy = []Source{}
			}
		}
	case "readlater":
		if !request.background {
			d.feeds, err = a.client.listCustomFeeds()
			recordError(err)
		}
	case "sources":
		d.sources, err = a.client.sources()
		recordError(err)
		if err == nil && d.sources == nil {
			d.sources = []Source{}
		}
		if !request.background {
			d.providers, err = a.client.sourceProviders()
			recordError(err)
		}
	case "news":
		d.sources, err = a.client.sources()
		recordError(err)
		if err == nil && d.sources == nil {
			d.sources = []Source{}
		}
		d.captures, err = a.client.captures()
		recordError(err)
		if err == nil && d.captures == nil {
			d.captures = []ExtractRecord{}
		}
		d.captureLogs, err = a.client.captureLogs(50)
		recordError(err)
		if err == nil && d.captureLogs == nil {
			d.captureLogs = []CaptureLog{}
		}
	case "ai":
		stats, err := a.client.aiStats()
		recordError(err)
		if err == nil {
			d.aiStats = &stats
		}
		d.aiUsage, err = a.client.aiUsage()
		recordError(err)
		d.categories, err = a.client.aiCategories()
		recordError(err)
	case "daily":
		digest, err := a.client.daily(request.date, request.reportType)
		recordError(err)
		if err == nil {
			d.daily = &digest
		}
		d.dailyList, err = a.client.dailyList(30)
		recordError(err)
		if err == nil && d.dailyList == nil {
			d.dailyList = []ReportListItem{}
		}
		date := ""
		if request.scopedLogs {
			date = request.date
		}
		d.taskLogs, err = a.client.taskLogs(request.logFilter, date, request.reportType, 40)
		recordError(err)
		if err == nil && d.taskLogs == nil {
			d.taskLogs = []TaskLog{}
		}
	case "apihub":
		desktop, err := a.client.desktopSettings()
		recordError(err)
		if err == nil {
			d.desktop = &desktop
		}
	case "settings":
		desktop, err := a.client.desktopSettings()
		recordError(err)
		if err == nil {
			d.desktop = &desktop
		}
		d.aiSettings, err = a.client.aiSettings()
		recordError(err)
		stats, err := a.client.aiStats()
		recordError(err)
		if err == nil {
			d.aiStats = &stats
		}
		d.aiUsage, err = a.client.aiUsage()
		recordError(err)
		d.asrEnv, err = a.client.asrEnv()
		recordError(err)
	}
	// The sidebar needs the catalog on launch and while reading. The source
	// and capture pages already load it as part of their own data.
	if request.view != "sources" && request.view != "news" {
		if sources, err := a.client.sources(); err == nil {
			d.sources = append([]Source{}, sources...)
		}
	}
	return d
}

func (a *App) applyData(view string, d viewData) {
	if d.health != nil {
		a.health.Status = d.health.Status
		a.health.Timestamp = d.health.Timestamp
		if a.browsers == nil {
			a.health.BrowserConnected = d.health.BrowserConnected
			a.health.BrowserCount = d.health.BrowserCount
		}
	}

	if d.categories != nil {
		a.aiCategories = d.categories
	}
	if d.dailyList != nil {
		a.dailyList = d.dailyList
	}
	if d.sources != nil {
		a.sources = d.sources
	}
	if d.providers != nil {
		a.providers = d.providers
	}
	if d.feeds != nil {
		a.customFeeds = d.feeds
	}
	if d.unhealthy != nil {
		a.unhealthySources = d.unhealthy
	}
	if view == "today" {
		if d.todayDaily != nil {
			a.todayDaily = nil
			if d.todayDaily.Success && (d.todayDaily.Content != "" || d.todayDaily.HTMLContent != "") {
				a.todayDaily = d.todayDaily
			}
		}
		if d.todayPicks != nil {
			a.todayPicks = d.todayPicks
		}
	}
	if d.captures != nil {
		a.captures = d.captures
	}
	if d.captureLogs != nil {
		a.captureLogs = d.captureLogs
	}
	if d.aiSettings != nil {
		a.aiSettings = d.aiSettings
		// Rebuild from the server copy: the first frame of a view may have
		// created a draft from defaults before settings arrived, and keeping it
		// would silently overwrite the real profiles on save.
		a.aiDraft = nil
		a.initAIDraft()
	}
	if d.aiStats != nil {
		a.aiStats = *d.aiStats
	}
	if d.aiUsage != nil {
		a.aiUsage = d.aiUsage
	}
	if d.desktop != nil {
		a.desktop = *d.desktop
		a.tokenDraft = d.desktop.APIToken
		a.externalDraft = d.desktop.ExternalEnabled
		a.apiEnabledDraft = d.desktop.APIEnabled
		a.mcpEnabledDraft = d.desktop.MCPEnabled
		if d.desktop.RetentionDays > 0 {
			a.retentionDays = config.ClampRetentionDays(d.desktop.RetentionDays)
			a.retentionInput = fmt.Sprintf("%d", a.retentionDays)
		}
	}
	if d.asrEnv != nil {
		a.asrEnv = d.asrEnv
	}
	adopt := view == "daily" && a.adoptNewestDaily(d)
	if d.daily != nil && !adopt {
		a.daily = d.daily
	}
	if view == "daily" {
		a.taskLogs = d.taskLogs
	}
	if adopt {
		// The pane keeps loading rather than flashing "none" for the day and
		// type the page is leaving.
		a.reloadView("daily")
	}
}

// adoptNewestDaily opens the newest report the first time the page lands on a
// day and type that were never generated. Without it an empty pane hides the
// thirty reports the rail right beside it lists.
func (a *App) adoptNewestDaily(d viewData) bool {
	if a.dailyPicked || len(a.dailyList) == 0 {
		return false
	}
	// The request for a day and type never generated answers 200 with
	// success:true and no content, so an empty report is the "none" the pane
	// shows, not a report worth staying on.
	if d.daily != nil && d.daily.Success && (d.daily.Content != "" || d.daily.HTMLContent != "") {
		return false
	}
	newest := a.dailyList[0]
	if newest.ReportDate == a.dailyDate && newest.ReportType == a.dailyType {
		return false
	}
	a.dailyDate = newest.ReportDate
	a.dailyDateDraft = newest.ReportDate
	a.dailyType = newest.ReportType
	a.dailyPicked = true
	return true
}

func (a *App) reloadView(view string) {
	switch view {
	case "devices", "apihub":
		a.browserRefresh.invalidate()
	case "today", "library", "subscriptions", "readlater", "sources":
		a.statsRefresh.invalidate()
	}
	if a.view != view {
		return
	}
	a.loadedView = ""
	a.loading = ""
	a.ensureData()
}

func (a *App) currentItems() []Item {
	if items, ok := a.viewItems[a.view]; ok {
		return items
	}
	return a.items
}

// --- item actions ---

func (a *App) openReader(it Item) {
	a.selectedItemID = it.ID
	a.reader.Open = true
	a.reader.Item = &it
	a.reader.Analysis = nil
	a.reader.Loading = true
	a.reader.Err = ""
	a.reader.Blocks = nil
	a.reader.Translation = a.translations[it.ID]
	a.reader.Translating = false
	a.reader.TranslateErr = ""
	if a.reader.Translation != nil {
		a.reader.TranslateMode = "bilingual"
	} else {
		a.reader.TranslateMode = "off"
	}
	a.chat.Open = false
	a.chat.Draft = ""
	a.reader.seq++
	seq := a.reader.seq
	id := it.ID
	go func() {
		detail, err := a.client.item(id)
		var an *Analysis
		if err == nil {
			an, _ = a.client.analysis(id)
		}
		a.post(func() {
			if seq != a.reader.seq {
				return
			}
			a.reader.Loading = false
			if err != nil {
				a.reader.Err = err.Error()
				return
			}
			item := detail.Item
			if item.ID == 0 {
				item = it
			}
			a.reader.Item = &item
			a.reader.Analysis = an
			a.reader.detail = detail
			a.reader.Translation = a.translations[item.ID]
			if a.reader.Translation != nil {
				a.reader.TranslateMode = "bilingual"
			}
			page := a.buildReaderPage(item, detail, an, a.reader.Translation, a.reader.TranslateMode)
			a.reader.Blocks = page.Blocks
			a.loadReader(page.HTML, item.URL)
			if item.ReadStatus == 0 {
				a.markRead(item, true)
			}
		})
	}()
}

func (a *App) findItem(id int64) *Item {
	for i := range a.items {
		if a.items[i].ID == id {
			return &a.items[i]
		}
	}
	for k := range a.viewItems {
		for i := range a.viewItems[k] {
			if a.viewItems[k][i].ID == id {
				return &a.viewItems[k][i]
			}
		}
	}
	return nil
}

func (a *App) toggleStar(it Item) {
	next := it.Starred != 1
	go func() {
		if err := a.client.star(it.ID, next); err != nil {
			a.notifyErr(err.Error())
			return
		}
		a.post(func() {
			if p := a.findItem(it.ID); p != nil {
				if next {
					p.Starred = 1
				} else {
					p.Starred = 0
				}
			}
			if a.reader.Item != nil && a.reader.Item.ID == it.ID {
				if next {
					a.reader.Item.Starred = 1
				} else {
					a.reader.Item.Starred = 0
				}
			}
			a.statsRefresh.invalidate()
		})
	}()
}

func (a *App) markRead(it Item, read bool) {
	status := 0
	if read {
		status = 1
	}
	a.setItemReadStatus(it, status, "")
}

func (a *App) reanalyze(it Item) {
	a.runAsync(tr("Analysis updated"), func() error {
		analysis, err := a.client.reanalyze(it.ID)
		if err != nil {
			return err
		}
		a.post(func() {
			a.refreshContentAfterWrite()
			if a.reader.Open && a.reader.Item != nil && a.reader.Item.ID == it.ID {
				a.reader.Analysis = analysis
				if analysis != nil {
					a.reader.Item.QualityScore = analysis.QualityScore
				}
				a.reloadReaderDocument()
			}
		})
		return nil
	})
}

func (a *App) runAsync(success string, fn func() error) {
	go func() {
		err := fn()
		a.post(func() {
			if err != nil {
				a.toasts = append(a.toasts, toastMsg{Text: err.Error(), Error: true})
				return
			}
			if success != "" {
				a.toasts = append(a.toasts, toastMsg{Text: success})
			}
		})
	}()
}

// --- dialogs ---

func (a *App) dialogs() {
	if a.confirm != nil && a.confirm.Open {
		// The stock AlertDialog cannot animate its panel, so the confirmation
		// uses the same animated dialog surface as everything else.
		ui.DialogBase(a.dialogOpen(&a.confirm.Open), func(backdrop, panel ui.Element) {
			dialogBackdrop(backdrop)
			dialogChrome(panel, s.MinWidth(300), s.MaxWidth(420), s.Padding(20), s.Gap(14))
			title := a.confirm.Title
			msg := a.confirm.Message
			action := a.confirm.ActionLabel
			if action == "" {
				action = tr("OK")
			}
			ui.Text(title).Style(s.FontSize(15.5), s.FontWeight(650), s.LetterSpacing(-0.1), s.MaxLines(2))
			if msg != "" {
				ui.Text(msg).Style(s.FontSize(12.5), s.TextColor(textSoft()), s.LineHeight(1.5), s.MaxLines(6))
			}
			ui.Row().Style(s.Gap(8), s.Justify(s.End), s.NoShrink(true)).Children(func() {
				quietButton(tr("Cancel")).OnClick(a.action(func() {
					a.confirm.Open = false
				}))
				primaryButton(action, false).OnClick(a.action(func() {
					a.confirm.Open = false
					if run := a.confirm.Run; run != nil {
						a.runAsync("", run)
					}
				}))
			})
		})
	}
	a.sourceDialog()
	a.saveFeedDialog()
	a.pluginEditorDialog()
	ui.Dynamic(func() {
		a.logsRevision.Get()
		a.sourceLogsDialog()
	})
	a.captureLogsDialog()
	a.consentDialog()
	a.onboardingDialog()
	a.commandPalette()
}

func (a *App) ensureCommandPalette() *command.State {
	if a.cmdPalette == nil {
		a.cmdPalette = command.NewState()
	}
	return a.cmdPalette
}

func (a *App) commandPalette() {
	pal := a.ensureCommandPalette()
	items := []command.Item{
		{ID: "go:workspace:today", Title: tr("Workspace · Discover topics"), Detail: tr("1. Discover"), Keywords: "workspace discover topics 选题 发现"},
		{ID: "go:workspace:history", Title: tr("Workspace · Writing studio"), Detail: tr("2. Create"), Keywords: "workspace draft create 创作 草稿"},
		{ID: "go:workspace:published", Title: tr("Workspace · Publish & review"), Detail: tr("3. Review"), Keywords: "workspace review published 复盘 已发布"},
		{ID: "go:workspace:sources", Title: tr("Workspace · Data & setup"), Detail: tr("4. Setup"), Keywords: "workspace sources setup 数据源 配置"},
		{ID: "act:workspace:collect", Title: tr("Collect workspace sources now"), Detail: tr("Workspace"), Keywords: "collect fetch 搜集 抓取"},
		{ID: "act:workspace:blank", Title: tr("New blank draft"), Detail: tr("2. Create"), Keywords: "new draft 空白稿 草稿"},
		{ID: "go:today", Title: tr("Today"), Keywords: "today 今天"},
		{ID: "go:library", Title: tr("Library"), Keywords: "library 内容库"},
		{ID: "go:readlater", Title: tr("Read Later"), Keywords: "later 稍后读"},
		{ID: "go:daily", Title: tr("AI Daily"), Keywords: "daily 日报"},
		{ID: "go:sources", Title: tr("RSS Feeds"), Keywords: "sources feeds 订阅"},
		{ID: "go:settings", Title: tr("Settings"), Keywords: "settings 设置"},
	}
	command.Palette(pal, items, func(id string) {
		a.action(func() {
			switch id {
			case "go:workspace:today":
				a.navigateFromSidebar("workspace")
				a.desk.navigate("today")
			case "go:workspace:history":
				a.navigateFromSidebar("workspace")
				a.desk.navigate("history")
			case "go:workspace:published":
				a.navigateFromSidebar("workspace")
				a.desk.navigate("published")
			case "go:workspace:sources":
				a.navigateFromSidebar("workspace")
				a.desk.navigate("sources")
			case "act:workspace:collect":
				a.navigateFromSidebar("workspace")
				a.collectDesk()
			case "act:workspace:blank":
				a.navigateFromSidebar("workspace")
				a.desk.navigate("history")
				a.manageDraft(nil)
			case "go:today":
				a.navigateFromSidebar("today")
			case "go:library":
				a.navigateFromSidebar("library")
			case "go:readlater":
				a.navigateFromSidebar("readlater")
			case "go:daily":
				a.navigateFromSidebar("daily")
			case "go:sources":
				a.navigateFromSidebar("sources")
			case "go:settings":
				a.navigateFromSidebar("settings")
			}
		})()
	})
}

func (a *App) ask(title, message, action string, run func() error) {
	a.confirm.Open = true
	a.confirm.Title = title
	a.confirm.Message = message
	a.confirm.ActionLabel = action
	a.confirm.Run = run
}

// --- helpers shared by views ---

func (a *App) filter(view string) {
	f := a.filters[view]
	if f == nil {
		return
	}
	modes := []struct{ id, label string }{
		{"all", tr("All")}, {"unread", tr("Unread")}, {"starred", tr("Starred")}, {"quality", tr("AI picks")},
	}
	ui.Row().Style(s.Gap(10), s.Wrap(true), s.Align(s.Center)).Children(func() {
		// The modes are one segmented control: a row of separately filled
		// buttons reads as four competing actions.
		labels := make([]string, len(modes))
		idx := 0
		for i, m := range modes {
			labels[i] = m.label
			if f.Mode == m.id {
				idx = i
			}
		}
		segmentedInput(&idx, labels...).OnChange(a.action(func() {
			f.Mode = modes[idx].id
			if f.Mode == "quality" {
				f.ScoreMin = 7
			}
			a.reloadItems(view)
		}))
		if f.Mode == "quality" {
			for _, cat := range a.aiCategories {
				if cat.Count == 0 {
					continue
				}
				cat := cat
				b := pill(categoryDisplay(cat.Name), f.AICategory == cat.Name)
				b.OnClick(a.action(func() {
					if f.AICategory == cat.Name {
						f.AICategory = ""
					} else {
						f.AICategory = cat.Name
					}
					a.reloadItems(view)
				}))
			}
		} else if f.SourceCategory != "" {
			pill(categoryDisplay(f.SourceCategory), true).OnClick(a.action(func() {
				f.SourceCategory = ""
				a.reloadItems(view)
			}))
		}
		if f.SourceID != "" && view != "subscriptions" {
			pill(tr("Source · %s", truncate(a.sourceDisplayName(f.SourceID), 18)), true).OnClick(a.action(func() {
				f.SourceID = ""
				a.reloadItems(view)
			}))
		}
		if f.Query != "" {
			pill(tr("Search: %s", truncate(f.Query, 18)), true).OnClick(a.action(func() {
				f.Query = ""
				a.searchDraft = ""
				a.reloadItems(view)
			}))
		}
		if f.Mode != "all" || f.Query != "" || f.AICategory != "" || f.SourceCategory != "" || (f.SourceID != "" && view != "subscriptions") {
			quietButton(tr("Clear filters")).Style(s.FontSize(11.5)).OnClick(a.action(func() {
				if view == "subscriptions" {
					scope, id := f.SubscriptionScope, f.SourceID
					*f = *newFilter()
					f.SubscriptionScope, f.SourceID = scope, id
				} else {
					*f = *newFilter()
				}
				a.searchDraft = ""
				a.reloadItems(view)
			}))
		}
	})
}

func (a *App) searchBar(view string) {
	c := ui.Current()
	f := a.filters[view]
	if f == nil {
		return
	}
	apply := func() {
		if a.cancelSearch != nil {
			a.cancelSearch()
			a.cancelSearch = nil
		}
		if a.view == view && a.filters[view] == f {
			if query := strings.TrimSpace(a.searchDraft); f.Query != query {
				f.Query = query
				a.reloadItems(view)
				a.invalidateView()
			}
		}
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		field := searchInput(&a.searchDraft).Placeholder(tr("Search titles, summaries and content…"))
		field.Style(s.Grow(1), s.Height(36)).Label(tr("Search"))
		if a.canTriage() {
			ui.DynamicOn(field.FocusWithin, func(editing bool) {
				if !editing {
					a.bindTriageShortcuts()
				}
			})
		}
		if a.focusSearch {
			field.AutoFocus()
			a.focusSearch = false
		}
		field.OnChange(func() {
			if a.cancelSearch != nil {
				a.cancelSearch()
			}
			a.cancelSearch = c.After(350*time.Millisecond, apply)
		}).OnSubmit(apply)
	})
}

func (a *App) errorBanner() {
	message := a.errText
	if message == "" {
		message = a.listErr
	}
	if message == "" {
		return
	}

	ui.Row().Style(s.Padding(10, 14), s.Background(s.Palette.Danger.Alpha(0.08)), s.Radius(10), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(message).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Grow(1))
		quietButton(tr("Retry")).Style(s.FontSize(12)).OnClick(a.action(func() {
			a.errText = ""
			a.reloadView(a.view)
		}))
	})
}

func (a *App) contentWidth() float32 {
	c := ui.Current()
	w := c.Size().Get().Width
	usable := w - sidebarWidth
	if a.reader.Open && readerEligible(a.view) {
		usable = usable * (100 - a.splitPosition().Get()) / 100
	}
	return usable
}

// centered holds a page column at maxWidth and centers it once the window is
// wider, so a large window doesn't leave the page hugging the left edge.
// centeredIn centers a column of at most maxWidth inside avail, so a page
// narrower than its pane sits in the middle instead of hugging the left.
func centeredIn(avail, maxWidth float32, fn func()) {
	w := avail
	if w > maxWidth {
		w = maxWidth
	}
	if w < 0 {
		w = 0
	}
	ui.Row().Style(s.Justify(s.Center), s.Align(s.Start)).Children(func() {
		ui.Column().Style(s.Width(w)).Children(fn)
	})
}

func (a *App) cardColumns() int {
	n := int((a.contentWidth() - 64) / 280)
	if n < 1 {
		n = 1
	}
	if n > 4 {
		n = 4
	}
	return n
}
