import type { APIRoute } from 'astro';
import { loadPodcastRSS } from '../lib/r2';

export const GET: APIRoute = async ({ locals, url }) => {
  const xml = await loadPodcastRSS(locals, url.origin);
  return new Response(xml, {
    status: 200,
    headers: {
      'Content-Type': 'application/rss+xml; charset=utf-8',
      'Cache-Control': 'public, max-age=300',
    },
  });
};
