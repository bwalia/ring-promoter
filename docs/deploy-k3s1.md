# Deploying Ring Promoter to k3s1 (CI/CD)

Ring Promoter deploys itself to the **k3s1** cluster automatically when a PR is
merged to `main`, via `.github/workflows/deploy-k3s1.yml`. `main` is the source
of truth (GitOps): the workflow applies the manifests in `deploy/k8s/` (and the
ingress) and rolls the Deployment to an immutable image tag.

## How the pipeline works

Trigger: **push to `main`** (i.e. a merged PR) or manual `workflow_dispatch`
(with an optional `image_tag` to redeploy a specific build). It runs on the
self-hosted **Mac Studio** runner (`runs-on: [self-hosted, mac-studio]`).

1. **test** — `go vet ./...` + `go test ./...`. A failing test blocks the deploy.
2. **deploy**
   - Build + push `docker.io/bwalia/ring-promoter` (`linux/amd64` and
     `linux/arm64`) with tags `sha-<short>` (immutable) and `latest` (on
     `main`), injecting `VERSION/GIT_COMMIT/BUILD_TIME` (shown at `/version`
     and in the UI footer).
   - Load the k3s1 kubeconfig from the `KUBE_CONFIG_DATA_K3S1` secret.
   - **Preflight**: fail fast if `secret/ring-promoter` is missing (CI never
     creates secrets), and warn (non-fatal) if it has no `RP_PROD_PASSWORD`.
     The check reads key names only, never values.
   - **Apply** `namespace.yaml`, `rbac.yaml`, `configmap.yaml`, `service.yaml`,
     and `kubernetes/ingress/ring-promoter.yaml`. **`secret.yaml` is never
     applied** (it holds placeholders and would clobber the real Secret).
   - Roll the Deployment to `…:sha-<short>` and wait for `rollout status`.
   - Health-check `http://ring-promoter.diytaxreturn.co.uk/healthz`.

> **GitOps caveat:** the ConfigMap (the app registry) is applied from the repo
> every run — make app-registry changes in `deploy/k8s/configmap.yaml`, not by
> editing the live ConfigMap on the cluster (edits there are overwritten).

## One-time bootstrap (before the first run)

Do this once by hand; CI takes over afterwards.

1. **Postgres on k3s1** — ensure a Postgres is reachable from the cluster (e.g.
   the Zalando operator as on k3s0, or a managed instance) and note its DSN.

2. **Create the real Secret** (never committed) in the namespace this workflow
   deploys to, `workstation-ring-promoter`:
   ```bash
   kubectl --kubeconfig ~/.kube/k3s1.yaml create namespace workstation-ring-promoter 2>/dev/null || true
   kubectl --kubeconfig ~/.kube/k3s1.yaml -n workstation-ring-promoter create secret generic ring-promoter \
     --from-literal=RP_API_TOKEN='<a-strong-random-token>' \
     --from-literal=RP_DB_DSN='postgres://<user>:<pass>@<host>:5432/ringpromoter_ws?sslmode=require' \
     --from-literal=RP_GITHUB_TOKEN='<github-dispatch-token>' \
     --from-literal=RP_PROD_PASSWORD="$(openssl rand -base64 36 | tr -d '/+=' | cut -c1-32)"
   ```
   - `RP_GITHUB_TOKEN` needs `actions:write` + `contents:read` on the repos of any
     `deployer: github` app — e.g. `bwalia/wslproxy`, `bwalia/diy-tax-return-uk`.
   - `RP_PROD_PASSWORD` gates every deploy into the **last ring** (promote into
     prod, seed prod, enable auto-promote into prod). This instance promotes
     live production apps (jobshout, jobshout-com), so **always set it here**.
     The Deployment reads it as `optional`, so a Secret without it does not
     fail — Ring Promoter just starts with production unprotected
     (`GET /api/apps` reports `"prod_protected": false`). Read it back with:
     ```bash
     kubectl --kubeconfig ~/.kube/k3s1.yaml -n workstation-ring-promoter get secret ring-promoter \
       -o jsonpath='{.data.RP_PROD_PASSWORD}' | base64 -d
     ```

   **Adding or rotating a key later:** patch the one key, then restart so the
   pod picks it up. Don't re-create or re-`apply` the Secret from a manifest
   that lists only some keys: `kubectl apply` deletes any key that the previous
   apply listed and the new one leaves out. That is how `RP_PROD_PASSWORD`
   silently disappeared from this Secret once.
   ```bash
   kubectl --kubeconfig ~/.kube/k3s1.yaml -n workstation-ring-promoter patch secret ring-promoter \
     --type merge -p '{"stringData":{"RP_PROD_PASSWORD":"<new-password>"}}'
   kubectl --kubeconfig ~/.kube/k3s1.yaml -n workstation-ring-promoter rollout restart deploy/ring-promoter
   # Verify: prod_protected must be true.
   curl -s -H "Authorization: Bearer $RP_API_TOKEN" https://rp.workstation.co.uk/api/apps | jq .prod_protected
   ```

   **Turning on "Login with OpsAPI":** `deploy/k8s/configmap.yaml` already names
   OpsAPI; the login stays off until the Secret says who may sign in. Set at least
   one of `RP_OPSAPI_ALLOWED_EMAILS`, `RP_OPSAPI_ALLOWED_NAMESPACES` or
   `RP_OPSAPI_ALLOWED_ROLES` (comma-separated), and a session key:
   ```bash
   kubectl --kubeconfig ~/.kube/k3s1.yaml -n workstation-ring-promoter patch secret ring-promoter \
     --type merge -p '{"stringData":{"RP_OPSAPI_ALLOWED_EMAILS":"<you@example.com>","RP_SESSION_SECRET":"'"$(openssl rand -hex 32)"'"}}'
   kubectl --kubeconfig ~/.kube/k3s1.yaml -n workstation-ring-promoter rollout restart deploy/ring-promoter
   # Verify: login_enabled must be true.
   curl -s https://rp.workstation.co.uk/auth/session
   ```

