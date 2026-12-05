"use client";

import { useState } from "react";
import {
  Bot,
  Copy,
  Gauge,
  Loader2,
  Plane,
  Sparkles,
  UserRound,
  Users,
  Wrench,
} from "lucide-react";
import { toast } from "sonner";
import { RelativeTime } from "@/components/relative-time";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import {
  useCopilot,
  useCrewReview,
  useProdProtection,
  useRequestFix,
  useRings,
  useSetFlightMode,
} from "@/lib/queries";
import type {
  AgentVerdict,
  Blocker,
  CrewReview,
  CrewVerdict,
  Delivery,
  FlightMode,
} from "@/lib/types";
import { cn } from "@/lib/utils";

const MODES: { id: FlightMode; label: string; icon: typeof Plane; blurb: string }[] = [
  {
    id: "pilot",
    label: "Pilot",
    icon: UserRound,
    blurb: "You fly. The AI crew advises when you ask.",
  },
  {
    id: "copilot",
    label: "CoPilot",
    icon: Users,
    blurb: "The crew reviews every hop. A no-go blocks unless you override with a reason.",
  },
  {
    id: "autopilot",
    label: "AutoPilot",
    icon: Plane,
    blurb: "The crew flies int → acc on its own while it says go. Prod stays behind the password.",
  },
];

const VERDICT_TONE: Record<CrewVerdict, string> = {
  go: "border-[var(--status-good)]/40 text-[var(--status-good)]",
  check: "border-[var(--status-warning)]/40 text-[var(--status-warning)]",
  no_go: "border-[var(--status-critical)]/40 text-[var(--status-critical)]",
  unknown: "border-border text-muted-foreground",
};

function Verdict({ v }: { v: CrewVerdict }) {
  return (
    <span
      className={cn(
        "inline-flex shrink-0 rounded border px-1.5 py-px font-mono text-[10px] font-semibold uppercase tracking-wide",
        VERDICT_TONE[v],
      )}
    >
      {v.replace("_", "-")}
    </span>
  );
}

function FlightModeSwitch({ app, mode, source }: { app: string; mode: FlightMode; source: string }) {
  const set = useSetFlightMode(app);
  const rings = useRings(app);
  const { prodProtected } = useProdProtection(rings.data);
  const [pw, setPw] = useState("");
  const [open, setOpen] = useState(false);
  return (
    <div className="space-y-2">
      <div role="radiogroup" aria-label="Flight mode" className="grid grid-cols-3 gap-1 rounded-lg border bg-muted/40 p-1">
        {MODES.map((m) => {
          const active = m.id === mode;
          const btn = (
            <button
              type="button"
              role="radio"
              aria-checked={active}
              disabled={set.isPending}
              onClick={
                m.id === "autopilot" && prodProtected && !active
                  ? undefined
                  : () => !active && set.mutate({ mode: m.id })
              }
              className={cn(
                "flex items-center justify-center gap-1.5 rounded-md px-2 py-1.5 text-sm font-medium transition-colors",
                active ? "bg-foreground text-background" : "text-muted-foreground hover:bg-accent hover:text-foreground",
              )}
            >
              <m.icon className="size-4" aria-hidden />
              {m.label}
            </button>
          );
          if (m.id === "autopilot" && prodProtected && !active) {
            return (
              <Popover key={m.id} open={open} onOpenChange={setOpen}>
                <PopoverTrigger asChild>{btn}</PopoverTrigger>
                <PopoverContent className="w-72 space-y-2">
                  <p className="text-sm">Engaging AutoPilot lets the AI crew move versions on its own. Enter the production password.</p>
                  <form
                    className="flex gap-2"
                    onSubmit={(e) => {
                      e.preventDefault();
                      set.mutate(
                        { mode: "autopilot", password: pw },
                        { onSuccess: () => { setOpen(false); setPw(""); } },
                      );
                    }}
                  >
                    <Input type="password" value={pw} onChange={(e) => setPw(e.target.value)} placeholder="Production password" autoFocus />
                    <Button type="submit" size="sm" disabled={!pw || set.isPending}>
                      Engage
                    </Button>
                  </form>
                </PopoverContent>
              </Popover>
            );
          }
          return <span key={m.id} className="contents">{btn}</span>;
        })}
      </div>
      <p className="text-xs text-muted-foreground">
        {MODES.find((m) => m.id === mode)?.blurb}{" "}
        <span className="opacity-70">({source === "runtime" ? "set at runtime — config applies after a restart" : "from config"})</span>
      </p>
    </div>
  );
}

