export const manifest = {
  type: "market_digest",
  name: "市场盯盘 · A股 + 港股 + 黄金 + 美股定时摘要",
  version: "1.6.1",
  author: "Momo",
  description:
    "按时段生成结构化行情摘要：早盘(8:30)看美股与金价，午盘(12:00)看A股上午盘与港股上午市，收盘(16:10)看A股全天与港股收盘。多级备用源（东方财富三子域 → 新浪 → 腾讯），能拿多少就展示多少；全部源失败时抛错且不覆盖已有条目。新版 Grabby 支持原地更新：同一时段每天只有一张卡片，盘中轮次抓到的更完整数据会覆盖同一张卡。",
  requires_browser: false,
  default_category: "article",
  url_required: false,
  permissions: ["domain:eastmoney.com", "domain:hq.sinajs.cn", "domain:qt.gtimg.cn"],
  config_schema: [
    { key: "send_morning", label: "早盘摘要（8:00–10:00 内运行，美股 + 黄金）", type: "bool", default: true },
    { key: "send_noon", label: "午盘摘要（12:00–15:00 内运行，A股+港股上午收盘）", type: "bool", default: true },
    { key: "send_close", label: "收盘摘要（15:00 起预热，16:20 后出最终版）", type: "bool", default: true },
    { key: "include_gold", label: "包含金价（伦敦金 / COMEX / 上海金）", type: "bool", default: true },
    { key: "include_hk", label: "包含港股汇总（恒指 / 恒生科技 / 国企指数）", type: "bool", default: true },
    { key: "include_us", label: "包含美股三大指数（早盘）", type: "bool", default: true }
  ]
};

var LABELS = {
  "000001": "上证指数",
  "399001": "深证成指",
  "399006": "创业板指",
  HSI: "恒生指数",
  HSTECH: "恒生科技指数",
  HSCEI: "国企指数",
  XAU: "伦敦金",
  GC00Y: "COMEX 黄金",
  AU9999: "上海金 Au99.99",
  DJIA: "道琼斯",
  NDX: "纳斯达克",
  SPX: "标普500"
};

function beijingNow() {
  return new Date(Date.now() + 8 * 3600 * 1000);
}
function pad2(n) {
  return n < 10 ? "0" + n : "" + n;
}
function ymd(d) {
  return d.getUTCFullYear() + "-" + pad2(d.getUTCMonth() + 1) + "-" + pad2(d.getUTCDate());
}
function mdhm(d) {
  return pad2(d.getUTCMonth() + 1) + "/" + pad2(d.getUTCDate()) + " " + pad2(d.getUTCHours()) + ":" + pad2(d.getUTCMinutes());
}
function num(v, digits) {
  var n = Number(v);
  if (v === "-" || v === "" || v === null || v === undefined || isNaN(n)) return null;
  return digits === undefined ? n : Number(n.toFixed(digits));
}
function pointText(v) {
  var n = num(v);
  return n === null ? "—" : n.toFixed(2);
}
function signed(v) {
  var n = num(v);
  if (n === null) return "—";
  return (n > 0 ? "+" : "") + n.toFixed(2);
}
function pctText(v) {
  var n = num(v);
  if (n === null) return "—";
  return (n > 0 ? "+" : "") + n.toFixed(2) + "%";
}
function amountText(v) {
  var n = num(v);
  if (n === null || n === 0) return "—";
  return (n / 100000000).toFixed(0) + " 亿";
}

function httpGet(url, headers) {
  var res = grabby.http.get(url, { headers: headers });
  if (!res) throw new Error("无响应");
  if (!res.ok) throw new Error("HTTP " + res.status);
  if (!res.body) throw new Error("空响应");
  return res.body;
}

var UA_FULL = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/120 Safari/537.36";

// ---------------- 源 1：东方财富（唯一提供涨跌家数） ----------------
var EM_HOSTS = ["https://push2.eastmoney.com", "https://push2his.eastmoney.com", "https://82.push2.eastmoney.com"];
var EM_IDS = {
  "000001": "1.000001",
  "399001": "0.399001",
  "399006": "0.399006",
  HSI: "100.HSI",
  HSTECH: "124.HSTECH",
  HSCEI: "100.HSCEI",
  XAU: "122.XAU",
  GC00Y: "101.GC00Y",
  AU9999: "118.AU9999",
  DJIA: "100.DJIA",
  NDX: "100.NDX",
  SPX: "100.SPX"
};

