// Package twitter is a server-side site adapter for X/Twitter. It turns
// intent-level requests (search / home timeline / likes) into the generic
// "intercept" browser primitive, then filters and parses the captured GraphQL
// responses into structured tweets.
//
// Design: docs/browser-executor-plan.md §5 and §7. The browser hook captures
// every data response generically; all operation-specific filtering and
// parsing lives here so a site redesign only touches this file.
package twitter

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"go-server/internal/domain/capture"
	"go-server/internal/infrastructure/browserws"
)

// Tweet is a structured tweet extracted from a GraphQL response.
type Tweet struct {
	Counters      map[string]any `json:"-"`
	ID            string         `json:"id"`
	Text          string         `json:"text"`
	Author        string         `json:"author"`      // @screen_name
	AuthorName    string         `json:"author_name"` // display name
	CreatedAt     string         `json:"created_at"`
	FavoriteCount int            `json:"favorite_count"`
	RetweetCount  int            `json:"retweet_count"`
	ReplyCount    int            `json:"reply_count"`
	QuoteCount    int            `json:"quote_count"`
	ViewCount     int            `json:"view_count,omitempty"`
	URL           string         `json:"url"`
	Media         []string       `json:"media,omitempty"`
	Links         []string       `json:"links,omitempty"`
	IsArticle     bool           `json:"is_article,omitempty"`
	ArticleTitle  string         `json:"article_title,omitempty"`
	ArticleText   string         `json:"article_text,omitempty"`
	ArticleURL    string         `json:"article_url,omitempty"`
}

// capturedRecord mirrors one item produced by the browser intercept hook.
type capturedRecord struct {
	URL           string `json:"url"`
	Status        int    `json:"status"`
	Method        string `json:"method"`
	Body          string `json:"body"`
	BodyBytes     int    `json:"bodyBytes"`
	BodyTruncated bool   `json:"bodyTruncated"`
	TS            int64  `json:"ts"`
}

// interceptMaxBodyBytes is the per-response body budget for intercepted X
// responses. Home timeline GraphQL payloads routinely run 250–400 KiB, and the
// extension's 256 KiB default cuts them mid-JSON — a truncated body cannot be
// parsed, which surfaces as a misleading "no tweets captured". Keep this below
// the hook's 5 MiB hard cap (larger bodies are dropped entirely).
const interceptMaxBodyBytes = 4 << 20

// Sender is the subset of the WebSocket manager this adapter needs.
type Sender interface {
	ResolveBrowserConnID(name string) (string, error)
	SendMessage(ctx context.Context, req *capture.BrowserRequest, targetConnID string) (*capture.BrowserResponse, error)
}

var _ Sender = (*browserws.WebSocketManager)(nil)

// senderUnavailable catches both a nil interface and a typed nil pointer
// (e.g. a nil *WebSocketManager passed from a headless caller).
func senderUnavailable(wm Sender) bool {
	if wm == nil {
		return true
	}
	v := reflect.ValueOf(wm)
	return v.Kind() == reflect.Ptr && v.IsNil()
}

// Options controls a fetch.
type Options struct {
	Browser      string
	Limit        int
	ScrollRounds int
	// FxEmbed is the optional free FxEmbed/FxTwitter API client. When set,
	// operations it supports (search / profile / single status) try it before
	// the browser extension and fall back to the browser on any failure,
	// including rate limiting. Home timeline and likes stay browser-only.
	FxEmbed *FxEmbedClient
}

func (o Options) scrollRounds(def int) int {
	if o.ScrollRounds > 0 {
		return o.ScrollRounds
	}
	return def
}

func (o Options) limit(def int) int {
	if o.Limit > 0 {
		return o.Limit
	}
	return def
}

// FetchResult is the parsed tweets plus diagnostics describing how the
// intercepted responses became tweets. The counters are what the fetch log
// shows when a run adds nothing, so a browser that loaded the timeline but
// yielded no stored items can still explain where the entries went.
type FetchResult struct {
	Tweets []Tweet
	Stats  FetchStats
}

// FetchStats captures the parse pipeline counters for one intercept run.
type FetchStats struct {
	Provider        string
	FallbackReason  string
	Captures        int
	MatchedOps      int
	TruncatedBodies int
	ParseErrors     int
	RawTweets       int
	SkippedNoID     int
	DuplicateTweets int
	Tweets          int
}

