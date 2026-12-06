# A dedicated runner for the website deploy

The site build (`.github/workflows/deploy-pages.yml`) has to run on mac-studio,
because it reads the publisher details for /privacy, /terms and /support from
Vault, and the Vault token file lives there. On the shared runner it queues
behind every cluster deploy, CI run and QA suite. A second runner on the same
machine, used only for the site, removes that queue.

## Install it (on mac-studio, as the same user as the existing runner)

1. Get a registration token: GitHub → the repo → Settings → Actions →
   Runners → **New self-hosted runner** (macOS, ARM64). Copy the token from the
   `./config.sh` line it shows. It expires after an hour.

2. Install the runner into its own folder, next to the existing one:

   ```bash
   mkdir ~/actions-runner-pages && cd ~/actions-runner-pages
   # use the download + tar lines GitHub shows on that page (latest version)
   ./config.sh --url https://github.com/bwalia/ring-promoter \
     --token <TOKEN> --name mac-studio-pages \
     --no-default-labels --labels pages --unattended
   ./svc.sh install && ./svc.sh start
   ```

   `--no-default-labels` matters: without it the runner also gets
   `self-hosted, macOS, ARM64`, and the iOS and macOS release workflows would
   start using it.

3. Point the site build at it:

   ```bash
   gh variable set PAGES_RUNNER --body '["pages"]' --repo bwalia/ring-promoter
   ```

To go back to the shared runner, delete the variable
(`gh variable delete PAGES_RUNNER`).

## Check

- The runner shows **Idle** under Settings → Actions → Runners, with the single
  label `pages`.
- Run the workflow by hand (Actions → Deploy landing page → Run workflow); its
  build job should report `mac-studio-pages` as the runner.
- Both runners use the same machine and the same `~/.secrets/acc-vault/login-token.json`.
