import { DEMO_INDEX, DEMO_REPORTS } from './fallback';
import type { PublishedReportDocument, ReportSection, SiteIndex } from './types';

interface CloudflareEnv {
  DIGEST_BUCKET?: R2Bucket;
  R2_PUBLIC_URL?: string;
  R2_PREFIX?: string;
}

function getEnv(locals: App.Locals): CloudflareEnv {
  const runtimeEnv = (locals as { runtime?: { env?: CloudflareEnv } })?.runtime?.env;
  return {
    DIGEST_BUCKET: runtimeEnv?.DIGEST_BUCKET,
    R2_PUBLIC_URL: runtimeEnv?.R2_PUBLIC_URL || import.meta.env.R2_PUBLIC_URL || '',
    R2_PREFIX: runtimeEnv?.R2_PREFIX || import.meta.env.R2_PREFIX || '',
  };
}

function joinKey(prefix: string | undefined, rel: string): string {
  const cleanRel = rel.replace(/^\/+/, '');
  const cleanPrefix = (prefix || '').replace(/^\/+|\/+$/g, '');
  return cleanPrefix ? `${cleanPrefix}/${cleanRel}` : cleanRel;
}

async function readTextFromR2(locals: App.Locals, relPath: string): Promise<string | null> {
  const env = getEnv(locals);
  const key = joinKey(env.R2_PREFIX, relPath);

  if (env.DIGEST_BUCKET) {
    try {
      const obj = await env.DIGEST_BUCKET.get(key);
      if (obj) {
        return await obj.text();
      }
    } catch {
      // Fall through to public URL or demo fallback
    }
  }

  const base = (env.R2_PUBLIC_URL || '').replace(/\/+$/, '');
  if (base) {
    try {
      const resp = await fetch(`${base}/${key}`, {
        headers: { Accept: 'application/json, application/xml, text/plain' },
      });
      if (resp.ok) {
        return await resp.text();
      }
    } catch {
      // Fall through to demo fallback
    }
  }

  return null;
}

export async function loadSiteIndex(locals: App.Locals): Promise<{ index: SiteIndex; isDemo: boolean }> {
  const raw = await readTextFromR2(locals, 'index.json');
  if (raw) {
    try {
      const parsed = JSON.parse(raw) as SiteIndex;
      if (parsed && Array.isArray(parsed.episodes)) {
        return { index: parsed, isDemo: false };
      }
    } catch {
      // ignore malformed JSON
    }
  }
  return { index: DEMO_INDEX, isDemo: true };
}

export async function loadReportDocument(
  locals: App.Locals,
  slug: string
): Promise<{ report: PublishedReportDocument | null; isDemo: boolean }> {
  const raw = await readTextFromR2(locals, `reports/${slug}.json`);
  if (raw) {
    try {
      const parsed = JSON.parse(raw) as PublishedReportDocument;
      return { report: parsed, isDemo: false };
    } catch {
      // ignore malformed JSON
    }
  }
  if (DEMO_REPORTS[slug]) {
    return { report: DEMO_REPORTS[slug], isDemo: true };
  }
  const fallbackEntry = DEMO_INDEX.episodes.find((ep) => ep.slug === slug);
  if (fallbackEntry) {
    return {
      report: {
        ...DEMO_REPORTS['2026-12-05-daily'],
        slug: fallbackEntry.slug,
        date: fallbackEntry.date,
        report_type: fallbackEntry.report_type,
        title: fallbackEntry.title,
        summary: fallbackEntry.summary,
        total_items: fallbackEntry.total_items,
        quality_items: fallbackEntry.quality_items,
        duration_seconds: fallbackEntry.duration_seconds,
        tts_provider: fallbackEntry.tts_provider,
        tts_voice: fallbackEntry.tts_voice,
      },
      isDemo: true,
    };
  }
  return { report: null, isDemo: false };
}

export async function loadPodcastRSS(locals: App.Locals, siteOrigin: string): Promise<string> {
  const raw = await readTextFromR2(locals, 'podcast.xml');
  if (raw && raw.includes('<rss')) {
    return raw;
  }

  const { index } = await loadSiteIndex(locals);
  const origin = siteOrigin.replace(/\/+$/, '');
  const meta = index.podcast;
  const coverUrl = meta.cover_url?.startsWith('http')
    ? meta.cover_url
    : `${origin}${meta.cover_url || '/podcast-cover.png'}`;

  const itemsXml = index.episodes
    .filter((ep) => ep.audio_url)
    .map((ep) => {
      const pageUrl = `${origin}/issue/${ep.slug}`;
      return `  <item>
    <title>${escapeXml(ep.title)}</title>
    <link>${escapeXml(pageUrl)}</link>
    <guid isPermaLink="false">grabby-daily-${escapeXml(ep.slug)}</guid>
    <pubDate>${new Date(ep.generated_at).toUTCString()}</pubDate>
    <description>${escapeXml(ep.summary)}</description>
    <itunes:title>${escapeXml(ep.title)}</itunes:title>
    <itunes:author>${escapeXml(meta.author)}</itunes:author>
    <itunes:summary>${escapeXml(ep.summary)}</itunes:summary>
    <itunes:explicit>false</itunes:explicit>
    <itunes:duration>${formatDuration(ep.duration_seconds || 0)}</itunes:duration>
    <enclosure url="${escapeXml(ep.audio_url || '')}" length="${ep.audio_bytes || 1}" type="audio/mpeg" />
  </item>`;
    })
    .join('\n');

  return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:atom="http://www.w3.org/2005/Atom">
<channel>
  <title>${escapeXml(meta.title)}</title>
  <link>${escapeXml(origin)}</link>
  <description>${escapeXml(meta.description)}</description>
  <language>${escapeXml(meta.language || 'zh-cn')}</language>
  <atom:link href="${escapeXml(origin)}/podcast.xml" rel="self" type="application/rss+xml" />
  <itunes:author>${escapeXml(meta.author)}</itunes:author>
  <itunes:summary>${escapeXml(meta.description)}</itunes:summary>
  <itunes:explicit>false</itunes:explicit>
  <itunes:image href="${escapeXml(coverUrl)}" />
  <itunes:category text="Technology">
    <itunes:category text="Tech News" />
  </itunes:category>
${itemsXml}
</channel>
</rss>`;
}

export function formatDuration(seconds: number): string {
  if (!seconds || seconds <= 0) return '00:00';
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = Math.floor(seconds % 60);
  if (h > 0) {
    return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
  }
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
}

export function reportTypeLabel(reportType: string): string {
  switch (reportType) {
    case 'morning':
      return '早报';
    case 'evening':
      return '晚报';
    default:
      return '日报';
  }
}

export function orderedSections(sections: Record<string, ReportSection> | undefined): Array<[string, ReportSection]> {
  if (!sections) return [];
  const rank = (k: string) => {
    switch (k.toLowerCase()) {
      case 'headline':
        return 0;
      case 'tech_ai':
      case 'tech':
      case 'ai':
        return 1;
      case 'finance':
      case 'business':
        return 2;
      case 'world_society':
      case 'world':
        return 3;
      case 'dashboard':
        return 99;
      default:
        return 50;
    }
  };
  return Object.entries(sections)
    .filter(([k, sec]) => k.toLowerCase() !== 'dashboard' && Array.isArray(sec.items) && sec.items.length > 0)
    .sort(([a], [b]) => rank(a) - rank(b) || a.localeCompare(b));
}

function escapeXml(str: string): string {
  return str
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&apos;');
}