3. **GitHub repo secrets** (Settings → Secrets and variables → Actions):
   - `DOCKER_USER`, `DOCKER_PASSWD` — Docker Hub push creds (org already uses these).
   - `KUBE_CONFIG_DATA_K3S1` — base64 of the public-endpoint kubeconfig:
     ```bash
     base64 -i ~/.kube/k3s1.yaml | pbcopy   # macOS; paste as the secret value
     ```
     (Its server must be `https://k3s1api.diytaxreturn.co.uk:6443`, reachable from
     the runner.)
   - `DIYTAX_DISPATCH_PAT` — a token with **Contents: write** on
     `bwalia/diy-tax-return-uk`. After building an image, this workflow fires a
     `repository_dispatch` (`ring-promoter-image`) at that repo so the
     **ring-system** instance rolls onto the exact `sha-<short>` tag just built,
     rather than drifting on `:latest`. Without it the build and the workstation
     deploy still succeed, but the run ends red on the dispatch step and
     ring-system must be rolled by hand:
     ```bash
     gh workflow run deploy-ring-promoter.yml --repo bwalia/diy-tax-return-uk \
       -f image_tag=sha-<short>
     ```
     Note this token has a second consumer: if it is rotated, update the secret
     or the auto-roll silently stops at that step.

4. **Docker Hub** — create the repo `bwalia/ring-promoter` and mark it **public**
   (so k3s1 pulls anonymously; no imagePullSecret needed).

5. **DNS** — `ring-promoter.diytaxreturn.co.uk` → the k3s1 Traefik LoadBalancer
   (currently `18.133.126.242`). Verify with `dig +short ring-promoter.diytaxreturn.co.uk`.

6. **Self-hosted runner** — register the Mac Studio as a repo runner with labels
   `self-hosted,mac-studio`. Ensure Docker Desktop (with buildx) is running and
   `kubectl` is on `PATH`.

## Manual deploy / rollback

- Redeploy the current `main`: **Actions → Deploy to k3s1 → Run workflow**.
- Redeploy or roll back to a specific build: run the workflow with
  `image_tag = sha-<short>` of that commit (images are immutable per-SHA).

## Verify

```bash
kubectl --kubeconfig ~/.kube/k3s1.yaml -n ring-system get deploy,pods
curl -fsS http://ring-promoter.diytaxreturn.co.uk/healthz     # 200
curl -s  http://ring-promoter.diytaxreturn.co.uk/version      # shows the deployed git sha
```

## Notes

- **Node arch**: the workflow publishes a multi-arch image (`linux/amd64` +
  `linux/arm64`) because the Mac Studio runner is arm64 and k3s1 is mixed
  (amd64 workers plus `rpworker99` arm64). The Deployment still pins to
  `kubernetes.io/arch=amd64` so the control plane stays off the Pi. The
  preflight logs `kubectl get nodes -o wide` so you can confirm.
- **Single runner**: if the Mac Studio runner is offline, deploys queue until it
  returns — acceptable for this control-plane service.
- **k3s0 is out of scope** (LAN-only); this pipeline targets k3s1 only.
