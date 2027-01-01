import sanitizeHtml from "sanitize-html";

/**
 * The public blog at /blog/, read from the OpsAPI CMS (the same one that
 * powers the wslvault.org blog), from the `ringpromoter` workspace.
 *
 * The public site is a static export, so posts are fetched when the site is
 * built. Only OpsAPI's public endpoints are used, so no credential is needed:
 *   GET /api/v2/public/cms/<namespace>/posts            (published posts)
 *   GET /api/v2/public/cms/<namespace>/posts/<slug>     (one post, with HTML)
 *
 * A post published in OpsAPI appears after the next Pages build (on push to
 * main, on the schedule in deploy-pages.yml, or on a manual run). If OpsAPI
 * cannot be reached the build carries on with an empty blog rather than fail.
 */

const DEFAULT_OPSAPI_URL = "https://opsapi.workstation.co.uk";
const DEFAULT_NAMESPACE = "ring-promoter";
const NAMESPACE_PATTERN = /^[a-z0-9][a-z0-9-]{0,62}$/;
const SLUG_PATTERN = /^[a-z0-9][a-z0-9-]{0,199}$/;
const TIMEOUT_MS = 15_000;
const PER_PAGE = 50;
const MAX_PAGES = 20;

export type BlogTag = { name: string; slug: string };

export type BlogPostSummary = {
  slug: string;
  title: string;
  excerpt: string;
  author: string;
  publishedAt: string; // ISO 8601
  readingMinutes: number;
  featuredImage: string | null;
  tags: BlogTag[];
};

export type BlogPost = BlogPostSummary & {
  html: string; // sanitised
  seoTitle: string | null;
  seoDescription: string | null;
};

/** Placeholder route param so the export still builds with no posts. */
export const NO_POST_SLUG = "_";

function baseUrl(): string {
  return (process.env.OPSAPI_URL || DEFAULT_OPSAPI_URL).replace(/\/+$/, "");
}

function namespace(): string {
  const ns = (process.env.OPSAPI_NAMESPACE || DEFAULT_NAMESPACE).trim();
  if (!NAMESPACE_PATTERN.test(ns)) throw new Error(`OPSAPI_NAMESPACE="${ns}" is not a valid namespace slug`);
  return ns;
}

async function cmsGet(path: string): Promise<{ status: number; body: unknown }> {
  const url = `${baseUrl()}/api/v2/public/cms/${encodeURIComponent(namespace())}/${path}`;
  const res = await fetch(url, {
    headers: { accept: "application/json" },
    signal: AbortSignal.timeout(TIMEOUT_MS),
    cache: "force-cache",
  });
  const body = res.headers.get("content-type")?.includes("json") ? await res.json() : null;
  return { status: res.status, body };
}

type RawPost = Record<string, unknown>;

const str = (v: unknown): string => (typeof v === "string" ? v : "");

/** OpsAPI dates look like "2026-12-24 12:48:30.941848" (UTC). */
export function toIso(raw: string): string {
  const m = raw.match(/^(\d{4}-\d{2}-\d{2})[ T](\d{2}:\d{2}:\d{2})/);
  if (m) return `${m[1]}T${m[2]}Z`;
  const d = new Date(raw);
  return Number.isNaN(d.getTime()) ? "" : d.toISOString();
}

function toSummary(p: RawPost): BlogPostSummary | null {
  const slug = str(p.slug);
  const title = str(p.title);
  if (!SLUG_PATTERN.test(slug) || !title) return null;
  const tags = Array.isArray(p.tags)
    ? (p.tags as RawPost[]).map((t) => ({ name: str(t.name), slug: str(t.slug) })).filter((t) => t.name && t.slug)
    : [];
  const image = str(p.featured_image_url);
  return {
    slug,
    title,
    excerpt: str(p.excerpt),
    author: str(p.author_name) || "Ring Promoter",
    publishedAt: toIso(str(p.published_at)),
    readingMinutes: typeof p.reading_minutes === "number" ? p.reading_minutes : 0,
    featuredImage: /^https:\/\//.test(image) ? image : null,
    tags,
  };
}

let cached: Promise<BlogPostSummary[]> | null = null;

