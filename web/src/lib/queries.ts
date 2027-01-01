"use client";

import { useCallback, useEffect } from "react";
import {
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { toast } from "sonner";
import { api, ApiError } from "@/lib/api";
import { useNow } from "@/lib/use-now";
import { useAuthStore, useJobsStore, usePrefsStore } from "@/lib/stores";
import type {
  MissionSpec,
  AppLocation,
  HistoryEntry,
  Job,
  PipelineRun,
  RingView,
  StartPipelineRequest,
} from "@/lib/types";

// Polling cadence. The UI never asks the user to refresh: server state is
// re-fetched on these intervals (and instantly after a job finishes).
const RINGS_INTERVAL = 10_000;
const HISTORY_INTERVAL = 30_000;
const APPS_INTERVAL = 60_000;
const JOBS_INTERVAL = 2_000;
const BUILD_INFO_INTERVAL = 60_000;

/**
 * Build metadata of the server this tab is talking to. Constant for the life
 * of a process, but re-polled so an open tab notices a redeploy under it.
 */
export function useBuildInfo() {
  return useQuery({
    queryKey: ["build-info"],
    queryFn: api.buildInfo,
    refetchInterval: BUILD_INFO_INTERVAL,
    staleTime: BUILD_INFO_INTERVAL,
  });
}

export function useApps() {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["apps"],
    queryFn: api.apps,
    enabled: !!token,
    refetchInterval: APPS_INTERVAL,
    staleTime: 30_000,
  });
}

/**
 * Lookup from app name to its display title (config `display_name`), falling
 * back to the name. Purely cosmetic — every API call keeps using the name.
 */
export function useAppTitle(): (app: string) => string {
  const { data } = useApps();
  const titles = data?.titles;
  return useCallback((app: string) => titles?.[app] ?? app, [titles]);
}

/** Lookup from app name to its config `location` pin, or undefined. */
export function useAppLocations(): Record<string, AppLocation> {
  const { data } = useApps();
  return data?.locations ?? {};
}

export function useRings(app: string | null) {
  const token = useAuthStore((s) => s.token);
  const autoRefresh = usePrefsStore((s) => s.autoRefresh);
  return useQuery({
    queryKey: ["rings", app],
    queryFn: () => api.rings(app!),
    enabled: !!token && !!app,
    refetchInterval: autoRefresh ? RINGS_INTERVAL : false,
    select: (data) => data.rings,
  });
}

/** The app's go-around policy, read from the same rings query (no extra request). */
export function useGoAround(app: string | null) {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["rings", app],
    queryFn: () => api.rings(app!),
    enabled: !!token && !!app,
    select: (data) => data.go_around,
  });
}

export function useHistory(app: string | null) {
  const token = useAuthStore((s) => s.token);
  const autoRefresh = usePrefsStore((s) => s.autoRefresh);
  return useQuery({
    queryKey: ["history", app],
    queryFn: () => api.history(app!),
    enabled: !!token && !!app,
    refetchInterval: autoRefresh ? HISTORY_INTERVAL : false,
    select: (data) => data.history ?? [],
  });
}

/** Merged, newest-first history across all apps for the activity feed. */
export function useActivityFeed(apps: string[]) {
  const token = useAuthStore((s) => s.token);
  const autoRefresh = usePrefsStore((s) => s.autoRefresh);
  return useQueries({
    queries: apps.map((app) => ({
      queryKey: ["history", app],
      queryFn: () => api.history(app),
      enabled: !!token,
      refetchInterval: autoRefresh ? HISTORY_INTERVAL : (false as const),
      select: (data: { history: HistoryEntry[] }) => data.history ?? [],
    })),
    combine: (results) => ({
      isPending: results.some((r) => r.isPending),
      items: results
        .flatMap((r) => r.data ?? [])
        .sort(
          (a, b) =>
            new Date(b.created_at).getTime() - new Date(a.created_at).getTime(),
        ),
    }),
  });
}

export interface GroupAppRings {
  app: string;
  rings: RingView[] | undefined;
  isPending: boolean;
  error: Error | null;
}

