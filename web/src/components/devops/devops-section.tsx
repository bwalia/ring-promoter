"use client";

import { useState } from "react";
import { Bot, Check, CircleDashed, CircleDot, ExternalLink, ShieldCheck, X } from "lucide-react";
import { ConveyorBelt, checkpointTone, parcelStop } from "@/components/devops/conveyor-belt";
import { DepartureBoard } from "@/components/devops/departure-board";
import { useCopilot, useDevOps, useRings } from "@/lib/queries";
import type { AIAgent, Checkpoint, DevOpsLevel, LevelStatus } from "@/lib/types";
import { cn } from "@/lib/utils";

const STATUS_LABEL: Record<LevelStatus, string> = {
  done: "In place",
  partial: "Partly there",
  missing: "Missing",
};

const STATUS_ICON: Record<LevelStatus, typeof Check> = {
  done: Check,
  partial: CircleDot,
  missing: CircleDashed,
};

const CP_TONE: Record<string, string> = {
  pass: "border-[var(--status-good)]/40 text-[var(--status-good)]",
  fail: "border-[var(--status-critical)]/40 text-[var(--status-critical)]",
  missing: "border-[var(--status-warning)]/40 text-[var(--status-warning)]",
  stale: "border-[var(--status-warning)]/40 text-[var(--status-warning)]",
  off: "border-border text-muted-foreground",
};

/** Numbered level chips, like a stepper. The selected one is filled. */
function LevelChips({
  levels,
  selected,
  onSelect,
}: {
  levels: DevOpsLevel[];
  selected: number;
  onSelect: (n: number) => void;
}) {
  return (
    <div role="tablist" aria-label="DevOps levels" className="flex gap-1.5 overflow-x-auto pb-1">
      {levels.map((l) => {
        const active = l.n === selected;
        const Icon = STATUS_ICON[l.status];
        return (
          <button
            key={l.id}
            role="tab"
            aria-selected={active}
            onClick={() => onSelect(l.n)}
            className={cn(
              "flex shrink-0 items-center gap-2 rounded-full border-2 px-3 py-1 text-sm transition-colors",
              active
                ? "border-foreground bg-foreground text-background"
                : "border-border hover:border-foreground/40",
            )}
          >
            <span className="font-display font-semibold">{l.n}</span>
            <span className={cn("font-mono text-xs tracking-wide", !active && "hidden sm:inline")}>
              {l.name.toUpperCase()}
            </span>
            <Icon
              aria-label={STATUS_LABEL[l.status]}
              className={cn(
                "size-3.5",
                l.status === "done" && !active && "text-[var(--status-good)]",
                l.status === "partial" && !active && "text-[var(--status-warning)]",
                l.status === "missing" && "opacity-60",
              )}
            />
          </button>
        );
      })}
    </div>
  );
}

function CheckpointPill({ c }: { c: Checkpoint }) {
  return (
    <li
      className={cn("flex items-start gap-2 rounded-md border px-2.5 py-2", CP_TONE[c.status] ?? CP_TONE.off)}
      title={c.detail}
    >
      <ShieldCheck className="mt-0.5 size-4 shrink-0" aria-hidden />
      <div className="min-w-0 text-sm">
        <div className="flex flex-wrap items-center gap-x-2">
          <span className="font-medium text-foreground">{c.label}</span>
          <span className="font-mono text-[10px] uppercase">{c.status}</span>
          {c.enforced && <span className="text-[10px] text-muted-foreground">enforced</span>}
        </div>
        {c.detail && <p className="truncate text-xs text-muted-foreground">{c.detail}</p>}
      </div>
    </li>
  );
}

