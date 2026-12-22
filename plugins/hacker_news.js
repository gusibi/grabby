export const manifest = {
  type: "hacker_news",
  name: "Hacker News 热榜",
  version: "1.3.0",
  author: "Momo",
  description: "通过官方 Firebase API 抓取 Hacker News 榜单（热门 / 最新 / 最佳），并用 Grabby 浏览器加载外链原文正文。正文抓取在时间预算内分批进行，抓不到的条目只保留链接、不报错，剩余条目下一轮继续补正文。",
  requires_browser: true,
  default_category: "discussion",
  url_required: false,
  permissions: ["domain:hacker-news.firebaseio.com", "domain:*", "browser:extract"],
  config_schema: [
    { key: "feed", label: "榜单类型（top=热门 / new=最新 / best=最佳）", type: "string", default: "top", placeholder: "top" },
    { key: "limit", label: "每轮抓取条数", type: "int", default: 20, placeholder: "20" },
    { key: "min_score", label: "最低分数（0=不限）", type: "int", default: 0, placeholder: "0" },
    { key: "max_age_hours", label: "只要多少小时内发布（0=不限）", type: "int", default: 0, placeholder: "0" },
    { key: "fetch_content", label: "用浏览器抓取外链原文正文", type: "bool", default: true },
    { key: "content_limit", label: "每轮最多抓几篇原文", type: "int", default: 6, placeholder: "6" },
    { key: "time_budget_sec", label: "每轮正文抓取时间预算（秒，避免插件超时）", type: "int", default: 40, placeholder: "40" },
    { key: "content_max_chars", label: "单篇正文最多保留字数", type: "int", default: 6000, placeholder: "6000" }
  ]
};

var FEEDS = {
  top: { url: "https://hacker-news.firebaseio.com/v0/topstories.json", label: "热门" },
  new: { url: "https://hacker-news.firebaseio.com/v0/newstories.json", label: "最新" },
  best: { url: "https://hacker-news.firebaseio.com/v0/beststories.json", label: "最佳" }
};

var PENDING_KEY = "pending_content_ids";
var MAX_PENDING = 80;

