# OHLao OPS · Multi-Gateway Operations & Dual-Track Ledger Workbench

[English](README.en.md) | [简体中文](README.md)

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release: v27.101.2](https://img.shields.io/badge/Release-v27.101.2-059669.svg)](https://github.com/ohlao/ohlao-ops/releases/tag/v27.101.2)
[![Live Demo](https://img.shields.io/badge/Live%20Demo-GitHub%20Pages-0066D6.svg)](https://ohlao.github.io/ohlao-ops/)
[![Verify OPS](https://github.com/ohlao/ohlao-ops/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/ohlao/ohlao-ops/actions/workflows/ci.yml)
[![GHCR](https://img.shields.io/badge/GHCR-amd64%20%7C%20arm64-20856E)](https://github.com/ohlao/ohlao-ops/pkgs/container/ohlao-ops)

> **Compliance & Authorized-Use Notice**: OHLao OPS is an open-source operations, monitoring, and financial reconciliation workbench intended **strictly for gateways, API providers, and accounts that you own or have explicit authorization to manage**. Operators are solely responsible for complying with upstream Terms of Service and applicable local laws and regulations.

> **Interactive Live Demo (Sanitized Static Data · `demo` / `demo123456`)**: [**Open Live Demo →**](https://ohlao.github.io/ohlao-ops/)

**Manage a single NewAPI gateway, a single Sub2API gateway, or both side by side from one workbench.** Monitor multi-protocol upstream balances and multipliers, reconcile accrual usage margin against cashflow in one ledger, guard profit margins with autopilot rules, and verify actual billed upstream rates.

![OPS Liquid Glass Workbench](docs/images/theme-liquid-glass.png)

---

## Core Capabilities

- **Multi-Gateway & Multi-Protocol Upstream Monitoring**: Supports single NewAPI, single Sub2API, or dual-gateway isolation; monitors NewAPI v1.0, Sub2API, standard OpenAI/Anthropic/Gemini compatible endpoints (`/v1/models`), third-party open APIs, and Ollama Cloud with discount-rate conversion.
- **Accrual Usage × Cashflow Dual-Track Accounting**: Reconcile customer usage revenue, upstream billed cost, and discounted cash outlays in one ledger with 00:01 daily frozen snapshots, external cost tracking, and CSV/Excel exports.
- **Model Plaza & Autopilot Margin Guard**: Aggregate upstream model pricing against primary official price benchmarks, highlight price deviations and 72h drift, detect margin inversions or single-provider risks, and roll back automated actions with full audit trails.
- **Security & Access Hardening**: Supports administrator **TOTP 2FA** (with one-time recovery codes), an optional **read-only Viewer role** (`VIEWER_USERNAME` / `VIEWER_PASSWORD`) for safe monitoring/accounting collaboration, **redacted operation audit logs**, an offline **`APP_SECRET` key rotation CLI**, and rate-limited login protection.
- **Single-Container Deployment**: Go binary with embedded React 19 SPA (`linux/amd64` & `linux/arm64`), zero runtime Node.js requirement, SQLite for zero-dependency trial or PostgreSQL for production.

---

## 5 Minutes to Your First Ledger

1. **Start OPS with Docker Compose** (defaults to isolated PostgreSQL; add `-f docker-compose.sqlite.yml` for single-container SQLite):
   ```sh
   git clone https://github.com/ohlao/ohlao-ops.git
   cd ohlao-ops
   cp .env.example .env
   ```
   Edit `.env` to set unique random values for `APP_SECRET`, `ADMIN_PASSWORD`, and `OPS_DATABASE_PASSWORD`, then pin a stable image (`OPS_IMAGE=ghcr.io/ohlao/ohlao-ops:stable` or `v27.101.2`) and enable write protection for initial read-only onboarding (`SUB2API_SCHEDULER_WRITE_DISABLED=true`):
   ```sh
   docker compose pull
   docker compose up -d --no-build
   curl -fsS http://127.0.0.1:8418/healthz
   ```
2. **Sign In & Enable TOTP 2FA**: Open `http://127.0.0.1:8418`, sign in with your admin account, and optionally bind an authenticator app under **Settings → Security** (or set `VIEWER_USERNAME` / `VIEWER_PASSWORD` in `.env` for read-only team access).
3. **Connect Your Gateway (Optional)**: Use the topbar instance selector (`+ Add Instance` / `Edit Current Instance`) to connect NewAPI (Admin API and/or read-only PostgreSQL/MySQL DSN) or Sub2API (read-only PostgreSQL DSN + optional Admin API).
4. **Add Your First Upstream & View Accounting**: Add an upstream channel under **Channels** (API Key / token mode requires zero login session), then open **Analysis (`/analysis`)** and **Ledger (`/ledger`)** to inspect live revenue, upstream cost, and margin.

For reverse proxy, sub-path (`/ops`), SQLite, and gateway integration details, see:
- [Quickstart Guide](docs/quickstart.md) · [NewAPI Integration](docs/newapi-integration.md) · [Sub2API Integration](docs/sub2api-integration.md) · [Reverse Proxy](docs/reverse-proxy.md) · [Deploy & Rollback](deploy/README.md)

---

## Release Channels (`stable` vs `edge`)

Production financial reconciliation requires predictable upgrades. OHLao OPS maintains two distinct release channels:

| Channel | Docker Tag | Cadence | Intended Use |
| --- | --- | --- | --- |
| **Stable** | `ghcr.io/ohlao/ohlao-ops:stable` · `vYY.MDD.N` · `latest` | Weekly / bi-weekly (plus urgent security/accounting hotfixes) | **Recommended for production** |
| **Edge / Pre-release** | `ghcr.io/ohlao/ohlao-ops:edge` · `vYY.MDD.N-rc.<k>` | Continuous on `main` pushes | Early testing & demo preview (never overwrites `stable`/`latest`) |

Full release history lives in [CHANGELOG.md](CHANGELOG.md).

---

## Security & Secret Rotation

- **TOTP 2FA**: Bind any RFC 6238 authenticator app in **Settings → Security**; 8 single-use recovery codes are issued on activation and stored only as SHA-256 hashes.
- **Read-Only Viewer Role**: Configure `VIEWER_USERNAME` and `VIEWER_PASSWORD` to grant monitoring and accounting visibility while blocking all mutating APIs, backup exports, and full API key reveals.
- **Operation Audit Logs**: Inspect redacted admin mutations, logins, key reveals, and backup exports under **Security → Operation Audit Logs**.
- **Offline `APP_SECRET` Rotation**: Re-encrypt all stored credentials transactionally without losing data:
  ```sh
  ohlao-ops rotate-secret --config /app/data/config.yaml --old-secret "$OLD_APP_SECRET" --new-secret "$NEW_APP_SECRET" --dry-run
  ohlao-ops rotate-secret --config /app/data/config.yaml --old-secret "$OLD_APP_SECRET" --new-secret "$NEW_APP_SECRET"
  ```

---

## Upstream Attribution & License

OHLao OPS is a derivative work built upon the open-source lineage:

> **[worryzyy/upstream-hub](https://github.com/worryzyy/upstream-hub)** (MIT) → **[bejix/upstream-ops](https://github.com/bejix/upstream-ops)** (MIT) → **[ohlao/ohlao-ops](https://github.com/ohlao/ohlao-ops)** (MIT)

We thank [@worryzyy](https://github.com/worryzyy) and [@bejix](https://github.com/bejix) for their foundational open-source work. Full provenance and retained upstream license notices are documented in [NOTICE](NOTICE) and [LICENSE](LICENSE).
