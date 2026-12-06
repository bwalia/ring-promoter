"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { Hash, Search, X } from "lucide-react";
import { VideoCard } from "./video-card";
import { allTags, searchScore, seconds, topics, videos, type TopicId, type Video } from "@/lib/videos";

type Length = "any" | "short" | "medium" | "long";
type Sort = "recommended" | "newest" | "shortest" | "longest";

const LENGTHS: { id: Length; title: string; test: (s: number) => boolean }[] = [
  { id: "any", title: "Any length", test: () => true },
  { id: "short", title: "Under 6 minutes", test: (s) => s < 360 },
  { id: "medium", title: "6 to 15 minutes", test: (s) => s >= 360 && s <= 900 },
  { id: "long", title: "Over 15 minutes", test: (s) => s > 900 },
];

// Curated: what people come looking for. Each one is also a tag.
const POPULAR = ["ai crew", "qa gates", "grafana", "rollback", "secrets scanner", "kubernetes"].filter((w) =>
  allTags.some((t) => t.tag === w),
);
const TAGS_SHOWN = 24;

function recommendedOrder(list: Video[]): Video[] {
  return [...list].sort((a, b) => {
    const ra = a.featuredRank ?? Infinity;
    const rb = b.featuredRank ?? Infinity;
    return ra !== rb ? ra - rb : b.uploadDate.localeCompare(a.uploadDate);
  });
}

