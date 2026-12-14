package plugin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/dop251/goja"
	"github.com/mmcdole/gofeed"
	"go.uber.org/zap"

	"go-server/internal/domain/capture"
	"go-server/internal/domain/item"
	"go-server/internal/domain/source"
	"go-server/internal/ingestion"
)

const (
	defaultExecTimeout    = 90 * time.Second
	maxHTTPResponseBytes  = 4 * 1024 * 1024 // 4 MiB
	maxBrowserCallsPerRun = 10
	maxAICallsPerRun      = 10
	maxASRCallsPerRun     = 3
	maxTTSCallsPerRun     = 3
	maxTTSRunesPerCall    = 5000
	maxItemsPerRun        = 100
)

var (
	exportDeclRe    = regexp.MustCompile(`(?m)^(\s*)export\s+(const|let|var|function)\s+`)
	exportDefaultRe = regexp.MustCompile(`(?m)^(\s*)export\s+default\s+`)
)

// preprocessJS allows plugins to use lightweight ES module syntax
// (`export const manifest = ...; export function fetch(ctx) {}`) as well as
// CommonJS (`module.exports = ...`) or top-level declarations inside goja.
func preprocessJS(code string) string {
	code = exportDefaultRe.ReplaceAllString(code, "${1}module.exports = ")
	return exportDeclRe.ReplaceAllString(code, "${1}${2} ")
}

// ParseManifest evaluates a plugin file in a minimal sandbox (no network/browser
// access) and extracts its declarative Manifest.
func ParseManifest(code string) (Manifest, error) {
	vm := goja.New()
	timer := time.AfterFunc(2*time.Second, func() {
		vm.Interrupt("manifest parse timeout")
	})
	defer timer.Stop()

	mod := vm.NewObject()
	exports := vm.NewObject()
	_ = mod.Set("exports", exports)
	_ = vm.Set("module", mod)
	_ = vm.Set("exports", exports)

	if _, err := vm.RunString(preprocessJS(code)); err != nil {
		return Manifest{}, fmt.Errorf("syntax/runtime error loading plugin: %w", err)
	}

	rawManifest := extractExport(vm, mod, "manifest")
	if rawManifest == nil || goja.IsUndefined(rawManifest) || goja.IsNull(rawManifest) {
		return Manifest{}, fmt.Errorf("plugin must export 'manifest'")
	}
	b, err := json.Marshal(rawManifest.Export())
	if err != nil {
		return Manifest{}, fmt.Errorf("serialize manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return Manifest{}, fmt.Errorf("invalid manifest structure: %w", err)
	}
	m.Type = strings.ToLower(strings.TrimSpace(m.Type))
	m.Name = strings.TrimSpace(m.Name)
	if m.Type == "" {
		return Manifest{}, fmt.Errorf("manifest.type is required")
	}
	if m.Name == "" {
		m.Name = m.Type
	}
	if fetchVal := extractExport(vm, mod, "fetch"); fetchVal == nil || goja.IsUndefined(fetchVal) {
		return Manifest{}, fmt.Errorf("plugin must export 'fetch(ctx)' function")
	} else if _, ok := goja.AssertFunction(fetchVal); !ok {
		return Manifest{}, fmt.Errorf("plugin export 'fetch' must be a function")
	}
	return m, nil
}

func extractExport(vm *goja.Runtime, mod *goja.Object, name string) goja.Value {
	if exp := mod.Get("exports"); exp != nil && !goja.IsUndefined(exp) && !goja.IsNull(exp) {
		if obj := exp.ToObject(vm); obj != nil {
			if v := obj.Get(name); v != nil && !goja.IsUndefined(v) {
				return v
			}
		}
	}
	return vm.Get(name)
}

// runState holds per-execution permission checks, budget counters, and logs.
type runState struct {
	ctx          context.Context
	manifest     Manifest
	src          source.Source
	deps         HostDeps
	mu           sync.Mutex
	logs         []string
	browserCalls int
	aiCalls      int
	asrCalls     int
	ttsCalls     int
}

func (rs *runState) log(level, msg string) {
	line := fmt.Sprintf("[%s] %s", level, msg)
	rs.mu.Lock()
	rs.logs = append(rs.logs, line)
	rs.mu.Unlock()
	if rs.deps.Logger != nil {
		rs.deps.Logger.Info("js plugin log",
			zap.String("plugin", rs.manifest.Type),
			zap.String("level", level),
			zap.String("msg", msg))
	}
}

func (rs *runState) hasPermission(perm string) bool {
	want := strings.ToLower(strings.TrimSpace(perm))
	for _, p := range rs.manifest.Permissions {
		have := strings.ToLower(strings.TrimSpace(p))
		if have == want || have == "*" {
			return true
		}
		if strings.HasSuffix(have, ":*") {
			prefix := strings.TrimSuffix(have, "*")
			if strings.HasPrefix(want, prefix) {
				return true
			}
		}
	}
	return false
}

func (rs *runState) checkDomainPermission(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("invalid URL: %s", rawURL)
	}
	host := strings.ToLower(u.Hostname())
	for _, p := range rs.manifest.Permissions {
		have := strings.ToLower(strings.TrimSpace(p))
		if have == "*" || have == "domain:*" || have == "http:*" {
			return nil
		}
		for _, prefix := range []string{"domain:", "http:"} {
			if strings.HasPrefix(have, prefix) {
				allowed := strings.TrimPrefix(have, prefix)
				if host == allowed || strings.HasSuffix(host, "."+allowed) {
					return nil
				}
			}
		}
	}
	return fmt.Errorf("permission denied: plugin %q does not declare domain:%s", rs.manifest.Type, host)
}

