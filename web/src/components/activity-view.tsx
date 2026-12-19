"use client";

import { useState } from "react";
import { ActivityFeed } from "@/components/dashboard/activity-feed";
import { Button } from "@/components/ui/button";
import type { HistoryEntry } from "@/lib/types";

const FILTERS: {
  id: string;
  label: string;
  match?: (h: HistoryEntry) => boolean;
}[] = [
  { id: "all", label: "Everything" },
  { id: "failed", label: "Failures", match: (h) => h.result === "failure" },
  { id: "rollback", label: "Rollbacks", match: (h) => h.action === "rollback" },
  { id: "promote", label: "Promotions", match: (h) => h.action === "promote" },
];

/** Fleet-wide Activity place: every seed, promotion and rollback, newest first. */
export function ActivityView() {
  const [filter, setFilter] = useState("all");
  const active = FILTERS.find((f) => f.id === filter) ?? FILTERS[0];

  return (
    <div className="mx-auto max-w-4xl space-y-5 p-4 md:p-6 xl:p-8">
      <div>
        <h2 className="rp-heading-section">Activity</h2>
        <p className="text-sm text-muted-foreground">
          What changed, across every app: seeds, promotions, rollbacks and
          restarts, newest first. Click one to open that app.
        </p>
      </div>
      <div role="group" aria-label="Show" className="flex flex-wrap gap-2">
        {FILTERS.map((f) => (
          <Button
            key={f.id}
            type="button"
            size="sm"
            variant={f.id === filter ? "default" : "outline"}
            aria-pressed={f.id === filter}
            onClick={() => setFilter(f.id)}
          >
            {f.label}
          </Button>
        ))}
      </div>
      <ActivityFeed filter={active.match} limit={100} tall />
    </div>
  );
}
