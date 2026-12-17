# Grabby

<p align="center"><img src="assets/logo-512.png" width="128" alt="Grabby logo"></p>

<p align="center"><b>本地优先的浏览器采集 + AI 阅读台</b></p>

Grabby 把「用真实浏览器抓网页」和「AI 帮你筛选、总结、归档」放在同一个本地应用里：
Chrome 扩展负责在带登录态的浏览器中抓取内容，Go 服务负责存储、调度与 AI 分析，
桌面 App 提供完整的阅读与管理界面。数据默认只保存在本机 SQLite，不需要云端账号。

- **桌面 App**：[MyGO](https://github.com/egoist/mygo) v1.0.0-beta.7 原生 UI（macOS / Windows / Linux，GPU 渲染）
- **后端 / CLI**：Go（HTTP、WebSocket、MCP 与命令行）
- **Chrome 扩展**：JavaScript
- **桌面界面**：Go，MyGO 原生 UI（GPU 渲染，无 HTML/JS）

同一个进程同时提供 HTTP / WebSocket / MCP 服务，所以它既是桌面 App，也是一个
**浏览器自动化 API 中转站**：外部请求进来后，由它转发给 Chrome 扩展在真实浏览器里执行。

<p align="center">
  <img src="assets/Screenshot.png" width="880" alt="Grabby 桌面端：今天页面的今日日报、筛选条件与最新内容">
</p>

## 功能

### 采集

- **网页提取**：任意 URL → 干净 Markdown / 截图，保留登录态，支持多浏览器路由。
- **订阅源**：RSS / Atom、博客列表、YouTube 频道、播客、API、网页抓取源，cron 定时、启停、立即抓取、抓取日志、分组管理。
  RSS 可补抓原文正文；博客列表打开「抓取页面中的链接」即可自动发现正文里的文章（需要时再用高级选择器适配站点）；原文是 PDF 时自动提取文字版，扫描件则保留摘要并链接原文件；YouTube 保存原始简介与公开字幕，没有字幕时回退到语音转写（ASR）；播客保存节目简介、音频链接与公开文字稿。每轮抓取记录逐条文本来源、跳过与失败原因。
- **平台采集**：X（搜索 / 时间线 / 喜欢）、Reddit（板块 / 搜索 / 帖子）、小红书、Google Search Console。
- **浏览器扩展**：WebSocket 长连接、连接状态图标、按页面一键采集、自动重连。

> 订阅文本采集（RSS 全文、博客列表、YouTube 简介/字幕、播客文字稿）的配置字段、补抓方式、抓取明细 API 与阅读说明见 [docs/subscription-text.md](docs/subscription-text.md)。

### 阅读与管理

- **今天**：当日统计、扩展连接状态、今日日报摘要、最新内容。
- **内容库**：服务端搜索；全部 / 已收藏 / AI 优质；订阅源、内容类型、主题、AI 分类筛选；
  分页加载；详情阅读、收藏、标记已读、单条重新分析。
- **沉浸阅读**：排版优化的正文页；一键全文翻译，支持「原文 / 全部替换 / 段落对照 / 悬浮查看」四种显示，
  翻译与标题按段落对齐；一键 AI 解读会打开对话窗口，流式输出核心结论、要点、背景与阅读建议，并可继续追问。
- **多设备**：一个服务可同时连接多台 Chrome，按名称路由抓取任务。

### 选题工作台

在「工作台」打开「关注范围与目标」，可套用 AI 工具预设。预设会选择已有的 AI 和最新工具分组，限定近 24 小时，填入关注词和排除词。请检查分组，留空会匹配所有分组。保存后，工作台先按范围过滤标题和摘要，再取最近最多 200 条匹配素材，按 36 小时窗口内的网址或标题相似度聚合。

默认打开「今日推荐」，最多展示 5 个候选。优先展示 AI 入选、最近 6 小时出现、报道增加和标记要写的内容。已有稿件按引用 ID、原文链接或同标题排除，同一聚类出现晚于稿件的新发布素材时提示核对续写机会。进入「全部话题」可查看完整排行、筛选、对话和快照。

「刷新榜单」读取本地订阅和插件已入库的素材。综合分考虑来源数、发布后传播速度、同平台互动表现、时效和对标账号；AI 质量分只做小幅去噪。对标账号仅对已有素材加权。「还在涨」只显示有可比互动增长的内容。「报道增多」表示与上次快照相比素材或来源增加。分数只代表本地排序。

平台热度按同平台候选的各项百分位加权，最高 25 分（单项只有 2–4 个样本时该项最高 15 分），折算进综合分时最高 12 分。按阅读、点赞、评论、收藏、转发含引用、平滑点赞率（点赞 ÷（阅读 + 1000））的顺序，X 权重为 25/25/15/10/10/15，小红书为 15/20/15/25/15/10。缺失、无可比样本或全体相同的项不计权，其他项按比例折算。传播速度另按「计数 ÷ 发布后小时数」在同平台候选中的相对位置计分，最高 30 分，避免只奖励账号绝对体量。增长分另算。

订阅再次抓到同一条 X 或小红书内容时，更新已返回的互动数据并记录采样，不重复创建内容。启用全文抓取时，小红书每轮最多为 3 条缺少评论数或收藏数的旧笔记补查详情。未再次出现的帖子不会主动回访；仅重排榜单不会请求平台。正文中的抓取时统计是原始快照，工作台使用更新后的指标。

「出选题」将创作定位、目标读者、风格、避免用语、关注词、对标账号、最近 30 份稿件及其首条引用的标题和最多 20 条候选素材的摘录与可用指标发送给已配置的 AI。默认目标为 6 个短帖、1 篇长文和 1 个视频选题，证据不足时可能更少。点击选题查看推荐理由、代表帖、角度和开头，再选择短帖、长文、大纲或视频脚本生成草稿。系统校验引用编号，事实仍需对照原文核实。可选择 X、小红书或公众号格式，交由模型按平台要求写作。在「创作箱」编辑标题和正文，等待显示已保存到本机后再退出。支持复制和导出 Markdown。粘贴发表后的链接并点击「登记发布链接」，即可在「已发布」回看。登记时间为本地记录时间，不自动发帖。编辑工作台可归档或恢复。删除全部内容时也会清空成果。

- **增速**。订阅或插件写入计数后，对比约 1、6、24 小时前的记录，容许 20% 时间偏差。最新采样需在 1 小时内，基数需大于零。同一平台同一窗口至少 5 条可比素材才按每小时增量排名，增速最多加 40 分，优先 6 小时。小红书用收藏，Reddit 用社区得分，其他已识别平台用阅读或播放。打开工作台不会产生新采样。常见 AI 产品的中英文发布标题可按产品、版本及发布类型匹配。
- **对标周报**。配置对标账号后从「全部话题」进入，按作者和已有范围查看近 7 天最多 200 条内容。频道自身的时间限制仍然有效。
- **写作样本**。在「关注范围与目标」导入最多 5 篇 UTF-8 TXT 或 Markdown，每篇最多 2 MB。每篇前 1200 字随工作台设置保存在本机，生成稿件时交给已配置模型参考，出选题时不发送样文。
- **发布表现**。「已发布」按完整链接匹配本地最近 30 天的采集记录，最近 3 次显示在稿件下方。可手动填写四项累计数并查看与上次的差值。有手动记录后发布链接固定，不自动访问外部平台。
- **话题变化**。同一工作台按共同素材 ID 对比上一次快照，显示综合排名、素材和来源数量变化。首次刷新只建基线。换频道后按各自的快照对比。每个工作台最多保留 30 次快照。素材移出最近 200 条的窗口也会影响排名。
- **自动刷新**。编辑工作台，在「每日自动刷新」中填写本地时间（例如 `08:30`），留空关闭。新建工作台默认 08:30。启动和每分钟检查当天是否已执行，错过后当天补跑一次。定时快照记录已有的原始互动指标，不推算未知增速。任务使用已入库的内容重新聚合和排序，不启动外部采集或 AI 生成。订阅源仍按各自的时间抓取。
- **处理状态**。话题可以标为待处理、已采用、已处理或已忽略，支持按状态筛选。状态随话题内的素材 ID 保存在当前工作台。
- **工作台对话**。向 AI 发送工作台目标、未忽略的前 8 个话题各一条代表素材摘录和同目标、同频道的最近 4 轮对话。回答和引用保存在「创作箱 → 笔记与选题」。
- **评论需求**。展开话题的「评论需求」，可手动粘贴评论，或针对 Reddit 线程通过已连接的扩展读取。检查后再点击分析。最多 80 条、共 12000 字。工作台不单独保存原始评论，分析成果可能包含引用。清空内容也会移除对话、快照和话题状态。

### AI

- **多服务商 / 多配置档**：OpenAI、Anthropic、Google、DeepSeek、OpenRouter、LM Studio、Ollama 或自定义
  `base_url`；内置 [models.dev](https://models.dev) 模型目录（价格、上下文、能力），设置页可搜索、勾选启用，
  也能从服务商实时拉取模型列表；首选模型决定单模型策略使用哪个。
- **自动分析**：新内容自动进入队列，输出质量评分、分类、摘要、点评与标签；按阈值筛出「AI 优质」。
- **多模型策略**：单模型、轮询、故障转移，可限制每分钟请求数。
- **阅读增强模型**：翻译与 AI 解读可分别指定配置档和模型（留空跟随主配置），并设置翻译目标语言。
- **音视频转写（ASR）**：没有公开字幕的 YouTube 视频会自动转写，支持本地 `whisper` / `mlx_whisper` CLI，
  或云端 Whisper 兼容接口（Groq / OpenAI / 自定义）；设置页显示本地工具状态，并可一键安装。
- **AI 日报**：早报 / 晚报定时生成。候选先去重、按分类配额筛选，再由模型按「影响面 / 变化性 / 信息增量」挑出必读内容，
  正文硬上限 20 条，超出时自动裁掉评分最低的条目；支持按日期与类型回看、补生成近 7 天、RSS 订阅。
  内置日报提示词升级时会自动更新，但不会覆盖你自己改过的提示词。
- **可观测**：近 7 天调用次数、Token 用量、平均延迟；支持全量评测与单条重分析。
- **数据自主**：首次启动上手引导说明扩展安装、连接检测与 AI 隐私选项；「设置 → 关于」支持导出全部数据（zip，自动清空 API Key）、一键删除内容、导出脱敏诊断包，以及反馈入口。

### 桌面体验

- macOS / Windows / Linux，跟随系统深浅色；关闭窗口后驻留托盘，服务继续运行。
- 单实例：重复启动会把已有窗口带到前台。
- 设置页按六个 Tab 分组：常规、AI 模型、阅读与转写、提示词与日报、安全、关于。
- **界面语言**：设置 → 常规可切换「自动 / 简体中文 / English」，切换后立即生效，托盘菜单同步更新；
  界面文案以英文为键、中文为译文，缺失译文时回退英文。AI 生成内容、预设订阅源名称等仍以服务端语言为准。
- **应用内自动更新**：设置页「关于」检查新版本，自动下载并用发布页的 SHA-256 校验，
  替换当前版本后自动重启；因为更新包由 App 自己下载，重启后不会再触发未签名应用的安全提示。
- 配置导出 / 导入（AI 配置 + 订阅源），换设备或重装后一键恢复。
- 本机 loopback 请求始终免密；需要给局域网其他设备调用时再开启 Token。

## 快速开始

### 1. 安装桌面 App

从 [Releases](https://github.com/gusibi/grabby/releases) 下载对应平台的安装包。

安装包是**单个自包含的可执行文件**：Go 服务端、HTTP / WebSocket / MCP、SQLite 和桌面界面全部打包在一起，
不需要再安装 Go、Node、数据库或单独启动后端。唯一的外部依赖是系统自带的 WebView
（Windows 的 WebView2、Linux 的 WebKitGTK 6.0）。

#### macOS（DMG，Apple Silicon / Intel 分开打包）

1. 按芯片下载对应的安装包，双击打开：
   - Apple 芯片（M1 / M2 / M3 / M4…）：`Grabby-<版本>-macOS-arm64.dmg`
   - Intel 芯片：`Grabby-<版本>-macOS-amd64.dmg`
2. 把窗口里的 **Grabby** 拖到 **Applications**（窗口内有 Applications 快捷方式）；
3. 在 Finder 侧栏推出磁盘映像；
4. 第一次打开时，因为安装包没有 Apple 公证，系统可能提示
   **「无法打开 Grabby，因为 Apple 无法验证此 App 是否包含恶意软件」**。任选一种方式放行：
   - 在 Finder 里**右键点击 Grabby →「打开」**，在弹窗中再点「打开」；
   - 或打开 **系统设置 → 隐私与安全性**，在页面底部点 **「仍要打开」**；
   - 或用终端执行一次：
     ```bash
     xattr -dr com.apple.quarantine /Applications/Grabby.app
     ```
   放行一次后，之后就可以正常双击启动。

系统要求 macOS 12+；安装包按芯片拆分，arm64 版只包含 Apple 芯片代码，amd64 版只包含 Intel 代码。

> 从带「应用内更新」的版本开始，后续更新可以直接在 App 的 **设置 → 关于** 里完成：
> 检查、下载、校验、替换并重启都自动进行，不会再出现上面的安全提示。首次安装这个功能所在的
> 版本仍然需要按上面的步骤手动放行一次。

#### Windows（安装包 / 免安装 zip）

1. 下载 `Grabby-<版本>-Windows-amd64-setup.exe`（ARM 设备下载 `arm64` 版本）并双击；
2. 如果出现 **「Windows 已保护你的电脑」**（SmartScreen，因为安装包未签名）：
   点 **「更多信息」→「仍要运行」**；
3. 选择安装目录（默认 `%LOCALAPPDATA%\Programs\Grabby`，当前用户安装，**不需要管理员权限**），
   按提示完成；
4. 完成页会勾选 **「运行 Grabby」**，也可以从开始菜单或桌面快捷方式启动。

也可以下载免安装的 `Grabby-<版本>-Windows-amd64.zip`：解压后双击 `Grabby.exe`，
SmartScreen 提示的处理方式相同。建议放在一个固定目录，避免从临时下载目录运行。

- 卸载：**设置 → 应用 → 已安装的应用 → Grabby → 卸载**；
- Windows 11 自带 WebView2；部分 Windows 10 需要先安装
  [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/)。

#### Linux（.deb / tar.gz）

**Debian / Ubuntu**

```bash
sudo apt install ./grabby_<版本>_amd64.deb     # arm64 换成对应的包名
```

也可以在文件管理器里双击 `.deb`，用软件中心安装。安装后从应用菜单启动 Grabby。
`.deb` 会自动声明并安装 GTK 4.14+ 和 WebKitGTK 6.0 依赖。

**其他发行版（tar.gz）**

```bash
tar -xzf Grabby-<版本>-Linux-amd64.tar.gz
cd Grabby-<版本>-Linux-amd64
./grabby
```

请先通过发行版的包管理器安装 GTK 4.14 或更新版本和 WebKitGTK 6.0。Linux 托盘需要桌面环境提供 StatusNotifierItem 支持。

#### 首次启动

- App 会在 `127.0.0.1` 自动启动内置服务（默认端口 `5040`；被占用时自动顺延到 `5041`、`5042`…），
  不需要终端，也不需要另开进程；窗口关闭后驻留托盘，服务继续运行。
- 默认数据目录（`grabby.db`、配置、日志）：
  - macOS：`~/Library/Application Support/Grabby`
  - Windows：`%AppData%\Grabby`
  - Linux：`~/.config/Grabby`
  如果 App 是从仓库的 `dist/` 里运行，会优先复用项目里的 `go-server/` 数据目录。
- 接下来按「2. 安装并连接 Chrome 扩展」和「3. 配置 AI」完成初始化；
  没有连接扩展时仍可浏览已有内容，但采集和 AI 分析需要扩展或订阅源。

#### 从源码构建

需要 Go 1.27.3+；Node.js 22+ 只在构建 Chrome 扩展时需要。

```bash
git clone https://github.com/gusibi/grabby.git
cd grabby
make app          # 构建 → 打包 dist/Grabby.app → 启动
```

也可以只用 `make build-desktop` 编译出 `go-server/grabby-desktop`，
或 `make run-desktop` 前台启动并在终端看日志。

系统要求：macOS 12+ / Windows 10+（WebView2）/ Linux（GTK 4.14+ 和 WebKitGTK 6.0）。

### 2. 安装并连接 Chrome 扩展

扩展是独立安装的（它需要在带登录态的真实浏览器里运行），有两种来源：

- **从 Release 安装**：下载 `grabby-extension-<版本>.zip` 并解压；
- **从源码安装**：直接使用仓库里的 `chrome-extension/` 目录。

1. 打开 `chrome://extensions`，开启「开发者模式」。
2. 点击「加载已解压的扩展程序」，选择解压后的扩展目录（或仓库里的 `chrome-extension/`）。
3. 右键工具栏中的 Grabby 图标 →「选项」，填写：
   - **WebSocket 服务器地址**：`ws://localhost:5040/ws_browser`
   - **API 密钥**：`browser-tools`（需与服务端 `CONNECT_ID` 一致）
   - **浏览器名称**（可选）：多浏览器场景下用于区分，如 `chrome-office`
4. 保存后扩展会自动连接；App 的「今天」页会显示「扩展已连接」，侧栏底部也会显示在线设备数。

> 端口被占用时 App 会自动顺延到 5041、5042…，实际地址以「设置 → 常规」为准，
> 扩展里的地址需要同步修改。

### 3. 配置 AI

打开 App →「设置 → AI 模型」：

1. 选择服务商预设（或自定义），填写 API Key 与 Base URL；
2. 在「模型」里搜索并勾选要用的模型（在线目录来自 models.dev，也可以点「从服务商获取」拉取当前接口的模型列表），
   选中的第一个会被设为「首选模型」，多个模型配合「多模型策略」使用；
3. 点击「测试模型连通性」确认可用后保存，新任务立即生效；
4. 在「阅读与转写」里可以给翻译、AI 解读单独指定模型，并配置无字幕视频的语音转写（ASR）；
5. 在「提示词与日报」里调整分析 / 日报提示词，开关早报与晚报。

### 4. 开始使用

- 在「RSS 源」添加订阅源（RSS / API / 网页），或到「新闻源」做一次平台采集；
- 新内容会自动进入 AI 队列，「AI 分析」页查看评分、分类与优质内容；
- 「今天」和「内容库」各自独立按订阅源 / 类型 / 主题 / AI 分类筛选，互不影响；「今天」还会显示当日概览和今日日报；
- 「AI 日报」按日期与类型查看历史日报，或补生成近 7 天。

### 其他运行方式

- **headless 服务**：`./start.sh`（macOS/Linux）或 `python start.py`，或 `make run-go`。
  服务只提供 API / WebSocket / MCP 与一个状态页（`http://localhost:5040`），完整界面在桌面 App 里。
- **CLI**：`go-cli/`（Go），通过本地服务抓取网页。安装最新版：
  ```bash
  curl -fsSL https://raw.githubusercontent.com/gusibi/grabby/main/scripts/install.sh | bash
  # Windows PowerShell
  irm https://raw.githubusercontent.com/gusibi/grabby/main/scripts/install.ps1 | iex
  ```
  安装后可运行 `grabby health`、`grabby extract <url>`、`grabby screenshot <url>`；
  每次发布都会重新构建 CLI 并随 Release 上传，不依赖仓库里的旧二进制。
  默认连本机 `http://localhost:5040`，无需配置 Token；只有连局域网内开启了 Token 的服务时，才需要设置
  `GRABBY_SERVER_URL` 与 `GRABBY_API_TOKEN`。
- **只要 API / MCP**：不启动桌面 App，直接运行 Go 服务即可（见下文「Web 服务」）。
- **独立开关 API 与 MCP**：桌面 App 在「设置 → 安全」里可以分别开关 HTTP API 服务与 MCP 服务，
  两个都默认开启，也可以只开其中一个，保存后立即生效（切换期间 APP 窗口照常可用）。
  headless 服务用 `--api=false` / `--mcp=false` 选择只开其中一个：
  ```bash
  # 只提供 MCP（API 路由返回 404）
  ./grabby-server --api=false --mcp=true
  # 只提供 HTTP API（/mcp 返回 404）
  ./grabby-server --api=true --mcp=false
  ```

## Web 服务（无桌面 App 时）

不安装桌面 App 也可以只运行 Go 服务，把它当作纯 API / MCP 服务或采集中转站。
headless 服务与桌面 App 使用同一套 Go 服务与 SQLite 数据库，接口完全一致；
`http://localhost:5040` 只显示一个服务状态页，阅读与管理界面在桌面 App 中。

### 环境配置

所有配置集中在 `go-server/.env` 文件中，无需修改代码。

```bash
cd go-server
cp .env.example .env   # 首次使用，复制模板
# 编辑 .env 修改配置
```

`go-server/.env` 示例：

```bash
# 服务器监听地址
HOST=0.0.0.0

# 服务器监听端口
PORT=5040

# 管理后台登录密钥（留空表示不需要登录）
GRABBY_ADMIN_KEY=

# API / MCP 访问 token（留空表示不鉴权）
# 配置后，客户端需携带 X-API-Key / X-Grabby-Token / Authorization: Bearer <token>
GRABBY_API_TOKEN=

# 是否开启调试模式
DEBUG=false

# WebSocket 默认超时时间（秒）
WEBSOCKET_TIMEOUT=5.0

# HTTP API extract 端点超时时间（秒）
API_EXTRACT_TIMEOUT=60.0

# 默认浏览器名称（用于多浏览器场景，留空使用第一个连接）
DEFAULT_BROWSER=
```

配置加载优先级（高到低）：
1. 系统环境变量
2. `go-server/.env` 文件
3. 代码中的默认值

服务启动后，控制台会输出可用的端点地址：

```
HTTP API:
  POST http://localhost:5040/api/extract           - 提取网页 Markdown
  POST http://localhost:5040/api/browsers/register  - 注册浏览器实例
  GET  http://localhost:5040/api/browsers          - 查看已连接的浏览器列表
  GET  http://localhost:5040/api/health            - 健康检查

WebSocket:
  ws://localhost:5040/ws_browser  - 浏览器扩展连接
  ws://localhost:5040/ws_command  - 命令客户端连接

MCP Server:
  http://localhost:5040/mcp      - Streamable HTTP（需 GRABBY_API_TOKEN）
  http://localhost:5040/mcp/sse  - SSE（兼容旧客户端）
```

## 浏览器扩展配置

**打开设置：**

右键点击 Chrome 工具栏中的 Grabby 图标 → **选项 / Options**，打开扩展设置页面。

**填写连接信息：**

| 字段 | 值 | 说明 |
|------|-----|------|
| **WebSocket 服务器地址** | `ws://localhost:5040/ws_browser` | 服务器 WebSocket 端点 |
| **API 密钥** | `browser-tools` | 必须与服务器 `.env` 中的 `CONNECT_ID` 一致 |
| **浏览器名称** | `chrome-office` | 多浏览器场景下的标识名称（可选） |
| **启动时自动连接** | 勾选 | 推荐开启 |

![扩展设置示例](docs/extension-settings.png)

**认证原理：**

扩展连接时会把 **API 密钥** 作为 `conn_id` 参数附加到 WebSocket URL：

```
ws://localhost:5040/ws_browser?conn_id=browser-tools
```

服务器会验证 `conn_id` 是否匹配 `CONNECT_ID`。两端必须一致，否则连接会被拒绝（403）。

**保存并连接：**

1. 填写上述字段
2. 点击页面底部的 **保存设置**
3. 扩展自动尝试连接
4. 看到"连接状态：已连接"即表示成功

> 如果连接失败，检查：服务器是否已启动、WebSocket 地址和端口是否正确、API 密钥是否与服务器配置一致。

## API 与 MCP

### HTTP API 使用

#### 提取网页内容为 Markdown

```bash
# API_KEY 未配置时
curl -X POST http://localhost:5040/api/extract \
  -H "Content-Type: application/json" \
  -d '{"url": "https://example.com"}'

# API_KEY 已配置时
curl -X POST http://localhost:5040/api/extract \
  -H "Content-Type: application/json" \
  -H "X-API-Key: your_api_key" \
  -d '{"url": "https://example.com"}'

# 指定浏览器（多浏览器场景）
curl -X POST http://localhost:5040/api/extract \
  -H "Content-Type: application/json" \
  -H "X-API-Key: your_api_key" \
  -d '{"url": "https://example.com", "browser": "chrome-office"}'
```

**请求参数：**

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| url | string | 是 | 要提取的网页 URL |
| browser | string | 否 | 浏览器名称，为空时使用默认浏览器 |

**成功响应（200）：**

```json
{
  "success": true,
  "url": "https://example.com",
  "title": "Example Domain",
  "markdown": "# Example Domain\n\nThis domain is for use in illustrative examples..."
}
```

**错误响应：**

- `503` - 浏览器扩展未连接
- `502` - 浏览器扩展执行错误
- `504` - 提取超时或连接断开
- `500` - 服务器内部错误

#### 注册浏览器实例

在浏览器扩展连接之前，需要先注册浏览器。

```bash
# API_KEY 未配置时
curl -X POST http://localhost:5040/api/browsers/register \
  -H "Content-Type: application/json" \
  -d '{"connect_id": "browser-tools", "name": "chrome-office"}'

# API_KEY 已配置时
curl -X POST http://localhost:5040/api/browsers/register \
  -H "Content-Type: application/json" \
  -H "X-API-Key: your_api_key" \
  -d '{"connect_id": "browser-tools", "name": "chrome-office"}'
```

**请求参数：**

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| connect_id | string | 是 | 浏览器连接标识，需与扩展的 API 密钥一致 |
| name | string | 是 | 浏览器名称，不可重复 |

**成功响应（200）：**

```json
{
  "success": true,
  "browser": {
    "connect_id": "browser-tools",
    "name": "chrome-office"
  }
}
```

**错误响应：**

- `400` - 缺少 connect_id 或 name
- `409` - connect_id 已注册但名称不同，或名称已被占用

#### 查看已连接的浏览器列表

```bash
curl http://localhost:5040/api/browsers
```

**响应：**

```json
{
  "browsers": [
    {"conn_id": "ws_browser:browser-tools", "name": "chrome-home"},
    {"conn_id": "ws_browser:browser-tools", "name": "chrome-office"}
  ],
  "count": 2
}
```

#### 健康检查

```bash
# API_KEY 未配置时
curl http://localhost:5040/api/health

# API_KEY 已配置时
curl -H "X-API-Key: your_api_key" http://localhost:5040/api/health
```

**响应：**

```json
{
  "status": "ok",
  "browser_connected": true,
  "browser_count": 2,
  "browsers": [
    {"conn_id": "ws_browser:browser-tools", "name": "chrome-home"},
    {"conn_id": "ws_browser:browser-tools", "name": "chrome-office"}
  ],
  "timestamp": "2026-05-25T12:00:00"
}
```

### 多浏览器并发

一台服务器可以同时连接多个 Chrome 实例，实现并行抓取：

1. 在每台 Chrome 的扩展设置中填入不同的**浏览器名称**（如 `chrome-home`、`chrome-office`）
2. 请求时通过 `browser` 参数指定使用哪个浏览器
3. 未指定时使用默认浏览器（可通过 `DEFAULT_BROWSER` 配置）

```bash
# 同时向两个浏览器发送请求（在终端中并行执行）
curl -X POST http://localhost:5040/api/extract \
  -H "Content-Type: application/json" \
  -d '{"url": "https://news.ycombinator.com", "browser": "chrome-home"}' &

curl -X POST http://localhost:5040/api/extract \
  -H "Content-Type: application/json" \
  -d '{"url": "https://example.com", "browser": "chrome-office"}' &

wait
```

### MCP 工具使用

Grabby 安装后即可作为 MCP Server 被 Agent 直接使用，不需要安装 CLI。MCP 与 HTTP API 服务
相互独立，可以在「设置 → 安全 → API 与安全」分别开关（默认都开启）；MCP 监听在同一个端口的
`/mcp`，关闭 API 服务后 `/mcp` 仍然可用，反之关闭 MCP 后 `/mcp` 返回 404。

- **HTTP 客户端**（Claude Code / Codex / Cursor 等）：
  `http://localhost:5040/mcp`（Streamable HTTP），旧客户端可用 `/mcp/sse`
- **仅支持 stdio 的客户端**（Claude Desktop 等）：把 APP 自身作为桥接命令，无需额外安装 CLI：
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
  桥接进程通过本机 HTTP MCP 转发到正在运行的 APP（自动探测 5040–5071 端口，也可用
  `--mcp-url` 或 `GRABBY_MCP_URL` 指定），所以使用前保持 APP 运行即可。
  headless 版本同样支持 `grabby-server --mcp-stdio`。
- **工具分类**：
  - 浏览器类：`extract`、`screenshot`、`fetch_in_page`、`list_browsers`
  - 平台类：`twitter_*`、`reddit_*`、`xiaohongshu_*`
  - 内容库类：`library_search`、`library_get_item`、`library_list_sources`、`library_daily_report`、`library_stats`、`feed_*`

「API 接入」页面会展示当前 MCP 状态、可复制的 HTTP / stdio 配置片段。完整参数与连接方式见
[docs/usage.md](docs/usage.md#mcp-工具使用)。

## 桌面 App（MyGO）

桌面 App 是 Grabby 的主要使用方式。界面由 MyGO 的原生 UI 工具包（`go-server/nativeui`）
用 Go 直接绘制，不经过 HTML/JS，也没有 WebView 外壳：侧栏、卡片流、表单、弹窗、对话框
全部是 GPU 渲染的原生控件，跟随系统深浅色。唯一保留的 WebView 嵌在阅读器里，用来显示
经过清洗的富文本正文；日报正文则用原生 Markdown 组件渲染。

### 关于 MyGO

桌面应用基于 [MyGO](https://github.com/egoist/mygo) v1.0.0-beta.7 构建。MyGO 负责窗口、原生 UI、
菜单栏托盘、Dock 图标、单实例锁与 `.app` 打包等能力，Grabby 专注于界面与业务逻辑。
界面代码在 `go-server/nativeui/`，入口文件是 `go-server/main_desktop.go`，
`make package-macos-app` 生成可分发的 `dist/Grabby.app`。

感谢 MyGO 作者 [@egoist](https://github.com/egoist) 及所有贡献者。

> headless 服务仍可通过 `/open/api` 与 MCP 使用；桌面 App 自身不再加载任何 Web 管理页面。

### APP 功能

APP 复用与 headless 服务相同的后端接口。侧栏顶部是常用阅读入口，中部按分组显示订阅源和未读数，下方可打开工具、设置和浏览器连接详情。点分组名称读取整组内容，点分组左侧箭头展开或折叠，点订阅源只看该源。通过订阅区的「管理」增删或调整订阅源。

| 页面 | 功能 | 主要接口 |
|---|---|---|
| 今天 | 当日统计、扩展连接状态、今日日报摘要、最新内容 | `/open/api/health`、`/open/api/stats`、`/open/api/items`、`/open/api/ai/daily/list` |
| 内容库 | 服务端搜索；全部 / 已收藏 / AI 优质；订阅源、内容类型、主题、AI 分类标签筛选；加载更多、详情、收藏、已读 | `/open/api/items`、`/open/api/ai/items`、`/api/items/:id/*` |
| 订阅目录 | 全部订阅、按组或按源阅读、未读计数 | `/api/sources`、`/open/api/items`、`/open/api/stats` |
| RSS 源 | 订阅源增删改、启停、单条与批量立即抓取、抓取日志、分组 | `/api/sources`、`/api/sources/:id/toggle|run`、`/api/logs`、`/api/logs/:id` |
| 新闻源 | 来源分组跳转、X / Reddit / 小红书 / 网页提取采集、提取归档 | `/api/twitter/*`、`/api/reddit/*`、`/api/xiaohongshu/*`、`/api/extract`、`/api/captures/extract` |
| AI 分析 | 「优质内容 / 概览与配置」两个 Tab；队列与用量统计、连通性测试、全量评测、优质内容（含分析时间）、单条重分析 | `/open/api/ai/stats`、`/api/ai/test`、`/api/ai/start_eval`、`/open/api/ai/*` |
| AI 日报 | 按日期 / 类型查看、生成、补生成近 7 天、历史列表（含生成时间）、RSS 订阅地址；正文上限 20 条 | `/open/api/ai/daily`、`/open/api/ai/daily/list`、`/api/ai/daily/generate` |
| 浏览器设备 | 在线状态、断开 / 禁用 / 解禁、扩展连接信息 | `/api/browsers*` |
| API 接入 | Base URL、MCP、鉴权、中转链路、端点清单与 curl 示例 | — |
| 设置 | 六个 Tab：常规、AI 模型、阅读与转写、提示词与日报、安全、关于（含配置导出 / 导入、应用内更新） | `/api/ai/settings`、`/api/desktop/settings`、`/api/ai/test`、`/api/config/*` |

<p align="center">
  <img src="assets/ai-daily.png" width="880" alt="Grabby AI 日报：按日期与类型回看的早报，以及编辑筛选后的正文">
</p>

「生成日报」是异步任务：App 提交后会等到服务器真正写入新日报才刷新页面，不再依赖固定延时；
今天的日报可以在「今天」页直接重新生成。

### 阅读体验

- **展示方式**：顶部工具栏可在「卡片」与「列表」之间切换，选择写入 `localStorage`，下次启动保持；
  快捷键 `V` 随时切换。
- **相关链接**：侧栏底部提供「浏览器插件」「项目网站」「Releases」三个链接，点击后由系统默认
  浏览器打开，不会打断 App 内的阅读状态。
- **应用内阅读**：点击任意卡片或列表行，右侧滑出阅读面板，展示服务端抓取并清洗过的全文，
  不再跳出浏览器。面板包含来源与分类、AI 精读（评分环、摘要、点评、标签）、阅读进度条、
  阅读时长、收藏按钮，以及底部「在浏览器打开」兜底链接。PDF 条目会显示文档卡片：
  能提取文字时直接展示文字版，扫描件则提供「打开 PDF 原文」入口。
- **阅读时的列表**：面板打开后，左侧列表进入紧凑模式——封面、标题、摘要、统计模块同步缩小，
  滚动位置保持不变，方便在列表与文章之间来回切换。阅读面板占据剩余全部宽度（列表固定为
  420px 紧凑栏），窗口宽度低于 1120px 时改为覆盖式全宽布局（窗口最小宽度 900px）。
- **快捷键**：`Esc` 关闭面板并回到原列表项；`J` / `K` 下一篇 / 上一篇；`V` 切换卡片 / 列表；
  `/` 聚焦搜索框（内容库）。
- **未抓取到正文**：仍会显示摘要、AI 分析与来源信息，并提示在浏览器中打开原文；
  系统「减少动态效果」开启时，滑入与字号过渡会自动收敛。

<p align="center">
  <img src="assets/reader.png" width="880" alt="Grabby 内容库与阅读面板：来源筛选、AI 精读与清洗后的正文">
</p>

设置页把配置拆成六个 Tab，顶部分段控件切换，「AI 分析」页的「模型设置」会直接打开 AI 模型 Tab：

1. **常规** — 服务状态、监听地址、数据目录、日志目录、扩展连接情况；
2. **AI 模型** — 启用开关、配置档选择 / 新建（对应后端的 provider profiles）、服务商预设
   （OpenAI / Anthropic / DeepSeek / Gemini / OpenRouter / LM Studio / Ollama / 自定义等）、
   Base URL、API Key、模型选择器、每分钟请求上限、优质阈值、多模型策略、连通性测试；
3. **阅读与转写** — 翻译目标语言、翻译与解读模型；ASR 模式（自动 / 云端 / 本地 / 关闭）、
   接口地址、API Key、模型，本地 `ffmpeg` / `yt-dlp` / `mlx_whisper` / `whisper` 的安装状态与一键安装；
4. **提示词与日报** — 系统提示词与日报提示词、早报 / 晚报开关与时间；
5. **安全** — HTTP API 服务 / MCP 服务开关、Token 开关 / 生成 / 保存、局域网访问开关、鉴权说明；
6. **关于** — 数据目录、`grabby.db` 与 `desktop-settings.json`、配置导出 / 导入、当前版本与检查更新；
   下载校验通过后自动替换并重启。

<p align="center">
  <img src="assets/settings-models.png" width="880" alt="Grabby 设置页 · AI 模型：配置档、在线模型目录与勾选启用">
</p>

模型配置必须写在「配置档（profile）」里：后端会用当前配置档回填 provider / model / base_url，
所以设置页直接编辑选中的配置档并把它设为当前使用，保存后立即对新分析任务生效。
切换配置档会重新载入该档的字段；新建配置档从空白表单开始，不会复制已有的 Key。

「模型」字段是一个选择器，而不是手填列表：

- **在线目录**：读取 models.dev 快照（服务商、模型、上下文长度），可搜索、勾选启用，也可手动刷新；
- **从服务商获取**：用当前连接调用供应商的 `/v1/models`（Anthropic / Gemini / Ollama 各自适配），
  结果按端点缓存，换服务商或 Base URL 不会显示旧列表；
- **首选模型**：决定单模型策略先调用哪个；移除首选后自动回退到列表中的下一个；
- **手动填写**：目录和服务商都覆盖不到的自建端点，仍可直接填写模型 ID。

设置页同时支持：

- **导入已有配置**：自动扫描 Claude Code、Codex、OpenCode、CC Switch 的本地配置，预览后一键导入连接、Key、端点和模型；
- **多模型**：一个配置档可勾选多个模型，按「多模型策略」轮询或故障转移；
- **配置备份**：把 AI 配置与订阅源导出为 `grabby-config-*.json`，换设备或重装后导入；AI 配置整体覆盖，数据源按 ID 合并，内容库与抓取日志不受影响；
- **用量**：「AI 分析」页展示近 7 天的调用次数、Token 与平均延迟，数据来自 `ai_usage` 表。

写操作走 `/api/*`，读操作走 `/open/api/*`。**APP 内不需要任何 token**：服务与本机调用（WebView、CLI、MCP、扩展）
全部走 loopback，永远免密，也不会弹登录框；Token 只用于保护来自其他设备的请求，默认关闭。

APP 不只是界面：完整的 HTTP / WebSocket / MCP 服务仍然跑在同一个 Go 进程里，
所以它本身就是一个 **API 中转站**：

```
外部调用 POST /api/extract ──> APP 内的 Go server ──> ws://localhost:5040/ws_browser ──> Chrome 扩展 ──> 目标网页
```

### 构建与运行

```bash
make build-desktop       # 生成 go-server/grabby-desktop
make run-desktop         # 构建并启动
make package-macos-app   # 生成 dist/Grabby.app（本机架构，未签名）
```

打包之后**直接双击 `dist/Grabby.app` 就能用**：服务随 APP 一起启动，不需要终端，也不需要另开进程；
仓库里打出来的这个 bundle 会自动复用 `go-server/` 的数据库与 `.env`，订阅源和内容库都在。

发布产物使用统一脚本构建（CI 也调用它）：

```bash
bash scripts/package-desktop.sh macos   0.3.1   # 按架构 .dmg（arm64 + amd64，可用 ARCH=arm64 只打一个）
bash scripts/package-desktop.sh windows 0.3.1   # .exe + zip + NSIS 安装包（需 go-winres、makensis）
bash scripts/package-desktop.sh linux   0.3.1   # 可执行文件 + tar.gz + .deb（需 dpkg-deb）
```

桌面 App 是**单个自包含的可执行文件**：Go 服务端、HTTP / WebSocket / MCP、SQLite 与
原生界面代码都编译进二进制，运行时不依赖 Go、Node 或任何后端进程；
交叉编译使用 `CGO_ENABLED=0`（MyGO 是纯 Go），因此 macOS / Windows / Linux 的产物都可以在任意机器上构建。

MyGO 要求 Go 1.27.3+（`go-server/go.mod` 已升级）。若本机设置了 `GOSUMDB=off`，
Go 自动切换 toolchain 会失败，Makefile 的 desktop target 已临时指定 `GOSUMDB=sum.golang.org`。

### 测试

```bash
cd go-server && go test ./...                        # 后端单元测试
cd chrome-extension && npm ci && npm run build      # 生成 defuddle bundle
```

### 发布（打 tag）

打包由 GitHub Actions 完成，工作流见 `.github/workflows/release.yml`：

```bash
git tag v0.3.1
git push origin v0.3.1
```

推送 `v*` tag 后会自动：

1. 构建 Chrome 扩展（`grabby-extension-<version>.zip`）；
2. 交叉编译 headless server 与 CLI（darwin / linux / windows × amd64 / arm64）；
3. 构建桌面 App：
   - macOS：按架构分别构建 arm64 / amd64 两个 `.dmg`（各自写入版本号、ad-hoc 签名），不再合并成通用二进制；
   - Windows：用 go-winres 写入图标与版本信息，生成 `.exe`、免安装 zip 和 NSIS 安装包（amd64 / arm64）；
   - Linux：生成可执行文件、`.tar.gz` 和 `.deb`（amd64 / arm64，含桌面入口与图标）；
4. 运行 `go test ./...`；
5. 创建 GitHub Release，附上全部产物与 `checksums.txt`。

也可以在 Actions 页面手动触发 `workflow_dispatch`，填写版本号后只构建产物，不会创建 Release。
本地打包使用同一个脚本，命令见上文「构建与运行」。

### 配置

**打开 APP 即自动启动服务**，不需要终端，也不需要额外的进程：HTTP / WebSocket / MCP 服务就运行在 APP 进程内。

headless 服务可以用 `GRABBY_SERVE_API` / `GRABBY_SERVE_MCP`（默认 `true`）或命令行参数
`--api` / `--mcp` 选择只开 API 或只开 MCP；`--mcp-stdio` 以 stdio 桥接模式运行并转发到本机正在运行的服务。
桌面 App 里的「设置 → 安全」对应同样的两个开关，保存即时生效。

数据目录按以下顺序确定，不需要手动配置：

1. `GRABBY_DESKTOP_DATA_DIR` 环境变量（显式指定，优先级最高）；
2. 上次启动记住的目录（`~/Library/Application Support/Grabby/data-dir.txt`）；
3. 可执行文件附近的 `go-server/` 目录 —— 所以仓库里 `make package-macos-app` 产出的
   `dist/Grabby.app` 双击后会**直接复用项目现有的 `grabby.db` 和 `.env`**，订阅源、内容库都在；
4. 系统用户数据目录（macOS: `~/Library/Application Support/Grabby/`），用于安装到 `/Applications` 的独立副本。

实际使用的目录会在「设置 → 关于」里显示。

| 环境变量 | 默认 | 说明 |
|---|---|---|
| `GRABBY_DESKTOP_DATA_DIR` | 自动识别 | 强制指定数据目录 |
| `GRABBY_DESKTOP_HOST` | `127.0.0.1` | 设为 `0.0.0.0` 可让其他设备访问 API；无 Token 时自动回退为本机 |
| `PORT` | `5040` | 被占用时自动顺延，实际地址显示在「设置 → 常规」与托盘菜单 |

Token 与对外访问**不读环境变量，也不读 `.env`**，只在 APP 的「设置 → 安全」里配置并保存到
`desktop-settings.json`（与 `grabby.db` 同级，`0600` 权限）。Token 保存后立即生效；
监听范围改变需要重启 APP。开启对外访问时必须先设置 Token，否则保存会被拒绝。

HTTP API 服务与 MCP 服务也保存在 `desktop-settings.json`（`api_enabled` / `mcp_enabled`，默认都为 `true`），
在「设置 → 安全」保存后立即生效，至少保留一个开启。关闭 API 服务时 CLI / curl 会收到 404，
APP 自身窗口通过进程内凭证继续调用内置接口；浏览器扩展的注册与 WebSocket 连接在两个模式下都保持可用。

`.env` 里遗留的 `GRABBY_ADMIN_KEY` / `GRABBY_API_TOKEN` 对 APP 无效（启动时被清空），
所以不会出现「一打开就要求登录」的情况；headless 服务与命令行的鉴权行为完全不变。

### 行为

- 关闭窗口**不会退出**：APP 留在托盘，API 服务继续运行；从托盘选择「退出」才会优雅关闭调度器、任务队列和数据库。
- 单实例：重复启动会把已运行的窗口带到前台。
- 浏览器扩展连接到 APP 显示的端口（默认 `ws://localhost:5040/ws_browser`）；端口顺延时需在扩展设置里同步修改。
- 端口顺延时 APP 仍然提供自己的 UI，不会退回 Web 页面。

### 已知限制

- Grabby 的桌面安装包支持 macOS 12+、Windows 10+ 和 Linux。阅读器依赖系统 WebView，Windows 需 WebView2 Runtime，Linux 需 WebKitGTK 6.0。
- 安装包是自包含的单个可执行文件，不需要 Go / Node / 数据库；但 Linux 仍需要系统安装 GTK 4.14+ 与 WebKitGTK 6.0（`.deb` 已声明依赖）。
- macOS 与 Windows 产物**没有购买代码签名证书**：macOS 只做 ad-hoc 签名、未公证；Windows 安装包未签名。
  首次启动的处理方式（右键打开 / 「仍要运行」）见上文「安装桌面 App」。
- Chrome 扩展仍需单独安装（登录态在真实浏览器里），APP 不会替你安装。
- **本地语音转写需要自己准备工具链**：`ffmpeg`、`yt-dlp` 和 `whisper` / `mlx_whisper`，可在「设置 → 阅读与转写」
  一键安装（macOS 走 Homebrew，Apple Silicon 默认 `mlx_whisper`）；云端转写需要兼容 OpenAI
  `/audio/transcriptions` 的接口和 API Key。两种途径都不可用时，无字幕视频只保留简介。
- **对外监听时 HTTP 与 WebSocket 都会校验 Token**：远端 HTTP 请求带 `X-API-Key`（或 `Authorization: Bearer`），
  远端 WS 握手带 `?token=`。Chrome 扩展在填写 Token 后会自动同时用于注册请求和 WS 握手，因此局域网连接可以直接用。
  本机 loopback 请求始终免密，所以本机上的 Chrome 扩展、CLI、MCP 客户端与 APP 自身不受影响，
  headless 服务的鉴权行为也没有变化。`CheckOrigin` 仍为允许，不要把 Token 长期暴露在不可信网络里。

## 项目架构

```
grabby/
├── go-server/               # Go 后端 + 桌面入口（唯一后端）
│   ├── main.go              # headless 服务入口
│   ├── main_desktop.go      # 桌面 App 入口（MyGO）
│   ├── internal/
│   │   ├── domain/          # 领域模型（capture / item / source / ai / browser）
│   │   ├── application/     # 业务逻辑（scraping / ai / transcribe / scheduler / twitter / reddit / xiaohongshu / backup）
│   │   ├── infrastructure/  # 基础设施（browserws / sqlite / llm / browserregistry / catalog）
│   │   └── interfaces/      # 对外接口（http / websocket / mcp / dto）
│   ├── nativeui/            # 桌面 App 原生界面（MyGO UI：侧栏、卡片、表单、阅读器）
│   ├── web/                 # headless 服务的内置状态页
│   └── desktop/             # 桌面打包资源（图标、Info.plist）
├── assets/                  # 品牌 Logo 与各平台图标（icons/macos|windows|linux）
├── go-cli/                  # Go 版命令行客户端
├── python-cli/              # Python 版命令行客户端（免编译）
├── chrome-extension/        # Chrome 浏览器扩展
│   ├── background.js        # 后台服务脚本
│   ├── lib/                 # 提取 / WebSocket / 截图
│   ├── popup/ options/      # 弹窗与设置页
│   └── manifest.json        # 扩展配置
├── docs/                    # 使用与 API 文档
├── packaging/               # 桌面打包配置（Windows NSIS / Linux desktop entry）
├── scripts/                 # 安装与打包脚本（含 package-desktop.sh）
├── site/                    # 官网（Astro）
├── start.sh / start.py      # 启动脚本 (macOS / Linux / Windows)
└── readme.md                # 本文档
```

## 数据流

### 网页提取（API）

```
用户/Agent
    |
    | POST /api/extract {url}
    v
Go Server
    |
    | WebSocket 发送 extract 命令
    v
Chrome Extension
    |
    | 打开 URL → 提取 HTML → 返回结果
    v
Go Server
    |
    | HTML → Markdown 转换
    v
JSON 响应 {url, title, markdown}
```

### 订阅与 AI 阅读

```
RSS / API / 平台采集（X、Reddit、小红书…）
    |
    | scheduler + task queue
    v
Chrome Extension（真实浏览器，保留登录态）
    |
    v
SQLite（scraped_items）
    |
    | AI 队列：评分 / 分类 / 摘要 / 点评
    v
┌───────────────┬──────────────────┐
│ 内容库 / 今天  │  AI 日报（早报/晚报）│
└───────────────┴──────────────────┘
```

## 帮助与支持

- 第一次启动会有上手引导，介绍扩展安装、连接检测与 AI 隐私选项；之后可以在「设置 → 关于 → 帮助与反馈」重新查看。
- 常见问题与排查步骤见 [docs/troubleshooting.md](docs/troubleshooting.md)。
- 隐私与数据流向见 [docs/privacy.md](docs/privacy.md)，第三方组件许可见 [docs/third-party-notices.md](docs/third-party-notices.md)。
- 反馈问题时请使用 [反馈模板](.github/ISSUE_TEMPLATE/feedback.yml)，并附上「设置 → 关于 → 导出诊断包」生成的诊断包；它只包含版本、平台、脱敏配置与日志末尾，不含正文或 API Key。

## 贡献指南

我们欢迎各种形式的贡献，包括但不限于：
- 报告问题
- 提交功能请求
- 代码贡献

请遵循以下步骤：
1. Fork本项目
2. 创建您的功能分支
3. 提交您的修改
4. 推送分支并创建Pull Request

## TODO

- [x] HTTP API 提取网页 Markdown
- [x] 订阅源 / 平台采集与 AI 分析
- [x] AI 早报 / 晚报与桌面 App
- [x] 配置导入 / 导出
- [x] macOS 分架构 DMG / Windows 安装包 / Linux 包
- [x] 无字幕视频的本地 / 云端语音转写（ASR）
- [ ] 提取规则配置

## 许可证

本项目采用 **非商业许可协议（Source-Available Non-Commercial License）**：

- **允许**：所有人均可免费下载、安装和运行本软件，用于个人日常使用、学习或非商业研究。
- **禁止商用**：未经原作者书面授权，严禁用于任何商业目的（包括出售、付费服务、商业运营等）。
- **禁止未经授权的二次发表**：严禁擅自复制代码、改名或打包并重新公开发表到其他平台。

详细条款请参阅 [LICENSE](LICENSE)。商业合作或授权请联系：czongxiao@gmail.com。
