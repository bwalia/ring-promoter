import Link from "next/link";
import { Reveal } from "./reveal";

// Chapter 03: what decides a hop. Deterministic gates first, then the AI
// crew, then people. Deep dive: /technotes/ (static pages in public/).
const GATES = [
  { tone: "bg-emerald-500", title: "Source health", body: "The ring a version leaves must be live-healthy right now. A hop never copies a broken build forward." },
  { tone: "bg-red-500", title: "Security policy", body: "Scans for this exact version (SAST, dependencies, secrets, image CVEs, IaC, licences) against your limits. Cleared only by a fix or a time-boxed waiver." },
  { tone: "bg-emerald-500", title: "Grafana evidence", body: "Unit tests, pass rate, coverage and scan verdicts read from your dashboards: GO, CHECK, NO-GO, or UNKNOWN when there is no data." },
  { tone: "bg-sky-400", title: "AI crew", body: "A release captain, an AppSec sentinel, an SRE and a code fixer review every hop: advice in Pilot, a blocking no-go in CoPilot, hands-free in AutoPilot." },
  { tone: "bg-amber-400", title: "Error budget", body: "Each ring is probed every 30 seconds. When an enforced SLO's budget runs out, promotions wait, however good the scans look." },
  { tone: "bg-amber-400", title: "QA sign-off", body: "Where it is required, a person records GO for this exact version. A sign-off for v2.3 never lets v2.4 through." },
] as const;

const LEVELS = ["Save", "Test", "Pack", "Build", "Run", "Watch", "Budget"] as const;

export function GatesSection() {
  return (
    <section id="gates" className="scroll-mt-20">
      <div className="mx-auto max-w-6xl px-4 py-16 sm:px-6 sm:py-20">
        <Reveal variant="mask" className="max-w-3xl">
          <h2 className="text-balance font-display text-[length:var(--rp-font-h2)] font-bold tracking-[-0.02em] text-neutral-50">
            Every hop passes a stack of gates.
          </h2>
          <p className="mt-4 text-pretty text-[length:var(--rp-font-lead)] leading-[1.7] text-neutral-400">
            Rules judge the evidence the same way every time. An AI crew reviews what the rules can&rsquo;t, and explains
            every red in plain words. People keep the keys where it matters. One red gate holds the release, with its
            reason.
          </p>
        </Reveal>

        <Reveal delay={0.08}>
          <ul className="mt-10 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {GATES.map((g) => (
              <li key={g.title} className="rounded-xl border border-white/[0.08] bg-[#0d0d0e] p-5">
                <h3 className="flex items-center gap-2.5 text-[15px] font-semibold text-neutral-50">
                  <span aria-hidden className={`size-2 rounded-full ${g.tone}`} />
                  {g.title}
                </h3>
                <p className="mt-2 text-sm leading-relaxed text-neutral-400">{g.body}</p>
              </li>
            ))}
          </ul>
        </Reveal>

        <Reveal delay={0.12}>
          <div className="mt-10 rounded-xl border border-white/[0.08] bg-[#0b0b0c] p-5 sm:p-6">
            <div className="flex flex-wrap items-baseline justify-between gap-3">
              <h3 className="text-[15px] font-semibold text-neutral-50">Seven levels of DevOps, a checkpoint at each</h3>
              <a href="/technotes/conveyor-belts/#levels-belt" className="text-[13px] font-medium text-emerald-400 hover:underline">
                See the conveyor belts →
              </a>
            </div>
            <ol className="mt-5 grid grid-cols-7 gap-1.5" aria-label="Seven levels">
              {LEVELS.map((l, i) => (
                <li key={l} className="text-center">
                  <span className="mx-auto block h-1.5 rounded-full bg-gradient-to-r from-emerald-500/70 to-emerald-400/40" />
                  <span className="mt-2 block font-mono text-[10px] text-neutral-500">L{i + 1}</span>
                  <span className="block text-[12px] font-medium text-neutral-200 sm:text-[13px]">{l}</span>
                </li>
              ))}
            </ol>
          </div>
        </Reveal>

        <Reveal delay={0.16}>
          <div className="mt-8 flex flex-wrap gap-3">
            <a href="/technotes/conveyor-belts/" className="rounded-md bg-neutral-100 px-4 py-2 text-sm font-medium text-neutral-900 transition-colors hover:bg-white">
              Technote: how it works
            </a>
            <a href="/technotes/ai-assisted-cicd/" className="rounded-md border border-white/15 px-4 py-2 text-sm font-medium text-neutral-200 transition-colors hover:bg-white/[0.06]">
              Technote: AI-assisted CI/CD
            </a>
            <Link href="/videos/release-day-ai-crew/" className="rounded-md border border-white/15 px-4 py-2 text-sm font-medium text-neutral-200 transition-colors hover:bg-white/[0.06]">
              Watch: release day with the AI crew
            </Link>
          </div>
        </Reveal>
      </div>
    </section>
  );
}
