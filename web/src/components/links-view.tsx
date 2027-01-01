"use client";

import { useMemo, useState } from "react";
import {
  Bookmark,
  BookmarkPlus,
  Copy,
  ExternalLink,
  FolderPlus,
  Search,
  X,
} from "lucide-react";
import { toast } from "sonner";
import { LinkIcon, hostOf } from "@/components/dashboard/test-kit";
import { GroupDialog } from "@/components/group-dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { Skeleton } from "@/components/ui/skeleton";
import { matchesAppQuery, parseAppQuery } from "@/lib/app-filter";
import { useApps, useAppTitle, useGroupRings, useGroups } from "@/lib/queries";
import { usePrefsStore } from "@/lib/stores";
import type { AppGroup, TestLink } from "@/lib/types";
import { cn } from "@/lib/utils";

/** One link of one ring of one app — a row on the page. */
interface Row {
  app: string;
  ring: string;
  ringLabel: string;
  version: string;
  link: TestLink;
}

const UNGROUPED = "ungrouped";

const SOURCE_LABEL: Record<string, string> = {
  config: "config",
  health: "health host",
  run: "deploy",
  log: "deploy log",
};

/**
 * Links: every service's links on one page, like a bookmarks bar for the
 * fleet. Search with the Radar's wildcard syntax, narrow by group / ring /
 * kind, save the search, make a group from what is shown, and open any link
 * in a new tab to test it.
 */
