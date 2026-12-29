#!/usr/bin/env bash
set -Eeuo pipefail
umask 022

app_dir="${OPS_APP_DIR:-/opt/ohlao-ops}"
data_dir="$app_dir/data"
req_file="$data_dir/update-request.json"
proc_file="$data_dir/update-request.processing.json"
status_file="$data_dir/update-status.json"
image_repo="${OPS_GHCR_IMAGE_REPO:-ghcr.io/ohlao/ohlao-ops}"
if [ "$image_repo" = "ghcr.io/margetrp-hub/ohlao-ops" ]; then
  image_repo="ghcr.io/ohlao/ohlao-ops"
fi
local_repo="${OPS_IMAGE_REPO:-ohlao-ops}"
skip_pull="${OPS_SKIP_PULL:-0}"
container="${OPS_CONTAINER_NAME:-ohlao-ops}"
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
deploy_script="${OPS_DEPLOY_SCRIPT:-$script_dir/ops-release-deploy.sh}"

lock_file="/run/ops-self-update.lock"
if [ ! -w /run ]; then
  lock_file="/tmp/ops-self-update.lock"
fi
exec 9>"$lock_file"
if ! flock -n 9; then
  exit 0
fi

if [ ! -f "$req_file" ]; then
  exit 0
fi

# Consume the trigger file immediately so systemd PathChanged never re-triggers
# when ops-release-deploy.sh adjusts ownership inside $data_dir.
mv -f "$req_file" "$proc_file"

request_id=""
target_tag=""
from_version=""
requested_at=""

write_status() {
  local state="$1"
  local message="$2"
  local now
  now="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  local tmp_status="$status_file.tmp.$$"
  if command -v python3 >/dev/null 2>&1; then
    python3 - "$tmp_status" "$request_id" "$state" "$target_tag" "$from_version" "$message" "$requested_at" "$now" <<'PY'
import json, sys
path, req_id, state, tag, from_ver, msg, req_at, upd_at = sys.argv[1:9]
payload = {
    "request_id": req_id,
    "state": state,
    "target_tag": tag,
    "from_version": from_ver,
    "message": msg,
    "requested_at": req_at or upd_at,
    "updated_at": upd_at,
}
with open(path, "w", encoding="utf-8") as f:
    json.dump(payload, f, ensure_ascii=False, indent=2)
    f.write("\n")
PY
  else
    local esc_msg="${message//\"/\\\"}"
    cat >"$tmp_status" <<EOF
{
  "request_id": "${request_id}",
  "state": "${state}",
  "target_tag": "${target_tag}",
  "from_version": "${from_version}",
  "message": "${esc_msg}",
  "requested_at": "${requested_at:-$now}",
  "updated_at": "${now}"
}
EOF
  fi
  chmod 0644 "$tmp_status"
  if [ "$(id -u)" -eq 0 ]; then
    chown 10001:10001 "$tmp_status" 2>/dev/null || true
  fi
  mv -f "$tmp_status" "$status_file"
}

log_file="$(mktemp /tmp/ops-self-update-log.XXXXXX)"
cleanup() {
  local code=$?
  rm -f "$proc_file"
  if [ "$code" -ne 0 ]; then
    local err_tail=""
    if [ -s "$log_file" ]; then
      err_tail="$(tail -n 3 "$log_file" | tr '\r\n' ' ' | sed -E 's/[[:space:]]+/ /g' | cut -c1-240)"
    fi
    if [ -z "$err_tail" ]; then
      err_tail="宿主机更新脚本异常退出（exit $code）"
    fi
    write_status "failed" "$err_tail" || true
  fi
  rm -f "$log_file"
  exit "$code"
}
trap cleanup EXIT

if command -v python3 >/dev/null 2>&1; then
  mapfile -t parsed_fields < <(
    python3 - "$proc_file" <<'PY'
import json, sys
with open(sys.argv[1], "r", encoding="utf-8") as f:
    data = json.load(f)
for field in ("request_id", "target_tag", "from_version", "requested_at"):
    val = str(data.get(field, "")).strip().replace("\r", " ").replace("\n", " ")
    print(val)
PY
  )
  request_id="${parsed_fields[0]:-}"
  target_tag="${parsed_fields[1]:-}"
  from_version="${parsed_fields[2]:-}"
  requested_at="${parsed_fields[3]:-}"
else
  request_id="$(sed -nE 's/.*"request_id"[[:space:]]*:[[:space:]]*"([^"]*)".*/\1/p' "$proc_file" | head -n1)"
  target_tag="$(sed -nE 's/.*"target_tag"[[:space:]]*:[[:space:]]*"([^"]*)".*/\1/p' "$proc_file" | head -n1)"
  from_version="$(sed -nE 's/.*"from_version"[[:space:]]*:[[:space:]]*"([^"]*)".*/\1/p' "$proc_file" | head -n1)"
  requested_at="$(sed -nE 's/.*"requested_at"[[:space:]]*:[[:space:]]*"([^"]*)".*/\1/p' "$proc_file" | head -n1)"
fi
rm -f "$proc_file"

if [[ ! "$target_tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "unsupported target_tag: $target_tag" >"$log_file"
  exit 2
fi

if [ ! -x "$deploy_script" ]; then
  echo "missing executable deploy script: $deploy_script" >"$log_file"
  exit 1
fi

current_image="$(docker inspect -f '{{.Config.Image}}' "$container" 2>/dev/null || true)"
local_image="$local_repo:$target_tag"
if [ "$current_image" = "$local_image" ]; then
  write_status "succeeded" "当前容器已运行目标版本 $target_tag"
  exit 0
fi

if [ "$skip_pull" = "1" ]; then
  write_status "pulling" "正在准备本地镜像 $local_image …"
  if ! docker image inspect "$local_image" >/dev/null 2>&1; then
    echo "local image not found: $local_image (OPS_SKIP_PULL=1)" >"$log_file"
    exit 1
  fi
else
  remote_image="$image_repo:$target_tag"
  write_status "pulling" "正在拉取官方镜像 $remote_image …"
  docker pull "$remote_image" >"$log_file" 2>&1
  if [ "$remote_image" != "$local_image" ]; then
    docker tag "$remote_image" "$local_image" >>"$log_file" 2>&1
  fi
fi

write_status "deploying" "正在备份数据库并切换至 $target_tag …"
OPS_APP_DIR="$app_dir" "$deploy_script" "$target_tag" "$local_image" >>"$log_file" 2>&1

if [ "$skip_pull" != "1" ] && [ "$remote_image" != "$local_image" ]; then
  docker image rm "$remote_image" >/dev/null 2>&1 || true
fi

write_status "succeeded" "已成功更新至 $target_tag"
