#!/usr/bin/env bash
# host_setup.sh — prepares a fresh Debian or Ubuntu host for one cloud
# environment (docs/cloud.md). Run as root; safe to run again. On GCP it is
# the VM's startup script (gcp_bootstrap.sh), so it runs at every boot.
#
#   - mounts the data disk at /opt/optionsbot when there is one (GCP: the disk
#     attached with device name optionsbot-data; formatted only when blank)
#   - installs Docker Engine with the compose plugin (Docker's own apt
#     repository: the distribution's compose is too old for !reset), python3
#     (the health check) and unattended security upgrades
#   - caps container logs and adds 2 GB of swap (a small VM must not kill a bot
#     for memory)
#   - with DEPLOY_USER and DEPLOY_KEY (any host but GCP, whose OS Login manages
#     users): a deploy user for the CD workflow, key-only, sudo without password
set -euo pipefail

ROOT=/opt/optionsbot
[[ $EUID -eq 0 ]] || { echo "host_setup.sh: run as root" >&2; exit 1; }

disk=/dev/disk/by-id/google-optionsbot-data
if [[ -e "$disk" ]]; then
  blkid "$disk" >/dev/null 2>&1 || mkfs.ext4 -q -m 0 -E lazy_itable_init=0,lazy_journal_init=0,discard "$disk"
  mkdir -p "$ROOT"
  grep -q " $ROOT " /etc/fstab || echo "$disk $ROOT ext4 discard,defaults,nofail 0 2" >> /etc/fstab
  mountpoint -q "$ROOT" || mount "$ROOT"
fi
mkdir -p "$ROOT/releases" "$ROOT/history"
chmod 750 "$ROOT"

if ! docker compose version >/dev/null 2>&1; then
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -q
  apt-get install -y -q ca-certificates curl
  # shellcheck source=/dev/null # the host's own release file
  . /etc/os-release
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL "https://download.docker.com/linux/$ID/gpg" -o /etc/apt/keyrings/docker.asc
  chmod a+r /etc/apt/keyrings/docker.asc
  echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/$ID $VERSION_CODENAME stable" \
    > /etc/apt/sources.list.d/docker.list
  apt-get update -q
  apt-get install -y -q docker-ce docker-ce-cli containerd.io docker-compose-plugin python3 unattended-upgrades
fi

if [[ ! -f /etc/docker/daemon.json ]]; then
  echo '{"log-driver": "local", "log-opts": {"max-size": "20m", "max-file": "5"}}' > /etc/docker/daemon.json
  systemctl restart docker
fi
systemctl enable --now docker >/dev/null

if [[ ! -f /swapfile ]]; then
  fallocate -l 2G /swapfile
  chmod 600 /swapfile
  mkswap /swapfile >/dev/null
  echo "/swapfile none swap sw 0 0" >> /etc/fstab
fi
swapon --show | grep -q /swapfile || swapon /swapfile

if [[ -n "${DEPLOY_USER:-}" && -n "${DEPLOY_KEY:-}" ]]; then
  id "$DEPLOY_USER" >/dev/null 2>&1 || useradd -m -s /bin/bash "$DEPLOY_USER"
  install -d -m 700 -o "$DEPLOY_USER" -g "$DEPLOY_USER" "/home/$DEPLOY_USER/.ssh"
  echo "$DEPLOY_KEY" > "/home/$DEPLOY_USER/.ssh/authorized_keys"
  chown "$DEPLOY_USER:$DEPLOY_USER" "/home/$DEPLOY_USER/.ssh/authorized_keys"
  chmod 600 "/home/$DEPLOY_USER/.ssh/authorized_keys"
  echo "$DEPLOY_USER ALL=(ALL) NOPASSWD:ALL" > "/etc/sudoers.d/90-$DEPLOY_USER"
  chmod 440 "/etc/sudoers.d/90-$DEPLOY_USER"
fi

echo "host_setup.sh: ready ($(docker compose version))"