function providerEastmoney(keys) {
  var secids = [];
  for (var i = 0; i < keys.length; i++) {
    if (EM_IDS[keys[i]]) secids.push(EM_IDS[keys[i]]);
  }
  if (!secids.length) throw new Error("无可请求代码");
  var path =
    "/api/qt/ulist.np/get?fltt=2&secids=" +
    secids.join(",") +
    "&fields=f2,f3,f4,f6,f12,f14,f104,f105,f106&ut=fa5fd1943c7b386f172d6893dbfba10b&_=" +
    Date.now();
  var reasons = [];
  for (var h = 0; h < EM_HOSTS.length; h++) {
    try {
      var body = httpGet(EM_HOSTS[h] + path, { "User-Agent": UA_FULL, Referer: "https://quote.eastmoney.com/" });
      var payload = JSON.parse(body);
      if (!payload || !payload.data || !payload.data.diff) {
        reasons.push(EM_HOSTS[h] + " 无数据");
        continue;
      }
      var map = {};
      var out = {};
      for (var j = 0; j < payload.data.diff.length; j++) {
        var row = payload.data.diff[j];
        map[row.f12] = row;
      }
      for (var k = 0; k < keys.length; k++) {
        var sid = EM_IDS[keys[k]];
        var code = sid ? sid.split(".")[1] : null;
        if (code && map[code]) out[keys[k]] = map[code];
      }
      return out;
    } catch (e) {
      reasons.push(EM_HOSTS[h].replace("https://", "") + " " + (e && e.message ? e.message : "失败"));
    }
  }
  throw new Error(reasons.join("，"));
}

// ---------------- 源 2：新浪 ----------------
var SINA_CODES = {
  "000001": "s_sh000001",
  "399001": "s_sz399001",
  "399006": "s_sz399006",
  HSI: "rt_hkHSI",
  HSTECH: "rt_hkHSTECH",
  HSCEI: "rt_hkHSCEI",
  XAU: "hf_XAU",
  GC00Y: "hf_GC",
  AU9999: "SGE_AU9999",
  DJIA: "gb_dji",
  NDX: "gb_ixic",
  SPX: "gb_inx"
};

function providerSina(keys) {
  var codes = [];
  var back = {};
  for (var i = 0; i < keys.length; i++) {
    var c = SINA_CODES[keys[i]];
    if (!c) continue;
    codes.push(c);
    back[c] = keys[i];
  }
  if (!codes.length) throw new Error("无可请求代码");

  var body = httpGet("https://hq.sinajs.cn/list=" + codes.join(","), {
    "User-Agent": UA_FULL,
    Referer: "https://finance.sina.com.cn"
  });
  if (body.indexOf("hq_str_") < 0) throw new Error("响应格式异常");

  var out = {};
  var chunks = body.split("hq_str_");
  for (var k = 0; k < chunks.length; k++) {
    var chunk = chunks[k];
    var eq = chunk.indexOf("=");
    if (eq < 0) continue;
    var varName = chunk.slice(0, eq).trim();
    var raw = chunk.slice(eq + 1).replace(/^\s*"/, "").replace(/";?\s*$/, "");
    var key = back[varName];
    if (!key || !raw || raw.indexOf(",") < 0) continue;
    var parts = raw.split(",");
    var q = { f12: key, f14: LABELS[key] || key, f104: null, f105: null, f106: null };

    if (key === "000001" || key === "399001" || key === "399006") {
      q.f2 = num(parts[1]);
      q.f4 = num(parts[2]);
      q.f3 = num(parts[3]);
      q.f6 = num(parts[5]) === null ? null : num(parts[5]) * 10000;
    } else if (key === "HSI" || key === "HSTECH" || key === "HSCEI") {
      q.f2 = num(parts[6]);
      q.f4 = num(parts[7]);
      q.f3 = num(parts[8]);
      q.f6 = null;
    } else if (key === "XAU" || key === "GC00Y") {
      var cur = num(parts[0]);
      var prev = num(parts[7]);
      q.f2 = cur;
      if (cur !== null && prev) {
        q.f4 = cur - prev;
        q.f3 = ((cur - prev) / prev) * 100;
      }
    } else if (key === "AU9999") {
      var px = num(parts[3]);
      var prevAu = num(parts[8]);
      q.f2 = px;
      if (px !== null && prevAu) q.f4 = px - prevAu;
      q.f3 = num(String(parts[parts.length - 1]).replace("%", ""));
    } else {
      q.f2 = num(parts[1]);
      q.f3 = num(parts[2]);
      q.f4 = num(parts[4]);
    }
    if (q.f2 !== null) out[key] = q;
  }
  if (!Object.keys(out).length) throw new Error("解析后无有效数据");
  return out;
}

