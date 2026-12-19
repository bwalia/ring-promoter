"use client";

import { useState } from "react";
import {
  Accessibility,
  ChevronDown,
  Loader2,
  Minus,
  Plus,
  RefreshCw,
  Sparkles,
  Target,
  Trash2,
  TrendingDown,
  TrendingUp,
  X,
} from "lucide-react";
import { RelativeTime } from "@/components/relative-time";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import {
  useCreateMission,
  useDeleteMission,
  useDismissSuggestion,
  useDraftMission,
  useEvaluateMission,
  useMissions,
  useRings,
  useSuggestMission,
} from "@/lib/queries";
import type {
  A11yReport,
  Mission,
  MissionMetric,
  MissionPoint,
  MissionSolution,
  MissionStatus,
  MissionSuggestion,
  ReleaseImpact,
} from "@/lib/types";
import { cn } from "@/lib/utils";

const STATUS: Record<MissionStatus, { label: string; color: string }> = {
  met: { label: "Met", color: "var(--status-good)" },
  at_risk: { label: "At risk", color: "var(--status-warning)" },
  missed: { label: "Missed", color: "var(--status-critical)" },
  no_data: { label: "No data", color: "var(--muted-foreground)" },
};

const SOURCE_LABEL = { builtin: "built-in", config: "config", console: "console" } as const;

function fmt(v: number, unit: string): string {
  const n = Math.abs(v) >= 100 || Number.isInteger(v) ? Math.round(v).toString() : v.toFixed(v < 10 ? 2 : 1);
  switch (unit) {
    case "%":
      return `${n}%`;
    case "ms":
      return `${n} ms`;
    case "min":
      return `${n} min`;
    case "h":
      return `${n} h`;
    case "/wk":
      return `${n}/wk`;
    default:
      return n;
  }
}

function targetText(m: Pick<Mission, "target" | "metric_info">) {
  return `${m.metric_info.better === "lower" ? "≤" : "≥"} ${fmt(m.target, m.metric_info.unit)}`;
}

/** The mission's trend with its target as a dashed line. */
function Trend({ series, target, status }: { series: MissionPoint[]; target: number; status: MissionStatus }) {
  const W = 300;
  const H = 48;
  if (series.length < 2) {
    return (
      <div className="flex h-12 items-center text-xs text-muted-foreground">
        {series.length === 0 ? "no measurements yet" : "one measurement so far — the trend appears after the next"}
      </div>
    );
  }
  const vals = series.map((p) => p.value);
  let lo = Math.min(...vals, target);
  let hi = Math.max(...vals, target);
  if (hi === lo) {
    hi += 1;
    lo -= 1;
  }
  const pad = (hi - lo) * 0.12;
  lo -= pad;
  hi += pad;
  const x = (i: number) => (i / (series.length - 1)) * W;
  const y = (v: number) => H - ((v - lo) / (hi - lo)) * H;
  const d = series.map((p, i) => `${i ? "L" : "M"}${x(i).toFixed(1)},${y(p.value).toFixed(1)}`).join(" ");
  const color = STATUS[status].color;
  return (
    <svg viewBox={`0 0 ${W} ${H}`} className="h-12 w-full overflow-visible" preserveAspectRatio="none" aria-hidden>
      <line x1="0" x2={W} y1={y(target)} y2={y(target)} stroke="var(--foreground)" strokeOpacity="0.35" strokeDasharray="4 4" vectorEffect="non-scaling-stroke" />
      <path d={`${d} L${W},${H} L0,${H} Z`} fill={color} opacity="0.08" />
      <path d={d} fill="none" stroke={color} strokeWidth="1.75" vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
    </svg>
  );
}