function AgentRow({ v }: { v: AgentVerdict }) {
  return (
    <li className="space-y-1 rounded-md border p-2.5">
      <div className="flex flex-wrap items-center gap-2">
        <Bot className="size-3.5 text-muted-foreground" aria-hidden />
        <span className="text-sm font-medium">{v.agent}</span>
        <Verdict v={v.verdict} />
        {v.verdict !== "unknown" && (
          <span className="font-mono text-[10px] text-muted-foreground">{Math.round(v.confidence * 100)}% sure</span>
        )}
        {v.advisory && <span className="text-[10px] text-muted-foreground">advisory</span>}
        <span className="ml-auto font-mono text-[10px] text-muted-foreground">
          {v.provider}
          {v.model ? ` · ${v.model}` : ""} · {(v.duration_ms / 1000).toFixed(1)}s
        </span>
      </div>
      {v.error ? (
        <p className="text-xs text-muted-foreground">Unavailable: {v.error} — never blocks.</p>
      ) : (
        <p className="text-sm text-muted-foreground">{v.reasoning}</p>
      )}
      {!!v.blockers?.length && (
        <ul className="list-inside list-disc text-xs text-[var(--status-critical)]">
          {v.blockers.map((b) => (
            <li key={b}>{b}</li>
          ))}
        </ul>
      )}
      {!!v.fixes?.length && (
        <ul className="list-inside list-disc text-xs">
          {v.fixes.map((f) => (
            <li key={f}>{f}</li>
          ))}
        </ul>
      )}
    </li>
  );
}

function ReviewCard({ r }: { r: CrewReview }) {
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <Verdict v={r.verdict} />
        <span className="font-mono">{r.version}</span>
        <span className="text-muted-foreground">→ {r.ring}</span>
        <span className="text-muted-foreground">· {r.summary}</span>
        <RelativeTime iso={r.at} className="ml-auto text-xs text-muted-foreground" />
      </div>
      <ul className="space-y-2">
        {(r.verdicts ?? []).map((v) => (
          <AgentRow key={v.agent} v={v} />
        ))}
      </ul>
    </div>
  );
}

function AskCrew({ app }: { app: string }) {
  const rings = useRings(app);
  const review = useCrewReview(app);
  // default: the next hop of the furthest-forward configured ring with a version
  const configured = (rings.data ?? []).filter((r) => r.configured);
  const src = [...configured].reverse().find((r) => r.can_promote_from);
  const nextIdx = src ? configured.indexOf(src) + 1 : 0;
  const [ring, setRing] = useState<string>("");
  const [version, setVersion] = useState<string>("");
  const r = ring || configured[nextIdx]?.ring.name || configured[0]?.ring.name || "";
  const v = version || src?.current_version || "";
  return (
    <form
      className="flex flex-wrap items-end gap-2"
      onSubmit={(e) => {
        e.preventDefault();
        if (r && v) review.mutate({ ring: r, version: v });
      }}
    >
      <label className="space-y-1 text-xs">
        <span className="text-muted-foreground">Version</span>
        <Input value={v} onChange={(e) => setVersion(e.target.value)} className="h-8 w-36 font-mono" placeholder="v1.2.3" />
      </label>
      <label className="space-y-1 text-xs">
        <span className="text-muted-foreground">Into ring</span>
        <select
          value={r}
          onChange={(e) => setRing(e.target.value)}
          className="h-8 rounded-md border bg-background px-2 text-sm"
        >
          {configured.map((x) => (
            <option key={x.ring.name} value={x.ring.name}>
              {x.ring.label}
            </option>
          ))}
        </select>
      </label>
      <Button type="submit" size="sm" disabled={!r || !v || review.isPending}>
        {review.isPending ? <Loader2 className="size-4 animate-spin" /> : <Sparkles className="size-4" />}
        Ask the crew
      </Button>
    </form>
  );
}

