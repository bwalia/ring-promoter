"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { Play } from "lucide-react";
import { thumbSrc, type Video } from "@/lib/videos";

export const SEEK_EVENT = "rp:video-seek";

// Click-to-play: shows the local thumbnail and loads YouTube (the no-cookie
// domain) only when someone presses play. A chapter link or ?t=<seconds>
// starts the player there; once it is playing, chapters seek it in place.
export function VideoPlayer({ video }: { video: Video }) {
  const [start, setStart] = useState<number | null>(null);
  const frame = useRef<HTMLIFrameElement>(null);

  const seek = useCallback(
    (s: number) => {
      if (start === null) return setStart(s);
      const post = (func: string, args: unknown[]) =>
        frame.current?.contentWindow?.postMessage(JSON.stringify({ event: "command", func, args }), "*");
      post("seekTo", [s, true]);
      post("playVideo", []);
    },
    [start],
  );

  useEffect(() => {
    const t = Number(new URLSearchParams(window.location.search).get("t"));
    // eslint-disable-next-line react-hooks/set-state-in-effect -- one-time sync from the URL after hydration
    if (Number.isFinite(t) && t > 0) setStart(t);
  }, []);
  useEffect(() => {
    const on = (e: Event) => seek((e as CustomEvent<{ seconds: number }>).detail.seconds);
    window.addEventListener(SEEK_EVENT, on);
    return () => window.removeEventListener(SEEK_EVENT, on);
  }, [seek]);

  return (
    <div
      id="player"
      className="overflow-hidden rounded-xl border border-white/[0.08] bg-black shadow-[0_0_0_1px_rgba(34,197,94,0.08),0_24px_80px_-32px_rgba(0,0,0,0.85)]"
    >
      <div className="relative aspect-video">
        {start === null ? (
          <button
            type="button"
            onClick={() => setStart(0)}
            className="group absolute inset-0 size-full"
            aria-label={`Play: ${video.title} (${video.duration})`}
          >
            {/* eslint-disable-next-line @next/next/no-img-element -- static export, pre-sized local file */}
            <img src={thumbSrc(video)} alt="" width={1280} height={720} className="size-full object-cover" />
            <span className="absolute inset-0 grid place-items-center bg-black/10 transition-colors group-hover:bg-black/25">
              <span className="grid size-16 place-items-center rounded-full bg-emerald-500 text-black shadow-lg transition-transform group-hover:scale-105 sm:size-20">
                <Play className="ml-1 size-7 fill-current sm:size-8" aria-hidden />
              </span>
            </span>
          </button>
        ) : (
          <iframe
            ref={frame}
            src={`https://www.youtube-nocookie.com/embed/${video.youtubeId}?autoplay=1&rel=0&enablejsapi=1&cc_lang_pref=en${start ? `&start=${Math.floor(start)}` : ""}`}
            title={`Ring Promoter — ${video.title}`}
            allow="accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture; web-share"
            allowFullScreen
            className="absolute inset-0 size-full"
          />
        )}
      </div>
    </div>
  );
}
