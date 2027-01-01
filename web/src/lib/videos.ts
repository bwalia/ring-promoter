import { postVideos, topics, videos, type TopicId, type Video } from "@/content/videos";

export { topics, videos };
export type { TopicId, Video };

/** "m:ss" or "h:mm:ss" → seconds. */
export function seconds(t: string): number {
  return t.split(":").reduce((acc, part) => acc * 60 + Number(part), 0);
}

/** Seconds → ISO 8601 duration, e.g. PT5M56S. */
export function isoDuration(total: number): string {
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  return `PT${h ? `${h}H` : ""}${m ? `${m}M` : ""}${s || (!h && !m) ? `${s}S` : ""}`;
}

export function videoHref(v: Pick<Video, "slug">): string {
  return `/videos/${v.slug}/`;
}

export function thumbSrc(v: Pick<Video, "youtubeId">): string {
  return `${process.env.NEXT_PUBLIC_BASE_PATH ?? ""}/videos/thumbs/${v.youtubeId}.jpg`;
}

export function findVideo(slug: string): Video | undefined {
  return videos.find((v) => v.slug === slug);
}

export const featured: Video[] = videos
  .filter((v) => v.featuredRank != null)
  .sort((a, b) => a.featuredRank! - b.featuredRank!);

/** Newest first; ties keep catalogue order. */
export const newest: Video[] = [...videos].sort((a, b) => b.uploadDate.localeCompare(a.uploadDate));

export function topicTitle(id: TopicId): string {
  return topics.find((t) => t.id === id)?.title ?? id;
}

/** Videos sharing the most topics with `v`, newest first among equals. */
export function related(v: Video, n = 3): Video[] {
  return newest
    .filter((o) => o.slug !== v.slug)
    .map((o) => ({ o, score: o.topics.filter((t) => v.topics.includes(t)).length }))
    .filter((x) => x.score > 0)
    .sort((a, b) => b.score - a.score)
    .slice(0, n)
    .map((x) => x.o);
}

/** The next video to watch: the next featured one, else the newest not yet related. */
export function upNext(v: Video): Video {
  const i = featured.findIndex((f) => f.slug === v.slug);
  if (i >= 0 && i + 1 < featured.length) return featured[i + 1];
  return featured.find((f) => f.slug !== v.slug) ?? newest.find((o) => o.slug !== v.slug)!;
}

/** The videos listed for a blog post: its video version first, then related ones. */
export function videosForPost(slug: string): Video[] {
  return (postVideos[slug] ?? []).map((s) => {
    const v = findVideo(s);
    if (!v) throw new Error(`postVideos["${slug}"] names "${s}", which is not in the video library`);
    return v;
  });
}

export const SITE_URL = "https://www.ringpromoter.com";

/** Every keyword with how many videos carry it, most used first. */
export const allTags: { tag: string; count: number }[] = Object.entries(
  videos.reduce<Record<string, number>>((acc, v) => {
    for (const k of v.keywords) acc[k] = (acc[k] ?? 0) + 1;
    return acc;
  }, {}),
)
  .map(([tag, count]) => ({ tag, count }))
  .sort((a, b) => b.count - a.count || a.tag.localeCompare(b.tag));

export function tagHref(tag: string): string {
  return `/videos/?tag=${encodeURIComponent(tag)}#all`;
}

/**
 * How well `v` matches a free-text query: 0 when any word is missing, higher
 * for hits in the title and tags than in the summary. Words match as prefixes
 * of words ("grafan" finds Grafana; "cve" finds CVE-2022-42889).
 */
export function searchScore(v: Video, query: string): number {
  const words = query.toLowerCase().split(/[\s,]+/).filter(Boolean);
  if (!words.length) return 1;
  const fields: [string, number][] = [
    [v.title, 6],
    [v.keywords.join(" | "), 5],
    [v.tagline, 3],
    [[...v.points, ...(v.chapters ?? []).map((c) => c.title)].join(" "), 2],
    [`${v.summary} ${v.note ?? ""} ${v.topics.join(" ")}`, 1],
  ];
  let score = 0;
  for (const w of words) {
    const re = new RegExp(`(^|[^a-z0-9])${w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}`, "i");
    const best = Math.max(0, ...fields.filter(([text]) => re.test(text.toLowerCase())).map(([, wgt]) => wgt));
    if (!best) return 0;
    score += best;
  }
  // A query that is exactly one of the video's tags ranks it first.
  if (v.keywords.includes(query.trim().toLowerCase())) score += 10;
  return score;
}