// ExecutePlugin runs a JS plugin's fetch(ctx) inside a fresh goja sandbox with
// the full grabby.* Host SDK, returning normalized items, logs, and health hint.
func ExecutePlugin(ctx context.Context, code string, manifest Manifest, src source.Source, deps HostDeps) (*ingestion.FetchResult, []string, error) {
	execCtx, cancel := context.WithTimeout(ctx, defaultExecTimeout)
	defer cancel()

	vm := goja.New()
	done := make(chan struct{})
	go func() {
		select {
		case <-execCtx.Done():
			vm.Interrupt("plugin execution cancelled or timed out")
		case <-done:
		}
	}()
	defer close(done)

	rs := &runState{
		ctx:      execCtx,
		manifest: manifest,
		src:      src,
		deps:     deps,
	}

	// Bind grabby.* Host SDK
	_ = vm.Set("grabby", buildHostSDK(vm, rs))
	_ = vm.Set("console", map[string]any{
		"log":   func(args ...any) { rs.log("info", joinArgs(args)) },
		"info":  func(args ...any) { rs.log("info", joinArgs(args)) },
		"warn":  func(args ...any) { rs.log("warn", joinArgs(args)) },
		"error": func(args ...any) { rs.log("error", joinArgs(args)) },
	})

	mod := vm.NewObject()
	exports := vm.NewObject()
	_ = mod.Set("exports", exports)
	_ = vm.Set("module", mod)
	_ = vm.Set("exports", exports)

	if _, err := vm.RunString(preprocessJS(code)); err != nil {
		return nil, rs.logs, fmt.Errorf("plugin load error: %w", err)
	}

	fetchVal := extractExport(vm, mod, "fetch")
	fetchFn, ok := goja.AssertFunction(fetchVal)
	if !ok {
		return nil, rs.logs, fmt.Errorf("plugin does not export a callable fetch(ctx) function")
	}

	cfgObj := map[string]any{}
	for k, v := range loadPluginSecrets(deps.Store, manifest.Type) {
		if strings.TrimSpace(v) != "" {
			cfgObj[k] = v
		}
	}
	if strings.TrimSpace(src.Config) != "" {
		rawCfg := map[string]any{}
		if json.Unmarshal([]byte(src.Config), &rawCfg) == nil {
			for k, v := range rawCfg {
				if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
					if _, hasShared := cfgObj[k]; hasShared {
						continue
					}
				}
				cfgObj[k] = v
			}
		}
	}
	ctxObj := map[string]any{
		"source": map[string]any{
			"id":               src.ID,
			"name":             src.Name,
			"type":             src.Type,
			"url":              src.URL,
			"category":         src.Category,
			"default_category": src.DefaultCategory,
		},
		"config": cfgObj,
	}

	ret, err := fetchFn(goja.Undefined(), vm.ToValue(ctxObj))
	if err != nil {
		return nil, rs.logs, fmt.Errorf("plugin fetch() failed: %w", err)
	}

	res, err := parsePluginReturn(ret, src, manifest)
	if err != nil {
		return nil, rs.logs, err
	}
	return res, rs.logs, nil
}

