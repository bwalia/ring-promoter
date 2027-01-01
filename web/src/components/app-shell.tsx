"use client";

import { useEffect, useSyncExternalStore } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { CircleDot } from "lucide-react";
import { ActivityView } from "@/components/activity-view";
import { AppFooter } from "@/components/app-footer";
import { ClusterDialogs } from "@/components/clusters";
import { CommandPalette } from "@/components/command-palette";
import { Dashboard } from "@/components/dashboard/dashboard";
import { FleetView } from "@/components/fleet-view";
import { LinksView } from "@/components/links-view";
import { GroupView } from "@/components/group-view";
import { LearnSheet } from "@/components/learn-sheet";
import { PipelineView } from "@/components/pipelines/pipeline-view";
import { ShortcutsDialog } from "@/components/shortcuts-dialog";
import { Sidebar } from "@/components/sidebar";
import { Topbar } from "@/components/topbar";
import { TokenGate } from "@/components/token-gate";
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet";
import { toast } from "sonner";
import { api } from "@/lib/api";
import { DEFAULT_APP_TAB, isAppTab } from "@/lib/app-tabs";
import { useGroups, usePipelines } from "@/lib/queries";
import { LOCAL_CLUSTER_ID, useAuthStore, usePrefsStore } from "@/lib/stores";
import { useUiStore } from "@/lib/ui-store";

function isEditable(el: EventTarget | null): boolean {
  if (!(el instanceof HTMLElement)) return false;
  return (
    el instanceof HTMLInputElement ||
    el instanceof HTMLTextAreaElement ||
    el instanceof HTMLSelectElement ||
    el.isContentEditable
  );
}

// Groups created by pre-server-side builds live in localStorage; push them to
// the server exactly once per page load, then clear the legacy field.
let migratedLegacyGroups = false;

