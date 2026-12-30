# Cloud environments and continuous delivery

The two environments can run on cloud hosts instead of this Mac, deployed by GitHub Actions (`.github/workflows/cd.yml`).
They keep their names on the hosts, so the monitor, the reports and `deploys.tsv` read the same:

| GitHub Environment | Host environment | Gets | Size |
|---|---|---|---|
| `staging` | `mvp` | every commit on `main` that CI passed | 4 GB VM (four bots) |
| `production` | `stable` | a `v*` tag whose commit soaked 3 days in staging, after a person approves | 2 GB VM |

The workflow does nothing until the repository variable `CD_ENABLED` is `true`.
Each environment still needs **its own Deribit account**: a bot cancels every order of its currency at startup and adopts every short it finds.
**Never run an environment on the cloud and on this Mac at the same time** — stop the local stack first (`scripts/envctl.sh <env> down`).

## Contents
- [How it works](#how-it-works)
- [Costs](#costs)
- [Set up GCP](#set-up-gcp)
- [Set up GitHub](#set-up-github)
- [First deploy and moving the data](#first-deploy-and-moving-the-data)
- [Day to day](#day-to-day)
- [Another provider (SSH target)](#another-provider-ssh-target)

## How it works

1. **Images.** For each commit the workflow builds the bot image and the monitor image once and pushes them to GitHub Container Registry (`ghcr.io/<owner>/optionsbot-bot`, `optionsbot-monitor`), named by the commit.
   A host runs an image by its digest, so production runs exactly the bytes staging ran; a release also gets its `vX.Y.Z` name in the registry.
2. **Staging.** A push to `main` waits for CI's run on that commit to pass, then deploys it.
3. **Production.** Pushing a `v*` tag runs the soak gate (`scripts/cd/soak_gate.py`, `promote.sh`'s rules):
   - the tagged commit (or a later one, which contains it) has run in staging for 3 days (`PROMOTE_SOAK_DAYS`, a repository variable);
   - no open issue carries `sme:not-fixed`;
   - a commit production ran before passes without a soak (a rollback);
   - an escalation (a manual run with a reason) skips only the soak.

   Then the `production` environment waits for a person's approval, and deploys.
4. **The deploy.** `scripts/cd/remote.sh` sends the commit's compose files, configs and host scripts to the host, and runs `scripts/cd/host_deploy.sh` there:
   - it refreshes `.env` from Secret Manager (GCP) and checks the keys (`DERIBIT_CLIENT_ID`; with `BOT_LINEAR=1` the SOL and XRP keys; no account shared);
   - `docker compose` over `docker-compose.yml` and `docker-compose.cloud.yml` (images instead of builds) pulls and restarts what changed — compose stops a bot before starting its new container, so it never runs twice;
   - every bot's decision loop must report again within 5 minutes (`wait_healthy`), or the host goes back to the previous release and the job fails.
5. **Records.** GitHub keeps each environment's deployments (the soak gate reads them); the host appends the same lines as the local environments to `/opt/optionsbot/history/deploys.tsv`.

The host layout is `/opt/optionsbot/<env>/` (`deploy.env`, `.env`, `data/`, compose files and configs), `/opt/optionsbot/releases/<env>/` (the five newest releases and `current`) and `/opt/optionsbot/history/`.
On GCP `/opt/optionsbot` is a separate data disk with a daily snapshot kept 14 days.

## Costs

Approximate on-demand prices (check the GCP pricing calculator for your region): staging e2-medium about US$25–30 a month, production e2-small about US$13–15, disks, snapshots and static IPs about US$5 each.
Both environments: about US$55–75 a month; GitHub Actions and the registry cost nothing for a public repository.
The GCP free trial's US$300 credit covers the first three months; **upgrade the billing account to paid before a live bot runs there**, or GCP stops the VMs when the trial ends.

## Set up GCP

Once per environment, from your checkout, signed in with `gcloud auth login`:

1. Create a project per environment (e.g. `optionsbot-staging`, `optionsbot-prod`) and link the billing account to each.
2. Run the bootstrap (London, beside Deribit; `--billing-account` adds a US$100 budget with alerts):
   ```bash
   scripts/cd/gcp_bootstrap.sh mvp optionsbot-staging --billing-account 0123AB-…
   scripts/cd/gcp_bootstrap.sh stable optionsbot-prod --billing-account 0123AB-…
   ```
   It creates a private network (no public port; SSH only through IAP), a static IP, the VM with its data disk and snapshots, the secret `optionsbot-dotenv`, a VM service account that can read only that secret, and a deployer service account GitHub can use only from this repository's matching GitHub Environment (Workload Identity Federation: no key stored anywhere).
   The VM runs `scripts/cd/host_setup.sh` at every boot (Docker, the data disk, swap, log limits, security updates).
3. **Whitelist the printed static IP** on the environment's Deribit API key (a trade-only key: `account:read trade:read_write`, never withdraw).
4. **Secrets.** Upload the environment's `.env` (the same file as its local clone's) as a new version of the secret:
   ```bash
   gcloud --project optionsbot-staging secrets versions add optionsbot-dotenv --data-file ~/dev/go/optionsBot-env/mvp/.env
   ```
   Every deploy reads the latest version; to change a key, add a version and redeploy.
5. Write `~/.config/optionsbot/cloud-<env>.env` with the values the bootstrap printed, then create the host's `deploy.env`:
   ```bash
   scripts/cd/remote.sh mvp init
   ```

## Set up GitHub

1. Settings → Environments → **`staging`**: deployment branches `main` only; the variables the bootstrap printed (`CD_TARGET`, `GCP_PROJECT`, `GCP_ZONE`, `GCP_VM`, `GCP_WIF_PROVIDER`, `GCP_DEPLOY_SA`).
2. **`production`**: required reviewer yourself; deployment tags `v*` only; its own variables.
3. Settings → Variables → repository variable `CD_ENABLED=true` (and optionally `PROMOTE_SOAK_DAYS`, `CD_PLATFORMS`).
4. After the first image push, make the two packages public (your profile → Packages → `optionsbot-bot`, `optionsbot-monitor` → Package settings → Change visibility): the hosts pull without a login.
   The images hold no secret: they are built from this public repository, and every key stays in `.env`.

## First deploy and moving the data

Staging first; production only after staging has run well and the billing account is paid.

1. Stop the local stack: `scripts/envctl.sh mvp down` — the cloud bot will use the same Deribit account.
2. Copy its history (journals, P&L and regime history; not `data/agents`):
   ```bash
   scripts/cd/remote.sh mvp push-data ~/dev/go/optionsBot-env/mvp
   ```
3. Deploy: Actions → CD → Run workflow from `main` (or merge anything to `main`).
4. Watch it: `scripts/cd/remote.sh mvp status`, `scripts/cd/remote.sh mvp logs -f --tail 100 bot-btc`, and the monitor through `scripts/cd/remote.sh mvp tunnel` (then <http://localhost:3100>).
   The monitor's users are not copied: `ADMIN_USERNAME`/`ADMIN_PASSWORD` in `.env` create the first admin.

## Day to day

```bash
git tag v0.4.0 <commit> && git push origin v0.4.0   # release: soak gate, your approval, deploy
# rollback: Actions → CD → Run workflow from an older tag (no soak)
# escalation: Run workflow from the tag with a reason (skips only the soak; the reason is recorded)
scripts/cd/remote.sh stable status
scripts/cd/remote.sh stable logs -f --tail 200 bot-eth
scripts/cd/remote.sh stable kill bot-btc       # kill switch: flatten at market, stay idle
scripts/cd/remote.sh stable restart bot-btc    # resume trading after it
scripts/cd/remote.sh stable tunnel             # monitor on http://localhost:3000
scripts/cd/remote.sh stable ssh
```

The kill switch works as on this Mac (operations.md "Kill switch"): `remote.sh … kill` sends SIGUSR1 to that bot's container.
A failed deploy goes back to the previous release on its own; the job's log says why.

## Another provider (SSH target)

Any Debian or Ubuntu VM works the same way (Hetzner, OVH, Lightsail…), with `CD_TARGET=ssh`:

1. On the new host, as root: `DEPLOY_USER=deploy DEPLOY_KEY="ssh-ed25519 …" bash host_setup.sh` (the script from `scripts/cd/`).
2. Close every inbound port but SSH (the provider's firewall), or use Tailscale and close SSH too (`TAILSCALE=true` and the `TS_OAUTH_CLIENT_ID`/`TS_OAUTH_SECRET` secrets in the GitHub Environment).
3. Place `/opt/optionsbot/<env>/.env` by hand (mode 600) and set `SECRETS_SOURCE=file` before `remote.sh <env> init`.
4. GitHub Environment: variables `CD_TARGET=ssh`, `SSH_HOST=deploy@<host>`, `SSH_KNOWN_HOSTS` (the line `ssh-keyscan <host>` prints) and the secret `SSH_PRIVATE_KEY` (the deploy key's private half).
5. Move the data as in [First deploy](#first-deploy-and-moving-the-data); the old host's stack must be down first.

Nothing else changes: same images, same scripts, same gates.