func buildHostSDK(vm *goja.Runtime, rs *runState) map[string]any {
	return map[string]any{
		"http":    buildHTTPSDK(vm, rs),
		"browser": buildBrowserSDK(vm, rs),
		"parse":   buildParseSDK(vm),
		"store":   buildStoreSDK(vm, rs),
		"ai":      buildAISDK(vm, rs),
		"asr":     buildASRSDK(vm, rs),
		"tts":     buildTTSSDK(vm, rs),
		"log": map[string]any{
			"info":  func(msg string) { rs.log("info", msg) },
			"warn":  func(msg string) { rs.log("warn", msg) },
			"error": func(msg string) { rs.log("error", msg) },
		},
	}
}

// --- 1. grabby.http ---

func buildHTTPSDK(vm *goja.Runtime, rs *runState) map[string]any {
	doRequest := func(method, rawURL string, opts map[string]any) map[string]any {
		if err := rs.checkDomainPermission(rawURL); err != nil {
			panic(vm.NewGoError(err))
		}
		if params, ok := opts["params"].(map[string]any); ok && len(params) > 0 {
			if u, err := url.Parse(rawURL); err == nil {
				q := u.Query()
				for k, v := range params {
					q.Set(k, fmt.Sprint(v))
				}
				u.RawQuery = q.Encode()
				rawURL = u.String()
			}
		}

		var bodyReader io.Reader
		if body, ok := opts["body"]; ok && body != nil {
			switch b := body.(type) {
			case string:
				bodyReader = strings.NewReader(b)
			default:
				raw, _ := json.Marshal(b)
				bodyReader = bytes.NewReader(raw)
			}
		}

		req, err := http.NewRequestWithContext(rs.ctx, method, rawURL, bodyReader)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		req.Header.Set("User-Agent", "Grabby-Plugin/1.0")
		if headers, ok := opts["headers"].(map[string]any); ok {
			for k, v := range headers {
				req.Header.Set(k, fmt.Sprint(v))
			}
		}

		client := rs.deps.HTTPClient
		if client == nil {
			client = &http.Client{Timeout: 30 * time.Second}
		}
		resp, err := client.Do(req)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		defer resp.Body.Close()

		data, err := io.ReadAll(io.LimitReader(resp.Body, maxHTTPResponseBytes))
		if err != nil {
			panic(vm.NewGoError(err))
		}
		respHeaders := map[string]string{}
		for k, vals := range resp.Header {
			if len(vals) > 0 {
				respHeaders[strings.ToLower(k)] = vals[0]
			}
		}
		return map[string]any{
			"status":  resp.StatusCode,
			"ok":      resp.StatusCode >= 200 && resp.StatusCode < 300,
			"body":    string(data),
			"headers": respHeaders,
		}
	}

	return map[string]any{
		"get": func(rawURL string, opts ...map[string]any) map[string]any {
			var o map[string]any
			if len(opts) > 0 {
				o = opts[0]
			}
			return doRequest(http.MethodGet, rawURL, o)
		},
		"post": func(rawURL string, opts ...map[string]any) map[string]any {
			var o map[string]any
			if len(opts) > 0 {
				o = opts[0]
			}
			return doRequest(http.MethodPost, rawURL, o)
		},
		"request": func(opts map[string]any) map[string]any {
			method := strings.ToUpper(strings.TrimSpace(strFromMap(opts, "method")))
			if method == "" {
				method = http.MethodGet
			}
			return doRequest(method, strFromMap(opts, "url"), opts)
		},
	}
}

