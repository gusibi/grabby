# 常见问题排查

## Chrome 扩展连不上 App

1. 确认 Chrome 正在运行，扩展已在 `chrome://extensions` 启用；扩展会自动连接 `ws://localhost:<端口>/ws_browser`。
2. 在「设置 → 关于」或 onboarding 的连接步骤里查看 App 实际使用的端口。端口被占用时 App 会自动顺延，扩展设置里也要填同一个端口。
3. 点「重新检测」或重开一次扩展的弹窗，让它重新握手。
4. 如果公司网络或安全软件拦截 localhost 连接，把 `127.0.0.1` 加入白名单。
5. 仍然不行时导出诊断包（设置 → 关于），里面的 health 与日志末尾能看出握手是否到达。

## 抓取结果为空白

- 在「订阅源」页确认源是启用状态，并点一次手动刷新。
- 需要登录的站点依赖你浏览器里的登录态；先在 Chrome 里正常打开该站点。
- 在订阅源详情里打开抓取日志，查看每次抓取的条目数与错误信息。
- X / Reddit / 小红书等平台抓取需要对应平台的登录状态，并可能受频率限制。

## AI 分析、日报或翻译失败

- 「设置 → AI 模型」里点「测试连接」，先确认 API Key、Base URL 和模型名都对得上。
- 兼容接口（DeepSeek、Ollama、OpenRouter 等）要填完整的 Base URL，例如 `https://api.deepseek.com/v1`。
- 确认账户余额与并发限制；429 或额度错误会显示在 AI 分析页的错误提示里。
- 本地模型请确认服务已启动，且 `localhost` 地址在 App 里可达。
- 如果提示需要同意，到「设置 → 关于 → 隐私与数据」打开「允许将内容发送给 AI 服务商」。

## 更新失败

- macOS / Windows：App 会下载更新包并与 `checksums.txt` 比对后自动替换、重启。失败时重试一次，或到 Releases 页手动下载。
- Linux 的 `.deb` 版本不能自我替换，App 会提示手动更新：下载新的 `.deb` 后执行 `sudo dpkg -i grabby_*.deb`。

## 数据在哪里，怎么备份或清空

- 路径见「设置 → 关于 → 数据与文件」。
- 完整备份用「导出全部数据」（zip，API Key 已清空），恢复步骤写在压缩包的 `README.txt` 里。
- 清空内容用「删除全部内容」，订阅源和 AI 配置会保留。
- 只想迁移 AI 配置与订阅源时，用「导出配置备份 / 导入配置备份」（JSON，包含明文 Key，注意保管）。

## 日志与诊断

- 日志：macOS 为 `~/Library/Logs/Grabby/desktop.log`，其他系统在用户配置目录下的 `Grabby/logs/`；「设置 → 关于」里可以直接打开日志目录。
- 诊断包：「设置 → 关于 → 导出诊断包」，包含版本、平台、服务状态、脱敏配置与日志末尾，不含正文或密钥。

## 提交反馈

到 [GitHub Issues](https://github.com/gusibi/grabby/issues/new?template=feedback.yml) 按模板填写，附上诊断包和复现步骤。
