export const manifest = {
  type: "v2ex_hot",
  name: "V2EX 热门主题",
  version: "1.0.0",
  author: "Grabby",
  description: "通过公开 API 抓取 V2EX 当前热门主题，支持按最少回复数过滤。",
  requires_browser: false,
  default_category: "discussion",
  url_required: false,
  permissions: ["domain:www.v2ex.com"],
  config_schema: [
    { key: "min_replies", label: "最少回复数", type: "int", default: 10, placeholder: "10" }
  ]
};

export function fetch(ctx) {
  const minReplies = Number(ctx.config.min_replies || 0);
  const res = grabby.http.get("https://www.v2ex.com/api/topics/hot.json");
  if (!res.ok) {
    throw new Error("V2EX HTTP " + res.status);
  }
  const topics = JSON.parse(res.body);
  grabby.log.info("Fetched " + topics.length + " hot topics from V2EX");

  const items = [];
  for (const t of topics) {
    if ((t.replies || 0) < minReplies) continue;
    if (grabby.store.hasItem(t.url)) continue;
    items.push({
      title: t.title,
      url: t.url,
      origin_source: "V2EX · " + (t.node && t.node.title ? t.node.title : "热门"),
      summary: (t.content || "").slice(0, 220),
      content: t.content || t.title,
      published_at: t.created,
      metadata: {
        replies: t.replies,
        node: t.node ? t.node.name : "",
        author: t.member ? t.member.username : ""
      }
    });
  }
  return { items };
}