export function LinksView() {
  const { data, isPending } = useApps();
  const apps = useMemo(() => data?.apps ?? [], [data]);
  const title = useAppTitle();
  const groups = useGroups().data ?? [];
  const results = useGroupRings(apps);
  const selectApp = usePrefsStore((s) => s.selectApp);
  const saved = usePrefsStore((s) => s.savedLinkSearches);
  const saveSearch = usePrefsStore((s) => s.saveLinkSearch);
  const deleteSearch = usePrefsStore((s) => s.deleteLinkSearch);

  const [query, setQuery] = useState("");
  const [group, setGroup] = useState("");
  const [ring, setRing] = useState("");
  const [kind, setKind] = useState("");
  const [byGroup, setByGroup] = useState(false);
  const [saveName, setSaveName] = useState("");
  const [saveOpen, setSaveOpen] = useState(false);
  const [groupDialog, setGroupDialog] = useState(false);

  // Every link of every ring, deduped per app by URL (a URL in two rings
  // keeps the first, lowest ring).
  const rows: Row[] = useMemo(() => {
    const out: Row[] = [];
    for (const r of results) {
      const seen = new Set<string>();
      for (const rv of r.rings ?? []) {
        for (const link of rv.links ?? []) {
          if (!link.url || seen.has(link.url)) continue;
          seen.add(link.url);
          out.push({
            app: r.app,
            ring: rv.ring.name,
            ringLabel: rv.ring.label || rv.ring.name,
            version: rv.current_version,
            link,
          });
        }
      }
    }
    return out;
  }, [results]);

  const loadingRings = results.filter((r) => r.isPending).length;
  const ringNames = unique(rows.map((r) => r.ring));
  const kinds = unique(rows.map((r) => r.link.kind || "other"));
  const groupsOf = (app: string) => groups.filter((g) => g.apps.includes(app));

  const parsed = parseAppQuery(query);
  const activeGroup = groups.find((g) => g.id === group);
  const inScope = (app: string) =>
    !group ||
    (group === UNGROUPED ? groupsOf(app).length === 0 : !!activeGroup?.apps.includes(app));
  const shown = rows.filter(
    (r) =>
      inScope(r.app) &&
      (!ring || r.ring === ring) &&
      (!kind || (r.link.kind || "other") === kind) &&
      matchesAppQuery(parsed, [
        r.app,
        title(r.app),
        r.link.label,
        r.link.url,
        r.ring,
        r.ringLabel,
        r.link.kind,
        ...groupsOf(r.app).map((g) => g.name),
      ]),
  );
  const shownApps = apps.filter((a) => shown.some((r) => r.app === a));
  const filtering = !parsed.empty || !!group || !!ring || !!kind;

  const clear = () => {
    setQuery("");
    setGroup("");
    setRing("");
    setKind("");
  };

  const doSave = () => {
    const name = saveName.trim();
    if (!name) return;
    saveSearch({ name, query, group, ring, kind });
    setSaveName("");
    setSaveOpen(false);
    toast.success(`Saved “${name}”`);
  };

  const copyUrls = async () => {
    const text = shown.map((r) => r.link.url).join("\n");
    try {
      await navigator.clipboard.writeText(text);
      toast.success(`Copied ${shown.length} link${shown.length === 1 ? "" : "s"}`);
    } catch {
      toast.error("Could not copy to the clipboard");
    }
  };

  // Sections: one per app, or one per group (an app shows in each of its
  // groups, then "Not in a group").
  const sections: { key: string; heading?: string; apps: string[] }[] = byGroup
    ? [
        ...groups
          .filter((g) => !group || group === g.id)
          .map((g: AppGroup) => ({
            key: g.id,
            heading: g.name,
            apps: shownApps.filter((a) => g.apps.includes(a)),
          })),
        {
          key: UNGROUPED,
          heading: "Not in a group",
          apps: shownApps.filter((a) => groupsOf(a).length === 0),
        },
      ].filter((s) => s.apps.length > 0)
    : [{ key: "all", apps: shownApps }];

  return (
    <div className="mx-auto max-w-6xl space-y-5 p-4 md:p-6 xl:p-8">
      <div>
        <h2 className="rp-heading-section">Links</h2>
        <p className="text-sm text-muted-foreground">
          Every service&apos;s links in one place: from config, health hosts and
          what deploys produced. Each opens in a new tab.
        </p>
      </div>

      <div className="space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative min-w-64 flex-1">
            <Search
              aria-hidden
              className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
            />
            <Input
              id="links-search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Escape" && query) {
                  e.preventDefault();
                  setQuery("");
                }
              }}
              placeholder="Search apps, links, hosts — nebula*, *api, -test"
              aria-label="Search links by app, label, URL, ring or group"
              className="h-9 pl-8 font-mono text-sm placeholder:font-sans"
              autoComplete="off"
              spellCheck={false}
              autoFocus
            />
          </div>
          <select
            value={group}
            onChange={(e) => setGroup(e.target.value)}
            aria-label="Only apps in this group"
            className="h-9 rounded-md border border-input bg-background px-2 text-sm"
          >
            <option value="">All groups</option>
            {groups.map((g) => (
              <option key={g.id} value={g.id}>
                {g.name} ({g.apps.length})
              </option>
            ))}
            <option value={UNGROUPED}>Not in a group</option>
          </select>
          <Popover open={saveOpen} onOpenChange={setSaveOpen}>
            <PopoverTrigger asChild>
              <Button variant="outline" size="sm" className="h-9" disabled={!filtering}>
                <BookmarkPlus aria-hidden className="size-4" /> Save search
              </Button>
            </PopoverTrigger>
            <PopoverContent align="end" className="w-72 space-y-2">
              <p className="text-sm font-medium">Save this search</p>
              <Input
                value={saveName}
                onChange={(e) => setSaveName(e.target.value)}
                onKeyDown={(e) => e.key === "Enter" && doSave()}
                placeholder="e.g. Prod web apps"
                aria-label="Name for the saved search"
                autoFocus
              />
              <p className="text-xs text-muted-foreground">
                Saved in this browser. The same name replaces the old one.
              </p>
              <div className="flex justify-end">
                <Button size="sm" onClick={doSave} disabled={!saveName.trim()}>
                  Save
                </Button>
              </div>
            </PopoverContent>
          </Popover>
        </div>

        {saved.length > 0 && (
          <div className="flex flex-wrap items-center gap-1.5" aria-label="Saved searches">
            <Bookmark aria-hidden className="size-3.5 text-muted-foreground" />
            {saved.map((s) => {
              const on =
                s.query === query && s.group === group && s.ring === ring && s.kind === kind;
              return (
                <span
                  key={s.id}
                  className={cn(
                    "inline-flex items-center rounded-md border text-xs",
                    on ? "border-primary/50 bg-primary/10" : "bg-muted/40",
                  )}
                >
                  <button
                    type="button"
                    className="py-1 pl-2 pr-1 hover:underline"
                    onClick={() => {
                      setQuery(s.query);
                      setGroup(groups.some((g) => g.id === s.group) || s.group === UNGROUPED ? s.group : "");
                      setRing(s.ring);
                      setKind(s.kind);
                    }}
                    title={[s.query, s.ring, s.kind].filter(Boolean).join(" · ") || undefined}
                  >
                    {s.name}
                  </button>
                  <button
                    type="button"
                    onClick={() => deleteSearch(s.id)}
                    aria-label={`Delete saved search ${s.name}`}
                    className="mr-0.5 flex size-4 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground"
                  >
                    <X aria-hidden className="size-3" />
                  </button>
                </span>
              );
            })}
          </div>
        )}

        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <Chips label="Ring" value={ring} onChange={setRing} options={ringNames} />
          <Chips label="Kind" value={kind} onChange={setKind} options={kinds} />
          <div className="ml-auto flex items-center gap-1">
            <div role="group" aria-label="Arrange" className="flex rounded-md border p-0.5">
              {[
                [false, "By app"],
                [true, "By group"],
              ].map(([v, label]) => (
                <button
                  key={String(v)}
                  type="button"
                  aria-pressed={byGroup === v}
                  onClick={() => setByGroup(v as boolean)}
                  className={cn(
                    "rounded px-2 py-1 text-xs",
                    byGroup === v ? "bg-accent text-foreground" : "text-muted-foreground hover:text-foreground",
                  )}
                >
                  {label as string}
                </button>
              ))}
            </div>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
          <span aria-live="polite">
            <span className="font-mono tabular-nums text-foreground">{shown.length}</span> link
            {shown.length === 1 ? "" : "s"} across{" "}
            <span className="font-mono tabular-nums text-foreground">{shownApps.length}</span> of{" "}
            {apps.length} apps
            {loadingRings > 0 && ` · loading ${loadingRings}…`}
          </span>
          {filtering && (
            <Button variant="link" size="sm" className="h-auto p-0 text-xs" onClick={clear}>
              Clear filters
            </Button>
          )}
          <div className="ml-auto flex gap-2">
            <Button
              variant="outline"
              size="sm"
              className="h-8 text-xs"
              disabled={shownApps.length === 0}
              onClick={() => setGroupDialog(true)}
            >
              <FolderPlus aria-hidden className="size-3.5" /> Group {shownApps.length} apps
            </Button>
            <Button
              variant="outline"
              size="sm"
              className="h-8 text-xs"
              disabled={shown.length === 0}
              onClick={copyUrls}
            >
              <Copy aria-hidden className="size-3.5" /> Copy {shown.length} URLs
            </Button>
          </div>
        </div>
      </div>

      {isPending ? (
        <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
          {Array.from({ length: 6 }).map((_, i) => (
            <Skeleton key={i} className="h-32" />
          ))}
        </div>
      ) : shown.length === 0 ? (
        <p className="rounded-lg border border-dashed p-8 text-center text-sm text-muted-foreground">
          {rows.length === 0 && loadingRings === 0
            ? "No links yet. Add links: to an app in the server config, or deploy it — health hosts and deploy outputs show up here."
            : "Nothing matches."}
        </p>
      ) : (
        sections.map((s) => (
          <section key={s.key} className="space-y-2">
            {s.heading && (
              <h3 className="text-sm font-semibold">
                {s.heading}{" "}
                <span className="font-mono text-xs font-normal text-muted-foreground">
                  {s.apps.length}
                </span>
              </h3>
            )}
            <div className="grid items-start gap-3 md:grid-cols-2 xl:grid-cols-3">
              {s.apps.map((app) => (
                <AppCard
                  key={app}
                  title={title(app)}
                  app={app}
                  rows={shown.filter((r) => r.app === app)}
                  onOpen={() => selectApp(app)}
                />
              ))}
            </div>
          </section>
        ))
      )}

      {groupDialog && (
        <GroupDialog
          open
          apps={apps}
          initialApps={shownApps}
          onOpenChange={setGroupDialog}
        />
      )}
    </div>
  );
}

