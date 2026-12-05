"use client";

import { Bot, Loader2, Sparkles } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { useCopilot, useCrewReview } from "@/lib/queries";
import { useNow } from "@/lib/use-now";
import type { CrewVerdict } from "@/lib/types";
import { cn } from "@/lib/utils";

const TONE: Record<CrewVerdict, string> = {
  go: "text-[var(--status-good)]",
  check: "text-[var(--status-warning)]",
  no_go: "text-[var(--status-critical)]",
  unknown: "text-muted-foreground",
};

/**
 * The AI checkpoint inside the Seed / Promote dialogs. The crew's review runs
 * in the background job (models can take longer than a request may wait), so
 * this shows the cached verdict for this exact hop, lets the operator ask the
 * crew before committing, and — in CoPilot — offers the audited override.
 *
 * Returns nothing in Pilot or when no crew is configured.
 */
export function AiCheckpointField({
  app,
  ring,
  version,
  override,
  onOverrideChange,
  reason,
  onReasonChange,
}: {
  app: string;
  ring: string | undefined;
  version: string;
  override: boolean;
  onOverrideChange: (v: boolean) => void;
  reason: string;
  onReasonChange: (v: string) => void;
}) {
  const { data } = useCopilot(app);
  const review = useCrewReview(app);
  const now = useNow(15_000);
  if (!data || data.mode === "pilot" || data.crew.length === 0 || !ring) return null;

  const cached = version
    ? data.reviews.find((r) => r.ring === ring && r.version === version)
    : undefined;
  const fresh = cached && now - new Date(cached.at).getTime() < 10 * 60_000;
  const noGo = fresh && cached.verdict === "no_go";
  const copilot = data.mode === "copilot";

  return (
    <div className="space-y-2 rounded-md border p-3 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        <Bot className="size-4 text-muted-foreground" aria-hidden />
        <span className="font-medium">AI checkpoint</span>
        <span className="text-xs text-muted-foreground">
          {copilot ? "CoPilot" : "AutoPilot"} · {data.crew.filter((a) => !a.fixer || a.levels?.length).length} agents
        </span>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="ml-auto h-7"
          disabled={!version || review.isPending}
          onClick={() => review.mutate({ ring, version })}
        >
          {review.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <Sparkles className="size-3.5" />}
          {fresh ? "Ask again" : "Ask the crew now"}
        </Button>
      </div>

      {fresh ? (
        <p>
          <span className={cn("font-mono text-xs font-semibold uppercase", TONE[cached.verdict])}>
            {cached.verdict.replace("_", "-")}
          </span>{" "}
          <span className="text-muted-foreground">{cached.summary}</span>
        </p>
      ) : (
        <p className="text-xs text-muted-foreground">
          {version
            ? "The crew reviews this hop when it runs. Ask now to see the verdict before you commit."
            : "Choose a version to let the crew review it."}
        </p>
      )}

      {noGo && !copilot && (
        <p className="text-xs text-[var(--status-critical)]">
          AutoPilot has no override: fix what the crew found, or switch the app to CoPilot.
        </p>
      )}

      {copilot && (noGo || override) && (
        <div className="space-y-2 border-t pt-2">
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={override}
              onChange={(e) => onOverrideChange(e.target.checked)}
              className="size-4 accent-current"
            />
            Override the AI crew&apos;s no-go
          </label>
          {override && (
            <div className="space-y-1">
              <Label htmlFor="ai-override-reason" className="text-xs">
                Reason (recorded in the audit log)
              </Label>
              <textarea
                id="ai-override-reason"
                value={reason}
                onChange={(e) => onReasonChange(e.target.value)}
                rows={2}
                className="w-full rounded-md border bg-background px-2 py-1.5 text-sm"
                placeholder="e.g. CVE is not reachable in our build; fix tracked in SEC-142"
              />
            </div>
          )}
        </div>
      )}
    </div>
  );
}
