#!/usr/bin/env bash
# gcp_bootstrap.sh — creates one cloud environment in its own GCP project
# (docs/cloud.md "Set up GCP"). You run it once per environment, signed in with
# `gcloud auth login` as the project's owner; safe to run again (what exists is kept).
#
#   gcp_bootstrap.sh <stable|mvp> <project id> [options]
#     --region R          europe-west2 (London, beside Deribit)
#     --zone Z            <region>-b
#     --machine M         e2-small (stable) | e2-medium (mvp: four bots)
#     --disk-gb N         20 (data disk)
#     --image-family F    debian-12
#     --repo OWNER/NAME   the GitHub repository allowed to deploy (default: origin's)
#     --billing-account B also create a US$100 budget with alerts at 50/90/100 %
#
# It creates: a private network (no public port: SSH only through IAP), a
# static IP (whitelist it on the Deribit key), the VM with a separate data
# disk and a daily snapshot kept 14 days, the secret optionsbot-dotenv (you add
# the .env as its version), a VM service account that may read only that
# secret, and a deployer service account that GitHub Actions impersonates
# through Workload Identity Federation — only from this repository's
# production (stable) or staging (mvp) GitHub Environment. It prints the
# GitHub variables to set.
set -euo pipefail

die() { echo "gcp_bootstrap: $*" >&2; exit 1; }
step() { echo "── $*"; }
[[ $# -ge 2 ]] || die "usage: gcp_bootstrap.sh <stable|mvp> <project id> [--region R] [--zone Z] [--machine M] [--disk-gb N] [--image-family F] [--repo OWNER/NAME] [--billing-account B]"
env="$1" project="$2"
shift 2
case "$env" in
  stable) ghenv=production machine=e2-small ;;
  mvp) ghenv=staging machine=e2-medium ;;
  *) die "unknown environment '$env' (stable | mvp)" ;;
esac
region=europe-west2 zone="" disk_gb=20 image_family=debian-12 repo="" billing=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --region) region="$2" ;;
    --zone) zone="$2" ;;
    --machine) machine="$2" ;;
    --disk-gb) disk_gb="$2" ;;
    --image-family) image_family="$2" ;;
    --repo) repo="$2" ;;
    --billing-account) billing="$2" ;;
    *) die "unknown option $1" ;;
  esac
  shift 2
done
zone="${zone:-$region-b}"
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if [[ -z "$repo" ]]; then
  repo="$(git -C "$here" remote get-url origin | sed -E 's#(\.git)?$##; s#^.*github\.com[:/]##')"