// Search runs an X search and returns matching tweets.
func Search(ctx context.Context, wm Sender, logger *zap.Logger, query string, opts Options) ([]Tweet, error) {
	res, err := SearchDetailed(ctx, wm, logger, query, opts)
	return res.Tweets, err
}

// SearchDetailed is Search plus response diagnostics.
func SearchDetailed(ctx context.Context, wm Sender, logger *zap.Logger, query string, opts Options) (FetchResult, error) {
	if strings.TrimSpace(query) == "" {
		return FetchResult{}, fmt.Errorf("query is required")
	}
	limit := opts.limit(40)
	var fxFallback *fxEmbedFallback
	if opts.FxEmbed != nil {
		res, err := opts.FxEmbed.Search(ctx, query, limit)
		if err == nil && len(res.Tweets) > 0 {
			return res, nil
		}
		fxFallback = newFxEmbedFallback("search", err)
		logFxEmbedFallback(logger, fxFallback)
	}
	res, err := searchViaBrowser(ctx, wm, logger, query, opts, limit)
	return finishWithFallback(res, err, fxFallback)
}

func searchViaBrowser(ctx context.Context, wm Sender, logger *zap.Logger, query string, opts Options, limit int) (FetchResult, error) {
	pageURL := "https://x.com/search?q=" + url.QueryEscape(query) + "&f=top"
	return runIntercept(ctx, wm, logger, opts.Browser, pageURL, []string{"SearchTimeline"}, opts.scrollRounds(5), limit)
}

// ProfileDetailed reads a user's recent posts, preferring FxEmbed when
// configured and falling back to the browser extension.
func ProfileDetailed(ctx context.Context, wm Sender, logger *zap.Logger, handle string, opts Options) (FetchResult, error) {
	handle = strings.TrimPrefix(strings.TrimSpace(handle), "@")
	if handle == "" {
		return FetchResult{}, fmt.Errorf("handle is required")
	}
	limit := opts.limit(40)
	var fxFallback *fxEmbedFallback
	if opts.FxEmbed != nil {
		res, err := opts.FxEmbed.ProfileStatuses(ctx, handle, limit)
		if err == nil && len(res.Tweets) > 0 {
			return res, nil
		}
		fxFallback = newFxEmbedFallback("profile", err)
		logFxEmbedFallback(logger, fxFallback)
	}
	pageURL := "https://x.com/" + url.PathEscape(handle)
	res, err := runIntercept(ctx, wm, logger, opts.Browser, pageURL, []string{"UserTweets", "UserTweetsAndReplies"}, opts.scrollRounds(5), limit)
	return finishWithFallback(res, err, fxFallback)
}

// StatusDetailed reads one post by id, preferring FxEmbed when configured and
// falling back to the browser extension.
func StatusDetailed(ctx context.Context, wm Sender, logger *zap.Logger, id string, opts Options) (FetchResult, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return FetchResult{}, fmt.Errorf("status id is required")
	}
	limit := opts.limit(1)
	var fxFallback *fxEmbedFallback
	if opts.FxEmbed != nil {
		res, err := opts.FxEmbed.Status(ctx, id)
		if err == nil && len(res.Tweets) > 0 {
			return res, nil
		}
		fxFallback = newFxEmbedFallback("status", err)
		logFxEmbedFallback(logger, fxFallback)
	}
	pageURL := "https://x.com/i/status/" + url.PathEscape(id)
	res, err := runIntercept(ctx, wm, logger, opts.Browser, pageURL, []string{"TweetResultByRestId", "TweetDetail"}, 1, limit)
	return finishWithFallback(res, err, fxFallback)
}

type fxEmbedFallback struct {
	op  string
	err error
}

func newFxEmbedFallback(op string, err error) *fxEmbedFallback {
	return &fxEmbedFallback{op: op, err: err}
}

func (f *fxEmbedFallback) describe() string {
	if f == nil {
		return ""
	}
	if f.err != nil {
		return f.err.Error()
	}
	return "FxEmbed 未返回推文"
}

func logFxEmbedFallback(logger *zap.Logger, fallback *fxEmbedFallback) {
	if logger == nil || fallback == nil {
		return
	}
	logger.Warn("fxembed failed; falling back to browser extension",
		zap.String("op", fallback.op),
		zap.String("reason", fallback.describe()),
	)
}

func finishWithFallback(res FetchResult, err error, fallback *fxEmbedFallback) (FetchResult, error) {
	if err != nil {
		if fallback != nil {
			return FetchResult{}, fmt.Errorf("FxEmbed 抓取失败（%s），浏览器扩展回退也失败：%w", fallback.describe(), err)
		}
		return FetchResult{}, err
	}
	if fallback != nil {
		res.Stats.Provider = "browser_fallback"
		res.Stats.FallbackReason = fallback.describe()
	}
	return res, nil
}

