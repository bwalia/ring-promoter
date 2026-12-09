import Link from "next/link";
import { Reveal } from "./reveal";

// Chapter 03: what decides a hop. Deterministic gates first, then the AI
// crew, then people. Deep dive: /technotes/ (static pages in public/).
const GATES = [
  { tone: "bg-mk-accent", title: "Source health", body: "The ring a version leaves must be live-healthy right now. A hop never copies a broken build forward." },
  { tone: "bg-red-500", title: "Security policy", body: "Scans for this exact version (SAST, dependencies, secrets, image CVEs, IaC, licences) against your limits. Cleared only by a fix or a time-boxed waiver." },
  { tone: "bg-mk-accent", title: "Grafana evidence", body: "Unit tests, pass rate, coverage and scan verdicts read from your dashboards: GO, CHECK, NO-GO, or UNKNOWN when there is no data." },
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
          <h2 className="text-balance font-display text-[length:var(--rp-font-h2)] font-bold tracking-[-0.02em] text-mk-ink">
            Every hop passes a stack of gates.
          </h2>
          <p className="mt-4 text-pretty text-[length:var(--rp-font-lead)] leading-[1.7] text-mk-muted">
            Rules judge the evidence the same way every time. An AI crew reviews what the rules can&rsquo;t, and explains
            every red in plain words. People keep the keys where it matters. One red gate holds the release, with its
            reason.
          </p>
        </Reveal>

        <Reveal delay={0.08}>
          <ul className="mt-10 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {GATES.map((g) => (
              <li key={g.title} className="rounded-xl border border-mk-ink/[0.08] bg-mk-card p-5">
                <h3 className="flex items-center gap-2.5 text-[15px] font-semibold text-mk-ink">
                  <span aria-hidden className={`size-2 rounded-full ${g.tone}`} />
                  {g.title}
                </h3>
                <p className="mt-2 text-sm leading-relaxed text-mk-muted">{g.body}</p>
              </li>
            ))}
          </ul>
        </Reveal>

        <Reveal delay={0.12}>
          <div className="mt-10 rounded-xl border border-mk-ink/[0.08] bg-mk-card p-5 sm:p-6">
            <div className="flex flex-wrap items-baseline justify-between gap-3">
              <h3 className="text-[15px] font-semibold text-mk-ink">Seven levels of DevOps, a checkpoint at each</h3>
              <a href="/technotes/conveyor-belts/#levels-belt" className="text-[13px] font-medium text-mk-accent-text hover:underline">
                See the conveyor belts →
              </a>
            </div>
            <ol className="mt-5 grid grid-cols-7 gap-1.5" aria-label="Seven levels">
              {LEVELS.map((l, i) => (
                <li key={l} className="text-center">
                  <span className="mx-auto block h-1.5 rounded-full bg-gradient-to-r from-mk-accent/70 to-mk-accent/40" />
                  <span className="mt-2 block font-mono text-[10px] text-mk-subtle">L{i + 1}</span>
                  <span className="block text-[12px] font-medium text-mk-ink-2 sm:text-[13px]">{l}</span>
                </li>
              ))}
            </ol>
          </div>
        </Reveal>

        <Reveal delay={0.16}>
          <div className="mt-8 flex flex-wrap gap-3">
            <a href="/technotes/conveyor-belts/" className="mk-cta px-4 py-2 text-sm">
              Technote: how it works
            </a>
            <a href="/technotes/ai-assisted-cicd/" className="mk-ghost px-4 py-2 text-sm">
              Technote: AI-assisted CI/CD
            </a>
            <Link href="/videos/release-day-ai-crew/" className="mk-ghost px-4 py-2 text-sm">
              Watch: release day with the AI crew
            </Link>
          </div>
        </Reveal>
      </div>
    </section>
  );
}