function AppCard({
  app,
  title,
  rows,
  onOpen,
}: {
  app: string;
  title: string;
  rows: Row[];
  onOpen: () => void;
}) {
  return (
    <div className="min-w-0 rounded-lg border bg-card p-3">
      <div className="mb-2 flex items-baseline justify-between gap-2">
        <button
          type="button"
          onClick={onOpen}
          className="min-w-0 truncate text-left text-sm font-semibold hover:underline"
          title={title !== app ? `Open ${title} (${app})` : `Open ${title}`}
        >
          {title}
        </button>
        <span className="shrink-0 font-mono text-[11px] tabular-nums text-muted-foreground">
          {rows.length}
        </span>
      </div>
      <ul className="space-y-0.5">
        {rows.map((r) => (
          <li key={`${r.ring}:${r.link.url}`}>
            <a
              href={r.link.url}
              target="_blank"
              rel="noopener noreferrer"
              className="group/l flex min-w-0 items-center gap-2 rounded-md px-1.5 py-1 text-sm hover:bg-accent"
              title={`${r.link.url}\n${r.ringLabel} · ${r.version || "no version"} · from ${SOURCE_LABEL[r.link.source] ?? r.link.source}`}
            >
              <LinkIcon kind={r.link.kind} className="text-muted-foreground" />
              <span className="min-w-0 flex-1">
                <span className="block truncate">{r.link.label || hostOf(r.link.url)}</span>
                <span className="block truncate font-mono text-[11px] text-muted-foreground">
                  {hostOf(r.link.url)}
                </span>
              </span>
              <span className="shrink-0 rounded border px-1 font-mono text-[10px] uppercase text-muted-foreground">
                {r.ring}
              </span>
              <ExternalLink
                aria-hidden
                className="size-3.5 shrink-0 text-muted-foreground opacity-0 group-hover/l:opacity-100"
              />
              <span className="sr-only">(opens in a new tab)</span>
            </a>
          </li>
        ))}
      </ul>
    </div>
  );
}

function Chips({
  label,
  value,
  onChange,
  options,
}: {
  label: string;
  value: string;
  onChange: (v: string) => void;
  options: string[];
}) {
  if (options.length < 2) return null;
  return (
    <div role="group" aria-label={label} className="flex flex-wrap items-center gap-1">
      <span className="mr-1 text-xs text-muted-foreground">{label}</span>
      {["", ...options].map((o) => (
        <button
          key={o || "all"}
          type="button"
          aria-pressed={value === o}
          onClick={() => onChange(o)}
          className={cn(
            "rounded-md border px-2 py-0.5 text-xs",
            value === o
              ? "border-primary/50 bg-primary/10 text-foreground"
              : "border-transparent text-muted-foreground hover:bg-accent hover:text-foreground",
          )}
        >
          {o || "All"}
        </button>
      ))}
    </div>
  );
}

function unique(list: string[]): string[] {
  return [...new Set(list)];
}
