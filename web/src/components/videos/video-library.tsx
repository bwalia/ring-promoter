"use client";

import { useEffect, useMemo, useState } from "react";
import { Search, X } from "lucide-react";
import { VideoCard } from "./video-card";
import { seconds, topics, videos, type TopicId, type Video } from "@/lib/videos";

type Length = "any" | "short" | "medium" | "long";
type Sort = "recommended" | "newest" | "shortest" | "longest";

const LENGTHS: { id: Length; title: string; test: (s: number) => boolean }[] = [
  { id: "any", title: "Any length", test: () => true },
  { id: "short", title: "Under 6 minutes", test: (s) => s < 360 },
  { id: "medium", title: "6 to 15 minutes", test: (s) => s >= 360 && s <= 900 },
  { id: "long", title: "Over 15 minutes", test: (s) => s > 900 },
];

const POPULAR = ["AI crew", "secrets", "QA gates", "rollback", "Orbit", "Kubernetes"];

function haystack(v: Video): string {
  return [v.title, v.tagline, v.summary, ...v.points, ...(v.chapters ?? []).map((c) => c.title), ...v.topics]
    .join(" ")
    .toLowerCase();
}

/** Every word of the query must appear somewhere in the video's text. */
function matches(v: Video, q: string): boolean {
  const h = haystack(v);
  return q
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)
    .every((w) => h.includes(w));
}

function recommendedOrder(list: Video[]): Video[] {
  return [...list].sort((a, b) => {
    const ra = a.featuredRank ?? Infinity;
    const rb = b.featuredRank ?? Infinity;
    return ra !== rb ? ra - rb : b.uploadDate.localeCompare(a.uploadDate);
  });
}

