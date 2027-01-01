import { SiteHeader } from "@/components/site-header";
import { VideoFooter } from "@/components/videos/video-chrome";

// Page shell for the public blog: the site-wide header and footer.
export function BlogShell({ children }: { children: React.ReactNode }) {
  return (
    <div className="mk relative min-h-screen overflow-x-clip bg-mk-paper text-[length:var(--rp-font-body)] text-mk-ink-2 antialiased selection:bg-mk-accent/25 selection:text-mk-ink">
      <SiteHeader current="blog" />
      <main>{children}</main>
      <VideoFooter />
    </div>
  );
}

export const blogDate = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" });

export function PostMeta({ author, publishedAt, readingMinutes }: { author: string; publishedAt: string; readingMinutes: number }) {
  return (
    <p className="flex flex-wrap items-center gap-x-2.5 gap-y-1 font-mono text-[12px] text-mk-subtle">
      {publishedAt && <time dateTime={publishedAt}>{blogDate.format(new Date(publishedAt))}</time>}
      <span aria-hidden>·</span>
      <span>{author}</span>
      {readingMinutes > 0 && (
        <>
          <span aria-hidden>·</span>
          <span>{readingMinutes} min read</span>
        </>
      )}
    </p>
  );
}
