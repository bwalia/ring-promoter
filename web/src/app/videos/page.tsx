import type { Metadata } from "next";
import { VideoShell } from "@/components/videos/video-chrome";
import { VideoCard } from "@/components/videos/video-card";
import { VideoLibrary } from "@/components/videos/video-library";
import { featured, newest, SITE_URL, thumbSrc, topics, videos } from "@/lib/videos";

export const metadata: Metadata = {
  title: "Videos — Ring Promoter",
  description:
    "Watch Ring Promoter promote real releases through int → test → acc → prod: the AI crew, health and QA gates, security checkpoints, the Radar, Orbit and Lanes views. Search every video.",
  alternates: { canonical: `${SITE_URL}/videos/` },
  openGraph: {
    title: "Ring Promoter videos",
    url: `${SITE_URL}/videos/`,
    images: [{ url: `${SITE_URL}${thumbSrc(newest[0])}`, width: 1280, height: 720 }],
  },
};

const useCases = videos.filter((v) => v.topics.includes("use-cases"));

const totalMinutes = Math.round(
  videos.reduce((n, v) => n + v.duration.split(":").reduce((a, p) => a * 60 + Number(p), 0), 0) / 60,
);

export default function VideosPage() {
  return (
    <VideoShell>
      <section className="relative border-b border-mk-ink/[0.07]">
        <div
          aria-hidden
          className="pointer-events-none absolute inset-0 bg-[radial-gradient(60%_80%_at_20%_0%,rgba(16,185,129,0.12),transparent_70%)]"
        />
        <div className="relative mx-auto max-w-6xl px-4 py-14 sm:px-6 sm:py-20">
          <p className="font-mono text-[11px] uppercase tracking-[0.2em] text-mk-accent-text/90">Video library</p>
          <h1 className="mt-4 max-w-3xl font-display text-balance text-[clamp(2.1rem,5vw,3.6rem)] font-bold leading-[1.05] tracking-[-0.03em] text-mk-ink">
            Watch Ring Promoter work
          </h1>
          <p className="mt-5 max-w-2xl text-pretty text-[length:var(--rp-font-lead)] leading-[1.7] text-mk-muted">
            {`${videos.length} videos, about ${totalMinutes} minutes in all, of real releases moving through int → test → acc → prod: health gates, QA gates, security checkpoints and the AI crew. Find one by topic, or by a word you’d search for.`}
          </p>
          <div className="mt-7 flex flex-wrap gap-3">
            <a
              href="#all"
              className="mk-cta px-4 py-2 text-sm"
            >
              Search the library
            </a>
            <a
              href={`/videos/${newest[0].slug}/`}
              className="rounded-md border border-mk-ink/[0.14] px-4 py-2 text-sm font-medium text-mk-ink-2 transition-colors hover:border-mk-ink/30"
            >
              Newest: {newest[0].title.split(":")[0]} →
            </a>
          </div>
        </div>
      </section>

      <section aria-labelledby="start-h" className="border-b border-mk-ink/[0.07]">
        <div className="mx-auto max-w-6xl px-4 py-12 sm:px-6 sm:py-16">
          <h2 id="start-h" className="font-display text-2xl font-bold tracking-[-0.02em] text-mk-ink">
            Start here
          </h2>
          <p className="mt-2 max-w-2xl text-mk-muted">
            The four we&rsquo;d show you first: a release day with the AI crew, the quick introduction, QA gates before
            production, and the full int → prod demo.
          </p>
          <ul className="mt-8 grid gap-5 sm:grid-cols-2 lg:grid-cols-4">
            {featured.slice(0, 4).map((v) => (
              <li key={v.slug}>
                <VideoCard video={v} isNew={v.slug === newest[0].slug} />
              </li>
            ))}
          </ul>
        </div>
      </section>

      <section aria-labelledby="uses-h" className="border-b border-mk-ink/[0.07]">
        <div className="mx-auto max-w-6xl px-4 py-12 sm:px-6 sm:py-16">
          <h2 id="uses-h" className="font-display text-2xl font-bold tracking-[-0.02em] text-mk-ink">
            Use cases
          </h2>
          <p className="mt-2 max-w-2xl text-mk-muted">
            Short videos of everyday jobs, start to finish, filmed on the live training instance. Each is about two
            minutes.
          </p>
          <ul className="mt-8 grid gap-5 sm:grid-cols-2 lg:grid-cols-3">
            {useCases.map((v) => (
              <li key={v.slug}>
                <VideoCard video={v} isNew={v.uploadDate === newest[0].uploadDate} />
              </li>
            ))}
          </ul>
        </div>
      </section>

      <section aria-labelledby="topics-h" className="border-b border-mk-ink/[0.07] bg-mk-ink/[0.015]">
        <div className="mx-auto max-w-6xl px-4 py-12 sm:px-6 sm:py-16">
          <h2 id="topics-h" className="font-display text-2xl font-bold tracking-[-0.02em] text-mk-ink">
            Browse by topic
          </h2>
          <ul className="mt-8 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {topics.map((t) => {
              const n = videos.filter((v) => v.topics.includes(t.id)).length;
              return (
                <li key={t.id}>
                  {/* A full page load, so the library reads ?topic= on arrival. */}
                  <a
                    href={`/videos/?topic=${t.id}#all`}
                    className="flex h-full flex-col rounded-xl border border-mk-ink/[0.08] bg-mk-card p-4 transition-colors hover:border-mk-accent/40"
                  >
                    <span className="text-[15px] font-semibold text-mk-ink">{t.title}</span>
                    <span className="mt-1.5 text-sm leading-relaxed text-mk-muted">{t.lead}</span>
                    <span className="mt-auto pt-3 font-mono text-[12px] text-mk-accent-text">
                      {n} {n === 1 ? "video" : "videos"} →
                    </span>
                  </a>
                </li>
              );
            })}
          </ul>
        </div>
      </section>

      <VideoLibrary newSlug={newest[0].slug} />

      <section>
        <div className="mx-auto flex max-w-6xl flex-col gap-6 px-4 py-14 sm:flex-row sm:items-center sm:justify-between sm:px-6">
          <div>
            <h2 className="font-display text-xl font-bold text-mk-ink">Want to see it on your own releases?</h2>
            <p className="mt-2 max-w-xl text-mk-muted">
              Ring Promoter is one Go binary. Point it at your apps in YAML and the first promotion takes minutes.
            </p>
          </div>
          <div className="flex flex-wrap gap-3">
            <a
              href="https://www.youtube.com/@balinderwalia"
              target="_blank"
              rel="noreferrer"
              className="rounded-md border border-mk-ink/[0.14] px-4 py-2 text-sm font-medium text-mk-ink-2 transition-colors hover:border-mk-ink/30"
            >
              Subscribe on YouTube ↗
            </a>
            <a
              href="https://github.com/bwalia/ring-promoter"
              target="_blank"
              rel="noreferrer"
              className="mk-ghost px-4 py-2 text-sm"
            >
              Get it on GitHub ↗
            </a>
          </div>
        </div>
      </section>
    </VideoShell>
  );
}
