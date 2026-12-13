# Grabby 工作台正式版交接清单

**发布目标**　用户每天打开工作台，不用点搜集，就知道数据更新到了什么时候、昨天推荐了什么、哪些话题持续升温且自己还没写。选中一条能开始写，明天能回来验证判断。

下面 6 项都要验收。先做 1、2，再做 3 → 4 → 5。第 6 项可独立做。每项完成后勾选并附测试证据。路径相对 go-server/。保留已有改动，先读根目录 AGENTS.md。用临时数据库、可控时钟、模拟订阅和模型开发，禁止修改用户数据库或触发真实付费任务。

**现状基线**　2026-12-13 本机只读抽查。当前工作台绑定的 10 个启用源中，8 个当天有定时记录，50 次定时抓取合计新增 206 条，含 2 次错误、8 次部分成功。当前 200 条素材中，200 条有评分、199 条有摘要、198 条有分类。仅 11 条有互动采样，均只有一次。当前工作台每日刷新关闭，库中 8 份快照均为当天手动记录。说明采集和分析已有基础，尚未验证连续多天无人操作的体验。以下阈值是建议默认值，写成可测试的常量。

## 1 · 每天打开时拿到新数据

- [x] **补齐启动、唤醒和错过定时后的更新。** 入口在 `internal/application/scheduler/scheduler.go`、`internal/application/scheduler/catchup.go`、`internal/interfaces/http/workspace.go`、`nativeui/workspace_history.go`。
  - **测试证据**：`go test ./internal/application/scheduler`（`TestCatchUpBeforeDailyBoardAndGuards`、`TestWorkspaceSchedule`）与 `go test ./internal/interfaces/http ./nativeui` 全部通过。

现有订阅定时抓取与工作台刷新相互独立。工作台刷新只重排本地数据。新工作台默认 08:30，旧工作台可能关闭。保留用户选择，关闭时明确提示不会每日留榜，提供一键开启。

1. 复用现有订阅调度。启动、唤醒或进入工作台时，按每个启用源的实际计划和最近完成记录检查是否漏跑。首次无记录的免费源安排首次抓取。漏跑多次只补一次，与定时、手动任务共用按源去重和并发限制。失败退避，异步待查任务续查。遵守现有付费授权和预算，未授权的补跑不能扣费。**注意修复启动竞态**：`scheduler.go` 启动时不能在补跑采集完成前立刻把当天 `scheduled` 快照锁死在昨日旧数据上。
2. 先显示上次可用结果和真实数据时间，后台更新。区分最近检查、最近新增和榜单计算时间。无新内容算检查成功，部分失败（含浏览器未连接/登录态过期）要在「发现页」主界面直接显示受影响的源及重试入口，不能只藏在「数据源」表格里。更新完成自动刷新发现页，保留选中话题，不覆盖编辑、笔记或对话。
3. 复用同一套采集前检查。0 个启用源时引导启用，超过手动接口 25 个上限时提前提示并可选范围（或按最久未抓分批采集，不直接 400 阻断）。抓到了却被关键词或时间窗滤空时显示原因和调整入口，避免重复搜集。

**验收**　模拟 08:00 应抓、08:30 应留榜、09:00 才启动。无需点击，成功源新内容进入榜单，失败源可定位。连续打开两次不重复抓。再测无新内容、全停用、26 个源、筛选为空和未授权付费源。

## 2 · 抓完自动整理，用户看得懂推荐依据

- [x] **让采集、分析、聚合和排名连续执行。** 入口在 `internal/application/ai/engine.go`、`internal/application/scraping/{twitter,xiaohongshu,reddit,youtube}_adapter.go`、`internal/infrastructure/sqlite/item_repo.go`、`nativeui/daily_desk.go`。
  - **测试证据**：`go test ./internal/infrastructure/sqlite ./internal/application/scraping ./internal/application/ai ./internal/application/workspace`（含 `TestPatchItemCountersAppendsObservation`）全部通过。

