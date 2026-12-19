"use client";

import { RefreshCcw } from "lucide-react";
import { useGoAround } from "@/lib/queries";

function seconds(s: number): string {
  if (s >= 60 && s % 60 === 0) return `${s / 60} min`;
  if (s >= 60) return `${Math.round(s / 6) / 10} min`;
  return `${s}s`;
}

/** One line on the Rings tab: what happens when a deploy of this app fails. */
export function GoAroundNote({ app }: { app: string }) {
  const { data: g } = useGoAround(app);
  if (!g) return null;

  const on = g.max_attempts > 0;
  return (
    <p className="flex items-start gap-2 rounded-lg border bg-card px-3 py-2.5 text-sm">
      <RefreshCcw aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
      {on ? (
        <span>
          <span className="font-medium">Go-around is on.</span>{" "}
          <span className="text-muted-foreground">
            A failed deploy tries again up to {g.max_attempts} more time
            {g.max_attempts === 1 ? "" : "s"}, waiting {seconds(g.backoff_seconds)} first and
            doubling up to {seconds(g.max_backoff_seconds)}.{" "}
            {g.ai
              ? "The AI crew picks the remedy between tries, using known issues."
              : "Built-in rules pick the remedy between tries."}
            {g.auto_fix ? " If every try fails, the fixer agent drafts a permanent fix." : ""}{" "}
            Gates, security blocks and AI no-gos never go around.
          </span>
        </span>
      ) : (
        <span className="text-muted-foreground">
          <span className="font-medium text-foreground">Go-around is off.</span> A failed deploy
          stops after one try. Set <code className="font-mono text-xs">go_around.max_attempts</code>{" "}
          for this app in the server config to try again automatically.
        </span>
      )}
    </p>
  );
}