function Effect({ r, unit }: { r: ReleaseImpact; unit: string }) {
  const Icon = r.effect === "flat" ? Minus : r.after > r.before ? TrendingUp : TrendingDown;
  const color =
    r.effect === "improved" ? "var(--status-good)" : r.effect === "regressed" ? "var(--status-critical)" : "var(--muted-foreground)";
  return (
    <li className="flex items-center gap-2 text-xs">
      <Icon className="size-3.5 shrink-0" style={{ color }} aria-hidden />
      <span className="font-mono">{r.version}</span>
      <span className="text-muted-foreground">{r.action}</span>
      <span className="ml-auto font-mono tabular-nums">
        {fmt(r.before, unit)} → {fmt(r.after, unit)}
      </span>
      <span className="w-16 text-right" style={{ color }}>
        {r.effect}
      </span>
    </li>
  );
}

const IMPACT_TONE = {
  critical: "text-[var(--status-critical)]",
  serious: "text-[var(--status-critical)]",
  moderate: "text-[var(--status-warning)]",
  minor: "text-muted-foreground",
} as const;

function A11yIssues({ r }: { r: A11yReport }) {
  const [open, setOpen] = useState(false);
  if (r.issues.length === 0) return null;
  return (
    <div className="rounded-md border">
      <button
        type="button"
        onClick={() => setOpen(!open)}
        aria-expanded={open}
        className="flex w-full items-center gap-2 px-3 py-2 text-left text-xs font-medium"
      >
        <Accessibility className="size-3.5 text-muted-foreground" aria-hidden />
        {r.total} accessibility problem{r.total === 1 ? "" : "s"} across {r.issues.length} WCAG rule
        {r.issues.length === 1 ? "" : "s"}
        <ChevronDown className={cn("ml-auto size-3.5 transition-transform", open && "rotate-180")} aria-hidden />
      </button>
      {open && (
        <ul className="space-y-2 border-t px-3 py-2">
          {r.issues.map((is) => (
            <li key={is.rule} className="text-xs">
              <div className="flex items-center gap-2">
                <span className={cn("font-mono uppercase", IMPACT_TONE[is.impact])}>{is.impact}</span>
                <span className="font-mono">{is.rule}</span>
                <span className="text-muted-foreground">WCAG {is.wcag}</span>
                <span className="ml-auto font-mono">×{is.count}</span>
              </div>
              <p className="text-muted-foreground">{is.help}</p>
              {is.examples.map((e, i) => (
                <code key={i} className="block truncate font-mono text-[10px] text-muted-foreground/80" title={e}>
                  {e}
                </code>
              ))}
            </li>
          ))}
          <li className="text-[10px] text-muted-foreground">
            Checks the HTML as served, so content drawn only in the browser is not seen.
          </li>
        </ul>
      )}
    </div>
  );
}

function Chip({ k, v }: { k: string; v: string }) {
  const hot = v === "high" || v === "large";
  const cool = v === "low" || v === "small";
  return (
    <span
      className={cn(
        "rounded border px-1.5 py-px font-mono text-[10px]",
        k === "impact"
          ? hot
            ? "border-[var(--status-good)]/40 text-[var(--status-good)]"
            : "text-muted-foreground"
          : hot
            ? "border-[var(--status-warning)]/40 text-[var(--status-warning)]"
            : cool
              ? "text-muted-foreground"
              : "text-foreground/80",
      )}
    >
      {k} {v}
    </span>
  );
}

function Solution({ s }: { s: MissionSolution }) {
  return (
    <li className="space-y-1 rounded-md border bg-background p-2.5">
      <div className="flex flex-wrap items-center gap-1.5">
        <span className="text-sm font-medium">{s.title}</span>
        <span className="ml-auto flex gap-1">
          <Chip k="impact" v={s.impact} />
          <Chip k="scope" v={s.scope} />
          <Chip k="risk" v={s.risk} />
        </span>
      </div>
      <p className="text-xs">{s.approach}</p>
      {s.tradeoffs && <p className="text-xs text-muted-foreground">Trade-offs: {s.tradeoffs}</p>}
    </li>
  );
}