function decodeHtml(s) {
  return String(s || "")
    .replace(/<p>/g, "\n\n")
    .replace(/<\/p>/g, "")
    .replace(/<br\s*\/?>/g, "\n")
    .replace(/<[^>]+>/g, "")
    .replace(/&amp;/g, "&")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&quot;/g, '"')
    .replace(/&#x27;|&#39;/g, "'")
    .replace(/&#x2F;/g, "/")
    .replace(/&nbsp;/g, " ")
    .trim();
}

function stripTags(s) {
  return decodeHtml(s).replace(/\n+/g, " ").trim();
}

function hostOf(u) {
  try {
    var m = String(u || "").match(/^https?:\/\/([^\/]+)/i);
    return m ? m[1].replace(/^www\./, "") : "";
  } catch (e) {
    return "";
  }
}

function httpGetJson(url) {
  var res = grabby.http.get(url);
  if (!res) throw new Error("无响应: " + url);
  if (!res.ok) throw new Error("HTTP " + res.status + ": " + url);
  if (!res.body) throw new Error("空响应: " + url);
  try {
    return JSON.parse(res.body);
  } catch (e) {
    throw new Error("JSON 解析失败: " + url);
  }
}

function loadPending() {
  try {
    if (!grabby.store || !grabby.store.get) return [];
    var s = grabby.store.get(PENDING_KEY);
    if (!s) return [];
    var a = JSON.parse(s);
    return Array.isArray(a) ? a : [];
  } catch (e) {
    return [];
  }
}

function savePending(arr) {
  try {
    if (!grabby.store || !grabby.store.set) return;
    grabby.store.set(PENDING_KEY, JSON.stringify(arr.slice(-MAX_PENDING)));
  } catch (e) {
    grabby.log.warn("保存待抓正文队列失败: " + e.message);
  }
}

// 去掉 frontmatter 取纯文本，用于摘要
function plainText(md) {
  var s = String(md || "");
  if (s.slice(0, 3) === "---") {
    var end = s.indexOf("\n---", 3);
    if (end >= 0) s = s.slice(end + 4);
  }
  return s.replace(/[#>*`\[\]\(\)!-]/g, " ").replace(/\s+/g, " ").trim();
}

// 通过 Grabby 浏览器真实加载外链正文；失败不抛错，返回 null
function fetchArticle(url) {
  try {
    if (!url || !/^https?:\/\//i.test(url)) return null;
    if (!grabby.browser || !grabby.browser.extract) return null;
    var ex = grabby.browser.extract(url);
    if (!ex) return null;
    var md = String(ex.markdown || ex.html || "").trim();
    if (!md) return null;
    return {
      title: ex.title || "",
      site: ex.site || hostOf(url),
      author: ex.author || "",
      published: ex.published || "",
      description: ex.description || "",
      markdown: md
    };
  } catch (e) {
    grabby.log.warn("原文抓取失败（忽略）: " + url + " | " + e.message);
    return null;
  }
}

function buildStory(item, article, contentMaxChars, failed) {
  var id = item.id;
  var url = "https://news.ycombinator.com/item?id=" + id;
  var externalUrl = item.url || "";
  var text = decodeHtml(item.text || "");
  var host = hostOf(externalUrl);
  var lines = [];
  lines.push("# " + item.title);
  lines.push("");
  lines.push("**" + (item.score || 0) + " 分** · " + (item.descendants || 0) + " 条评论 · 作者 " + (item.by || "unknown"));
  if (externalUrl) {
    lines.push("");
    lines.push("链接：" + externalUrl);
  }
  lines.push("讨论：" + url);
  if (text) {
    lines.push("");
    lines.push(text);
  }

  var meta = {
    hn_id: id,
    points: item.score || 0,
    comments: item.descendants || 0,
    author: item.by || "",
    external_url: externalUrl,
    external_host: host
  };

  if (article) {
    var md = article.markdown;
    var truncated = false;
    if (md.length > contentMaxChars) {
      md = md.slice(0, contentMaxChars) + "\n\n…（正文过长，已截断）";
      truncated = true;
    }
    lines.push("");
    lines.push("## 原文内容" + (article.site ? "（" + article.site + "）" : ""));
    lines.push("");
    lines.push(md);
    meta.content_status = "ok";
    meta.content_chars = article.markdown.length;
    meta.content_truncated = truncated;
    if (article.author) meta.article_author = article.author;
    if (article.published) meta.article_published = article.published;
  } else if (externalUrl && failed) {
    meta.content_status = "failed";
    lines.push("");
    lines.push("> 未能抓取原文正文，可直接打开上面的链接查看。");
  } else if (externalUrl) {
    meta.content_status = "pending";
    lines.push("");
    lines.push("> 原文正文待抓取，下一轮会继续尝试；也可以直接打开上面的链接查看。");
  } else {
    meta.content_status = "self_post";
  }

  var excerpt = "";
  if (article) {
    excerpt = stripTags(plainText(article.markdown)).slice(0, 120);
  } else if (text) {
    excerpt = stripTags(text).slice(0, 120);
  }
  var summary =
    (item.score || 0) + " 分 · " + (item.descendants || 0) + " 条评论" + (host ? " · " + host : "") +
    (excerpt ? " · " + excerpt : "");

  var ts = Number(item.time || 0);
  return {
    item: {
      title: item.title,
      url: url,
      origin_source: "Hacker News",
      summary: summary,
      content: lines.join("\n"),
      published_at: ts > 0 ? new Date(ts * 1000).toISOString() : new Date().toISOString(),
      metadata: meta
    },
    externalUrl: externalUrl
  };
}

export function fetch(ctx) {
  var cfg = (ctx && ctx.config) || {};
  var feedKey = String(cfg.feed || "top").toLowerCase();
  var feed = FEEDS[feedKey] || FEEDS.top;
  var limit = Number(cfg.limit || 20);
  if (!(limit > 0)) limit = 20;
  if (limit > 100) limit = 100;
  var minScore = Number(cfg.min_score || 0);
  var maxAgeHours = Number(cfg.max_age_hours || 0);
  var fetchContent = cfg.fetch_content !== false;
  var contentLimit = Number(cfg.content_limit || 6);
  if (!(contentLimit >= 0)) contentLimit = 6;
  var timeBudgetSec = Number(cfg.time_budget_sec || 40);
  if (!(timeBudgetSec > 0)) timeBudgetSec = 40;
  var contentMaxChars = Number(cfg.content_max_chars || 6000);
  if (!(contentMaxChars > 0)) contentMaxChars = 6000;
  var nowMs = Date.now();
  var deadline = nowMs + timeBudgetSec * 1000;

  var ids = httpGetJson(feed.url);
  if (!Array.isArray(ids)) throw new Error("榜单返回格式异常");
  if (!ids.length) throw new Error("榜单为空");

  grabby.log.info("Hacker News " + feed.label + "榜单 " + ids.length + " 条，准备抓取前 " + limit + " 条");

  var items = [];
  var seen = {};
  var scanned = 0;
  var extractedCount = 0;
  var extractFailed = 0;
  var queuedCount = 0;
  var pending = fetchContent ? loadPending() : [];
  var pendingSet = {};
  for (var pi = 0; pi < pending.length; pi++) pendingSet[String(pending[pi])] = true;
  var nextPending = [];

  function canExtract() {
    // 预留 12s 给单篇抓取，避免最后一篇拖过插件 90s 超时
    return fetchContent && extractedCount < contentLimit && Date.now() + 12000 < deadline;
  }

  function processStory(item, isPending) {
    var base = buildStory(item, null, contentMaxChars);
    var externalUrl = base.externalUrl;
    var article = null;
    var attempted = false;
    if (fetchContent && externalUrl && canExtract()) {
      attempted = true;
      article = fetchArticle(externalUrl);
      if (article) extractedCount++;
      else extractFailed++;
    }
    if (fetchContent && externalUrl && !article && !attempted) {
      // 时间预算或数量用完：进入待抓队列，下一轮继续
      nextPending.push(item.id);
      queuedCount++;
      if (isPending) return; // 已有条目，本轮不产生无意义更新
    }
    // 待补正文条目：只在本轮真的抓到正文时更新；已尝试但失败则不再反复更新
    if (isPending && !article) return;

    var failed = fetchContent && externalUrl && attempted && !article;
    var built = buildStory(item, article, contentMaxChars, failed);
    built.item.origin_source = "Hacker News · " + (isPending ? "补正文" : feed.label);
    if (isPending) built.item.metadata.backfill = true;
    items.push(built.item);
  }

  // 1) 先给上一轮遗留的条目补正文：从最新排到最旧，预算不够就保留剩余给下一轮
  var pendingDrained = true;
  for (var p = pending.length - 1; p >= 0; p--) {
    var pid = pending[p];
    if (!canExtract() && fetchContent) {
      pendingDrained = false;
      // 当前及更早的条目原样保留
      nextPending = pending.slice(0, p + 1).concat(nextPending);
      break;
    }
    var pitem;
    try {
      pitem = httpGetJson("https://hacker-news.firebaseio.com/v0/item/" + pid + ".json");
    } catch (e1) {
      grabby.log.warn("补正文读取 HN item " + pid + " 失败: " + e1.message);
      continue;
    }
    if (!pitem || pitem.deleted || pitem.dead || pitem.type !== "story") continue;
    processStory(pitem, true);
  }
  if (pending.length && !fetchContent) pendingDrained = true;

  // 2) 待抓队列清空后再加本轮榜单的新条目；有积压时只补正文，避免队列越堆越高
  var newCount = 0;
  var maxScan = Math.min(ids.length, limit * 3 + 10);
  for (var i = 0; i < ids.length && pendingDrained && scanned < maxScan && newCount < limit; i++) {
    var id = ids[i];
    var key = String(id);
    if (pendingSet[key]) continue;
    var url = "https://news.ycombinator.com/item?id=" + id;
    if (seen[url]) continue;
    seen[url] = true;
    if (grabby.store.hasItem(url)) continue;
    scanned++;
    var item;
    try {
      item = httpGetJson("https://hacker-news.firebaseio.com/v0/item/" + id + ".json");
    } catch (e2) {
      grabby.log.warn("抓取 HN item " + id + " 失败: " + e2.message);
      continue;
    }
    if (!item || item.deleted || item.dead || item.type !== "story") continue;
    if ((item.score || 0) < minScore) continue;
    var ts = Number(item.time || 0);
    if (maxAgeHours > 0 && ts > 0 && nowMs - ts * 1000 > maxAgeHours * 3600 * 1000) continue;
    newCount++;
    processStory(item, false);
  }

  savePending(nextPending);

  grabby.log.info(
    "Hacker News 产出 " + items.length + " 条（原文抓取成功 " + extractedCount + " 篇，失败 " + extractFailed +
    " 篇，待下轮补抓 " + queuedCount + " 篇，耗时 " + Math.round((Date.now() - nowMs) / 1000) + "s）"
  );
  return {
    items: items,
    health: {
      state: "ok",
      message: "Hacker News " + feed.label + "榜单：产出 " + items.length + " 条，原文抓取成功 " + extractedCount +
        " 篇，待补 " + queuedCount + " 篇"
    }
  };
}
