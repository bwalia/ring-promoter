import { toast } from "sonner";
import { activeCluster, authHeaders, SESSION_TOKEN, useAuthStore } from "@/lib/stores";
import type {
  GoAroundPolicy,
  Mission,
  MissionAdvice,
  MissionDraft,
  MissionSpec,
  MissionsView,
  AppGroup,
  AppsResponse,
  BuildInfo,
  HistoryDiagnosis,
  TestKit,
  HistoryEntry,
  Job,
  MaintenanceView,
  MaintenanceWindow,
  PipelineDef,
  PipelineRun,
  QAStatus,
  RingView,
  SecurityEvaluation,
  ControlsView,
  CopilotView,
  CrewReview,
  BlockerFix,
  FlightMode,
  DevOpsView,
  ObservabilityView,
  SecurityScan,
  SecurityView,
  SecurityWaiver,
  Signoff,
  StartPipelineRequest,
  TopologyResponse,
  VersionsResponse,
  BatchPromoteResponse,
  PromotionPlanResponse,
  RolloutView,
} from "@/lib/types";

/**
 * The extras a seed/promote may carry to get past an app's promotion policy:
 * the production password, a change-request code, and a Grafana-gate override
 * (which the server rejects unless it comes with a reason).
 */
export interface GateOpts {
  password?: string;
  crCode?: string;
  srCode?: string;
  overrideReason?: string;
  /**
   * Overrule a Grafana no-go. Defaults to true when overrideReason is given
   * without overrideAI (the historical meaning of a reason alone).
   */
  overrideGrafana?: boolean;
  /** CoPilot only: promote past the AI crew's no-go (needs overrideReason). */
  overrideAI?: boolean;
}

function gateBody(o: GateOpts): Record<string, unknown> {
  return {
    ...(o.password ? { password: o.password } : {}),
    ...(o.crCode ? { cr_code: o.crCode } : {}),
    ...(o.srCode ? { sr_code: o.srCode } : {}),
    ...(o.overrideReason ? { override_reason: o.overrideReason } : {}),
    ...(o.overrideReason && (o.overrideGrafana ?? !o.overrideAI)
      ? { override_grafana: true }
      : {}),
    ...(o.overrideReason && o.overrideAI ? { override_ai: true } : {}),
  };
}

export class ApiError extends Error {
  status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

// Every request is bounded. A hung connection (edge proxy stall, laptop
// waking from sleep, flaky Wi-Fi) must surface as a clear error the operator
// can act on — never as a spinner that turns forever and a button that stays
// disabled. Mutations only enqueue a job (202 in milliseconds), so they get
// the same generous bound as reads.
const REQUEST_TIMEOUT_MS = 30_000;

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const auth = useAuthStore.getState();
  const { token, activeId } = auth;
  const baseUrl = activeCluster(auth).url;
  const timeout = new AbortController();
  const timer = setTimeout(() => timeout.abort(), REQUEST_TIMEOUT_MS);
  // Honor a caller's own signal (e.g. react-query cancelling a stale fetch)
  // as well as the timeout.
  const callerSignal = init?.signal;
  if (callerSignal) {
    if (callerSignal.aborted) timeout.abort();
    else callerSignal.addEventListener("abort", () => timeout.abort(), { once: true });
  }
  let res: Response;
  try {
    res = await fetch(baseUrl + path, {
      ...init,
      signal: timeout.signal,
      headers: {
        ...(init?.body ? { "Content-Type": "application/json" } : {}),
        ...authHeaders(token),
        ...init?.headers,
      },
    });
  } catch (err) {
    clearTimeout(timer);
    if (err instanceof DOMException && err.name === "AbortError") {
      // Cancelled by the caller: propagate as-is so react-query ignores it.
      if (callerSignal?.aborted) throw err;
      const mutating = (init?.method ?? "GET").toUpperCase() !== "GET";
      throw new ApiError(
        0,
        `${host(baseUrl)} did not answer within ${REQUEST_TIMEOUT_MS / 1000}s. ` +
          (mutating
            ? // The request may have arrived even though the answer didn't:
              // never claim nothing happened.
              "The operation may still have started — check the job status on this page before trying again."
            : "Check your connection; this view will keep retrying."),
      );
    }
    throw new ApiError(0, unreachableMessage(baseUrl));
  }
  clearTimeout(timer);

