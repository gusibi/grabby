// Grabby / Monid. One source = one search, account or community.
// No browser, third-party proxy, key persistence in plugin KV or automatic paid fallback.
export const manifest = {
  type: "monid",
  name: "Monid",
  version: "1.0.0",
  author: "Grabby",
  description: "从 YouTube、TikTok、Reddit、X、小红书和抖音收集选题。默认只允许免费运行。",
  requires_browser: false,
  url_required: false,
  default_category: "discussion",
  permissions: ["domain:api.monid.ai"],
  config_schema: [
    {
      key: "api_key",
      label: "Monid API Key",
      type: "string",
      required: false,
      help_text: "留空自动复用「设置 → 数据源插件」中的共享 Key；仅在需单独覆盖时填写。",
    },
    {
      key: "mode",
      label: "采集方式",
      type: "select",
      default: "youtube",
      options: [
        { value: "youtube", label: "YouTube · 关键词" },
        { value: "channel", label: "YouTube · 频道视频" },
        { value: "tiktok", label: "TikTok · 关键词" },
        { value: "reddit", label: "Reddit · 关键词" },
        { value: "community", label: "Reddit · 社区" },
        { value: "x", label: "X · 账号原创帖（付费）" },
        { value: "rednote", label: "小红书 · 关键词（付费）" },
        { value: "douyin", label: "抖音 · 关键词（付费）" },
      ],
    },
    {
      key: "query",
      label: "关键词 / 频道 / 账号 / 社区",
      type: "string",
      required: true,
      default: "AI tools",
      help_text: "每个订阅填一项，例如 AI tools、@频道名、r/aivideo。另建订阅可同时关注多个平台。",
    },
    {
      key: "sort",
      label: "排序方式",
      type: "select",
      default: "hot",
      options: [
        { value: "hot", label: "社区热榜（Reddit 社区）" },
        { value: "new", label: "最新发布（Reddit 社区）" },
        { value: "top", label: "最高分（Reddit 社区，配合时间范围）" },
        { value: "relevance", label: "相关度（TikTok）" },
        { value: "most-liked", label: "点赞最多（TikTok）" },
        { value: "date-posted", label: "最新发布（TikTok）" },
      ],
      help_text: "Reddit 社区可用 hot/new/top；TikTok 可用 relevance/most-liked/date-posted。其他模式忽略。",
    },
    {
      key: "posted_within",
      label: "时间范围",
      type: "select",
      default: "this-week",
      options: [
        { value: "", label: "不限" },
        { value: "yesterday", label: "过去 24 小时" },
        { value: "this-week", label: "过去 7 天" },
        { value: "this-month", label: "过去 30 天" },
      ],
      help_text: "对 Reddit 关键词搜索、Reddit 社区 top 和 TikTok 生效；YouTube 免费搜索不支持时间过滤。",
    },
    {
      key: "limit",
      label: "最多入库条数",
      type: "int",
      default: 10,
      help_text: "YouTube 1–10，Reddit 关键词 1–10，Reddit 社区 1–25，TikTok 1–20。部分平台按整页计费。",
    },
    {
      key: "max_cost",
      label: "付费模式单次预估上限（美元）",
      type: "string",
      default: "0",
      advanced: true,
      help_text:
        "0 禁用付费。填正数会允许每次定时抓取产生费用。实际计量费用可能超出预估，请在 Monid 设置预算。",
    },
  ],
};

function text(value, fallback) {
  if (value === undefined || value === null) return fallback;
  return String(value).trim();
}