/** Every published post, newest first. Empty (with a warning) if OpsAPI fails. */
export function listPosts(): Promise<BlogPostSummary[]> {
  cached ??= (async () => {
    const out: BlogPostSummary[] = [];
    try {
      for (let page = 1; page <= MAX_PAGES; page++) {
        const { status, body } = await cmsGet(`posts?page=${page}&perPage=${PER_PAGE}`);
        if (status !== 200) {
          console.warn(`[blog] OpsAPI posts page ${page} for "${namespace()}" answered ${status}; blog will be empty or partial.`);
          break;
        }
        const b = body as { data?: RawPost[]; meta?: { totalPages?: number } };
        for (const raw of b.data ?? []) {
          const s = toSummary(raw);
          if (s) out.push(s);
        }
        const total = b.meta?.totalPages ?? 1;
        if (page >= total || !(b.data ?? []).length) break;
      }
    } catch (e) {
      console.warn(`[blog] could not read posts from OpsAPI: ${(e as Error).message}`);
    }
    const seen = new Set<string>();
    return out
      .filter((p) => (seen.has(p.slug) ? false : (seen.add(p.slug), true)))
      .sort((a, b) => b.publishedAt.localeCompare(a.publishedAt));
  })();
  return cached;
}

/** One post with its sanitised HTML, or null. */
export async function getPost(slug: string): Promise<BlogPost | null> {
  if (slug === NO_POST_SLUG || !SLUG_PATTERN.test(slug)) return null;
  try {
    const { status, body } = await cmsGet(`posts/${encodeURIComponent(slug)}?count=0`);
    if (status !== 200) return null;
    const raw = ((body as { data?: RawPost })?.data ?? null) as RawPost | null;
    if (!raw) return null;
    const summary = toSummary(raw);
    if (!summary) return null;
    return {
      ...summary,
      html: sanitizePostHtml(str(raw.content_html)),
      seoTitle: str(raw.seo_title) || null,
      seoDescription: str(raw.seo_description) || null,
    };
  } catch (e) {
    console.warn(`[blog] could not read post "${slug}" from OpsAPI: ${(e as Error).message}`);
    return null;
  }
}

const SANITIZE: sanitizeHtml.IOptions = {
  allowedTags: [
    ...sanitizeHtml.defaults.allowedTags,
    "img", "h2", "figure", "figcaption", "picture", "del", "ins", "sup", "sub",
    "details", "summary", "mark", "kbd", "samp",
  ],
  allowedAttributes: {
    a: ["href", "name", "target", "rel", "title"],
    img: ["src", "alt", "title", "width", "height", "loading"],
    pre: ["class"],
    code: ["class"],
    th: ["colspan", "rowspan", "align", "scope"],
    td: ["colspan", "rowspan", "align"],
    ol: ["start", "type"],
    h2: ["id"], h3: ["id"], h4: ["id"],
  },
  allowedSchemes: ["http", "https", "mailto"],
  allowedSchemesByTag: { img: ["https"] },
  allowProtocolRelative: false,
  transformTags: {
    // The page title is the only h1.
    h1: "h2",
    a: (tagName, attribs) => {
      if (attribs.target === "_blank") attribs.rel = "noopener noreferrer";
      else delete attribs.target;
      return { tagName, attribs };
    },
    img: (tagName, attribs) => ({ tagName, attribs: { ...attribs, loading: "lazy" } }),
  },
};

const slugify = (s: string) =>
  s.toLowerCase().replace(/<[^>]+>/g, "").replace(/&[a-z#0-9]+;/g, "").replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 60);

/** Sanitise CMS HTML and give every h2 an id, for the table of contents. */
export function sanitizePostHtml(html: string): string {
  const clean = sanitizeHtml(html, SANITIZE);
  const used = new Set<string>();
  return clean.replace(/<h2(\s+id="([^"]*)")?>([\s\S]*?)<\/h2>/g, (_m, _a, id: string | undefined, inner: string) => {
    let base = id || slugify(inner) || "section";
    let n = 2;
    let unique = base;
    while (used.has(unique)) unique = `${base}-${n++}`;
    used.add(unique);
    base = unique;
    return `<h2 id="${base}">${inner}</h2>`;
  });
}

/** The h2 headings of sanitised HTML, for the table of contents. */
export function headings(html: string): { id: string; text: string }[] {
  return [...html.matchAll(/<h2 id="([^"]+)">([\s\S]*?)<\/h2>/g)].map((m) => ({
    id: m[1],
    text: m[2].replace(/<[^>]+>/g, "").replace(/&amp;/g, "&").replace(/&#39;|&rsquo;/g, "’").replace(/&quot;/g, '"').trim(),
  }));
}
