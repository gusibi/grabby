// Package updater implements self-update for the Grabby desktop app.
//
// The flow is: ask GitHub for the latest release, pick the asset that matches
// this platform, download it and verify its SHA-256 against the release's
// checksums.txt, stage it, then swap it in from a detached helper script and
// relaunch.
//
// The app is not signed with an Apple Developer ID, so asking the user to
// download and open a DMG again means another trip through Gatekeeper. The
// updater replaces the installed app in place instead: a file fetched from
// GitHub by this process carries no quarantine attribute, so the relaunched
// app starts without a security prompt.
//
// The checksum is never skipped. checksums.txt is fetched over TLS from the
// same release, and an asset that does not match it is deleted, not installed.
package updater

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

const (
	// RepoOwner and RepoName identify the public release feed.
	RepoOwner = "gusibi"
	RepoName  = "grabby"

	apiBase = "https://api.github.com"
	webBase = "https://github.com"
)

// Version is the running app version. Release builds set it with
//
//	go build -ldflags "-X go-server/internal/updater.Version=0.9.0"
//
// A build without the flag reports itself as a development build and refuses
// to auto-install releases over itself.
var Version = "dev"

// ReleasesURL is the public release page, for “查看发行说明”.
func ReleasesURL() string { return webBase + "/" + RepoOwner + "/" + RepoName + "/releases" }

// CurrentVersion is Version without a leading v, for display and comparison.
func CurrentVersion() string {
	return strings.TrimPrefix(strings.TrimSpace(Version), "v")
}

// DisplayVersion is what the settings page shows for the running build. A
// source build reports "dev"; the interface translates that label.
func DisplayVersion() string {
	if !IsReleaseBuild() {
		return "dev"
	}
	return CurrentVersion()
}

var releaseVersionPattern = regexp.MustCompile(`^\d+(\.\d+)*`)

// IsReleaseBuild reports whether Version was set by a release build. Source
// builds are deliberately excluded from self-update: replacing a developer's
// own binary with a release artifact is surprising and hard to undo.
func IsReleaseBuild() bool {
	return releaseVersionPattern.MatchString(CurrentVersion())
}

// Release is the subset of the GitHub release API this package uses.
type Release struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt time.Time `json:"published_at"`
	Prerelease  bool      `json:"prerelease"`
	Draft       bool      `json:"draft"`
	Assets      []Asset   `json:"assets"`
}

// Asset is one downloadable file of a release.
type Asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

// Version is the release tag without the leading v.
func (r *Release) Version() string {
	return strings.TrimPrefix(strings.TrimSpace(r.TagName), "v")
}

// NewerThan reports whether the release is newer than current. A source build
// ("dev") compares as 0.0.0, so any release wins — but callers still check
// IsReleaseBuild before installing.
func (r *Release) NewerThan(current string) bool {
	return CompareVersions(r.Version(), current) > 0
}

// Asset returns the release asset with the given name.
func (r *Release) Asset(name string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

// AssetFor picks the asset the running platform can install.
func (r *Release) AssetFor(goos, goarch string) (Asset, error) {
	name, err := AssetName(r.Version(), goos, goarch)
	if err != nil {
		return Asset{}, err
	}
	if a, ok := r.Asset(name); ok {
		return a, nil
	}
	// Compare case-insensitively: the name is ours, but a release built by
	// hand may capitalise it differently.
	lower := strings.ToLower(name)
	for _, a := range r.Assets {
		if strings.ToLower(a.Name) == lower {
			return a, nil
		}
	}
	names := make([]string, 0, len(r.Assets))
	for _, a := range r.Assets {
		names = append(names, a.Name)
	}
	return Asset{}, fmt.Errorf("发布 v%s 里没有适用于 %s/%s 的安装包（%s）",
		r.Version(), goos, goarch, strings.Join(names, ", "))
}

// AssetName is the expected release asset name for a platform.
func AssetName(version, goos, goarch string) (string, error) {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	switch goos {
	case "darwin":
		arch, err := darwinArch(goarch)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Grabby-%s-macOS-%s.dmg", v, arch), nil
	case "windows":
		arch, err := windowsArch(goarch)
		if err != nil {
			return "", err
		}
		// The portable exe, not the NSIS setup: the updater swaps the
		// executable itself and never shows an installer window.
		return fmt.Sprintf("Grabby-%s-Windows-%s.exe", v, arch), nil
	case "linux":
		arch, err := linuxArch(goarch)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Grabby-%s-Linux-%s.tar.gz", v, arch), nil
	default:
		return "", fmt.Errorf("暂不支持在 %s 上自动更新", goos)
	}
}

func darwinArch(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return "amd64", nil
	case "arm64":
		return "arm64", nil
	default:
		return "", fmt.Errorf("暂不支持 macOS %s", goarch)
	}
}