// Timeline reads the home timeline. kind is "for_you" or "following".
func Timeline(ctx context.Context, wm Sender, logger *zap.Logger, kind string, opts Options) ([]Tweet, error) {
	res, err := TimelineDetailed(ctx, wm, logger, kind, opts)
	return res.Tweets, err
}

// TimelineDetailed is Timeline plus response diagnostics.
func TimelineDetailed(ctx context.Context, wm Sender, logger *zap.Logger, kind string, opts Options) (FetchResult, error) {
	pageURL := "https://x.com/home"
	ops := []string{"HomeTimeline", "HomeLatestTimeline"}
	if kind == "following" || kind == "latest" {
		// X switches to HomeLatestTimeline when the "Following" tab is active;
		// landing on /home defaults to "For you". We still match both ops so the
		// adapter works regardless of which tab the user last left selected.
		pageURL = "https://x.com/home"
	}
	return runIntercept(ctx, wm, logger, opts.Browser, pageURL, ops, opts.scrollRounds(6), opts.limit(40))
}

// Likes reads the current logged-in user's likes history.
//
// X exposes the likes history at https://x.com/i/history/likes; the old
// per-handle /<handle>/likes page is no longer used. The browser must be
// logged in, and the result always belongs to that account.
//
// NOTE: X's GraphQL shape changes frequently; callers must treat an empty
// result as "verify page/endpoint still accessible", not as "no likes".
// See docs/browser-executor-plan.md §7.2.
func Likes(ctx context.Context, wm Sender, logger *zap.Logger, opts Options) ([]Tweet, error) {
	res, err := LikesDetailed(ctx, wm, logger, opts)
	return res.Tweets, err
}

// LikesDetailed is Likes plus response diagnostics.
//
// As of X's Relay/TanStack Start migration, https://x.com/i/history/likes
// embeds the first page of liked tweets (cursor=null, ~20 items) inside the
// SSR HTML response (in a serialized JSON string containing
// "favorites_by_time_timeline_v2") without firing a fetch/XHR for page 1.
// Subsequent pages are fetched via GraphQL operation "likesQuery" (lowercase),
// whereas the legacy page used "Likes". We therefore fetch the SSR HTML first
// via fetchInPage to avoid missing the newest likes, then intercept
// "Likes"/"likesQuery" for remaining pages when more than the first page is
// requested (or when SSR returns no embedded timeline).
func LikesDetailed(ctx context.Context, wm Sender, logger *zap.Logger, opts Options) (FetchResult, error) {
	const pageURL = "https://x.com/i/history/likes"
	limit := opts.limit(60)
	opNames := []string{"Likes", "likesQuery"}

	if senderUnavailable(wm) {
		return FetchResult{}, fmt.Errorf("browser not available: browser extension is not connected")
	}
	if _, err := wm.ResolveBrowserConnID(opts.Browser); err != nil {
		return FetchResult{}, fmt.Errorf("browser not available: %w", err)
	}

	ssrTweets, ssrStats, ssrErr := fetchEmbeddedLikes(ctx, wm, logger, opts.Browser, pageURL, limit)
	if ssrErr != nil && logger != nil {
		logger.Warn("twitter likes SSR fetch failed; falling back to intercept",
			zap.String("url", pageURL),
			zap.Error(ssrErr),
		)
	}
	if len(ssrTweets) >= limit {
		ssrStats.Tweets = len(ssrTweets)
		return FetchResult{Tweets: ssrTweets[:limit], Stats: ssrStats}, nil
	}

	scrollRounds := opts.scrollRounds(8)
	if opts.ScrollRounds <= 0 && len(ssrTweets) > 0 {
		remaining := limit - len(ssrTweets)
		rounds := (remaining+19)/20 + 1
		if rounds < 2 {
			rounds = 2
		}
		if rounds > 8 {
			rounds = 8
		}
		scrollRounds = rounds
	}

	res, err := runIntercept(ctx, wm, logger, opts.Browser, pageURL, opNames, scrollRounds, limit)
	if err != nil {
		if len(ssrTweets) > 0 {
			if logger != nil {
				logger.Warn("twitter likes intercept failed after SSR capture; returning SSR tweets",
					zap.Int("ssr_tweets", len(ssrTweets)),
					zap.Error(err),
				)
			}
			ssrStats.Tweets = len(ssrTweets)
			return FetchResult{Tweets: ssrTweets, Stats: ssrStats}, nil
		}
		return FetchResult{}, err
	}
	if len(ssrTweets) == 0 {
		return res, nil
	}

	merged := make([]Tweet, 0, limit)
	seen := make(map[string]struct{}, len(ssrTweets)+len(res.Tweets))
	stats := FetchStats{
		Captures:        ssrStats.Captures + res.Stats.Captures,
		MatchedOps:      ssrStats.MatchedOps + res.Stats.MatchedOps,
		TruncatedBodies: ssrStats.TruncatedBodies + res.Stats.TruncatedBodies,
		ParseErrors:     ssrStats.ParseErrors + res.Stats.ParseErrors,
		RawTweets:       ssrStats.RawTweets + res.Stats.RawTweets,
		SkippedNoID:     ssrStats.SkippedNoID + res.Stats.SkippedNoID,
		DuplicateTweets: ssrStats.DuplicateTweets + res.Stats.DuplicateTweets,
	}
	for _, t := range ssrTweets {
		if len(merged) >= limit {
			break
		}
		seen[t.ID] = struct{}{}
		merged = append(merged, t)
	}
	for _, t := range res.Tweets {
		if len(merged) >= limit {
			break
		}
		if _, dup := seen[t.ID]; dup {
			stats.DuplicateTweets++
			continue
		}
		seen[t.ID] = struct{}{}
		merged = append(merged, t)
	}
	stats.Tweets = len(merged)
	return FetchResult{Tweets: merged, Stats: stats}, nil
}