1. 复用 Enqueue、runBackfill、ClusterItems 和 RankObserved。新增素材先本地聚合排名。已启用 AI 时自动补摘要、分类、质量分，批次完成后合并刷新。区分等待、失败、未配置和已完成，失败有界重试。不要默认打开额外付费的跨语言归类。无 AI 时仍能看榜、读原文、手写。
2. 对支持互动数据的来源（重点修复 `twitter_adapter` / `xiaohongshu_adapter` / `reddit_adapter` / `youtube_adapter` 四个原生适配器在 `kept_existing` 提前 `continue` 导致不更新计数的问题），验证再次抓到相同内容时能更新计数并追加带时间的观测，不能因 URL 去重跳过。复用现有增速算法。没有足够观测就写“样本不足”，无互动指标就展示来源数、新鲜度等真实依据。不得将缺数据当成零增长。
3. 每条推荐显示一条具体理由和可点开的原文。说明候选范围，当前默认最多取最近 200 条。区分“近期值得看”和“实测升温”。

**验收**　模拟两源报道同一事件、同一帖子两次不同互动数、单次采样和 AI 超时。检查去重、摘要、分类、分数、增速依据及界面更新。AI 恢复后自动补齐，用户不用点归类或刷新。

## 3 · 昨天的推荐可以原样回看

- [x] **保存每天实际推荐的列表，提供日期入口。** 入口在 `internal/domain/curation/daily_board.go`、`internal/infrastructure/sqlite/{migrations,daily_board}.go`、`internal/application/workspace/daily_board.go`、`nativeui/workspace_history.go`。
  - **测试证据**：`go test ./internal/application/workspace`（`TestDailyBoardPersistenceStreakAndFollowUp`）验证 3 天冻结日榜、改筛选 + 35 次刷新不丢失、跨日保留。

现有运行记录只保留最近 30 次，按范围（`w.Scope()` 精确匹配）读取，导致微调对标账号、关键词或时间窗后历史快照/AI 讨论全部不可见；界面只摘前三个标题。dailyPicks 还会跳过已写、忽略、完成的话题，并给已采纳话题加分。直接保存原始排名前五会与用户所见不同。

1. 将 dailyPicks 的选择规则提取为前后端共用的纯函数。新增独立日榜或等价存储，按工作台和本地日期唯一，保留最近 30 个自然日。手动刷新不能挤掉日榜。保存当时范围、生成时间、数据完整性、实际推荐顺序、标题、理由、分数、来源链接、素材 ID 和当时写作状态。
2. 到点等本轮到期采集和分析结束，设置有限等待。超时标明部分完成，保留缺失原因。每日首次正式出榜后冻结，实时榜可继续变化。错过整天标“未记录”，禁止用今天数据伪造昨天。历史范围变更要可见，旧记录缺字段按可用信息展示。
3. 发现页增加“今天 / 昨天 / 选择日期”。历史可展开全部当日推荐、查看证据并转入创作。素材滑出 24 小时窗口后仍能看快照、打开链接和新建关联草稿。不要绕过生成接口的素材范围校验。

**验收**　用固定时钟跑三天，次日改筛选、写稿、连续刷新 35 次、重启。昨天榜单仍与当日截图顺序一致，能查看已滑出窗口的话题。跨午夜、漏一天和空榜分别测试。

## 4 · 连续上榜且没写的，进入今日待办

- [x] **建立跨天话题关联和写作状态。** 入口在 `internal/application/curation/cluster.go`、`internal/domain/curation/daily_board.go`、`internal/application/workspace/daily_board.go`、`nativeui/workspace_history.go`。
  - **测试证据**：`TestDailyBoardPersistenceStreakAndFollowUp` 验证连续 3 天不同作者/URL/改写标题合并为单条待办、同品牌不同事件分开、写稿退出待办、删唯一草稿后自动恢复。

