"use client";

import { useId, useMemo } from "react";
import { motion, useReducedMotion } from "motion/react";
import type { Checkpoint, DevOpsLevel, LevelStatus } from "@/lib/types";
import { cn } from "@/lib/utils";

/**
 * The seven levels as a conveyor: a version (the parcel) rides the belt from
 * Save to Budget, passing a checkpoint arch at every level that has one —
 * the way luggage passes airport security. A parcel stops in front of the
 * first enforced checkpoint that fails (HOLD), otherwise at the first level
 * not yet built.
 *
 * Pure SVG + motion; everything is drawn on a fixed 1000×300 viewBox and
 * scales with its container.
 */

const W = 1000;
const H = 300;
// The belt runs on a gentle diagonal so it reads as receding into depth.
const X0 = 70;
const X1 = 960;
const Y0 = 232;
const Y1 = 150;
const STATION_COUNT = 7;

function at(t: number) {
  return { x: X0 + (X1 - X0) * t, y: Y0 + (Y1 - Y0) * t, s: 1 - 0.32 * t };
}

function stationT(i: number) {
  return (i + 0.5) / STATION_COUNT;
}

const STATUS_FILL: Record<LevelStatus, string> = {
  done: "var(--status-good)",
  partial: "var(--status-warning)",
  missing: "transparent",
};

export function checkpointTone(cps: Checkpoint[]): "pass" | "fail" | "warn" | "off" {
  if (cps.length === 0) return "off";
  if (cps.some((c) => c.status === "fail" && c.enforced)) return "fail";
  if (cps.some((c) => c.status === "fail")) return "warn";
  if (cps.some((c) => c.status === "missing" || c.status === "stale")) return "warn";
  if (cps.every((c) => c.status === "off")) return "off";
  return "pass";
}

const ARCH_STROKE = {
  pass: "var(--status-good)",
  fail: "var(--status-critical)",
  warn: "var(--status-warning)",
  off: "var(--muted-foreground)",
} as const;

/** Where the parcel stops: index of the level it waits at (7 = all clear). */
export function parcelStop(levels: DevOpsLevel[]): { index: number; hold: boolean } {
  for (let i = 0; i < levels.length; i++) {
    if (checkpointTone(levels[i].checkpoints) === "fail") return { index: i, hold: true };
    if (levels[i].status === "missing") return { index: i, hold: false };
  }
  return { index: levels.length, hold: false };
}

export function ConveyorBelt({
  levels,
  selected,
  onSelect,
  version,
}: {
  levels: DevOpsLevel[];
  selected: number;
  onSelect: (n: number) => void;
  /** Label printed on the parcel (the newest version), optional. */
  version?: string;
}) {
  const reduce = useReducedMotion();
  const gid = useId().replace(/:/g, "");
  const stop = useMemo(() => parcelStop(levels), [levels]);
  // The parcel parks just before the station it waits at.
  const parkT =
    stop.index >= levels.length ? 0.995 : Math.max(0.02, stationT(stop.index) - 0.075);
  const park = at(parkT);
  const start = at(0.005);

  return (
    <svg
      viewBox={`0 0 ${W} ${H}`}
      className="h-auto w-full select-none"
      role="group"
      aria-label="DevOps conveyor: seven levels from save to error budget"
    >
      <defs>
        <linearGradient id={`${gid}-belt`} x1="0" x2="1" y1="0" y2="0">
          <stop offset="0" stopColor="var(--muted)" stopOpacity="0.95" />
          <stop offset="1" stopColor="var(--muted)" stopOpacity="0.45" />
        </linearGradient>
        <pattern id={`${gid}-dots`} width="18" height="18" patternUnits="userSpaceOnUse">
          <circle cx="1.5" cy="1.5" r="1" fill="var(--border)" />
        </pattern>
      </defs>

      {/* floor */}
      <rect width={W} height={H} fill={`url(#${gid}-dots)`} opacity="0.6" />

      {/* belt body: a parallelogram that narrows with distance */}
      <Belt gid={gid} reduce={!!reduce} />

      {/* stations, back to front so nearer ones overlap farther ones */}
      {[...levels].reverse().map((lv) => {
        const i = lv.n - 1;
        const p = at(stationT(i));
        return (
          <Station
            key={lv.id}
            level={lv}
            x={p.x}
            y={p.y}
            s={p.s}
            active={selected === lv.n}
            onSelect={() => onSelect(lv.n)}
          />
        );
      })}

      {/* the parcel */}
      <motion.g
        initial={reduce ? false : { x: start.x, y: start.y }}
        animate={{ x: park.x, y: park.y }}
        transition={{ duration: reduce ? 0 : 2.4, ease: [0.22, 1, 0.36, 1] }}
        style={reduce ? { transform: `translate(${park.x}px, ${park.y}px)` } : undefined}
      >
        <Parcel s={at(parkT).s} label={version} hold={stop.hold} />
      </motion.g>
    </svg>
  );
}