const likesSSRMarker = "favorites_by_time_timeline_v2"

func fetchEmbeddedLikes(ctx context.Context, wm Sender, logger *zap.Logger, browser, pageURL string, limit int) ([]Tweet, FetchStats, error) {
	if senderUnavailable(wm) {
		return nil, FetchStats{}, fmt.Errorf("browser not available: browser extension is not connected")
	}
	connID, err := wm.ResolveBrowserConnID(browser)
	if err != nil {
		return nil, FetchStats{}, fmt.Errorf("browser not available: %w", err)
	}
	req := &capture.BrowserRequest{
		Source:   "mcp_client",
		Action:   "mcp_request",
		Command:  "fetchInPage",
		URL:      pageURL,
		CloseTab: true,
		Params: map[string]any{
			"requestUrl":  pageURL,
			"method":      "GET",
			"credentials": "include",
		},
	}
	resp, err := wm.SendMessage(ctx, req, connID)
	if err != nil {
		return nil, FetchStats{}, fmt.Errorf("fetchInPage failed: %w", err)
	}
	if !resp.Success && resp.Error != "" {
		return nil, FetchStats{}, fmt.Errorf("fetchInPage error: %s", resp.Error)
	}
	if resp.Result.Text == "" {
		return nil, FetchStats{}, nil
	}

	payloads := extractEmbeddedTimelineJSON(resp.Result.Text, likesSSRMarker)
	if len(payloads) == 0 {
		return nil, FetchStats{}, nil
	}

	var stats FetchStats
	stats.Captures = len(payloads)
	tweets := make([]Tweet, 0, limit)
	seen := make(map[string]struct{})
	for _, body := range payloads {
		stats.MatchedOps++
		parsed, ok := parseTweets(body)
		if !ok {
			stats.ParseErrors++
			continue
		}
		stats.RawTweets += len(parsed)
		for _, t := range parsed {
			if t.ID == "" {
				stats.SkippedNoID++
				continue
			}
			if _, dup := seen[t.ID]; dup {
				stats.DuplicateTweets++
				continue
			}
			seen[t.ID] = struct{}{}
			tweets = append(tweets, t)
			if len(tweets) >= limit {
				break
			}
		}
		if len(tweets) >= limit {
			break
		}
	}
	stats.Tweets = len(tweets)
	if logger != nil {
		logger.Info("twitter likes SSR parsed",
			zap.String("url", pageURL),
			zap.Int("payloads", len(payloads)),
			zap.Int("tweets", len(tweets)),
		)
	}
	return tweets, stats, nil
}

