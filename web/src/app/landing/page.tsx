import type { Metadata } from "next";
import Link from "next/link";
import { SponsoredBy } from "@/components/sponsored-by";
import { publicSitePage } from "@/lib/public-site";
import {
  CalendarOff,
  FileCode2,
  Gauge,
  History,
  MessagesSquare,
  Percent,
  Users,
  Workflow,
} from "lucide-react";
import { AutoPromoteDiagram } from "@/components/landing/autopromote-diagram";
import { CtaTerminal } from "@/components/landing/cta-terminal";
import { DeployerPaths } from "@/components/landing/deployer-paths";
import { AppStoreBadge } from "@/components/app-store-badge";
import { IosAppSection } from "@/components/landing/ios-app-section";
import { FactStrip } from "@/components/landing/fact-strip";
import { ScrollRefresh } from "@/components/landing/gsap/scroll-refresh";
import { HeroSim } from "@/components/landing/hero-sim";
import { JobPanel } from "@/components/landing/job-panel";
import { ProdGateCards } from "@/components/landing/prod-gate-cards";
import { ProtocolSection } from "@/components/landing/protocol-scrub";
import { Reveal } from "@/components/landing/reveal";
import { Spine } from "@/components/landing/spine";
import { ReleasesSection } from "@/components/landing/releases-section";
import { WatchVideo } from "@/components/landing/watch-video";
import { Chapter, JourneyStrip } from "@/components/landing/journey";
import { GatesSection } from "@/components/landing/gates-section";
import { YamlPanel } from "@/components/landing/yaml-parse";
import { cn } from "@/lib/utils";
import { RingMark } from "@/components/ring-mark";
import { SiteHeader } from "@/components/site-header";
import { CONSOLE_URL } from "@/components/site-nav";

export const metadata: Metadata = {
  title: "Ring Promoter — Every release earns production",
  description:
    "A small control plane that promotes application versions through int → test → acc → prod — health-gated, auto-rolled-back, fully audited. Kubernetes and VM apps, one Go binary.",
};

const GITHUB = "https://github.com/bwalia/ring-promoter";

// Public-site theme (`.mk` in globals.css): KeyNudge-family tokens with a
// light/dark toggle in the header. Use only the mk-* colour utilities here.
export default function LandingPage() {
  return (
    <div className="mk relative min-h-screen overflow-x-clip bg-mk-paper text-[length:var(--rp-font-body)] text-mk-ink-2 antialiased selection:bg-mk-accent/25 selection:text-mk-ink">
      <ScrollRefresh />
      <Spine />
      <SiteHeader current="home" />
      <main>
        <Hero />
        <JourneyStrip />

        <Chapter id="why" />
        <Why />
        <FactStrip />

        <Chapter id="protocol" />
        <Protocol />
        <AutoPromote />

        <Chapter id="gates" />
        <GatesSection />

        <Chapter id="gate" />
        <ProdGate />

        <Chapter id="live-ops" />
        <LiveOps />
        <IosAppSection />

        <Chapter id="deployers" />
        <Deployers />
        <Config />

        <Chapter id="watch" />
        <WatchVideo />
        <ReleasesSection />
        <Roadmap />
        <Faq />
        <ClosingCta />
      </main>
      <Footer />
    </div>
  );
}

/* ── chrome ──────────────────────────────────────────────────────────── */

function Footer() {
  return (
    <footer className="border-t border-mk-ink/[0.07]">
      <div className="mx-auto flex max-w-6xl flex-col gap-4 px-4 py-10 sm:flex-row sm:items-center sm:justify-between sm:px-6">
        <div className="flex flex-col gap-4">
          <div className="flex items-center gap-2.5">
            <RingMark className="size-4" />
            <span className="text-sm text-mk-muted">
              Ring Promoter — a control plane for release promotion
            </span>
          </div>
          <AppStoreBadge size="sm" className="self-start" />
        </div>
        <div className="flex flex-wrap items-center gap-x-6 gap-y-2 text-[13px] text-mk-subtle">
          <span className="font-mono text-xs">int → test → acc → prod</span>
          {/* Linked from the App Store listing and from inside the iOS app. */}
          <Link href={publicSitePage("/support")} className="transition-colors hover:text-mk-ink-2">
            Support
          </Link>
          <Link href={publicSitePage("/privacy")} className="transition-colors hover:text-mk-ink-2">
            Privacy
          </Link>
          <Link href={publicSitePage("/terms")} className="transition-colors hover:text-mk-ink-2">
            Terms
          </Link>
          <a href={GITHUB} target="_blank" rel="noreferrer" className="transition-colors hover:text-mk-ink-2">
            GitHub ↗
          </a>
          <a href={CONSOLE_URL} className="transition-colors hover:text-mk-ink-2">
            Console
          </a>
        </div>
      </div>
      <div className="mx-auto max-w-6xl px-4 pb-8 sm:px-6">
        <SponsoredBy className="text-mk-subtle" linkClassName="text-mk-ink-2 hover:text-mk-ink" />
      </div>
    </footer>
  );
}

