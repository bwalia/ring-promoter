// The landing page is one journey, in the order a visitor evaluates a
// release tool: why → how → what decides → where people stay in charge →
// daily use → fit → proof. The Product menu (site-nav.ts) follows it too.

export const JOURNEY = [
  { n: "01", id: "why", title: "Why rings", hint: "Earn production, don't bet on it" },
  { n: "02", id: "protocol", title: "How a release travels", hint: "One ring at a time, health-gated" },
  { n: "03", id: "gates", title: "The gates that decide", hint: "Evidence, policy and an AI crew" },
  { n: "04", id: "gate", title: "Production stays human", hint: "Sign-off, password, instant rollback" },
  { n: "05", id: "live-ops", title: "Run it day to day", hint: "Live jobs, history, the app" },
  { n: "06", id: "deployers", title: "Fits your stack", hint: "Kubernetes, VMs, one YAML file" },
  { n: "07", id: "watch", title: "See it, then start", hint: "Videos, releases, FAQ" },
] as const;

export type ChapterId = (typeof JOURNEY)[number]["id"];

/** The seven chapters under the hero: the whole page at a glance. */
export function JourneyStrip() {
  return (
    <nav aria-label="The tour" className="border-b border-white/[0.07]">
      <ol className="mx-auto grid max-w-6xl grid-cols-2 gap-px px-4 py-6 sm:grid-cols-4 sm:px-6 lg:grid-cols-7">
        {JOURNEY.map((c) => (
          <li key={c.id}>
            <a href={`#ch-${c.id}`} className="group block rounded-lg p-3 transition-colors hover:bg-white/[0.04]">
              <span className="font-mono text-[11px] text-emerald-500/90">{c.n}</span>
              <span className="mt-1 block text-[13px] font-semibold leading-snug text-neutral-100 group-hover:text-white">{c.title}</span>
              <span className="mt-0.5 block text-[12px] leading-snug text-neutral-500">{c.hint}</span>
            </a>
          </li>
        ))}
      </ol>
    </nav>
  );
}

/**
 * A chapter marker above a group of sections: "02 / 07 · How a release
 * travels". The marker is #ch-<id> (the strip and "next" link here); the
 * sections keep their own ids, which the site menu links to.
 */
export function Chapter({ id }: { id: ChapterId }) {
  const i = JOURNEY.findIndex((c) => c.id === id);
  const c = JOURNEY[i];
  return (
    <div id={`ch-${id}`} className="scroll-mt-16">
      <div className="mx-auto flex max-w-6xl items-center gap-4 px-4 pt-14 sm:px-6">
        <span className="font-mono text-[11px] uppercase tracking-[0.2em] text-emerald-500/90">
          {c.n} / {String(JOURNEY.length).padStart(2, "0")} · {c.title}
        </span>
        <span aria-hidden className="h-px flex-1 bg-gradient-to-r from-white/[0.12] to-transparent" />
        {i + 1 < JOURNEY.length && (
          <a href={`#ch-${JOURNEY[i + 1].id}`} className="hidden font-mono text-[11px] text-neutral-500 hover:text-neutral-300 sm:block">
            next: {JOURNEY[i + 1].title} ↓
          </a>
        )}
      </div>
    </div>
  );
}