// extractEmbeddedTimelineJSON locates GraphQL JSON payloads embedded inside an
// SSR HTML document (either as a JSON-escaped JS string literal like
// "{\"data\":{...\"<marker>\":...}}" or as a raw JSON object).
func extractEmbeddedTimelineJSON(html, marker string) []string {
	var out []string
	seen := make(map[string]struct{})
	searchFrom := 0
	for searchFrom < len(html) {
		rel := strings.Index(html[searchFrom:], marker)
		if rel < 0 {
			break
		}
		idx := searchFrom + rel
		searchFrom = idx + len(marker)

		// Case 1: JSON-escaped JS string literal (e.g. value:"{\"data\":{...}}")
		if escStart := strings.LastIndex(html[:idx], `{\"data\":`); escStart > 0 && html[escStart-1] == '"' {
			dec := json.NewDecoder(strings.NewReader(html[escStart-1:]))
			var decoded string
			if err := dec.Decode(&decoded); err == nil && strings.Contains(decoded, marker) {
				if _, dup := seen[decoded]; !dup {
					seen[decoded] = struct{}{}
					out = append(out, decoded)
				}
				if end := escStart - 1 + int(dec.InputOffset()); end > searchFrom {
					searchFrom = end
				}
				continue
			}
		}

		// Case 2: Raw JSON object (e.g. {"data":{...}})
		if rawStart := strings.LastIndex(html[:idx], `{"data":`); rawStart >= 0 {
			dec := json.NewDecoder(strings.NewReader(html[rawStart:]))
			var raw json.RawMessage
			if err := dec.Decode(&raw); err == nil && strings.Contains(string(raw), marker) {
				s := string(raw)
				if _, dup := seen[s]; !dup {
					seen[s] = struct{}{}
					out = append(out, s)
				}
				if end := rawStart + int(dec.InputOffset()); end > searchFrom {
					searchFrom = end
				}
			}
		}
	}
	return out
}

// runIntercept sends one intercept command, filters captures by operation name,
// parses tweets, dedupes, and truncates to limit.
func runIntercept(ctx context.Context, wm Sender, logger *zap.Logger, browser, pageURL string, opNames []string, scrollRounds, limit int) (FetchResult, error) {
	if senderUnavailable(wm) {
		return FetchResult{}, fmt.Errorf("browser not available: browser extension is not connected")
	}
	connID, err := wm.ResolveBrowserConnID(browser)
	if err != nil {
		return FetchResult{}, fmt.Errorf("browser not available: %w", err)
	}

	req := &capture.BrowserRequest{
		Source:   "mcp_client",
		Action:   "mcp_request",
		Command:  "intercept",
		URL:      pageURL,
		Visible:  true, // timeline/likes/search are infinite-scroll; need a visible tab
		CloseTab: true,
		Params: map[string]any{
			"scrollRounds": scrollRounds,
			"maxCaptures":  200,
			// Only ship the responses we actually parse back over the
			// WebSocket; the home page also fires large unrelated GraphQL
			// calls that would otherwise eat capture slots and bandwidth.
			"patterns": opNames,
			// A truncated body is invalid JSON, so the extension's 256 KiB
			// default silently yields zero tweets on large timelines.
			"maxBodyBytes": interceptMaxBodyBytes,
		},
	}

	resp, err := wm.SendMessage(ctx, req, connID)
	if err != nil {
		return FetchResult{}, fmt.Errorf("intercept failed: %w", err)
	}
	if !resp.Success && resp.Error != "" {
		return FetchResult{}, fmt.Errorf("intercept error: %s", resp.Error)
	}

	stats := FetchStats{Captures: len(resp.Result.Items)}
	tweets := make([]Tweet, 0, limit)
	seen := make(map[string]struct{})

	for _, raw := range resp.Result.Items {
		rec, ok := toRecord(raw)
		if !ok || !matchesOp(rec.URL, opNames) {
			continue
		}
		stats.MatchedOps++
		if rec.BodyTruncated {
			stats.TruncatedBodies++
		}
		parsed, parseOK := parseTweets(rec.Body)
		if !parseOK {
			if !rec.BodyTruncated {
				stats.ParseErrors++
			}
			continue
		}
		stats.RawTweets += len(parsed)
		for _, t := range parsed {
			if t.ID == "" {
				stats.SkippedNoID++
				continue
			}
			if _, dup := seen[t.ID]; dup {
				stats.DuplicateTweets++
				continue
			}
			seen[t.ID] = struct{}{}
			tweets = append(tweets, t)
			if len(tweets) >= limit {
				break
			}
		}
		if len(tweets) >= limit {
			break
		}
	}
	stats.Tweets = len(tweets)

	if logger != nil {
		logger.Info("twitter intercept parsed",
			zap.String("url", pageURL),
			zap.Int("captures", stats.Captures),
			zap.Int("matched_ops", stats.MatchedOps),
			zap.Int("truncated_bodies", stats.TruncatedBodies),
			zap.Int("parse_errors", stats.ParseErrors),
			zap.Int("raw_tweets", stats.RawTweets),
			zap.Int("tweets", stats.Tweets),
		)
	}

	if len(tweets) == 0 {
		if stats.TruncatedBodies > 0 {
			return FetchResult{Tweets: tweets, Stats: stats}, fmt.Errorf("no tweets captured: %d of %d matched responses were truncated at %d bytes — the capture body budget is too small", stats.TruncatedBodies, stats.MatchedOps, interceptMaxBodyBytes)
		}
		// Distinguish "captured nothing relevant" (likely not logged in / page
		// structure changed) from a genuine empty result.
		return FetchResult{Tweets: tweets, Stats: stats}, fmt.Errorf("no tweets captured (matched %d/%d responses) — check login state or that X page structure still matches", stats.MatchedOps, stats.Captures)
	}
	if stats.TruncatedBodies > 0 && logger != nil {
		logger.Warn("twitter intercept dropped truncated responses",
			zap.String("url", pageURL),
			zap.Int("truncated_bodies", stats.TruncatedBodies),
			zap.Int("max_body_bytes", interceptMaxBodyBytes),
		)
	}
	return FetchResult{Tweets: tweets, Stats: stats}, nil
}