/* ── hero ────────────────────────────────────────────────────────────── */

/* ── 01 · why rings ─────────────────────────────────────────────────── */

function Why() {
  return (
    <section id="why" className="scroll-mt-20">
      <div className="mx-auto grid max-w-6xl gap-10 px-4 pb-14 pt-8 sm:px-6 lg:grid-cols-[1.1fr_1fr]">
        <Reveal variant="mask">
          <h2 className="text-balance font-display text-[length:var(--rp-font-h2)] font-bold tracking-[-0.02em] text-mk-ink">
            Earn production. Don&rsquo;t bet on it.
          </h2>
        </Reveal>
        <Reveal delay={0.08}>
          <p className="text-pretty text-[length:var(--rp-font-lead)] leading-[1.7] text-mk-muted">
            Code now arrives faster than people can review it, and a big-bang deploy bets everything on one push. Ring
            Promoter makes each version earn the next ring: int, then test, then acc, then prod. It checks the evidence
            at every step, rolls back on its own when a ring turns unhealthy, and keeps the record of every move.
          </p>
        </Reveal>
      </div>
    </section>
  );
}

function Hero() {
  return (
    <section className="relative overflow-hidden">
      <div
        aria-hidden
        className="pointer-events-none absolute inset-0"
        style={{
          backgroundImage:
            "linear-gradient(var(--color-mk-grid,rgba(255,255,255,0.03)) 1px, transparent 1px), linear-gradient(90deg, var(--color-mk-grid,rgba(255,255,255,0.03)) 1px, transparent 1px)",
          backgroundSize: "44px 44px",
          maskImage: "radial-gradient(ellipse 100% 80% at 70% 0%, black 40%, transparent 100%)",
        }}
      />
      <div
        aria-hidden
        className="pointer-events-none absolute -right-40 -top-40 h-[36rem] w-[36rem] rounded-full bg-mk-glow blur-3xl"
      />
      <div className="relative mx-auto max-w-6xl px-4 pb-20 pt-14 sm:px-6 sm:pt-20">
        <div className="grid items-end gap-10 lg:grid-cols-[1.35fr_1fr] lg:gap-14">
          <div>
            <div
              className="ls-rise flex items-center gap-3"
              style={{ "--d": "0.08s" } as React.CSSProperties}
            >
              <RingMark className="size-9" />
              <p className="font-display text-xl text-mk-ink">Ring Promoter</p>
            </div>
            <p className="ls-rise mk-eyebrow mt-8" style={{ "--d": "0.2s" } as React.CSSProperties}>
              Release control plane · int → test → acc → prod
            </p>
            <h1 className="mt-5 font-display text-[clamp(2.75rem,1.4rem+4.6vw,5.5rem)] text-mk-ink">
              <span className="ls-mask-line">
                <span>Every release</span>
              </span>
              <span className="ls-mask-line" style={{ "--d": "0.12s" } as React.CSSProperties}>
                <span>
                  earns <span className="mk-accent">production.</span>
                </span>
              </span>
            </h1>
          </div>
          <div className="ls-rise lg:pb-2" style={{ "--d": "0.4s" } as React.CSSProperties}>
            <p className="text-pretty text-[length:var(--rp-font-lead)] leading-[1.65] text-mk-muted">
              A small control plane that moves each version through deployment rings,{" "}
              <strong className="font-semibold text-mk-ink">health-gated at every hop</strong>, rolled back on
              its own when a ring turns unhealthy, and written to history every time.
            </p>
            <div className="mt-7 flex flex-wrap items-center gap-3">
              <a href={CONSOLE_URL} className="mk-cta px-5 py-2.5 text-sm">
                Open the console →
              </a>
              <a href="/technotes/conveyor-belts/" className="mk-ghost px-5 py-2.5 text-sm">
                See how it works
              </a>
            </div>
            <ul className="mt-6 flex flex-wrap gap-x-5 gap-y-2 text-[13px] text-mk-muted">
              {["One Go binary", "Kubernetes and VMs", "Auto-rollback", "Full audit trail"].map((t) => (
                <li key={t} className="flex items-center gap-1.5">
                  <span aria-hidden className="mk-accent">✓</span>
                  {t}
                </li>
              ))}
            </ul>
            <div className="mt-6 flex flex-wrap items-center gap-3">
              <AppStoreBadge size="sm" />
              <span className="text-[12px] text-mk-subtle">Now on iPhone and iPad</span>
            </div>
          </div>
        </div>
        <div className="mx-auto mt-16 max-w-5xl [perspective:1600px] sm:mt-20">
          <div className="rounded-[22px] shadow-[var(--mk-shadow)] [transform:rotateX(6deg)] transition-transform duration-700 hover:[transform:rotateX(0deg)] motion-reduce:[transform:none]">
            <HeroSim />
          </div>
          <p
            className="ls-rise mt-3 text-center font-mono text-[11px] text-mk-subtle"
            style={{ "--d": "0.8s" } as React.CSSProperties}
          >
            A scripted simulation of the real promotion protocol — try failing a health check.
          </p>
        </div>
      </div>
    </section>
  );
}