/** Ring state for every app of a group (shares the per-app rings cache). */
export function useGroupRings(apps: string[]): GroupAppRings[] {
  const token = useAuthStore((s) => s.token);
  const autoRefresh = usePrefsStore((s) => s.autoRefresh);
  return useQueries({
    queries: apps.map((app) => ({
      queryKey: ["rings", app],
      queryFn: () => api.rings(app),
      enabled: !!token,
      refetchInterval: autoRefresh ? RINGS_INTERVAL : (false as const),
    })),
    combine: (results) =>
      results.map((r, i) => ({
        app: apps[i],
        rings: r.data?.rings,
        isPending: r.isPending,
        error: r.error,
      })),
  });
}

/**
 * Newest job per application — SHARED server state, so a promotion started on
 * one person's screen is visible on everyone's.
 */
export function useJobs() {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["jobs"],
    queryFn: api.jobs,
    enabled: !!token,
    refetchInterval: JOBS_INTERVAL,
    select: (data) => data.jobs ?? [],
  });
}

/**
 * Which of the given apps currently have a seed/promote/rollback running —
 * by anyone, not just this browser.
 */
export function useDeployingApps(apps: string[]): Set<string> {
  const { data: jobs } = useJobs();
  return new Set(
    (jobs ?? [])
      .filter((j) => apps.includes(j.app) && !isTerminal(j))
      .map((j) => j.app),
  );
}

/**
 * Versions that exist in the app's source repository (github-deployed apps).
 * `supported: false` means the deployer can't enumerate them — free-form input.
 */
export function useVersions(app: string | null) {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["versions", app],
    queryFn: () => api.versions(app!),
    enabled: !!token && !!app,
    staleTime: 60_000,
  });
}

function isTerminal(job: Job | undefined): boolean {
  return job?.status === "success" || job?.status === "failed";
}

/** Stable identity of a job card (ids restart with the server, dates don't). */
const jobKey = (job: Job) => `${job.app}:${job.id}:${job.started_at}`;

// Module-level so several components watching the same job don't duplicate
// the completion toast/invalidation.
const handledJobs = new Set<string>();
// Jobs this browser saw running: their completion deserves a toast. A job
// first seen already-finished (e.g. on page load) does not.
const seenRunning = new Set<string>();

/** How long a finished card stays visible to users who never saw it run. */
const FINISHED_CARD_WINDOW_MS = 15 * 60 * 1000;

/**
 * The app's newest job from the SHARED server list — every user sees the same
 * card, whoever started the operation. On completion it shows a toast and
 * refreshes rings + history. The finished card stays visible until dismissed
 * (dismissal is per-browser); old finished jobs don't reappear on page load.
 */
export function useActiveJob(app: string | null) {
  const queryClient = useQueryClient();
  const { data: jobs, isError: jobsError } = useJobs();
  const dismissed = useJobsStore((s) => s.dismissed);
  const dismissKey = useJobsStore((s) => s.dismiss);
  const now = useNow(60_000);

  const job = app ? jobs?.find((j) => j.app === app) : undefined;

  useEffect(() => {
    if (!job) return;
    if (!isTerminal(job)) {
      seenRunning.add(jobKey(job));
      return;
    }
    const key = `${jobKey(job)}:${job.status}`;
    if (handledJobs.has(key)) return;
    handledJobs.add(key);
    // Only completions we watched happen get a toast — not history replayed
    // into a freshly opened tab.
    if (!seenRunning.has(jobKey(job))) return;

    const label = `${job.action} · ${job.app}`;
    if (job.status === "success") {
      toast.success(label, {
        description: job.result?.message ?? "completed successfully",
      });
    } else {
      toast.error(label, {
        description: job.error ?? job.result?.message ?? "operation failed",
      });
    }
    queryClient.invalidateQueries({ queryKey: ["rings", job.app] });
    queryClient.invalidateQueries({ queryKey: ["history", job.app] });
    queryClient.invalidateQueries({ queryKey: ["controls", job.app] });
  }, [job, queryClient]);

  // A finished card is shown if this browser saw it run or it finished
  // recently; anything older is stale context, not news.
  const finishedRecently =
    !job?.finished_at ||
    now - new Date(job.finished_at).getTime() < FINISHED_CARD_WINDOW_MS;
  const visible =
    !!job &&
    !dismissed.includes(jobKey(job)) &&
    (!isTerminal(job) || seenRunning.has(jobKey(job)) || finishedRecently);

  const running = !!job && !isTerminal(job);
  return {
    job: visible ? job : undefined,
    running,
    // Why actions are held, in words — every disabled deploy button shows it.
    // A failing jobs poll is called out: the "running" state may then be out
    // of date, and the operator should know it is a connection problem.
    busyReason: running
      ? `${job!.action === "promote" ? "A promotion" : job!.action === "seed" ? "A deploy" : `A ${job!.action}`}` +
        `${job!.ring ? ` to ${job!.ring}` : ""} is already running for this app — wait for it to finish.` +
        (jobsError ? " (Lost contact with the server; retrying…)" : "")
      : undefined,
    dismiss: () => job && dismissKey(jobKey(job)),
  };
}

