# Grabby News

Grabby News 是 Grabby 的每日日报与播客 Web 站点，基于 **Astro 5 + Cloudflare Pages + Cloudflare R2** 构建。

- 展示 Grabby 每日生成的结构化 AI 日报（支持往期归档与 Markdown 原文）
- 内置播客播放器，支持倍速、快进/快退、逐字稿展开与 MP3 下载
- 提供标准 Podcast RSS 2.0 + iTunes 订阅接口（`/podcast.xml`），可直接添加到 Apple Podcasts、小宇宙、Overcast、Pocket Casts 等播客客户端
- 直接从 Cloudflare R2 读取 `index.json`、`reports/*.json` 与 `podcast.xml`，每天发布新内容时**无需重新构建站点**即可实时更新

---

## 在 Cloudflare Pages 上部署（Git 自动部署）

### 1. 准备 R2 存储桶

1. 登录 [Cloudflare 控制台](https://dash.cloudflare.com)，进入 **R2 Object Storage**。
2. 创建存储桶，名称填写 `grabby`（与 `wrangler.jsonc` 中的 `bucket_name` 一致）。
3. 进入 `grabby` 存储桶的 **Settings**：
   - 在 **Custom Domains** 绑定一个公开域名（推荐，例如 `https://assets.yourdomain.com`），或启用 **Public Development URL**（`https://pub-xxx.r2.dev`）。
   - 该公开域名用于在 Grabby 桌面端生成播客 MP3 的可访问链接（供播客客户端下载音频）。

### 2. 在 Cloudflare Pages 创建项目

1. 在 Cloudflare 控制台左侧菜单点击 **Workers & Pages** → **Create（创建）** → 切换到 **Pages** 标签 → **Import an existing Git repository（连接 Git）**。
2. 选择包含本项目的 GitHub 仓库。
3. 在 **Set up builds and deployments（构建配置）** 中按如下填写：

| 配置项 | 填写值 |
| --- | --- |
| **Project name（项目名）** | `grabby-news`（可自定义） |
| **Production branch（生产分支）** | `main` |
| **Framework preset（框架预设）** | `Astro` |
| **Build command（构建命令）** | `npm run build` |
| **Build output directory（构建输出目录）** | `dist` |
| **Root directory（根目录，在 Build configurations 展开）** | `cloudflare-grabby-news` |

4. 在 **Environment variables（环境变量）** 中建议添加：
   - `NODE_VERSION` = `20`
   - （可选）`R2_PUBLIC_URL` = 你的 R2 公开访问域名（若已配置下方 R2 Binding，则可留空）
   - （可选）`R2_PREFIX` = 若在 Grabby 设置中填写了 R2 路径前缀，则填相同值
5. 点击 **Save and Deploy（保存并部署）**。

### 3. 绑定 R2 存储桶与开启 `nodejs_compat`（关键）

首次部署完成后，进入该 Pages 项目的 **Settings（设置）**：

1. **绑定 R2 存储桶**：
   - 进入 **Settings → Bindings（或 Functions → R2 bucket bindings）**，点击 **Add binding**。
   - Type 选择 **R2 bucket**。
   - **Variable name（变量名）** 填写：`DIGEST_BUCKET`
   - **R2 bucket** 选择：`grabby`
   - 保存（Production 和 Preview 环境建议都绑定）。
2. **开启兼容标志**：
   - 进入 **Settings → Runtime → Compatibility flags**。
   - 为 Production（和 Preview）添加 `nodejs_compat` 和 `disable_nodejs_process_v2`（项目内的 `wrangler.jsonc` 也已默认配置），保存。
3. 回到 **Deployments（部署）** 页面，对最新一次部署点击 **Retry deployment**，使绑定与兼容标志生效。

### 4. 绑定自定义域名（可选）

1. 在 Pages 项目的 **Custom domains（自定义域）** 点击 **Set up a custom domain**。
2. 输入你的域名（例如 `news.yourdomain.com`），按提示完成 DNS 配置。

---

## 连接 Grabby 桌面端自动发布

1. 打开 Grabby 桌面端 → **设置 → 阅读与语音 → 文字转语音与每日播客 (TTS)**：
   - 开启「日报生成后自动合成播客音频」。
   - 选择 **自动（优先小米 MiMo → Edge）**：填入小米 `MIMO_API_KEY` 优先走免费的小米 MiMo-V2.5-TTS，留空则默认走免密钥的 Edge TTS。
2. 打开 **设置 → 提示词与日报 → Cloudflare R2 与播客发布**：
   - 开启「生成后自动发布日报与播客到 Cloudflare R2」。
   - 填写 `R2 Account ID`、`R2 Bucket`（`grabby`）、`Access Key ID`、`Secret Access Key`、`R2 公开访问域名` 以及上面部署好的 **播客站点域名**（例如 `https://news.yourdomain.com` 或 `https://grabby-news.pages.dev`）。
   - 点击 **保存 R2 配置** 和 **测试 R2 连接**。
3. 在 **AI 日报** 页面点击 **生成播客** 和 **发布到 R2**，刷新 Grabby News 网站即可看到最新内容。

---

## 订阅播客

将以下地址复制到任意支持 RSS 协议的播客客户端（Apple Podcasts、Overcast、Pocket Casts、小宇宙等）：

```text
https://<你的站点域名>/podcast.xml
```

---

## 本地开发与 CLI 部署

```bash
cd cloudflare-grabby-news
npm install
npm run dev      # 本地预览（未配置 R2 时自动展示示例数据）
npm run build    # 构建生产产物
npm run deploy   # 通过 Wrangler CLI 直接部署到 Cloudflare Pages
```