// --- 2. grabby.browser ---

func buildBrowserSDK(vm *goja.Runtime, rs *runState) map[string]any {
	sendBrowser := func(perm, cmd, targetURL string, opts map[string]any) *capture.BrowserResponse {
		if !rs.hasPermission("browser:" + perm) {
			panic(vm.NewGoError(fmt.Errorf("permission denied: plugin %q requires browser:%s", rs.manifest.Type, perm)))
		}
		if err := rs.checkDomainPermission(targetURL); err != nil {
			panic(vm.NewGoError(err))
		}
		if rs.deps.Browser == nil {
			panic(vm.NewGoError(fmt.Errorf("browser connection not available")))
		}
		rs.mu.Lock()
		rs.browserCalls++
		calls := rs.browserCalls
		rs.mu.Unlock()
		if calls > maxBrowserCallsPerRun {
			panic(vm.NewGoError(fmt.Errorf("browser call budget exceeded (max %d per run)", maxBrowserCallsPerRun)))
		}

		browserName := strFromMap(opts, "browser")
		connID, err := rs.deps.Browser.ResolveBrowserConnID(browserName)
		if err != nil {
			panic(vm.NewGoError(fmt.Errorf("browser not connected: %w", err)))
		}
		req := &capture.BrowserRequest{
			Source:    "js_plugin",
			Action:    "mcp_request",
			Command:   cmd,
			URL:       targetURL,
			CloseTab:  true,
			Visible:   boolFromMap(opts, "visible"),
			TimeoutMs: intFromMap(opts, "timeoutMs"),
		}
		if params, ok := opts["params"].(map[string]any); ok {
			req.Params = params
		}
		resp, err := rs.deps.Browser.SendMessage(rs.ctx, req, connID)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if !resp.Success {
			panic(vm.NewGoError(fmt.Errorf("browser %s failed: %s", cmd, resp.Error)))
		}
		return resp
	}

	return map[string]any{
		"isConnected": func(name ...string) bool {
			if rs.deps.Browser == nil {
				return false
			}
			bName := ""
			if len(name) > 0 {
				bName = name[0]
			}
			_, err := rs.deps.Browser.ResolveBrowserConnID(bName)
			return err == nil
		},
		"extract": func(targetURL string, opts ...map[string]any) map[string]any {
			var o map[string]any
			if len(opts) > 0 {
				o = opts[0]
			}
			resp := sendBrowser("extract", "extract", targetURL, o)
			c := resp.Result.Content
			md := c.Markdown
			if md == "" {
				md = c.Content
			}
			return map[string]any{
				"url":         firstNonEmpty(c.URL, resp.Result.URL, targetURL),
				"title":       firstNonEmpty(c.Title, resp.Result.Title),
				"description": c.Description,
				"markdown":    md,
				"html":        c.HTML,
				"author":      c.Author,
				"published":   c.Published,
				"site":        c.Site,
				"image":       c.Image,
			}
		},
		"fetchInPage": func(pageURL, apiURL string, opts ...map[string]any) map[string]any {
			o := map[string]any{}
			if len(opts) > 0 && opts[0] != nil {
				for k, v := range opts[0] {
					o[k] = v
				}
			}
			if err := rs.checkDomainPermission(apiURL); err != nil {
				panic(vm.NewGoError(err))
			}
			o["params"] = map[string]any{"url": apiURL}
			resp := sendBrowser("fetchInPage", "fetchInPage", pageURL, o)
			return map[string]any{
				"text": resp.Result.Text,
				"json": resp.Result.JSON,
			}
		},
		"intercept": func(targetURL string, opts ...map[string]any) map[string]any {
			o := map[string]any{}
			if len(opts) > 0 && opts[0] != nil {
				for k, v := range opts[0] {
					o[k] = v
				}
			}
			params := map[string]any{}
			if v, ok := o["urlPatterns"]; ok {
				params["urlPatterns"] = v
			}
			if v, ok := o["scrollRounds"]; ok {
				params["scrollRounds"] = v
			}
			if v, ok := o["waitMs"]; ok {
				params["waitMs"] = v
			}
			o["params"] = params
			resp := sendBrowser("intercept", "intercept", targetURL, o)
			return map[string]any{
				"url":   resp.Result.URL,
				"items": resp.Result.Items,
			}
		},
		"readPage": func(targetURL string, opts ...map[string]any) map[string]any {
			o := map[string]any{}
			if len(opts) > 0 && opts[0] != nil {
				for k, v := range opts[0] {
					o[k] = v
				}
			}
			script := strFromMap(o, "script")
			if script == "" {
				script = "page.readMeta"
			}
			o["params"] = map[string]any{"script": script}
			resp := sendBrowser("readPage", "runPageScript", targetURL, o)
			return map[string]any{
				"url":   resp.Result.URL,
				"title": resp.Result.Title,
				"json":  resp.Result.JSON,
				"text":  resp.Result.Text,
			}
		},
	}
}

