"use client";

import { Activity, AlertTriangle, Gauge } from "lucide-react";
import { RelativeTime } from "@/components/relative-time";
import { useObservability } from "@/lib/queries";
import type { ErrorBudget, ProbeSample, RingObservability } from "@/lib/types";
import { cn } from "@/lib/utils";

function fmtDur(sec: number): string {
  const s = Math.max(0, sec);
  if (s >= 86400) return `${(s / 86400).toFixed(1)}d`;
  if (s >= 3600) return `${(s / 3600).toFixed(1)}h`;
  if (s >= 60) return `${Math.round(s / 60)}m`;
  return `${Math.round(s)}s`;
}

/** Latency bars; a down sample is a full-height critical bar. */
function Spark({ series, baseline }: { series: ProbeSample[]; baseline: number }) {
  const W = 240;
  const H = 40;
  if (series.length === 0) {
    return <div className="flex h-10 items-center text-xs text-muted-foreground">waiting for the first probe…</div>;
  }
  const maxLat = Math.max(1, ...series.map((s) => s.latency_ms), baseline * 1.5);
  const bw = W / Math.max(series.length, 30);
  const by = H - (baseline / maxLat) * H;
  return (
    <svg viewBox={`0 0 ${W} ${H}`} className="h-10 w-full" preserveAspectRatio="none" aria-hidden>
      {series.map((s, i) => {
        const h = s.up ? Math.max(1.5, (s.latency_ms / maxLat) * H) : H;
        return (
          <rect
            key={i}
            x={i * bw}
            y={H - h}
            width={Math.max(1, bw - 1)}
            height={h}
            fill={s.up ? "var(--chart-2)" : "var(--status-critical)"}
            opacity={s.up ? 0.75 : 0.95}
          />
        );
      })}
      {baseline > 0 && (
        <line x1="0" x2={W} y1={by} y2={by} stroke="var(--foreground)" strokeOpacity="0.4" strokeDasharray="3 3" />
      )}
    </svg>
  );
}

function BudgetBar({ b }: { b: ErrorBudget }) {
  const left = Math.max(0, Math.min(1, b.remaining_ratio));
  const tone =
    b.status === "exhausted"
      ? "var(--status-critical)"
      : b.status === "warning"
        ? "var(--status-warning)"
        : "var(--status-good)";
  return (
    <div className="space-y-1.5">
      <div className="flex items-baseline justify-between gap-2 text-xs">
        <span className="font-medium">
          Error budget · {b.target}% SLO
        </span>
        <span className="font-mono tabular-nums" style={{ color: tone }}>
          {b.exhausted ? "exhausted" : `${Math.round(left * 100)}% left`}
        </span>
      </div>
      <div
        className="h-2 overflow-hidden rounded-full bg-muted"
        role="meter"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(left * 100)}
        aria-label="Error budget remaining"
      >
        <div className="h-full rounded-full transition-[width] duration-700" style={{ width: `${left * 100}%`, background: tone }} />
      </div>
      <p className="text-[11px] text-muted-foreground">
        {fmtDur(b.consumed_seconds)} of {fmtDur(b.allowed_seconds)} used ·{" "}
        {b.burn_rate > 0 ? `burning ${b.burn_rate.toFixed(1)}×` : "no burn"} · observed{" "}
        {fmtDur(b.coverage_seconds)} of {fmtDur(b.window_seconds)}
      </p>
    </div>
  );
}

function RingCard({ r }: { r: RingObservability }) {
  const st = r.stats;
  const hasData = st.samples > 0;
  return (
    <div className={cn("space-y-3 rounded-lg border p-3", !r.watched && "opacity-60")}>
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span
            className={cn(
              "size-2 rounded-full",
              !hasData ? "bg-muted-foreground/40" : st.up ? "bg-[var(--status-good)]" : "bg-[var(--status-critical)] animate-pulse",
            )}
            aria-hidden
          />
          <span className="font-medium">{r.ring.label}</span>
        </div>
        {st.spike && (
          <span className="inline-flex items-center gap-1 rounded border border-[var(--status-warning)]/40 px-1.5 py-px font-mono text-[10px] text-[var(--status-warning)]">
            <AlertTriangle className="size-3" aria-hidden /> SPIKE
          </span>
        )}
      </div>
      {!r.watched ? (
        <p className="text-xs text-muted-foreground">
          {r.configured ? "No health_url — not watched." : "Ring not configured."}
        </p>
      ) : (
        <>
          <Spark series={r.series} baseline={st.baseline_ms} />
          <dl className="grid grid-cols-3 gap-2 text-xs">
            <div>
              <dt className="text-muted-foreground">Uptime</dt>
              <dd className="font-mono tabular-nums">{hasData ? `${st.uptime.toFixed(2)}%` : "—"}</dd>
            </div>
            <div>
              <dt className="text-muted-foreground">p50 / p95</dt>
              <dd className="font-mono tabular-nums">{hasData ? `${st.p50_ms}/${st.p95_ms}ms` : "—"}</dd>
            </div>
            <div>
              <dt className="text-muted-foreground">Now vs normal</dt>
              <dd className={cn("font-mono tabular-nums", st.spike && "text-[var(--status-warning)]")}>
                {hasData ? `${Math.round(st.recent_ms)} / ${Math.round(st.baseline_ms)}ms` : "—"}
              </dd>
            </div>
          </dl>
          {!st.up && st.last_error && (
            <p className="truncate text-[11px] text-[var(--status-critical)]" title={st.last_error}>
              {st.last_error}
            </p>
          )}
          {r.budget && <BudgetBar b={r.budget} />}
          {hasData && st.since && (
            <p className="text-[11px] text-muted-foreground">
              {st.samples} samples since <RelativeTime iso={st.since} /> · {st.incidents} incident
              {st.incidents === 1 ? "" : "s"}
            </p>
          )}
        </>
      )}
    </div>
  );
}

/** Level 6 + 7: built-in monitoring and error budgets for one app. */
export function ObservabilityPanel({ app }: { app: string }) {
  const { data } = useObservability(app);
  if (!data) return null;
  return (
    <section className="rounded-xl border bg-card" aria-labelledby="obs-heading">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b px-4 py-3">
        <h2 id="obs-heading" className="rp-heading-panel flex items-center gap-2">
          <Activity aria-hidden className="size-4 text-muted-foreground" />
          Observability &amp; error budgets
        </h2>
        <span className="text-xs text-muted-foreground">
          {data.enabled ? `built-in prober · every ${data.interval_seconds}s` : "prober disabled"}
        </span>
        {data.slo ? (
          <span className="ml-auto inline-flex items-center gap-1 text-xs text-muted-foreground">
            <Gauge className="size-3.5" aria-hidden />
            SLO {data.slo.target}% on {data.slo.rings.join(", ")}
            {data.slo.enforce ? " · enforced checkpoint" : " · advisory"}
          </span>
        ) : (
          <span className="ml-auto text-xs text-muted-foreground">
            No SLO — add <code className="font-mono">slo: {"{ target: 99.9 }"}</code> to track an error budget
          </span>
        )}
      </div>
      <div className="grid gap-3 p-4 sm:grid-cols-2 xl:grid-cols-4">
        {data.rings.map((r) => (
          <RingCard key={r.ring.name} r={r} />
        ))}
      </div>
    </section>
  );
}