function LevelDetail({ level, crew }: { level: DevOpsLevel; crew: AIAgent[] }) {
  const staff = crew.filter((a) => !a.fixer && (!a.levels?.length || a.levels.includes(level.id)));
  return (
    <div className="grid gap-4 rounded-lg border bg-background/40 p-4 md:grid-cols-3">
      <div className="space-y-2">
        <p className="font-mono text-xs uppercase tracking-widest text-muted-foreground">
          Level {level.n} · {level.verb}
        </p>
        <h3 className="rp-heading-toolbar">{level.name}</h3>
        <p className="text-sm text-muted-foreground">{level.problem}</p>
        <p className="text-sm">
          Status: <span className="font-medium">{STATUS_LABEL[level.status]}</span>
        </p>
        {level.next && (
          <p className="rounded-md border border-dashed p-2 text-sm">
            <span className="font-medium">Next step: </span>
            {level.next}
          </p>
        )}
      </div>
      <div className="space-y-2">
        <h4 className="text-sm font-medium">Evidence</h4>
        <ul className="space-y-1.5">
          {level.evidence.map((e) => (
            <li key={e.label} className="flex items-start gap-2 text-sm">
              {e.ok ? (
                <Check className="mt-0.5 size-4 shrink-0 text-[var(--status-good)]" aria-label="ok" />
              ) : (
                <X className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-label="not yet" />
              )}
              <div className="min-w-0">
                <span>{e.label}</span>
                {e.detail && (
                  <span className="block truncate text-xs text-muted-foreground" title={e.detail}>
                    {e.url ? (
                      <a href={e.url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 hover:underline">
                        {e.detail} <ExternalLink className="size-3" aria-hidden />
                      </a>
                    ) : (
                      e.detail
                    )}
                  </span>
                )}
              </div>
            </li>
          ))}
        </ul>
      </div>
      <div className="space-y-2">
        <h4 className="text-sm font-medium">Checkpoints</h4>
        {level.checkpoints.length === 0 ? (
          <p className="text-sm text-muted-foreground">No checkpoint at this level.</p>
        ) : (
          <ul className="space-y-1.5">
            {level.checkpoints.map((c) => (
              <CheckpointPill key={c.id} c={c} />
            ))}
          </ul>
        )}
        {staff.length > 0 && (
          <p className="flex items-start gap-1.5 pt-1 text-xs text-muted-foreground">
            <Bot className="mt-px size-3.5 shrink-0" aria-hidden />
            AI agents on duty: {staff.map((a) => a.name).join(", ")}
          </p>
        )}
      </div>
    </div>
  );
}

/**
 * The seven levels of DevOps for one app: chips, the conveyor with its
 * checkpoints, the selected level's evidence, and the airport boards.
 */
export function DevOpsSection({ app }: { app: string }) {
  const { data } = useDevOps(app);
  const rings = useRings(app);
  const copilot = useCopilot(app);
  const [picked, setPicked] = useState<number | null>(null);
  if (!data) return null;

  const stop = parcelStop(data.levels);
  const selected = picked ?? Math.min(stop.index + 1, data.levels.length);
  const level = data.levels.find((l) => l.n === selected) ?? data.levels[0];
  const newest = (rings.data ?? []).find((r) => r.configured && r.current_version)?.current_version;
  const holds = data.levels.filter((l) => checkpointTone(l.checkpoints) === "fail").length;

  return (
    <section className="space-y-4 rounded-xl border bg-card p-4" aria-labelledby="devops-heading">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h2 id="devops-heading" className="rp-heading-section">
            Seven levels of DevOps
          </h2>
          <p className="text-sm text-muted-foreground">
            Save → Test → Pack → Build → Run → Watch → Budget. Click a station for what is in place and what is next.
          </p>
        </div>
        <dl className="flex gap-5 text-sm">
          <div>
            <dt className="text-xs text-muted-foreground">Maturity</dt>
            <dd className="rp-stat font-mono tabular-nums">{data.score}%</dd>
          </div>
          <div>
            <dt className="text-xs text-muted-foreground">Reached</dt>
            <dd className="rp-stat font-mono tabular-nums">L{data.reached}</dd>
          </div>
          <div>
            <dt className="text-xs text-muted-foreground">Held at</dt>
            <dd className={cn("rp-stat font-mono tabular-nums", holds && "text-[var(--status-critical)]")}>
              {holds} checkpoint{holds === 1 ? "" : "s"}
            </dd>
          </div>
        </dl>
      </div>

      <LevelChips levels={data.levels} selected={selected} onSelect={setPicked} />

      <div className="overflow-hidden rounded-lg border bg-background/50">
        <ConveyorBelt levels={data.levels} selected={selected} onSelect={setPicked} version={newest} />
      </div>

      {level && <LevelDetail level={level} crew={copilot.data?.crew ?? []} />}

      <DepartureBoard app={app} />
    </section>
  );
}
