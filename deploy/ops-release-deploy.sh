#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

if [ "$#" -ne 2 ]; then
  echo "usage: $0 <release-tag> <image>" >&2
  exit 2
fi

release_tag="$1"
image="$2"

if [[ ! "$release_tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "unsupported release tag: $release_tag" >&2
  exit 2
fi

image_repo="${OPS_IMAGE_REPO:-ohlao-ops}"
if [[ ! "$image_repo" =~ ^[A-Za-z0-9][A-Za-z0-9._/-]*$ ]]; then
  echo "invalid OPS_IMAGE_REPO: $image_repo" >&2
  exit 2
fi
if [ "$image" != "$image_repo:$release_tag" ]; then
  echo "image must match local image repository and release tag ($image_repo:$release_tag)" >&2
  exit 2
fi

app_dir=/opt/ohlao-ops
if printenv OPS_APP_DIR >/dev/null 2>&1; then
  app_dir="$(printenv OPS_APP_DIR)"
fi
if [ -n "${OPS_COMPOSE_FILE:-}" ]; then
  compose_file="$OPS_COMPOSE_FILE"
elif [ -f "$app_dir/docker-compose.ohlao.yml" ]; then
  compose_file="$app_dir/docker-compose.ohlao.yml"
elif [ -f "$app_dir/docker-compose.ohlao.production.yml" ]; then
  compose_file="$app_dir/docker-compose.ohlao.production.yml"
elif [ -f "$app_dir/docker-compose.yml" ]; then
  compose_file="$app_dir/docker-compose.yml"
elif [ -f "$app_dir/compose.yml" ]; then
  compose_file="$app_dir/compose.yml"
else
  compose_file="$app_dir/docker-compose.ohlao.yml"
fi
compose_basename="$(basename "$compose_file")"
override_file=""
if [ "$compose_basename" = "docker-compose.yml" ] && [ -f "$app_dir/docker-compose.override.yml" ]; then
  override_file="$app_dir/docker-compose.override.yml"
fi
compose_args=(-f "$compose_file")
if [ -n "$override_file" ]; then
  compose_args+=(-f "$override_file")
fi
backup_root="$app_dir/backups"
container="${OPS_CONTAINER_NAME:-ohlao-ops}"
health_port="${OPS_HEALTH_PORT:-8418}"
if [[ ! "$container" =~ ^[A-Za-z0-9][A-Za-z0-9_.-]*$ ]]; then
  echo "invalid OPS_CONTAINER_NAME: $container" >&2
  exit 2
fi
if [[ ! "$health_port" =~ ^[0-9]+$ ]]; then
  echo "invalid OPS_HEALTH_PORT: $health_port" >&2
  exit 2
fi
env_file="$app_dir/.env"

for required_path in "$compose_file" "$env_file"; do
  if [ ! -e "$required_path" ]; then
    echo "required path is missing: $required_path" >&2
    exit 1
  fi
done

docker image inspect "$image" >/dev/null
case "$(uname -m)" in
  x86_64) host_arch=amd64 ;;
  aarch64|arm64) host_arch=arm64 ;;
  *) echo "unsupported host architecture" >&2; exit 1 ;;
esac
image_arch="$(docker image inspect --format '{{.Architecture}}' "$image")"
if [ "$image_arch" != "$host_arch" ]; then
  echo "image architecture $image_arch does not match host $host_arch" >&2
  exit 1
fi
if [ -n "${OPS_RELEASE_SHA:-}" ]; then
  image_revision="$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image")"
  if [ "$image_revision" != "$OPS_RELEASE_SHA" ]; then
    echo "image revision does not match the verified release" >&2
    exit 1
  fi
fi
previous_image="$(docker inspect -f '{{.Config.Image}}' "$container")"
if [ -z "$previous_image" ]; then
  echo "current container image is empty" >&2
  exit 1
fi

timestamp="$(date -u +%Y%m%dT%H%M%SZ)"
backup_dir="$backup_root/$timestamp-pre-release-$release_tag"
mkdir -p "$backup_dir"

# Use the running application's endpoint, including its effective credentials.
# pg_dump/sqlite backup takes a pre-release snapshot; rollback never restores it
# automatically because that would overwrite writes committed during deployment.
db_driver="$(docker exec "$container" sh -ec 'printf "%s" "${DATABASE_DRIVER:-postgres}"' | tr '[:upper:]' '[:lower:]')"
db_driver="${db_driver:-postgres}"
case "$db_driver" in
  postgres)
    docker exec "$container" sh -ec '
      test "${DATABASE_DRIVER:-postgres}" = postgres
      export PGHOST="$DATABASE_HOST" PGPORT="$DATABASE_PORT"
      export PGUSER="$DATABASE_USER" PGPASSWORD="$DATABASE_PASSWORD"
      export PGDATABASE="$DATABASE_NAME" PGSSLMODE="${DATABASE_SSLMODE:-disable}"
      exec pg_dump --format=custom --no-owner --no-privileges
    ' > "$backup_dir/ohlao-ops.dump"
    test -s "$backup_dir/ohlao-ops.dump"
    docker exec -i "$container" pg_restore --list < "$backup_dir/ohlao-ops.dump" > "$backup_dir/pg-restore-list.txt"
    ;;
  sqlite)
    docker exec "$container" sh -ec '
      db_path="${DATABASE_PATH:-./data/upstream-ops.db}"
      if [ ! -f "$db_path" ] && [ -f /app/data/ohlao-ops.db ]; then
        db_path=/app/data/ohlao-ops.db
      fi
      test -f "$db_path"
      if command -v sqlite3 >/dev/null 2>&1; then
        tmp_db="$(mktemp)"
        trap "rm -f \"$tmp_db\"" EXIT
        sqlite3 "$db_path" ".backup \"$tmp_db\""
        cat "$tmp_db"
      else
        cat "$db_path"
      fi
    ' > "$backup_dir/ohlao-ops.db"
    test -s "$backup_dir/ohlao-ops.db"
    ;;
  *)
    echo "unsupported DATABASE_DRIVER: $db_driver" >&2
    exit 1
    ;;