/**
 * Ask the server's LLM to explain a failed job. The generation runs
 * server-side, detached from this request; the shared jobs poll delivers the
 * result to every viewer.
 */
export function useDiagnoseJob(app: string | null, jobId: string | undefined) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => {
      if (!app || !jobId) throw new Error("no job to diagnose");
      return api.diagnoseJob(app, jobId);
    },
    onSuccess: (res) => {
      // Cached answer (200) renders immediately; otherwise mark the job as
      // diagnosing so the button disables while the server generates.
      queryClient.setQueryData<{ jobs: Job[] }>(
        ["jobs"],
        (data) =>
          data && {
            jobs: data.jobs.map((j) =>
              j.app === app && j.id === jobId
                ? res.diagnosis
                  ? {
                      ...j,
                      diagnosis: res.diagnosis,
                      diagnosis_status: "done" as const,
                    }
                  : { ...j, diagnosis_status: "running" as const }
                : j,
            ),
          },
      );
      queryClient.invalidateQueries({ queryKey: ["jobs"] });
    },
    onError: (err: Error) =>
      toast.error("AI diagnosis failed", { description: err.message }),
  });
}

/**
 * State of a failed HISTORY entry's diagnosis; polls while the model runs.
 */
export function useHistoryDiagnosis(app: string | null, id: number | null) {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["history-diagnosis", app, id],
    queryFn: () => api.historyDiagnosis(app!, id!),
    enabled: !!token && !!app && id !== null,
    refetchInterval: (q) =>
      q.state.data?.diagnosis_status === "running" ? JOBS_INTERVAL : false,
  });
}

/**
 * A ring's test kit (links + AI plan) for its current version. version is
 * part of the key so a new deploy never shows the previous version's plan;
 * polls while the model is writing a plan.
 */
export function useTestKit(
  app: string | null,
  ring: string,
  version: string,
  enabled = true,
) {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["test-kit", app, ring, version],
    queryFn: () => api.testKit(app!, ring),
    enabled: enabled && !!token && !!app && !!version,
    refetchInterval: (q) =>
      q.state.data?.plan_status === "running" ? JOBS_INTERVAL : false,
  });
}

/** Ask the AI what to test on a ring's current version. */
export function useGenerateTestPlan(app: string | null, ring: string, version: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (refresh: boolean) => {
      if (!app) throw new Error("no application selected");
      return api.planTestKit(app, ring, refresh);
    },
    onSuccess: (kit) => {
      queryClient.setQueryData(["test-kit", app, ring, version], kit);
    },
    onError: (err: Error) =>
      toast.error("Could not suggest a test plan", { description: err.message }),
  });
}

/** Start the AI diagnosis of a failed history entry. */
export function useDiagnoseHistory(app: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => {
      if (!app) throw new Error("no application selected");
      return api.diagnoseHistory(app, id);
    },
    onSuccess: (_res, id) => {
      queryClient.invalidateQueries({
        queryKey: ["history-diagnosis", app, id],
      });
    },
    onError: (err: Error) =>
      toast.error("AI diagnosis failed", { description: err.message }),
  });
}

// ---- mutations (async job flow) ----

// ---- application groups (server-side, shared by every user) ----

export function useGroups() {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["groups"],
    queryFn: api.groups,
    enabled: !!token,
    refetchInterval: 30_000,
    select: (data) => data.groups ?? [],
  });
}

export function useCreateGroup() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ name, apps }: { name: string; apps: string[] }) =>
      api.createGroup(name, apps),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["groups"] }),
    onError: (err: Error) =>
      toast.error("Could not create group", { description: err.message }),
  });
}

export function useUpdateGroup() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      id,
      name,
      apps,
    }: {
      id: string;
      name: string;
      apps: string[];
    }) => api.updateGroup(id, name, apps),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["groups"] }),
    onError: (err: Error) =>
      toast.error("Could not update group", { description: err.message }),
  });
}

