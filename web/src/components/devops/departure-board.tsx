"use client";

import { useMemo } from "react";
import { format } from "date-fns";
import { useHistory, useJobs, useRings, useSecurity } from "@/lib/queries";
import type { HistoryEntry, Job, RingView, SecurityEvaluation } from "@/lib/types";
import { cn } from "@/lib/utils";

/**
 * An airport monitor for one app. "Departures" lists version movements —
 * running jobs are BOARDING, finished ones DEPARTED / CANCELLED / RETURNED.
 * "On stand" lists what each ring runs right now with its live health and
 * the security checkpoint verdict for that version.
 *
 * Characters render as split-flap cells that flip when their value changes.
 */

type Tone = "ok" | "warn" | "bad" | "info" | "dim";

const TONE: Record<Tone, string> = {
  ok: "text-[var(--status-good)]",
  warn: "text-[var(--status-warning)]",
  bad: "text-[var(--status-critical)]",
  info: "text-sky-300",
  dim: "text-white/40",
};

interface Row {
  key: string;
  time: string;
  flight: string;
  to: string;
  checkpoint: { text: string; tone: Tone };
  status: { text: string; tone: Tone; blink?: boolean };
}

/** Pad/truncate to a fixed width so columns line up like a real board. */
function fit(s: string, n: number): string {
  const up = s.toUpperCase();
  return up.length > n ? up.slice(0, n - 1) + "…" : up.padEnd(n, " ");
}

function Flap({ text, width, className }: { text: string; width: number; className?: string }) {
  const chars = fit(text, width).split("");
  return (
    <span className={cn("inline-flex gap-px", className)} aria-label={text}>
      {chars.map((c, i) => (
        <span
          // keyed by char so a change remounts the cell and replays the flip
          key={`${i}-${c}`}
          aria-hidden
          className="rp-flap relative inline-flex h-[1.5em] w-[0.86em] items-center justify-center rounded-[2px] bg-white/[0.06] shadow-[inset_0_-1px_0_rgba(0,0,0,0.6)] after:absolute after:inset-x-0 after:top-1/2 after:h-px after:bg-black/50"
          style={{ animationDelay: `${i * 18}ms` }}
        >
          {c === " " ? " " : c}
        </span>
      ))}
    </span>
  );
}

function jobRow(job: Job, ringLabel: (r: string) => string): Row {
  const status: Row["status"] =
    job.status === "running" || job.status === "pending"
      ? { text: job.action === "rollback" ? "Returning" : "Boarding", tone: "warn", blink: true }
      : job.status === "success"
        ? { text: "Departed", tone: "ok" }
        : { text: "Cancelled", tone: "bad" };
  const gateFail = job.gates?.find((g) => g.verdict === "fail");
  return {
    key: `job-${job.id}`,
    time: format(new Date(job.started_at), "HH:mm"),
    flight: job.result?.version || job.gates?.[0]?.version || job.action,
    to: ringLabel(job.ring ?? ""),
    checkpoint: gateFail
      ? { text: "Held", tone: "bad" }
      : job.gates?.length
        ? { text: "Cleared", tone: "ok" }
        : { text: "—", tone: "dim" },
    status,
  };
}

function historyRow(h: HistoryEntry, ringLabel: (r: string) => string): Row {
  const ok = h.result === "success";
  const status: Row["status"] =
    h.action === "rollback"
      ? { text: ok ? "Returned" : "Ret. fail", tone: ok ? "info" : "bad" }
      : h.action === "restart"
        ? { text: ok ? "Reboarded" : "Delayed", tone: ok ? "info" : "bad" }
        : ok
          ? { text: "Departed", tone: "ok" }
          : { text: "Cancelled", tone: "bad" };
  const held = !ok && /gate|checkpoint|budget|security|sign-off|window/i.test(h.message);
  return {
    key: `h-${h.id}`,
    time: format(new Date(h.created_at), "HH:mm"),
    flight: h.to_version || h.from_version || "—",
    to: ringLabel(h.ring),
    checkpoint: held ? { text: "Held", tone: "bad" } : { text: ok ? "Cleared" : "—", tone: ok ? "ok" : "dim" },
    status,
  };
}