  let body: unknown;
  try {
    body = await res.json();
  } catch {
    body = undefined;
  }

  if (!res.ok) {
    // Token rejected: drop back to the token gate — unless the operator has
    // switched cluster since, when the 401 is about a token no longer in use.
    if (res.status === 401 && useAuthStore.getState().activeId === activeId) {
      useAuthStore.getState().signOut();
      // Say why the console just jumped to the token screen; otherwise an
      // operator mid-promotion only sees their dialog vanish.
      toast.error("Signed out", {
        id: "signed-out",
        description:
          token === SESSION_TOKEN
            ? "Your OpsAPI session has ended. Sign in again to continue."
            : "The server rejected this browser's access token (it may have been rotated). Sign in again to continue.",
      });
    }
    const message =
      body && typeof body === "object" && "error" in body
        ? String((body as { error: unknown }).error)
        : `request failed with status ${res.status}`;
    throw new ApiError(res.status, message);
  }
  return body as T;
}

/**
 * Why a fetch to another cluster threw. Browsers hide the reason (DNS, TLS,
 * CORS and mixed content all look the same), so name the likely ones.
 */
function host(baseUrl: string): string {
  return baseUrl ? baseUrl.replace(/^https?:\/\//, "") : "The server";
}

export function unreachableMessage(baseUrl: string): string {
  if (!baseUrl) return "Could not reach the server. Is it running?";
  const host = baseUrl.replace(/^https?:\/\//, "");
  if (
    baseUrl.startsWith("http:") &&
    typeof window !== "undefined" &&
    window.location.protocol === "https:"
  ) {
    return `This console is on HTTPS, so the browser blocks plain-HTTP ${host}. Use its https:// address.`;
  }
  return (
    `Could not reach ${host}. Check the address, that this browser can reach it, ` +
    "and that it runs a Ring Promoter recent enough to accept other consoles " +
    "(and RP_CORS_ORIGINS, if set, includes this console)."
  );
}

const app = (name: string) => `/api/apps/${encodeURIComponent(name)}`;

export const api = {
  /**
   * Validate a token without touching the store (used by the token gate and
   * the add-cluster dialog). Resolves to the number of applications, or null
   * when the token is rejected. `baseUrl` defaults to the active cluster.
   */
  async validateToken(
    token: string,
    baseUrl: string = activeCluster(useAuthStore.getState()).url,
  ): Promise<number | null> {
    let res: Response;
    try {
      res = await fetch(`${baseUrl}/api/apps`, {
        headers: authHeaders(token),
      });
    } catch {
      throw new ApiError(0, unreachableMessage(baseUrl));
    }
    if (res.status === 401) return null;
    if (!res.ok) throw new ApiError(res.status, `server error (${res.status})`);
    try {
      const body = (await res.json()) as Partial<AppsResponse>;
      return body.apps?.length ?? 0;
    } catch {
      throw new ApiError(res.status, "That address answered, but not as a Ring Promoter server.");
    }
  },

  /** Build metadata of the running server. Served outside the auth mux. */
  buildInfo: () => request<BuildInfo>("/version"),

  apps: () => request<AppsResponse>("/api/apps"),

  rings: (name: string) =>
    request<{ rings: RingView[]; go_around?: GoAroundPolicy }>(`${app(name)}/rings`),

  history: (name: string) =>
    request<{ history: HistoryEntry[] }>(`${app(name)}/history`),

  versions: (name: string) =>
    request<VersionsResponse>(`${app(name)}/versions`),

  // Application groups live on the server (shared by every user), not in the
  // browser.
  groups: () => request<{ groups: AppGroup[] }>("/api/groups"),

  createGroup: (name: string, apps: string[]) =>
    request<AppGroup>("/api/groups", {
      method: "POST",
      body: JSON.stringify({ name, apps }),
    }),

  updateGroup: (id: string, name: string, apps: string[]) =>
    request<AppGroup>(`/api/groups/${encodeURIComponent(id)}`, {
      method: "PUT",
      body: JSON.stringify({ name, apps }),
    }),

  deleteGroup: (id: string) =>
    request<{ status: string }>(`/api/groups/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),

  // Fleet dependency topology (config depends_on ∪ user edges − suppressions).
  topology: () => request<TopologyResponse>("/api/topology"),

  addTopologyEdge: (from: string, to: string) =>
    request<{ status: string }>("/api/topology/edges", {
      method: "POST",
      body: JSON.stringify({ from, to }),
    }),

  removeTopologyEdge: (from: string, to: string) =>
    request<{ status: string }>(
      `/api/topology/edges?from=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}`,
      { method: "DELETE" },
    ),

  restoreTopologyEdge: (from: string, to: string) =>
    request<{ status: string }>("/api/topology/edges/restore", {
      method: "POST",
      body: JSON.stringify({ from, to }),
    }),

  job: (name: string, id: string) =>
    request<Job>(`${app(name)}/jobs/${encodeURIComponent(id)}`),

  // Newest job per app, shared by every user of the control plane — this is
  // how a promotion started on one screen shows up on all the others.
  jobs: () => request<{ jobs: Job[] }>("/api/jobs"),

  // AI diagnosis of a failed HISTORY entry. Recent failures carry the step
  // logs saved when they happened; older ones fall back to the recorded
  // summary. The answer is persisted server-side, shared by everyone.
  diagnoseHistory: (name: string, id: number) =>
    request<HistoryDiagnosis>(`${app(name)}/history/${id}/diagnose`, {
      method: "POST",
    }),

  historyDiagnosis: (name: string, id: number) =>
    request<HistoryDiagnosis>(`${app(name)}/history/${id}/diagnose`),

  // Where to test a ring's current version: links plus the AI test plan.
  testKit: (name: string, ring: string) =>
    request<TestKit>(`${app(name)}/rings/${encodeURIComponent(ring)}/test-kit`),

  // Ask the server's LLM what to test. Runs detached server-side: 202 means
  // poll testKit until plan_status resolves. refresh regenerates a plan.
  planTestKit: (name: string, ring: string, refresh = false) =>
    request<TestKit>(
      `${app(name)}/rings/${encodeURIComponent(ring)}/test-kit/plan${refresh ? "?refresh=1" : ""}`,
      { method: "POST" },
    ),

  // Ask the server's LLM why a failed job failed. The generation runs
  // server-side detached from this request: 202 + running means poll the job
  // until diagnosis_status resolves; 200 + diagnosis is the cached answer.
  diagnoseJob: (name: string, id: string) =>
    request<{ diagnosis?: string; diagnosis_status?: string }>(
      `${app(name)}/jobs/${encodeURIComponent(id)}/diagnose`,
      { method: "POST" },
    ),

  // Mutations always use the async job flow so the UI can render live
  // step-by-step progress; each returns the job id to poll.
  seed: (name: string, ring: string, version: string, opts: GateOpts = {}) =>
    request<{ job_id: string }>(`${app(name)}/seed?async=1`, {
      method: "POST",
      body: JSON.stringify({ ring, version, ...gateBody(opts) }),
    }),

  promote: (name: string, fromRing: string, opts: GateOpts = {}) =>
    request<{ job_id: string }>(`${app(name)}/promote?async=1`, {
      method: "POST",
      body: JSON.stringify({ from_ring: fromRing, ...gateBody(opts) }),
    }),

  // Promote several apps from the same ring in one request. The production
  // password (when the target is production) is checked once for the batch;
  // each app still gets its own gates, job, health checks and rollback.
  // With stages, the promotion is ordered: each step starts only after the
  // one before it fully succeeded.
  batchPromote: (
    target: { apps: string[] } | { stages: string[][] },
    fromRing: string,
    opts: Pick<GateOpts, "password" | "crCode" | "srCode"> = {},
  ) =>
    request<BatchPromoteResponse>(`/api/promote/batch`, {
      method: "POST",
      body: JSON.stringify({ ...target, from_ring: fromRing, ...gateBody(opts) }),
    }),

  // Suggested order for a group promotion: the dependency map's, or with
  // ai=true the model's (checked against the map server-side).
  promotionPlan: (apps: string[], fromRing: string, ai = false) =>
    request<PromotionPlanResponse>(`/api/promote/plan`, {
      method: "POST",
      body: JSON.stringify({ apps, from_ring: fromRing, ...(ai ? { ai: true } : {}) }),
    }),

  rollout: (id: string) =>
    request<RolloutView>(`/api/promote/rollouts/${encodeURIComponent(id)}`),

  // ---- promotion-policy gates ----

  maintenanceWindows: (name: string) =>
    request<MaintenanceView>(`${app(name)}/maintenance-windows`),

  createMaintenanceWindow: (
    name: string,
    win: {
      ring: string;
      starts_at: string;
      ends_at: string;
      reason: string;
      created_by: string;
    },
  ) =>
    request<MaintenanceWindow>(`${app(name)}/maintenance-windows`, {
      method: "POST",
      body: JSON.stringify(win),
    }),

  deleteMaintenanceWindow: (name: string, id: string) =>
    request<{ status: string }>(
      `${app(name)}/maintenance-windows/${encodeURIComponent(id)}`,
      { method: "DELETE" },
    ),

  signoffs: (name: string) =>
    request<{ signoffs: Signoff[] }>(`${app(name)}/signoffs`),

  createSignoff: (
    name: string,
    so: {
      ring: string;
      version: string;
      decision: "go" | "no_go";
      engineer: string;
      qa_status: string;
      note?: string;
    },
  ) =>
    request<Signoff>(`${app(name)}/signoffs`, {
      method: "POST",
      body: JSON.stringify(so),
    }),

  /** External QA agent status. Returns {enabled:false} when not configured. */
  qa: (app?: string) =>
    request<QAStatus>(
      app ? `/api/qa?app=${encodeURIComponent(app)}` : "/api/qa",
    ),

  rollback: (name: string, ring: string) =>
    request<{ job_id: string }>(`${app(name)}/rollback?async=1`, {
      method: "POST",
      body: JSON.stringify({ ring }),
    }),

  setAutoPromote: (
    name: string,
    ring: string,
    enabled: boolean,
    password?: string,
  ) =>
    request<{ app: string; ring: string; auto_promote: boolean }>(
      `${app(name)}/rings/${encodeURIComponent(ring)}/auto-promote`,
      {
        method: "PUT",
        body: JSON.stringify({ enabled, ...(password ? { password } : {}) }),
      },
    ),

  // ---- multi-service pipelines ----

  pipelines: () => request<PipelineDef[]>("/api/pipelines"),

  pipelineRuns: (name: string) =>
    request<PipelineRun[]>(
      `/api/pipelines/${encodeURIComponent(name)}/runs`,
    ),

  startPipeline: (name: string, body: StartPipelineRequest) =>
    request<PipelineRun>(`/api/pipelines/${encodeURIComponent(name)}/runs`, {
      method: "POST",
      body: JSON.stringify(body),
    }),

  pipelineRun: (id: string) =>
    request<PipelineRun>(`/api/pipeline-runs/${encodeURIComponent(id)}`),

  decidePipelineStage: (
    id: string,
    stage: string,
    decision: "approve" | "reject",
    note?: string,
  ) =>
    request<PipelineRun>(
      `/api/pipeline-runs/${encodeURIComponent(id)}/stages/${encodeURIComponent(stage)}/${decision}`,
      { method: "POST", body: JSON.stringify(note ? { note } : {}) },
    ),

  cancelPipelineRun: (id: string) =>
    request<PipelineRun>(
      `/api/pipeline-runs/${encodeURIComponent(id)}/cancel`,
      { method: "POST" },
    ),

  rerunPipeline: (id: string, password?: string) =>
    request<PipelineRun>(
      `/api/pipeline-runs/${encodeURIComponent(id)}/rerun`,
      {
        method: "POST",
        body: JSON.stringify(password ? { password } : {}),
      },
    ),

  controls: (name: string) => request<ControlsView>(`${app(name)}/controls`),

  controlsBrief: (name: string, from: string, to: string) =>
    request<{ briefing: string; source: string }>(
      `${app(name)}/controls/brief`,
      { method: "POST", body: JSON.stringify({ from, to }) },
    ),

  // ---- security & compliance ----

  security: (name: string) => request<SecurityView>(`${app(name)}/security`),

  evaluateSecurity: (name: string, version: string, ring?: string) =>
    request<SecurityEvaluation>(
      `${app(name)}/security/evaluate?version=${encodeURIComponent(version)}${
        ring ? `&ring=${encodeURIComponent(ring)}` : ""
      }`,
    ),

  createWaiver: (
    name: string,
    w: { finding: string; ring?: string; reason: string; days?: number },
  ) =>
    request<SecurityWaiver>(`${app(name)}/security/waivers`, {
      method: "POST",
      body: JSON.stringify(w),
    }),

  scanSecrets: (name: string, version: string) =>
    request<SecurityScan>(`${app(name)}/security/secret-scan`, {
      method: "POST",
      body: JSON.stringify({ version }),
    }),

  deleteWaiver: (name: string, id: string) =>
    request<void>(`${app(name)}/security/waivers/${encodeURIComponent(id)}`, {
      method: "DELETE",
    }),

  // ---- seven levels of DevOps & observability ----

  devops: (name: string) => request<DevOpsView>(`${app(name)}/devops`),

  devopsFleet: () => request<{ apps: DevOpsView[] }>(`/api/devops`),

  observability: (name: string) =>
    request<ObservabilityView>(`${app(name)}/observability`),

  // ---- AI crew ----

  copilot: (name: string) => request<CopilotView>(`${app(name)}/copilot`),

  setFlightMode: (name: string, mode: FlightMode, password?: string) =>
    request<{ mode: FlightMode; mode_source: string }>(`${app(name)}/flight-mode`, {
      method: "PUT",
      body: JSON.stringify(password ? { mode, password } : { mode }),
    }),

  crewReview: (name: string, ring: string, version: string) =>
    request<CrewReview>(`${app(name)}/copilot/review`, {
      method: "POST",
      body: JSON.stringify({ ring, version }),
    }),

  requestFix: (name: string, blocker: string) =>
    request<BlockerFix>(
      `${app(name)}/blockers/${encodeURIComponent(blocker)}/fix`,
      { method: "POST" },
    ),

  // ---- missions ----

  missions: (name: string) => request<MissionsView>(`${app(name)}/missions`),

  createMission: (name: string, spec: MissionSpec) =>
    request<Mission>(`${app(name)}/missions`, { method: "POST", body: JSON.stringify(spec) }),

  deleteMission: (name: string, id: string) =>
    request<void>(`${app(name)}/missions/${encodeURIComponent(id)}`, { method: "DELETE" }),

  draftMission: (name: string, goal: string) =>
    request<MissionDraft>(`${app(name)}/missions/draft`, {
      method: "POST",
      body: JSON.stringify({ goal }),
    }),

  evaluateMission: (name: string, id: string) =>
    request<Mission>(`${app(name)}/missions/${encodeURIComponent(id)}/evaluate`, { method: "POST" }),

  suggestMission: (name: string, id: string) =>
    request<MissionAdvice>(`${app(name)}/missions/${encodeURIComponent(id)}/suggest`, { method: "POST" }),

  dismissSuggestion: (name: string, id: string, n: number) =>
    request<Mission>(`${app(name)}/missions/${encodeURIComponent(id)}/suggestions/${n}/dismiss`, {
      method: "POST",
    }),
};
