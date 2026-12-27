package twitter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go-server/internal/config"
)

// FxEmbed (fxembed.com, formerly FxTwitter) exposes a free, no-auth public API
// for X/Twitter posts. It cannot read a logged-in user's home timeline or
// likes, but it can fetch profile timelines, search results, and single posts
// without the browser extension. Grabby prefers it when configured and falls
// back to the browser extension when it is unavailable or rate-limited.

const (
	fxEmbedMaxCount      = 100
	fxEmbedMaxPages      = 5
	fxEmbedRequestBudget = 4 << 20
	fxEmbedHTTPTimeout   = 30 * time.Second
)

// ErrFxEmbedRateLimited marks a quota/rate-limit response from the API.
var ErrFxEmbedRateLimited = errors.New("fxembed rate limited")

var errFxEmbedNoContent = errors.New("fxembed returned no content")

var fxURLPattern = regexp.MustCompile(`https?://[^\s<>"']+`)

// FxEmbedError describes a failed FxEmbed API request.
type FxEmbedError struct {
	StatusCode  int
	Code        int
	Message     string
	RateLimited bool
}

func (e *FxEmbedError) Error() string {
	status := e.StatusCode
	if e.Code > 0 && e.Code != status {
		status = e.Code
	}
	msg := strings.TrimSpace(e.Message)
	if e.RateLimited {
		if msg == "" {
			msg = "rate limit exceeded"
		}
		return fmt.Sprintf("FxEmbed 额度受限（HTTP %d）：%s", status, msg)
	}
	if msg == "" {
		return fmt.Sprintf("FxEmbed 请求失败（HTTP %d）", status)
	}
	return fmt.Sprintf("FxEmbed 请求失败（HTTP %d）：%s", status, msg)
}

func (e *FxEmbedError) Is(target error) bool {
	return target == ErrFxEmbedRateLimited && e.RateLimited
}

// FxEmbedClient talks to an FxEmbed/FxTwitter API host.
type FxEmbedClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewFxEmbedClient builds a client for baseURL; an empty value selects the
// public API host.
func NewFxEmbedClient(baseURL string) *FxEmbedClient {
	return &FxEmbedClient{
		baseURL: config.NormalizeFxEmbedAPIBase(baseURL),
		httpClient: &http.Client{
			Timeout: fxEmbedHTTPTimeout,
		},
	}
}

// ConfiguredFxEmbed returns a client when the user configured FxEmbed (via
// desktop settings or FXEMBED_API_BASE), otherwise nil.
func ConfiguredFxEmbed() *FxEmbedClient {
	cfg := config.FxEmbedSettings()
	if !cfg.Enabled {
		return nil
	}
	return NewFxEmbedClient(cfg.APIBase)
}

// SetHTTPClient replaces the HTTP client (tests use an httptest server).
func (c *FxEmbedClient) SetHTTPClient(client *http.Client) {
	if client != nil {
		c.httpClient = client
	}
}

type fxUser struct {
	ScreenName string `json:"screen_name"`
	Name       string `json:"name"`
}

type fxPhoto struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

type fxVideo struct {
	Type         string `json:"type"`
	URL          string `json:"url"`
	ThumbnailURL string `json:"thumbnail_url"`
}

type fxExternalMedia struct {
	Type         string `json:"type"`
	URL          string `json:"url"`
	ThumbnailURL string `json:"thumbnail_url"`
}

type fxMedia struct {
	Photos   []fxPhoto        `json:"photos"`
	Videos   []fxVideo        `json:"videos"`
	External *fxExternalMedia `json:"external"`
}

type fxArticle struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	PreviewText string `json:"preview_text"`
	CoverMedia  *struct {
		MediaInfo *struct {
			OriginalImgURL string `json:"original_img_url"`
		} `json:"media_info"`
	} `json:"cover_media"`
}

type fxStatus struct {
	Type             string     `json:"type"`
	ID               string     `json:"id"`
	URL              string     `json:"url"`
	Text             string     `json:"text"`
	CreatedAt        string     `json:"created_at"`
	CreatedTimestamp int64      `json:"created_timestamp"`
	Likes            int        `json:"likes"`
	Reposts          int        `json:"reposts"`
	Quotes           int        `json:"quotes"`
	Replies          int        `json:"replies"`
	Views            *int       `json:"views"`
	Author           *fxUser    `json:"author"`
	Media            *fxMedia   `json:"media"`
	Article          *fxArticle `json:"article"`
}

type fxTimelineItem struct {
	fxStatus
	Statuses []fxStatus `json:"statuses"`
}

type fxCursor struct {
	Top    *string `json:"top"`
	Bottom *string `json:"bottom"`
}

type fxListResponse struct {
	Code    int              `json:"code"`
	Message string           `json:"message"`
	Results []fxTimelineItem `json:"results"`
	Cursor  fxCursor         `json:"cursor"`
}

