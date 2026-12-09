"use client";

import { useState } from "react";
import { Check, Link2 } from "lucide-react";

export function VideoShare({ url, title, youtubeId }: { url: string; title: string; youtubeId: string }) {
  const [copied, setCopied] = useState(false);
  const enc = encodeURIComponent;
  const link =
    "inline-flex h-9 items-center gap-1.5 rounded-md border border-mk-ink/[0.12] px-3 text-[13px] text-mk-ink-2 transition-colors hover:border-mk-accent/50 hover:text-mk-ink";
  return (
    <div className="flex flex-wrap gap-2">
      <button
        type="button"
        className={link}
        onClick={() =>
          navigator.clipboard.writeText(url).then(() => {
            setCopied(true);
            setTimeout(() => setCopied(false), 2000);
          })
        }
      >
        {copied ? <Check className="size-3.5 text-mk-accent-text" aria-hidden /> : <Link2 className="size-3.5" aria-hidden />}
        {copied ? "Link copied" : "Copy link"}
      </button>
      <a className={link} target="_blank" rel="noreferrer" href={`https://www.linkedin.com/sharing/share-offsite/?url=${enc(url)}`}>
        LinkedIn ↗
      </a>
      <a className={link} target="_blank" rel="noreferrer" href={`https://x.com/intent/post?url=${enc(url)}&text=${enc(title)}`}>
        X ↗
      </a>
      <a className={link} target="_blank" rel="noreferrer" href={`https://youtu.be/${youtubeId}`}>
        Watch on YouTube ↗
      </a>
    </div>
  );
}