function SuggestionItem({
  s,
  defaultOpen,
  onDismiss,
}: {
  s: MissionSuggestion;
  defaultOpen: boolean;
  onDismiss: () => void;
}) {
  const [open, setOpen] = useState(defaultOpen);
  const best = s.solutions.find((x) => x.impact === "high") ?? s.solutions[0];
  return (
    <li className="rounded-md border bg-background/60">
      <div className="flex items-start gap-1">
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen(!open)}
          className="flex min-w-0 flex-1 items-start gap-2 p-2.5 text-left"
        >
          <ChevronDown className={cn("mt-0.5 size-3.5 shrink-0 transition-transform", !open && "-rotate-90")} aria-hidden />
          <span className="min-w-0">
            <span className="block font-display text-sm font-semibold">{s.title}</span>
            {!open && (
              <span className="block truncate text-xs text-muted-foreground">
                {s.solutions.length} option{s.solutions.length === 1 ? "" : "s"}
                {best ? ` · e.g. ${best.title}` : ""}
              </span>
            )}
          </span>
        </button>
        <Button size="icon" variant="ghost" className="m-1.5 size-6 shrink-0" aria-label={`Dismiss "${s.title}"`} onClick={onDismiss}>
          <X className="size-3.5" />
        </Button>
      </div>
      {open && (
        <div className="space-y-1.5 px-2.5 pb-2.5">
          {s.evidence && (
            <p className="border-l-2 pl-2 text-xs text-muted-foreground">
              <span className="font-medium text-foreground/80">Evidence: </span>
              {s.evidence}
            </p>
          )}
          <ul className="space-y-1.5">
            {s.solutions.map((so, j) => (
              <Solution key={j} s={so} />
            ))}
          </ul>
        </div>
      )}
    </li>
  );
}

function CrewAdvice({ app, m, crew }: { app: string; m: Mission; crew: boolean }) {
  const ask = useSuggestMission(app);
  const dismiss = useDismissSuggestion(app);
  const a = m.advice;
  const running = a?.status === "running" || ask.isPending;
  const live = a?.suggestions.map((s, i) => ({ s, i })).filter(({ s }) => !s.dismissed) ?? [];
  return (
    <div className="space-y-2">
      <div className="flex items-center gap-2">
        <Button
          size="sm"
          variant={m.status === "missed" && !a ? "default" : "outline"}
          className="h-7"
          disabled={!crew || running}
          title={crew ? undefined : "Configure an AI provider to staff the crew"}
          onClick={() => ask.mutate(m.id)}
        >
          {running ? <Loader2 className="size-3.5 animate-spin" /> : <Sparkles className="size-3.5" />}
          {running ? "Crew is working…" : a ? "Ask again" : "Ask the crew"}
        </Button>
        {a?.status === "done" && (
          <span className="text-[11px] text-muted-foreground">
            {a.trigger === "auto" ? "asked automatically when it slipped · " : ""}
            {a.agent} · {a.finished_at && <RelativeTime iso={a.finished_at} />}
          </span>
        )}
      </div>
      {a?.status === "failed" && <p className="text-xs text-[var(--status-critical)]">The crew failed: {a.error}</p>}
      {a?.status === "done" && (
        <div className="space-y-2 rounded-md bg-muted/40 p-3">
          {a.summary && <p className="text-sm">{a.summary}</p>}
          {live.length === 0 && a.suggestions.length > 0 && (
            <p className="text-xs text-muted-foreground">All suggestions dismissed.</p>
          )}
          <ol className="space-y-2">
            {live.map(({ s, i }, k) => (
              <SuggestionItem
                key={i}
                s={s}
                defaultOpen={k === 0}
                onDismiss={() => dismiss.mutate({ id: m.id, n: i })}
              />
            ))}
          </ol>
        </div>
      )}
    </div>
  );
}

