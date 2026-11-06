export type GuideTopic = 'pest' | 'crop' | 'soil' | 'water' | 'postharvest';
export type GuideStatus = 'draft' | 'published' | 'archived';

export interface GuideStep { title: string; details: string }

export interface Guide {
  id: string;
  scope: 'municipality' | 'platform';
  municipality?: string;
  title: string;
  summary: string;
  topic: GuideTopic;
  language: 'english' | 'tagalog' | 'bisaya';
  overview: string;
  materials: string[];
  steps: GuideStep[];
  warning?: string;
  coverUrl?: string;
  status: GuideStatus;
  authorName: string;
  authorPosition?: string;
  readMinutes: number;
  updatedAt: string;
  publishedAt?: string;
  canEdit: boolean;
}

export type GuideInput = Pick<Guide, 'title' | 'summary' | 'topic' | 'language' | 'overview' | 'materials' | 'steps'> & { warning: string; coverUrl: string; publish?: boolean };

export const GUIDE_TOPICS: { key: GuideTopic; label: string }[] = [
  { key: 'pest', label: 'Pest & disease' },
  { key: 'crop', label: 'Crop care' },
  { key: 'soil', label: 'Soil & fertilizer' },
  { key: 'water', label: 'Water & irrigation' },
  { key: 'postharvest', label: 'Post-harvest' },
];

export const GUIDE_LANGUAGES: { key: Guide['language']; label: string }[] = [
  { key: 'english', label: 'English' },
  { key: 'tagalog', label: 'Tagalog' },
  { key: 'bisaya', label: 'Bisaya' },
];

export const topicLabel = (t: string) => GUIDE_TOPICS.find((x) => x.key === t)?.label ?? t;
export const languageLabel = (l: string) => GUIDE_LANGUAGES.find((x) => x.key === l)?.label ?? l;