fi
[[ "$repo" == */* ]] || die "could not tell the GitHub repository: pass --repo OWNER/NAME"

g() { gcloud --project "$project" --quiet "$@"; }
exists() { g "$@" >/dev/null 2>&1; }

vm="optionsbot-$env"
vm_sa="optionsbot-vm@$project.iam.gserviceaccount.com"
deploy_sa="optionsbot-deployer@$project.iam.gserviceaccount.com"
secret=optionsbot-dotenv

step "project $project"
[[ "$(gcloud billing projects describe "$project" --format='value(billingEnabled)' 2>/dev/null)" == "True" ]] ||
  die "project $project has no billing account linked (console → Billing → link the free-trial account)"
number="$(gcloud projects describe "$project" --format='value(projectNumber)')"

step "APIs"
g services enable compute.googleapis.com iap.googleapis.com secretmanager.googleapis.com \
  iam.googleapis.com iamcredentials.googleapis.com sts.googleapis.com oslogin.googleapis.com \
  cloudresourcemanager.googleapis.com

step "service accounts"
exists iam service-accounts describe "$vm_sa" ||
  g iam service-accounts create optionsbot-vm --display-name "optionsBot $env VM"
exists iam service-accounts describe "$deploy_sa" ||
  g iam service-accounts create optionsbot-deployer --display-name "optionsBot $env deployer (GitHub Actions)"
for role in roles/logging.logWriter roles/monitoring.metricWriter; do
  g projects add-iam-policy-binding "$project" --member "serviceAccount:$vm_sa" --role "$role" --condition=None >/dev/null
done
# SSH as an admin (sudo) through IAP: the deploy runs docker compose as root.
for role in roles/compute.osAdminLogin roles/iap.tunnelResourceAccessor roles/compute.viewer; do
  g projects add-iam-policy-binding "$project" --member "serviceAccount:$deploy_sa" --role "$role" --condition=None >/dev/null
done
g iam service-accounts add-iam-policy-binding "$vm_sa" --member "serviceAccount:$deploy_sa" \
  --role roles/iam.serviceAccountUser >/dev/null

step "secret $secret"
exists secrets describe "$secret" || g secrets create "$secret" --replication-policy automatic
g secrets add-iam-policy-binding "$secret" --member "serviceAccount:$vm_sa" \
  --role roles/secretmanager.secretAccessor >/dev/null

step "network (no public port)"
exists compute networks describe optionsbot-net || g compute networks create optionsbot-net --subnet-mode custom
exists compute networks subnets describe optionsbot-subnet --region "$region" ||
  g compute networks subnets create optionsbot-subnet --network optionsbot-net --region "$region" --range 10.10.0.0/24
# SSH from Google's IAP range only; everything else in is denied.
exists compute firewall-rules describe optionsbot-iap-ssh ||
  g compute firewall-rules create optionsbot-iap-ssh --network optionsbot-net --direction INGRESS \
    --allow tcp:22 --source-ranges 35.235.240.0/20 --target-tags optionsbot

step "static IP"
exists compute addresses describe optionsbot-ip --region "$region" ||
  g compute addresses create optionsbot-ip --region "$region"
ip="$(g compute addresses describe optionsbot-ip --region "$region" --format='value(address)')"

step "data disk and daily snapshots"
exists compute resource-policies describe optionsbot-daily --region "$region" ||
  g compute resource-policies create snapshot-schedule optionsbot-daily --region "$region" \
    --daily-schedule --start-time 04:00 --max-retention-days 14 --on-source-disk-delete keep-auto-snapshots
exists compute disks describe optionsbot-data --zone "$zone" ||
  g compute disks create optionsbot-data --zone "$zone" --size "${disk_gb}GB" --type pd-balanced \
    --resource-policies optionsbot-daily

step "VM $vm ($machine)"
if ! exists compute instances describe "$vm" --zone "$zone"; then
  g compute instances create "$vm" --zone "$zone" --machine-type "$machine" \
    --image-family "$image_family" --image-project debian-cloud \
    --boot-disk-size 20GB --boot-disk-type pd-balanced \
    --subnet optionsbot-subnet --address "$ip" --tags optionsbot \
    --service-account "$vm_sa" --scopes cloud-platform \
    --metadata enable-oslogin=TRUE,block-project-ssh-keys=TRUE \
    --metadata-from-file startup-script="$here/host_setup.sh" \
    --disk name=optionsbot-data,device-name=optionsbot-data,mode=rw,boot=no,auto-delete=no \
    --shielded-secure-boot --shielded-vtpm --shielded-integrity-monitoring
fi

step "GitHub Workload Identity Federation ($repo, environment $ghenv)"
exists iam workload-identity-pools describe github --location global ||
  g iam workload-identity-pools create github --location global --display-name "GitHub Actions"
exists iam workload-identity-pools providers describe github-oidc --location global --workload-identity-pool github ||
  g iam workload-identity-pools providers create-oidc github-oidc --location global --workload-identity-pool github \
    --issuer-uri https://token.actions.githubusercontent.com \
    --attribute-mapping "google.subject=assertion.sub,attribute.repository=assertion.repository,attribute.environment=assertion.environment" \
    --attribute-condition "assertion.repository == '$repo' && assertion.environment == '$ghenv'"
g iam service-accounts add-iam-policy-binding "$deploy_sa" --role roles/iam.workloadIdentityUser \
  --member "principalSet://iam.googleapis.com/projects/$number/locations/global/workloadIdentityPools/github/attribute.repository/$repo" >/dev/null

if [[ -n "$billing" ]]; then
  step "budget US\$100 on billing account $billing"
  g services enable billingbudgets.googleapis.com
  gcloud billing budgets create --billing-account "$billing" --display-name "optionsbot-$env" \
    --budget-amount 100USD --threshold-rule percent=0.5 --threshold-rule percent=0.9 --threshold-rule percent=1.0 \
    --filter-projects "projects/$project"
fi

cat <<EOF

Done. Next (docs/cloud.md):

1. Whitelist $ip on this environment's Deribit API key.
2. Upload the environment's .env as the secret (from the folder holding it):
     gcloud --project $project secrets versions add $secret --data-file .env
3. GitHub → Settings → Environments → $ghenv → variables:
     CD_TARGET=gcp
     GCP_PROJECT=$project
     GCP_ZONE=$zone
     GCP_VM=$vm
     GCP_WIF_PROVIDER=projects/$number/locations/global/workloadIdentityPools/github/providers/github-oidc
     GCP_DEPLOY_SA=$deploy_sa
4. For your own commands, ~/.config/optionsbot/cloud-$env.env:
     CD_TARGET=gcp
     GCP_PROJECT=$project
     GCP_ZONE=$zone
     GCP_VM=$vm
     SECRETS_SOURCE=gcp
   then: scripts/cd/remote.sh $env init
EOF