function MissionCard({ app, m, crew }: { app: string; m: Mission; crew: boolean }) {
  const evaluate = useEvaluateMission(app);
  const del = useDeleteMission(app);
  const st = STATUS[m.status];
  return (
    <article className="flex flex-col gap-3 rounded-lg border p-4" aria-labelledby={`mission-${m.id}`}>
      <header className="flex flex-wrap items-center gap-2">
        <span
          className={cn("size-2 rounded-full", m.status === "missed" && "animate-pulse")}
          style={{ background: st.color }}
          aria-hidden
        />
        <h3 id={`mission-${m.id}`} className="font-medium">
          {m.name}
        </h3>
        <span className="rounded bg-muted px-1.5 py-px font-mono text-[10px] uppercase">{SOURCE_LABEL[m.source]}</span>
        {m.ring && <span className="font-mono text-[10px] text-muted-foreground">{m.ring}</span>}
        <span
          className="ml-auto rounded-full border px-2 py-px text-[11px] font-medium"
          style={{ color: st.color, borderColor: `color-mix(in oklab, ${st.color} 45%, transparent)` }}
        >
          {st.label}
        </span>
      </header>
      {m.objective && <p className="line-clamp-2 text-sm text-muted-foreground">{m.objective}</p>}
      <div className="flex items-baseline gap-3">
        <span className="font-display text-3xl font-semibold tabular-nums" style={{ color: m.value === null ? undefined : st.color }}>
          {m.value === null ? "—" : fmt(m.value, m.metric_info.unit)}
        </span>
        <span className="text-xs text-muted-foreground">
          {m.metric_info.label} · target {targetText(m)}
        </span>
      </div>
      <Trend series={m.series ?? []} target={m.target} status={m.status} />
      {m.detail && (
        <p className="truncate text-[11px] text-muted-foreground" title={m.detail}>
          {m.detail}
        </p>
      )}
      {(m.releases ?? []).length > 0 && (
        <div className="space-y-1">
          <p className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground">How releases moved it</p>
          <ul className="space-y-1">
            {(m.releases ?? []).slice(0, 3).map((r) => (
              <Effect key={r.at} r={r} unit={m.metric_info.unit} />
            ))}
          </ul>
        </div>
      )}
      {m.accessibility && <A11yIssues r={m.accessibility} />}
      <CrewAdvice app={app} m={m} crew={crew} />
      <footer className="mt-auto flex items-center gap-2 border-t pt-2 text-[11px] text-muted-foreground">
        {m.evaluated_at ? (
          <span>
            measured <RelativeTime iso={m.evaluated_at} />
          </span>
        ) : (
          <span>waiting for the first measurement</span>
        )}
        <Button
          size="sm"
          variant="ghost"
          className="ml-auto h-6 px-2 text-[11px]"
          disabled={evaluate.isPending}
          onClick={() => evaluate.mutate(m.id)}
        >
          <RefreshCw className={cn("size-3", evaluate.isPending && "animate-spin")} />
          Measure now
        </Button>
        {m.source === "console" && (
          <Button
            size="icon"
            variant="ghost"
            className="size-6"
            aria-label={`Delete mission ${m.name}`}
            disabled={del.isPending}
            onClick={() => del.mutate(m.id)}
          >
            <Trash2 className="size-3" />
          </Button>
        )}
      </footer>
    </article>
  );
}

type Form = { name: string; objective: string; metric: string; ring: string; target: string; url: string };

