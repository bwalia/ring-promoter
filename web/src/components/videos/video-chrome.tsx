import Link from "next/link";
import { RingMark } from "@/components/ring-mark";
import { SiteHeader } from "@/components/site-header";
import { SponsoredBy } from "@/components/sponsored-by";
import { publicSitePage } from "@/lib/public-site";


// Footer and page shell for the public video pages; the header is the
// site-wide SiteHeader.
export function VideoFooter() {
  return (
    <footer className="border-t border-white/[0.07]">
      <div className="mx-auto flex max-w-6xl flex-col gap-4 px-4 py-10 sm:flex-row sm:items-center sm:justify-between sm:px-6">
        <div className="flex items-center gap-2.5">
          <RingMark className="size-4" />
          <span className="text-sm text-neutral-400">Ring Promoter — a control plane for release promotion</span>
        </div>
        <div className="flex flex-wrap items-center gap-x-6 gap-y-2 text-[13px] text-neutral-500">
          <span className="font-mono text-xs">int → test → acc → prod</span>
          <Link href={publicSitePage("/support")} className="transition-colors hover:text-neutral-200">Support</Link>
          <Link href={publicSitePage("/privacy")} className="transition-colors hover:text-neutral-200">Privacy</Link>
          <Link href={publicSitePage("/terms")} className="transition-colors hover:text-neutral-200">Terms</Link>
          <a href="https://www.youtube.com/@balinderwalia" target="_blank" rel="noreferrer" className="transition-colors hover:text-neutral-200">
            YouTube ↗
          </a>
        </div>
      </div>
      <div className="mx-auto max-w-6xl px-4 pb-8 sm:px-6">
        <SponsoredBy className="text-neutral-500" linkClassName="text-neutral-300 hover:text-neutral-100" />
      </div>
    </footer>
  );
}

export function VideoShell({ children }: { children: React.ReactNode }) {
  return (
    <div className="relative min-h-screen overflow-x-clip bg-[#090909] text-[length:var(--rp-font-body)] text-neutral-300 antialiased selection:bg-emerald-500/25 selection:text-white">
      <SiteHeader current="videos" />
      <main>{children}</main>
      <VideoFooter />
    </div>
  );
}
