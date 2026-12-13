# Monid 选题数据源

将 [monid.js](./monid.js) 安装到「设置 → 数据源插件」，在「订阅 → 管理」中添加类型为 Monid 的数据源。每个订阅只跟踪一个关键词、账号或社区。URL 留空，分组选 AI。插件试运行使用默认配置，未填写 Key 时会直接停止。

在 [Monid 控制台](https://app.monid.ai/) 创建单独的限额 Key。只把 Key 填入订阅的 Monid API Key 字段，不需要 Bearer 前缀。Grabby 现有插件字段是普通文本，本地数据源配置及备份可能包含明文 Key。不要共享配置、数据库或截图。

| 采集方式 | 输入示例 | 费用设置 |
| --- | --- | --- |
| YouTube 关键词、TikTok 关键词、Reddit 关键词 | AI tools | 固定 maxCost 为 0 |
| YouTube 频道视频 | @TheoreticallyMedia | 固定 maxCost 为 0 |
| Reddit 社区 | r/aivideo | 固定 maxCost 为 0 |
| X 账号原创帖 | @Lonely__MH | 默认关闭 |
| 小红书关键词、抖音关键词 | AI 视频教程 | 默认关闭 |

建议先用 YouTube 关键词、10 条、每小时一次。保存后手动抓取，核对内容库中的链接和发布时间。工作台选择相同分组，确认关注词包含需要的英文词，刷新榜单。对标账号需使用实际入库的作者名。没有发布时间时 Grabby 使用采集时间。原始数据没有的指标留空。相同链接会再次交给 Grabby 入库，以便支持增速的版本更新计数。

每轮使用固定预设调用 [inspect](https://monid.ai/docs/api-reference/inspect/get-full-endpoint-details)，核对接口后最多提交一次 [run](https://monid.ai/docs/api-reference/runs/start-an-endpoint-run)。若返回异步任务，下一次抓取会查询原任务。没有额外下载、递归抓取评论或字幕。只请求 api.monid.ai。网络中断后应先在 Monid 核对运行记录。

付费模式需要在高级选项中填写正数美元预估上限，定时运行会重复产生费用。此上限针对单次预估，计量结算可能超出预估，请在 Monid 设置工作区预算。最多入库条数不能限制按页计费。免费预设没有付费回退。接口、价格和可用性以账号实际返回为准。