func toRecord(raw any) (capturedRecord, bool) {
	b, err := json.Marshal(raw)
	if err != nil {
		return capturedRecord{}, false
	}
	var rec capturedRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return capturedRecord{}, false
	}
	return rec, true
}

func matchesOp(u string, opNames []string) bool {
	for _, op := range opNames {
		if strings.Contains(u, "/"+op) || strings.Contains(u, op) {
			return true
		}
	}
	return false
}

// extractTweets parses a GraphQL response body and recursively finds tweet
// objects. A tweet "result" node is a map that has a "legacy" map containing
// "full_text". This avoids hardcoding the (frequently changing) nesting path.
func extractTweets(body string) []Tweet {
	out, _ := parseTweets(body)
	return out
}

// parseTweets returns the tweets in a GraphQL body and whether the body was
// valid JSON. Keeping the validity bit lets the intercept diagnostics tell an
// empty-but-valid response apart from one that failed to parse.
func parseTweets(body string) ([]Tweet, bool) {
	if body == "" {
		return nil, false
	}
	var root any
	if err := json.Unmarshal([]byte(body), &root); err != nil {
		return nil, false
	}
	var out []Tweet
	walk(root, &out)
	return out, true
}

func walk(node any, out *[]Tweet) {
	switch n := node.(type) {
	case map[string]any:
		if t, ok := tweetFromResult(n); ok {
			*out = append(*out, t)
			// keep walking — quoted/retweeted tweets nest deeper
		}
		for _, v := range n {
			walk(v, out)
		}
	case []any:
		for _, v := range n {
			walk(v, out)
		}
	}
}

