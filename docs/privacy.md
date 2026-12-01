# 隐私说明

Grabby 是一个本地优先的桌面应用：它没有自己的云端账号，也没有自己的服务器。这份文档说明数据实际去了哪里。

## 数据存放在哪

所有抓取内容、订阅源、AI 分析、日报、抓取日志和设置都保存在本机的数据目录里：

- macOS：`~/Library/Application Support/Grabby/`
- Windows：`%APPDATA%\Grabby\`
- Linux：`~/.config/Grabby/`

从源码或仓库内的 `dist/` 构建运行时，App 会优先复用旁边的 `go-server/` 目录，具体路径以「设置 → 关于 → 数据与文件」为准。

具体路径可以在「设置 → 关于 → 数据与文件」里看到。目录里主要是 `grabby.db`（SQLite）和 `desktop-settings.json`。设置文件与日志只允许当前用户读取。

## 哪些情况会联网

| 场景 | 目标 | 发送内容 |
| --- | --- | --- |
| 抓取订阅源 / 打开网页 | 你订阅的网站，经由你自己的 Chrome | 正常浏览器请求，带你的登录态 |
| AI 分析、日报、翻译、阅读对话 | 你在设置里填写的模型服务商（OpenAI、Anthropic、DeepSeek、本地模型等） | 需要处理的标题、正文或对话上下文 |
| 音视频转写（云端模式） | 你配置的 Whisper 兼容接口 | 音频或视频文件 |
| 检查更新 | GitHub Releases | 当前版本号，用于比对最新版本 |
| 打开 Chrome 应用商店 / 反馈页 | 你点击时才打开对应网页 | 无自动发送 |

Grabby 不包含遥测、崩溃上报或使用统计。除上表所列之外，App 不会把数据发送到任何地方。

## AI 同意

首次启用 AI 时，App 会明确询问是否允许把内容发送给你配置的模型服务商；这个选择会记录在 `desktop-settings.json` 里，可以随时在「设置 → 关于 → 隐私与数据」里关闭。关闭后 AI 分析、日报、翻译与对话暂停，本地抓取和阅读不受影响。

选择本地模型（如 Ollama）时，内容不会离开这台电脑。

## 导出与删除

- 「设置 → 关于 → 导出全部数据」生成一个 zip，包含数据库快照与可读的配置。导出前会清空 `ai_connections` 与 settings 里的 API Key，因此分享备份不会泄露密钥。
- 「设置 → 关于 → 删除全部内容」清空内容库、AI 分析、日报与抓取日志，保留订阅源和 AI 配置，删除后无法撤销。
- 「设置 → 关于 → 导出诊断包」只包含版本、平台、服务状态、脱敏配置和日志末尾，不包含内容正文或密钥，适合直接附在反馈里。

## 日志

桌面版把日志写到系统日志目录（macOS 为 `~/Library/Logs/Grabby/desktop.log`）。日志用于排查连接和抓取问题，可以在「设置 → 关于」里打开日志目录并自行删除。

## Chrome 扩展

扩展只在 Grabby 本机服务连接时工作，采集到的页面内容通过 `ws://localhost:<端口>/ws_browser` 传给 App。扩展的隐私说明见 `chrome-extension/PRIVACY_POLICY-zh.md`。

## 联系

隐私相关问题请到 [GitHub Issues](https://github.com/gusibi/grabby/issues) 反馈。