/* ── section scaffolding ─────────────────────────────────────────────── */

function SectionHead({
  eyebrow,
  title,
  lede,
  center,
}: {
  eyebrow: string;
  title: string;
  lede?: string;
  center?: boolean;
}) {
  return (
    <Reveal variant="mask" className={cn("max-w-2xl", center && "mx-auto text-center")}>
      <p className="mk-eyebrow">
        {eyebrow}
      </p>
      <h2 className="mt-3 font-display text-balance text-[length:var(--rp-font-h2)] font-bold tracking-[-0.02em] text-mk-ink">
        {title}
      </h2>
      {lede && (
        <p className="mt-4 text-pretty text-[length:var(--rp-font-lead)] leading-[1.7] text-mk-muted">{lede}</p>
      )}
    </Reveal>
  );
}

/* ── the protocol (pinned scroll-scrubbed stage; see protocol-scrub.tsx) ── */

function Protocol() {
  return <ProtocolSection />;
}

/* ── auto-promote ────────────────────────────────────────────────────── */

function AutoPromote() {
  return (
    <section className="mk-band">
      <div className="mx-auto grid max-w-6xl grid-cols-1 items-center gap-10 px-4 py-16 sm:px-6 lg:grid-cols-2">
        <Reveal>
          <h2 className="text-balance font-display text-[length:var(--rp-font-h2)] font-bold tracking-[-0.02em] text-mk-ink">
            Flow while it&rsquo;s safe. Stop where it matters.
          </h2>
          <p className="mt-4 text-pretty text-[length:var(--rp-font-lead)] leading-[1.7] text-mk-muted">
            Flag a ring for auto-promote and a healthy landing continues onward in
            the same operation — hop by hop, under the same lock, with the same
            gates and the same auto-rollback. The chain stops at the first ring
            with the flag off, so nothing reaches production without a human.
          </p>
        </Reveal>
        <AutoPromoteDiagram />
      </div>
    </section>
  );
}

/* ── live operations ─────────────────────────────────────────────────── */

function LiveOps() {
  return (
    <section id="live-ops" className="scroll-mt-20">
      <div className="mx-auto grid max-w-6xl grid-cols-1 items-center gap-12 px-4 py-24 sm:px-6 lg:grid-cols-2">
        <div>
          <SectionHead
            eyebrow="Live operations"
            title="Watch every hop land."
            lede="Seed, promote and rollback run as live jobs. Each step reports status, logs and duration to the console as it happens — acquire the lock, check the source, deploy, verify, record."
          />
          <Reveal delay={0.1}>
            <ul className="mt-8 space-y-4">
              {(
                [
                  [History, "A complete audit trail", "Full history per application and ring — who moved what, where, when, and whether it held."],
                  [Gauge, "Step-level visibility", "The console polls running jobs every second: per-step status, logs and durations, live."],
                  [Workflow, "AI diagnosis on failure", "Failed deploys get an AI diagnosis grounded in the persisted step logs — evidence, not guesswork."],
                ] as const
              ).map(([Icon, title, body]) => (
                <li key={title} className="flex gap-3.5">
                  <span className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg border border-mk-ink/10 bg-mk-ink/[0.04]">
                    <Icon aria-hidden className="size-4 text-mk-ink-2" />
                  </span>
                  <div>
                    <h3 className="text-sm font-semibold text-mk-ink">{title}</h3>
                    <p className="mt-1 text-[13px] leading-relaxed text-mk-subtle">{body}</p>
                  </div>
                </li>
              ))}
            </ul>
          </Reveal>
        </div>
        <JobPanel />
      </div>
    </section>
  );
}

