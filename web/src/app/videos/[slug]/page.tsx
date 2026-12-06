import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { VideoShell } from "@/components/videos/video-chrome";
import { VideoCard } from "@/components/videos/video-card";
import { VideoChapters } from "@/components/videos/video-chapters";
import { VideoPlayer } from "@/components/videos/video-player";
import { VideoShare } from "@/components/videos/video-share";
import {
  findVideo,
  isoDuration,
  related,
  seconds,
  SITE_URL,
  tagHref,
  thumbSrc,
  topicTitle,
  upNext,
  videoHref,
  videos,
  type Video,
} from "@/lib/videos";

export const dynamicParams = false;

export function generateStaticParams() {
  return videos.map((v) => ({ slug: v.slug }));
}

export async function generateMetadata({ params }: { params: Promise<{ slug: string }> }): Promise<Metadata> {
  const v = findVideo((await params).slug);
  if (!v) return {};
  const url = `${SITE_URL}${videoHref(v)}`;
  const image = `${SITE_URL}${thumbSrc(v)}`;
  return {
    title: `${v.title} — Ring Promoter videos`,
    description: v.tagline,
    alternates: { canonical: url },
    openGraph: {
      type: "video.other",
      title: v.title,
      description: v.tagline,
      url,
      images: [{ url: image, width: 1280, height: 720, alt: v.title }],
      videos: [{ url: `https://www.youtube.com/embed/${v.youtubeId}`, width: 1280, height: 720 }],
    },
    twitter: { card: "summary_large_image", title: v.title, description: v.tagline, images: [image] },
  };
}

const dateFmt = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "long", year: "numeric" });

function structuredData(v: Video) {
  const url = `${SITE_URL}${videoHref(v)}`;
  const total = seconds(v.duration);
  return {
    "@context": "https://schema.org",
    "@type": "VideoObject",
    name: v.title,
    description: v.summary,
    keywords: v.keywords.join(", "),
    thumbnailUrl: `${SITE_URL}${thumbSrc(v)}`,
    uploadDate: v.uploadDate,
    duration: isoDuration(total),
    inLanguage: "en-GB",
    contentUrl: `https://youtu.be/${v.youtubeId}`,
    embedUrl: `https://www.youtube-nocookie.com/embed/${v.youtubeId}`,
    publisher: { "@type": "Organization", name: "Ring Promoter", url: SITE_URL },
    ...(v.chapters?.length
      ? {
          hasPart: v.chapters.map((c, i, all) => ({
            "@type": "Clip",
            name: c.title,
            startOffset: seconds(c.t),
            endOffset: i + 1 < all.length ? seconds(all[i + 1].t) : total,
            url: `${url}?t=${seconds(c.t)}`,
          })),
        }
      : {}),
  };
}