// ---------------- 源 3：腾讯（无上海金） ----------------
var TX_CODES = {
  "000001": "sh000001",
  "399001": "sz399001",
  "399006": "sz399006",
  HSI: "hkHSI",
  HSTECH: "hkHSTECH",
  HSCEI: "hkHSCEI",
  XAU: "hf_XAU",
  GC00Y: "hf_GC",
  DJIA: "usDJI",
  NDX: "usIXIC",
  SPX: "usINX"
};

function providerTencent(keys) {
  var codes = [];
  var back = {};
  for (var i = 0; i < keys.length; i++) {
    var c = TX_CODES[keys[i]];
    if (!c) continue;
    codes.push(c);
    back[c] = keys[i];
  }
  if (!codes.length) throw new Error("无可请求代码");

  var body = httpGet("https://qt.gtimg.cn/q=" + codes.join(","), { "User-Agent": UA_FULL });
  if (body.indexOf("v_") < 0) throw new Error("响应格式异常");

  var out = {};
  var lines = body.split(";");
  for (var k = 0; k < lines.length; k++) {
    var line = lines[k];
    var eq = line.indexOf("=");
    if (eq < 0) continue;
    var varName = line.slice(0, eq).replace(/^\s*v_/, "").trim();
    var key = back[varName];
    if (!key) continue;
    var raw = line.slice(eq + 1).replace(/^\s*"/, "").replace(/"\s*$/, "");
    var parts = raw.split("~");
    if (parts.length < 33) continue;
    var q = { f12: key, f14: LABELS[key] || key, f104: null, f105: null, f106: null };

    if (key === "XAU" || key === "GC00Y") {
      // 现价, 涨跌幅%, ..., 昨收(index 7)
      var px = num(parts[0]);
      var prev = num(parts[7]);
      q.f2 = px;
      q.f3 = num(parts[1]);
      if (px !== null && prev) q.f4 = px - prev;
    } else {
      // 名称, 代码, 现价(3), 昨收(4), ..., 涨跌额(31), 涨跌幅(32), ..., 成交额万元(37)
      q.f2 = num(parts[3]);
      q.f4 = num(parts[31]);
      q.f3 = num(parts[32]);
      var amt = num(parts[37]);
      q.f6 = key === "000001" || key === "399001" || key === "399006" ? (amt === null ? null : amt * 10000) : null;
    }
    if (q.f2 !== null) out[key] = q;
  }
  if (!Object.keys(out).length) throw new Error("解析后无有效数据");
  return out;
}

var PROVIDERS = [
  { name: "东方财富", fn: providerEastmoney },
  { name: "新浪财经", fn: providerSina },
  { name: "腾讯财经", fn: providerTencent }
];

// 多源聚合：按优先级补齐，能拿到多少算多少
function loadQuotes(keys) {
  var merged = {};
  var used = [];
  var attempts = [];
  var wanted = {};
  for (var w = 0; w < keys.length; w++) wanted[keys[w]] = true;

  for (var p = 0; p < PROVIDERS.length; p++) {
    var missing = [];
    for (var m = 0; m < keys.length; m++) {
      if (!merged[keys[m]] && wanted[keys[m]]) missing.push(keys[m]);
    }
    if (!missing.length) break;

    var prov = PROVIDERS[p];
    try {
      var got = prov.fn(missing);
      var count = 0;
      for (var g in got) {
        if (!merged[g]) {
          merged[g] = got[g];
          count++;
        }
      }
      attempts.push(prov.name + " 取到 " + count + " 项");
      if (count > 0 && used.indexOf(prov.name) < 0) used.push(prov.name);
    } catch (e) {
      attempts.push(prov.name + " 失败（" + (e && e.message ? e.message : "未知") + "）");
    }
  }

  var absent = [];
  for (var a = 0; a < keys.length; a++) {
    if (!merged[keys[a]]) absent.push(LABELS[keys[a]] || keys[a]);
  }
  return { quotes: merged, used: used, attempts: attempts, absent: absent };
}

