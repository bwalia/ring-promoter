"use client";

import { useEffect, useRef, useState } from "react";
import { ChevronDown, Menu, Search, X } from "lucide-react";
import { AppStoreBadge } from "@/components/app-store-badge";
import { RingMark } from "@/components/ring-mark";
import { CONSOLE_URL, SITE_NAV, type NavItem, type NavLink } from "@/components/site-nav";

// One header for every public page. Plain <a> throughout, on purpose: on the
// public site "/" is the landing page but in the Next app it is the console
// route, so client-side <Link> navigation could fetch the wrong page.
/* eslint-disable @next/next/no-html-link-for-pages */

type Current = "home" | "videos" | "compare" | "legal" | "technotes";

function isGroup(i: NavItem): i is Extract<NavItem, { items: NavLink[] }> {
  return "items" in i;
}

function Ext() {
  return <span aria-hidden> ↗</span>;
}

function Dropdown({
  item,
  open,
  onToggle,
  onPick,
}: {
  item: Extract<NavItem, { items: NavLink[] }>;
  open: boolean;
  onToggle: () => void;
  onPick: () => void;
}) {
  return (
    <div className="relative">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={`menu-${item.id}`}
        onClick={onToggle}
        className="flex items-center gap-1 whitespace-nowrap text-[13px] text-neutral-400 transition-colors hover:text-neutral-100 aria-expanded:text-neutral-100"
      >
        {item.label}
        <ChevronDown className={`size-3.5 transition-transform ${open ? "rotate-180" : ""}`} aria-hidden />
      </button>
      {open && (
        <ul
          id={`menu-${item.id}`}
          className="absolute left-1/2 top-full z-50 mt-3 w-72 -translate-x-1/2 rounded-xl border border-white/[0.1] bg-[#0d0d0e]/95 p-1.5 shadow-[0_24px_60px_-20px_rgba(0,0,0,0.9)] backdrop-blur-md"
        >
          {item.items.map((l) => (
            <li key={l.href}>
              <a
                href={l.href}
                onClick={onPick}
                {...(l.external ? { target: "_blank", rel: "noreferrer" } : {})}
                className="block rounded-lg px-3 py-2 transition-colors hover:bg-white/[0.05] focus-visible:bg-white/[0.05]"
              >
                <span className="block text-[13px] font-medium text-neutral-100">
                  {l.label}
                  {l.external && <Ext />}
                </span>
                {l.hint && <span className="mt-0.5 block text-[12px] text-neutral-500">{l.hint}</span>}
              </a>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function VideoSearch({ className = "", autoFocus }: { className?: string; autoFocus?: boolean }) {
  return (
    <form action="/videos/" method="get" role="search" className={`relative ${className}`}>
      <label htmlFor={autoFocus ? "nav-q-m" : "nav-q"} className="sr-only">
        Search videos
      </label>
      <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-neutral-500" aria-hidden />
      <input
        id={autoFocus ? "nav-q-m" : "nav-q"}
        name="q"
        type="search"
        placeholder="Search videos"
        autoFocus={autoFocus}
        className="h-8 w-full rounded-md border border-white/[0.1] bg-white/[0.03] pl-8 pr-2 text-[13px] text-neutral-100 placeholder:text-neutral-500 focus-visible:border-emerald-500/50 focus-visible:outline-none"
      />
    </form>
  );
}

export function SiteHeader({ current, wide = true }: { current: Current; wide?: boolean }) {
  const [open, setOpen] = useState<string | null>(null);
  const [mobile, setMobile] = useState(false);
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setOpen(null);
        setMobile(false);
      }
    };
    const onClick = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(null);
    };
    window.addEventListener("keydown", onKey);
    window.addEventListener("click", onClick);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("click", onClick);
    };
  }, []);

  const active = (href: string) =>
    (current === "videos" && href === "/videos/") ||
    (current === "compare" && href === "/compare/") ||
    (current === "technotes" && href === "/technotes/");

  return (
    <header className="sticky top-0 z-40 border-b border-white/[0.07] bg-[#090909]/85 backdrop-blur-md">
      <div ref={ref} className={`mx-auto flex h-14 items-center justify-between gap-4 px-4 sm:px-6 ${wide ? "max-w-6xl" : "max-w-5xl"}`}>
        <a href="/" className="flex shrink-0 items-center gap-2.5" aria-label="Ring Promoter home">
          <RingMark className="size-6" />
          <span className="whitespace-nowrap font-display text-[15px] font-semibold tracking-tight text-neutral-50">
            Ring Promoter
          </span>
        </a>

        <nav aria-label="Main" className="hidden items-center gap-6 lg:flex">
          {SITE_NAV.map((item) =>
            isGroup(item) ? (
              <Dropdown
                key={item.id}
                item={item}
                open={open === item.id}
                onToggle={() => setOpen((o) => (o === item.id ? null : item.id))}
                onPick={() => setOpen(null)}
              />
            ) : (
              <a
                key={item.href}
                href={item.href}
                aria-current={active(item.href) ? "page" : undefined}
                className="whitespace-nowrap text-[13px] text-neutral-400 transition-colors hover:text-neutral-100 aria-[current=page]:text-neutral-50"
              >
                {item.label}
              </a>
            ),
          )}
        </nav>

        <div className="flex items-center gap-3">
          <VideoSearch className="hidden w-40 xl:block" />
          <AppStoreBadge size="sm" compact className="hidden sm:inline-flex" />
          <a
            href={CONSOLE_URL}
            className="hidden whitespace-nowrap rounded-md bg-neutral-100 px-3 py-1.5 text-[13px] font-medium text-neutral-900 transition-colors hover:bg-white sm:block"
          >
            Open the console
          </a>
          <button
            type="button"
            className="grid size-9 place-items-center rounded-md border border-white/[0.1] text-neutral-200 lg:hidden"
            aria-expanded={mobile}
            aria-controls="mobile-menu"
            aria-label={mobile ? "Close menu" : "Open menu"}
            onClick={() => setMobile((m) => !m)}
          >
            {mobile ? <X className="size-4" /> : <Menu className="size-4" />}
          </button>
        </div>
      </div>

      {mobile && (
        <div id="mobile-menu" className="max-h-[calc(100dvh-3.5rem)] overflow-y-auto border-t border-white/[0.07] bg-[#090909] lg:hidden">
          <div className="mx-auto max-w-6xl space-y-6 px-4 py-5 sm:px-6">
            <VideoSearch autoFocus={false} />
            <ul className="flex flex-wrap gap-x-6 gap-y-2 border-b border-white/[0.07] pb-5">
              {SITE_NAV.filter((i) => !isGroup(i)).map((i) => (
                <li key={(i as NavLink).href}>
                  <a href={(i as NavLink).href} onClick={() => setMobile(false)} className="text-[15px] font-medium text-neutral-50">
                    {i.label}
                  </a>
                </li>
              ))}
            </ul>
            {SITE_NAV.map((item) =>
              isGroup(item) ? (
                <div key={item.id}>
                  <p className="font-mono text-[11px] uppercase tracking-[0.16em] text-neutral-500">{item.label}</p>
                  <ul className="mt-2 grid grid-cols-2 gap-x-4 gap-y-1">
                    {item.items.map((l) => (
                      <li key={l.href}>
                        <a
                          href={l.href}
                          onClick={() => setMobile(false)}
                          {...(l.external ? { target: "_blank", rel: "noreferrer" } : {})}
                          className="block py-1.5 text-[15px] text-neutral-200"
                        >
                          {l.label}
                          {l.external && <Ext />}
                        </a>
                      </li>
                    ))}
                  </ul>
                </div>
              ) : null,
            )}
            <div className="flex flex-wrap items-center gap-3 border-t border-white/[0.07] pt-5">
              <a href={CONSOLE_URL} className="rounded-md bg-neutral-100 px-3 py-1.5 text-[13px] font-medium text-neutral-900">
                Open the console
              </a>
              <AppStoreBadge size="sm" />
            </div>
          </div>
        </div>
      )}
    </header>
  );
}