export function VideoLibrary({ newSlug }: { newSlug?: string }) {
  const [q, setQ] = useState("");
  const [topic, setTopic] = useState<TopicId | "all">("all");
  const [length, setLength] = useState<Length>("any");
  const [sort, setSort] = useState<Sort>("recommended");

  // Shareable state: ?q=…&topic=… (read once on load, written on change).
  useEffect(() => {
    const p = new URLSearchParams(window.location.search);
    const t = p.get("topic");
    /* eslint-disable react-hooks/set-state-in-effect -- one-time sync from the URL after hydration */
    if (p.get("q")) setQ(p.get("q")!);
    if (t && topics.some((x) => x.id === t)) setTopic(t as TopicId);
    /* eslint-enable react-hooks/set-state-in-effect */
  }, []);
  useEffect(() => {
    const p = new URLSearchParams();
    if (q.trim()) p.set("q", q.trim());
    if (topic !== "all") p.set("topic", topic);
    const qs = p.toString();
    window.history.replaceState(null, "", `${window.location.pathname}${qs ? `?${qs}` : ""}${window.location.hash}`);
  }, [q, topic]);

  const list = useMemo(() => {
    const test = LENGTHS.find((l) => l.id === length)!.test;
    const out = videos.filter(
      (v) => (topic === "all" || v.topics.includes(topic)) && test(seconds(v.duration)) && matches(v, q),
    );
    if (sort === "newest") return out.sort((a, b) => b.uploadDate.localeCompare(a.uploadDate));
    if (sort === "shortest") return out.sort((a, b) => seconds(a.duration) - seconds(b.duration));
    if (sort === "longest") return out.sort((a, b) => seconds(b.duration) - seconds(a.duration));
    return recommendedOrder(out);
  }, [q, topic, length, sort]);

  const filtered = q.trim() !== "" || topic !== "all" || length !== "any";
  const select =
    "h-10 w-full rounded-md border border-white/[0.12] bg-[#0d0d0e] px-3 text-sm text-neutral-200 focus-visible:outline-2 focus-visible:outline-emerald-500";

  return (
    <section id="all" aria-labelledby="all-h" className="scroll-mt-20 border-b border-white/[0.07]">
      <div className="mx-auto max-w-6xl px-4 py-12 sm:px-6 sm:py-16">
        <form role="search" onSubmit={(e) => e.preventDefault()} className="max-w-2xl">
          <label htmlFor="video-q" className="text-sm font-medium text-neutral-200">
            Search the video library
          </label>
          <div className="relative mt-2">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-neutral-500" aria-hidden />
            <input
              id="video-q"
              type="search"
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder='Try "secrets" or "rollback"'
              className="h-11 w-full rounded-md border border-white/[0.12] bg-[#0d0d0e] pl-9 pr-9 text-[15px] text-neutral-100 placeholder:text-neutral-500 focus-visible:outline-2 focus-visible:outline-emerald-500"
            />
            {q && (
              <button
                type="button"
                onClick={() => setQ("")}
                aria-label="Clear search"
                className="absolute right-2 top-1/2 -translate-y-1/2 rounded p-1 text-neutral-400 hover:text-neutral-100"
              >
                <X className="size-4" />
              </button>
            )}
          </div>
          <div className="mt-3 flex flex-wrap items-center gap-2 text-[13px]">
            <span className="text-neutral-500">Popular:</span>
            {POPULAR.map((w) => (
              <button
                key={w}
                type="button"
                onClick={() => setQ(w)}
                className="rounded-full border border-white/[0.12] px-2.5 py-0.5 text-neutral-300 transition-colors hover:border-emerald-500/50 hover:text-emerald-300"
              >
                {w}
              </button>
            ))}
          </div>
        </form>

        <div className="mt-8 flex flex-wrap gap-2" role="group" aria-label="Topic">
          {[{ id: "all" as const, title: "All topics" }, ...topics].map((t) => (
            <button
              key={t.id}
              type="button"
              aria-pressed={topic === t.id}
              onClick={() => setTopic(t.id)}
              className={
                "rounded-md border px-3 py-1.5 text-[13px] transition-colors " +
                (topic === t.id
                  ? "border-emerald-500/60 bg-emerald-500/10 text-emerald-300"
                  : "border-white/[0.1] text-neutral-400 hover:text-neutral-100")
              }
            >
              {t.title}
            </button>
          ))}
        </div>
        <div className="mt-4 grid max-w-xl grid-cols-2 gap-3">
          <label className="text-[11px] font-mono uppercase tracking-[0.14em] text-neutral-500">
            Length
            <select value={length} onChange={(e) => setLength(e.target.value as Length)} className={`${select} mt-1.5`}>
              {LENGTHS.map((l) => (
                <option key={l.id} value={l.id}>
                  {l.title}
                </option>
              ))}
            </select>
          </label>
          <label className="text-[11px] font-mono uppercase tracking-[0.14em] text-neutral-500">
            Sort by
            <select value={sort} onChange={(e) => setSort(e.target.value as Sort)} className={`${select} mt-1.5`}>
              <option value="recommended">Recommended</option>
              <option value="newest">Newest</option>
              <option value="shortest">Shortest</option>
              <option value="longest">Longest</option>
            </select>
          </label>
        </div>

        <div className="mt-10 flex items-baseline justify-between gap-4">
          <h2 id="all-h" className="font-display text-xl font-bold tracking-[-0.01em] text-neutral-50">
            {filtered ? "Results" : "All videos"}
          </h2>
          <p className="text-sm text-neutral-500" aria-live="polite">
            {list.length} {list.length === 1 ? "video" : "videos"}
          </p>
        </div>
        {list.length === 0 ? (
          <p className="mt-6 text-neutral-400">
            No video matches that yet.{" "}
            <button
              type="button"
              className="text-emerald-400 underline-offset-4 hover:underline"
              onClick={() => {
                setQ("");
                setTopic("all");
                setLength("any");
              }}
            >
              Show all videos
            </button>
          </p>
        ) : (
          <ul className="mt-6 grid gap-5 sm:grid-cols-2 lg:grid-cols-3">
            {list.map((v) => (
              <li key={v.slug}>
                <VideoCard video={v} isNew={v.slug === newSlug} />
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  );
}