func windowsArch(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return "amd64", nil
	case "arm64":
		return "arm64", nil
	default:
		return "", fmt.Errorf("暂不支持 Windows %s", goarch)
	}
}

func linuxArch(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return "amd64", nil
	case "arm64":
		return "arm64", nil
	default:
		return "", fmt.Errorf("暂不支持 Linux %s", goarch)
	}
}

// Client talks to the GitHub release feed. The atom feed on github.com is the
// primary source because it is not subject to the authenticated API's hourly
// rate limit; the REST API is only a fallback.
type Client struct {
	// Base is the API root; tests point it at an httptest server.
	Base string
	// WebBase is the github.com root that serves releases.atom and the
	// release download URLs; tests point it at an httptest server.
	WebBase string
	// HTTP is the client used for release lookups. The zero value is fine.
	HTTP *http.Client
}

// New returns a client for the public GitHub release feed.
func New() *Client {
	return &Client{Base: apiBase, WebBase: webBase}
}

func (c *Client) base() string {
	if strings.TrimSpace(c.Base) == "" {
		return apiBase
	}
	return strings.TrimRight(c.Base, "/")
}

func (c *Client) web() string {
	if strings.TrimSpace(c.WebBase) == "" {
		return webBase
	}
	return strings.TrimRight(c.WebBase, "/")
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 45 * time.Second}
}

func userAgent() string {
	v := CurrentVersion()
	if v == "" {
		v = "dev"
	}
	return "Grabby-Updater/" + v
}

// Latest fetches the newest non-draft, non-prerelease release. It reads the
// public atom feed first, which is not rate-limited like the REST API, and
// falls back to the API only if the feed cannot be read.
func (c *Client) Latest(ctx context.Context) (*Release, error) {
	rel, feedErr := c.latestFromFeed(ctx)
	if feedErr == nil {
		return rel, nil
	}
	rel, apiErr := c.latestFromAPI(ctx)
	if apiErr == nil {
		return rel, nil
	}
	return nil, fmt.Errorf("检查更新失败：%v；备用 API 也失败：%v", feedErr, apiErr)
}

type atomFeed struct {
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	ID      string     `xml:"id"`
	Title   string     `xml:"title"`
	Updated time.Time  `xml:"updated"`
	Links   []atomLink `xml:"link"`
}

type atomLink struct {
	Rel  string `xml:"rel,attr"`
	Href string `xml:"href,attr"`
}

// tag returns the release tag from the entry's tag link, falling back to the
// entry id ("tag:github.com,2008:Repository/123/v0.9.0").
func (e atomEntry) tag() string {
	for _, l := range e.Links {
		if l.Rel != "alternate" {
			continue
		}
		u, err := url.Parse(l.Href)
		if err != nil {
			continue
		}
		const marker = "/releases/tag/"
		if i := strings.LastIndex(u.Path, marker); i >= 0 {
			if tag, err := url.PathUnescape(u.Path[i+len(marker):]); err == nil && tag != "" {
				return tag
			}
		}
	}
	if i := strings.LastIndex(e.ID, "/"); i >= 0 {
		if tag, err := url.PathUnescape(e.ID[i+1:]); err == nil && releaseVersionPattern.MatchString(strings.TrimPrefix(tag, "v")) {
			return tag
		}
	}
	return ""
}

func (e atomEntry) htmlURL(fallback string) string {
	for _, l := range e.Links {
		if l.Rel == "alternate" && l.Href != "" {
			return l.Href
		}
	}
	return fallback
}