// --- 3. grabby.parse ---

func buildParseSDK(vm *goja.Runtime) map[string]any {
	wrapSelection := func(sel *goquery.Selection) map[string]any {
		var buildNode func(s *goquery.Selection) map[string]any
		buildNode = func(s *goquery.Selection) map[string]any {
			return map[string]any{
				"text": func() string { return strings.TrimSpace(s.Text()) },
				"html": func() string {
					h, _ := s.Html()
					return h
				},
				"attr": func(name string) string {
					v, _ := s.Attr(name)
					return v
				},
				"select": func(css string) []map[string]any {
					var out []map[string]any
					s.Find(css).Each(func(_ int, child *goquery.Selection) {
						out = append(out, buildNode(child))
					})
					return out
				},
				"first": func(css string) map[string]any {
					return buildNode(s.Find(css).First())
				},
			}
		}
		return buildNode(sel)
	}

	return map[string]any{
		"html": func(rawHTML string) map[string]any {
			doc, err := goquery.NewDocumentFromReader(strings.NewReader(rawHTML))
			if err != nil {
				panic(vm.NewGoError(err))
			}
			return wrapSelection(doc.Selection)
		},
		"rss": func(rawXML string) map[string]any {
			fp := gofeed.NewParser()
			feed, err := fp.ParseString(rawXML)
			if err != nil {
				panic(vm.NewGoError(err))
			}
			items := make([]map[string]any, 0, len(feed.Items))
			for _, it := range feed.Items {
				pub := ""
				if it.PublishedParsed != nil {
					pub = it.PublishedParsed.UTC().Format(time.RFC3339)
				}
				items = append(items, map[string]any{
					"title":       it.Title,
					"url":         it.Link,
					"summary":     it.Description,
					"content":     firstNonEmpty(it.Content, it.Description),
					"publishedAt": pub,
				})
			}
			return map[string]any{
				"title":       feed.Title,
				"description": feed.Description,
				"link":        feed.Link,
				"items":       items,
			}
		},
	}
}

// --- 4. grabby.store ---

func buildStoreSDK(vm *goja.Runtime, rs *runState) map[string]any {
	scopeKey := func(k string) string {
		id := rs.src.ID
		if id == "" {
			id = rs.manifest.Type
		}
		return "plugin_kv:" + id + ":" + strings.TrimSpace(k)
	}
	return map[string]any{
		"hasItem": func(itemURL string) bool {
			if rs.deps.Store == nil || strings.TrimSpace(itemURL) == "" {
				return false
			}
			it, err := rs.deps.Store.GetScrapedItemFullByURL(itemURL)
			return err == nil && it != nil
		},
		"get": func(key string) string {
			if rs.deps.Store == nil {
				return ""
			}
			v, _ := rs.deps.Store.GetSetting(scopeKey(key), "")
			return v
		},
		"set": func(key, value string) {
			if rs.deps.Store == nil {
				return
			}
			if err := rs.deps.Store.SaveSetting(scopeKey(key), value); err != nil {
				panic(vm.NewGoError(err))
			}
		},
	}
}