/* ── prod gate ───────────────────────────────────────────────────────── */

function ProdGate() {
  return (
    <section id="gate" className="scroll-mt-20 mk-band">
      <div className="mx-auto max-w-6xl px-4 py-24 sm:px-6">
        <SectionHead
          center
          eyebrow="The production gate"
          title="Harder to enter than to leave."
          lede="Production deserves asymmetry: deliberate on the way in, instant on the way out."
        />
        <ProdGateCards />
      </div>
    </section>
  );
}

/* ── deployers ───────────────────────────────────────────────────────── */

function Deployers() {
  return (
    <section id="deployers" className="scroll-mt-20">
      <div className="mx-auto max-w-6xl px-4 py-24 sm:px-6">
        <SectionHead
          eyebrow="Deployers"
          title="It meets your infrastructure where it is."
          lede="The deployer is chosen per application — one control plane promotes Kubernetes services and VM apps side by side, under the same rules."
        />
        <DeployerPaths />
      </div>
    </section>
  );
}

/* ── config ──────────────────────────────────────────────────────────── */

function Config() {
  return (
    <section id="config" className="scroll-mt-20 mk-band">
      <div className="mx-auto grid max-w-6xl grid-cols-1 items-center gap-12 px-4 py-24 sm:px-6 lg:grid-cols-2">
        <div>
          <SectionHead
            eyebrow="Onboarding"
            title="An app is a block of YAML."
            lede="No plugin, no SDK, no rebuild. Declare where each ring lives and how to check its health, apply the config, and the app appears in the console. Apps only define the rings they actually live in."
          />
        </div>
        <YamlPanel />
      </div>
    </section>
  );
}

/* ── roadmap ─────────────────────────────────────────────────────────── */

function Roadmap() {
  const items = [
    [MessagesSquare, "Chat-ops approvals", "Approve a gated prod promotion from Slack or Teams — with the audit entry recording who.", "planned"],
    [Gauge, "Metric-based gates", "Gate promotions on Prometheus / OpenTelemetry queries — error rate and latency, not just a 200 from /health.", "planned"],
    [CalendarOff, "Freeze windows", "Block promotions during change freezes and out-of-hours. Rollbacks stay exempt, always.", "planned"],
    [Percent, "Canary steps inside a ring", "Shift a slice of traffic to the new version before the ring flips over.", "exploring"],
    [Users, "SSO & per-app roles", "OIDC sign-in with per-app permissions, so every approval carries an identity.", "exploring"],
    [FileCode2, "GitOps & Terraform", "Declare apps, rings and gates from your repository instead of a ConfigMap.", "exploring"],
  ] as const;
  return (
    <section id="roadmap" className="scroll-mt-20">
      <div className="mx-auto max-w-6xl px-4 py-24 sm:px-6">
        <SectionHead
          eyebrow="Roadmap"
          title="Where the ring is heading."
          lede="Not shipped yet — this is the direction the control plane is growing, ordered by what platform teams keep asking for. Open a GitHub issue to shape the priority."
        />
        <div className="mt-12 grid grid-cols-1 gap-5 sm:grid-cols-2 lg:grid-cols-3">
          {items.map(([Icon, title, body, stage], i) => (
            <Reveal key={title} delay={i * 0.05}>
              {/* exploring stays dashed — the future is visibly uncommitted */}
              <div
                className={cn(
                  "h-full rounded-xl border bg-mk-card p-5",
                  stage === "exploring"
                    ? "border-dashed border-mk-ink/[0.13]"
                    : "border-mk-ink/[0.07]",
                )}
              >
                <div className="flex items-center justify-between">
                  <span className="flex size-9 items-center justify-center rounded-lg border border-mk-ink/10 bg-mk-ink/[0.04]">
                    <Icon aria-hidden className="size-4 text-mk-ink-2" />
                  </span>
                  <span
                    className={cn(
                      "rounded-full border px-2 py-0.5 font-mono text-[10px] uppercase tracking-wider",
                      stage === "planned"
                        ? "border-mk-accent/25 text-mk-accent-text/90"
                        : "border-mk-ink/15 text-mk-subtle",
                    )}
                  >
                    {stage}
                  </span>
                </div>
                <h3 className="mt-4 text-sm font-semibold text-mk-ink">{title}</h3>
                <p className="mt-2 text-[13px] leading-relaxed text-mk-subtle">{body}</p>
              </div>
            </Reveal>
          ))}
        </div>
      </div>
    </section>
  );
}