function Belt({ gid, reduce }: { gid: string; reduce: boolean }) {
  const half0 = 34;
  const half1 = 34 * 0.68;
  const pts = [
    [X0 - 40, Y0 + half0 * 0.55],
    [X1 + 30, Y1 + half1 * 0.55],
    [X1 + 30, Y1 - half1 * 0.55],
    [X0 - 40, Y0 - half0 * 0.55],
  ];
  // slats: short lines across the belt, animated by dash offset along the rail
  return (
    <g>
      <polygon
        points={pts.map((p) => p.join(",")).join(" ")}
        fill={`url(#${gid}-belt)`}
        stroke="var(--border)"
        strokeWidth="1.5"
      />
      {/* side rail (front edge) */}
      <line
        x1={pts[0][0]}
        y1={pts[0][1] + 6}
        x2={pts[1][0]}
        y2={pts[1][1] + 4}
        stroke="var(--foreground)"
        strokeOpacity="0.18"
        strokeWidth="5"
        strokeLinecap="round"
      />
      {/* moving slats along the centre line */}
      <line
        x1={X0 - 40}
        y1={Y0}
        x2={X1 + 30}
        y2={Y1}
        stroke="var(--foreground)"
        strokeOpacity="0.16"
        strokeWidth="30"
        strokeDasharray="2 14"
        className={reduce ? undefined : "rp-belt-run"}
      />
    </g>
  );
}