function BlockerRow({ app, b }: { app: string; b: Blocker }) {
  const fix = useRequestFix(app);
  const f = b.fix;
  return (
    <li className="space-y-2 rounded-md border p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="rounded bg-muted px-1.5 py-px font-mono text-[10px] uppercase">{b.category}</span>
        <span className="font-mono text-xs font-semibold">×{b.count}</span>
        <span className="text-xs text-muted-foreground">
          in {b.rings.join(", ")} · last <RelativeTime iso={b.last_seen} />
        </span>
        {b.resolved && (
          <span className="text-[10px] text-[var(--status-good)]">resolved since</span>
        )}
        <Button
          size="sm"
          variant={f?.status === "done" ? "outline" : "default"}
          className="ml-auto h-7"
          disabled={f?.status === "running" || fix.isPending}
          onClick={() => fix.mutate(b.id)}
        >
          {f?.status === "running" ? <Loader2 className="size-3.5 animate-spin" /> : <Wrench className="size-3.5" />}
          {f?.status === "running" ? "Fixing…" : f?.status === "done" ? "Re-run fixer" : "Fix permanently"}
        </Button>
      </div>
      <p className="line-clamp-2 text-sm text-muted-foreground" title={b.example}>
        {b.example}
      </p>
      {f?.status === "failed" && <p className="text-xs text-[var(--status-critical)]">Fixer failed: {f.error}</p>}
      {f?.status === "done" && (
        <div className="space-y-2 rounded-md bg-muted/40 p-3 text-sm">
          <p className="text-[11px] text-muted-foreground">
            by {f.agent} · {f.provider}
          </p>
          {f.root_cause && (
            <p>
              <span className="font-medium">Root cause: </span>
              {f.root_cause}
            </p>
          )}
          {f.fix && <p className="whitespace-pre-wrap">{f.fix}</p>}
          {f.patch && (
            <div className="relative">
              <pre className="max-h-64 overflow-auto rounded border bg-background p-2 font-mono text-[11px]">{f.patch}</pre>
              <Button
                size="icon"
                variant="ghost"
                className="absolute right-1 top-1 size-7"
                aria-label="Copy patch"
                onClick={() => navigator.clipboard.writeText(f.patch!).then(() => toast.success("Patch copied"))}
              >
                <Copy className="size-3.5" />
              </Button>
            </div>
          )}
          {f.checkpoint && (
            <p>
              <span className="font-medium">New checkpoint: </span>
              {f.checkpoint}
            </p>
          )}
          {f.prevention && <p className="text-muted-foreground">{f.prevention}</p>}
        </div>
      )}
    </li>
  );
}

function DeliveryTiles({ d }: { d: Delivery }) {
  const tiles = [
    { label: "Deploys / week", value: d.deploys_per_week.toFixed(1) },
    { label: "Lead time", value: d.lead_time_hours < 0 ? "—" : d.lead_time_hours < 1 ? `${Math.round(d.lead_time_hours * 60)}m` : `${d.lead_time_hours.toFixed(1)}h` },
    { label: "Change failure", value: `${Math.round(d.change_failure_rate * 100)}%` },
    { label: "Time to restore", value: d.mttr_minutes < 0 ? "—" : `${Math.round(d.mttr_minutes)}m` },
  ];
  return (
    <div className="space-y-2">
      <div className="flex items-center gap-2 text-sm font-medium">
        <Gauge className="size-4 text-muted-foreground" aria-hidden />
        Time to market · {d.ring || "—"} · last 30 days
        <span className="ml-auto rounded border px-1.5 py-px font-mono text-[10px] uppercase">{d.tier}</span>
      </div>
      <dl className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        {tiles.map((t) => (
          <div key={t.label} className="rounded-md border p-2">
            <dt className="text-[11px] text-muted-foreground">{t.label}</dt>
            <dd className="rp-stat font-mono tabular-nums">{t.value}</dd>
          </div>
        ))}
      </dl>
    </div>
  );
}