function goldSection(quotes, lines) {
  var xau = quotes["XAU"];
  var gc = quotes["GC00Y"];
  var au = quotes["AU9999"];
  if (!xau && !gc && !au) return;
  lines.push("");
  lines.push("### 金价");
  if (xau) lines.push("- 伦敦金（黄金/美元）：**" + pointText(xau.f2) + "** 美元/盎司，" + pctText(xau.f3) + "（" + signed(xau.f4) + "）");
  if (gc) lines.push("- COMEX 黄金：**" + pointText(gc.f2) + "** 美元/盎司，" + pctText(gc.f3) + "（" + signed(gc.f4) + "）");
  if (au) lines.push("- 上海金 Au99.99：**" + pointText(au.f2) + "** 元/克，" + pctText(au.f3) + "（" + signed(au.f4) + "）");
}

function rowsTable(lines, rows) {
  var usable = [];
  for (var i = 0; i < rows.length; i++) {
    if (rows[i][1]) usable.push(rows[i]);
  }
  if (!usable.length) return false;
  lines.push("| 名称 | 点位 | 涨跌幅 | 涨跌 | 成交额 |");
  lines.push("| --- | --- | --- | --- | --- |");
  for (var k = 0; k < usable.length; k++) {
    var r = usable[k][1];
    lines.push("| " + usable[k][0] + " | " + pointText(r.f2) + " | " + pctText(r.f3) + " | " + signed(r.f4) + " | " + amountText(r.f6) + " |");
  }
  return true;
}

