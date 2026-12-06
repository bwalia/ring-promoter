import Link from "next/link";
import { RingMark } from "@/components/ring-mark";
import { SponsoredBy } from "@/components/sponsored-by";
import { publicSitePage } from "@/lib/public-site";

const GITHUB = "https://github.com/bwalia/ring-promoter";

// Header and footer for the public video pages, matching the landing page.
// Links home are plain <a> on purpose: on the public site "/" is the landing
// page, but in the Next app it is the console route, so a client-side <Link>
// would fetch the wrong page's payload. A full page load gets the right one.
export function VideoHeader() {
  return (
    <header className="sticky top-0 z-40 border-b border-white/[0.07] bg-[#090909]/85 backdrop-blur-md">
      <div className="mx-auto flex h-14 max-w-6xl items-center justify-between px-4 sm:px-6">
        {/* eslint-disable-next-line @next/next/no-html-link-for-pages -- see the note above */}
        <a href="/" className="flex items-center gap-2.5">
          <RingMark className="size-6" />
          <span className="whitespace-nowrap font-display text-[15px] font-semibold tracking-tight text-neutral-50">
            Ring Promoter
          </span>
        </a>
        <nav aria-label="Site" className="flex items-center gap-5 text-[13px]">
          <Link href="/videos/" className="text-neutral-100">
            Videos
          </Link>
          {/* eslint-disable-next-line @next/next/no-html-link-for-pages -- see the note above */}
          <a href="/#protocol" className="hidden text-neutral-400 transition-colors hover:text-neutral-100 sm:block">
            How it works
          </a>
          <a href="/compare/" className="hidden text-neutral-400 transition-colors hover:text-neutral-100 sm:block">
            Compare
          </a>
          <a href={GITHUB} target="_blank" rel="noreferrer" className="text-neutral-400 transition-colors hover:text-neutral-100">
            GitHub ↗
          </a>
        </nav>
      </div>
    </header>
  );
}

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
      <VideoHeader />
      <main>{children}</main>
      <VideoFooter />
    </div>
  );
}