function plan(mode, q, n, cap, cfg) {
  const config = cfg || {};
  const window = text(config.posted_within, "this-week");
  const wantedSort = text(config.sort, "");
  const max = {
    youtube: 10,
    channel: 10,
    reddit: 10,
    community: 25,
    tiktok: 20,
    x: 20,
    rednote: 20,
    douyin: 20,
  }[mode];
  if (max && n > max) throw Error("该采集方式最多入库 " + max + " 条。");
  if (window && ["yesterday", "this-week", "this-month"].indexOf(window) < 0)
    throw Error("时间范围无效，请重新选择。");
  const job = { provider: "sft", maxCost: 0, input: { body: { query: q, limit: n } } };
  switch (mode) {
    case "youtube":
      job.endpoint = "/free/youtube/search";
      break;
    case "channel":
      job.endpoint = "/free/youtube/channel-videos";
      job.input.body = { channel: q, limit: n };
      break;
    case "tiktok": {
      job.endpoint = "/free/tiktok/search";
      const sort = wantedSort || "date-posted";
      if (["relevance", "most-liked", "date-posted"].indexOf(sort) < 0)
        throw Error("TikTok 排序方式无效，请重新选择。");
      job.input.body.sortBy = sort;
      if (window) job.input.body.postedWithin = window;
      break;
    }
    case "reddit":
      job.endpoint = "/free/reddit/search";
      if (window) job.input.body.postedWithin = window;
      break;
    case "community": {
      job.endpoint = "/free/reddit/subreddit-posts";
      const sub = q.replace(/^\/?r\//i, "");
      if (!/^[a-z0-9_]+$/i.test(sub)) throw Error("请填写社区名称，例如 r/aivideo");
      const sort = wantedSort || "hot";
      if (["hot", "new", "top"].indexOf(sort) < 0)
        throw Error("Reddit 社区排序方式无效，请重新选择。");
      job.input.body = { subreddit: sub, sort: sort, limit: n };
      if (sort === "top" && window) job.input.body.postedWithin = window;
      break;
    }
    case "x":
      if (!/^@?[a-z0-9_]{1,15}$/i.test(q)) throw Error("请填写单个 X 账号");
      job.provider = "twitterdata.io";
      job.endpoint = "/users/tweets";
      job.input = { queryParams: { username: q.replace(/^@/, ""), filter: "original", limit: n } };
      break;
    case "rednote":
      job.provider = "anyapi";
      job.endpoint = "/rednote.search";
      job.input.body = { query: q, sort: "general", max_cost_usd: cap };
      break;
    case "douyin":
      job.provider = "tikhub";
      job.endpoint = "/api/v1/douyin/search/fetch_general_search_v2";
      job.input.body = {
        keyword: q,
        sort_type: "1",
        content_type: "1",
        publish_time: "0",
        filter_duration: "0",
        cursor: 0,
        search_id: "",
        backtrace: "",
      };
      break;
    default:
      throw Error("未知采集方式");
  }
  if (job.provider !== "sft") {
    if (!(cap > 0)) throw Error("付费采集已关闭。如需使用，请在高级设置填写单次预估上限。");
    job.maxCost = cap;
  }
  return job;
}

function request(key, path, body) {
  const url = "https://api.monid.ai/v1/" + path;
  const options = { headers: { Authorization: "Bearer " + key, "Content-Type": "application/json" } };
  let res;
  try {
    if (body) {
      options.body = JSON.stringify(body);
      res = grabby.http.post(url, options);
    } else res = grabby.http.get(url, options);
  } catch (_) {
    throw Error("Monid 网络请求未完成，请先检查运行记录，避免重复计费。");
  }
  if (res.status === 401 || res.status === 403) throw Error("Monid 授权失败，请检查 API Key 和权限。");
  if (res.status === 429) throw Error("Monid 调用频率或额度已达限制，请稍后刷新。");
  if (res.status === 402) throw Error("Monid 余额不足或预算受限。");
  let result;
  try {
    result = JSON.parse(res.body);
  } catch (_) {
    throw Error("Monid 响应不是完整 JSON，HTTP " + res.status);
  }
  if (!res.ok) {
    if (
      result &&
      (result.errorCode === "MAX_COST_EXCEEDED" || (result.error || {}).code === "MAX_COST_EXCEEDED")
    )
      throw Error("Monid 报价超过预估上限，未运行。");
    throw Error("Monid HTTP " + res.status + "，请核对接口、参数和预算。");
  }
  if (!result || typeof result !== "object") throw Error("Monid 响应格式异常。");
  return result;
}

function rows(obj, depth) {
  if (Array.isArray(obj)) return obj;
  if (!obj || typeof obj !== "object" || depth > 5) return null;
  const names = [
    "business_data",
    "items",
    "videos",
    "posts",
    "tweets",
    "notes",
    "results",
    "children",
    "list",
    "data",
    "result",
    "output",
    "response",
  ];
  for (const k of names) {
    const found = rows(obj[k], depth + 1);
    if (found) return found;
  }
  const keys = Object.keys(obj);
  if (keys.length === 1) return rows(obj[keys[0]], depth + 1);
  return null;
}

function pick() {
  for (let i = 0; i < arguments.length; i++) {
    const v = arguments[i];
    if (typeof v === "number" || (typeof v === "string" && v.trim())) return v;
  }
}
function normalize(row, mode, q) {
  if (!row || typeof row !== "object") return null;
  const platform = {
    youtube: "youtube",
    channel: "youtube",
    tiktok: "tiktok",
    reddit: "reddit",
    community: "reddit",
    x: "twitter",
    rednote: "xiaohongshu",
    douyin: "douyin",
  }[mode];
  const v = mode === "douyin" ? (row.data || row).aweme_info : row.kind === "t3" ? row.data : row;
  if (!v) return null;
  const stats = v.stats || v.statistics || {};
  const a = v.author || {},
    c = v.channel || {};
  const author = String(
    pick(
      a.handle,
      a.username,
      a.uniqueId,
      c.handle,
      v.authorNickname,
      v.author_name,
      a.nickname,
      a.displayName,
      c.name,
      v.author,
      v.channel,
      mode === "x" || mode === "channel" ? q : "",
    ) || "",
  ).replace(/^@/, "");
  let url = String(pick(v.url, v.webVideoUrl, v.link) || "").trim();
  if (platform === "reddit" && /^\/r\//i.test(v.permalink || v.url || ""))
    url = "https://www.reddit.com" + (v.permalink || v.url);
  if (mode === "douyin" && v.aweme_id) url = "https://www.douyin.com/video/" + v.aweme_id;
  if (!url && mode === "rednote" && (v.noteId || v.id))
    url = "https://www.xiaohongshu.com/explore/" + (v.noteId || v.id);
  if (!url && platform === "youtube" && (v.videoId || v.id))
    url = "https://www.youtube.com/watch?v=" + (v.videoId || v.id);
  if (!/^https?:\/\/[^\s/?#@]+(?:[/?#][^\s]*)?$/i.test(url)) return null;
  const body = String(pick(v.text, v.description, v.selftext, v.desc, v.title) || "").trim();
  const title = String(pick(v.title, body) || "")
    .replace(/\s+/g, " ")
    .trim()
    .slice(0, 160);
  if (!title) return null;
  // Community moderation accounts and tombstoned posts carry no topic signal.
  if ((mode === "reddit" || mode === "community") && /^(automoderator|automoderator_bot)$/i.test(author))
    return null;
  if (/^\[(removed|deleted)\]$/i.test(title)) return null;
  const metadata = {
    platform: platform,
    author: author,
    view_count: pick(v.views, v.viewCount, v.view_count, stats.views, stats.play_count),
    like_count: pick(v.likes, v.likeCount, v.like_count, stats.likes, stats.digg_count),
    collected_count: pick(
      v.collectCount,
      v.collect_count,
      v.saves,
      stats.bookmarks,
      stats.collect_count,
    ),
    comment_count: pick(
      v.comments,
      v.commentCount,
      v.comment_count,
      v.num_comments,
      stats.replies,
      stats.comment_count,
    ),
  };
  if (platform === "reddit") metadata.score = pick(v.score, v.likes, v.ups);
  for (const k of Object.keys(metadata)) if (metadata[k] === undefined) delete metadata[k];
  let published = pick(
    v.postedAt,
    v.publishedAt,
    v.createdAt,
    v.created_at,
    v.created_utc,
    v.create_time,
    v.published_at,
  );
  if (typeof published === "string" && /^\d{10,13}$/.test(published)) published = Number(published);
  return {
    title: title,
    url: url,
    summary: body.slice(0, 350),
    content: body.slice(0, 16000),
    published_at: published,
    origin_source: "Monid · " + platform + " · " + (author || q),
    category: ["youtube", "douyin", "tiktok"].indexOf(platform) >= 0 ? "video" : "discussion",
    metadata: metadata,
  };
}

export function fetch(ctx) {
  const cfg = ctx.config || {},
    key = String(cfg.api_key || "").trim(),
    q = String(cfg.query || "").trim();
  const mode = String(cfg.mode || "youtube"),
    n = Number(cfg.limit == null ? 10 : cfg.limit);
  if (!key || /\s/.test(key)) throw Error("请在订阅配置填写有效的 Monid API Key。");
  if (q.indexOf(key) >= 0 && key.length >= 10) throw Error("请勿在查询字段填写 API Key。");
  if (!q || q.length > 200) throw Error("请填写一项查询内容，最多 200 字符。");
  if (!Number.isInteger(n) || n < 1 || n > 25) throw Error("入库条数应为 1–25。");
  const budget = String(cfg.max_cost || "0").trim();
  if (!/^\d+(\.\d{1,6})?$/.test(budget) || !isFinite(Number(budget)))
    throw Error("请填写美元金额，最多六位小数。");
  const job = plan(mode, q, n, Number(budget), cfg);
  const signature = JSON.stringify(job);
  const pending = JSON.parse(grabby.store.get("pending") || "null");
  let run;
  if (pending && pending.job === signature && /^[\w-]+$/.test(pending.id)) {
    run = request(key, "runs/" + pending.id);
  } else {
    const info = request(key, "inspect", { provider: job.provider, endpoint: job.endpoint });
    if (info.provider !== job.provider || info.endpoint !== job.endpoint)
      throw Error("Monid 接口核对失败，请检查该预设是否仍可用。");
    run = request(key, "run", job);
  }
  if (["READY", "RUNNING", "STOPPING"].indexOf(run.status) >= 0) {
    if (!/^[\w-]+$/.test(run.runId || "")) throw Error("Monid 未返回有效的异步任务编号。");
    grabby.store.set("pending", JSON.stringify({ id: run.runId, job: signature }));
    return {
      items: [],
      health: { pending: true, state: "warning", message: "Monid 正在采集，下次刷新会读取同一任务，不重复提交。" },
    };
  }
  if (pending) grabby.store.set("pending", "");
  if (run.status === "BLOCKED") throw Error("Monid 已阻止本次运行，请检查预算、余额和调用限制。");
  if (run.status !== "COMPLETED") throw Error("Monid 任务未成功，请在控制台查看运行记录。");
  const pr = run.providerResponse || {};
  if (pr.httpStatus && (pr.httpStatus < 200 || pr.httpStatus >= 300))
    throw Error("上游数据接口返回 HTTP " + Number(pr.httpStatus));
  let output = pr.data != null ? pr.data : run.output;
  if (typeof output === "string") {
    try {
      output = JSON.parse(output);
    } catch (_) {
      throw Error("Monid 返回了非 JSON 数据，请缩小查询范围。");
    }
  }
  const list = rows(output, 0);
  if (!list) throw Error("未识别 Monid 的结果列表，请核对接口返回结构。");
  const seen = {},
    items = [];
  for (const row of list) {
    const item = normalize(row, mode, q);
    if (!item || seen[item.url]) continue;
    if (key.length >= 10 && JSON.stringify(item).indexOf(key) >= 0)
      throw Error("返回值包含敏感字段，已阻止入库。");
    seen[item.url] = true;
    items.push(item);
    if (items.length >= n) break;
  }
  if (list.length && !items.length) throw Error("结果缺少可用的标题或原文链接。");
  return { items: items };
}