// --- 5. grabby.ai ---

func buildAISDK(vm *goja.Runtime, rs *runState) map[string]any {
	checkAI := func() {
		if !rs.hasPermission("ai") {
			panic(vm.NewGoError(fmt.Errorf("permission denied: plugin %q requires 'ai' permission", rs.manifest.Type)))
		}
		if rs.deps.AI == nil {
			panic(vm.NewGoError(fmt.Errorf("AI engine is not available")))
		}
		rs.mu.Lock()
		rs.aiCalls++
		calls := rs.aiCalls
		rs.mu.Unlock()
		if calls > maxAICallsPerRun {
			panic(vm.NewGoError(fmt.Errorf("AI call budget exceeded (max %d per run)", maxAICallsPerRun)))
		}
	}

	return map[string]any{
		"complete": func(prompt string) map[string]any {
			checkAI()
			text, model, err := rs.deps.AI.CompleteForPlugin(rs.ctx, prompt, nil)
			if err != nil {
				panic(vm.NewGoError(err))
			}
			return map[string]any{"text": text, "model": model}
		},
		"extractJSON": func(prompt string, schema ...any) any {
			checkAI()
			var rawSchema *json.RawMessage
			if len(schema) > 0 && schema[0] != nil {
				if s, ok := schema[0].(string); ok && strings.TrimSpace(s) != "" {
					rm := json.RawMessage(s)
					rawSchema = &rm
				} else if b, err := json.Marshal(schema[0]); err == nil {
					rm := json.RawMessage(b)
					rawSchema = &rm
				}
			}
			text, _, err := rs.deps.AI.CompleteForPlugin(rs.ctx, prompt, rawSchema)
			if err != nil {
				panic(vm.NewGoError(err))
			}
			var parsed any
			if err := json.Unmarshal([]byte(text), &parsed); err != nil {
				panic(vm.NewGoError(fmt.Errorf("AI did not return valid JSON: %w", err)))
			}
			return parsed
		},
	}
}

// --- 6. grabby.asr ---

func buildASRSDK(vm *goja.Runtime, rs *runState) map[string]any {
	return map[string]any{
		"isAvailable": func() bool {
			if rs.deps.ASR == nil {
				return false
			}
			env := rs.deps.ASR.CheckEnvironment()
			return env.CloudReady || env.LocalReady
		},
		"transcribe": func(mediaURL string, opts ...map[string]any) map[string]any {
			if !rs.hasPermission("asr") {
				panic(vm.NewGoError(fmt.Errorf("permission denied: plugin %q requires 'asr' permission", rs.manifest.Type)))
			}
			if rs.deps.ASR == nil {
				panic(vm.NewGoError(fmt.Errorf("ASR transcriber is not available")))
			}
			rs.mu.Lock()
			rs.asrCalls++
			calls := rs.asrCalls
			rs.mu.Unlock()
			if calls > maxASRCallsPerRun {
				panic(vm.NewGoError(fmt.Errorf("ASR budget exceeded (max %d per run)", maxASRCallsPerRun)))
			}
			isPageURL := false
			if len(opts) > 0 {
				isPageURL = boolFromMap(opts[0], "isPageURL")
			}
			text, err := rs.deps.ASR.TranscribeMedia(rs.ctx, mediaURL, isPageURL)
			if err != nil {
				panic(vm.NewGoError(err))
			}
			return map[string]any{"text": text}
		},
	}
}

// --- 7. grabby.tts ---

