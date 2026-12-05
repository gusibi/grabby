// Grabby Demo Plugin: GitHub Repository Issues
//
// Install:
//   1. Copy this file into Grabby's plugins directory (Settings -> Data Plugins),
//      or click "New JS plugin" and paste its contents.
//   2. Enable the plugin, then add a source under "RSS Feeds -> Add source"
//      and choose "GitHub Issues".

export const manifest = {
  type: "github_issues",
  name: "GitHub Issues",
  version: "1.0.0",
  author: "Grabby",
  description: "监控一个或多个 GitHub 仓库的 Issue 更新，支持按状态、标签筛选与 Token 认证。",
  requires_browser: false,
  default_category: "discussion",
  url_required: false,
  url_placeholder: "https://github.com/gusibi/grabby（或在下方填写多个仓库）",
  permissions: ["domain:api.github.com"],
  config_schema: [
    {
      key: "repos",
      label: "Repositories",
      type: "string",
      default: "gusibi/grabby",
      placeholder: "gusibi/grabby, golang/go",
      help_text: "逗号分隔的 owner/repo 或 GitHub 仓库 URL；留空时使用上方 URL。"
    },
    {
      key: "state",
      label: "Issue state",
      type: "select",
      default: "open",
      options: [
        { value: "open", label: "Open" },
        { value: "closed", label: "Closed" },
        { value: "all", label: "All" }
      ]
    },
    {
      key: "labels",
      label: "Labels",
      type: "string",
      placeholder: "bug, enhancement（可选，逗号分隔）"
    },
    {
      key: "include_prs",
      label: "Include Pull Requests",
      type: "bool",
      default: false,
      advanced: true
    },
    {
      key: "max_per_repo",
      label: "Max issues per repo",
      type: "int",
      default: 15,
      placeholder: "15",
      advanced: true
    },
    {
      key: "token",
      label: "GitHub Token",
      type: "string",
      placeholder: "可选 PAT（提升限流额度 / 监控私有仓库）",
      advanced: true
    }
  ]
};

function normalizeRepo(raw) {
  let s = String(raw || "").trim();
  if (!s) return "";
  s = s.replace(/^https?:\/\/github\.com\//i, "");
  s = s.replace(/\.git$/i, "");
  const parts = s.replace(/^\/+|\/+$/g, "").split("/");
  if (parts.length < 2 || !parts[0] || !parts[1]) return "";
  return parts[0] + "/" + parts[1];
}

function parseRepoList(reposField, fallbackURL) {
  const raw = String(reposField || "").trim() || String(fallbackURL || "").trim();
  if (!raw) return [];
  const seen = {};
  const out = [];
  const parts = raw.replace(/，/g, ",").replace(/\n/g, ",").split(",");
  for (const part of parts) {
    const repo = normalizeRepo(part);
    if (!repo) continue;
    const key = repo.toLowerCase();
    if (!seen[key]) {
      seen[key] = true;
      out.push(repo);
    }
  }
  return out;
}

export function fetch(ctx) {
  const cfg = ctx.config || {};
  let repos = parseRepoList(cfg.repos, ctx.source && ctx.source.url);
  if (repos.length === 0) {
    repos = ["gusibi/grabby"];
    grabby.log.info("未指定仓库，使用默认示例仓库：gusibi/grabby");
  }

  const state = String(cfg.state || "open").trim() || "open";
  const labels = String(cfg.labels || "").trim();
  const includePRs = Boolean(cfg.include_prs);
  const maxPerRepo = Number(cfg.max_per_repo) > 0 ? Number(cfg.max_per_repo) : 15;
  const token = String(cfg.token || "").trim();

  const headers = {
    Accept: "application/vnd.github+json",
    "X-GitHub-Api-Version": "2022-11-28"
  };
  if (token) {
    headers.Authorization = "Bearer " + token;
  }

  const items = [];
  for (const repo of repos) {
    const params = {
      state: state,
      sort: "updated",
      direction: "desc",
      per_page: String(maxPerRepo)
    };
    if (labels) {
      params.labels = labels;
    }

    const endpoint = "https://api.github.com/repos/" + repo + "/issues";
    const res = grabby.http.get(endpoint, { headers: headers, params: params });
    if (res.status === 401 || res.status === 403) {
      return {
        items: items,
        health: {
          state: "auth_expired",
          message: "GitHub API 返回 " + res.status + "（未授权或触发限流，请在配置中填写 GitHub Token）"
        }
      };
    }
    if (!res.ok) {
      grabby.log.warn("Fetch " + repo + " issues failed: HTTP " + res.status);
      continue;
    }

    const list = JSON.parse(res.body);
    if (!Array.isArray(list)) continue;
    grabby.log.info(repo + ": fetched " + list.length + " entries");

    for (const issue of list) {
      // GitHub's /issues endpoint includes pull requests by default.
      if (!includePRs && issue.pull_request) continue;

      const issueURL = String(issue.html_url || "").trim();
      if (!issueURL || grabby.store.hasItem(issueURL)) continue;

      const labelNames = Array.isArray(issue.labels)
        ? issue.labels.map(function (l) { return typeof l === "string" ? l : (l && l.name) || ""; }).filter(Boolean)
        : [];
      const author = (issue.user && issue.user.login) || "unknown";
      const body = String(issue.body || "").trim();
      const header =
        "**Repository**: `" + repo + "` · **#" + issue.number + "** · **State**: `" + issue.state + "` · **Author**: @" + author +
        (labelNames.length > 0 ? " · **Labels**: " + labelNames.join(", ") : "") +
        "\n\n";

      const fullContent = header + (body || "(No description provided)");
      const summary = body
        ? body.replace(/\s+/g, " ").slice(0, 220)
        : (repo + " #" + issue.number + " (" + issue.state + ") by @" + author);

      items.push({
        title: "[" + repo + " #" + issue.number + "] " + issue.title,
        url: issueURL,
        origin_source: "GitHub Issues · " + repo,
        summary: summary,
        content: fullContent,
        category: "discussion",
        published_at: issue.created_at || issue.updated_at,
        metadata: {
          platform: "github_issues",
          repo: repo,
          number: issue.number,
          state: issue.state,
          author: author,
          comments: issue.comments || 0,
          labels: labelNames,
          is_pr: Boolean(issue.pull_request)
        }
      });
    }
  }

  return { items: items };
}