export function useDeleteGroup() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api.deleteGroup(id),
    onSuccess: (_res, id) => {
      queryClient.invalidateQueries({ queryKey: ["groups"] });
      // Leaving a deleted group's page selected would strand the view.
      if (usePrefsStore.getState().selectedGroup === id) {
        usePrefsStore.getState().selectGroup(null);
      }
    },
    onError: (err: Error) =>
      toast.error("Could not delete group", { description: err.message }),
  });
}

const TOPOLOGY_INTERVAL = 30_000;

/** Effective fleet dependency edges (config ∪ user − suppressions). */
export function useTopology() {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["topology"],
    queryFn: api.topology,
    enabled: !!token,
    refetchInterval: TOPOLOGY_INTERVAL,
    staleTime: 10_000,
    select: (data) => data.edges ?? [],
  });
}

export function useAddTopologyEdge() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ from, to }: { from: string; to: string }) =>
      api.addTopologyEdge(from, to),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["topology"] }),
    onError: (err: Error) =>
      toast.error("Could not add dependency", { description: err.message }),
  });
}

export function useRemoveTopologyEdge() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ from, to }: { from: string; to: string }) =>
      api.removeTopologyEdge(from, to),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["topology"] }),
    onError: (err: Error) =>
      toast.error("Could not remove dependency", { description: err.message }),
  });
}

/** Whether prod deploys need a password, and which ring is "prod" (the last). */
/**
 * Whether deploying into production needs the password, and which ring that
 * is. Fails SAFE: until /api/apps has answered (first load, or a refresh
 * error), production is assumed protected and the last of the app's own rings
 * is assumed to be production — so the password field is shown rather than
 * hidden. Hiding it would let the request go out without a password and come
 * back as a 403 the operator has no field to fix.
 */
export function useProdProtection(rings?: RingView[]) {
  const { data } = useApps();
  const fallbackRing = rings?.[rings.length - 1]?.ring.name;
  return {
    prodProtected: data ? !!data.prod_protected : true,
    prodRing: data?.rings?.[data.rings.length - 1]?.name ?? fallbackRing,
  };
}

export function useSeedMutation(app: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      ring,
      version,
      ...opts
    }: {
      ring: string;
      version: string;
      password?: string;
      crCode?: string;
      srCode?: string;
      overrideReason?: string;
      overrideGrafana?: boolean;
      overrideAI?: boolean;
    }) => {
      if (!app) throw new Error("no application selected");
      return api.seed(app, ring, version, opts);
    },
    onSuccess: (_res, { ring, version }) => {
      // The shared jobs poll picks the new job up; refetch now for snappiness.
      queryClient.invalidateQueries({ queryKey: ["jobs"] });
      toast.info("Seed started", {
        description: `${app}: ${version} → ${ring}`,
      });
    },
    onError: (err: Error) =>
      toast.error("Seed failed", { description: err.message }),
  });
}

export function usePromoteMutation(app: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      fromRing,
      ...opts
    }: {
      fromRing: string;
      password?: string;
      crCode?: string;
      srCode?: string;
      overrideReason?: string;
      overrideGrafana?: boolean;
      overrideAI?: boolean;
    }) => {
      if (!app) throw new Error("no application selected");
      return api.promote(app, fromRing, opts);
    },
    onSuccess: (_res, { fromRing }) => {
      queryClient.invalidateQueries({ queryKey: ["jobs"] });
      toast.info("Promotion started", {
        description: `${app}: promoting from ${fromRing}`,
      });
    },
    onError: (err: Error) =>
      toast.error("Promotion failed", { description: err.message }),
  });
}

/**
 * Promote a set of apps (usually a group) from one ring with a single
 * request — so the production password is typed once, not once per app.
 */
export function useBatchPromoteMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      apps,
      stages,
      fromRing,
      ...opts
    }: {
      apps: string[];
      /** Ordered promotion: each step waits for the one before it. */
      stages?: string[][];
      fromRing: string;
      password?: string;
      crCode?: string;
      srCode?: string;
    }) =>
      api.batchPromote(stages && stages.length > 1 ? { stages } : { apps }, fromRing, opts),
    onSuccess: (res) => {
      queryClient.invalidateQueries({ queryKey: ["jobs"] });
      const skipped = res.results.length - res.started;
      if (res.rollout_id) {
        toast.info(`Ordered promotion to ${res.to_ring} started`, {
          description: `Step 1 of ${res.rollout?.stages.length ?? "?"} is deploying.`,
        });
        return;
      }
      toast.info(
        `Promoting ${res.started} app${res.started === 1 ? "" : "s"} to ${res.to_ring}`,
        skipped > 0
          ? { description: `${skipped} could not start — see the dialog for why.` }
          : undefined,
      );
    },
  });
}

