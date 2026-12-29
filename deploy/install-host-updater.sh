#!/usr/bin/env bash
set -Eeuo pipefail
umask 022

if [ "$(id -u)" -ne 0 ]; then
  echo "please run as root (sudo $0)" >&2
  exit 1
fi

app_dir="${OPS_APP_DIR:-/opt/ohlao-ops}"
bin_dir="$app_dir/bin"
data_dir="$app_dir/data"
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
unit_name="${OPS_UPDATER_UNIT:-ops-self-update}"
container_name="${OPS_CONTAINER_NAME:-ohlao-ops}"
image_repo="${OPS_IMAGE_REPO:-ohlao-ops}"
remote_image_repo="${OPS_GHCR_IMAGE_REPO:-ghcr.io/ohlao/ohlao-ops}"
if [ "$remote_image_repo" = "ghcr.io/margetrp-hub/ohlao-ops" ]; then
  remote_image_repo="ghcr.io/ohlao/ohlao-ops"
fi
skip_pull="${OPS_SKIP_PULL:-0}"
health_port="${OPS_HEALTH_PORT:-8418}"
compose_file="${OPS_COMPOSE_FILE:-}"

if [[ ! "$unit_name" =~ ^[A-Za-z0-9_.@-]+$ ]]; then
  echo "invalid OPS_UPDATER_UNIT: $unit_name" >&2
  exit 2
fi
if [[ ! "$container_name" =~ ^[A-Za-z0-9][A-Za-z0-9_.-]*$ ]]; then
  echo "invalid OPS_CONTAINER_NAME: $container_name" >&2
  exit 2
fi
if [[ ! "$image_repo" =~ ^[A-Za-z0-9][A-Za-z0-9._/-]*$ ]]; then
  echo "invalid OPS_IMAGE_REPO: $image_repo" >&2
  exit 2
fi
if [[ ! "$remote_image_repo" =~ ^[A-Za-z0-9][A-Za-z0-9.:_/-]*$ ]]; then
  echo "invalid OPS_GHCR_IMAGE_REPO: $remote_image_repo" >&2
  exit 2
fi
if [[ ! "$health_port" =~ ^[0-9]+$ ]]; then
  echo "invalid OPS_HEALTH_PORT: $health_port" >&2
  exit 2
fi

for name in ops-release-deploy.sh ops-host-updater.sh; do
  if [ ! -f "$script_dir/$name" ]; then
    echo "missing $script_dir/$name" >&2
    exit 1
  fi
done

mkdir -p "$bin_dir" "$data_dir"
if [ "$script_dir" != "$bin_dir" ]; then
  install -m 0755 "$script_dir/ops-release-deploy.sh" "$bin_dir/ops-release-deploy.sh"
  install -m 0755 "$script_dir/ops-host-updater.sh" "$bin_dir/ops-host-updater.sh"
else
  chmod 0755 "$bin_dir/ops-release-deploy.sh" "$bin_dir/ops-host-updater.sh"
fi

cat >"/etc/systemd/system/${unit_name}.service" <<EOF
[Unit]
Description=OPS Manual One-Click Release Updater (${unit_name})
After=docker.service
Requires=docker.service

[Service]
Type=oneshot
Environment="OPS_APP_DIR=${app_dir}"
Environment="OPS_UPDATER_UNIT=${unit_name}"
Environment="OPS_CONTAINER_NAME=${container_name}"
Environment="OPS_IMAGE_REPO=${image_repo}"
Environment="OPS_GHCR_IMAGE_REPO=${remote_image_repo}"
Environment="OPS_SKIP_PULL=${skip_pull}"
Environment="OPS_HEALTH_PORT=${health_port}"
Environment="OPS_COMPOSE_FILE=${compose_file}"
Environment="OPS_DEPLOY_SCRIPT=${bin_dir}/ops-release-deploy.sh"
ExecStart=${bin_dir}/ops-host-updater.sh
EOF

cat >"/etc/systemd/system/${unit_name}.path" <<EOF
[Unit]
Description=Watch OPS manual one-click update trigger (${unit_name})

[Path]
PathChanged=${data_dir}/update-request.json

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now "${unit_name}.path"

ready_file="$data_dir/updater-ready.json"
cat >"$ready_file" <<EOF
{
  "enabled": true,
  "mode": "systemd-path",
  "installed_at": "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
}
EOF
chown -R 10001:10001 "$data_dir" 2>/dev/null || true
chmod 0644 "$ready_file"

echo "installed=${unit_name}.path"
echo "app_dir=$app_dir"
echo "ready_file=$ready_file"
