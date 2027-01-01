"use client";

import { useMemo, useRef, useState } from "react";
import { Check, Loader2, Minus, Search, X } from "lucide-react";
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
import { matchesAppQuery, parseAppQuery } from "@/lib/app-filter";
import {
  useAppTitle,
  useCreateGroup,
  useGroups,
  useUpdateGroup,
} from "@/lib/queries";
import type { AppGroup } from "@/lib/types";
import { cn } from "@/lib/utils";

type Show = "all" | "selected" | "unselected" | "ungrouped";

/**
 * Create or edit an application group. Built for large fleets: a wildcard
 * search (same syntax as the Radar filter), "add / remove everything shown",
 * views for selected / not selected / not in any other group, shift-click
 * ranges, and removable chips for what is already in.
 */
export function GroupDialog({
  open,
  onOpenChange,
  group,
  apps,
  initialApps,
  initialName,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  group?: AppGroup;
  apps: string[];
  /** Pre-selected members for a new group (e.g. the Radar filter's matches). */
  initialApps?: string[];
  initialName?: string;
}) {
  const title = useAppTitle();
  const groupsData = useGroups().data;
  const createGroup = useCreateGroup();
  const updateGroup = useUpdateGroup();
  const saving = createGroup.isPending || updateGroup.isPending;
  // The dialog is mounted fresh on every open, so plain initial state is enough.
  const [name, setName] = useState(group?.name ?? initialName ?? "");
  const [selected, setSelected] = useState<Set<string>>(
    () => new Set((group?.apps ?? initialApps ?? []).filter((a) => apps.includes(a))),
  );
  const [query, setQuery] = useState("");
  const [show, setShow] = useState<Show>("all");
  const lastClicked = useRef<string | null>(null);

  // Other groups each app belongs to: a hint in the list and the "Ungrouped" view.
  const memberOf = useMemo(() => {
    const m = new Map<string, string[]>();
    for (const g of groupsData ?? []) {
      if (g.id === group?.id) continue;
      for (const a of g.apps) m.set(a, [...(m.get(a) ?? []), g.name]);
    }
    return m;
  }, [groupsData, group?.id]);

  const parsed = parseAppQuery(query);
  const searched = apps.filter((a) =>
    matchesAppQuery(parsed, [a, title(a), ...(memberOf.get(a) ?? [])]),
  );
  const shown = searched.filter((a) => {
    if (show === "selected") return selected.has(a);
    if (show === "unselected") return !selected.has(a);
    if (show === "ungrouped") return !memberOf.has(a);
    return true;
  });
  const shownSelected = shown.filter((a) => selected.has(a)).length;
  const ungroupedCount = apps.filter((a) => !memberOf.has(a)).length;

  const setMany = (list: string[], on: boolean) =>
    setSelected((s) => {
      const next = new Set(s);
      for (const a of list) {
        if (on) next.add(a);
        else next.delete(a);
      }
      return next;
    });

  const click = (app: string, shift: boolean) => {
    const on = !selected.has(app);
    const from = lastClicked.current ? shown.indexOf(lastClicked.current) : -1;
    const to = shown.indexOf(app);
    if (shift && from >= 0 && to >= 0) {
      const [lo, hi] = from < to ? [from, to] : [to, from];
      setMany(shown.slice(lo, hi + 1), on);
    } else {
      setMany([app], on);
    }
    lastClicked.current = app;
  };

  const save = () => {
    const trimmed = name.trim();
    if (!trimmed || saving) return;
    // Keep the fleet's order so the group reads the same as the Radar view.
    const members = apps.filter((a) => selected.has(a));
    const done = { onSuccess: () => onOpenChange(false) };
    if (group) {
      updateGroup.mutate({ id: group.id, name: trimmed, apps: members }, done);
    } else {
      createGroup.mutate({ name: trimmed, apps: members }, done);
    }
  };

  const views: [Show, string, number][] = [
    ["all", "All", apps.length],
    ["selected", "In group", selected.size],
    ["unselected", "Not in group", apps.length - selected.size],
    ["ungrouped", "In no other group", ungroupedCount],
  ];
  const chips = apps.filter((a) => selected.has(a));

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[90vh] flex-col gap-4 sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{group ? "Edit group" : "New group"}</DialogTitle>
          <DialogDescription>
            Groups are shared with everyone on this server. Search with
            wildcards, then add or remove everything shown at once.
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-2">
          <Label htmlFor="group-name">Name</Label>
          <Input
            id="group-name"
            value={name}
            placeholder="e.g. Payments team"
            onChange={(e) => setName(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                save();
              }
            }}
            autoFocus
          />
        </div>

        <div className="flex min-h-0 flex-1 flex-col gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative min-w-56 flex-1">
              <Search
                aria-hidden
                className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
              />
              <Input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Escape" && query) {
                    e.preventDefault();
                    e.stopPropagation();
                    setQuery("");
                  } else if (e.key === "Enter") {
                    e.preventDefault();
                    // Enter adds everything shown; with one match it toggles it.
                    if (shown.length === 1) click(shown[0], false);
                    else if (shown.length > 1) setMany(shown, true);
                  }
                }}
                placeholder="Search — nebula*, *api, -test"
                aria-label="Search applications by keyword or wildcard"
                className="h-8 pl-8 font-mono text-xs placeholder:font-sans"
                autoComplete="off"
                spellCheck={false}
              />
            </div>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 text-xs"
              disabled={shown.length === 0 || shownSelected === shown.length}
              onClick={() => setMany(shown, true)}
            >
              <Check aria-hidden className="size-3.5" />
              Add {shown.length - shownSelected} shown
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 text-xs"
              disabled={shownSelected === 0}
              onClick={() => setMany(shown, false)}
            >
              <Minus aria-hidden className="size-3.5" />
              Remove {shownSelected} shown
            </Button>
          </div>

          <div role="tablist" aria-label="Which applications to list" className="flex flex-wrap gap-1">
            {views.map(([v, label, count]) => (
              <button
                key={v}
                type="button"
                role="tab"
                aria-selected={show === v}
                onClick={() => setShow(v)}
                className={cn(
                  "rounded-md border px-2 py-1 text-xs transition-colors",
                  show === v
                    ? "border-primary/50 bg-primary/10 text-foreground"
                    : "border-transparent text-muted-foreground hover:bg-accent hover:text-foreground",
                )}
              >
                {label}{" "}
                <span className="font-mono tabular-nums opacity-70">{count}</span>
              </button>
            ))}
          </div>

          <div
            role="group"
            aria-label="Applications"
            className="grid h-[min(50vh,26rem)] content-start gap-0.5 overflow-y-auto rounded-md border p-1.5 sm:grid-cols-2 lg:grid-cols-3"
          >
            {shown.length === 0 && (
              <p className="col-span-full px-2 py-3 text-sm text-muted-foreground">
                {apps.length === 0 ? "No applications available." : "Nothing matches."}
              </p>
            )}
            {shown.map((app) => {
              const checked = selected.has(app);
              const others = memberOf.get(app);
              const label = title(app);
              return (
                <button
                  key={app}
                  type="button"
                  role="checkbox"
                  aria-checked={checked}
                  onClick={(e) => click(app, e.shiftKey)}
                  title={others ? `Also in: ${others.join(", ")}` : undefined}
                  className={cn(
                    "flex min-w-0 items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-accent",
                    checked && "bg-accent/60",
                  )}
                >
                  <span
                    className={cn(
                      "flex size-4 shrink-0 items-center justify-center rounded border",
                      checked
                        ? "border-primary bg-primary text-primary-foreground"
                        : "border-input",
                    )}
                    aria-hidden
                  >
                    {checked && <Check className="size-3" />}
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate">{label}</span>
                    {(label !== app || others) && (
                      <span className="block truncate text-[11px] text-muted-foreground">
                        {label !== app && <span className="font-mono">{app}</span>}
                        {label !== app && others && " · "}
                        {others && `in ${others.join(", ")}`}
                      </span>
                    )}
                  </span>
                </button>
              );
            })}
          </div>
          <p className="text-[11px] text-muted-foreground">
            Shift-click selects a range. Enter in the search adds everything shown.
          </p>
        </div>

        {chips.length > 0 && (
          <div className="max-h-24 overflow-y-auto">
            <div className="flex flex-wrap gap-1">
              {chips.map((a) => (
                <span
                  key={a}
                  className="inline-flex items-center gap-1 rounded-md border bg-muted/50 py-0.5 pl-2 pr-0.5 text-xs"
                >
                  {title(a)}
                  <button
                    type="button"
                    onClick={() => setMany([a], false)}
                    aria-label={`Remove ${title(a)}`}
                    className="flex size-4 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground"
                  >
                    <X aria-hidden className="size-3" />
                  </button>
                </span>
              ))}
            </div>
          </div>
        )}

        <DialogFooter className="items-center sm:justify-between">
          <div className="flex items-center gap-3 text-sm text-muted-foreground">
            <span aria-live="polite">
              <span className="font-mono tabular-nums text-foreground">{selected.size}</span>{" "}
              of {apps.length} selected
            </span>
            {selected.size > 0 && (
              <Button
                type="button"
                variant="link"
                size="sm"
                className="h-auto p-0 text-xs"
                onClick={() => setSelected(new Set())}
              >
                Clear all
              </Button>
            )}
          </div>
          <div className="flex gap-2">
            <Button variant="outline" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button onClick={save} disabled={!name.trim() || saving}>
              {saving && <Loader2 aria-hidden className="size-4 animate-spin" />}
              {group ? "Save changes" : "Create group"}
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
