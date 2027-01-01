"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  AlertTriangle,
  ArrowDown,
  ArrowRight,
  ArrowUp,
  Check,
  CheckCircle2,
  CircleDashed,
  Loader2,
  MinusCircle,
  Sparkles,
  XCircle,
} from "lucide-react";
import { gateBlocks } from "@/components/dashboard/grafana-gate";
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
import { Switch } from "@/components/ui/switch";
import { api, ApiError } from "@/lib/api";
import {
  useApps,
  useAppTitle,
  useBatchPromoteMutation,
  useRollout,
  type GroupAppRings,
} from "@/lib/queries";
import type {
  BatchPromoteResponse,
  PromotionOrder,
  Ring,
  RingView,
  RolloutStepStatus,
} from "@/lib/types";
import { cn } from "@/lib/utils";

type Row = {
  app: string;
  source?: RingView;
  target?: RingView;
  /** Why this app cannot be promoted from the chosen ring, if it can't. */
  blocked?: string;
};

function rowFor(r: GroupAppRings, from: string, to: string, deploying: boolean): Row {
  const source = r.rings?.find((v) => v.ring.name === from);
  const target = r.rings?.find((v) => v.ring.name === to);
  let blocked: string | undefined;
  if (r.isPending || !r.rings) blocked = "checking…";
  else if (deploying) blocked = "a deploy is already running";
  else if (!source?.configured) blocked = `no ${from} ring`;
  else if (!target?.configured) blocked = `no ${to} ring`;
  else if (!source.current_version) blocked = `nothing deployed in ${from}`;
  else if (source.current_version === target.current_version)
    blocked = `${to} already runs ${source.current_version}`;
  else if (gateBlocks(target))
    blocked = "Grafana says no-go — promote it on its own page to override";
  return { app: r.app, source, target, blocked };
}

/**
 * Fit a suggested/edited order to the apps actually chosen: drop apps no
 * longer chosen, add newly chosen ones as a final step, drop empty steps.
 */
function fitStages(stages: string[][], chosen: string[]): string[][] {
  const want = new Set(chosen);
  const seen = new Set<string>();
  const out = stages
    .map((st) => st.filter((a) => want.has(a) && !seen.has(a) && (seen.add(a), true)))
    .filter((st) => st.length > 0);
  const extra = chosen.filter((a) => !seen.has(a));
  if (extra.length) out.push(extra);
  return out;
}

/** Move app one step earlier (-1) or later (+1), opening a new step at the ends. */
function moveApp(stages: string[][], app: string, dir: -1 | 1): string[][] {
  const i = stages.findIndex((st) => st.includes(app));
  if (i < 0) return stages;
  const next = stages.map((st) => st.filter((a) => a !== app));
  const j = i + dir;
  if (j < 0) next.unshift([app]);
  else if (j >= next.length) next.push([app]);
  else next[j] = [...next[j], app];
  return next.filter((st) => st.length > 0);
}

/**
 * Promote every app in a group (or the ones ticked) from one ring to the next.
 * The production password is asked for once for the whole batch, and the
 * field is a real login-style password field, so the browser's password
 * manager or iCloud Keychain can save and fill it. Going to production always
 * ends on a final confirmation step listing exactly what will deploy.
 */
