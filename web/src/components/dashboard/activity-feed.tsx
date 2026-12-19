"use client";

import { RelativeTime } from "@/components/relative-time";
import { ACTION_META } from "@/components/status";
import { Skeleton } from "@/components/ui/skeleton";
import { useActivityFeed, useApps, useAppTitle } from "@/lib/queries";
import { usePrefsStore } from "@/lib/stores";
import type { HistoryEntry } from "@/lib/types";
import { cn } from "@/lib/utils";

function describe(h: HistoryEntry): string {
  switch (h.action) {
    case "seed":
      return `seeded ${h.to_version} into ${h.ring}`;
    case "promote":
      return `promoted ${h.to_version} to ${h.ring}`;
    case "rollback":
      return `rolled ${h.ring} back to ${h.to_version}`;
    case "restart":
      return `restarted ${h.ring} on ${h.to_version}`;
    default:
      return `${h.action} ${h.to_version} (${h.ring})`;
  }
}

/**
 * Recent seeds, promotions and rollbacks — across every application, or only
 * the given ones (e.g. a group's members).
 */
export function ActivityFeed({
  apps: only,
  filter,
  limit = 30,
  tall = false,
}: {
  apps?: string[];
  /** Keep only matching entries (e.g. failures). */
  filter?: (h: HistoryEntry) => boolean;
  limit?: number;
  /** Full-page use: no inner scroll box. */
  tall?: boolean;
} = {}) {
  const { data } = useApps();
  const title = useAppTitle();
  const apps = only ?? data?.apps ?? [];
  const feed = useActivityFeed(apps);
  const isPending = feed.isPending;
  const items = filter ? feed.items.filter(filter) : feed.items;
  const selectApp = usePrefsStore((s) => s.selectApp);

  return (
    <section className="rounded-xl border bg-card">
      <div className="flex items-baseline gap-2 border-b p-3">
        <h2 className="rp-heading-panel">Activity</h2>
        <p className="text-xs text-muted-foreground">
          {only ? "this group" : "all apps"}
        </p>
      </div>

      {isPending ? (
        <div className="space-y-2 p-3">
          {Array.from({ length: 6 }).map((_, i) => (
            <Skeleton key={i} className="h-9 w-full" />
          ))}
        </div>
      ) : items.length === 0 ? (
        <p className="p-6 text-center text-sm text-muted-foreground">
          {filter ? "Nothing matches this filter." : "No activity anywhere yet."}
        </p>
      ) : (
        <ol className={cn("divide-y", !tall && "max-h-[28rem] overflow-y-auto")}>
          {items.slice(0, limit).map((h) => {
            const meta = ACTION_META[h.action];
            const failed = h.result === "failure";
            return (
              <li key={`${h.app}-${h.id}`}>
                <button
                  type="button"
                  onClick={() => selectApp(h.app)}
                  className="flex w-full items-start gap-2.5 px-3 py-2.5 text-left hover:bg-muted/40"
                >
                  {meta && (
                    <meta.Icon
                      aria-hidden
                      className={cn(
                        "mt-0.5 size-4 shrink-0",
                        failed ? "text-status-critical" : "text-status-good",
                      )}
                    />
                  )}
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-sm">
                      <span className="font-medium">{title(h.app)}</span>{" "}
                      <span className="text-muted-foreground">
                        {describe(h)}
                      </span>
                    </span>
                    <span
                      className={cn(
                        "text-xs",
                        failed
                          ? "text-status-critical"
                          : "text-muted-foreground",
                      )}
                    >
                      {failed ? "failed · " : ""}
                      <RelativeTime iso={h.created_at} />
                    </span>
                  </span>
                </button>
              </li>
            );
          })}
        </ol>
      )}
    </section>
  );
}
