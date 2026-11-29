# OPS Deployment Guide

## CI/CD & Image Publishing

- `.github/workflows/ci.yml` (`Verify OPS`) runs on pull requests, pushes to `main`, and manual dispatches. It executes `scripts/release.py audit`, `scripts/test-release-deploy.py` (deployment success, failed Compose startup, health timeout, and rollback with isolated Docker/PostgreSQL doubles), frontend test/typecheck/build from `pnpm-lock.yaml`, `go vet ./...`, `go test -race ./backend/... ./cmd/...`, and Docker image build verification.
- `.github/workflows/publish-image.yml` (`Publish Multi-Arch Container Image`) builds and publishes `linux/amd64` and `linux/arm64` images to `ghcr.io/margetrp-hub/ohlao-ops` on version tags (`v*`).
- `scripts/release.py` provides the unified local maintainer entrypoint (`audit`, `verify`, `plan`).

## Release Deployment Script (`deploy/ops-release-deploy.sh`)

`deploy/ops-release-deploy.sh` updates an existing same-host installation safely:

1. Verifies the target image tag (`ohlao-ops:vX.Y.Z`), host architecture (`amd64` / `arm64`), and optional `OPS_RELEASE_SHA` (`org.opencontainers.image.revision`).
2. Captures a consistent online PostgreSQL custom-format dump (`pg_dump --format=custom`), verifies it with `pg_restore --list`, and snapshots the active Compose file, `.env`, optional `data/config.yaml`, container inspect metadata, and `SHA256SUMS` under `$OPS_APP_DIR/backups/`.
3. Recreates only the `app` service via `docker compose -f "$OPS_APP_DIR/docker-compose.ohlao.yml" up -d --no-deps app` and waits for the `healthy` status plus `/healthz` readiness.
4. Automatically restores the previous Compose file and image (`rollback=restored`) if Compose startup or health checks fail, without overwriting live PostgreSQL data. On success, retains the current release and one rollback image/backup set.

Required configuration in `$OPS_APP_DIR/.env`:

- `AUTH_ENABLED=true` (recommended default) with `ADMIN_USERNAME` and `ADMIN_PASSWORD`.
- Database & upstream settings (`OPS_DATABASE_PASSWORD`, `SUB2API_*`, `APP_SECRET`); optional `OPS_GITHUB_TOKEN` to raise GitHub release-check rate limits.

## PostgreSQL & SQLite Deployment Modes

- **Production (PostgreSQL 18, same-host)**: Use `deploy/docker-compose.ohlao.production.yml` on the shared `sub2api_sub2api-network` (using the independent `ohlao_ops` database without creating another PostgreSQL instance or restarting Sub2API). The HTTP server binds to loopback by default; place Nginx (`deploy/nginx-subpath.conf.example`) or Caddy (`deploy/caddy.example`) in front for `/ops/`.
- **Single-file evaluation (SQLite)**: Set `DATABASE_DRIVER=sqlite` and use `docker-compose.sqlite.yml`. When migrating an existing SQLite dataset to PostgreSQL, rehearse in a disposable DB first, keep double-precision amounts/timestamps/indexes intact, stop the old writer before the final snapshot, and never restore stale SQLite snapshots after PostgreSQL cutover.
