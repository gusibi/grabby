export interface PodcastMeta {
  title: string;
  description: string;
  author: string;
  site_url: string;
  feed_url: string;
  cover_url: string;
  language: string;
}

export interface IndexEntry {
  slug: string;
  date: string;
  report_type: string;
  title: string;
  summary: string;
  total_items: number;
  quality_items: number;
  model_used?: string;
  generated_at: string;
  report_json_url: string;
  report_md_url: string;
  audio_url?: string;
  audio_bytes?: number;
  duration_seconds?: number;
  tts_provider?: string;
  tts_voice?: string;
}

export interface SiteIndex {
  version: number;
  updated_at: string;
  podcast: PodcastMeta;
  episodes: IndexEntry[];
}

export interface ReportItem {
  title: string;
  summary: string;
  source?: string;
  link?: string;
  score?: string;
  comment?: string;
  value?: string;
}

export interface ReportSection {
  title: string;
  items: ReportItem[];
}

export interface ParsedReport {
  title: string;
  date: string;
  editor?: string;
  sections: Record<string, ReportSection>;
}

export interface PublishedReportDocument {
  slug: string;
  date: string;
  report_type: string;
  title: string;
  summary: string;
  total_items: number;
  quality_items: number;
  model_used?: string;
  generated_at: string;
  format: 'json' | 'markdown';
  structured?: ParsedReport;
  markdown: string;
  podcast_script?: string;
  audio_url?: string;
  audio_bytes?: number;
  duration_seconds?: number;
  tts_provider?: string;
  tts_voice?: string;
}