export function GroupPromoteDialog({
  groupName,
  results,
  deploying,
  open,
  onOpenChange,
}: {
  groupName: string;
  results: GroupAppRings[];
  deploying: Set<string>;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const title = useAppTitle();
  const { data } = useApps();
  const rings: Ring[] = useMemo(
    () => data?.rings ?? results.find((r) => r.rings)?.rings?.map((v) => v.ring) ?? [],
    [data?.rings, results],
  );
  const prodRing = rings[rings.length - 1]?.name;
  const prodProtected = data ? !!data.prod_protected : true;
  const sources = rings.slice(0, -1);

  const eligibleCount = (from: string, to: string) =>
    results.filter((r) => !rowFor(r, from, to, deploying.has(r.app)).blocked).length;

  // Start on the ring with the most apps ready to move (later ring on a tie).
  const [from, setFrom] = useState<string>(() => {
    let best = sources[0]?.name ?? "";
    let n = -1;
    sources.forEach((s, i) => {
      const c = eligibleCount(s.name, rings[i + 1].name);
      if (c >= n && c > 0) {
        best = s.name;
        n = c;
      }
    });
    return best;
  });
  const fromIdx = rings.findIndex((r) => r.name === from);
  const to = rings[fromIdx + 1];
  const toProd = !!to && to.name === prodRing;
  const needsPassword = toProd && prodProtected;

  const rows = useMemo(
    () => (to ? results.map((r) => rowFor(r, from, to.name, deploying.has(r.app))) : []),
    [results, from, to, deploying],
  );
  const eligible = rows.filter((r) => !r.blocked).map((r) => r.app);
  // Unticked apps stay unticked when switching rings.
  const [excluded, setExcluded] = useState<Set<string>>(new Set());
  const chosen = eligible.filter((a) => !excluded.has(a));
  const chosenRows = rows.filter((r) => chosen.includes(r.app));
  const needsCr = chosenRows.some((r) => r.target?.gates?.change_request);

  // ---- ordering ----
  // The dependency map's order is fetched for the chosen apps; the operator
  // can ask the AI to refine it and nudge apps between steps. The server
  // re-checks whatever is sent against the dependency map.
  const [ordered, setOrdered] = useState(true);
  const chosenKey = chosen.join(",");
  const plan = useQuery({
    queryKey: ["promotion-plan", from, chosenKey],
    queryFn: () => api.promotionPlan(chosen, from),
    enabled: chosen.length > 1,
    staleTime: 30_000,
  });
  const [aiOrder, setAiOrder] = useState<PromotionOrder | null>(null);
  const [aiNote, setAiNote] = useState<string | null>(null);
  const [aiBusy, setAiBusy] = useState(false);
  const [manual, setManual] = useState<string[][] | null>(null);
  // An AI order or manual edit made for a different set of apps is dropped.
  const [orderKey, setOrderKey] = useState("");
  if (orderKey !== `${from}|${chosenKey}`) {
    setOrderKey(`${from}|${chosenKey}`);
    if (aiOrder) setAiOrder(null);
    if (manual) setManual(null);
  }
  const baseOrder = aiOrder ?? plan.data?.order;
  const stages = fitStages(manual ?? baseOrder?.stages ?? [chosen], chosen);
  const reasons = baseOrder?.reasons ?? {};
  const useOrder = ordered && chosen.length > 1;

  const keyRef = useRef("");
  useEffect(() => {
    keyRef.current = `${from}|${chosenKey}`;
  }, [from, chosenKey]);
  const askAi = async () => {
    setAiBusy(true);
    setAiNote(null);
    const key = keyRef.current;
    try {
      const res = await api.promotionPlan(chosen, from, true);
      if (key !== keyRef.current) return; // ticked set changed meanwhile
      if (res.ai_error) setAiNote(res.ai_error);
      setAiOrder(res.order.source === "ai" ? res.order : null);
      setManual(null);
    } catch (err) {
      setAiNote((err as Error).message);
    } finally {
      setAiBusy(false);
    }
  };

  const [password, setPassword] = useState("");
  const passwordRef = useRef<HTMLInputElement>(null);
  const [crCode, setCrCode] = useState("");
  const [step, setStep] = useState<"pick" | "confirm">("pick");
  const [error, setError] = useState<string | null>(null);
  const [outcome, setOutcome] = useState<BatchPromoteResponse | null>(null);
  const batch = useBatchPromoteMutation();

  const toggle = (app: string) =>
    setExcluded((prev) => {
      const next = new Set(prev);
      if (next.has(app)) next.delete(app);
      else next.add(app);
      return next;
    });

  const send = () => {
    // Read the field too: a password manager can fill it without an event.
    const pw = passwordRef.current?.value || password;
    setError(null);
    batch.mutate(
      {
        apps: chosen,
        stages: useOrder ? stages : undefined,
        fromRing: from,
        password: needsPassword ? pw : undefined,
        crCode: crCode.trim() || undefined,
      },
      {
        onSuccess: (res) => {
          setPassword("");
          setOutcome(res);
        },
        onError: (err) => {
          setError(
            err instanceof ApiError && err.status === 409
              ? "Some apps are blocked, so the ordered promotion did not start. Untick them or promote without order."
              : err.message,
          );
          if (err instanceof ApiError && err.status === 403) {
            setStep("pick");
            requestAnimationFrame(() => passwordRef.current?.select());
          }
        },
      },
    );
  };

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    if (batch.isPending) return;
    if (chosen.length === 0) {
      setError("Tick at least one application to promote.");
      return;
    }
    const pw = passwordRef.current?.value || password;
    if (needsPassword && !pw) {
      setError("Enter the production password — it covers every app in this batch.");
      passwordRef.current?.focus();
      return;
    }
    // Never promote in a stale or guessed order: wait for the plan of
    // exactly the apps ticked now (a failed plan falls back to one step).
    if (useOrder && plan.isFetching && !manual && !aiOrder) {
      setError("Working out the order for these apps — try again in a moment.");
      return;
    }
    if (needsCr && !crCode.trim()) {
      setError("Enter the change-request code required for this ring.");
      return;
    }
    // Production always gets a last look before anything deploys — even
    // (especially) when the password was filled in for you.
    if (toProd && step === "pick") {
      setError(null);
      setStep("confirm");
      return;
    }
    send();
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[92vh] overflow-x-hidden overflow-y-auto sm:max-w-2xl [&>*]:min-w-0">
        {outcome ? (
          <Outcome outcome={outcome} title={title} onDone={() => onOpenChange(false)} />
        ) : (
          <form onSubmit={submit} className="contents">
            <DialogHeader>
              <DialogTitle>
                {step === "confirm"
                  ? `Promote ${chosen.length} app${chosen.length === 1 ? "" : "s"} to ${to?.label ?? "Production"}?`
                  : `Promote ${groupName}`}
              </DialogTitle>
              <DialogDescription>
                {step === "confirm"
                  ? "Last check. Each app is health-checked after it deploys and rolled back automatically if it stays unhealthy."
                  : "Move every ticked app to the next ring in one go. Each app still passes its own gates and health checks."}
              </DialogDescription>
            </DialogHeader>

            {/* Step 1 stays mounted (only hidden) during the final
                confirmation, so the browser sees one form submitted with a
                password and offers to save it once the batch succeeds. */}
            <div className={cn("min-w-0 space-y-4", step === "confirm" && "hidden")}>
              <div className="flex flex-wrap gap-1.5" role="radiogroup" aria-label="Promote from">
                {sources.map((s, i) => {
                  const n = eligibleCount(s.name, rings[i + 1].name);
                  const active = s.name === from;
                  return (
                    <button
                      key={s.name}
                      type="button"
                      role="radio"
                      aria-checked={active}
                      onClick={() => {
                        setFrom(s.name);
                        setError(null);
                      }}
                      className={cn(
                        "flex items-center gap-1.5 rounded-md border px-2.5 py-1.5 text-xs font-medium",
                        active
                          ? "border-primary bg-primary/10 text-foreground"
                          : "text-muted-foreground hover:bg-muted/50",
                      )}
                    >
                      {s.name}
                      <ArrowRight aria-hidden className="size-3" />
                      {rings[i + 1].name}
                      <span className="rounded bg-muted px-1 font-mono text-[10px]">{n}</span>
                    </button>
                  );
                })}
              </div>

              <div className="flex items-center justify-between text-xs text-muted-foreground">
                <span>
                  {chosen.length} of {eligible.length} ready
                  {rows.length > eligible.length &&
                    ` · ${rows.length - eligible.length} can't move from ${from}`}
                </span>
                {eligible.length > 0 && (
                  <button
                    type="button"
                    className="underline-offset-2 hover:underline"
                    onClick={() =>
                      setExcluded(chosen.length === eligible.length ? new Set(eligible) : new Set())
                    }
                  >
                    {chosen.length === eligible.length ? "Untick all" : "Tick all"}
                  </button>
                )}
              </div>

              <ul className="max-h-[min(45vh,22rem)] divide-y overflow-y-auto rounded-lg border">
                {rows.map((r) => {
                  const on = !r.blocked && !excluded.has(r.app);
                  return (
                    <li key={r.app}>
                      <label
                        className={cn(
                          "flex items-center gap-3 px-3 py-2 text-sm",
                          r.blocked ? "opacity-55" : "cursor-pointer hover:bg-muted/40",
                        )}
                      >
                        <input
                          type="checkbox"
                          className="size-4 accent-[#22c55e]"
                          checked={on}
                          disabled={!!r.blocked}
                          onChange={() => toggle(r.app)}
                        />
                        <span className="min-w-0 flex-1 truncate font-medium">{title(r.app)}</span>
                        {r.blocked ? (
                          <span className="truncate text-xs text-muted-foreground">{r.blocked}</span>
                        ) : (
                          <span className="flex shrink-0 items-center gap-1 font-mono text-xs">
                            <span className="text-muted-foreground">
                              {r.target?.current_version || "empty"}
                            </span>
                            <ArrowRight aria-hidden className="size-3 text-muted-foreground" />
                            <span>{r.source?.current_version}</span>
                          </span>
                        )}
                      </label>
                    </li>
                  );
                })}
              </ul>

              {chosen.length > 1 && (
                <section className="space-y-2 rounded-lg border p-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <Switch
                      id="batch-ordered"
                      checked={ordered}
                      onCheckedChange={setOrdered}
                    />
                    <Label htmlFor="batch-ordered" className="text-sm">
                      Promote in order
                    </Label>
                    <span className="text-xs text-muted-foreground">
                      each step waits for the one before it to deploy healthily
                    </span>
                    {ordered && plan.data?.ai_available && (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="ml-auto h-7"
                        onClick={askAi}
                        disabled={aiBusy}
                      >
                        {aiBusy ? (
                          <Loader2 aria-hidden className="size-3.5 animate-spin" />
                        ) : (
                          <Sparkles aria-hidden className="size-3.5" />
                        )}
                        {aiOrder ? "Ask AI again" : "Suggest order with AI"}
                      </Button>
                    )}
                  </div>
                  {ordered && (
                    <>
                      {(baseOrder?.summary || aiNote) && (
                        <p className="text-xs text-muted-foreground">
                          {baseOrder?.source === "ai" && (
                            <Sparkles aria-hidden className="mr-1 inline size-3 text-primary" />
                          )}
                          {baseOrder?.summary}
                          {aiNote && <span className="block text-status-warning">{aiNote}</span>}
                        </p>
                      )}
                      <ol className="space-y-2">
                        {stages.map((st, si) => (
                          <li key={si} className="rounded-md bg-muted/40 p-2">
                            <p className="mb-1 font-mono text-[11px] text-muted-foreground">
                              Step {si + 1}
                              {st.length > 1 && " · in parallel"}
                            </p>
                            <ul className="space-y-1">
                              {st.map((a) => (
                                <li key={a} className="flex items-center gap-2 text-sm">
                                  <span className="min-w-0 flex-1 truncate">
                                    <span className="font-medium">{title(a)}</span>
                                    {reasons[a] && (
                                      <span className="ml-2 text-xs text-muted-foreground">
                                        {reasons[a]}
                                      </span>
                                    )}
                                  </span>
                                  <button
                                    type="button"
                                    aria-label={`Move ${title(a)} earlier`}
                                    className="rounded p-0.5 text-muted-foreground hover:bg-muted disabled:opacity-30"
                                    disabled={si === 0 && st.length === 1}
                                    onClick={() => setManual(moveApp(stages, a, -1))}
                                  >
                                    <ArrowUp aria-hidden className="size-3.5" />
                                  </button>
                                  <button
                                    type="button"
                                    aria-label={`Move ${title(a)} later`}
                                    className="rounded p-0.5 text-muted-foreground hover:bg-muted disabled:opacity-30"
                                    disabled={si === stages.length - 1 && st.length === 1}
                                    onClick={() => setManual(moveApp(stages, a, 1))}
                                  >
                                    <ArrowDown aria-hidden className="size-3.5" />
                                  </button>
                                </li>
                              ))}
                            </ul>
                          </li>
                        ))}
                      </ol>
                    </>
                  )}
                </section>
              )}

              {needsCr && (
                <div className="space-y-2">
                  <Label htmlFor="batch-cr">Change-request code</Label>
                  <Input
                    id="batch-cr"
                    value={crCode}
                    onChange={(e) => setCrCode(e.target.value)}
                    placeholder="Used for every app that needs one"
                    autoComplete="off"
                  />
                </div>
              )}

              {needsPassword && (
                <div className="space-y-2">
                  {/* A fixed username makes this a credential the browser's
                      password manager / iCloud Keychain can save and fill. */}
                  <input
                    type="text"
                    name="username"
                    autoComplete="username"
                    value="production"
                    readOnly
                    tabIndex={-1}
                    aria-hidden
                    className="sr-only"
                  />
                  <Label htmlFor="batch-prod-password">Production password</Label>
                  <Input
                    id="batch-prod-password"
                    name="password"
                    ref={passwordRef}
                    type="password"
                    autoComplete="current-password"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    onInput={(e) => setPassword(e.currentTarget.value)}
                    placeholder="Asked once for the whole group"
                  />
                  <p className="text-xs text-muted-foreground">
                    Saved in your password manager? It fills in here, and you
                    only confirm on the next step.
                  </p>
                </div>
              )}
            </div>

            {step === "confirm" && (
              <div className="min-w-0 space-y-3">
                <p className="flex items-start gap-2 rounded-md bg-status-critical/10 p-2.5 text-sm text-status-critical">
                  <AlertTriangle aria-hidden className="mt-0.5 size-4 shrink-0" />
                  This deploys {chosen.length} app{chosen.length === 1 ? "" : "s"} to
                  Production.
                </p>
                {useOrder && stages.length > 1 && (
                  <p className="text-sm text-muted-foreground">
                    {`In ${stages.length} steps. If any app fails, it is rolled back and the steps after it don't run.`}
                  </p>
                )}
                <ol className="max-h-[min(45vh,22rem)] divide-y overflow-y-auto rounded-lg border">
                  {(useOrder ? stages : [chosen]).map((st, si) => (
                    <li key={si} className="px-3 py-2">
                      {useOrder && stages.length > 1 && (
                        <p className="font-mono text-[11px] text-muted-foreground">Step {si + 1}</p>
                      )}
                      {st.map((a) => (
                        <div key={a} className="flex items-center gap-3 py-0.5 text-sm">
                          <span className="min-w-0 flex-1 truncate font-medium">{title(a)}</span>
                          <span className="font-mono text-xs">
                            {rows.find((r) => r.app === a)?.source?.current_version}
                          </span>
                        </div>
                      ))}
                    </li>
                  ))}
                </ol>
              </div>
            )}

            {error && (
              <p role="alert" className="text-sm text-status-critical">
                {error}
              </p>
            )}

            <DialogFooter>
              {step === "confirm" ? (
                <Button type="button" variant="outline" onClick={() => setStep("pick")}>
                  Back
                </Button>
              ) : (
                <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
                  Cancel
                </Button>
              )}
              <Button
                type="submit"
                variant={step === "confirm" ? "destructive" : "default"}
                disabled={batch.isPending}
                autoFocus={step === "confirm"}
              >
                {batch.isPending && <Loader2 aria-hidden className="size-4 animate-spin" />}
                {step === "confirm"
                  ? `Promote ${chosen.length} to Production`
                  : toProd
                    ? "Review"
                    : `Promote ${chosen.length} to ${to?.name ?? "next ring"}`}
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

const STEP_ICON: Record<RolloutStepStatus, React.ReactNode> = {
  waiting: <CircleDashed aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />,
  running: <Loader2 aria-hidden className="mt-0.5 size-4 shrink-0 animate-spin text-[#3b82f6]" />,
  success: <CheckCircle2 aria-hidden className="mt-0.5 size-4 shrink-0 text-status-good" />,
  failed: <XCircle aria-hidden className="mt-0.5 size-4 shrink-0 text-status-critical" />,
  skipped: <MinusCircle aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />,
};

/** Live progress of an ordered promotion, step by step. */
function RolloutOutcome({
  outcome,
  title,
  onDone,
}: {
  outcome: BatchPromoteResponse;
  title: (app: string) => string;
  onDone: () => void;
}) {
  const { data } = useRollout(outcome.rollout_id);
  const ro = data ?? outcome.rollout!;
  const headline =
    ro.status === "running"
      ? `Promoting to ${ro.to_ring} in ${ro.stages.length} steps…`
      : ro.status === "success"
        ? `All ${ro.stages.length} steps are on ${ro.to_ring}`
        : `Stopped: a step did not succeed`;
  return (
    <>
      <DialogHeader>
        <DialogTitle>{headline}</DialogTitle>
        <DialogDescription>
          {ro.status === "failed"
            ? "The failed app was rolled back; the steps after it were not started."
            : ro.status === "success"
              ? `Every app deployed and passed its health checks on ${ro.to_ring}.`
              : "You can close this — the promotion keeps going on the server."}
        </DialogDescription>
      </DialogHeader>
      <ol className="max-h-[min(55vh,26rem)] space-y-2 overflow-y-auto" aria-live="polite">
        {ro.stages.map((st, si) => (
          <li key={si} className="rounded-lg border p-2">
            <p className="mb-1 flex items-center gap-2 font-mono text-[11px] text-muted-foreground">
              Step {si + 1} · {st.status}
            </p>
            {st.apps.map((a) => (
              <div key={a.app} className="flex items-start gap-3 px-1 py-1 text-sm">
                {STEP_ICON[a.status]}
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-medium">{title(a.app)}</span>
                  {a.error && <span className="block text-xs text-muted-foreground">{a.error}</span>}
                </span>
              </div>
            ))}
          </li>
        ))}
      </ol>
      <DialogFooter>
        <Button type="button" onClick={onDone}>
          <Check aria-hidden className="size-4" /> {ro.status === "running" ? "Close" : "Done"}
        </Button>
      </DialogFooter>
    </>
  );
}

function Outcome({
  outcome,
  title,
  onDone,
}: {
  outcome: BatchPromoteResponse;
  title: (app: string) => string;
  onDone: () => void;
}) {
  if (outcome.rollout_id) return <RolloutOutcome outcome={outcome} title={title} onDone={onDone} />;
  const failed = outcome.results.filter((r) => !r.job_id);
  return (
    <>
      <DialogHeader>
        <DialogTitle>
          {outcome.started} of {outcome.results.length} promoting to {outcome.to_ring}
        </DialogTitle>
        <DialogDescription>
          Progress shows on each app and in the activity feed.
          {failed.length > 0 && " The apps below didn't start; fix the reason and promote them again."}
        </DialogDescription>
      </DialogHeader>
      <ul className="max-h-[min(50vh,24rem)] divide-y overflow-y-auto rounded-lg border">
        {outcome.results.map((r) => (
          <li key={r.app} className="flex items-start gap-3 px-3 py-2 text-sm">
            {r.job_id ? (
              <CheckCircle2 aria-hidden className="mt-0.5 size-4 shrink-0 text-status-good" />
            ) : (
              <XCircle aria-hidden className="mt-0.5 size-4 shrink-0 text-status-critical" />
            )}
            <span className="min-w-0 flex-1">
              <span className="block truncate font-medium">{title(r.app)}</span>
              {r.error && <span className="block text-xs text-muted-foreground">{r.error}</span>}
            </span>
          </li>
        ))}
      </ul>
      <DialogFooter>
        <Button type="button" onClick={onDone}>
          <Check aria-hidden className="size-4" /> Done
        </Button>
      </DialogFooter>
    </>
  );
}
