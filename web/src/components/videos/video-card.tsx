import Link from "next/link";
import { thumbSrc, topicTitle, videoHref, type Video } from "@/lib/videos";

export function VideoCard({ video, isNew }: { video: Video; isNew?: boolean }) {
  return (
    <Link
      href={videoHref(video)}
      className="group flex h-full flex-col overflow-hidden rounded-xl border border-white/[0.08] bg-[#0d0d0e] transition-colors hover:border-emerald-500/40 focus-visible:outline-2 focus-visible:outline-emerald-500"
    >
      <div className="relative aspect-video overflow-hidden bg-black">
        {/* eslint-disable-next-line @next/next/no-img-element -- static export, pre-sized local file */}
        <img
          src={thumbSrc(video)}
          alt=""
          width={1280}
          height={720}
          loading="lazy"
          decoding="async"
          className="size-full object-cover transition-transform duration-500 group-hover:scale-[1.03]"
        />
        <span className="absolute bottom-2 right-2 rounded bg-black/80 px-1.5 py-0.5 font-mono text-[11px] text-neutral-100">
          <span aria-hidden>▶ </span>
          {video.duration}
          <span className="sr-only"> long</span>
        </span>
      </div>
      <div className="flex flex-1 flex-col gap-2 p-4">
        <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
          {isNew && <span className="rounded bg-emerald-500/15 px-1.5 py-px font-medium text-emerald-400">New</span>}
          {video.captions && (
            <span className="rounded border border-white/15 px-1 py-px font-mono text-neutral-300" title="Captions">
              CC<span className="sr-only"> captions</span>
            </span>
          )}
          {video.topics.map((t) => (
            <span key={t} className="text-neutral-500">
              {topicTitle(t)}
            </span>
          ))}
        </div>
        <h3 className="text-[15px] font-semibold leading-snug text-neutral-50 group-hover:text-white">{video.title}</h3>
        <p className="text-sm leading-relaxed text-neutral-400">{video.tagline}</p>
        <p className="flex flex-wrap gap-x-2 font-mono text-[11px] text-neutral-500">
          {video.keywords.slice(0, 3).map((k) => (
            <span key={k}>#{k}</span>
          ))}
        </p>
        <span className="mt-auto pt-1 text-[13px] font-medium text-emerald-400">Watch →</span>
      </div>
    </Link>
  );
}