export function fetch(ctx) {
  var cfg = ctx && ctx.config ? ctx.config : {};
  var sendMorning = cfg.send_morning !== false;
  var sendNoon = cfg.send_noon !== false;
  var sendClose = cfg.send_close !== false;
  var wantGold = cfg.include_gold !== false;
  var wantHk = cfg.include_hk !== false;
  var wantUs = cfg.include_us !== false;

  var now = beijingNow();          // 北京时间墙上时间，仅用于展示
  var realNow = new Date();        // 真实 UTC 时刻，用于 published_at
  var day = now.getUTCDay();
  var dateStr = ymd(now);
  var minutes = now.getUTCHours() * 60 + now.getUTCMinutes();

  if (day === 0 || day === 6) {
    return { items: [], health: { state: "ok", message: "周末休市，跳过" } };
  }

  // 窗口放宽：宿主休眠错过 cron，醒来补跑也能产出
  var session = null;
  if (minutes >= 15 * 60 && sendClose) session = "close";
  else if (minutes >= 11 * 60 + 30 && sendNoon) session = "noon";
  else if (minutes >= 6 * 60 && sendMorning) session = "morning";

  if (!session) {
    var why =
      "未到摘要时段（当前 " + pad2(now.getUTCHours()) + ":" + pad2(now.getUTCMinutes()) +
      "；早盘 6:00 起、午盘 11:30 起、收盘 15:00 起）";
    if (grabby.log && grabby.log.warn) grabby.log.warn("跳过：" + why);
    return { items: [], health: { state: "ok", message: why } };
  }

  var keys;
  if (session === "morning") {
    keys = [];
    if (wantUs) keys = keys.concat(["DJIA", "SPX", "NDX"]);
    if (wantGold) keys = keys.concat(["XAU", "GC00Y", "AU9999"]);
  } else {
    keys = ["000001", "399001", "399006"];
    if (wantHk) keys = keys.concat(["HSI", "HSTECH", "HSCEI"]);
    if (wantGold) keys = keys.concat(["XAU", "AU9999"]);
  }

  var loaded = loadQuotes(keys);
  var quotes = loaded.quotes;
  var detail = loaded.attempts.join("；");

  var hasA = !!(quotes["000001"] || quotes["399001"] || quotes["399006"]);
  var hasUs = !!(quotes["DJIA"] || quotes["SPX"] || quotes["NDX"]);
  var hasGold = !!(quotes["XAU"] || quotes["GC00Y"] || quotes["AU9999"]);

  // 失败就抛错：条目不会被覆盖，上一版数据原样保留
  if (session === "morning") {
    if ((!wantUs || !hasUs) && (!wantGold || !hasGold)) {
      throw new Error("早盘行情全部获取失败，本次不更新条目（保留上一版）。各源结果：" + detail);
    }
  } else if (!hasA) {
    throw new Error("A股指数全部获取失败，本次不更新条目（保留上一版）。各源结果：" + detail);
  }

  var sourceName = loaded.used.length ? loaded.used.join(" + ") : "未知";
  var lines = [];
  var title = "";
  var summary = "";
  var metadata = { session: session, data_source: sourceName, data_at: mdhm(now) };

  if (session === "morning") {
    var djia = quotes["DJIA"];
    var ndx = quotes["NDX"];
    var spx = quotes["SPX"];

    var usBits = [];
    if (djia) usBits.push("道指 " + pctText(djia.f3));
    if (spx) usBits.push("标普500 " + pctText(spx.f3));
    if (ndx) usBits.push("纳指 " + pctText(ndx.f3));
    var goldBit = quotes["XAU"] ? "伦敦金 " + pointText(quotes["XAU"].f2) + " 美元/盎司 " + pctText(quotes["XAU"].f3) : "";
    var head = [];
    if (usBits.length) head.push(usBits.join("，"));
    if (goldBit) head.push(goldBit);

    title = "【早盘 " + mdhm(now) + "】" + head.join("；");
    summary = head.join("；");

    lines.push("### 早盘速览 · " + mdhm(now));
    lines.push("");
    if (wantUs && (djia || ndx || spx)) {
      lines.push("**美股收盘**（上一交易日）");
      lines.push("");
      rowsTable(lines, [
        ["道琼斯", djia],
        ["标普500", spx],
        ["纳斯达克", ndx]
      ]);
      metadata.us_dow = djia ? num(djia.f3, 2) : null;
      metadata.us_spx = spx ? num(spx.f3, 2) : null;
      metadata.us_ndx = ndx ? num(ndx.f3, 2) : null;
    }
    if (wantGold) goldSection(quotes, lines);
    metadata.gold_xau = quotes["XAU"] ? num(quotes["XAU"].f2, 2) : null;
    metadata.gold_au9999 = quotes["AU9999"] ? num(quotes["AU9999"].f2, 2) : null;
  } else {
    var sh = quotes["000001"];
    var sz = quotes["399001"];
    var cyb = quotes["399006"];
    var hsi = quotes["HSI"];
    var hstech = quotes["HSTECH"];
    var hscei = quotes["HSCEI"];

    var hasBreadth = sh && sh.f104 !== null && sh.f104 !== undefined && sz && sz.f104 !== null && sz.f104 !== undefined;
    var up = hasBreadth ? num(sh.f104, 0) + num(sz.f104, 0) : null;
    var down = hasBreadth ? num(sh.f105, 0) + num(sz.f105, 0) : null;
    var flat = hasBreadth ? num(sh.f106, 0) + num(sz.f106, 0) : null;
    var turnoverA = null;
    if (sh && sz && num(sh.f6) !== null && num(sz.f6) !== null) turnoverA = num(sh.f6) + num(sz.f6);
    else if (sh && num(sh.f6) !== null) turnoverA = num(sh.f6);

    var label = session === "close" ? "收盘" : "午盘";
    var breadth =
      down === null ? "涨跌家数不可用" : down >= up ? "超 " + down + " 只个股下跌" : up + " 只个股上涨";
    var headline = (sh ? "沪指 " + pointText(sh.f2) + " " + pctText(sh.f3) : "深成指 " + pointText(sz.f2) + " " + pctText(sz.f3)) + "，" + breadth;
    var hkBit = wantHk && hsi ? "；恒指 " + pctText(hsi.f3) + (hstech ? "，恒生科技 " + pctText(hstech.f3) : "") : "";

    // 本轮的数据完整度：决定日志和正文里的状态说明
    var hkState = "未取到";
    if (hsi) {
      if (minutes < 12 * 60) hkState = "盘中（港股 12:00 休市）";
      else if (minutes < 16 * 60 + 10) hkState = "盘中（港股 16:00 收盘，竞价到 16:10）";
      else hkState = "已收盘（定稿）";
    }

    title = "【" + label + "】" + headline + hkBit;
    summary =
      headline +
      (turnoverA ? "；成交 " + amountText(turnoverA) : "") +
      hkBit +
      (wantGold && quotes["XAU"] ? "；伦敦金 " + pointText(quotes["XAU"].f2) + " 美元/盎司 " + pctText(quotes["XAU"].f3) : "");

    lines.push("### " + label + "速览 · 数据时点 " + mdhm(now));
    if (session === "close") {
      lines.push("");
      lines.push("> 数据时点 " + mdhm(now) + "，港股 " + hkState + "；后续轮次会自动更新本条。");
    }
    lines.push("");
    rowsTable(lines, [
      ["上证指数", sh],
      ["深证成指", sz],
      ["创业板指", cyb]
    ]);
    lines.push("");
    if (down === null) {
      lines.push(
        "**全市场**：涨跌家数不可用" + (turnoverA ? "；沪深两市成交 " + amountText(turnoverA) : "") + "（当前数据源不提供家数）"
      );
    } else {
      lines.push(
        "**全市场**：上涨 " + up + " 家，下跌 " + down + " 家，平盘 " + flat + " 家" +
          (turnoverA ? "；沪深两市成交 " + amountText(turnoverA) : "")
      );
    }

    if (wantHk && (hsi || hstech || hscei)) {
      lines.push("");
      lines.push("### 港股 · " + (minutes >= 16 * 60 + 10 ? "全天收盘" : "盘中"));
      lines.push("");
      rowsTable(lines, [
        ["恒生指数", hsi],
        ["恒生科技指数", hstech],
        ["国企指数", hscei]
      ]);
      if (minutes < 16 * 60 + 10) {
        lines.push("");
        lines.push("> 港股 " + mdhm(now) + " 尚未定稿，收盘竞价 16:00–16:10，16:10 后的轮次会更新为全天数据。");
      }
      metadata.hk_hsi = hsi ? num(hsi.f3, 2) : null;
      metadata.hk_hstech = hstech ? num(hstech.f3, 2) : null;
      metadata.hk_hscei = hscei ? num(hscei.f3, 2) : null;
    }

    if (wantGold) goldSection(quotes, lines);

    metadata.sh_index = sh ? num(sh.f2, 2) : null;
    metadata.sh_change_pct = sh ? num(sh.f3, 2) : null;
    metadata.up_count = up;
    metadata.down_count = down;
    metadata.flat_count = flat;
    metadata.turnover_yuan = turnoverA;
    metadata.gold_xau = quotes["XAU"] ? num(quotes["XAU"].f2, 2) : null;
    metadata.gold_au9999 = quotes["AU9999"] ? num(quotes["AU9999"].f2, 2) : null;
    metadata.hk_state = hkState;

    if (!hasBreadth) loaded.absent.push("涨跌家数");
  }

  if (loaded.absent.length) {
    metadata.missing = loaded.absent.join("、");
    lines.push("");
    lines.push("> 缺失项：" + loaded.absent.join("、") + "（其余数据不受影响）");
  }

  lines.push("");
  lines.push("---");
  lines.push("数据源：" + sourceName + " · 数据时点 " + mdhm(now) + "（北京时间）");
  lines.push("本条每天一条，盘中轮次会原地更新，不会产生多张卡片。");

  // 数据质量守卫：本轮缺项比上一版多时，不覆盖已有卡片（避免越更新越差）
  var absentCount = loaded.absent.length;
  var bestKey = "best:" + dateStr + ":" + session;
  var prevBest = null;
  try {
    var pb = grabby.store.get(bestKey);
    if (pb) prevBest = JSON.parse(pb);
  } catch (eB) {}
  if (prevBest && absentCount > prevBest.n) {
    var msg =
      "本轮数据缺 " + absentCount + " 项，上一版缺 " + prevBest.n + " 项，为避免越更新越差，跳过本次更新（卡片保留上一版）";
    if (grabby.log && grabby.log.warn) grabby.log.warn(msg + " | " + detail);
    return { items: [], health: { state: "warning", message: msg } };
  }
  grabby.store.set(bestKey, JSON.stringify({ n: absentCount, t: realNow.toISOString() }));

  if (grabby.log && grabby.log.info) {
    grabby.log.info("生成/更新" + session + "摘要（" + sourceName + "）: " + title + " | " + detail);
  }

  return {
    items: [
      {
        title: title,
        url: "https://market-digest.local/" + dateStr + "/" + session,
        origin_source: "市场盯盘 · " + (session === "morning" ? "早盘" : session === "close" ? "收盘" : "午盘"),
        summary: summary,
        content: lines.join("\n"),
        published_at: realNow.toISOString(),
        metadata: metadata
      }
    ],
    health: {
      state: loaded.absent.length ? "warning" : "ok",
      message:
        (loaded.absent.length ? "部分数据缺失：" + loaded.absent.join("、") : session + "摘要已更新（" + sourceName + "）") +
        (session === "close" ? "；港股" + (minutes >= 16 * 60 + 10 ? "定稿" : "未定稿") : "")
    }
  };
}