/** Follow an ordered group promotion until it finishes. */
export function useRollout(id: string | undefined) {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["rollout", id],
    queryFn: () => api.rollout(id!),
    enabled: !!token && !!id,
    refetchInterval: (q) => (q.state.data && q.state.data.status !== "running" ? false : 2000),
  });
}

/** Flip a ring's auto-promote switch, updating the cached rings optimistically. */
export function useAutoPromoteMutation(app: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      ring,
      enabled,
      password,
    }: {
      ring: string;
      enabled: boolean;
      password?: string;
    }) => {
      if (!app) throw new Error("no application selected");
      return api.setAutoPromote(app, ring, enabled, password);
    },
    onMutate: async ({ ring, enabled }) => {
      await queryClient.cancelQueries({ queryKey: ["rings", app] });
      const prev = queryClient.getQueryData<{ rings: RingView[] }>([
        "rings",
        app,
      ]);
      queryClient.setQueryData<{ rings: RingView[] }>(
        ["rings", app],
        (data) =>
          data && {
            rings: data.rings.map((r) =>
              r.ring.name === ring ? { ...r, auto_promote: enabled } : r,
            ),
          },
      );
      return { prev };
    },
    onError: (err: Error, _vars, ctx) => {
      if (ctx?.prev) queryClient.setQueryData(["rings", app], ctx.prev);
      toast.error("Could not change auto-promote", {
        description: err.message,
      });
    },
    onSettled: () => {
      queryClient.invalidateQueries({ queryKey: ["rings", app] });
    },
  });
}

// ---- promotion-policy gates: maintenance windows & sign-offs ----

const GATES_INTERVAL = 15_000;

/** Maintenance view for an app (config-recurring + ad-hoc windows + status). */
export function useMaintenanceWindows(app: string | null) {
  const token = useAuthStore((s) => s.token);
  const autoRefresh = usePrefsStore((s) => s.autoRefresh);
  return useQuery({
    queryKey: ["maintenance", app],
    queryFn: () => api.maintenanceWindows(app!),
    enabled: !!token && !!app,
    refetchInterval: autoRefresh ? GATES_INTERVAL : false,
  });
}

export function useCreateMaintenanceWindow(app: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (win: {
      ring: string;
      starts_at: string;
      ends_at: string;
      reason: string;
      created_by: string;
    }) => {
      if (!app) throw new Error("no application selected");
      return api.createMaintenanceWindow(app, win);
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["maintenance", app] });
      queryClient.invalidateQueries({ queryKey: ["rings", app] });
      toast.success("Maintenance window opened");
    },
    onError: (err: Error) =>
      toast.error("Could not open window", { description: err.message }),
  });
}

export function useDeleteMaintenanceWindow(app: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => {
      if (!app) throw new Error("no application selected");
      return api.deleteMaintenanceWindow(app, id);
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["maintenance", app] });
      queryClient.invalidateQueries({ queryKey: ["rings", app] });
    },
    onError: (err: Error) =>
      toast.error("Could not close window", { description: err.message }),
  });
}

/** All recorded sign-offs for an app (newest first). */
export function useSignoffs(app: string | null) {
  const token = useAuthStore((s) => s.token);
  const autoRefresh = usePrefsStore((s) => s.autoRefresh);
  return useQuery({
    queryKey: ["signoffs", app],
    queryFn: () => api.signoffs(app!),
    enabled: !!token && !!app,
    refetchInterval: autoRefresh ? GATES_INTERVAL : false,
    select: (data) => data.signoffs ?? [],
  });
}

/** External QA agent status (workflow go/no-go + env health). Idle when off. */
export function useQAStatus(app?: string | null) {
  const token = useAuthStore((s) => s.token);
  const apps = useApps();
  const enabled = !!apps.data?.qa_enabled;
  const autoRefresh = usePrefsStore((s) => s.autoRefresh);
  return useQuery({
    queryKey: ["qa", app ?? ""],
    queryFn: () => api.qa(app || undefined),
    enabled: !!token && enabled,
    refetchInterval: autoRefresh ? GATES_INTERVAL : false,
  });
}