// tweetFromResult tries to interpret a map as a tweet "result" node.
//
// X's GraphQL schema moves fields between releases. The older shape keeps the
// text and counters under "legacy"; the 2026 shape moves them to "details"
// (full_text, created_at_ms) and "counts", with URL/media entities exposed as
// top-level "url_entities" / "media_entities2". Both shapes are accepted so a
// single field move does not silently collapse the timeline to zero tweets.
func tweetFromResult(n map[string]any) (Tweet, bool) {
	legacy, hasLegacy := asMap(n["legacy"])
	details, hasDetails := asMap(n["details"])
	if !hasLegacy && !hasDetails {
		return Tweet{}, false
	}

	text := asString(legacy["full_text"])
	if text == "" && hasDetails {
		text = asString(details["full_text"])
	}
	if text == "" {
		return Tweet{}, false
	}

	// Long tweets (>280 chars) carry the full, untruncated body in
	// note_tweet.note_tweet_results.result.text.
	var noteEntitySet map[string]any
	if nt, ok := asMap(n["note_tweet"]); ok {
		if ntr, ok := asMap(nt["note_tweet_results"]); ok {
			if res, ok := asMap(ntr["result"]); ok {
				if full := asString(res["text"]); full != "" {
					text = full
				}
				if es, ok := asMap(res["entity_set"]); ok {
					noteEntitySet = es
				}
			}
		}
	}

	createdAt := asString(legacy["created_at"])
	if createdAt == "" && hasDetails {
		if ms := asInt64(details["created_at_ms"]); ms > 0 {
			createdAt = time.UnixMilli(ms).UTC().Format(time.RFC3339)
		}
	}

	counts, hasCounts := asMap(n["counts"])
	countValue := func(key string) any {
		if hasCounts && counts[key] != nil {
			return counts[key]
		}
		if hasLegacy {
			return legacy[key]
		}
		return nil
	}

	t := Tweet{
		Text:          text,
		CreatedAt:     createdAt,
		FavoriteCount: asInt(countValue("favorite_count")),
		RetweetCount:  asInt(countValue("retweet_count")),
		ReplyCount:    asInt(countValue("reply_count")),
		QuoteCount:    asInt(countValue("quote_count")),
	}
	t.Counters = map[string]any{}
	for _, key := range []string{"favorite_count", "retweet_count", "quote_count", "bookmark_count", "reply_count"} {
		if v := countValue(key); v != nil {
			t.Counters[key] = strconv.Itoa(asInt(v))
		}
	}
	if views, ok := asMap(n["views"]); ok {
		if views["count"] != nil {
			t.Counters["view_count"] = strconv.Itoa(asInt(views["count"]))
		}
		t.ViewCount = asInt(views["count"])
	}

	if hasLegacy {
		t.ID = asString(legacy["id_str"])
	}
	if id := asString(n["rest_id"]); id != "" {
		t.ID = id
	}

	// Author: n.core.user_results.result.{legacy|core}.{screen_name,name}
	if core, ok := asMap(n["core"]); ok {
		if ur, ok := asMap(core["user_results"]); ok {
			if res, ok := asMap(ur["result"]); ok {
				if ulegacy, ok := asMap(res["legacy"]); ok {
					t.Author = asString(ulegacy["screen_name"])
					t.AuthorName = asString(ulegacy["name"])
				}
				// newer shape: result.core.screen_name
				if rc, ok := asMap(res["core"]); ok {
					if t.Author == "" {
						t.Author = asString(rc["screen_name"])
					}
					if t.AuthorName == "" {
						t.AuthorName = asString(rc["name"])
					}
				}
			}
		}
	}

	if t.Author != "" && t.ID != "" {
		t.URL = "https://x.com/" + t.Author + "/status/" + t.ID
	}

	// Expand t.co short links and collect external URLs / X Article links.
	// Newer payloads expose the complete list at result.url_entities while
	// legacy.entities only keeps expanded_url.
	var legacyEntities any
	if hasLegacy {
		legacyEntities = legacy["entities"]
	}
	urlEntities := collectURLEntities(n["url_entities"], legacyEntities, noteEntitySet)
	seenLinks := make(map[string]struct{})
	for _, ue := range urlEntities {
		if ue.short != "" && ue.expanded != "" {
			t.Text = strings.ReplaceAll(t.Text, ue.short, ue.expanded)
		}
		if ue.expanded == "" {
			continue
		}
		if isXArticleURL(ue.expanded) {
			t.IsArticle = true
			if t.ArticleURL == "" {
				t.ArticleURL = ue.expanded
			}
			continue
		}
		if isExternalArticleCandidate(ue.expanded) {
			if _, dup := seenLinks[ue.expanded]; !dup {
				seenLinks[ue.expanded] = struct{}{}
				t.Links = append(t.Links, ue.expanded)
			}
		}
	}

	// X Articles carry structured metadata (and sometimes full Draft.js blocks)
	// under article.article_results.result.
	if artRes := extractArticleResult(n); artRes != nil {
		t.IsArticle = true
		if title := strings.TrimSpace(asString(artRes["title"])); title != "" {
			t.ArticleTitle = title
		}
		if blocksMD := renderArticleContentState(artRes["content_state"]); blocksMD != "" {
			t.ArticleText = blocksMD
		} else if preview := strings.TrimSpace(asString(artRes["preview_text"])); preview != "" {
			t.ArticleText = preview
		}
		if cover := extractArticleCoverURL(artRes); cover != "" {
			t.Media = append(t.Media, cover)
		}
	}

	// Media URLs: newer payloads use result.media_entities2[]; older ones use
	// legacy.extended_entities.media[].
	seenMedia := make(map[string]struct{}, len(t.Media))
	for _, u := range t.Media {
		seenMedia[u] = struct{}{}
	}
	var extendedMedia any
	if hasLegacy {
		extendedMedia = legacy["extended_entities"]
	}
	collectMediaURLs(&t.Media, seenMedia, n["media_entities2"], n["media_entities"], extendedMedia)

	return t, true
}