function Station({
  level,
  x,
  y,
  s,
  active,
  onSelect,
}: {
  level: DevOpsLevel;
  x: number;
  y: number;
  s: number;
  active: boolean;
  onSelect: () => void;
}) {
  const tone = checkpointTone(level.checkpoints);
  const archW = 62 * s;
  const archH = 92 * s;
  const r = 17 * s;
  const missing = level.status === "missing";
  const label = `Level ${level.n} ${level.name} — ${level.status}${
    level.checkpoints.length ? `, checkpoint ${tone}` : ""
  }`;
  return (
    <g
      role="button"
      tabIndex={0}
      aria-label={label}
      aria-pressed={active}
      onClick={onSelect}
      onKeyDown={(e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          onSelect();
        }
      }}
      className="cursor-pointer outline-none [&:focus-visible_.rp-st-ring]:opacity-100"
    >
      <title>{label}</title>
      {/* checkpoint arch: two posts and a lintel over the belt */}
      {level.checkpoints.length > 0 && (
        <g>
          <path
            d={`M ${x - archW / 2} ${y + 14 * s} V ${y - archH} H ${x + archW / 2} V ${y + 14 * s}`}
            fill="none"
            stroke="var(--card)"
            strokeWidth={13 * s}
            strokeLinejoin="round"
            strokeLinecap="round"
          />
          <path
            d={`M ${x - archW / 2} ${y + 14 * s} V ${y - archH} H ${x + archW / 2} V ${y + 14 * s}`}
            fill="none"
            stroke={ARCH_STROKE[tone]}
            strokeOpacity={tone === "off" ? 0.35 : 0.9}
            strokeWidth={3 * s}
            strokeDasharray={tone === "off" ? `${4 * s} ${4 * s}` : undefined}
            strokeLinejoin="round"
          />
          {/* scanner beacon on the lintel */}
          <circle
            cx={x}
            cy={y - archH}
            r={4.5 * s}
            fill={ARCH_STROKE[tone]}
            className={tone === "fail" ? "rp-beacon" : undefined}
          />
        </g>
      )}

      {/* machine block for the station */}
      <rect
        x={x - 20 * s}
        y={y - 38 * s}
        width={40 * s}
        height={26 * s}
        rx={5 * s}
        fill={missing ? "transparent" : "var(--card)"}
        stroke={missing ? "var(--muted-foreground)" : STATUS_FILL[level.status]}
        strokeOpacity={missing ? 0.5 : 0.85}
        strokeDasharray={missing ? `${3 * s} ${3 * s}` : undefined}
        strokeWidth={1.6}
      />
      <text
        x={x}
        y={y - 21 * s}
        textAnchor="middle"
        className="fill-foreground font-mono"
        style={{ fontSize: 9.5 * s, letterSpacing: "0.06em" }}
        opacity={missing ? 0.55 : 0.9}
      >
        {level.verb.toUpperCase()}
      </text>

      {/* numbered disc on a stalk, like a station sign */}
      <line
        x1={x + archW / 2 + 6 * s}
        y1={y - archH - 4 * s}
        x2={x + archW / 2 + 6 * s}
        y2={y - archH - 22 * s}
        stroke="var(--border)"
        strokeWidth={2}
      />
      <circle
        className="rp-st-ring opacity-0 transition-opacity"
        cx={x + archW / 2 + 6 * s}
        cy={y - archH - 22 * s - r}
        r={r + 5 * s}
        fill="none"
        stroke="var(--ring)"
        strokeWidth={2}
      />
      <circle
        cx={x + archW / 2 + 6 * s}
        cy={y - archH - 22 * s - r}
        r={r}
        fill={active ? "var(--foreground)" : "var(--card)"}
        stroke={missing ? "var(--muted-foreground)" : STATUS_FILL[level.status]}
        strokeWidth={2.2}
      />
      <text
        x={x + archW / 2 + 6 * s}
        y={y - archH - 22 * s - r + 6.5 * s}
        textAnchor="middle"
        className={cn("font-display", active ? "fill-background" : "fill-foreground")}
        style={{ fontSize: 18 * s, fontWeight: 600 }}
      >
        {level.n}
      </text>
    </g>
  );
}

function Parcel({ s, label, hold }: { s: number; label?: string; hold: boolean }) {
  const w = 46 * s;
  const h = 32 * s;
  const d = 12 * s; // depth offset for the pseudo-3D top/side
  return (
    <g transform={`translate(${-w / 2}, ${-h - 4 * s})`}>
      {/* top face */}
      <polygon
        points={`0,0 ${d},${-d * 0.7} ${w + d},${-d * 0.7} ${w},0`}
        fill="var(--chart-1)"
        opacity="0.75"
      />
      {/* side face */}
      <polygon
        points={`${w},0 ${w + d},${-d * 0.7} ${w + d},${h - d * 0.7} ${w},${h}`}
        fill="var(--chart-1)"
        opacity="0.55"
      />
      {/* front face */}
      <rect width={w} height={h} rx={2} fill="var(--chart-1)" />
      {/* tape */}
      <rect x={w / 2 - 3 * s} width={6 * s} height={h} fill="var(--background)" opacity="0.25" />
      {label && (
        <text
          x={w / 2}
          y={h / 2 + 3.5 * s}
          textAnchor="middle"
          className="fill-white font-mono"
          style={{ fontSize: 9 * s, fontWeight: 600 }}
        >
          {label.length > 9 ? label.slice(0, 8) + "…" : label}
        </text>
      )}
      {hold && (
        <g transform={`translate(${w / 2}, ${-d - 10 * s})`}>
          <rect
            x={-22 * s}
            y={-11 * s}
            width={44 * s}
            height={16 * s}
            rx={3 * s}
            fill="var(--status-critical)"
          />
          <text
            textAnchor="middle"
            y={1.5 * s}
            className="fill-white font-mono"
            style={{ fontSize: 9.5 * s, fontWeight: 700, letterSpacing: "0.1em" }}
          >
            HOLD
          </text>
        </g>
      )}
    </g>
  );
}