export function useRecordSignoff(app: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (so: {
      ring: string;
      version: string;
      decision: "go" | "no_go";
      engineer: string;
      qa_status: string;
      note?: string;
    }) => {
      if (!app) throw new Error("no application selected");
      return api.createSignoff(app, so);
    },
    onSuccess: (_res, { decision, version, ring }) => {
      queryClient.invalidateQueries({ queryKey: ["signoffs", app] });
      toast.success(
        decision === "go" ? "Signed off (GO)" : "Recorded (NO-GO)",
        { description: `${version} → ${ring}` },
      );
    },
    onError: (err: Error) =>
      toast.error("Could not record sign-off", { description: err.message }),
  });
}

export function useRollbackMutation(app: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ ring }: { ring: string }) => {
      if (!app) throw new Error("no application selected");
      return api.rollback(app, ring);
    },
    onSuccess: (_res, { ring }) => {
      queryClient.invalidateQueries({ queryKey: ["jobs"] });
      toast.info("Rollback started", {
        description: `${app}: rolling back ${ring}`,
      });
    },
    onError: (err: Error) =>
      toast.error("Rollback failed", { description: err.message }),
  });
}

// ---- multi-service pipelines (config `pipelines:`) ----

const PIPELINES_INTERVAL = 10_000;

const pipelineTerminal = (status: string | undefined) =>
  status === "success" || status === "failed" || status === "cancelled";

export function usePipelines() {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["pipelines"],
    queryFn: api.pipelines,
    enabled: !!token,
    refetchInterval: PIPELINES_INTERVAL,
    // An older server has no pipelines endpoint; treat that as "none".
    retry: (n, err) => !(err instanceof ApiError && err.status === 404) && n < 2,
    select: (data) => data ?? [],
  });
}

export function usePipelineRuns(name: string | null) {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["pipeline-runs", name],
    queryFn: () => api.pipelineRuns(name!),
    enabled: !!token && !!name,
    // Poll fast while any run is live, so the history list and the graph move
    // together.
    refetchInterval: (q) =>
      (q.state.data ?? []).some((r) => !pipelineTerminal(r.status))
        ? JOBS_INTERVAL
        : // Idle, but a run may be started from another screen or by CI.
          5_000,
    select: (data) => data ?? [],
  });
}

export function usePipelineRun(id: string | null) {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["pipeline-run", id],
    queryFn: () => api.pipelineRun(id!),
    enabled: !!token && !!id,
    refetchInterval: (q) =>
      pipelineTerminal(q.state.data?.status) ? false : JOBS_INTERVAL,
  });
}

/** One specific job (not just the newest per app); polls until it finishes. */
export function useJob(app: string | null, id: string | null | undefined) {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["job", app, id],
    queryFn: () => api.job(app!, id!),
    enabled: !!token && !!app && !!id,
    refetchInterval: (q) => (isTerminal(q.state.data) ? false : JOBS_INTERVAL),
  });
}

function usePipelineMutation<V>(
  fn: (v: V) => Promise<PipelineRun>,
  failure: string,
  onRun?: (run: PipelineRun) => void,
) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: (run) => {
      queryClient.setQueryData(["pipeline-run", run.id], run);
      queryClient.invalidateQueries({ queryKey: ["pipeline-runs", run.pipeline] });
      queryClient.invalidateQueries({ queryKey: ["pipelines"] });
      onRun?.(run);
    },
    onError: (err: Error) => toast.error(failure, { description: err.message }),
  });
}

export function useStartPipeline(
  name: string,
  onRun?: (run: PipelineRun) => void,
) {
  return usePipelineMutation(
    (body: StartPipelineRequest) => api.startPipeline(name, body),
    "Could not start pipeline",
    onRun,
  );
}

export function useDecidePipelineStage() {
  return usePipelineMutation(
    (v: { id: string; stage: string; decision: "approve" | "reject"; note?: string }) =>
      api.decidePipelineStage(v.id, v.stage, v.decision, v.note),
    "Could not record the decision",
  );
}

export function useCancelPipelineRun() {
  return usePipelineMutation(
    (id: string) => api.cancelPipelineRun(id),
    "Could not cancel the run",
  );
}

export function useRerunPipeline(onRun?: (run: PipelineRun) => void) {
  return usePipelineMutation(
    (v: { id: string; password?: string }) => api.rerunPipeline(v.id, v.password),
    "Could not re-run",
    onRun,
  );
}

// ---- security & compliance ----