esac

cp -p "$compose_file" "$backup_dir/$compose_basename"
if [ -n "$override_file" ]; then
  cp -p "$override_file" "$backup_dir/docker-compose.override.yml"
fi
cp -p "$env_file" "$backup_dir/.env"
if [ -f "$app_dir/data/config.yaml" ]; then
  cp -p "$app_dir/data/config.yaml" "$backup_dir/config.yaml"
fi
docker inspect "$container" > "$backup_dir/ohlao-ops.inspect.json"
docker image inspect "$previous_image" > "$backup_dir/current-image.inspect.json"
docker ps --format '{{.Names}}|{{.Image}}|{{.Status}}|{{.Ports}}' > "$backup_dir/docker-ps.txt"
sha256sum "$backup_dir"/* > "$backup_dir/SHA256SUMS"

rollback() {
  trap - EXIT
  set +e
  echo "deployment failed; restoring $backup_dir" >&2
  if cp -p "$backup_dir/$compose_basename" "$compose_file" &&
    { [ -z "$override_file" ] || cp -p "$backup_dir/docker-compose.override.yml" "$override_file"; } &&
    docker compose --project-directory "$app_dir" "${compose_args[@]}" up -d --no-deps app &&
    wait_for_health &&
    [ "$(docker inspect -f '{{.Config.Image}}' "$container")" = "$previous_image" ]; then
    echo "rollback=restored" >&2
  else
    echo "rollback=failed; manual recovery required from $backup_dir using $previous_image" >&2
  fi
}

wait_for_health() {
  for _ in $(seq 1 30); do
    health="$(docker inspect -f '{{.State.Health.Status}}' "$container" 2>/dev/null || true)"
    if [ "$health" = "healthy" ]; then
      docker exec "$container" wget -q -O- "http://127.0.0.1:${health_port}/healthz" >/dev/null
      return $?
    fi
    sleep 2
  done
  return 1
}

finish_deploy() {
  status=$?
  if [ "$status" -ne 0 ]; then
    rollback
  fi
  exit "$status"
}
trap finish_deploy EXIT

sed -i -E '/^[[:space:]]{2}app:[[:space:]]*$/,/^[[:space:]]{0,2}[A-Za-z0-9_.-]+:[[:space:]]*$/{s#^([[:space:]]{4}image:[[:space:]]*).*#\1'"$image"'#}' "$compose_file"
grep -Fqx "    image: $image" <(sed -n '/^[[:space:]]\{2\}app:[[:space:]]*$/,/^[[:space:]]\{0,2\}[A-Za-z0-9_.-]\+:[[:space:]]*$/p' "$compose_file")
if [ -n "$override_file" ]; then
  if grep -Eq '^[[:space:]]{2}app:[[:space:]]*$' "$override_file"; then
    sed -i -E '/^[[:space:]]{2}app:[[:space:]]*$/,/^[[:space:]]{0,2}[A-Za-z0-9_.-]+:[[:space:]]*$/{s#^([[:space:]]{4}image:[[:space:]]*).*#\1'"$image"'#}' "$override_file"
  fi
fi
# Existing installations keep their own Compose settings. Add bounded logs when
# absent; the deployment rollback restores the original Compose file.
if ! grep -q '^    logging:' "$compose_file"; then
  sed -i '/^    restart:/a\    logging:\n      driver: json-file\n      options:\n        max-size: "32m"\n        max-file: "3"' "$compose_file"
fi
if [ "$(id -u)" -eq 0 ] && [ -d "$app_dir/data" ]; then
  chown -R 10001:10001 "$app_dir/data"
fi
docker compose --project-directory "$app_dir" "${compose_args[@]}" config -q
docker compose --project-directory "$app_dir" "${compose_args[@]}" up -d --no-deps app

if ! wait_for_health; then
  echo "container did not become healthy" >&2
  exit 1
fi

[ "$(docker inspect -f '{{.Config.Image}}' "$container")" = "$image" ]
[ "$(docker inspect -f '{{.RestartCount}}' "$container")" = "0" ]

trap - EXIT

# Keep the current release and exactly one rollback release.
find "$backup_root" -mindepth 1 -maxdepth 1 -type d -name '20*-pre-release-v*' -print | sort -r | tail -n +3 | while IFS= read -r old_backup; do
  [ -n "$old_backup" ] && rm -rf -- "$old_backup"
done

docker images --format '{{.Repository}}:{{.Tag}}' | while IFS= read -r existing_image; do
  case "$existing_image" in
    "$image"|"$previous_image") ;;
    "$image_repo":v[0-9]*)
      if ! docker image rm "$existing_image" >/dev/null; then
        echo "warning: could not remove old image $existing_image" >&2
      fi
      ;;
  esac
done

echo "deployed=$image"
echo "backup=$backup_dir"
echo "health=healthy"
