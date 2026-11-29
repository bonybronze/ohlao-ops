# OPS release deployment

deploy-release.yml deploys a published vX.Y.Z GitHub Release to the current
OPS VPS. The workflow builds the exact release tag, transfers the Docker image
over SSH, and runs ops-release-deploy.sh on the VPS.

`Verify OPS` runs for pull requests, pushes to `main`, and manual checks. It
tests deployment success, failed Compose startup, health timeout, and failed
rollback with isolated Docker/PostgreSQL doubles, builds the frontend from the
frozen lockfile, runs Go vet and race tests, and builds the deployment image.
Both publication and deployment reuse these checks for the exact source
revision before writing a release or contacting the VPS. A failed check stops
that operation; merging a pull request runs verification without deploying.
Verification exports the checked-out commit SHA, and deployment builds that
SHA rather than resolving the release tag again. The image revision label and
workflow log retain this identity even if a tag is moved during the run.
The app is checked out at the requested revision; the deployment verifier and
executor come from the exact commit of the running workflow. Historical tags
therefore use the current rollback implementation even when the tag predates
the verifier. Their native tests and image build must still pass. Publishing
also refuses to advance `main` if it changed while verification was running.

The VPS script refuses a mismatched host/image architecture or, when supplied,
an image revision different from the verified release SHA before changing the
application. It creates an online PostgreSQL custom-format dump and saves the current Compose,
configuration, container inspect data, and checksums under
`$OPS_APP_DIR/backups/` before changing the application image. The backup uses
running container's actual PostgreSQL connection and verifies the archive with
`pg_restore --list`. PostgreSQL 18 client tools are included in the image. Backup
files are private to the deploying user. It only
recreates the ohlao-ops service. A failed health check restores the previous
Compose file and starts the previous image again.
Rollback verifies the previous image and health endpoint before reporting
`rollback=restored`. If rollback itself fails, the workflow stays failed and
prints `rollback=failed` with the backup directory and previous image for
manual recovery. Retrying the deployment runs verification and creates a new
backup before attempting the existing release again.

Repository secrets required by the workflow (the actual production host stays in
GitHub Actions secrets):

- OPS_VPS_HOST: current OPS VPS hostname or IP
- OPS_VPS_USER: the dedicated deployment user on the current host
- OPS_VPS_SSH_KEY: private key for the dedicated GitHub Actions deploy key
- OPS_VPS_KNOWN_HOSTS: the VPS host key lines for `OPS_VPS_HOST`

Repository variables define the deployment layout and architecture:

- `OPS_APP_DIR`: absolute application directory containing
  `docker-compose.ohlao.yml`, `.env`, and `data/`; defaults to `/opt/ohlao-ops`.
- `OPS_DOCKER_PLATFORM`: `linux/amd64` or `linux/arm64`; defaults to
  `linux/amd64`. Set this to match your target server architecture. Buildx builds the
  frontend and Go compiler on the runner's native platform, cross-compiles Go
  for the target, and uses QEMU for the target runtime package installation.
  The VPS independently verifies its image architecture.

Before moving production to another VPS, verify that no publish or deploy run
is in flight, update all four SSH secrets and these variables together, and
verify SSH host keys against the existing trusted connection. Publishing a
release triggers deployment, so finish this configuration before publication.
The Compose project's existing top-level `name` remains authoritative.

The VPS `.env` must also contain `ADMIN_PASSWORD`; Compose defaults
`AUTH_ENABLED` to `true` so a new deployment cannot expose the admin API
without an administrator password. `ADMIN_USERNAME` defaults to `admin`.

`auto-release.yml` is manual-only. An administrator opens Actions, clicks
“Run workflow”, checks the confirmation box, and only then publishes a release;
the published release starts this deployment workflow. The VPS keeps the
PostgreSQL/config recovery backup for the current release and one rollback backup.
An image rollback never overwrites the live PostgreSQL database with a snapshot,
so activity committed after the backup is preserved.
`workflow_dispatch` can deploy an existing release tag manually, but it also
requires the confirmation checkbox. An unchecked manual run is skipped.

## PostgreSQL and same-host deployment

Use `docker-compose.ohlao.production.yml` for same-host PostgreSQL production deployments. OPS connects directly to
the existing PostgreSQL container on `sub2api_sub2api-network`, using the
independent `ohlao_ops` database. It does not create a second PostgreSQL server
or restart Sub2API. Set `OPS_DATABASE_PASSWORD` and preserve `APP_SECRET`,
administrator credentials and encrypted integration credentials from the old
installation. The HTTP service binds to loopback by default; Nginx serves `/ops/`.

For an existing SQLite installation, first rehearse the migration in a disposable
database. Preserve double precision amounts, timestamps, primary/unique keys and
partial indexes. Stop the old collector before the final consistent snapshot,
compare every table and accounting value, then start the new single writer and
switch the proxy. Keep one offline source snapshot for recovery. After the new
writer starts, application rollback must continue to use PostgreSQL rather than
restoring stale SQLite data. PostgreSQL 18 is recommended for production, while
single-file SQLite evaluation can be enabled explicitly via `DATABASE_DRIVER=sqlite`
and `docker-compose.sqlite.yml`.

## Key grouping workflow

The grouping backend is retained in v0.0.25, but the redesigned `/groups`
frontend is retired by the UI rollback. Account names keep the
provider-purpose-sequence form (for example `MD-PLUS-02`). Fixed upstream
group and key IDs live in `accounts.extra.ohlao_upstream_binding`.

The journey is preview -> recheck current upstream prices -> transaction ->
confirmed receipt. Only confirmed compatible, active, same-platform standard
groups with at least 0.01 margin may be added. Manual pauses, special pricing,
and existing relations are retained. Customer prices and historical ledgers
are not changed. Unknown upstream prices need a fresh successful preview;
cost or binding drift is handled from the account detail's management links.

Each submission keeps its UUID in session storage until confirmed. Unknown
network results can be queried or retried with the same ID. Account memberships,
scheduler outbox events and the operation journal commit together. A stale
preview returns 409. Undo removes only that operation's additions and checks
for later account/membership changes; conflicts leave the current state intact.
Both apply and undo are idempotent. No production test account is required.

Acceptance covers real PostgreSQL apply/readback, repeated submission, lost
receipt recovery, undo/repeated undo, stale pricing, concurrent manual edits,
and outbox failure rollback, plus upstream pricing and rule tests. Production
checks verify authenticated preview/history and existing accounting endpoints.
