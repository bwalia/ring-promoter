# Ring Promoter

A small, production-grade control plane that promotes versions of **multiple
applications** through an ordered set of deployment **rings**:

```
int (Integration) → test (Test) → acc (Acceptance) → prod (Production)
```

It runs as a long-lived service on [k3s](https://k3s.io/), exposes a JSON REST
API and an embedded single-page web UI, and tracks current/previous versions and
full history **per (application, ring)**.

---

## Contents

- [How it works](#how-it-works)
- [Project layout](#project-layout)
- [Run locally](#run-locally)
- [REST API](#rest-api)
- [Add an application (config only)](#add-an-application-config-only)
- [Deploy a VM/CI app (e.g. wslproxy)](#deploy-a-vmci-app-eg-wslproxy)
- [Add a ring (single-place change)](#add-a-ring-single-place-change)
- [Deploy on k3s](#deploy-on-k3s)
- [How an app's CI calls the API](#how-an-apps-ci-calls-the-api)
- [Connect a QA agent](#connect-a-qa-agent)
- [Pipelines (multi-app releases)](#pipelines-multi-app-releases)
- [Seven levels of DevOps, observability and the AI crew](#seven-levels-of-devops-observability-and-the-ai-crew)
- [Missions (standing goals)](#missions-standing-goals)
- [Postgres schema](#postgres-schema)
- [Configuration reference](#configuration-reference)
- [Testing](#testing)

---

## How it works

The rings are **shared and ordered** (defined once in `internal/ring`). Each
managed application declares, per ring, *where* it lives and *how* to reach it —
namespace, Deployment, container, image repository, and a health URL. This lives
in **configuration**, not code.

### Promotion rules

- **One ring at a time; never skip.** `promote {from_ring}` always targets the
  *next* ring in the pipeline.
- **The source ring must be healthy** before a promotion proceeds (a live health
  check is performed).
- After deploying the source version to the target ring, the service runs a
  **health check with a configurable number of retries**.
- **Version-verified health checks (optional, per ring).** A plain URL check
  can be fooled: the deploy "succeeds" but the old version is still answering
  "200 OK". If a ring sets `health_version_field` (a JSON field in the health
  response, e.g. `version` — dotted paths like `build.version` work too) or
  `health_version_header` (a response header, e.g. `X-App-Version`), every
  post-deploy check also requires the endpoint to **report the exact version
  that was just deployed** — otherwise the check fails and the usual
  auto-rollback kicks in. The same source verifies the *source* ring really
  runs the version about to be promoted. The app must expose the deployed
  version string (image tag / branch) on its health endpoint.
  On a **ref-pinned ring** (`ref: release`) the expected version isn't knowable
  up front — the pipeline decides what the ref ships — so there the field is
  used the other way round: after a healthy deploy the ring **records the
  version the endpoint reports** (e.g. `v1.0.36`) instead of the ref name.
- If the target is still unhealthy after all retries, it is **automatically
  rolled back** to its previous version.
- Every **seed / promote / rollback / restart** is written to history, success or failure.
- **Restart in place.** `POST /api/apps/{app}/rings/{ring}/restart` restarts a
  ring's running instances on the version they already run (kubectl:
  `rollout restart` + `rollout status`; k8sjob: the app's `restart_args` Job)
  and health-checks them — e.g. so pods
  pick up a rotated Secret, which re-seeding the same version cannot do (an
  unchanged image tag is a no-op). It never changes the ring's versions, is not
  a promotion (so maintenance-window / sign-off / change-request / Grafana gates
  do not apply), holds the same per-app lock as a deploy, and needs the
  production password for the prod ring. An optional `deployments` list
  (DNS-1123 names, at most 20) narrows it; for kubectl the names must be the
  ring's configured Deployment. GitHub-workflow apps, and k8sjob apps without
  `restart_args`, cannot restart in place and answer `409`.
- **Auto-promote (optional, per ring).** A ring can be flagged so that a
  version landing there healthy is promoted onward automatically — the chain
  runs inside the same operation and lock, hop by hop, and stops at the first
  ring whose flag is off (or on any failure, with the usual auto-rollback).
  The flag is stored per (app, ring) and toggled from the UI's ring cards or
  via the API. Typical use: enable it on `test` so `int → test` carries on to
  `acc`, but leave `acc` off so nothing reaches `prod` without a human.

### Test this version (links + AI test plan)

Once a version lands healthy, every ring card offers an **Open** button and
quick links, and the ring's details sheet has a **Test this version** section,
so an operator can go straight to what was just deployed. Links come from:

- **Config** — an app's or ring's `links` (web UI, TestFlight, API docs,
  dashboards, ...). URLs may use `{app}`, `{ring}`, `{target_env}` and
  `{version}` (path-escaped), so one entry serves every ring:

  ```yaml
  - name: shop
    links:
      - { label: "Web UI", url: "https://{ring}.shop.example.com/" }
      - { label: "iOS beta", url: "https://testflight.apple.com/join/AbCd1234", kind: ios }
    rings:
      int:
        health_url: https://int.shop.example.com/healthz
        links:
          - { label: "Release notes", url: "https://github.com/acme/shop/releases/tag/{version}", kind: release }
  ```

  `kind` picks the icon and group: `web` (default), `ios`, `android`, `api`,
  `docs`, `dashboard`, `release`, `artifact`, `ci` or `other`.
- **The health host** — when config names no web link, the ring's
  `health_url` host becomes "Open …", so every ring has one with no config.
- **The deploy itself** — captured at deploy time: the GitHub workflow run,
  its artifacts, the GitHub release whose tag is the version (with assets such
  as an `.ipa`/`.apk`), and URLs printed in the deploy logs (streamed Job logs,
  or the run's log archive for GitHub). Registry, package-mirror and GitHub
  plumbing URLs are skipped, and signed or credential-bearing URLs are never
  stored. The kit is kept per **(app, ring, version)** (newest 10 per ring), so
  a rollback brings back the links of the version it restores.

With AI configured (`claude` or `ollama`), **Suggest what to test** sends the kit and a
log excerpt to the model and stores a short summary, a checklist and the links
worth opening. The model can only pick from the candidate links — any URL it
proposes that the deploy did not produce is dropped — and the log excerpt is
treated as data, not instructions.

### Clean, swappable interfaces

| Concern      | Interface            | Production impls                                    | Local/dev impl        |
|--------------|----------------------|------------------------------------------------------|-----------------------|
| Deploy       | `deployer.Deployer`  | `KubectlDeployer`, `GitHubActionsDeployer`, `k8sjob` | `LogDeployer` (no-op) |
| Execution    | `executor.Executor`  | GitHub Actions (`executor/github`), Kubernetes Jobs (`executor/k8sjob`) | scripted fakes |
| Health check | `health.Checker`     | `HTTPChecker`                                        | `AlwaysHealthy`       |
| Persistence  | `store.Store`        | `Postgres`                                           | `Memory`              |
| AI model     | `llm.Provider`       | Claude API (`llm/claude`), Ollama behind the JWT gateway (`llm/ollama`) | fake provider in tests |

The `KubectlDeployer` shells out to `kubectl` (`set image` + `rollout status`),
authenticating in-cluster via the pod's ServiceAccount. It keeps the binary and
dependency tree small while getting battle-tested rollout semantics.

The `GitHubActionsDeployer` targets applications that run on **VMs** (not
Kubernetes) but already have a CI/CD pipeline — it triggers that pipeline via
the GitHub Actions **workflow-dispatch** API and waits for the run to conclude,
returning an error unless it succeeds (so the same health-check + auto-rollback
logic applies). See [Deploy a VM/CI app](#deploy-a-vmci-app-e.g-wslproxy).

The **`k8sjob` deployer** runs each seed/promote/rollback as a **Kubernetes
Job** in the `ring-exec` namespace: a configurable runner image receives the
runner contract as environment variables (`RP_APP`, `RP_RING`, `RP_VERSION`,
`RP_TARGET_ENV`, `RP_EXECUTION_ID`), its stdout streams live into the job's
step log, and its exit code decides success — so the same health-check +
auto-rollback logic applies. Both it and the GitHub deployer sit on the
shared execution abstraction (`internal/executor`): a backend implements
`Start/Status/Logs/Cancel/Cleanup` once and the promotion engine needs no
changes. Design: `docs/kubernetes-executor-design.md`.
An app may also set `k8sjob.restart_args` (optionally `restart_command`,
default `command`) to support **restart in place**: the restart runs as the
same Job with those args, plus `RP_ACTION=restart` and `RP_RESTART_DEPLOYMENTS`
(space-separated names from the request; empty = the script's default set),
with `RP_VERSION` = the ring's current version.

The deployer is selected **per application** (via an optional `deployer:` field
in the app's config), so a single control plane can promote Kubernetes apps and
VM/CI apps side by side. Apps without the field use the global `deployer`.

**AI layer (`internal/llm`).** Failure diagnosis and test plans never talk to
a model directly. `internal/diagnose` owns the prompts and sends them through
`llm.Provider` (`Name()` + `Complete(ctx, Request)`); `main` picks the
concrete provider from config:

- **`llm/claude`** (used when `RP_CLAUDE_API_KEY` is set) calls the Claude
  Messages API through the official Anthropic Go SDK. It defaults to
  `claude-opus-5-5` and opts into server-side refusal fallbacks, so a request
  a safety classifier declines is answered by a fallback model rather than
  failing. Temperature isn't sent (current Claude models reject it), and a
  JSON Schema in `Request.Format` becomes a structured-output format.
- **`llm/ollama`** (used otherwise, when the `ollama.*` config is complete)
  calls Ollama's `/api/chat` and mints a fresh HS256 JWT for the `x-api-key`
  header on every request.

Adding another backend means implementing `llm.Provider` in a new subpackage
and choosing it in `main`; the prompts and API handlers don't change.

- **Failures degrade safely.** If the model can't be reached, is rate-limited
  (429) or answers with a 5xx (including Claude's 529 "overloaded"), the
  provider returns an error wrapping `llm.ErrUnavailable`. Any other 4xx (bad
  token, unknown model) is a plain error, because only a config change will fix
  it. Callers use `errors.Is(err, llm.ErrUnavailable)` to tell "no model right
  now" apart from "the model said something unusable".
- **Structured answers are decoded, not trusted.** `Request.Format` (e.g.
  `"json"`) is only a hint. The real check is the decode: `llm.DecodeStrict`
  rejects unknown fields; `llm.Decode` ignores them, for callers that validate
  the result themselves (AI test plans, via `promoter.ParseTestPlan`). Both
  accept a Markdown code fence around the JSON, and both reject non-JSON output
  or text after the JSON value.

**Concurrency & reliability.**
- Operations on the same application are serialized by a lock obtained from the
  `Store`. The Postgres store uses a **session advisory lock**, so serialization
  holds **across replicas** — an accidental scale-up cannot run two concurrent
  promotions on the same app. (The in-memory store's lock is process-local, which
  is fine because it is single-process by nature.)
- A seed/promote/rollback runs under a context **detached from the HTTP request**
  and bounded by `operation_timeout`. A client disconnect or load-balancer idle
  timeout can therefore never abort an in-flight deploy or, critically, its
  automatic rollback.
- The stored state is updated as soon as a deploy lands, so it never lags the
  cluster even if a subsequent health check and rollback both fail.

`replicas: 1` is still the recommended default (simplest reasoning), but the
advisory lock means correctness no longer silently depends on it when using
Postgres.

---

## Project layout

```
cmd/ringpromoter/        main: config load, wiring, HTTP server, graceful shutdown
internal/
  ring/                  ordered ring pipeline (the ONE place to add a ring)
  config/                YAML + env config loading and validation
  store/                 Store interface, Memory + Postgres impls, schema.sql
  deployer/              Deployer interface, KubectlDeployer, LogDeployer
  health/                Checker interface, HTTPChecker, AlwaysHealthy
  promoter/              promotion rules (seed/promote/rollback) + unit tests
  llm/                   Provider interface for AI models, Decode/DecodeStrict
    claude/              Claude provider (Anthropic Go SDK, Messages API)
    ollama/              Ollama provider (JWT-signed requests to /api/chat)
  diagnose/              AI prompts: failure diagnosis and test plans
  api/                   REST handlers, bearer-token auth, request logging
  web/                   embedded UI assets (built from web/, see below)
web/                     Next.js + TypeScript frontend (source of the UI)
deploy/k8s/              Namespace, RBAC, ConfigMap, Secret, Deployment, Service
kubernetes/ingress/      public Ingress (wslproxy) for ring-promoter.diytaxreturn.co.uk
Dockerfile               small multi-stage image (distroless + kubectl)
config.yaml              local-development config (2 sample apps)
```

---

## Run locally

No cluster or database needed — the defaults use the no-op deployer, an
always-healthy checker and the in-memory store.

```bash
go run ./cmd/ringpromoter --config config.yaml
# -> http://localhost:8080  (UI + API), token: local-dev-token
```

Open the UI at <http://localhost:8080>, paste the token (`local-dev-token`) into
the token box, pick an app, and use the Seed / Promote / Rollback buttons.

### The web UI

The UI is a Next.js (App Router) + TypeScript single-page app living in
[`web/`](web/). A **static export** of it is committed under
`internal/web/static` and embedded into the Go binary, so production stays a
single binary and the API is same-origin — nothing about the deployment
changes.

- **Just running the server?** Nothing to do — the embedded build is committed.
- **Working on the UI?** Run it with hot reload against the Go server:

  ```bash
  go run ./cmd/ringpromoter --config config.yaml   # terminal 1 (API on :8080)
  cd web && npm install && npm run dev             # terminal 2 (UI on :3000)
  ```

- **Done changing the UI?** Regenerate the embedded copy and commit it:

  ```bash
  cd web && npm run build:embed
  ```

#### Login with OpsAPI

With `opsapi_login` configured, the console and the iOS/macOS app sign people in
with their OpsAPI account instead of asking for the shared API token:

```yaml
opsapi_login:
  url: https://opsapi.example.com
  public_url: https://rp.example.com   # OpsAPI must trust this origin
  allowed_namespaces: [platform-team]  # and/or allowed_emails, allowed_roles
```

- **Who may sign in** is an allowlist; matching any one entry is enough. With no
  entries the login stays off, because anyone can register an OpsAPI account.
- **The audit ledger** records the OpsAPI email, so `X-Actor` is ignored.
- **The API token still works** for CI and other API clients, and behind "Use an
  API token instead" in the console, so an OpsAPI outage locks nobody out.
- **Revoking access:** removing an entry signs out everyone it admitted at the next
  restart. Removing someone inside OpsAPI applies at their next sign-in.

The flow is described in `internal/opsauth`.

**Several clusters in one browser.** The cluster menu at the top left lists
every Ring Promoter saved in this browser. **Add a cluster…** takes its URL
and API token (checked before saving); pick one to switch, and the console
reloads against it with no sign-in. **Manage clusters…** shows whether each is
reachable and lets you rename, re-token or remove it. Tokens stay in this
browser's local storage. The other servers must run a build with CORS
support, which is on by default (see `RP_CORS_ORIGINS`). An HTTPS console
can only reach HTTPS servers.

See [`web/README.md`](web/README.md) for the frontend architecture.

Drive it from the CLI:

```bash
TOKEN=local-dev-token
BASE=http://localhost:8080

curl -s -H "Authorization: Bearer $TOKEN" $BASE/api/apps | jq

# seed int, then promote it up the pipeline
curl -s -H "Authorization: Bearer $TOKEN" -X POST \
  -d '{"ring":"int","version":"1.4.2"}' $BASE/api/apps/web-frontend/seed | jq
curl -s -H "Authorization: Bearer $TOKEN" -X POST \
  -d '{"from_ring":"int"}' $BASE/api/apps/web-frontend/promote | jq

curl -s -H "Authorization: Bearer $TOKEN" $BASE/api/apps/web-frontend/rings   | jq
curl -s -H "Authorization: Bearer $TOKEN" $BASE/api/apps/web-frontend/history | jq
```

To exercise the real backends locally, set `deployer: kubectl`, `health: http`
and `database.driver: postgres` (with a DSN) in the config or via env vars.

---

## REST API

All `/api` routes require `Authorization: Bearer <token>`. `/healthz` and the UI
are unauthenticated.

| Method & path                    | Body                  | Description                               |
|----------------------------------|-----------------------|-------------------------------------------|
| `GET  /healthz`                  | –                     | Service liveness (no auth).               |
| `GET  /api/apps`                 | –                     | List apps and the ring pipeline.          |
| `GET  /api/apps/{app}/rings`     | –                     | Per-ring state + live version & health.   |
| `GET  /api/apps/{app}/history`   | –                     | History, newest first.                    |
| `GET  /api/apps/{app}/versions`  | –                     | Versions in the app's source repo (github deployer: branches + tags; `supported:false` otherwise). |
| `GET  /api/apps/{app}/jobs/{id}` | –                     | Live job status (steps, logs, result).    |
| `POST /api/apps/{app}/seed`      | `{"ring","version","cr_code?"}`  | Set an initial version for a ring.        |
| `POST /api/apps/{app}/promote`   | `{"from_ring","cr_code?"}`       | Promote to the next ring.                 |
| `POST /api/apps/{app}/rollback`  | `{"ring"}`            | Roll a ring back to its previous version. |
| `POST /api/apps/{app}/rings/{ring}/restart` | `{"reason?","password?","deployments?"}` | Restart a ring on its current version (see above). `400` for invalid `deployments`; `409` if the ring has no version or the deployer cannot restart. |
| `PUT  /api/apps/{app}/rings/{ring}/auto-promote` | `{"enabled"}` | Toggle auto-promote for a ring (see below). `409` if the ring declares `auto_promote` in config. |
| `GET  /api/apps/{app}/rings/{ring}/test-kit` | – | Where to test the ring's current version: links (config, health host, deploy outputs), the stored AI plan and its status. `409` if nothing is deployed. |
| `POST /api/apps/{app}/rings/{ring}/test-kit/plan` | – | Ask the AI what to test (`?refresh=1` regenerates). `202` while it runs (poll the test kit), `200` with a stored plan, `501` without AI. |
| `GET  /api/apps/{app}/maintenance-windows` | –           | Maintenance view: recurring + ad-hoc windows, guarded rings, open status. |
| `POST /api/apps/{app}/maintenance-windows` | `{"ring?","starts_at","ends_at","reason?","created_by?"}` | Open an ad-hoc maintenance window (RFC3339 times; empty ring = all guarded rings). |
| `DELETE /api/apps/{app}/maintenance-windows/{id}` | –    | Close (delete) an ad-hoc window. |
| `GET  /api/apps/{app}/signoffs`  | –                     | List QA/release Go-No-Go sign-offs. |
| `POST /api/apps/{app}/signoffs`  | `{"ring","version","decision","engineer","qa_status?","note?"}` | Record a Go-No-Go sign-off for an exact version. |
| `GET  /api/qa`                   | –                     | QA agent status + latest reports (`{enabled:false}` when not configured). Optional `?app=`. |
| `POST /api/qa/reports`           | `{"app","ring?","workflow_verdict","env_healthy?","summary?","detail?","checked_at?"}` | External QA agent pushes workflow go/no-go + env health. `409` when `qa_agent` is absent. |
| `GET  /api/groups`               | –                     | List application groups (server-side, shared by all users). |
| `POST /api/groups`               | `{"name","apps"}`     | Create a group (members must be configured apps). |
| `PUT  /api/groups/{id}`          | `{"name","apps"}`     | Rename a group / replace its members.     |
| `DELETE /api/groups/{id}`        | –                     | Delete a group.                           |

**Sync vs async.** `seed`/`promote`/`rollback`/`restart` run **synchronously** by default and
return the final `Result` (200 success / 422 ran-but-failed) — ideal for CI
(`curl --fail`). Add `?async=1` to run in the background: the call returns **202**
with `{"job_id": "..."}` immediately, and you poll `GET /api/apps/{app}/jobs/{id}`
for live step-by-step progress (per-step status + logs and the final result). The
web UI uses the async path to render its live deployment view.

**Status codes.** `seed`/`promote`/`rollback`/`restart` return **200** when the operation
succeeded (deployed and healthy), **422** when it ran but failed (e.g. health
check failed and the target was rolled back — details in the JSON body), and
**4xx** for precondition errors: `404` (unknown app/ring), `400` (empty version
/ promoting past the last ring / invalid restart `deployments` / seeding a version that does not exist in the
app's source repository), `409` (nothing to promote/roll back/restart, or restart unsupported by the deployer), `401`
(bad token). This lets CI treat a non-2xx response as "promotion failed".

**Production password.** When `RP_PROD_PASSWORD` is set, any request that
deploys to the **last ring** must carry it in the JSON body as `"password"`:
promoting into production, seeding production directly, and enabling
auto-promote into production (`403` otherwise). Rollbacks are deliberately
exempt so incident response is never blocked. The UI prompts for the password
in the matching dialogs.

> Consent for auto-promote is checked when the switch is ENABLED. If you turn
> on `RP_PROD_PASSWORD` on a system where auto-promote into production was
> already enabled, review those switches — they remain in effect until turned
> off.

**Auto-promote in config (`auto_promote`).** By default a ring's auto-promote
switch is runtime state: off until someone turns it on through the API or UI,
and invisible in git. A ring may instead **declare** it, which makes config the
owner:

```yaml
rings:
  int:  { namespace: int,  ... }                     # unset: operator-controlled
  test: { namespace: test, ..., auto_promote: true }  # config-owned: on
  acc:  { namespace: acc,  ..., auto_promote: false } # config-owned: off
```

Absent, `true` and `false` are three different things. **Absent** keeps the
historical behaviour exactly — the API toggle works and config never interferes
— so configs written before this field are unaffected. Either explicit value
makes the ring config-owned:

* the value is applied at start-up, and re-applied on every restart, so a ring
  switched on out-of-band is switched back (logged as
  `auto-promote reconciled from config`);
* `PUT /api/apps/{app}/rings/{ring}/auto-promote` returns **409** for that ring,
  and the UI shows its switch disabled with "managed by config".

Config may **not** set `auto_promote: true` on the ring before production — that
is refused at start-up. Enabling the hands-free path into production requires
`RP_PROD_PASSWORD` at the API, and a config-declared value never passes through
that check; allowing it would make config a way around the password. Declare
`false` freely (it only ever makes things safer), and turn production
auto-promote on through the API if you really want it.

*Migrating an existing ring:* set the field to the value the ring already has,
deploy, and confirm the restart logs no reconcile line — a logged change means
config and reality disagreed, which is exactly what you want to find out before
it matters.

**Promotion gates (`promotion_policy`).** An app can require extra checks before
a version enters a sensitive ring (default target rings: `acc` + `prod`). Each
gate is independent, opt-in per app, and enforced **before any deploy**, so a
failed gate leaves all state untouched. Configure them under an app's
`promotion_policy` (see [Configuration reference](#configuration-reference) and
the commented example in `config.yaml`):

- **Maintenance windows** — a promotion into a guarded ring is allowed only while
  a window is open. Windows are a **union** of two sources: permanent recurring
  windows defined in config (`maintenance_window.recurring`, e.g. *Sat 02:00–04:00
  Europe/London*) **and** ad-hoc windows an operator opens at runtime
  (`POST .../maintenance-windows`). Closed → `409`.
- **QA / release Go-No-Go** — a release engineer records a GO sign-off for the
  **exact version** (`POST .../signoffs`, alongside the QA result). A missing or
  NO-GO sign-off blocks the promotion (`409`). Sign-offs are version-specific: a
  GO for `v1` does not authorize `v2`.
- **Change-request code** — the promotion must carry a valid CR `cr_code`
  (`400` if missing/invalid). Provider `test` accepts only the demo code; provider
  `jira` validates the code against a JIRA issue (and optional approved statuses /
  project keys), with the token from `RP_JIRA_TOKEN`. **The demo code `test` is
  always accepted** — for demos — whatever the provider.
- **Grafana go/no-go** — the target ring's release dashboard has to agree. Each
  `checks` entry runs one dashboard query through Grafana's `/api/ds/query`
  (token from `RP_GRAFANA_TOKEN`) and turns the number it returns into a
  verdict: `>= go_min` is **GO**, `<= no_go_max` is **NO-GO**, anything between
  is **CHECK**. The checks roll up worst-first — **one red check blocks the
  promotion** (`409`), and the error names it. Because the queries are the
  panels' own, the gate and the dashboard cannot disagree.

  This is the gate for **slow** signals — nightly E2E suites rather than
  anything that could run inside a promotion. (Promotion time itself stays fast:
  the ring health check, plus whatever smoke tests the app's deploy runs.) Two
  rules keep a slow signal honest:
  - **`max_age`** — a "latest run" query happily returns a result from days ago,
    so a suite that silently stopped running would show its last GO forever.
    Past `max_age` a check reads **NO DATA** instead. Needs the query to select
    the run's timestamp (`created_at AS "time"`).
  - **Nothing unreadable ever blocks.** An unreachable Grafana, a stale run or a
    partial answer is advisory — an observability outage must not become a
    release outage — but the UI shows it, so it is never mistaken for a GO.

  Verdicts are cached for 60s so the polled rings endpoint does not hammer
  Grafana. Omit `url` to run the gate in **demo mode** (verdicts from
  `demo_verdict` / `demo_verdicts`, no HTTP call), the way `deployer: log` lets
  deploys run offline.

**Overriding a no-go.** The Grafana gate is the only overridable one — it is a
metric-based opinion, and a release engineer looking at the same dashboard may
legitimately disagree. `seed`/`promote` accept `override_grafana: true` with a
non-empty `override_reason` (`400` without one); the reason goes into the job log
and the service log, so the decision stays attributable. The override applies to
**that gate only** — a closed window, a missing sign-off or a bad CR code still
block. In the UI the card's Promote is disabled on a no-go and the override lives
in the ring's details sheet, one deliberate click away.

The `GET .../rings` response carries a per-ring `gates` object (which gates guard
the ring, the CR provider, whether a window is open now, and the live Grafana
verdict in `grafana_status`) so the UI prompts appropriately; the Seed/Promote
dialogs let a release engineer open a window, record a sign-off, enter a CR code
and state an override reason inline. Auto-promote into a change-request-gated
ring fails closed (there is no interactive CR code), so such rings are always
promoted into explicitly — and auto-promote into a Grafana-gated ring stops at a
no-go, since an override needs a human reason.

**Version validation.** For apps using the `github` deployer, `seed` verifies
the requested version (branch, tag or commit SHA) actually resolves in the
app's repository before dispatching anything — a typo'd ref is rejected with
`400` instead of triggering a doomed workflow run. The web UI's Seed dialog
uses `GET .../versions` to offer only real branches and tags.

Every mutating call returns a `Result` object:

```json
{
  "app": "web-frontend",
  "action": "promote",
  "ring": "test",
  "from_ring": "int",
  "version": "1.4.2",
  "success": true,
  "rolled_back": false,
  "message": "promoted 1.4.2 from int to test and healthy",
  "state": { "current_version": "1.4.2", "previous_version": "", "healthy": true }
}
```

---

## Add an application (config only)

No code change, no rebuild. Add an entry under `apps:` — locally in `config.yaml`,
in production in the `ring-promoter-config` ConfigMap:

```yaml
apps:
  - name: billing-worker
    location: { lat: 51.5074, lng: -0.1278, city: London, region: GB }
    rings:
      int:
        namespace: int
        deployment: billing-worker      # k8s Deployment to update
        container: worker               # container whose image tag is set
        image: registry.example.com/billing-worker
        health_url: http://billing-worker.int.svc.cluster.local/health
      test:
        namespace: test
        deployment: billing-worker
        container: worker
        image: registry.example.com/billing-worker
        health_url: http://billing-worker.test.svc.cluster.local/health
      # ...acc, prod
```

Apply and roll the pod:

```bash
kubectl apply -f deploy/k8s/configmap.yaml
kubectl rollout restart deploy/ring-promoter -n ring-system
```

An app does not need to define every ring — only the ones it lives in.

---

## Deploy a VM/CI app (e.g. wslproxy)

Some applications don't run on Kubernetes — they run on **VMs** and are deployed
by their own CI/CD. `wslproxy` is one: an OpenResty/Lua app rolled out to VM
hosts (pipeline `int → test → prod`) by GitHub Actions that builds the requested
ref and reloads OpenResty on each host.

Such an app opts into the **`github` deployer** with a per-app `deployer:` field
and a `github:` block. No code change — it is pure configuration:

```yaml
apps:
  - name: wslproxy
    deployer: github                      # override the global deployer
    github:
      owner: bwalia
      repo: wslproxy
      workflow: deploy-single-environment.yml   # per-env deploy, no cascade
      ref: main                           # branch hosting the workflow (default)
      deploy_mode: full                   # value sent as the DEPLOY_MODE input
      token_env: RP_GITHUB_TOKEN          # env holding the API token (Secret)
      poll_interval: 20s                  # how often the run is polled
      run_lookup_timeout: 90s             # wait for the dispatched run to appear
      # Dispatch input names default to ENV / DEPLOY_BRANCH / DEPLOY_MODE;
      # override with env_input / version_input / mode_input for other workflows.
    rings:                                # target_env is sent as the ENV input
      int:  { target_env: int,  health_url: "https://int-our.wslproxy.com/healthz" }
      test: { target_env: test, health_url: "https://test.wslproxy.com/healthz" }
      acc:  { target_env: acc,  health_url: "https://prod-our-v1.wslproxy.com/healthz" }  # pop0
      prod: { target_env: prod, health_url: "https://lon1.pop0.uk/healthz" }              # lon1 (pop1 retired)
```

How it maps onto Ring Promoter:

- **A "version"** is a git **branch, tag or commit SHA** — passed as the
  workflow's `DEPLOY_BRANCH` input (handed to `actions/checkout`). You `seed` it
  into `int` and `promote` the exact same value onward.
- **Each ring's `target_env`** becomes the workflow's `ENV` input, so `int/1/2`
  deploy to `int/test/prod` respectively. `prod` is left undefined for this app.
  (Rings are consecutive so "never skip a ring" holds.)
- **The workflow deploys exactly one environment** (`ENV=prod` fans out to all
  three prod hosts). This independence matters: a plain `int` deploy must not
  cascade to prod, and a prod auto-rollback must not revert `int`/`test`. See the
  note below on why a dedicated single-environment workflow is required.
- **Deploy** = dispatch the workflow, then poll the resulting run. A non-`success`
  conclusion is an error, so a failed run (or a failed post-deploy health check)
  triggers the usual **auto-rollback** — which re-dispatches the workflow for the
  previous version, against that ring's environment only.
- **Health** uses the standard `HTTPChecker` against each ring's `health_url`
  (OpenResty serves `/health` via `api/ping.lua`, returning `200 {"status":"healthy"}`).

> **Use a single-environment workflow, not the full delivery pipeline.**
> wslproxy's `deploy-wslproxy-delivery-pipeline.yml` is a cumulative promotion
> cascade: `deploy-int` runs on every dispatch and each later stage `needs:` the
> previous, gated by `TARGET_HOST` (its `TARGET_ENV` input is cosmetic). Pointing
> the deployer at it would make a single-ring deploy run the whole chain to
> production. The companion `deploy-single-environment.yml`
> ([wslproxy PR #1121](https://github.com/bwalia/wslproxy/pull/1121)) deploys one
> `ENV` in isolation, reusing the same per-host settings — that is what this
> config targets.

**Token.** The `github` deployer authenticates with the token in the env var
named by `token_env` (default `RP_GITHUB_TOKEN`), injected from the Secret. It
needs `actions:write` (dispatch) and `contents:read` on the repo — a fine-grained
PAT or a GitHub App token. It is never stored in the ConfigMap.

**Driving a workflow with a different input schema (e.g. spectoncr).** Not every
workflow takes `ENV`/`DEPLOY_BRANCH`/`DEPLOY_MODE`. GitHub rejects a dispatch that
carries an input the workflow does not declare (HTTP 422), so map names to the
target schema and **omit** the inputs it lacks with the `-` sentinel. spectoncr's
`deploy-spectoncr.yml` is a per-env Helm deploy with only a `TARGET_ENV` input
(plus optional `HELM_ACTION`/`FORCE`) — no version or mode:

```yaml
  - name: spectoncr
    deployer: github
    github:
      owner: bwalia
      repo: diy-tax-return-uk
      workflow: deploy-spectoncr.yml
      ref: main
      token_env: RP_GITHUB_TOKEN
      env_input: TARGET_ENV       # ring target_env -> TARGET_ENV
      version_input: "-"          # "-" omits: this workflow has no version input
      mode_input: "-"             # "-" omits: this workflow has no mode input
      extra_inputs: { FORCE: "true" }   # static inputs sent verbatim on every dispatch
    rings:                        # a healthy registry answers /v2/ with 401, not 2xx
      int:  { target_env: int,  health_url: "https://int-spectoncr.diytaxreturn.co.uk/v2/",  health_expect_status: 401 }
      test: { target_env: test, health_url: "https://test-spectoncr.diytaxreturn.co.uk/v2/", health_expect_status: 401 }
      acc:  { target_env: acc,  health_url: "https://acc-spectoncr.diytaxreturn.co.uk/v2/",  health_expect_status: 401 }
      prod: { target_env: prod, health_url: "https://spectoncr.diytaxreturn.co.uk/v2/",      health_expect_status: 401 }
```

Two knobs make this work:

- **`-` sentinel** on `env_input` / `version_input` / `mode_input` drops that
  input from the dispatch entirely. (Leaving a name **blank** does *not* omit — a
  blank name falls back to its default `ENV`/`DEPLOY_BRANCH`/`DEPLOY_MODE` and is
  still sent; only `-` omits.) Here the version
  is omitted because spectoncr has no version to promote — a promote just
  (re)deploys the current chart to the next ring — and `FORCE: "true"` is sent via
  `extra_inputs` so each deploy re-applies the chart past the workflow's
  "already healthy → skip" preflight.
- **`health_expect_status`** on a ring makes the `HTTPChecker` treat that exact
  status as healthy instead of "any 2xx". spectoncr's registry edge enforces
  basic-auth, so a healthy `/v2/` returns **401** — the same signal the deploy
  workflow itself asserts post-deploy. Anything else (`000`/`404`/`502`) is
  unhealthy and triggers the usual rollback.

**Drive it** exactly like any other app — the mechanism is transparent to the API:

```bash
RP=https://ring-promoter.example.com; APP=wslproxy; TOKEN=$RING_PROMOTER_TOKEN
# Seed a ref into int, then promote int -> test -> prod.
curl --fail -sS -X POST "$RP/api/apps/$APP/seed" \
  -H "Authorization: Bearer $TOKEN" -d '{"ring":"int","version":"release-1.0.10"}'
curl --fail -sS -X POST "$RP/api/apps/$APP/promote" \
  -H "Authorization: Bearer $TOKEN" -d '{"from_ring":"int"}'   # -> test
curl --fail -sS -X POST "$RP/api/apps/$APP/promote" \
  -H "Authorization: Bearer $TOKEN" -d '{"from_ring":"test"}'   # -> prod (all hosts)
```

> One-instance caveat: matching the dispatched run relies on it being the newest
> `workflow_dispatch` run for that workflow created after Ring Promoter fired it.
> Ring Promoter serializes operations per app, so it never races itself; a human
> manually dispatching the *same* workflow at the *same instant* is the only way
> to confuse the match. The matched run's URL is logged so it can be verified.

---

## Add a ring (single-place change)

The ring pipeline is the single source of truth in
[`internal/ring/ring.go`](internal/ring/ring.go). Add one line, in order:

```go
var ordered = []Ring{
    {Name: "int", Label: "Integration"},
    {Name: "test", Label: "Test"},
    {Name: "acc", Label: "Acceptance"},
    {Name: "canary", Label: "Canary"},   // <-- new ring
    {Name: "prod", Label: "Production"},
}
```

Everything derived from this — promotion order, API responses and the UI —
updates automatically. Then, operationally: create the ring's namespace and a
matching `RoleBinding` (see `deploy/k8s/`), and add the ring to each app's config
where it applies.

---

## Deploy on k3s

1. **Build and push the image** (multi-arch friendly):

   ```bash
   docker build -t registry.example.com/ring-promoter:1.0.0 .
   docker push registry.example.com/ring-promoter:1.0.0
   ```

2. **Provide a Postgres** reachable from the cluster and put its DSN in the
   Secret (`deploy/k8s/secret.yaml`). Set a strong `RP_API_TOKEN` there too.

3. **Edit the manifests**: set the real image in `deployment.yaml`, and your app
   registry in `configmap.yaml`.

4. **Apply**, in order:

   ```bash
   kubectl apply -f deploy/k8s/namespace.yaml
   kubectl apply -f deploy/k8s/rbac.yaml
   kubectl apply -f deploy/k8s/secret.yaml
   kubectl apply -f deploy/k8s/configmap.yaml
   kubectl apply -f deploy/k8s/deployment.yaml
   kubectl apply -f deploy/k8s/service.yaml
   kubectl apply -f kubernetes/ingress/ring-promoter.yaml   # public host via the wslproxy ingress
   ```

5. **Reach it**: via the Ingress host (`http://ring-promoter.diytaxreturn.co.uk`)
   or a port-forward:

   ```bash
   kubectl -n ring-system port-forward svc/ring-promoter 8080:80
   ```

The `KubectlDeployer` uses the `ring-promoter` ServiceAccount; the RBAC grants it
`patch`/`update` on Deployments (and read on ReplicaSets/Pods for rollout status)
in each ring namespace. It runs as a single non-root replica with a read-only
root filesystem. State/history live in Postgres, so restarts are safe.

---

## How an app's CI calls the API

After an application's CI builds and pushes a new image tag, it seeds int and
lets the platform (or a human, via the UI) promote it onward. Example
(GitHub Actions style):

```bash
RP=https://ring-promoter.example.com
APP=web-frontend
TOKEN=${RING_PROMOTER_TOKEN}   # from CI secrets
VERSION=$GITHUB_SHA            # the image tag you just pushed

# Seed the new version into Dev. --fail makes CI fail on a non-2xx response.
curl --fail -sS -X POST "$RP/api/apps/$APP/seed" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d "{\"ring\":\"int\",\"version\":\"$VERSION\"}"

# (Optional) auto-promote to Integration once Dev is healthy.
curl --fail -sS -X POST "$RP/api/apps/$APP/promote" \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"from_ring":"int"}'
```

Because a failed promotion returns a non-2xx status (with the target
auto-rolled-back), `curl --fail` surfaces it as a failed CI step. Higher rings
(Acceptance → Production) are typically promoted deliberately from the UI or a
separate approved job using the same `promote` call.

---

## Connect a QA agent

An external QA agent (built in another repository) can report into Ring Promoter
the same way app CI seeds versions: **push status in**, authenticate with
`RP_API_TOKEN`. Register it in config (absent = off, V1 unchanged):

```yaml
qa_agent:
  name: qa-bot                    # identity shown in the UI + audit ledger
  url: https://qa-agent.example.com   # optional deep-link
  apps: []                        # empty = every app on this instance
```

The agent POSTs the two signals operators care about — workflow go/no-go and
environment up/down:

```bash
curl --fail -sS -X POST "$RP/api/qa/reports" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "app": "web-frontend",
    "ring": "int",
    "workflow_verdict": "no_go",
    "env_healthy": true,
    "summary": "E2E Register & Login red"
  }'
```

`workflow_verdict` is `go` | `check` | `no_go` | `unknown`. Omit `ring` for an
app-level summary. The UI shows a minimal strip (fleet + per-app) when the
agent is registered; until the first report arrives it reads “waiting for
reports”. This does **not** replace the per-version `qa_signoff` promotion gate
— it is a live status feed. Wiring reports into a blocking gate can come later.

## Pipelines (multi-app releases)

A pipeline ships several apps into one ring as a DAG of stages — the
CircleCI-workflow / GitHub-Actions-jobs model, across services. A stage is one
of:

- **deploy** (default) — deploys its `apps` in parallel. Into `int` that is a
  seed (each app's version comes from the run request, else the app's pinned
  int `ref`); into any later ring it is a promotion from the ring before. Every
  app deploy is an ordinary job, so it keeps its own steps, GitHub Actions
  jobs and gate verdicts in the UI.
- **gate** — a QA **Go / No-Go**: reads the [QA agent](#connect-a-qa-agent)'s
  latest verdict for each app on the run's ring. `go` passes, `no_go` fails at
  once, `check`/`unknown` waits (up to `timeout`, default 10m). With no `apps`
  it checks every app its direct `needs` deployed.
- **approval** — a hold until someone approves or rejects it (default timeout
  24h).

A stage starts once everything in its `needs` succeeded; when a need fails,
its dependents are skipped. Example — database, QA gate, frontend, a manual
hold, then the iOS app (an app whose `github` deployer dispatches
`ios-release.yml`, i.e. the fastlane TestFlight lanes):

```yaml
pipelines:
  - name: diytaxreturn-release
    display_name: DIY Tax Return release
    description: Schema first, then the web app, then the iOS app.
    stages:
      - name: database
        display_name: Deploy database
        apps: [diytaxreturn-db]
      - name: qa-db
        display_name: QA Go / No-Go
        type: gate
        needs: [database]
        timeout: 15m
      - name: frontend
        display_name: Deploy frontend
        apps: [diytaxreturn-opsapi, diytaxreturn-web]
        needs: [qa-db]
      - name: release-approval
        display_name: Release manager approval
        type: approval
        needs: [frontend]
      - name: ios
        display_name: iOS TestFlight (fastlane)
        apps: [diytaxreturn-ios]
        needs: [release-approval]
```

API (Bearer token, like every `/api` route):

| Method | Path | |
|---|---|---|
| `GET` | `/api/pipelines` | configured pipelines with their stages and `last_run` |
| `POST` | `/api/pipelines/{name}/runs` | start a run: `{"ring":"int","versions":{"app":"v1"},"change_request_code":"…","triggered_by":"…"}` (`password` too for prod) → 202 |
| `GET` | `/api/pipelines/{name}/runs` | the newest 50 runs |
| `GET` | `/api/pipeline-runs/{id}` | one run: stages, their items (app, status, `job_id`, version, QA verdict) |
| `POST` | `/api/pipeline-runs/{id}/stages/{stage}/approve` · `/reject` | decide a waiting approval: `{"by":"…","note":"…"}` |
| `POST` | `/api/pipeline-runs/{id}/cancel` | stop scheduling; queued and waiting stages are cancelled, deploys already running finish |
| `POST` | `/api/pipeline-runs/{id}/rerun` | rerun from failed: stages that succeeded are `reused`, the rest run again |

Runs are kept in memory (the newest 100), like jobs; starts, approvals,
rejections and cancels are recorded in the audit ledger (category `pipeline`).

In the console, pipelines get their own sidebar section (searchable by
pipeline or by any service they deploy). A run renders as a live graph:
stages as boxes with their services, QA gates as Go / No-Go diamonds,
approvals with Approve / Reject buttons. Solid edges carry a version forward
(data plane) and dashed edges carry a decision (control plane); edges into
live stages animate. Selecting a service opens its own deploy flow — policy
gates, the GitHub Actions jobs of its workflow run with their steps, health,
and the QA gate. The same flow view is the default tab of every app's live
job card.

## Security & compliance checkpoints

Ring Promoter can hold every release behind AppSec evidence: your CI runs the
scanners (SAST, SCA, secrets, container, IaC, DAST, licence) and posts their
reports for the **exact version** it built; a **security policy** says which
scans must exist and how many un-waived findings each severity may have.

```yaml
security_policy:                  # default for every app (optional)
  rings: [acc, prod]              # rings the promotion gate guards (default acc, prod)
  require: [sast, sca, secrets]   # scans that must have reported for the version
  max: { critical: 0, high: 0 }   # un-waived findings allowed; omitted severities are unlimited
  max_age: 168h                   # a required scan older than this fails (optional)

apps:
  - name: diytaxreturn-web
    promotion_policy:
      security:                   # overrides security_policy for this app
        rings: [test, acc, prod]
        require: [sast, sca, secrets, container]
        max: { critical: 0, high: 0, medium: 25 }
```

Enforcement happens in two places, from the same evaluation:

- **Promotion gate** — the fifth policy gate (after maintenance window,
  sign-off, change request and Grafana). A seed or promotion into a guarded
  ring is refused with `409` when a required scan is missing or the findings
  breach the policy. It cannot be overridden: a finding is accepted only by a
  **waiver** — one finding id, a reason, an author and an expiry (default 30
  days, at most 90), optionally limited to one ring. Every scan, waiver and
  verdict lands in the audit ledger (category `security`, and `gate`).
- **Pipeline gate** — `type: gate` with `gate: security`. Placed before a
  deploy stage it checks the version about to be deployed (the run's version,
  the ring's pinned ref for `int`, else the previous ring's current version);
  a missing scan waits (up to `timeout`), a breach is an immediate NO-GO. Apps
  without a policy use the built-in default above.

```yaml
      - name: appsec
        display_name: AppSec Go / No-Go
        type: gate
        gate: security
        apps: [diytaxreturn-opsapi, diytaxreturn-web]
        timeout: 30m
      - name: frontend
        apps: [diytaxreturn-opsapi, diytaxreturn-web]
        needs: [appsec]
```

Reports are SARIF 2.1.0 (Trivy, Grype, Semgrep, CodeQL, Gitleaks, Checkov…),
a findings list, or bare counts. SARIF severity comes from
`security-severity` (≥9 critical, ≥7 high, ≥4 medium, else low), falling back
to the level (`error` high, `warning` medium, `note` low); every secrets
finding is critical. A GitHub Actions job:

```yaml
  appsec:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: aquasecurity/trivy-action@0.28.0
        with: { scan-type: fs, format: sarif, output: trivy.sarif }
      - run: pipx run semgrep scan --config auto --sarif -o semgrep.sarif || true
      - uses: gitleaks/gitleaks-action@v2
        env: { GITLEAKS_ENABLE_UPLOAD_ARTIFACT: false }
        continue-on-error: true   # writes results.sarif
      - name: Report to Ring Promoter
        env:
          RP_URL: ${{ vars.RP_URL }}
          RP_TOKEN: ${{ secrets.RP_API_TOKEN }}
        run: |
          post() {  # kind file
            jq -n --slurpfile s "$2" --arg v "${{ github.sha }}" --arg k "$1" \
              --arg url "${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}" \
              '{app:"diytaxreturn-web", version:$v, kind:$k, url:$url, sarif:$s[0]}' |
            curl -fsS -X POST "$RP_URL/api/security/scans" \
              -H "Authorization: Bearer $RP_TOKEN" -H "Content-Type: application/json" \
              -H "X-Actor: github-actions" --data-binary @-
          }
          post sca trivy.sarif
          post sast semgrep.sarif
          post secrets results.sarif
```

| Method | Path | |
|---|---|---|
| `POST` | `/api/security/scans` | record a scan: `{"app","version","kind","scanner","url","summary","sarif"}` or `findings: [{id,severity,title,location,package,installed,fixed}]` or `critical/high/medium/low` counts (10 MB max; rescanning the same version + kind + scanner replaces it) → 201 |
| `GET` | `/api/apps/{app}/security` | effective policy, per-ring posture (current version's verdict and checks), newest 100 scans, waivers |
| `GET` | `/api/apps/{app}/security/evaluate?version=v&ring=r` | evaluate one version: `verdict` go / no_go / pending, per-kind `checks`, un-waived `counts` |
| `POST` | `/api/apps/{app}/security/waivers` | `{"finding":"CVE-…","ring":"prod","reason":"…","days":14}` (or `expires_at`) → 201 |
| `DELETE` | `/api/apps/{app}/security/waivers/{id}` | revoke a waiver → 204 |

---

### Built-in secrets scanner (or GitHub's, or GitLab's)

Ring Promoter can fill the `secrets` slot itself. The operator picks the scanner per app (or once, top level):

```yaml
secret_scanning:              # top level: every app with a source_repo
  scanner: builtin            # builtin | github | gitlab
apps:
  - name: hello-java
    source_repo: https://github.com/bwalia/workflow-examples
    secret_scanning:
      scanner: builtin
      paths: ["hello-java/**"]     # an app in a monorepo
      allow_paths: ["docs/**"]     # skipped (defaults: node_modules, vendor, testdata, fixtures…)
      # token_env: RP_GITHUB_TOKEN # default; RP_GITLAB_TOKEN for GitLab
      # on_seed: true              # scan each new version when it is seeded (default)
```

| scanner | what it does | token needs |
|---|---|---|
| `builtin` | downloads the repo archive at the version's tag (`sha-abc1234` → that commit) from GitHub or GitLab and scans every file | read contents (none for public repos) |
| `github` | imports the repo's **open GitHub secret-scanning alerts** (history-wide; `validity: inactive` drops to medium) | *Secret scanning alerts: read* |
| `gitlab` | imports **GitLab Secret Detection**'s `gl-secret-detection-report.json` from the newest pipeline for the ref (job `secret_detection`, or `gitlab_job`) | `read_api` |

Detection runs provider rules first (GitHub, GitLab, AWS, Anthropic, OpenAI, Stripe, Slack, Google, private keys, JWTs, credentials in URLs), then a Shannon-entropy check on generic `key/secret/token/password = "…"` assignments. Templating (`${VAR}`, `{{ … }}`, `$(cmd)`), placeholders (`changeme`, `<your-key>`, `example.com` URLs) and binary files are ignored; a line carrying `ringpromoter:allow` (or `gitleaks:allow`) is marked test data.

**The secret is never stored.** A finding keeps the rule, `file:line`, a masked preview (at most the first and last four characters) and a salted fingerprint (`RP_SECRETSCAN_SALT`, else derived from the API token). Its id is `secret/<rule>/<fingerprint>`, so the same key deduplicates across files and versions and **a waiver follows that one secret**. Live provider keys and private keys are **critical**, webhooks/JWTs/URL credentials **high**, generic high-entropy matches **medium**, so `max: {critical: 0}` blocks a leaked cloud key while a team decides about the rest. Nothing is ever sent to a provider to test whether a key is live.

Run it from the panel (**Scan secrets** on the security card), from the API (`POST /api/apps/{app}/security/secret-scan {"version":"v1.2.3"}`), or locally and in pre-commit hooks: `ringpromoter -scan-secrets .` (exit 1 on findings). A refused secrets checkpoint feeds the learned blockers like any other, so the AI fixer proposes the permanent fix: rotate the key, move it to Vault or a Secret, add the hook.

## Seven levels of DevOps, observability and the AI crew

Every app page opens with a **conveyor**: the newest version (the parcel) rides
the belt through the seven levels — **Save → Test → Pack → Build → Run →
Watch → Budget** — passing a **checkpoint** arch at each level (security scans,
the error budget). It waits in front of the first enforced checkpoint that
fails (**HOLD**) or the first level not yet built. Click a numbered station for
its evidence, checkpoints and next step. Below it, an airport-style split-flap
monitor shows **Departures** (running jobs are BOARDING; history is DEPARTED,
CANCELLED, RETURNED) and **On stand** (what each ring runs, live health,
checkpoint verdict).

| # | Level | Inferred from | Checkpoint |
|---|-------|---------------|------------|
| 1 | Git | `source_repo` or the github deployer, recorded history | secrets scan |
| 2 | CI/CD | health-gated rings, pipelines, QA agent, auto-promote | SAST |
| 3 | Docker | ring `image` / k8sjob image, container scan | image, SCA, license scans |
| 4 | Terraform | `iac:` block | IaC scan |
| 5 | Kubernetes | kubectl/k8sjob deployer, replica gate, restart | DAST |
| 6 | Metrics | built-in prober, Grafana / metric gates | — |
| 7 | Error budgets | `slo:` block | the budget itself |

```yaml
observability:            # built-in prober (on by default)
  probe_interval: 30s     # every configured ring's health_url
  retention: 2880         # samples kept per ring, in memory

ai:
  default_flight_mode: pilot        # pilot | copilot | autopilot
  learn_from_history: true
  providers:                        # optional; else claude/ollama above = "default"
    - { name: claude, kind: claude, model: claude-opus-5-5, api_key_env: RP_CLAUDE_API_KEY }
    - { name: groq, kind: openai, url: https://api.groq.com/openai/v1, model: llama-3.3-70b-versatile, api_key_env: RP_GROQ_API_KEY }  # share: redacted (default for openai)
    - { name: local, kind: openai, url: http://ollama.internal:11434/v1, model: "qwen3-coder:30b", share: full }  # self-hosted: full briefs
  agents:                           # optional; else a built-in crew of four
    - { name: appsec-sentinel, role: AppSec reviewer, provider: claude, levels: [git, docker, terraform] }
    - { name: sre-watch, role: SRE, provider: groq, levels: [kubernetes, metrics, error-budget] }
    - { name: code-fixer, role: AI code fixer, provider: claude, fixer: true }

apps:
  - name: checkout
    source_repo: https://github.com/example/checkout
    iac: { tool: terraform, repo: https://github.com/example/infra, path: envs/checkout, state_backend: s3 }
    slo: { target: 99.9, window: 720h, enforce: true }   # ~43m budget a month
    flight_mode: copilot
    rollout_timeout: 5m   # kubectl rollout wait (default 2m); < operation_timeout
```

**Rollout timeout.** The kubectl deployer waits `rollout_timeout` for the new
pods to become available, 2m by default. Raise it for an app that starts slowly
or rolls several replicas one at a time (a JVM service behind a startup probe,
say); otherwise a rollout that is merely slow is recorded as a failed deploy.

**Error budget checkpoint.** With `slo.enforce: true`, a version may not enter a
ring the SLO covers (default: the last ring) while its budget is exhausted
(`409`). Rollbacks are never blocked. Samples are kept in memory, so after a
restart the budget reports how much of its window it has observed.

**Flight modes.** *Pilot*: humans decide, the crew advises on request.
*CoPilot*: the crew reviews every hop (seeds included); a no-go blocks unless
the request carries `override_ai: true` with an `override_reason` (audited).
*AutoPilot*: a crew no-go blocks with no override, and a healthy landing
continues to the next ring while the crew says go — never into the last ring,
which stays behind the password-gated auto-promote switch. Engaging autopilot
via `PUT /api/apps/{app}/flight-mode` needs the production password; a runtime
switch lasts until restart. An unreachable model gives `unknown`, which never
blocks.

**How the AI checkpoint behaves.** Reviews run inside the background job (the
UI's async path), never inside the HTTP request — models can take longer than a
client waits. The request-time pre-check only reuses a fresh cached review, so
"Ask the crew" in the Seed / Promote dialog shows the verdict (and, in CoPilot,
the override with its reason) before anyone commits. On early rings (int, test)
a model may hard-block only for leaked secrets: any other no-go is downgraded to
"check" in code, so a cautious model cannot stall the rings that exist to try
changes. Guarded rings (acc, prod) keep every no-go.

**What the providers see.** Each review sends a brief: the levels' evidence,
scan summaries, probe stats, recent history messages and learned blockers.
Anything that looks like a credential (tokens, keys, JWTs, `password=…`,
`user:pass@` in URLs) is scrubbed for every provider. With `share: redacted` —
the default for `openai`-kind (third-party) providers — URLs, hostnames, IP
addresses and emails are masked too. Claude and Ollama default to `full`.

**Learning and fixing.** Failed runs (from persisted history) and checkpoint
refusals (in memory) are grouped into recurring blockers, which are fed into
every agent prompt — in-context learning; no model is retrained. "Fix
permanently" asks the fixer agent for root cause, a patch, prevention and a new
checkpoint; it proposes and never pushes. Delivery speed is tracked as DORA
metrics (deploys/week, lead time, change failure rate, time to restore).

| Method | Path | |
|---|---|---|
| GET | `/api/devops` | seven levels for every app |
| GET | `/api/apps/{app}/devops` | one app's levels, evidence, checkpoints |
| GET | `/api/apps/{app}/observability` | uptime, latency vs baseline, budgets |
| GET | `/api/apps/{app}/copilot` | flight mode, crew, blockers, DORA, reviews |
| PUT | `/api/apps/{app}/flight-mode` | `{mode, password?}` |
| POST | `/api/apps/{app}/copilot/review` | `{ring, version}` — ask the crew now |
| POST | `/api/apps/{app}/blockers/{id}/fix` | start the AI fixer (`202`) |

New metrics: `ringpromoter_ring_up`, `ringpromoter_ring_probe_latency_seconds`,
`ringpromoter_ring_probes_total`, `ringpromoter_slo_error_budget_remaining_ratio`.

## Missions (standing goals)

A mission is a goal the AI crew keeps working toward: a metric, a ring and a
target. Ring Promoter measures every mission on an interval, marks it **met**,
**at risk** or **missed**, keeps a trend, and works out how each release into
the ring moved it. When a mission that was met slips to missed, the crew is
asked for suggestions on its own. You can also ask by hand at any time. Each
suggestion cites its evidence and offers two or three options, each with
trade-offs and an impact, scope and risk rating. Nothing is changed for you:
people choose.

Every app gets three built-in missions where they can be measured:

- **Harden security:** no critical vulnerabilities in the version running in
  the last ring.
- **Keep it fast:** p95 of at most `slo.latency_ms`, or 800 ms when that is
  not set.
- **Accessible to everyone:** no critical or serious WCAG problems on the
  ring's page.

The accessibility check reads the page's served HTML against the WCAG 2.2
rules that need no browser:

- alt text
- form labels
- link and button names
- page language and title
- zoom not disabled
- heading order
- frame titles
- duplicate ARIA ids

Content drawn only in the browser is not seen, so treat it as a floor, not a
full audit.

```yaml
missions:                 # global settings (all optional)
  defaults: true          # built-in security / speed / accessibility missions
  interval: 5m            # how often every mission is measured
  auto_suggest: true      # ask the crew when a met mission is missed (at most every 6h)

apps:
  - name: checkout
    missions:
      - { name: Fast checkout, metric: latency_p95_ms, ring: prod, target: 300 }
      - { name: Ship weekly, metric: deploys_per_week, target: 3 }
      - { id: accessibility, name: A11y, metric: a11y_issues, target: 0, url: "https://shop.example.com/checkout" }
```

A config mission whose `id` matches a built-in one replaces it. Missions can
also be created from the console. Type the goal in plain words ("checkout
should feel instant") and the crew drafts the metric, ring and target for you
to adjust. Console missions are stored in the database.

| Metric | Better | Measured from |
|---|---|---|
| `latency_p95_ms` | lower | prober, last hour |
| `uptime_pct` | higher | prober, last 24h |
| `error_budget_pct` | higher | the `slo` budget left |
| `security_critical` / `security_high` | lower | scans of the version in the ring, after waivers |
| `a11y_issues` | lower | critical + serious WCAG problems on the page |
| `deploys_per_week`, `lead_time_hours`, `change_failure_pct`, `mttr_minutes` | DORA | 30 days of history |

| Method | Path | |
|---|---|---|
| GET | `/api/missions` | every app's missions, compact |
| GET | `/api/apps/{app}/missions` | missions, trend, release impact, advice, metric catalogue |
| POST | `/api/apps/{app}/missions` | create a console mission (`201`) |
| POST | `/api/apps/{app}/missions/draft` | `{goal}` → a proposed mission (not saved) |
| DELETE | `/api/apps/{app}/missions/{id}` | console missions only (`409` for config) |
| POST | `/api/apps/{app}/missions/{id}/evaluate` | measure now |
| POST | `/api/apps/{app}/missions/{id}/suggest` | ask the crew (`202`; poll the mission) |
| POST | `/api/apps/{app}/missions/{id}/suggestions/{n}/dismiss` | hide a suggestion |

New metrics: `ringpromoter_mission_value` and `ringpromoter_mission_met` (1 met,
0.5 at risk, 0 missed).

## Go-around (retry failed deploys)

When a seed or a promotion fails to deploy, or deploys but never becomes
healthy, Ring Promoter can **go around**: wait, choose a remedy, and try that
step again, up to a limit per app. A failed promotion is still rolled back
first, so between attempts the ring runs its previous version.

Only deploy, health and timeout failures go around. A closed gate, a security
block, an AI no-go or a version that does not exist never does, because
another try cannot change the outcome.

```yaml
go_around:            # global default (off unless max_attempts > 0)
  max_attempts: 2     # extra tries after the first failure (0-10)
  backoff: 30s        # wait before the first go-around; doubles each time
  max_backoff: 5m     # cap on any single wait
  ai: true            # the AI crew picks the remedy (needs an AI crew)
  auto_fix: true      # the fixer agent drafts a permanent fix if every try fails

apps:
  - name: billing
    go_around:
      max_attempts: 4 # this app tries harder
```

Before each go-around, a remedy is picked from a fixed menu:

| Remedy | When | What happens |
|---|---|---|
| `retry` | No known cause | Wait the normal backoff and try again. |
| `wait` | Looks transient: a rate limit, timeout or busy registry | Wait longer (up to `max_backoff`), then try again. |
| `patient` | The deploy probably landed but was slow to start | Try again with twice the health-check patience. |
| `stop` | A missing image, refused credentials, or a gate | Stop going around. |

Known issues are matched first: built-in rules, then the app's **learned
blockers** (and any fix the fixer agent already wrote for them). With an AI
crew and `ai: true`, the crew picks the remedy within those rules. It cannot
turn a hard stop into another try, and it can never act outside the menu. The
application lock is released while a go-around waits, so a person can still
roll back. Every go-around is written to the audit log
(`go_around.<remedy>`), every attempt is in History, and each one shows as its
own step in the job's progress.

## Postgres schema

Applied automatically on start-up (idempotent). Source of truth:
[`internal/store/schema.sql`](internal/store/schema.sql).

```sql
CREATE TABLE IF NOT EXISTS ring_state (
    app              TEXT        NOT NULL,
    ring             TEXT        NOT NULL,
    current_version  TEXT        NOT NULL DEFAULT '',
    previous_version TEXT        NOT NULL DEFAULT '',
    healthy          BOOLEAN     NOT NULL DEFAULT FALSE,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (app, ring)
);

CREATE TABLE IF NOT EXISTS history (
    id           BIGSERIAL   PRIMARY KEY,
    app          TEXT        NOT NULL,
    ring         TEXT        NOT NULL,
    action       TEXT        NOT NULL,   -- seed | promote | rollback
    from_version TEXT        NOT NULL DEFAULT '',
    to_version   TEXT        NOT NULL DEFAULT '',
    result       TEXT        NOT NULL,   -- success | failure
    message      TEXT        NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_history_app_created ON history (app, created_at DESC, id DESC);

-- Promotion-policy gates (see promotion_policy).
CREATE TABLE IF NOT EXISTS maintenance_window (
    id         TEXT        PRIMARY KEY,
    app        TEXT        NOT NULL,
    ring       TEXT        NOT NULL DEFAULT '',   -- '' = all guarded rings
    starts_at  TIMESTAMPTZ NOT NULL,
    ends_at    TIMESTAMPTZ NOT NULL,
    reason     TEXT        NOT NULL DEFAULT '',
    created_by TEXT        NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS signoff (
    app        TEXT        NOT NULL,
    ring       TEXT        NOT NULL,
    version    TEXT        NOT NULL,
    decision   TEXT        NOT NULL,             -- go | no_go
    engineer   TEXT        NOT NULL DEFAULT '',
    qa_status  TEXT        NOT NULL DEFAULT '',
    note       TEXT        NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (app, ring, version)
);
```

---

## Configuration reference

Config comes from a YAML file; any value can be overridden by an environment
variable (env wins). Secrets should always come from the environment / a Secret.

| Env var           | Config key          | Default        | Notes                                  |
|-------------------|---------------------|----------------|----------------------------------------|
| `RP_LISTEN_ADDR`  | `listen_addr`       | `:8080`        | HTTP bind address.                     |
| `RP_API_TOKEN`    | `api_token`         | – (required)   | Bearer token for `/api`.               |
| `RP_PROD_PASSWORD`| `production_password`| – (optional)  | Extra password required to deploy to the last ring (promote into prod, seed prod, enable auto-promote into prod). Rollbacks are exempt. Empty = disabled. Set it on any instance that deploys real production apps; see [docs/deploy-k3s1.md](docs/deploy-k3s1.md) for adding it to an existing Secret. |
| `RP_OPSAPI_URL`   | `opsapi_login.url`  | – (optional)   | OpsAPI base URL; turns on [Login with OpsAPI](#login-with-opsapi) together with `RP_PUBLIC_URL` and an allowlist. |
| `RP_PUBLIC_URL`   | `opsapi_login.public_url` | –        | This server's origin as browsers see it, e.g. `https://rp.example.com`. |
| `RP_OPSAPI_ALLOWED_EMAILS` | `opsapi_login.allowed_emails` | – | Comma-separated OpsAPI emails that may sign in. |
| `RP_OPSAPI_ALLOWED_NAMESPACES` | `opsapi_login.allowed_namespaces` | – | OpsAPI namespace slugs whose active members may sign in. |
| `RP_OPSAPI_ALLOWED_ROLES` | `opsapi_login.allowed_roles` | – | OpsAPI global roles that may sign in, e.g. `administrative`. |
| `RP_SESSION_SECRET` | `opsapi_login.session_secret` | random | Signs sessions. Unset, every restart signs people out. |
| `RP_SESSION_TTL`  | `opsapi_login.session_ttl` | `12h`   | How long a sign-in lasts. |
| `RP_DEPLOYER`     | `deployer`          | `log`          | Global default: `kubectl`, `log` or `github`. Overridable per app via `deployer:`. |
| `RP_GITHUB_TOKEN` | – (per-app `token_env`) | –          | API token for apps using the `github` deployer (needs `actions:write` + `contents:read`). From a Secret. |
| `RP_JIRA_TOKEN`   | – (per-app `change_request.jira.token_env`) | – | API token for the `jira` change-request provider (JIRA Cloud email + token basic auth). From a Secret. |
| `RP_HEALTH`       | `health`            | `always`       | `http` or `always`.                    |
| `RP_DB_DRIVER`    | `database.driver`   | `memory`       | `postgres` or `memory`.                |
| `RP_DB_DSN`       | `database.dsn`      | –              | Required for `postgres`.               |
| `RP_RETRY_COUNT`  | `retry.count`       | `3`            | Health retries after the first check. `0` = one check, no retries. |
| `RP_RETRY_DELAY`  | `retry.delay`       | `5s`           | Wait between retries.                   |
| `RP_OP_TIMEOUT`   | `operation_timeout` | `10m`          | Max time for one seed/promote/rollback (deploy + health + rollback). |
| `RP_OLLAMA_URL`   | `ollama.url`        | – (optional)   | Ollama server for AI diagnosis of failed jobs (e.g. `https://ollama.workstation.co.uk`). |
| `RP_OLLAMA_MODEL` | `ollama.model`      | `qwen3-coder:30b` | Model used to explain failures.      |
| `RP_OLLAMA_JWT_SECRET` | `ollama.jwt_secret` | – (optional) | Signs the HS256 JWT sent as `x-api-key` to the Ollama auth gateway. AI diagnosis is enabled only when both URL and secret are set. |
| `RP_CLAUDE_API_KEY` | `claude.api_key`  | – (optional)   | Claude API key. When set, AI diagnosis and test plans use Claude instead of Ollama. |
| `RP_CLAUDE_MODEL` | `claude.model`      | `claude-opus-5-5` | Claude model used for AI diagnosis and test plans. |
| `RP_QA_AGENT_NAME` | `qa_agent.name`     | – (optional)   | Display/actor name for an external QA agent. Integration is off until a name is set (file or env). |
| `RP_QA_AGENT_URL`  | `qa_agent.url`      | – (optional)   | Optional deep-link to the QA agent's own UI. |
| `RP_CONFIG_FILE`  | – (flag `--config`) | `config.yaml`  | Path to the config file.               |
| `RP_CORS_ORIGINS` | – (env only)        | any origin     | Which other web consoles may call this server, so one browser can switch between clusters. Comma-separated origins (e.g. `https://rp.int.example.com,https://rp.prod.example.com`), or `off`. Other origins need a bearer token (the OpsAPI session cookie is never accepted from them), so a console still needs this server's token. |

The application registry (`apps:`), `pipelines:` and `security_policy:` live in the file only.

---

## Testing

```bash
go test ./...          # all tests
go test -race ./...    # with the race detector
```

The promotion rules — including source-health gating, the retry loop, automatic
rollback, "never skip a ring", and concurrency safety — are covered in
[`internal/promoter/promoter_test.go`](internal/promoter/promoter_test.go).