export default async function VideoPage({ params }: { params: Promise<{ slug: string }> }) {
  const v = findVideo((await params).slug);
  if (!v) notFound();
  const next = upNext(v);
  const more = related(v).filter((o) => o.slug !== next.slug);
  const url = `${SITE_URL}${videoHref(v)}`;

  return (
    <VideoShell>
      <script
        type="application/ld+json"
        // Escaped so a "</script>" in any text cannot end the tag early.
        dangerouslySetInnerHTML={{ __html: JSON.stringify(structuredData(v)).replace(/</g, "\\u003c") }}
      />
      <article className="mx-auto max-w-6xl px-4 py-8 sm:px-6 sm:py-12">
        <nav aria-label="Breadcrumb" className="text-[13px] text-neutral-500">
          <Link href="/videos/" className="transition-colors hover:text-neutral-200">
            Videos
          </Link>
          <span aria-hidden> / </span>
          <span className="text-neutral-400">{topicTitle(v.topics[0])}</span>
        </nav>
        <h1 className="mt-3 max-w-4xl font-display text-balance text-[clamp(1.6rem,3.6vw,2.6rem)] font-bold leading-[1.1] tracking-[-0.02em] text-neutral-50">
          {v.title}
        </h1>
        <p className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-[13px] text-neutral-500">
          <span className="font-mono text-neutral-300">{v.duration}</span>
          <span aria-hidden>·</span>
          <time dateTime={v.uploadDate}>{dateFmt.format(new Date(v.uploadDate))}</time>
          {v.captions && (
            <>
              <span aria-hidden>·</span>
              <span>Captions</span>
            </>
          )}
          {v.chapters?.length ? (
            <>
              <span aria-hidden>·</span>
              <span>{v.chapters.length} chapters</span>
            </>
          ) : null}
        </p>

        <div className="mt-6 grid gap-8 lg:grid-cols-[minmax(0,1fr)_320px]">
          <div className="min-w-0">
            <VideoPlayer video={v} />
            <div className="mt-4">
              <VideoShare url={url} title={v.title} youtubeId={v.youtubeId} />
            </div>

            <section aria-labelledby="about-h" className="mt-10">
              <h2 id="about-h" className="font-display text-lg font-bold text-neutral-50">
                About this video
              </h2>
              <p className="mt-3 max-w-3xl leading-[1.75] text-neutral-300">{v.summary}</p>
              <h3 className="mt-7 text-sm font-semibold text-neutral-100">What you&rsquo;ll see</h3>
              <ul className="mt-3 max-w-3xl space-y-2">
                {v.points.map((p) => (
                  <li key={p} className="flex gap-3 text-[15px] leading-relaxed text-neutral-300">
                    <span aria-hidden className="mt-2.5 size-1.5 shrink-0 rounded-full bg-emerald-500" />
                    {p}
                  </li>
                ))}
              </ul>
              {v.note && (
                <p className="mt-6 max-w-3xl rounded-lg border border-white/[0.08] bg-white/[0.02] px-4 py-3 text-sm leading-relaxed text-neutral-400">
                  {v.note}
                </p>
              )}
              <h3 className="mt-7 text-sm font-semibold text-neutral-100">Tags</h3>
              <ul className="mt-3 flex flex-wrap gap-1.5">
                {v.keywords.map((k) => (
                  <li key={k}>
                    <a
                      href={tagHref(k)}
                      className="inline-block rounded-full border border-white/[0.12] px-2.5 py-0.5 text-[13px] text-neutral-300 transition-colors hover:border-emerald-500/50 hover:text-emerald-300"
                    >
                      #{k}
                    </a>
                  </li>
                ))}
              </ul>
              <p className="mt-6 flex flex-wrap gap-2">
                {v.topics.map((t) => (
                  <a
                    key={t}
                    href={`/videos/?topic=${t}#all`}
                    className="rounded-full border border-white/[0.12] px-2.5 py-0.5 text-[13px] text-neutral-300 transition-colors hover:border-emerald-500/50 hover:text-emerald-300"
                  >
                    {topicTitle(t)}
                  </a>
                ))}
              </p>
            </section>
          </div>

          <aside className="space-y-8">
            {v.chapters?.length ? (
              <section aria-labelledby="chapters-h">
                <h2 id="chapters-h" className="mb-3 text-sm font-semibold text-neutral-100">
                  Chapters
                </h2>
                <VideoChapters video={v} />
              </section>
            ) : null}
            <section aria-labelledby="next-h">
              <h2 id="next-h" className="mb-3 text-sm font-semibold text-neutral-100">
                Up next
              </h2>
              <VideoCard video={next} />
            </section>
          </aside>
        </div>

        {more.length > 0 && (
          <section aria-labelledby="more-h" className="mt-16 border-t border-white/[0.07] pt-10">
            <div className="flex items-baseline justify-between">
              <h2 id="more-h" className="font-display text-xl font-bold text-neutral-50">
                More like this
              </h2>
              <Link href="/videos/" className="text-[13px] text-emerald-400 hover:underline">
                All {videos.length} videos →
              </Link>
            </div>
            <ul className="mt-6 grid gap-5 sm:grid-cols-2 lg:grid-cols-3">
              {more.map((o) => (
                <li key={o.slug}>
                  <VideoCard video={o} />
                </li>
              ))}
            </ul>
          </section>
        )}
      </article>
    </VideoShell>
  );
}
