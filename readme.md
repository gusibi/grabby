# Grabby

<p align="center"><img src="assets/logo-512.png" width="128" alt="Grabby logo"></p>

<p align="center"><b>用真实浏览器采集全网内容，在本地零 Token 算出正在涨的选题，再用 AI 解读、写稿、生成日报与播客。</b></p>

<p align="center">
  <b>简体中文</b> ·
  <a href="README.en.md">English</a> ·
  <a href="#为什么不是又一个普通-rss-阅读器">与普通 RSS 的区别</a> ·
  <a href="#核心特色功能">核心特色</a> ·
  <a href="#快速开始">快速开始</a> ·
  <a href="#mcp-与-api">MCP 与 API</a> ·
  <a href="#文档导航">文档导航</a> ·
  <a href="#许可证">许可证</a>
</p>

Grabby 是一款**本地优先（Local-First）**的内容采集、选题雷达与 AI 创作工作台：
- **Chrome 扩展**借用你已登录的真实浏览器采集全网内容；
- **Go 单文件桌面 App**（[MyGO](https://github.com/egoist/mygo) GPU 原生渲染，支持 macOS / Windows / Linux）内置 SQLite、调度器、选题打分引擎与 AI 管线，数据 100% 留在本地，无需云端账号；
- **同进程内置 HTTP / WebSocket / MCP 服务**，让 Grabby 既是你的个人内容工作台，也是 AI Agent 可直接调用的浏览器中转站与私有知识库。

<p align="center">
  <img src="assets/Screenshot.png" width="880" alt="Grabby 桌面端：今天页面的今日日报、筛选条件与最新内容">
</p>

---

## 为什么不是又一个普通 RSS 阅读器？

| 维度 | 普通 RSS 阅读器 | Grabby |
|---|---|---|
| **数据源边界** | 只能订阅标准 RSS/Atom | 真实浏览器插件直接抓 **X / 小红书 / YouTube / Reddit / GSC / 任意登录态网页**，另支持 RSS、博客列表、播客与 GitHub |
| **内容完整度** | 经常只有截断摘要 | **按平台深度补全**：RSS 全文补抓、YouTube 字幕 + 无字幕 ASR 转写、小红书正文/高清图/热评、PDF 自动抽文字 |
| **自定义扩展** | 最多写几条正则/选择器 | **单文件 JS 插件（goja 沙箱）**，开放 Browser / HTTP / AI / ASR / TTS SDK、动态表单与独立密钥，自由接入任何平台 |
| **信息排序** | 按时间倒序，越刷越焦虑 | **选题工作台本地零 Token 打分**：基于时间序列采样算 1h/6h 真实增速、跨平台共振与对标加权，提前发现正在涨的爆款 |
| **阅读与理解** | 纯看原文，外语/长文门槛高 | **四模式段落对照翻译 + 侧边 AI 精读与追问**，配合自动评分、标签、规则引擎（VIP / 静音省 Token）与自定义频道 |
| **输出与闭环** | 看完即止，只进不出 | **输入 → 输出闭环**：AI 日报、一键转口播生成 **MP3 播客 + 标准 Podcast RSS**，以及起草、卡片工坊与发布表现复盘 |
| **Agent 生态** | 封闭客户端 | **内置 MCP Server + HTTP API + CLI**，Claude Code / Cursor 等 Agent 可直接检索你的内容库或调用浏览器抓取 |

---

## 核心特色功能

### 1. 真实浏览器采集：打通全网数据源
- **借用已登录浏览器**：Chrome 扩展在真实浏览器环境中执行采集，天然兼容 SPA、懒加载与登录态页面。
- **主流平台开箱即用**：支持 **X / Twitter**（搜索 / 时间线 / 喜欢）、**小红书**（搜索 / 笔记详情 / 用户主页）、**YouTube**（频道 / 视频）、**Reddit**（板块 / 搜索 / 帖子）、**Google Search Console** 以及任意网页转干净 Markdown（Defuddle）。
- **不止网页提取**：底层支持 `extract`（正文提取）、`fetch_in_page`（页内带登录态请求）、`intercept`（拦截页面 XHR/网络响应）、`run_page_script` 与截图；支持同时挂载多台 Chrome，按名称并发路由。
- **标准订阅全覆盖**：RSS / Atom、博客列表、播客 RSS、GitHub Releases / Trending、API 源，支持 cron 定时、分组管理、启停与即时抓取。

### 2. 按平台深度补全全文，不再只看摘要
- **RSS 全文回填**：开启 `full_content` 自动补抓原文正文，支持旧摘要条目定量回填。
- **YouTube 字幕 + ASR 语音转写**：优先抓取公开字幕；无字幕视频自动回退到 ASR 转写（支持本地 `whisper` / `mlx_whisper` 一键安装，或云端 Whisper 兼容接口）。
- **小红书深度补抓**：新笔记自动补抓完整正文、全部高清配图、收藏/评论数及前 10 条热评；旧笔记按需补查缺失的互动数。
- **博客列表免选择器抓取**：开启 `crawl_links` 自动发现正文里的文章链接，跳过导航、分页与无关链接；需要精确控制时也支持 CSS 选择器。
- **PDF 自动提取**：原文为 PDF 时自动提取文字层直接阅读；扫描件保留摘要并提供原文件入口，避免重复下载。
- **可解释的抓取日志**：每轮抓取逐条记录文本来源、跳过原因与失败原因，状态清晰可查。

> 详细配置字段与抓取策略见 [docs/subscription-text.md](docs/subscription-text.md)。

### 3. 单文件 JS 插件：自由接入任何数据源
不限于内置平台，你可以用单个 `.js` 文件扩展任意数据源（基于 `goja` 沙箱，零外部依赖）：
- **完整的 Host SDK**：提供 `grabby.browser`（extract / fetchInPage / intercept / readPage）、`grabby.http`、`grabby.parse`、`grabby.store`、`grabby.ai`、`grabby.asr`、`grabby.tts` 与 `grabby.log`。
- **开箱即用的工程体验**：声明式 Manifest 自动生成设置表单（`config_schema`）、独立密钥存储（Secret Store）、权限与调用配额控制、**支持试运行（dry-run）预览结果与日志**。
- **增量写入语义**：支持 `upsert` / `update` / `delete`，保留用户的已读/收藏/标签，同时记录计数采样供工作台计算增速。

> 插件开发指南与示例见 [plugins/README.md](plugins/README.md)。

### 4. 选题工作台：本地零 Token 选题雷达 + 创作闭环
> 目标：**每天花 10 分钟，发现下一个可能爆火的选题，知道为什么值得做、应该怎么做，并在别人之前把它做出来。**

- **本地零 Token 话题聚类与打分**：每次刷新都在本地完成，不消耗任何 LLM Token。综合评估**来源覆盖、平台内分位数热度、时间序列 1h/6h 真实增速动量、新鲜度、跨平台共振、对标账号加权（+10）**，并内置 AI 产品发布跨语言事件归类。
- **时间序列观测**：同一帖子再次抓到时更新互动数据并记录历史采样，用来识别真正「还在涨」「正在加速」的早期爆款。
- **创作者雷达 & 对标周报**：按 `(平台, 作者)` 自动聚合近 30 天已抓数据，发现高频爆款博主一键设为对标，并在对标周报中追踪近 7 天动态。
- **从选题到发布的完整创作流**：
  - **AI 出选题 & 评论需求分析**：结合你的定位与素材证据生成短帖 / 长文 / 视频选题；支持导入评论或通过扩展抓取 Reddit 线程分析读者痛点。
  - **写作模板 & 写作样本**：从高表现帖子抽取结构模板（钩子、节奏、CTA），或导入最多 5 篇个人代表作让 AI 贴合你的文风。
  - **多平台起草 & 卡片工坊**：生成 X / 小红书 / 公众号草稿，内置 **卡片工坊** 一键拆分为 Thread 或小红书多图卡片并进行格式检查。
  - **发布表现复盘**：登记发布链接后自动匹配本地 30 天采集记录，也支持手动记录阅读/点赞/收藏/评论，通过 KPI 卡片与趋势图持续复盘。

> 工作台架构与打分公式详见 [docs/workspace-architecture.md](docs/workspace-architecture.md)。

### 5. AI 分析、四模式翻译与沉浸解读
- **灵活的模型管理**：支持 OpenAI、Anthropic、Google、DeepSeek、OpenRouter、LM Studio、Ollama 及自定义 `base_url`；内置 [models.dev](https://models.dev) 模型目录，支持多配置档、轮询与故障转移，并可**一键扫描导入 Claude Code / Codex / OpenCode / CC Switch 的本地配置**。
- **自动筛选 + 规则引擎**：新内容自动评分、分类、摘要、点评、打标；配合确定性规则（`vip` / `mute` / `tag` / `boost`，静音直接跳过 AI 分析省 Token）与自定义保存频道（CustomFeed），快速筛出高价值信息。
- **沉浸阅读器**：应用内直接阅读清洗后的正文，支持快捷键（`J`/`K` 切换、`V` 视图、`Esc` 关闭、`/` 搜索）；**一键全文翻译**提供「原文 / 全部替换 / 段落对照 / 悬浮查看」四种模式且按段落对齐；**一键 AI 解读**在侧栏流式输出核心结论、背景与阅读建议，并支持连续追问（翻译与解读可独立指定模型）。

<p align="center">
  <img src="assets/reader.png" width="880" alt="Grabby 内容库与沉浸阅读面板：AI 精读与清洗后的正文">
</p>

<p align="center">
  <img src="assets/settings-models.png" width="880" alt="Grabby 设置页 · AI 模型：配置档、在线模型目录与一键导入">
</p>

### 6. AI 日报 → 自动播客 → 标准 RSS 输出
Grabby 不只消费 RSS，也帮你把信息流加工成可订阅的个人媒体：
- **AI 早报 / 晚报**：定时去重、按分类配额筛选、由模型按影响面与信息增量挑出必读条目（上限 20 条），支持按日期回看、补生成近 7 天，并**直接提供日报 RSS 订阅地址**。
- **自动生成播客**：一键将日报转为口播稿，通过 TTS（小米 MiMo、免 Key 的 Edge TTS、OpenAI 兼容接口，支持失败自动回退）合成 MP3 保存在本地。
- **一键发布 Web 站 & Podcast RSS**：可选同步到 Cloudflare R2，搭配仓库内置的 Astro 站点（[cloudflare-grabby-news](cloudflare-grabby-news/README.md)）免重新构建实时上线，提供网页播放器、倍速、逐字稿与标准 **Podcast RSS 2.0**（可直接添加到 Apple Podcasts / 小宇宙 / Overcast 等客户端）。

<p align="center">
  <img src="assets/ai-daily.png" width="880" alt="Grabby AI 日报：按日期与类型回看的早报，以及编辑筛选后的正文">
</p>

### 7. 原生桌面体验与本地数据自主
- **原生轻量**：纯 Go + MyGO GPU 渲染界面，无 Electron / WebView 外壳；单个自包含可执行文件，开箱即用，关闭窗口自动驻留托盘。
- **细节打磨**：macOS / Windows / Linux 全平台支持，跟随系统深浅色，中英文界面实时切换，应用内自动更新（SHA-256 校验并自动替换重启）。
- **数据完全归你**：SQLite 本地存储，本机 loopback 永远免密（仅局域网访问时开启 Token）；支持配置导入导出、全部数据导出（自动清空 API Key）与脱敏诊断包。

---

## 快速开始

### 1. 安装桌面 App

前往 [Releases](https://github.com/gusibi/grabby/releases) 下载对应平台安装包。安装包自包含 Go 后端、SQLite 与原生界面，无需安装 Go / Node / 数据库。

<details>
<summary><b>macOS 安装说明（Apple Silicon / Intel）</b></summary>

1. 下载对应芯片版本：
   - Apple Silicon（M1/M2/M3/M4…）：`Grabby-<版本>-macOS-arm64.dmg`
   - Intel：`Grabby-<版本>-macOS-amd64.dmg`
2. 双击 DMG，将 **Grabby** 拖入 **Applications**。
3. 首次打开如遇未公证提示，任选一种方式放行（放行一次后即可正常双击启动，后续可通过「设置 → 关于」应用内自动更新）：
   - 在 Finder 右键 Grabby →「打开」；
   - 或在终端执行：`xattr -dr com.apple.quarantine /Applications/Grabby.app`。

系统要求：macOS 12+。
</details>

<details>
<summary><b>Windows 安装说明（安装包 / 免安装 zip）</b></summary>

1. 下载 `Grabby-<版本>-Windows-amd64-setup.exe`（ARM 设备选 `arm64`）或免安装 `.zip`。
2. 如遇 SmartScreen 提示，点击「更多信息」→「仍要运行」。
3. 默认安装到当前用户目录，无需管理员权限。Windows 11 自带 WebView2；部分 Windows 10 需先安装 [Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/)。
</details>

<details>
<summary><b>Linux 安装说明（.deb / tar.gz）</b></summary>

- **Debian / Ubuntu**：
  ```bash
  sudo apt install ./grabby_<版本>_amd64.deb
  ```
- **其他发行版**：解压 `Grabby-<版本>-Linux-amd64.tar.gz` 后运行 `./grabby`（需预先安装 GTK 4.14+ 与 WebKitGTK 6.0）。
</details>

首次启动会自动在 `127.0.0.1:5040` 启动内置服务（端口冲突自动顺延），默认数据目录：
- macOS：`~/Library/Application Support/Grabby`
- Windows：`%AppData%\Grabby`
- Linux：`~/.config/Grabby`

### 2. 安装并连接 Chrome 扩展

扩展用于借用你已登录的浏览器采集网页与社媒内容：

1. 从 Release 下载并解压 `grabby-extension-<版本>.zip`（或直接使用仓库里的 `chrome-extension/` 目录）。
2. 在 Chrome 打开 `chrome://extensions`，开启「开发者模式」→「加载已解压的扩展程序」。
3. 右键工具栏 Grabby 图标 →「选项」，填写并保存：
   - **WebSocket 服务器地址**：`ws://localhost:5040/ws_browser`（若 App 端口顺延，按「设置 → 常规」同步修改）
   - **API 密钥**：`browser-tools`
   - **浏览器名称**（可选）：多浏览器场景用于区分，如 `chrome-office`
4. 保存后 App 侧栏底部会显示扩展已连接。

### 3. 配置 AI

打开 App → **设置 → AI 模型**：
- 可直接点击 **「导入已有配置」** 自动扫描并导入 Claude Code / Codex / OpenCode / CC Switch 的配置；
- 或选择服务商预设（OpenAI / Anthropic / DeepSeek / Gemini / Ollama 等），填入 API Key 并从 models.dev 目录勾选模型；
- 在「阅读与转写」中可单独指定翻译/解读模型，以及一键安装本地 ASR 工具链（`ffmpeg` / `yt-dlp` / `mlx_whisper`）。

### 其他运行方式（Headless / CLI / 源码构建）

- **Headless 纯服务模式**：`./start.sh`（macOS/Linux）、`python start.py` 或 `make run-go`，仅提供 HTTP API / WebSocket / MCP，支持 `--api=false` / `--mcp=false` 独立开关。
- **命令行 CLI**：
  ```bash
  # macOS / Linux
  curl -fsSL https://raw.githubusercontent.com/gusibi/grabby/main/scripts/install.sh | bash
  # Windows PowerShell
  irm https://raw.githubusercontent.com/gusibi/grabby/main/scripts/install.ps1 | iex

  grabby health
  grabby extract https://example.com
  grabby screenshot https://example.com
  ```
- **从源码构建**（需 Go 1.27.3+）：
  ```bash
  git clone https://github.com/gusibi/grabby.git && cd grabby
  make app   # 构建并启动桌面 App
  ```

---

## MCP 与 API

Grabby 在同一个进程内提供 **MCP Server** 与 **HTTP API**（可在「设置 → 安全」分别开关，本机 loopback 默认免密）。

```
外部 Agent / HTTP 请求 ──> Grabby Go Server ──> WebSocket ──> Chrome 扩展（真实浏览器）──> 目标网页
                                  │
                                  └──> 本地 SQLite 内容库 / AI 日报 / 选题工作台
```

### 作为 MCP Server 接入 AI Agent

- **Streamable HTTP / SSE**（Claude Code / Cursor / Codex 等）：`http://localhost:5040/mcp`（兼容旧客户端 `/mcp/sse`）
- **stdio 模式**（Claude Desktop 等，无需额外安装 CLI）：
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
- **内置 MCP 工具集**：
  - **浏览器工具**：`extract`、`screenshot`、`fetch_in_page`、`list_browsers`
  - **社媒平台工具**：`twitter_*`、`reddit_*`、`xiaohongshu_*`
  - **个人内容库工具**：`library_search`、`library_get_item`、`library_list_sources`、`library_daily_report`、`library_stats`、`feed_*`

### HTTP API 速览

```bash
# 借用真实浏览器提取任意网页为 Markdown
curl -X POST http://localhost:5040/api/extract \
  -H "Content-Type: application/json" \
  -d '{"url": "https://example.com"}'
```

> 完整的 HTTP 端点、多浏览器路由、鉴权与环境变量配置见 [docs/api-reference.md](docs/api-reference.md) 与 [docs/usage.md](docs/usage.md)。

---

## 文档导航

| 文档 | 内容说明 |
|---|---|
| [docs/workspace-architecture.md](docs/workspace-architecture.md) | 选题工作台 4 阶段流程、本地确定性打分公式与代码索引 |
| [docs/subscription-text.md](docs/subscription-text.md) | RSS 全文、博客列表、YouTube 字幕/ASR、播客与 PDF 采集配置 |
| [plugins/README.md](plugins/README.md) | 自定义 JS 数据源插件开发指南与 Host SDK 说明 |
| [cloudflare-grabby-news/README.md](cloudflare-grabby-news/README.md) | AI 日报与播客 Web 站点部署（Astro + Cloudflare R2 + Podcast RSS） |
| [docs/api-reference.md](docs/api-reference.md) | 完整 HTTP API 参考文档 |
| [docs/usage.md](docs/usage.md) | 扩展配置、MCP 接入与进阶用法 |
| [docs/troubleshooting.md](docs/troubleshooting.md) | 常见问题与排查步骤 |
| [docs/privacy.md](docs/privacy.md) | 隐私与数据流向说明 |

---

## 项目结构与开发

```text
grabby/
├── go-server/               # Go 后端 + MyGO 原生桌面 UI（nativeui/）+ HTTP / WS / MCP
├── chrome-extension/        # Chrome 浏览器扩展（Defuddle 正文提取 + 平台抓取 + 网络拦截）
├── plugins/                 # 自定义 JS 数据源插件示例与文档
├── cloudflare-grabby-news/  # 日报与播客 Web 站点（Astro + Cloudflare R2）
├── go-cli/                  # Go 命令行客户端
├── assets/                  # Logo、图标与截图
└── docs/                    # 架构、API、使用与排查文档
```

```bash
# 运行测试
cd go-server && go test ./...
cd chrome-extension && npm ci && npm run build

# 桌面端构建与打包
make build-desktop
make package-macos-app
bash scripts/package-desktop.sh macos 0.3.1   # 支持 macos / windows / linux
```

### 致谢

桌面应用基于 [MyGO](https://github.com/egoist/mygo) 构建，感谢 [@egoist](https://github.com/egoist) 及所有贡献者。第三方组件许可见 [docs/third-party-notices.md](docs/third-party-notices.md)。

### 反馈与贡献

欢迎提交 Issue、Feature Request 或 Pull Request。反馈问题请使用 [反馈模板](.github/ISSUE_TEMPLATE/feedback.yml)，并附上「设置 → 关于 → 导出诊断包」生成的脱敏诊断包（不含正文与 API Key）。

---

## 许可证

本项目采用 **非商业许可协议（Source-Available Non-Commercial License）**：

- **允许**：所有人均可免费下载、安装和运行本软件，用于个人日常使用、学习或非商业研究。
- **禁止商用**：未经原作者书面授权，严禁用于任何商业目的（包括出售、付费服务、商业运营等）。
- **禁止未经授权的二次发表**：严禁擅自复制代码、改名或打包并重新公开发表到其他平台。

详细条款请参阅 [LICENSE](LICENSE)。商业合作或授权请联系：czongxiao@gmail.com。