export function VideoLibrary({ newSlug }: { newSlug?: string }) {
  const [q, setQ] = useState("");
  const [tag, setTag] = useState<string | null>(null);
  const [topic, setTopic] = useState<TopicId | "all">("all");
  const [length, setLength] = useState<Length>("any");
  const [sort, setSort] = useState<Sort>("recommended");
  const [allTagsOpen, setAllTagsOpen] = useState(false);
  const section = useRef<HTMLElement>(null);

  // Shareable state: ?q=…&tag=…&topic=… (read once on load, written on change).
  // Arriving with a search (e.g. from the header's search box) jumps to results.
  useEffect(() => {
    const p = new URLSearchParams(window.location.search);
    const t = p.get("topic");
    const g = p.get("tag")?.toLowerCase();
    /* eslint-disable react-hooks/set-state-in-effect -- one-time sync from the URL after hydration */
    if (p.get("q")) setQ(p.get("q")!);
    if (g && allTags.some((x) => x.tag === g)) setTag(g);
    if (t && topics.some((x) => x.id === t)) setTopic(t as TopicId);
    /* eslint-enable react-hooks/set-state-in-effect */
    if (p.get("q") || g || t) section.current?.scrollIntoView({ block: "start" });
  }, []);
  useEffect(() => {
    const p = new URLSearchParams();
    if (q.trim()) p.set("q", q.trim());
    if (tag) p.set("tag", tag);
    if (topic !== "all") p.set("topic", topic);
    const qs = p.toString();
    window.history.replaceState(null, "", `${window.location.pathname}${qs ? `?${qs}` : ""}${window.location.hash}`);
  }, [q, tag, topic]);

  const list = useMemo(() => {
    const test = LENGTHS.find((l) => l.id === length)!.test;
    const scored = videos
      .filter((v) => (topic === "all" || v.topics.includes(topic)) && (!tag || v.keywords.includes(tag)) && test(seconds(v.duration)))
      .map((v) => ({ v, s: searchScore(v, q) }))
      .filter((x) => x.s > 0);
    if (sort === "newest") return scored.sort((a, b) => b.v.uploadDate.localeCompare(a.v.uploadDate)).map((x) => x.v);
    if (sort === "shortest") return scored.sort((a, b) => seconds(a.v.duration) - seconds(b.v.duration)).map((x) => x.v);
    if (sort === "longest") return scored.sort((a, b) => seconds(b.v.duration) - seconds(a.v.duration)).map((x) => x.v);
    if (q.trim()) return scored.sort((a, b) => b.s - a.s).map((x) => x.v); // best match first
    return recommendedOrder(scored.map((x) => x.v));
  }, [q, tag, topic, length, sort]);

  const filtered = q.trim() !== "" || tag !== null || topic !== "all" || length !== "any";
  const reset = () => {
    setQ("");
    setTag(null);
    setTopic("all");
    setLength("any");
  };
  const shownTags = allTagsOpen ? allTags : allTags.slice(0, TAGS_SHOWN);
  const select =
    "h-10 w-full rounded-md border border-white/[0.12] bg-[#0d0d0e] px-3 text-sm text-neutral-200 focus-visible:outline-2 focus-visible:outline-emerald-500";
  const chip = (on: boolean) =>
    "inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-[13px] transition-colors " +
    (on
      ? "border-emerald-500/60 bg-emerald-500/10 text-emerald-300"
      : "border-white/[0.12] text-neutral-300 hover:border-emerald-500/50 hover:text-emerald-300");

  return (
    <section ref={section} id="all" aria-labelledby="all-h" className="scroll-mt-20 border-b border-white/[0.07]">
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
              placeholder='Try "grafana", "CVE" or "rollback"'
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
              <button key={w} type="button" onClick={() => setQ(w)} className={chip(false)}>
                {w}
              </button>
            ))}
          </div>
        </form>

        <div className="mt-8">
          <h2 className="font-mono text-[11px] uppercase tracking-[0.14em] text-neutral-500">Topics</h2>
          <div className="mt-2 flex flex-wrap gap-2" role="group" aria-label="Topic">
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
        </div>

        <div className="mt-6">
          <h2 id="tags-h" className="font-mono text-[11px] uppercase tracking-[0.14em] text-neutral-500">
            Tags
          </h2>
          <div className="mt-2 flex flex-wrap gap-1.5" role="group" aria-labelledby="tags-h">
            {shownTags.map(({ tag: t, count }) => (
              <button key={t} type="button" aria-pressed={tag === t} onClick={() => setTag((g) => (g === t ? null : t))} className={chip(tag === t)}>
                <Hash className="size-3 opacity-60" aria-hidden />
                {t}
                <span className="font-mono text-[11px] text-neutral-500">{count}</span>
              </button>
            ))}
            {allTags.length > TAGS_SHOWN && (
              <button type="button" onClick={() => setAllTagsOpen((o) => !o)} className="px-2 text-[13px] text-emerald-400 hover:underline">
                {allTagsOpen ? "Fewer tags" : `All ${allTags.length} tags`}
              </button>
            )}
          </div>
        </div>

        <div className="mt-6 grid max-w-xl grid-cols-2 gap-3">
          <label className="font-mono text-[11px] uppercase tracking-[0.14em] text-neutral-500">
            Length
            <select value={length} onChange={(e) => setLength(e.target.value as Length)} className={`${select} mt-1.5`}>
              {LENGTHS.map((l) => (
                <option key={l.id} value={l.id}>
                  {l.title}
                </option>
              ))}
            </select>
          </label>
          <label className="font-mono text-[11px] uppercase tracking-[0.14em] text-neutral-500">
            Sort by
            <select value={sort} onChange={(e) => setSort(e.target.value as Sort)} className={`${select} mt-1.5`}>
              <option value="recommended">{q.trim() ? "Best match" : "Recommended"}</option>
              <option value="newest">Newest</option>
              <option value="shortest">Shortest</option>
              <option value="longest">Longest</option>
            </select>
          </label>
        </div>

        <div className="mt-10 flex flex-wrap items-baseline justify-between gap-x-4 gap-y-2">
          <h2 id="all-h" className="font-display text-xl font-bold tracking-[-0.01em] text-neutral-50">
            {filtered ? "Results" : "All videos"}
          </h2>
          <div className="flex flex-wrap items-center gap-2 text-sm text-neutral-500" aria-live="polite">
            {tag && (
              <button type="button" onClick={() => setTag(null)} className={chip(true)} aria-label={`Remove tag ${tag}`}>
                #{tag} <X className="size-3" aria-hidden />
              </button>
            )}
            <span>
              {list.length} {list.length === 1 ? "video" : "videos"}
            </span>
            {filtered && (
              <button type="button" onClick={reset} className="text-emerald-400 hover:underline">
                Clear all
              </button>
            )}
          </div>
        </div>
        {list.length === 0 ? (
          <p className="mt-6 text-neutral-400">
            No video matches that yet.{" "}
            <button type="button" className="text-emerald-400 underline-offset-4 hover:underline" onClick={reset}>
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