/* ── faq ─────────────────────────────────────────────────────────────── */

function Faq() {
  const qas = [
    [
      "Does it replace my CI?",
      "No. CI builds and tests; Ring Promoter moves what CI produced through your environments. A pipeline calls one authenticated endpoint — seed or promote — and a non-2xx response means the promotion failed, so `curl --fail` is all the integration you need.",
    ],
    [
      "What do I need to run it?",
      "One small binary (or container) — the web console and REST API are embedded in it. Locally it runs with an in-memory store and a no-op deployer, no cluster or database needed. In production: Postgres and, for Kubernetes apps, a ServiceAccount.",
    ],
    [
      "What counts as a version?",
      "For Kubernetes apps, an image tag. For GitHub-deployed apps, a branch, tag or commit SHA — validated against the repository before anything is dispatched, and the console's picker only offers refs that exist.",
    ],
    [
      "What happens when a health check fails?",
      "The target ring is retried a configurable number of times, then automatically rolled back to its previous version. The failure, the rollback and the step logs all land in history, and the console can produce an AI diagnosis from that evidence.",
    ],
    [
      "Can two promotions collide?",
      "No. Operations on the same application are serialized by a Postgres advisory lock, which holds across replicas — an accidental scale-up cannot run two concurrent promotions on the same app.",
    ],
  ] as const;
  return (
    <section id="faq" className="scroll-mt-20 border-t border-mk-ink/[0.07]">
      <div className="mx-auto max-w-3xl px-4 py-24 sm:px-6">
        <SectionHead center eyebrow="FAQ" title="Fair questions." />
        <Reveal delay={0.1}>
          <div className="mt-10 divide-y divide-mk-ink/[0.07] rounded-xl border border-mk-ink/[0.07] bg-mk-card">
            {qas.map(([q, a]) => (
              <details key={q} className="ls-faq group px-5 py-4 open:pb-5">
                <summary className="flex cursor-pointer list-none items-center justify-between gap-4 text-sm font-medium text-mk-ink-2 [&::-webkit-details-marker]:hidden">
                  {q}
                  <span
                    aria-hidden
                    className="text-mk-subtle transition-transform duration-200 group-open:rotate-45"
                  >
                    +
                  </span>
                </summary>
                <p className="mt-3 text-sm leading-relaxed text-mk-subtle">{a}</p>
              </details>
            ))}
          </div>
        </Reveal>
      </div>
    </section>
  );
}

/* ── closing ─────────────────────────────────────────────────────────── */

function ClosingCta() {
  return (
    <section id="cta" className="relative overflow-hidden border-t border-mk-ink/[0.07]">
      <div
        aria-hidden
        className="pointer-events-none absolute inset-0"
        style={{
          backgroundImage:
            "linear-gradient(var(--color-mk-grid,rgba(255,255,255,0.03)) 1px, transparent 1px), linear-gradient(90deg, var(--color-mk-grid,rgba(255,255,255,0.03)) 1px, transparent 1px)",
          backgroundSize: "44px 44px",
          maskImage: "radial-gradient(ellipse 80% 90% at 50% 100%, black 40%, transparent 100%)",
        }}
      />
      <div className="relative mx-auto max-w-3xl px-4 py-24 text-center sm:px-6">
        <Reveal>
          <h2 className="text-balance font-display text-[length:var(--rp-font-h2)] font-bold tracking-[-0.02em] text-mk-ink">
            Bring release discipline to your cluster.
          </h2>
          <p className="mx-auto mt-4 max-w-xl text-pretty text-[length:var(--rp-font-lead)] leading-[1.7] text-mk-muted">
            Try it in one command — the defaults use an in-memory store and a
            no-op deployer, so there is nothing to install and nothing to break.
          </p>
          <CtaTerminal github={GITHUB} />
        </Reveal>
      </div>
    </section>
  );
}