/** An app's security policy, per-ring posture, recent scans and waivers. */
export function useSecurity(app: string | null) {
  const token = useAuthStore((s) => s.token);
  const autoRefresh = usePrefsStore((s) => s.autoRefresh);
  return useQuery({
    queryKey: ["security", app],
    queryFn: () => api.security(app!),
    enabled: !!token && !!app,
    refetchInterval: autoRefresh ? GATES_INTERVAL : false,
    // Older servers have no security endpoints: treat as "not available".
    retry: (n, err) => !(err instanceof ApiError && err.status === 404) && n < 2,
  });
}

/** Would `version` pass the security gate into `ring`? */
export function useSecurityEvaluation(
  app: string | null,
  version: string | undefined,
  ring?: string,
) {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["security-eval", app, version, ring ?? ""],
    queryFn: () => api.evaluateSecurity(app!, version!, ring),
    enabled: !!token && !!app && !!version,
    refetchInterval: GATES_INTERVAL,
    retry: false,
  });
}

export function useCreateWaiver(app: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (w: { finding: string; ring?: string; reason: string; days?: number }) => {
      if (!app) throw new Error("no application selected");
      return api.createWaiver(app, w);
    },
    onSuccess: (w) => {
      queryClient.invalidateQueries({ queryKey: ["security", app] });
      queryClient.invalidateQueries({ queryKey: ["security-eval", app] });
      toast.success("Waiver recorded", { description: `${w.finding} accepted until ${new Date(w.expires_at).toLocaleDateString()}` });
    },
    onError: (err: Error) => toast.error("Could not record waiver", { description: err.message }),
  });
}

export function useScanSecrets(app: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (version: string) => {
      if (!app) throw new Error("no application selected");
      return api.scanSecrets(app, version);
    },
    onSuccess: (s) => {
      queryClient.invalidateQueries({ queryKey: ["security", app] });
      queryClient.invalidateQueries({ queryKey: ["security-eval", app] });
      queryClient.invalidateQueries({ queryKey: ["devops", app] });
      const n = s.critical + s.high + s.medium + s.low;
      if (n === 0) toast.success(`No secrets in ${s.version}`, { description: s.summary });
      else toast.error(`${n} secret${n === 1 ? "" : "s"} found in ${s.version}`, { description: s.summary });
    },
    onError: (err: Error) => toast.error("Secret scan failed", { description: err.message }),
  });
}

export function useAppControls(app: string | null) {
  const token = useAuthStore((s) => s.token);
  const autoRefresh = usePrefsStore((s) => s.autoRefresh);
  return useQuery({
    queryKey: ["controls", app],
    queryFn: () => api.controls(app!),
    enabled: !!token && !!app,
    refetchInterval: autoRefresh ? GATES_INTERVAL : false,
  });
}

export function useControlsBrief(app: string | null) {
  return useMutation({
    mutationFn: (hop: { from: string; to: string }) => {
      if (!app) throw new Error("no application selected");
      return api.controlsBrief(app, hop.from, hop.to);
    },
    onError: (err: Error) =>
      toast.error("Could not brief this hop", { description: err.message }),
  });
}

export function useDeleteWaiver(app: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => {
      if (!app) throw new Error("no application selected");
      return api.deleteWaiver(app, id);
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["security", app] });
      queryClient.invalidateQueries({ queryKey: ["security-eval", app] });
      toast.success("Waiver revoked");
    },
    onError: (err: Error) => toast.error("Could not revoke waiver", { description: err.message }),
  });
}

// ---- seven levels of DevOps & observability ----

const OBS_INTERVAL = 15_000;

const notOn404 = (n: number, err: Error) =>
  !(err instanceof ApiError && err.status === 404) && n < 2;

/** The app's seven DevOps levels (null data on servers without the endpoint). */
export function useDevOps(app: string | null) {
  const token = useAuthStore((s) => s.token);
  const autoRefresh = usePrefsStore((s) => s.autoRefresh);
  return useQuery({
    queryKey: ["devops", app],
    queryFn: () => api.devops(app!),
    enabled: !!token && !!app,
    refetchInterval: autoRefresh ? OBS_INTERVAL * 2 : false,
    retry: notOn404,
  });
}

/** Seven-level maturity for every app. */
export function useDevOpsFleet() {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["devops-fleet"],
    queryFn: api.devopsFleet,
    enabled: !!token,
    refetchInterval: 60_000,
    select: (d) => d.apps ?? [],
    retry: notOn404,
  });
}

