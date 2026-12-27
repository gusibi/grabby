# 配置指南

## 配置文件位置

| 组件 | 配置文件 |
|------|---------|
| 后端服务 | `go-server/.env` |
| 浏览器扩展 | 扩展选项页面（chrome-extension/options/） |

---

## 服务端配置

复制 `.env.example` 为 `.env` 后按需修改：

```bash
cd go-server && cp .env.example .env
```

### 配置项说明

| 配置项 | 默认值 | 说明 |
|--------|--------|------|
| `HOST` | `0.0.0.0` | 服务器监听地址，`0.0.0.0` 表示接受所有网络接口 |
| `PORT` | `5040` | 服务器监听端口 |
| `CONNECT_ID` | `browser-tools` | 浏览器扩展连接 ID，**两端必须一致** |
| `API_KEY` | `''` | HTTP/WebSocket 端点保护密钥。留空表示关闭校验，配置后请求需携带 `X-API-Key` header |
| `DEBUG` | `false` | 调试模式，开启后输出更多日志 |
| `WEBSOCKET_TIMEOUT` | `5.0` | WebSocket 请求默认超时（秒） |
| `API_EXTRACT_TIMEOUT` | `60.0` | HTTP API extract 端点超时（秒） |
| `FXEMBED_API_BASE` | `''` | 可选。设置后启用免费 FxEmbed（FxTwitter）API 抓取 X/Twitter，例如 `https://api.fxtwitter.com` 或自建实例地址 |

### X / Twitter 抓取优先级

Grabby 抓取 X/Twitter 时按以下顺序选择数据源：

1. **已配置 FxEmbed 时优先使用 FxEmbed**：在桌面端「设置 → 通用 → X / 推特抓取」打开开关（或设置 `FXEMBED_API_BASE` 环境变量）。支持用户主页时间线、关键词搜索和单条推文。
2. **自动回退到浏览器插件**：未配置 FxEmbed、API 额度受限（429）、请求失败或返回空结果时，自动改用已登录的浏览器扩展抓取。
3. 首页时间线（For You / Following）和点赞页需要登录态，FxEmbed 无法提供，始终使用浏览器插件。

### 配置示例

```bash
# 监听所有接口，端口 5040
HOST=0.0.0.0
PORT=5040

# 连接 ID（与浏览器扩展设置一致）
CONNECT_ID=browser-tools

# 关闭调试模式
DEBUG=false

# 提取操作可能较慢，设为 60 秒
API_EXTRACT_TIMEOUT=60.0
```

### 配置优先级（高到低）

1. 系统环境变量
2. `.env` 文件
3. 代码中的默认值

---

## 浏览器扩展配置

### 打开设置页面

右键点击 Chrome 工具栏中的 Grabby 图标 → **选项 / Options**

### 配置项

| 字段 | 示例值 | 说明 |
|------|--------|------|
| **WebSocket 服务器地址** | `ws://localhost:5040/ws_browser` | 后端 WebSocket 端点 |
| **API 密钥** | `browser-tools` | 必须与后端 `CONNECT_ID` 一致 |
| **启动时自动连接** | 勾选 | 推荐开启 |

### 认证原理

扩展连接时会将 API 密钥作为 `conn_id` 参数附加到 WebSocket URL：

```
ws://localhost:5040/ws_browser?conn_id=browser-tools
```

后端验证 `conn_id` 是否匹配 `CONNECT_ID`。不一致则拒绝连接（返回 403）。

---

## 高级配置

### 交叉编译

```bash
# macOS ARM64
cd go-server && GOOS=darwin GOARCH=arm64 go build -o go-server-darwin .

# Linux AMD64
cd go-server && GOOS=linux GOARCH=amd64 go build -o go-server-linux .

# Windows
cd go-server && GOOS=windows GOARCH=amd64 go build -o go-server.exe .
```

### 多环境配置

可以通过环境变量覆盖 `.env` 配置：

```bash
# 临时修改端口运行
PORT=9000 ./go-server
```
