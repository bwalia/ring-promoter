# Ring Promoter instance — rp.workstation.co.uk

A second Ring Promoter instance, separate from the training instance
(`ring-promoter.fictionally.org`), for **real workstation projects**
(spectoncr, kubepilot, and more later). It runs in its own namespace with its
own Postgres database, and is published through the same wslproxy edge.

| | |
|---|---|
| Namespace | `workstation-ring-promoter` |
| Public URL | `https://rp.workstation.co.uk` |
| In-cluster ingress | Traefik (`ingressClassName: traefik`) |
| DNS | Cloudflare **CNAME → lon1.pop0.uk** (already published) |
| Edge | wslproxy vhost on pop0 — see [`wslproxy-server.json`](./wslproxy-server.json) |
| Store | Postgres, own DB `ringpromoter_ws` on the shared `ring-promoter-db` |

## Reachability — Cloudflare + wslproxy (same pattern as fictionally)

k3s1's Traefik LoadBalancer IPs are private, so the Ingress alone is not
internet-reachable. Public traffic arrives via the **wslproxy edge (pop0)**,
which needs two things outside the cluster:

1. **DNS** — a Cloudflare **CNAME** `rp.workstation.co.uk → lon1.pop0.uk`
   (already resolves; external-dns publishes it from the Ingress annotations).
2. **A wslproxy vhost (tenant)** for the host on pop0, attaching routing rule
   `8f161403-8592-1111-6294-9c57974505b0` (the shared rule that forwards into
   the k3s1 Traefik backend). Until this exists, the edge answers
   **"Host not configured"** — a plain 200 with that body means the vhost is
   still missing.

## Register the edge vhost — via GitHub Actions

Both steps are automated by the reusable workflow
[`.github/workflows/register-edge-vhost.yml`](../../../.github/workflows/register-edge-vhost.yml),
which reuses the shared `WSLPROXY_USER` / `WSLPROXY_PASSWORD` /
`WSLPROXY_GATEWAY_URL` (and optional `CF_API_TOKEN`) repo secrets. Its inputs
default to this instance:

```bash
gh workflow run register-edge-vhost.yml \
  -f host=rp.workstation.co.uk \
  -f zone=workstation.co.uk \
  -f server_spec=deploy/instances/workstation/wslproxy-server.json
```

pop0 picks up the new vhost within ~1 minute via its config-sync cron; the
workflow then polls `https://rp.workstation.co.uk/healthz` until it returns a
real `200` (not the "Host not configured" page).

## Verify

```bash
dig +short rp.workstation.co.uk                                   # -> lon1.pop0.uk.
curl -sS -o /dev/null -w '%{http_code}\n' https://rp.workstation.co.uk/healthz   # 200 {"status":"ok"}
```

## Apps

The instance currently ships a placeholder config (`deployer: log`, one inert
`sample` app) so nothing crash-loops before real projects are onboarded. Add
workstation projects (spectoncr, kubepilot, …) to its config the same way the
training apps are defined in `training/config/README.md`, each with its own
per-ring namespaces, deployer, and health check.

## diytaxreturn apps (moved Dec 2026)

The diytaxreturn apps used to run on a second instance,
`ring-promoter.diytaxreturn.co.uk` (namespace `ring-system`, deployed from
`bwalia/diy-tax-return-uk`). They now live here, so there is one Ring Promoter
to run and scale:

`diytaxreturn-dns`, `diytaxreturn-opsapi`, `opsapi-autotag`, `diytaxreturn`,
`diytaxreturn-ios`, `spectoncr`, `diytaxreturn-grafana`, `qa-dashboard`,
`cmi-import`, `diytaxreturn-qa-agent`.

Their definitions were copied verbatim into `deploy/k8s/configmap.yaml`. The old
instance's `wslproxy` app was **not** copied: this instance's `wslproxy` is the
one kept. Its history from the old instance was imported, but not its ring
state.

What came with them:

- **`operation_timeout: 25h`** (was 120m). It is one global value, and the
  `diytaxreturn` web k8sjob has a 24h timeout, which must sit below it (owner
  decision of 2026-07-31: diytaxreturn deploys are never killed on a clock).
- **`RP_GRAFANA_TOKEN`** (optional) in the Deployment, for the `diytaxreturn`
  promotion gate on int-grafana.diytaxreturn.co.uk.
- **No new RBAC.** Their k8sjob deploys already run in `ring-exec` with the
  `ring-deploy-job` service account and the Secrets `diytaxreturn-deploy-credentials`
  and `opsapi-autotag-credentials` there.
- **Production password:** their prod rings are now gated by this instance's
  `RP_PROD_PASSWORD`.

### Cutover, in order

1. **Secrets on this instance** (`workstation-ring-promoter/ring-promoter`):
   add `RP_GRAFANA_TOKEN` (the value from `ring-system/ring-promoter`), and make
   sure `RP_GITHUB_TOKEN` can dispatch workflows in `bwalia/diy-tax-return-uk`
   and `bwalia/opsapi`.
2. **Merge the config PR** that adds the apps here (push to main deploys).
   GitHub only runs a manual workflow that exists on main, so the migration
   workflow cannot run before this. Until step 4 the old instance still
   drives these apps; this one just lists them with no versions yet.
3. **Dry run:** run `migrate-diytaxreturn-state.yml` with `dry_run=true`. It
   prints the rows it would copy and the resulting ring state, then rolls back.
4. **Real run:** run it with `dry_run=false`. It scales the old instance to 0,
   refuses to start if the old instance has an operation in flight, and copies
   the state, filling in the empty ring rows this instance created. It is safe
   to repeat.
5. **Point callers at this instance:** `auto-tag-main.yml` in
   `bwalia/diy-tax-return-uk` and `deploy-k3s.yml` in `bwalia/opsapi`. Both
   repos' `RING_PROMOTER_TOKEN` Actions secret must become **this** instance's
   `RP_API_TOKEN`.
6. **Retire the old instance** in `bwalia/diy-tax-return-uk`: stop
   `deploy-ring-promoter.yml` from re-deploying it. Keep `namespace.yaml`: it
   owns the shared `int`/`test`/`acc`/`prod` namespaces. Keep the `ring-system`
   namespace too: the shared `ring-promoter-db` Postgres that this instance uses
   lives there.

To undo before step 5: `kubectl -n ring-system scale deploy/ring-promoter --replicas=1`.
The old database is never written to.
