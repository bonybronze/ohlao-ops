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

cat >/etc/systemd/system/ops-self-update.service <<EOF
[Unit]
Description=OPS Manual One-Click Release Updater
After=docker.service
Requires=docker.service

[Service]
Type=oneshot
Environment=OPS_APP_DIR=${app_dir}
Environment=OPS_DEPLOY_SCRIPT=${bin_dir}/ops-release-deploy.sh
ExecStart=${bin_dir}/ops-host-updater.sh
EOF

cat >/etc/systemd/system/ops-self-update.path <<EOF
[Unit]
Description=Watch OPS manual one-click update trigger

[Path]
PathChanged=${data_dir}/update-request.json

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now ops-self-update.path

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

echo "installed=ops-self-update.path"
echo "app_dir=$app_dir"
echo "ready_file=$ready_file"