function NewMissionDialog({
  app,
  open,
  onOpenChange,
  metrics,
  crew,
}: {
  app: string;
  open: boolean;
  onOpenChange: (o: boolean) => void;
  metrics: MissionMetric[];
  crew: boolean;
}) {
  const rings = useRings(app);
  const ringNames = (rings.data ?? []).filter((r) => r.configured).map((r) => r.ring.name);
  const lastRing = ringNames[ringNames.length - 1] ?? "";
  const blank: Form = { name: "", objective: "", metric: metrics[0]?.id ?? "", ring: lastRing, target: String(metrics[0]?.default ?? ""), url: "" };
  const [f, setF] = useState<Form>(blank);
  const [goal, setGoal] = useState("");
  const [why, setWhy] = useState("");
  const create = useCreateMission(app);
  const draft = useDraftMission(app);
  const mm = metrics.find((m) => m.id === f.metric);

  const set = (k: keyof Form, v: string) => setF((p) => ({ ...p, [k]: v }));
  const pickMetric = (id: string) => {
    const m = metrics.find((x) => x.id === id);
    setF((p) => ({ ...p, metric: id, target: m ? String(m.default) : p.target }));
  };
  const reset = (o: boolean) => {
    if (!o) {
      setF(blank);
      setGoal("");
      setWhy("");
    }
    onOpenChange(o);
  };
  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    create.mutate(
      {
        name: f.name.trim(),
        objective: f.objective.trim(),
        metric: f.metric,
        ring: mm?.per_ring ? f.ring || lastRing : undefined,
        target: Number(f.target),
        url: f.metric === "a11y_issues" && f.url.trim() ? f.url.trim() : undefined,
      },
      { onSuccess: () => reset(false) },
    );
  };
  const askDraft = () =>
    draft.mutate(goal, {
      onSuccess: (d) => {
        setF({
          name: d.mission.name,
          objective: d.mission.objective,
          metric: d.mission.metric,
          ring: d.mission.ring || lastRing,
          target: String(d.mission.target),
          url: d.mission.url ?? "",
        });
        setWhy(d.why);
      },
    });

  return (
    <Dialog open={open} onOpenChange={reset}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>New mission</DialogTitle>
          <DialogDescription>
            A standing goal: Ring Promoter measures it, shows how each release moves it, and asks the crew for
            suggestions when it slips.
          </DialogDescription>
        </DialogHeader>
        {crew && (
          <div className="space-y-2 rounded-md border border-dashed p-3">
            <Label htmlFor="mission-goal">Describe the goal in your own words</Label>
            <div className="flex gap-2">
              <Input
                id="mission-goal"
                value={goal}
                maxLength={500}
                placeholder="e.g. checkout should feel instant"
                onChange={(e) => setGoal(e.target.value)}
              />
              <Button type="button" variant="outline" disabled={!goal.trim() || draft.isPending} onClick={askDraft}>
                {draft.isPending ? <Loader2 className="size-4 animate-spin" /> : <Sparkles className="size-4" />}
                Draft
              </Button>
            </div>
            {why && <p className="text-xs text-muted-foreground">Crew: {why}</p>}
          </div>
        )}
        <form id="mission-form" onSubmit={submit} className="grid gap-3 sm:grid-cols-2">
          <div className="space-y-1.5 sm:col-span-2">
            <Label htmlFor="mission-name">Name</Label>
            <Input id="mission-name" required maxLength={80} value={f.name} onChange={(e) => set("name", e.target.value)} />
          </div>
          <div className="space-y-1.5 sm:col-span-2">
            <Label htmlFor="mission-objective">Objective</Label>
            <Input
              id="mission-objective"
              maxLength={500}
              value={f.objective}
              placeholder="What success looks like, for the crew"
              onChange={(e) => set("objective", e.target.value)}
            />
          </div>
          <div className="space-y-1.5 sm:col-span-2">
            <Label htmlFor="mission-metric">Metric</Label>
            <Select value={f.metric} onValueChange={pickMetric}>
              <SelectTrigger id="mission-metric" className="w-full">
                <SelectValue placeholder="Choose a metric" />
              </SelectTrigger>
              <SelectContent>
                {metrics.map((m) => (
                  <SelectItem key={m.id} value={m.id}>
                    {m.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {mm && <p className="text-xs text-muted-foreground">{mm.help}</p>}
          </div>
          {mm?.per_ring && (
            <div className="space-y-1.5">
              <Label htmlFor="mission-ring">Ring</Label>
              <Select value={f.ring || lastRing} onValueChange={(v) => set("ring", v)}>
                <SelectTrigger id="mission-ring" className="w-full">
                  <SelectValue placeholder="Ring" />
                </SelectTrigger>
                <SelectContent>
                  {ringNames.map((r) => (
                    <SelectItem key={r} value={r}>
                      {r}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
          <div className="space-y-1.5">
            <Label htmlFor="mission-target">
              Target ({mm?.better === "higher" ? "at least" : "at most"}
              {mm?.unit ? `, ${mm.unit}` : ""})
            </Label>
            <Input
              id="mission-target"
              type="number"
              required
              min={0}
              step="any"
              value={f.target}
              onChange={(e) => set("target", e.target.value)}
            />
          </div>
          {f.metric === "a11y_issues" && (
            <div className="space-y-1.5 sm:col-span-2">
              <Label htmlFor="mission-url">Page to check (optional)</Label>
              <Input
                id="mission-url"
                type="url"
                value={f.url}
                placeholder="Default: the ring's web link"
                onChange={(e) => set("url", e.target.value)}
              />
            </div>
          )}
        </form>
        <DialogFooter>
          <Button variant="outline" onClick={() => reset(false)}>
            Cancel
          </Button>
          <Button type="submit" form="mission-form" disabled={create.isPending || !f.name.trim()}>
            {create.isPending && <Loader2 className="size-4 animate-spin" />}
            Create mission
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** Standing goals the AI crew works toward, with their trend and evidence. */
export function MissionsPanel({ app }: { app: string }) {
  const { data } = useMissions(app);
  const [open, setOpen] = useState(false);
  if (!data) return null;
  const counts = data.missions.reduce<Record<MissionStatus, number>>(
    (acc, m) => ({ ...acc, [m.status]: acc[m.status] + 1 }),
    { met: 0, at_risk: 0, missed: 0, no_data: 0 },
  );
  const order: MissionStatus[] = ["missed", "at_risk", "met", "no_data"];
  const sorted = [...data.missions].sort((a, b) => order.indexOf(a.status) - order.indexOf(b.status));
  const every = data.interval_seconds >= 60 ? `${Math.round(data.interval_seconds / 60)}m` : `${data.interval_seconds}s`;
  return (
    <section className="rounded-xl border bg-card" aria-labelledby="missions-heading">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 border-b px-4 py-3">
        <h2 id="missions-heading" className="rp-heading-panel flex items-center gap-2">
          <Target aria-hidden className="size-4 text-muted-foreground" />
          Missions
        </h2>
        <span className="text-xs text-muted-foreground">
          measured every {every}
          {data.crew ? (data.auto_suggest ? " · the crew is asked when a mission slips" : " · ask the crew for suggestions") : " · no AI crew configured"}
        </span>
        <span className="ml-auto flex items-center gap-3 text-xs">
          {order
            .filter((s) => counts[s] > 0)
            .map((s) => (
              <span key={s} className="inline-flex items-center gap-1.5">
                <span className="size-1.5 rounded-full" style={{ background: STATUS[s].color }} aria-hidden />
                {counts[s]} {STATUS[s].label.toLowerCase()}
              </span>
            ))}
        </span>
        <Button size="sm" className="h-7" onClick={() => setOpen(true)}>
          <Plus className="size-3.5" />
          New mission
        </Button>
      </div>
      {sorted.length === 0 ? (
        <p className="p-4 text-sm text-muted-foreground">
          No missions yet. Create one, or add <code className="font-mono">missions:</code> to the app in the config.
        </p>
      ) : (
        <div className="grid items-start gap-3 p-4 lg:grid-cols-2 2xl:grid-cols-3">
          {sorted.map((m) => (
            <MissionCard key={m.id} app={app} m={m} crew={data.crew} />
          ))}
        </div>
      )}
      <NewMissionDialog app={app} open={open} onOpenChange={setOpen} metrics={data.metrics} crew={data.crew} />
    </section>
  );
}
