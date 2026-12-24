# Grabby

<p align="center"><img src="assets/logo-512.png" width="128" alt="Grabby logo"></p>

<p align="center"><b>Turn your Chrome into a local AI newsroom &amp; podcast engine.</b></p>

<p align="center">
  <a href="readme.md">简体中文</a> ·
  <b>English</b> ·
  <a href="#why-not-another-rss-reader">Why Grabby?</a> ·
  <a href="#key-features">Features</a> ·
  <a href="#quick-start">Quick Start</a> ·
  <a href="#mcp--http-api">MCP &amp; API</a> ·
  <a href="#license">License</a>
</p>

Grabby is a **local-first** content capture, viral topic radar, and AI writing workbench:
- **Chrome Extension** borrows your real, logged-in browser to capture X, YouTube, Reddit, Xiaohongshu, Google Search Console, and any SPA/paywalled page as clean Markdown;
- **Single-Binary Native Desktop App** (pure Go + [MyGO](https://github.com/egoist/mygo) GPU UI for macOS / Windows / Linux, zero Electron bloat) bundles SQLite, the scheduler, zero-token momentum scoring, and the AI pipeline — **100% local, zero cloud account required**;
- **Built-in HTTP / WebSocket / MCP Server** in the same process turns Grabby into both your personal content hub and a local browser + knowledge bridge for Claude Code, Cursor, and Codex.

<p align="center">
  <img src="site/public/og-en.png" width="880" alt="Grabby Desktop Overview">
</p>

---

## Why Not Another RSS Reader?

| Capability | Traditional RSS Reader | Grabby |
|---|---|---|
| **Data Sources** | Standard RSS / Atom only | Real logged-in Chrome capture: **X, YouTube, Reddit, Xiaohongshu, GSC, any webpage** + RSS, blog lists, podcasts & GitHub |
| **Content Depth** | Truncated excerpts | **Per-platform enrichment**: RSS full-text backfill, YouTube captions + local Whisper ASR, PDF text extraction, selector-free blog crawling |
| **Extensibility** | Brittle CSS rules | **Single-file JS plugins (Goja sandbox)** with Browser, HTTP, AI, ASR & TTS SDK, dynamic config forms & secret storage |
| **Signal Ranking** | Chronological noise | **Zero-token local topic radar**: time-series 1h/6h engagement velocity, cross-platform resonance & creator benchmarks |
| **Reading & AI** | Plain text only | **4-mode paragraph-aligned translation + streaming AI Q&A**, auto scoring, deterministic rules (`vip`/`mute` to save tokens) & custom feeds |
| **Output Loop** | Read-only inbox | **RSS in → Podcast out**: Daily AI Brief → MP3 Podcast + **Podcast RSS 2.0** (Apple Podcasts / Overcast) + Draft & Card Studio |
| **AI Agent Ready** | Closed client | **Built-in MCP Server + HTTP API + CLI** for Claude Code, Cursor & Codex |

---

## Key Features

### 1. Real-Browser Capture (Chrome Extension)
- Uses your real logged-in Chrome session to handle SPAs, lazy loading, and auth-gated pages without cloud proxies.
- Built-in adapters for **X / Twitter** (search, timeline, likes), **YouTube** (channels, videos), **Reddit** (subreddits, search, threads), **Xiaohongshu**, **Google Search Console**, **GitHub**, **Podcasts**, **RSS/Atom**, and **any URL → Markdown** (Defuddle).
- Supports `extract`, `fetch_in_page`, `intercept` (XHR/network capture), `run_page_script`, and `screenshot` — with multi-browser routing across multiple Chrome instances.

### 2. Deep Full-Text & Media Enrichment
- **RSS Full-Text Backfill**: Automatically fetches full article bodies for summary-only feeds.
- **YouTube Subtitles + Local/Cloud ASR**: Captures public captions and automatically falls back to local `whisper` / `mlx_whisper` (one-click install in Settings) or OpenAI-compatible Whisper APIs when captions are missing.
- **Selector-Free Blog Crawling**: Enable `crawl_links` to auto-discover article links while skipping navigation and pagination.
- **PDF Text Extraction**: Extracts selectable text directly into the reader; falls back gracefully for scanned PDFs.
- **Explainable Logs**: Every fetch run records per-item text source, skip reason, and failure reason.

### 3. Single-File JS Plugins (Goja Sandbox)
Extend Grabby to *any* platform with a single zero-dependency `.js` file:
- Full Host SDK: `grabby.browser`, `grabby.http`, `grabby.parse`, `grabby.store`, `grabby.ai`, `grabby.asr`, `grabby.tts`, `grabby.log`.
- Declarative manifest with auto-generated settings UI (`config_schema`), isolated secret store, execution quotas, and **dry-run previews**.
- Incremental `upsert`/`update`/`delete` semantics that preserve read/star/tag state while recording engagement time series.
- See [plugins/README.md](plugins/README.md).

### 4. Zero-Token Viral Topic Radar & Creator Workspace
- **Zero-Token Local Scoring**: Ranks clustered topics locally using source coverage, platform engagement percentiles, **1h/6h time-series growth velocity**, recency, cross-platform resonance, and creator benchmark boosts.
- **Creator Radar & Benchmarks**: Auto-aggregates creators over 30 days by `(platform, author)` so you can spot rising accounts and bookmark them in one click.
- **Pitch → Draft → Card Studio → Review**: Generate grounded pitches & drafts (X, threads, long-form articles, video scripts), split posts into visual cards in **Card Studio**, and track post performance over 30 days.
- See [docs/workspace-architecture.md](docs/workspace-architecture.md).

### 5. AI Analysis, 4-Mode Translation & Immersive Reader
- **Bring Any Model**: OpenAI, Anthropic, Google, DeepSeek, OpenRouter, LM Studio, Ollama, or custom `base_url` — with built-in [models.dev](https://models.dev) catalog, multi-model failover, and **1-click config import from Claude Code, Codex, OpenCode & CC Switch**.
- **Deterministic Rules & Custom Channels**: Auto-score, tag, and summarize new items; mute noise *before* it hits your LLM; save custom filtered views as sidebar channels.
- **Immersive Reader**: 4-mode paragraph-aligned translation (Original / Replace / Bilingual / Hover) + streaming AI deep-dive & follow-up Q&A with dedicated reader models.

### 6. Daily AI Brief → Auto Podcast → Standard Podcast RSS
- Scheduled morning & evening digests (deduplicated, impact-ranked, capped at 20 must-reads) with a built-in **Daily Brief RSS feed**.
- One-click spoken script + **MP3 synthesis** via free **Edge TTS** (no key required), OpenAI-compatible TTS, or Xiaomi MiMo with auto-fallback.
- Optional **Cloudflare R2** publishing with the included Astro web player ([cloudflare-grabby-news](cloudflare-grabby-news/README.md)) and standard **Podcast RSS 2.0 + iTunes** feed for Apple Podcasts, Overcast, or Pocket Casts.

### 7. Native GPU Desktop App & Data Sovereignty
- Pure Go + MyGO GPU UI (macOS / Windows / Linux), single self-contained binary, system tray mode, light/dark themes, live EN/ZH switching, keyboard shortcuts (`J`/`K`/`V`/`/`/`Esc`), and SHA-256 verified in-app updates.
- 100% local SQLite storage, passwordless loopback, config import/export, redacted diagnostics, and full data export.

---

## Quick Start

### 1. Install the Desktop App
Download the self-contained installer for macOS (Apple Silicon / Intel), Windows, or Linux from [Releases](https://github.com/gusibi/grabby/releases). No Go, Node, or external database required.

### 2. Install & Connect the Chrome Extension
1. Download `grabby-extension-<version>.zip` from Releases and unzip it (or use `chrome-extension/` from this repo).
2. Open `chrome://extensions`, enable **Developer mode**, and click **Load unpacked**.
3. Right-click the Grabby toolbar icon → **Options**, set:
   - **WebSocket URL**: `ws://localhost:5040/ws_browser`
   - **API Key**: `browser-tools`
4. Save — the desktop app will show your browser online.

### 3. Configure AI
Open **Settings → AI Models** and click **Import** to auto-detect profiles from Claude Code / Codex / OpenCode / CC Switch, or add any provider key manually.

### Build from Source
```bash
git clone https://github.com/gusibi/grabby.git && cd grabby
make app   # Requires Go 1.27.3+
```

---

## MCP & HTTP API

Grabby runs an **MCP Server** and **HTTP API** in the same process (independently toggleable in **Settings → Security**, passwordless on `127.0.0.1`).

- **Streamable HTTP / SSE** (Claude Code, Cursor, Codex): `http://localhost:5040/mcp` (or `/mcp/sse`)
- **stdio bridge** (Claude Desktop):
  ```json
  {
    "mcpServers": {
      "grabby": {
        "command": "/Applications/Grabby.app/Contents/MacOS/Grabby",
        "args": ["--mcp-stdio"]
      }
    }
  }
  ```
- **MCP Tool Groups**: Browser (`extract`, `screenshot`, `fetch_in_page`, `list_browsers`), Social (`twitter_*`, `reddit_*`, `xiaohongshu_*`), and Personal Library (`library_search`, `library_get_item`, `library_daily_report`, `feed_*`).

```bash
# Extract any webpage to clean Markdown via your logged-in Chrome
curl -X POST http://localhost:5040/api/extract \
  -H "Content-Type: application/json" \
  -d '{"url": "https://example.com"}'
```

Full API reference: [docs/api-reference.md](docs/api-reference.md).

---

## License

Grabby is licensed under a **Source-Available Non-Commercial License**:
- **Allowed**: Free to download, install, and run for personal use, learning, or non-commercial research.
- **Not Allowed**: Commercial use or unauthorized redistribution/republishing without written permission.

See [LICENSE](LICENSE) for full terms. Commercial licensing inquiries: `czongxiao@gmail.com`.
