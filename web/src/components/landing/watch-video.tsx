"use client";

import Link from "next/link";
import { Reveal } from "./reveal";
import { thumbSrc, videoHref, videos } from "@/lib/videos";

const VIDEOS = [
  {
    id: "Bn-wLqOAeMY",
    title: "Release day: the AI crew decides what ships",
    blurb:
      "Seven levels of DevOps, every gate and security scan, and an AI crew deciding which version moves on and which needs scrutiny.",
  },
  {
    id: "IzhvmrwEebE",
    title: "Product overview",
    blurb: "The promotion protocol, live jobs, and the Radar view console.",
  },
] as const;

// Everything else in the library, as small thumbnails under the two players.
const MORE = videos.filter((v) => !VIDEOS.some((f) => f.id === v.youtubeId));

export function WatchVideo() {
  return (
    <section id="watch" className="scroll-mt-20 border-b border-white/[0.07]">
      <div className="mx-auto max-w-6xl px-4 py-12 sm:px-6 sm:py-16">
        <Reveal variant="mask" className="mx-auto max-w-2xl text-center">
          <p className="font-mono text-[11px] uppercase tracking-[0.2em] text-emerald-500/90">
            Videos
          </p>
          <h2 className="mt-3 font-display text-balance text-[length:var(--rp-font-h2)] font-bold tracking-[-0.02em] text-neutral-50">
            See Ring Promoter in action.
          </h2>
          <p className="mt-3 text-pretty text-[length:var(--rp-font-lead)] leading-[1.7] text-neutral-400">
            A release day on a live instance, and a short walkthrough of the
            promotion protocol and the Radar view console.
          </p>
        </Reveal>
        <div className="mt-8 grid gap-6 md:grid-cols-2">
          {VIDEOS.map((v, i) => (
            <Reveal key={v.id} delay={0.1 + i * 0.08}>
              <figure>
                <div className="overflow-hidden rounded-xl border border-white/[0.08] bg-[#0b0b0c] shadow-[0_0_0_1px_rgba(34,197,94,0.08),0_24px_80px_-32px_rgba(0,0,0,0.85)]">
                  <div className="relative aspect-video">
                    <iframe
                      src={`https://www.youtube.com/embed/${v.id}`}
                      title={`Ring Promoter — ${v.title}`}
                      allow="accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture; web-share"
                      allowFullScreen
                      loading="lazy"
                      className="absolute inset-0 size-full"
                    />
                  </div>
                </div>
                <figcaption className="mt-3 px-1">
                  <p className="text-sm font-semibold text-neutral-100">{v.title}</p>
                  <p className="mt-1 text-sm leading-relaxed text-neutral-400">{v.blurb}</p>
                </figcaption>
              </figure>
            </Reveal>
          ))}
        </div>
        <Reveal delay={0.2}>
          <div className="mt-12 flex items-baseline justify-between gap-4">
            <h3 className="text-sm font-semibold text-neutral-100">More videos</h3>
            <Link href="/videos/" className="text-[13px] font-medium text-emerald-400 hover:underline">
              Browse all {videos.length} videos →
            </Link>
          </div>
          <ul className="mt-4 grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-6">
            {MORE.map((v) => (
              <li key={v.slug}>
                <Link href={videoHref(v)} className="group block">
                  <span className="relative block aspect-video overflow-hidden rounded-lg border border-white/[0.08] bg-black">
                    {/* eslint-disable-next-line @next/next/no-img-element -- static export, pre-sized local file */}
                    <img
                      src={thumbSrc(v)}
                      alt=""
                      width={1280}
                      height={720}
                      loading="lazy"
                      decoding="async"
                      className="size-full object-cover transition-transform duration-500 group-hover:scale-[1.04]"
                    />
                    <span className="absolute bottom-1.5 right-1.5 rounded bg-black/80 px-1 py-px font-mono text-[10px] text-neutral-100">
                      {v.duration}
                    </span>
                  </span>
                  <span className="mt-2 block text-[13px] leading-snug text-neutral-300 group-hover:text-neutral-50">
                    {v.title}
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        </Reveal>
      </div>
    </section>
  );
}