func buildTTSSDK(vm *goja.Runtime, rs *runState) map[string]any {
	return map[string]any{
		"synthesize": func(text string, opts ...map[string]any) map[string]any {
			if !rs.hasPermission("tts") {
				panic(vm.NewGoError(fmt.Errorf("permission denied: plugin %q requires 'tts' permission", rs.manifest.Type)))
			}
			if rs.deps.TTS == nil || rs.deps.AI == nil {
				panic(vm.NewGoError(fmt.Errorf("TTS synthesizer is not available")))
			}
			if len([]rune(text)) > maxTTSRunesPerCall {
				panic(vm.NewGoError(fmt.Errorf("TTS text too long (max %d chars)", maxTTSRunesPerCall)))
			}
			rs.mu.Lock()
			rs.ttsCalls++
			calls := rs.ttsCalls
			rs.mu.Unlock()
			if calls > maxTTSCallsPerRun {
				panic(vm.NewGoError(fmt.Errorf("TTS budget exceeded (max %d per run)", maxTTSCallsPerRun)))
			}

			st := rs.deps.AI.Settings()
			if len(opts) > 0 && opts[0] != nil {
				if v := strFromMap(opts[0], "voice"); v != "" {
					st.TTSVoice = v
				}
				if sp := strFromMap(opts[0], "stylePrompt"); sp != "" {
					st.TTSStylePrompt = sp
				}
			}
			res, err := rs.deps.TTS.Synthesize(rs.ctx, st, text)
			if err != nil {
				panic(vm.NewGoError(err))
			}

			audioURL := ""
			if rs.deps.AudioDir != "" && len(res.Audio) > 0 {
				_ = os.MkdirAll(rs.deps.AudioDir, 0o755)
				sum := sha256.Sum256(res.Audio)
				fileName := hex.EncodeToString(sum[:8]) + ".mp3"
				fullPath := filepath.Join(rs.deps.AudioDir, fileName)
				if err := os.WriteFile(fullPath, res.Audio, 0o644); err == nil {
					audioURL = "/open/api/plugins/audio/" + fileName
				}
			}
			return map[string]any{
				"audio_url":    audioURL,
				"duration_sec": res.DurationSeconds,
				"bytes":        len(res.Audio),
				"provider":     res.Provider,
				"voice":        res.Voice,
			}
		},
	}
}

// --- Return value normalization ---

