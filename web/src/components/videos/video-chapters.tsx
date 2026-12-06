"use client";

import { SEEK_EVENT } from "./video-player";
import { seconds, videoHref, type Video } from "@/lib/videos";

// Each chapter is a real link to ?t=<seconds> (shareable, and works without
// JavaScript); with JavaScript it starts or seeks the player in place.
export function VideoChapters({ video }: { video: Video }) {
  if (!video.chapters?.length) return null;
  return (
    <ol className="divide-y divide-white/[0.06] overflow-hidden rounded-lg border border-white/[0.08]">
      {video.chapters.map((c) => {
        const s = seconds(c.t);
        return (
          <li key={c.t}>
            <a
              href={`${videoHref(video)}${s ? `?t=${s}` : ""}`}
              onClick={(e) => {
                e.preventDefault();
                const p = new URLSearchParams(window.location.search);
                if (s) p.set("t", String(s));
                else p.delete("t");
                const qs = p.toString();
                window.history.replaceState(null, "", `${window.location.pathname}${qs ? `?${qs}` : ""}`);
                window.dispatchEvent(new CustomEvent(SEEK_EVENT, { detail: { seconds: s } }));
                document.getElementById("player")?.scrollIntoView({ block: "center", behavior: "smooth" });
              }}
              className="flex gap-4 px-4 py-2.5 text-sm text-neutral-300 transition-colors hover:bg-white/[0.04] hover:text-neutral-50"
            >
              <span className="w-12 shrink-0 font-mono text-[13px] text-emerald-400">{c.t}</span>
              <span>{c.title}</span>
            </a>
          </li>
        );
      })}
    </ol>
  );
}