type fxStatusResponse struct {
	Code    int        `json:"code"`
	Message string     `json:"message"`
	Status  *fxStatus  `json:"status"`
	Thread  []fxStatus `json:"thread"`
}

// Search fetches posts matching query via /2/search.
func (c *FxEmbedClient) Search(ctx context.Context, query string, limit int) (FetchResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return FetchResult{}, fmt.Errorf("query is required")
	}
	if limit <= 0 {
		limit = 40
	}
	params := url.Values{}
	params.Set("q", query)
	// Match the browser adapter's default search tab (top results).
	params.Set("feed", "top")
	return c.fetchStatusList(ctx, "/2/search", params, limit)
}

// ProfileStatuses fetches a user's recent posts via /2/profile/{handle}/statuses.
func (c *FxEmbedClient) ProfileStatuses(ctx context.Context, handle string, limit int) (FetchResult, error) {
	handle = strings.TrimPrefix(strings.TrimSpace(handle), "@")
	if handle == "" {
		return FetchResult{}, fmt.Errorf("handle is required")
	}
	if limit <= 0 {
		limit = 40
	}
	path := "/2/profile/" + url.PathEscape(handle) + "/statuses"
	return c.fetchStatusList(ctx, path, url.Values{}, limit)
}

// Status fetches a single post via /2/status/{id}.
func (c *FxEmbedClient) Status(ctx context.Context, id string) (FetchResult, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return FetchResult{}, fmt.Errorf("status id is required")
	}
	var resp fxStatusResponse
	if err := c.getJSON(ctx, "/2/status/"+url.PathEscape(id), nil, &resp); err != nil {
		if errors.Is(err, errFxEmbedNoContent) {
			return FetchResult{Stats: FetchStats{Provider: "fxembed"}}, nil
		}
		return FetchResult{}, err
	}
	stats := FetchStats{Provider: "fxembed", Captures: 1, MatchedOps: 1}
	if resp.Status == nil || resp.Status.Type == "tombstone" {
		return FetchResult{Stats: stats}, nil
	}
	stats.RawTweets = 1
	tweet, ok := fxStatusToTweet(*resp.Status)
	if !ok {
		stats.SkippedNoID++
		return FetchResult{Stats: stats}, nil
	}
	stats.Tweets = 1
	return FetchResult{Tweets: []Tweet{tweet}, Stats: stats}, nil
}

func (c *FxEmbedClient) fetchStatusList(ctx context.Context, path string, params url.Values, limit int) (FetchResult, error) {
	if limit > 200 {
		limit = 200
	}
	stats := FetchStats{Provider: "fxembed"}
	tweets := make([]Tweet, 0, limit)
	seen := make(map[string]struct{}, limit)
	cursor := ""

	for page := 0; page < fxEmbedMaxPages && len(tweets) < limit; page++ {
		count := limit - len(tweets)
		if count > fxEmbedMaxCount {
			count = fxEmbedMaxCount
		}
		query := url.Values{}
		for key, values := range params {
			query[key] = append([]string(nil), values...)
		}
		query.Set("count", strconv.Itoa(count))
		if cursor != "" {
			query.Set("cursor", cursor)
		}

		var resp fxListResponse
		if err := c.getJSON(ctx, path, query, &resp); err != nil {
			if errors.Is(err, errFxEmbedNoContent) {
				break
			}
			if page > 0 && len(tweets) > 0 {
				// Keep the pages already fetched; the fallback path only needs
				// to run when nothing at all came back.
				break
			}
			return FetchResult{}, err
		}
		stats.Captures++
		stats.MatchedOps++
		stats.RawTweets += len(resp.Results)

		for _, item := range resp.Results {
			statuses := []fxStatus{item.fxStatus}
			if item.Type == "thread" {
				statuses = item.Statuses
			}
			for _, s := range statuses {
				if s.Type == "tombstone" {
					continue
				}
				if s.ID == "" {
					stats.SkippedNoID++
					continue
				}
				if _, dup := seen[s.ID]; dup {
					stats.DuplicateTweets++
					continue
				}
				tweet, ok := fxStatusToTweet(s)
				if !ok {
					stats.ParseErrors++
					continue
				}
				seen[s.ID] = struct{}{}
				tweets = append(tweets, tweet)
				if len(tweets) >= limit {
					break
				}
			}
			if len(tweets) >= limit {
				break
			}
		}
		if len(tweets) >= limit {
			break
		}
		next := ""
		if resp.Cursor.Bottom != nil {
			next = strings.TrimSpace(*resp.Cursor.Bottom)
		}
		if next == "" || next == cursor {
			break
		}
		cursor = next
	}
	stats.Tweets = len(tweets)
	return FetchResult{Tweets: tweets, Stats: stats}, nil
}

