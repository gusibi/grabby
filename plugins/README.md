# Grabby Official & Demo JS Plugins

此目录存放可直接安装到 Grabby 的单文件 JavaScript 数据源插件（基于内置 `goja` 沙箱运行，零外部依赖）。

## 已包含插件

| 插件文件 | 类型 (`type`) | 功能说明 | 所需权限 |
| :--- | :--- | :--- | :--- |
| [`monid.js`](./monid.js) | `monid` | 搜索 AI 工具、跟踪频道和社区、采集互动指标（[配置说明](./monid.md)） | `domain:api.monid.ai` |
| [`github_issues.js`](./github_issues.js) | `github_issues` | 监控一个或多个 GitHub 仓库的 Issue 更新（支持按状态、标签过滤与可选 GitHub Token） | `domain:api.github.com` |

## 安装方式

1. 打开 Grabby 桌面端 **设置 → 数据源插件**；
2. 任选以下两种方式之一：
   - 点击 **「新建 JS 插件」**，将 `.js` 文件内容粘贴进去并点击 **「安装并启用」**；
   - 或直接将 `.js` 文件复制到设置页显示的 **插件目录**，然后点击 **「重新扫描目录」**。
3. 启用后可点击 **「试运行」** 预览无需密钥的插件。Monid 请在添加数据源时填写 Key，空配置试运行会提示缺少 Key。
4. 前往 **RSS 源 → 添加数据源**，在「类型」下拉框中即可直接选择该插件并按动态表单配置。

## 编写你自己的插件

完整的 Host SDK 参考（`grabby.browser`、`grabby.http`、`grabby.parse`、`grabby.store`、`grabby.ai`、`grabby.asr`、`grabby.tts`）请参阅官网文档页 [`site/src/pages/plugins.astro`](../site/src/pages/plugins.astro)。