func parsePluginReturn(val goja.Value, src source.Source, manifest Manifest) (*ingestion.FetchResult, error) {
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return &ingestion.FetchResult{}, nil
	}
	rawJSON, err := json.Marshal(val.Export())
	if err != nil {
		return nil, fmt.Errorf("plugin returned non-serializable value: %w", err)
	}

	var envelope struct {
		Items  []map[string]any      `json:"items"`
		Health *ingestion.HealthHint `json:"health"`
	}
	if err := json.Unmarshal(rawJSON, &envelope); err != nil {
		// Also accept a bare array of items.
		var bare []map[string]any
		if err2 := json.Unmarshal(rawJSON, &bare); err2 != nil {
			return nil, fmt.Errorf("plugin fetch() must return { items: [...] } or an array: %w", err)
		}
		envelope.Items = bare
	}

	defaultCat := strings.TrimSpace(src.DefaultCategory)
	if defaultCat == "" || defaultCat == "auto" {
		defaultCat = manifest.DefaultCategory
	}
	if defaultCat == "" {
		defaultCat = "article"
	}

	outItems := make([]item.ScrapedItem, 0, len(envelope.Items))
	reports := make([]ingestion.ItemReport, 0, len(envelope.Items))
	for _, m := range envelope.Items {
		if len(outItems) >= maxItemsPerRun {
			break
		}
		itemURL := strings.TrimSpace(strFromMap(m, "url"))
		action := strings.ToLower(strings.TrimSpace(strFromMap(m, "action")))
		if action == "" {
			action = "upsert"
		}
		switch action {
		case "upsert", "update", "delete":
		default:
			return nil, fmt.Errorf("unsupported item action %q (use upsert, update, or delete)", action)
		}
		title := strings.TrimSpace(strFromMap(m, "title"))
		if itemURL == "" {
			continue
		}
		if action == "upsert" && title == "" {
			continue
		}
		if action == "delete" {
			displayTitle := firstNonEmpty(title, itemURL)
			origin := firstNonEmpty(strFromMap(m, "origin_source"), src.Name, manifest.Name)
			cat := firstNonEmpty(strFromMap(m, "category"), defaultCat)
			outItems = append(outItems, item.ScrapedItem{
				SourceID:       src.ID,
				OriginSource:   origin,
				Title:          displayTitle,
				URL:            itemURL,
				Category:       cat,
				SourceCategory: src.Category,
				Action:         action,
			})
			reports = append(reports, ingestion.ItemReport{
				Title:    displayTitle,
				URL:      itemURL,
				Category: cat,
			})
			continue
		}

		summary := strings.TrimSpace(strFromMap(m, "summary"))
		content := strings.TrimSpace(strFromMap(m, "content"))
		if content == "" {
			content = summary
		}
		if summary == "" && content != "" {
			r := []rune(content)
			if len(r) > 240 {
				summary = string(r[:240]) + "..."
			} else {
				summary = content
			}
		}
		origin := firstNonEmpty(strFromMap(m, "origin_source"), src.Name, manifest.Name)
		cat := firstNonEmpty(strFromMap(m, "category"), defaultCat)
		pub := parseFlexibleTime(m["published_at"])
		if pub == nil {
			pub = parseFlexibleTime(m["publishedAt"])
		}
		if pub == nil {
			pub = parseFlexibleTime(m["publishedTime"])
		}
		metaStr := ""
		if meta, ok := m["metadata"]; ok && meta != nil {
			if b, err := json.Marshal(meta); err == nil {
				metaStr = string(b)
			}
		}
		displayTitle := firstNonEmpty(title, itemURL)

		outItems = append(outItems, item.ScrapedItem{
			SourceID:       src.ID,
			OriginSource:   origin,
			Title:          title,
			URL:            itemURL,
			Summary:        summary,
			Content:        content,
			Category:       cat,
			SourceCategory: src.Category,
			PublishedAt:    pub,
			Metadata:       metaStr,
			Action:         action,
		})
		rep := ingestion.ItemReport{
			Title:    displayTitle,
			URL:      itemURL,
			Category: cat,
		}
		if content != "" || summary != "" {
			rep.Status = "stored"
			rep.Texts = []source.FetchTextResult{{
				Kind:   "content",
				Status: "stored",
				Source: "plugin:" + manifest.Type,
				URL:    itemURL,
				Chars:  len([]rune(content)),
			}}
		}
		reports = append(reports, rep)
	}

	return &ingestion.FetchResult{
		Items:   outItems,
		Reports: reports,
		Health:  envelope.Health,
	}, nil
}

// --- small helpers ---

func joinArgs(args []any) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = fmt.Sprint(a)
	}
	return strings.Join(parts, " ")
}

func strFromMap(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key]; ok && v != nil {
		if s, ok := v.(string); ok {
			return s
		}
		return fmt.Sprint(v)
	}
	return ""
}

func boolFromMap(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	b, _ := m[key].(bool)
	return b
}

func intFromMap(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int64:
		return int(v)
	case int:
		return v
	default:
		return 0
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func parseFlexibleTime(v any) *time.Time {
	if v == nil {
		return nil
	}
	switch t := v.(type) {
	case float64:
		if t > 1e12 {
			ts := time.UnixMilli(int64(t))
			return &ts
		}
		if t > 0 {
			ts := time.Unix(int64(t), 0)
			return &ts
		}
	case int64:
		if t > 1e12 {
			ts := time.UnixMilli(t)
			return &ts
		}
		if t > 0 {
			ts := time.Unix(t, 0)
			return &ts
		}
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return nil
		}
		for _, layout := range []string{time.RFC3339, time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02"} {
			if parsed, err := time.Parse(layout, s); err == nil {
				return &parsed
			}
		}
	}
	return nil
}