/** Pilot / CoPilot / AutoPilot and the AI crew behind the checkpoints. */
export function CopilotPanel({ app }: { app: string }) {
  const { data } = useCopilot(app);
  if (!data) return null;
  const open = data.blockers.filter((b) => !b.resolved);
  const done = data.blockers.filter((b) => b.resolved);
  return (
    <section className="rounded-xl border bg-card" aria-labelledby="crew-heading">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b px-4 py-3">
        <h2 id="crew-heading" className="rp-heading-panel flex items-center gap-2">
          <Bot aria-hidden className="size-4 text-muted-foreground" />
          AI crew
        </h2>
        <span className="text-xs text-muted-foreground">
          {data.crew.length
            ? `${data.crew.length} agent${data.crew.length === 1 ? "" : "s"} staff the checkpoints${data.learning ? " · learning from every run" : ""}`
            : "no AI provider configured — set RP_CLAUDE_API_KEY or ai.providers"}
        </span>
      </div>

      <div className="grid gap-6 p-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)]">
        <div className="space-y-5">
          <FlightModeSwitch app={app} mode={data.mode} source={data.mode_source} />

          {data.crew.length > 0 && (
            <ul className="space-y-1.5">
              {data.crew.map((a) => (
                <li key={a.name} className="flex items-start gap-2 text-sm">
                  {a.fixer ? (
                    <Wrench className="mt-0.5 size-3.5 shrink-0 text-muted-foreground" aria-hidden />
                  ) : (
                    <Bot className="mt-0.5 size-3.5 shrink-0 text-muted-foreground" aria-hidden />
                  )}
                  <div className="min-w-0">
                    <span className="font-medium">{a.name}</span>{" "}
                    <span className="text-muted-foreground">— {a.role || "agent"}</span>
                    <div className="font-mono text-[10px] text-muted-foreground">
                      {a.provider}
                      {a.model ? ` · ${a.model}` : ""} ·{" "}
                      {a.fixer && !a.levels?.length ? "fixer" : a.levels?.length ? a.levels.join(", ") : "all levels"}
                    </div>
                  </div>
                </li>
              ))}
            </ul>
          )}

          <DeliveryTiles d={data.delivery} />
        </div>

        <div className="space-y-5">
          {data.crew.length > 0 && (
            <div className="space-y-3">
              <AskCrew app={app} />
              {data.reviews.length === 0 ? (
                <p className="text-sm text-muted-foreground">
                  No reviews yet. In CoPilot and AutoPilot the crew reviews every hop automatically.
                </p>
              ) : (
                <ReviewCard r={data.reviews[0]} />
              )}
            </div>
          )}

          <div className="space-y-2">
            <h3 className="flex items-center gap-2 text-sm font-medium">
              <Wrench className="size-4 text-muted-foreground" aria-hidden />
              Learned blockers
              <span className="text-xs font-normal text-muted-foreground">
                {open.length} open · {done.length} resolved — from every deployment run
              </span>
            </h3>
            {data.blockers.length === 0 ? (
              <p className="text-sm text-muted-foreground">No failed runs yet — nothing to learn from.</p>
            ) : (
              <ul className="space-y-2">
                {[...open, ...done].slice(0, 6).map((b) => (
                  <BlockerRow key={b.id} app={app} b={b} />
                ))}
              </ul>
            )}
          </div>
        </div>
      </div>
    </section>
  );
}