/** Built-in prober: per-ring uptime, latency baseline and error budgets. */
export function useObservability(app: string | null) {
  const token = useAuthStore((s) => s.token);
  const autoRefresh = usePrefsStore((s) => s.autoRefresh);
  return useQuery({
    queryKey: ["observability", app],
    queryFn: () => api.observability(app!),
    enabled: !!token && !!app,
    refetchInterval: autoRefresh ? OBS_INTERVAL : false,
    retry: notOn404,
  });
}

// ---- AI crew ----

/** The app's AI crew; polls faster while a fix is being written. */
export function useCopilot(app: string | null) {
  const token = useAuthStore((s) => s.token);
  return useQuery({
    queryKey: ["copilot", app],
    queryFn: () => api.copilot(app!),
    enabled: !!token && !!app,
    refetchInterval: (q) =>
      q.state.data?.blockers.some((b) => b.fix?.status === "running") ? 3_000 : 30_000,
    retry: notOn404,
  });
}

export function useSetFlightMode(app: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (v: { mode: import("@/lib/types").FlightMode; password?: string }) => {
      if (!app) throw new Error("no application selected");
      return api.setFlightMode(app, v.mode, v.password);
    },
    onSuccess: (r) => {
      queryClient.invalidateQueries({ queryKey: ["copilot", app] });
      toast.success(`Flight mode: ${r.mode}`);
    },
    onError: (err: Error) =>
      toast.error("Could not switch flight mode", { description: err.message }),
  });
}

export function useCrewReview(app: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (v: { ring: string; version: string }) => {
      if (!app) throw new Error("no application selected");
      return api.crewReview(app, v.ring, v.version);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["copilot", app] }),
    onError: (err: Error) =>
      toast.error("The AI crew could not review", { description: err.message }),
  });
}

export function useRequestFix(app: string | null) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (blocker: string) => {
      if (!app) throw new Error("no application selected");
      return api.requestFix(app, blocker);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["copilot", app] }),
    onError: (err: Error) =>
      toast.error("The AI fixer could not start", { description: err.message }),
  });
}

// ---- missions ----

/** An app's missions; polls faster while the crew is writing suggestions. */
export function useMissions(app: string | null) {
  const token = useAuthStore((s) => s.token);
  const autoRefresh = usePrefsStore((s) => s.autoRefresh);
  return useQuery({
    queryKey: ["missions", app],
    queryFn: () => api.missions(app!),
    enabled: !!token && !!app,
    refetchInterval: (q) =>
      q.state.data?.missions.some((m) => m.advice?.status === "running")
        ? 3_000
        : autoRefresh
          ? 30_000
          : false,
    retry: notOn404,
  });
}

function useMissionMutation<T, R>(
  app: string | null,
  fn: (app: string, arg: T) => Promise<R>,
  failure: string,
  success?: string,
) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (arg: T) => {
      if (!app) throw new Error("no application selected");
      return fn(app, arg);
    },
    onSuccess: () => {
      if (success) toast.success(success);
      return queryClient.invalidateQueries({ queryKey: ["missions", app] });
    },
    onError: (err: Error) => toast.error(failure, { description: err.message }),
  });
}

export function useCreateMission(app: string | null) {
  return useMissionMutation(app, (a, spec: MissionSpec) => api.createMission(a, spec), "Could not create the mission", "Mission created — measuring now");
}

export function useDeleteMission(app: string | null) {
  return useMissionMutation(app, (a, id: string) => api.deleteMission(a, id), "Could not delete the mission", "Mission deleted");
}

export function useEvaluateMission(app: string | null) {
  return useMissionMutation(app, (a, id: string) => api.evaluateMission(a, id), "Could not measure the mission");
}

export function useSuggestMission(app: string | null) {
  return useMissionMutation(app, (a, id: string) => api.suggestMission(a, id), "The crew could not start");
}

export function useDismissSuggestion(app: string | null) {
  return useMissionMutation(
    app,
    (a, v: { id: string; n: number }) => api.dismissSuggestion(a, v.id, v.n),
    "Could not dismiss the suggestion",
  );
}

export function useDraftMission(app: string | null) {
  return useMutation({
    mutationFn: (goal: string) => {
      if (!app) throw new Error("no application selected");
      return api.draftMission(app, goal);
    },
    onError: (err: Error) => toast.error("The crew could not draft a mission", { description: err.message }),
  });
}
