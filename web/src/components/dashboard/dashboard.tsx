"use client";

import { ActionDialogs } from "@/components/dashboard/action-dialogs";
import { GoAroundNote } from "@/components/dashboard/go-around-note";
import { HistoryPanel } from "@/components/dashboard/history-panel";
import { JobProgress } from "@/components/dashboard/job-progress";
import { OverviewCards } from "@/components/dashboard/overview-cards";
import { Pipeline } from "@/components/dashboard/pipeline";
import { ErrorState } from "@/components/error-state";
import { QaStatusBar } from "@/components/qa-status-bar";
import { ControlsPanel } from "@/components/dashboard/controls-panel";
import { SecurityPanel } from "@/components/security/security-panel";
import { CopilotPanel } from "@/components/devops/copilot-panel";
import { DevOpsSection } from "@/components/devops/devops-section";
import { MissionsPanel } from "@/components/devops/missions-panel";
import { ObservabilityPanel } from "@/components/devops/observability-panel";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useHistory, useRings } from "@/lib/queries";
import { ApiError } from "@/lib/api";
import { APP_TABS, isAppTab } from "@/lib/app-tabs";
import { useUiStore } from "@/lib/ui-store";

export function Dashboard({ app }: { app: string }) {
  const rings = useRings(app);
  const history = useHistory(app);
  const tab = useUiStore((s) => s.appTab);
  const setTab = useUiStore((s) => s.setAppTab);

  if (rings.error && !rings.data) {
    const notFound =
      rings.error instanceof ApiError && rings.error.status === 404;
    return (
      <div className="mx-auto max-w-3xl p-6">
        <ErrorState
          title={notFound ? `Unknown application “${app}”` : "Failed to load"}
          message={
            notFound
              ? "It may have been removed from the server configuration. Pick another app from the sidebar."
              : rings.error.message
          }
          onRetry={notFound ? undefined : () => rings.refetch()}
        />
      </div>
    );
  }

  return (
    <div className="mx-auto max-w-7xl space-y-6 p-4 md:p-6 xl:p-8">
      {/* Always in view: QA state, the app at a glance, and any running job. */}
      <QaStatusBar app={app} />

      <OverviewCards
        app={app}
        rings={rings.data}
        history={history.data}
        updatedAt={rings.dataUpdatedAt}
      />

      <JobProgress app={app} />

      <Tabs
        value={tab}
        onValueChange={(v) => isAppTab(v) && setTab(v)}
        className="gap-5"
      >
        {/* Sticky inside the scrolling main area, so the tabs stay reachable
            on long panels. Scrolls sideways on narrow screens. */}
        <div className="sticky top-0 z-20 -mx-4 overflow-x-auto border-b bg-background/95 px-4 backdrop-blur md:-mx-6 md:px-6 xl:-mx-8 xl:px-8">
          <TabsList variant="line" aria-label="App sections" className="h-11 gap-2">
            {APP_TABS.map((t) => (
              <TabsTrigger
                key={t.id}
                value={t.id}
                className="h-10 flex-none px-3 text-[15px] group-data-[orientation=horizontal]/tabs:after:bottom-0"
              >
                {t.label}
              </TabsTrigger>
            ))}
          </TabsList>
        </div>

        {APP_TABS.map((t) => (
          <TabsContent key={t.id} value={t.id} className="space-y-6">
            <p className="text-sm text-muted-foreground">{t.question}</p>
            {t.id === "rings" && (
              <>
                <Pipeline app={app} rings={rings.data} isPending={rings.isPending} />
                <GoAroundNote app={app} />
              </>
            )}
            {t.id === "delivery" && <DevOpsSection app={app} />}
            {t.id === "missions" && <MissionsPanel app={app} />}
            {t.id === "gates" && (
              <>
                <ControlsPanel app={app} />
                <SecurityPanel app={app} />
              </>
            )}
            {t.id === "health" && <ObservabilityPanel app={app} />}
            {t.id === "history" && (
              <HistoryPanel
                app={app}
                history={history.data}
                isPending={history.isPending}
                error={history.error}
                onRetry={() => history.refetch()}
              />
            )}
            {t.id === "crew" && <CopilotPanel app={app} />}
          </TabsContent>
        ))}
      </Tabs>

      {/* Outside the tabs: promote / rollback / seed dialogs open from any
          tab, the command palette included. */}
      <ActionDialogs app={app} rings={rings.data ?? []} />
    </div>
  );
}