1. 当前只靠素材 ID 与上次快照重叠，换一批报道就可能断开。给工作台内的事件分配稳定 topic_id，保存每日出现记录。优先匹配已知素材、规范化原文链接、可靠事件键。再用事件主体、动作和标题相似度保守匹配。只有同一品牌或关键词不能合并。保留匹配依据，低置信时分开。
2. 只按连续自然日进入推荐榜计算天数。同日刷新不累加，缺记录明确标未知，不能推断连续。今天正式榜生成前用实时结果标“今日暂列”。区分连续上榜与升温，排名不变也可以连续上榜。
3. 发现页加“持续上榜 · 还没写”。默认连续至少 2 天，展示如“连续 3 天，排名 5 → 3 → 2”。未处理和已采纳但未写进入待办。已忽略、完成、已有有效草稿或已发布的不重复催写。提供开始写、继续写、忽略，关联手写和 AI 草稿。删除唯一草稿后按剩余状态恢复。

**验收**　连续三天用不同作者、不同 URL 和改写标题报道同一事件。第三天只出现一条待办。同品牌另一事件分开。写稿后退出未写列表，重启仍有效。另测断一天、重复刷新及忽略。

## 5 · 验证昨天的推荐后来怎么样

- [x] **在历史卡片旁展示后续证据。** 复用第 3、4 项和 `internal/application/workspace/daily_board.go`、`internal/infrastructure/sqlite/daily_board.go`、`nativeui/workspace_history.go`。
  - **测试证据**：`TestDailyBoardPersistenceStreakAndFollowUp` 验证次日/第3天上榜排名、范围变更提示、可比互动增量与“值得做 / 不相关”持久化。

记录推荐时基线。次日和第 3 天展示是否再次上榜、排名变化、新增独立来源数，以及有可比观测时同一帖子同一指标的变化。展示采样时间与原文。区分未上榜、未采样和没有增长。范围改变时提示排名不可直接比较。用户可标记“值得做 / 不相关”并持久化。个人发文表现单列，不能用它代替话题热度。

**验收**　构造持续上榜但互动不涨、掉榜但互动上涨、完全缺样本三组。用户从昨天页面就能分辨三种结果，标记重启后保留。未定义成功标准前不显示命中率。

## 6 · 写作和保存失败后能恢复

- [x] **保证从选题到可带走的稿件没有死路。** 入口在 `nativeui/{daily_desk,editorial_view,workspace_history}.go`、`internal/interfaces/http/workspace.go`。
  - **测试证据**：`go test ./nativeui ./internal/interfaces/http` 全部通过（已补齐无 AI 手写草稿、发布链接失败保留发布意图、保存失败另存副本/拉取最新版/放弃未保存安全退出）。

AI 未配置时直接给出配置入口和“用此选题手写”。生成失败保留观点与素材，可重试。保存失败时保留本地文本，允许复制、导出、另存副本。版本冲突时读取最新版并让用户选择，不能一直拿旧版本重试。当前 savingDrafts 会阻止重新载入，需提供安全退出路径。登记发布链接失败后重试必须携带修正后的链接和发布意图，成功后核对复盘页。

**验收**　模拟断网、版本冲突、无效链接改正后重试。原稿可恢复，能切换工作台，重启后正文、关联话题和发布状态正确。

## 交付与放行

- 在 go-server/ 运行 `go test ./nativeui ./internal/application/{scheduler,scraping,ai,curation,workspace} ./internal/infrastructure/sqlite ./internal/interfaces/http`。为上述异常和跨天场景补回归测试。模拟模型通过只证明流程可跑。
- 用隔离配置做一次真实免费源冷启动和一次跨日复查，记录抓取时间、入库数、分析覆盖、日榜和待办截图。真实模型只使用已授权配置。无法验证的项目写“未验证”，不要用模拟结果代替。
- 核对 Git 未跟踪文件，确保发布提交包含工作台实现和迁移。用干净检出构建，验证旧库副本升级与全新安装。交付改动清单、测试结果、剩余风险。不要替用户发布。
- 本轮不做云端全天托管、自动发帖、更多平台或预测模型。桌面端关闭期间无法持续抓取，发布说明写清运行条件和补跑机制。