func (c *FxEmbedClient) getJSON(ctx context.Context, path string, query url.Values, out any) error {
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("FxEmbed 请求构造失败：%w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Grabby/1.0")

	client := c.httpClient
	if client == nil {
		client = &http.Client{Timeout: fxEmbedHTTPTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("FxEmbed 请求失败：%w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, fxEmbedRequestBudget))
	if err != nil {
		return fmt.Errorf("FxEmbed 响应读取失败：%w", err)
	}
	if resp.StatusCode == http.StatusNoContent {
		return errFxEmbedNoContent
	}

	var meta struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &meta)
	code := meta.Code
	if code == 0 && resp.StatusCode >= 400 {
		code = resp.StatusCode
	}
	if resp.StatusCode >= 400 || code >= 400 {
		message := strings.TrimSpace(meta.Message)
		if message == "" {
			message = strings.TrimSpace(string(body))
		}
		return &FxEmbedError{
			StatusCode:  resp.StatusCode,
			Code:        code,
			Message:     message,
			RateLimited: resp.StatusCode == http.StatusTooManyRequests || code == http.StatusTooManyRequests || isFxEmbedRateLimitMessage(message),
		}
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("FxEmbed 返回解析失败：%w", err)
	}
	return nil
}

func isFxEmbedRateLimitMessage(message string) bool {
	lower := strings.ToLower(message)
	for _, marker := range []string{
		"rate limit",
		"rate-limit",
		"too many requests",
		"quota",
		"limit exceeded",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func fxStatusToTweet(s fxStatus) (Tweet, bool) {
	if strings.TrimSpace(s.ID) == "" {
		return Tweet{}, false
	}
	t := Tweet{
		ID:            s.ID,
		Text:          strings.TrimSpace(s.Text),
		CreatedAt:     strings.TrimSpace(s.CreatedAt),
		FavoriteCount: s.Likes,
		RetweetCount:  s.Reposts,
		ReplyCount:    s.Replies,
		QuoteCount:    s.Quotes,
		URL:           strings.TrimSpace(s.URL),
	}
	if s.Author != nil {
		t.Author = strings.TrimSpace(s.Author.ScreenName)
		t.AuthorName = strings.TrimSpace(s.Author.Name)
	}
	if t.CreatedAt == "" && s.CreatedTimestamp > 0 {
		t.CreatedAt = time.Unix(s.CreatedTimestamp, 0).UTC().Format(time.RFC3339)
	}
	if s.Views != nil && *s.Views > 0 {
		t.ViewCount = *s.Views
	}
	if t.URL == "" && t.Author != "" {
		t.URL = "https://x.com/" + t.Author + "/status/" + t.ID
	}

	t.Counters = map[string]any{
		"favorite_count": t.FavoriteCount,
		"retweet_count":  t.RetweetCount,
		"reply_count":    t.ReplyCount,
		"quote_count":    t.QuoteCount,
	}
	if s.Views != nil {
		t.Counters["view_count"] = *s.Views
	}

	seenMedia := make(map[string]struct{})
	addMedia := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		if _, dup := seenMedia[raw]; dup {
			return
		}
		seenMedia[raw] = struct{}{}
		t.Media = append(t.Media, raw)
	}
	if s.Media != nil {
		for _, photo := range s.Media.Photos {
			addMedia(photo.URL)
		}
		for _, video := range s.Media.Videos {
			if video.ThumbnailURL != "" {
				addMedia(video.ThumbnailURL)
			} else {
				addMedia(video.URL)
			}
		}
		if s.Media.External != nil {
			if s.Media.External.ThumbnailURL != "" {
				addMedia(s.Media.External.ThumbnailURL)
			} else {
				addMedia(s.Media.External.URL)
			}
		}
	}

	seenLinks := make(map[string]struct{})
	for _, raw := range fxURLPattern.FindAllString(t.Text, -1) {
		link := strings.TrimRight(raw, ".,;:!?)]}\"'")
		if link == "" {
			continue
		}
		if isXArticleURL(link) {
			t.IsArticle = true
			if t.ArticleURL == "" {
				t.ArticleURL = link
			}
			continue
		}
		if isExternalArticleCandidate(link) {
			if _, dup := seenLinks[link]; dup {
				continue
			}
			seenLinks[link] = struct{}{}
			t.Links = append(t.Links, link)
		}
	}
	if s.Article != nil {
		t.IsArticle = true
		if title := strings.TrimSpace(s.Article.Title); title != "" {
			t.ArticleTitle = title
		}
		if preview := strings.TrimSpace(s.Article.PreviewText); preview != "" {
			t.ArticleText = preview
		}
		if t.ArticleURL == "" && strings.TrimSpace(s.Article.ID) != "" {
			t.ArticleURL = "https://x.com/i/article/" + strings.TrimSpace(s.Article.ID)
		}
		if s.Article.CoverMedia != nil && s.Article.CoverMedia.MediaInfo != nil {
			addMedia(s.Article.CoverMedia.MediaInfo.OriginalImgURL)
		}
	}
	return t, true
}