type urlEntity struct {
	short    string
	expanded string
}

func collectURLEntities(sources ...any) []urlEntity {
	var out []urlEntity
	appendList := func(list []any) {
		for _, raw := range list {
			u, ok := asMap(raw)
			if !ok {
				continue
			}
			short := strings.TrimSpace(asString(u["url"]))
			expanded := strings.TrimSpace(asString(u["expanded_url"]))
			if expanded == "" {
				expanded = strings.TrimSpace(asString(u["unwound_url"]))
			}
			if short != "" || expanded != "" {
				out = append(out, urlEntity{short: short, expanded: expanded})
			}
		}
	}
	for _, src := range sources {
		switch v := src.(type) {
		case map[string]any:
			if urls, ok := v["urls"].([]any); ok {
				appendList(urls)
			}
		case []any:
			appendList(v)
		}
	}
	return out
}

func collectMediaURLs(out *[]string, seen map[string]struct{}, sources ...any) {
	appendList := func(list []any) {
		for _, raw := range list {
			m, ok := asMap(raw)
			if !ok {
				continue
			}
			u := strings.TrimSpace(asString(m["media_url_https"]))
			if u == "" {
				u = strings.TrimSpace(asString(m["media_url"]))
			}
			if u == "" {
				continue
			}
			if _, dup := seen[u]; dup {
				continue
			}
			seen[u] = struct{}{}
			*out = append(*out, u)
		}
	}
	for _, src := range sources {
		switch v := src.(type) {
		case map[string]any:
			if media, ok := v["media"].([]any); ok {
				appendList(media)
			}
		case []any:
			appendList(v)
		}
	}
}

func isXArticleURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
	if host != "x.com" && host != "twitter.com" {
		return false
	}
	p := strings.ToLower(u.Path)
	return strings.HasPrefix(p, "/i/article/") || strings.Contains(p, "/article/")
}

func isExternalArticleCandidate(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	host := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
	switch host {
	case "", "x.com", "twitter.com", "t.co", "pic.twitter.com", "pic.x.com", "pbs.twimg.com", "video.twimg.com":
		return false
	}
	return true
}

func extractArticleResult(n map[string]any) map[string]any {
	if art, ok := asMap(n["article"]); ok {
		if ar, ok := asMap(art["article_results"]); ok {
			if res, ok := asMap(ar["result"]); ok {
				return res
			}
		}
	}
	if ar, ok := asMap(n["article_results"]); ok {
		if res, ok := asMap(ar["result"]); ok {
			return res
		}
	}
	return nil
}

func extractArticleCoverURL(artRes map[string]any) string {
	for _, key := range []string{"cover_media", "cover_media_results"} {
		cm, ok := asMap(artRes[key])
		if !ok {
			continue
		}
		if res, ok := asMap(cm["result"]); ok {
			cm = res
		}
		if mi, ok := asMap(cm["media_info"]); ok {
			if u := strings.TrimSpace(asString(mi["original_img_url"])); u != "" {
				return u
			}
		}
	}
	return ""
}

// renderArticleContentState converts X Article Draft.js content_state.blocks
// into clean Markdown paragraphs/headings when present in the GraphQL payload.
func renderArticleContentState(raw any) string {
	cs, ok := asMap(raw)
	if !ok {
		return ""
	}
	blocks, ok := cs["blocks"].([]any)
	if !ok || len(blocks) == 0 {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		bm, ok := asMap(b)
		if !ok {
			continue
		}
		text := strings.TrimSpace(asString(bm["text"]))
		if text == "" {
			continue
		}
		switch asString(bm["type"]) {
		case "header-one":
			parts = append(parts, "# "+text)
		case "header-two":
			parts = append(parts, "## "+text)
		case "header-three":
			parts = append(parts, "### "+text)
		case "blockquote":
			parts = append(parts, "> "+text)
		case "unordered-list-item":
			parts = append(parts, "- "+text)
		case "ordered-list-item":
			parts = append(parts, "1. "+text)
		case "code-block":
			parts = append(parts, "```\n"+text+"\n```")
		default:
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n\n")
}

func asMap(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func asInt(v any) int {
	return int(asInt64(v))
}

func asInt64(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case int:
		return int64(x)
	case int64:
		return x
	case json.Number:
		i, _ := x.Int64()
		return i
	case string:
		i, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return i
	}
	return 0
}