// latestFromFeed reads https://github.com/<owner>/<repo>/releases.atom.
// The feed has no asset list, but release download URLs are deterministic, so
// the expected assets are built from the tag name.
func (c *Client) latestFromFeed(ctx context.Context) (*Release, error) {
	feedURL := c.web() + "/" + RepoOwner + "/" + RepoName + "/releases.atom"
	raw, err := c.getBytes(ctx, feedURL, "application/atom+xml", 4<<20)
	if err != nil {
		return nil, fmt.Errorf("无法读取发布源: %w", err)
	}
	var feed atomFeed
	if err := xml.Unmarshal(raw, &feed); err != nil {
		return nil, fmt.Errorf("无法解析发布源: %w", err)
	}
	var best *Release
	for _, e := range feed.Entries {
		tag := e.tag()
		if tag == "" {
			continue
		}
		version := strings.TrimPrefix(tag, "v")
		if strings.Contains(version, "-") {
			continue // prerelease tags such as v0.9.0-beta.1
		}
		if !releaseVersionPattern.MatchString(version) {
			continue
		}
		rel := &Release{
			TagName:     tag,
			Name:        e.Title,
			HTMLURL:     e.htmlURL(c.web() + "/" + RepoOwner + "/" + RepoName + "/releases/tag/" + url.PathEscape(tag)),
			PublishedAt: e.Updated,
			Assets:      releaseAssets(c.web(), tag),
		}
		if best == nil || CompareVersions(rel.Version(), best.Version()) > 0 {
			best = rel
		}
	}
	if best == nil {
		return nil, errors.New("发布源里没有可用的正式版本")
	}
	return best, nil
}

// releaseAssets builds the deterministic download URLs for a release tag:
// github.com/<owner>/<repo>/releases/download/<tag>/<file>.
func releaseAssets(web, tag string) []Asset {
	version := strings.TrimPrefix(strings.TrimSpace(tag), "v")
	prefix := strings.TrimRight(web, "/") + "/" + RepoOwner + "/" + RepoName +
		"/releases/download/" + url.PathEscape(tag) + "/"
	names := []string{"checksums.txt"}
	for _, goos := range []string{"darwin", "windows", "linux"} {
		for _, arch := range []string{"amd64", "arm64"} {
			if name, err := AssetName(version, goos, arch); err == nil {
				names = append(names, name)
			}
		}
	}
	assets := make([]Asset, 0, len(names))
	for _, name := range names {
		assets = append(assets, Asset{Name: name, BrowserDownloadURL: prefix + url.PathEscape(name)})
	}
	return assets
}

// latestFromAPI fetches /repos/<owner>/<repo>/releases/latest. Anonymous API
// calls are limited to 60 per hour per IP, so this is only a fallback.
func (c *Client) latestFromAPI(ctx context.Context) (*Release, error) {
	url := c.base() + "/repos/" + RepoOwner + "/" + RepoName + "/releases/latest"
	raw, err := c.getBytes(ctx, url, "application/vnd.github+json", 4<<20)
	if err != nil {
		return nil, err
	}
	var rel Release
	if err := json.Unmarshal(raw, &rel); err != nil {
		return nil, fmt.Errorf("无法解析 GitHub 返回: %w", err)
	}
	if rel.TagName == "" {
		return nil, errors.New("GitHub 没有返回版本号")
	}
	if rel.Draft || rel.Prerelease {
		return nil, fmt.Errorf("最新发布 %s 是预发布版本", rel.TagName)
	}
	return &rel, nil
}

func (c *Client) getBytes(ctx context.Context, url, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent())
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
			if resp.StatusCode == http.StatusTooManyRequests || strings.Contains(strings.ToLower(string(raw)), "rate limit") {
				return nil, fmt.Errorf("GitHub 请求被限流（%s），请稍后重试", resp.Status)
			}
		}
		return nil, fmt.Errorf("GitHub 返回 %s", resp.Status)
	}
	return raw, nil
}

// CompareVersions compares two release versions, returning -1, 0 or 1. It
// understands a leading v, build metadata and semver-style prerelease tags;
// terms it cannot parse compare as zero.
func CompareVersions(a, b string) int {
	return mygo.CompareUpdateVersions(normalizeVersion(a), normalizeVersion(b))
}

// normalizeVersion maps a development build or another non-release string to
// 0.0.0, the version they compare as; mygo compares such words as newer.
func normalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	if !releaseVersionPattern.MatchString(v) {
		return "0.0.0"
	}
	return v
}

// parseChecksums reads sha256sum output ("<hash>  ./<file>") into a map keyed
// by base name.
func parseChecksums(raw []byte) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(fields[0])
		if len(hash) != 64 {
			continue
		}
		name := strings.TrimPrefix(fields[len(fields)-1], "*")
		name = strings.TrimPrefix(name, "./")
		name = name[strings.LastIndexByte(name, '/')+1:]
		if name != "" {
			out[name] = hash
		}
	}
	return out
}