function standRow(r: RingView, posture: SecurityEvaluation | undefined): Row {
  const unhealthy = r.current_version && !r.live_healthy;
  const status: Row["status"] = !r.configured
    ? { text: "Closed", tone: "dim" }
    : !r.current_version
      ? { text: "Empty", tone: "dim" }
      : unhealthy
        ? { text: "Delayed", tone: "bad", blink: true }
        : { text: "On time", tone: "ok" };
  const cp: Row["checkpoint"] = !posture?.guarded
    ? { text: "Open", tone: "dim" }
    : posture.verdict === "go"
      ? { text: "Cleared", tone: "ok" }
      : posture.verdict === "no_go"
        ? { text: "Held", tone: "bad" }
        : { text: "Pending", tone: "warn" };
  return {
    key: `stand-${r.ring.name}`,
    time: r.latency_ms != null ? `${r.latency_ms}ms` : "—",
    flight: r.current_version || "—",
    to: r.ring.label,
    checkpoint: cp,
    status,
  };
}

function Board({
  title,
  cols,
  rows,
  empty,
}: {
  title: string;
  cols: [string, string, string, string, string];
  rows: Row[];
  empty: string;
}) {
  return (
    <div className="min-w-0 overflow-x-auto rounded-lg border border-black bg-[#0b0b0c] p-3 font-mono text-[11px] leading-none text-amber-300 shadow-[inset_0_0_0_1px_rgba(255,255,255,0.04),0_10px_30px_-12px_rgba(0,0,0,0.7)] sm:text-xs">
      <div className="mb-2 flex items-center justify-between gap-3 border-b border-white/10 pb-2">
        <span className="tracking-[0.3em] text-white/90">{title}</span>
        <span className="text-[10px] tracking-widest text-white/35">LIVE</span>
      </div>
      <table className="w-full border-separate border-spacing-y-1">
        <thead>
          <tr className="text-left text-[9px] tracking-[0.2em] text-white/40">
            {cols.map((c) => (
              <th key={c} className="pr-3 font-normal">
                {c}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.length === 0 ? (
            <tr>
              <td colSpan={5} className="py-3 text-white/40">
                {empty}
              </td>
            </tr>
          ) : (
            rows.map((r) => (
              <tr key={r.key}>
                <td className="pr-3">
                  <Flap text={r.time} width={5} />
                </td>
                <td className="pr-3">
                  <Flap text={r.flight} width={9} className="text-white" />
                </td>
                <td className="pr-3">
                  <Flap text={r.to} width={10} />
                </td>
                <td className="pr-3">
                  <Flap text={r.checkpoint.text} width={7} className={TONE[r.checkpoint.tone]} />
                </td>
                <td>
                  <Flap
                    text={r.status.text}
                    width={9}
                    className={cn(TONE[r.status.tone], r.status.blink && "animate-pulse")}
                  />
                </td>
              </tr>
            ))
          )}
        </tbody>
      </table>
    </div>
  );
}

export function DepartureBoard({ app }: { app: string }) {
  const rings = useRings(app);
  const history = useHistory(app);
  const jobs = useJobs();
  const security = useSecurity(app);

  const ringLabel = useMemo(() => {
    const m = new Map((rings.data ?? []).map((r) => [r.ring.name, r.ring.label]));
    return (r: string) => m.get(r) ?? r;
  }, [rings.data]);

  const departures = useMemo(() => {
    const live = (jobs.data ?? [])
      .filter((j) => j.app === app && (j.status === "running" || j.status === "pending"))
      .map((j) => jobRow(j, ringLabel));
    const past = (history.data ?? []).slice(0, 8 - Math.min(live.length, 4)).map((h) => historyRow(h, ringLabel));
    return [...live, ...past].slice(0, 8);
  }, [jobs.data, history.data, app, ringLabel]);

  const stands = useMemo(
    () =>
      (rings.data ?? [])
        .filter((r) => r.configured)
        .map((r) =>
          standRow(
            r,
            security.data?.posture.find((p) => p.ring === r.ring.name),
          ),
        )
        .reverse(),
    [rings.data, security.data],
  );

  return (
    <div className="grid gap-3 2xl:grid-cols-2">
      <Board
        title="DEPARTURES"
        cols={["TIME", "FLIGHT", "TO", "CHECKPT", "STATUS"]}
        rows={departures}
        empty="NO MOVEMENTS YET — SEED A VERSION TO START THE BELT"
      />
      <Board
        title="ON STAND"
        cols={["RTT", "FLIGHT", "RING", "CHECKPT", "STATUS"]}
        rows={stands}
        empty="NO RINGS CONFIGURED"
      />
    </div>
  );
}
