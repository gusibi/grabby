# 第三方组件与许可

Grabby 自身以 [Source-Available Non-Commercial License](../LICENSE) 发布。下面是随 App 一起分发的第三方组件。完整依赖树与版本见 `go-server/go.sum` 与 `chrome-extension/package-lock.json`；这里列出直接依赖及其许可类型。

## Go 服务端与桌面 UI

| 组件 | 用途 | 许可 |
| --- | --- | --- |
| github.com/egoist/mygo | 原生桌面窗口与 UI 渲染 | MIT |
| github.com/PuerkitoBio/goquery | HTML 解析 | BSD-3-Clause |
| github.com/firebase/genkit/go | LLM 调用与工具编排 | Apache-2.0 |
| github.com/glebarez/sqlite | 纯 Go SQLite 驱动（GORM） | MIT |
| github.com/glebarez/go-sqlite | 纯 Go SQLite 实现 | BSD-3-Clause |
| gorm.io/gorm | 数据库 ORM | MIT |
| github.com/labstack/echo/v4 | HTTP 服务 | MIT |
| github.com/gorilla/websocket | WebSocket 连接扩展 | BSD-2-Clause |
| github.com/mark3labs/mcp-go | MCP 服务端 | MIT |
| github.com/mmcdole/gofeed | RSS / Atom 解析 | MIT |
| github.com/microcosm-cc/bluemonday | HTML 清洗 | BSD-3-Clause |
| github.com/yuin/goldmark | Markdown 渲染 | MIT |
| github.com/ledongthuc/pdf | PDF 文本提取 | BSD-3-Clause |
| github.com/robfig/cron/v3 | 定时抓取与日报 | MIT |
| github.com/joho/godotenv | `.env` 配置 | MIT |
| github.com/pelletier/go-toml/v2 | TOML 配置 | MIT |
| github.com/tailscale/hujson | 带注释的 JSON 配置 | BSD-3-Clause |
| github.com/google/uuid | ID 生成 | BSD-3-Clause |
| go.uber.org/zap | 结构化日志 | MIT |
| golang.org/x/net | 网络与 HTML 辅助 | BSD-3-Clause |

## Chrome 扩展

| 组件 | 用途 | 许可 |
| --- | --- | --- |
| defuddle | 网页正文提取 | MIT |
| turndown | HTML → Markdown | MIT |

## 打包与运行依赖

- 桌面安装包使用 MyGO 的原生窗口能力，不内置 Chromium 或 Electron。
- Linux 版依赖系统的 WebKitGTK 6.0（`libwebkitgtk-6.0-4`）与 GTK 4.14+，均由发行版提供。
- Windows 版依赖系统 WebView2 Runtime（Windows 10/11 通常已预装）。
- 音视频转写使用用户自行安装的 `ffmpeg`、`yt-dlp`、`whisper` / `mlx_whisper`，不随 App 分发。

## 模型服务

AI 功能调用的是你在设置里配置的第三方模型服务，受各自服务条款与隐私政策约束。Grabby 不转售、不代理这些服务，也不包含任何内置密钥。