export function AppShell() {
  const token = useAuthStore((s) => s.token);
  const activeId = useAuthStore((s) => s.activeId);
  const selectedApp = usePrefsStore((s) => s.selectedApp);
  const selectApp = usePrefsStore((s) => s.selectApp);
  const selectGroup = usePrefsStore((s) => s.selectGroup);
  const selectedGroup = usePrefsStore((s) => s.selectedGroup);
  const selectedPipeline = usePrefsStore((s) => s.selectedPipeline);
  const selectPipeline = usePrefsStore((s) => s.selectPipeline);
  const selectedView = usePrefsStore((s) => s.selectedView);
  const selectView = usePrefsStore((s) => s.selectView);
  const appTab = useUiStore((s) => s.appTab);
  const setAppTab = useUiStore((s) => s.setAppTab);
  const pipelinesQuery = usePipelines();
  const activePipeline = selectedPipeline
    ? pipelinesQuery.data?.find((p) => p.name === selectedPipeline)
    : undefined;
  const groupsQuery = useGroups();
  const groups = groupsQuery.data ?? [];
  const activeGroup = selectedGroup
    ? groups.find((g) => g.id === selectedGroup)
    : undefined;
  const { paletteOpen, setPaletteOpen, setShortcutsOpen } = useUiStore();
  const mobileNavOpen = useUiStore((s) => s.mobileNavOpen);
  const setMobileNavOpen = useUiStore((s) => s.setMobileNavOpen);
  const queryClient = useQueryClient();

  // The stores are persisted in localStorage, so the first client render can
  // differ from the prerendered HTML. Render a splash until hydrated.
  const mounted = useSyncExternalStore(
    () => () => {},
    () => true,
    () => false,
  );

  // Wait for zustand persist rehydration so we never apply URL rules against
  // default nulls and then get overwritten by a stale selectedGroup from disk.
  const prefsReady = useSyncExternalStore(
    (onStoreChange) => {
      if (usePrefsStore.persist.hasHydrated()) {
        return () => {};
      }
      return usePrefsStore.persist.onFinishHydration(() => onStoreChange());
    },
    () => usePrefsStore.persist.hasHydrated(),
    () => false,
  );

  // Deep link: /?app=<name> or /?group=<id> selects that view on load; keep
  // the URL in sync so the current view is always shareable. Group links are
  // now meaningful across browsers since groups live on the server.
  // Bare `/` (no query) always lands on the Radar view overview.
  useEffect(() => {
    if (!mounted || !prefsReady) return;
    const params = new URLSearchParams(window.location.search);
    const groupParam = params.get("group");
    const appParam = params.get("app");
    const pipelineParam = params.get("pipeline");
    const viewParam = params.get("view");
    const tabParam = params.get("tab");
    if (isAppTab(tabParam)) setAppTab(tabParam);
    if (viewParam === "activity" || viewParam === "links") {
      selectView(viewParam);
    } else if (pipelineParam) {
      selectPipeline(pipelineParam);
    } else if (groupParam) {
      selectGroup(groupParam);
    } else if (appParam) {
      // Unconditionally: selectApp also clears a persisted selectedGroup, so
      // an ?app= link always wins over whatever view was open last time.
      selectApp(appParam);
    } else {
      selectGroup(null);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mounted, prefsReady]);

  // A selected group that no longer exists on the server (deleted elsewhere,
  // or a dead deep link) falls back to the app view instead of a blank page.
  useEffect(() => {
    if (
      selectedGroup &&
      groupsQuery.isSuccess &&
      !groupsQuery.data.some((g) => g.id === selectedGroup)
    ) {
      selectGroup(null);
    }
  }, [selectedGroup, groupsQuery.isSuccess, groupsQuery.data, selectGroup]);

  // Same for a pipeline removed from the server config.
  useEffect(() => {
    if (
      selectedPipeline &&
      (pipelinesQuery.isError ||
        (pipelinesQuery.isSuccess &&
          !pipelinesQuery.data.some((p) => p.name === selectedPipeline)))
    ) {
      selectGroup(null);
    }
  }, [
    selectedPipeline,
    pipelinesQuery.isError,
    pipelinesQuery.isSuccess,
    pipelinesQuery.data,
    selectGroup,
  ]);

  // One-time migration of legacy browser-local groups to the server.
  useEffect(() => {
    // Legacy groups came from this server; never push them to another cluster.
    if (!mounted || !token || migratedLegacyGroups || activeId !== LOCAL_CLUSTER_ID) return;
    const legacy = usePrefsStore.getState().groups;
    if (!legacy?.length) return;
    migratedLegacyGroups = true;
    (async () => {
      try {
        const { apps: known } = await api.apps();
        for (const g of legacy) {
          await api.createGroup(
            g.name,
            g.apps.filter((a) => known.includes(a)),
          );
        }
        usePrefsStore.getState().clearGroups();
        queryClient.invalidateQueries({ queryKey: ["groups"] });
        toast.success(
          `Moved ${legacy.length} group${legacy.length === 1 ? "" : "s"} to the server`,
          { description: "Groups are now shared with everyone on this server." },
        );
      } catch {
        migratedLegacyGroups = false; // retry on the next page load
      }
    })();
  }, [mounted, token, activeId, queryClient]);

  // Mirror navigation state into the address bar. Use selectedGroup (not
  // activeGroup) so a deep link is preserved while groups are still loading;
  // bare `/` clears selection in the effect above, so this will not resurrect
  // a stale ?group= from localStorage.
  useEffect(() => {
    if (!mounted || !prefsReady) return;
    // The app page's tab rides along (?app=x&tab=gates), except the default.
    const tabSuffix =
      appTab !== DEFAULT_APP_TAB ? `&tab=${encodeURIComponent(appTab)}` : "";
    const desired = selectedView
      ? `?view=${encodeURIComponent(selectedView)}`
      : selectedPipeline
      ? `?pipeline=${encodeURIComponent(selectedPipeline)}`
      : selectedGroup
      ? `?group=${encodeURIComponent(selectedGroup)}`
      : selectedApp
        ? `?app=${encodeURIComponent(selectedApp)}${tabSuffix}`
        : "";
    if (window.location.search === desired) return;
    window.history.replaceState(
      null,
      "",
      desired || window.location.pathname,
    );
  }, [
    mounted,
    prefsReady,
    selectedApp,
    selectedGroup,
    selectedPipeline,
    selectedView,
    appTab,
  ]);

  // Global keyboard shortcuts.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteOpen(!useUiStore.getState().paletteOpen);
        return;
      }
      if (isEditable(e.target) || e.metaKey || e.ctrlKey || e.altKey) return;
      if (e.key === "/") {
        e.preventDefault();
        document.getElementById("app-search")?.focus();
      } else if (e.key === "?") {
        e.preventDefault();
        setShortcutsOpen(true);
      } else if (e.key.toLowerCase() === "r") {
        queryClient.invalidateQueries();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [queryClient, setPaletteOpen, setShortcutsOpen]);

  if (!mounted) {
    return (
      <div className="flex min-h-dvh items-center justify-center">
        <CircleDot
          aria-hidden
          className="size-8 animate-pulse text-muted-foreground"
        />
      </div>
    );
  }

  if (!token) {
    return (
      <>
        <TokenGate />
        <ClusterDialogs />
      </>
    );
  }

  return (
    // Keyed on the cluster so every view starts fresh after a switch.
    <div key={activeId} className="rp-console flex h-dvh overflow-hidden">
      {/* Fluid width: 288px on laptops, growing with the viewport up to
          352px on large monitors. */}
      <aside className="hidden shrink-0 border-r bg-sidebar lg:flex lg:w-[clamp(18rem,17vw,22rem)] lg:flex-col">
        <Sidebar searchInputId="app-search" />
      </aside>

      <Sheet open={mobileNavOpen} onOpenChange={setMobileNavOpen}>
        <SheetContent side="left" className="w-72 bg-sidebar p-0">
          <SheetTitle className="sr-only">Navigation</SheetTitle>
          <Sidebar onNavigate={() => setMobileNavOpen(false)} />
        </SheetContent>
      </Sheet>

      <div className="flex min-w-0 flex-1 flex-col">
        <Topbar />
        <main
          className={
            selectedApp || selectedGroup || selectedPipeline || selectedView
              ? "min-h-0 flex-1 overflow-y-auto"
              : "flex min-h-0 flex-1 flex-col overflow-hidden"
          }
        >
          {selectedView === "activity" ? (
            <ActivityView />
          ) : selectedView === "links" ? (
            <LinksView />
          ) : selectedPipeline ? (
            activePipeline ? (
              <PipelineView key={activePipeline.name} pipeline={activePipeline} />
            ) : (
              <div className="flex min-h-[50vh] items-center justify-center p-6">
                <CircleDot
                  aria-hidden
                  className="size-8 animate-pulse text-muted-foreground"
                />
                <span className="sr-only">Loading pipeline</span>
              </div>
            )
          ) : selectedGroup ? (
            activeGroup ? (
              <GroupView key={activeGroup.id} group={activeGroup} />
            ) : (
              // Do not fall through to FleetView while the group is loading —
              // that briefly showed every app on a /?group= URL.
              <div className="flex min-h-[50vh] items-center justify-center p-6">
                <CircleDot
                  aria-hidden
                  className="size-8 animate-pulse text-muted-foreground"
                />
                <span className="sr-only">Loading group</span>
              </div>
            )
          ) : selectedApp ? (
            <Dashboard app={selectedApp} />
          ) : (
            <FleetView />
          )}
        </main>
        <AppFooter />
      </div>

      <CommandPalette open={paletteOpen} onOpenChange={setPaletteOpen} />
      <ShortcutsDialog />
      <LearnSheet />
      <ClusterDialogs />
    </div>
  );
}
