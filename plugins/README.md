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

### 写入行为：新增、更新与删除

插件 `fetch(ctx)` 返回的每条 item 默认按 URL **upsert**：URL 不存在时新增，已存在时更新。适合抓取点赞、收藏、评论等会变化的数据，也适合先写入部分数据、后续再补全的场景。

```js
return {
  items: [
    // 默认 action="upsert"：新增或更新；非空字段覆盖旧值，metadata 按键合并
    {
      url: "https://example.com/stock/600519",
      title: "贵州茅台",
      content: "收盘：1508",
      metadata: { price: "1508", likes: 20, collected_count: 5 },
      action: "upsert"
    },
    // 只更新已存在条目（支持只传 url + metadata），不存在则跳过
    { url: "https://example.com/stock/600519", action: "update", metadata: { likes: 25 } },
    // 删除当前数据源中该 URL 的条目（跨数据源不会误删）
    { url: "https://example.com/stock/old", action: "delete" }
  ]
};
```

更新规则：

- 非空的 `title`、`summary`、`content`、`category`、`origin_source`、`published_at` 会覆盖旧值；空字段保持原值。
- `metadata` 按键合并：新值覆盖旧值，`null` 删除该键，空字符串忽略；因此可以只提交变化的计数字段。
- 不修改已读、收藏、标签等用户状态；节目内容变化后会重新进入 AI 分析流程。
- 未提供 `published_at` 时不会用采集时间伪造发布时间。
- 计数型 metadata（如 `liked_count`、`collected_count`、`comment_count`、`score` 等）更新后会记录观测样本，供工作台计算增速。
