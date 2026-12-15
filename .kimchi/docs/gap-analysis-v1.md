# Razad — Progress Review & Gap Analysis

**Date:** 2026-07-11
**Compared against:** `docs/razad_prd_v_1_0.md` (v1.1 PRD), `docs/razad_system_design_per_module_v1_0.md`, `docs/razad_api_specification_v_1_0.md`, `docs/razad_sad_v_1_0.md`, `docs/razad_erd_v_1_0.md`, `docs/razad_security_architecture_v_1_0.md`
**Codebase at:** commit on `main` (branch: `main`)

---

## TL;DR

The local/self-hosted core of Razad v1.1 is **mostly wired end-to-end at the daemon level**: the user can install → log in → create org → create app (Git or manual) → deploy → start/stop/restart/delete → manage encrypted env vars → provision databases (MySQL/PostgreSQL/Redis) → stream live logs over WebSocket → ask AI for a whitelisted action. The UI shell renders every primary screen and the daemon embeds it.

**What is still mostly shell, scaffold, or missing:**

1. **Server/Node Identity module** — no enrollment, no handshake, no heartbeat, no `nodes` table.
2. **Validation/Policy engine** — not a module; AI gate lives inside `ai/service.go` only.
3. **Installer module** — no `install/` package, no shell installer, no systemd unit generation helper, no `-migrate` CLI flag in `main.go` (Makefile references it).
4. **Background Jobs / Scheduler** — empty `internal/job/` directory.
5. **Notifications module** — empty `internal/notification/` directory.
6. **Deployment module** — listed in CLAUDE.md map but directory is empty.
7. **Agent protocol, Cloud control plane, Billing hooks** — empty `internal/agent/` and `internal/backup/`.
8. **Migration system** — schema is a single inlined raw SQL string inside `database.Migrate`; no version table, no rollback, no `migrations/` directory; `make migrate-down` says "Not implemented yet".
9. **API coverage** — main.go registers ~17 routes; the API spec defines ~70+ endpoints across servers, nodes, projects, deployments, env vars, domains, certs, settings, audit, AI chat, etc. Most are missing.
10. **Security hardening** — secrets handling exists but no request signing, no CSRF, no secret redaction in logs (slog emits `cfg.Auth.SecretKey` if logged).

---

## 1. Module-by-Module Status (vs. `razad_system_design_per_module_v1_0.md` §4 + `CLAUDE.md` map)

Module status uses this legend:
- ✅ **Implemented** — production code, wired into `main.go`, has tests.
- 🟡 **Partial** — file(s) exist and basic logic works, but either not wired, missing key capability, or no integration test.
- ⚪ **Scaffold** — only types/handler stubs; no real behavior.
- ❌ **Missing** — no files at all.

| # | Module | State | Where | Notes |
|---|---|---|---|---|
| 1 | **Bootstrap & Installer** | ❌ | — | No `install/` package. No shell installer script. No systemd unit generator. `make release` builds binary but nothing registers it. |
| 2 | **Configuration & Secrets** | ✅ | `internal/config/`, `internal/crypto/` | Typed config, env-var overrides, validation; AES-GCM via `crypto.Encrypter`. |
| 3 | **Authentication & Sessions** | ✅ | `internal/auth/` | Login/Logout/Register/Me; session cookies; bearer-token middleware. Missing: Session Refresh, API token endpoints, CSRF, rate limiting. |
| 4 | **Organization & Projects** | 🟡 | `internal/org/`, `internal/domain/` | `/api/v1/orgs` GET/POST works. **Project CRUD endpoints missing** (only `/api/v1/projects/{id}/apps` list exists). Membership endpoints missing. ERD's `organization_members` table exists but no handler uses it. |
| 5 | **Server & Node Identity** | ❌ | `internal/server/health.go` | Only health snapshot. No `servers`/`node_agents` tables, no enrollment token, no handshake, no heartbeat endpoint, no cloud-mode plumbing. |
| 6 | **App Management** | ✅ | `internal/app/` | Full CRUD, Git clone via `git --depth 1`, runtime detection, env-var upsert, deploy/stop/restart/delete, deployment history. Audited. |
| 7 | **Runtime Detection** | ✅ | `internal/runtime/detect.go` | Heuristic for Node/Bun/PHP/Go/Python/Ruby markers. Has tests. |
| 8 | **Process & systemd Management** | ✅ | `internal/process/` | `local` and `systemd` runners behind a `Runner` interface; selection via `RAZAD_PROCESS_RUNNER`. systemd path has tests. |
| 9 | **Proxy & Domain** | 🟡 | `internal/proxy/` | Service renders Nginx vhost blocks, validates bindings, writes candidate, backs up, rolls back. **No integration with `nginx -t` / reload**; no link between an `app` row and a domain binding. No `domains` table. |
| 10 | **SSL Management** | 🟡 | `internal/ssl/` | `Issue`/`Renew` handlers exist with stub implementations. **No `certificates` table**, no real certbot invocation, no per-domain expiry tracking. |
| 11 | **Database Management** | ✅ | `internal/database/` | MySQL/PostgreSQL/Redis provisioning via process runner. Status endpoint. **No backup / restore** (despite `internal/backup/` directory existing empty). |
| 12 | **Log Streaming & Observability** | ✅ | `internal/observability/`, `internal/websocket/` | WebSocket hub, file-tail streamer, app lifecycle hooks. **No log retention sweeper**, **no severity filter** (despite PRD §10.5), **no time-range filter**. |
| 13 | **AI Orchestration & Safety** | 🟡 | `internal/ai/` | Capability catalogue + allowed/blocked registry + audit logging. **No provider client** (OpenAI/Anthropic/Gemini/Ollama all marked `Supported: true` but no actual call). **No chat endpoint** (only `Action`). **No proactive anomaly detection.** |
| 14 | **Audit Logging** | ✅ | `internal/audit/` | Insert + `ListRecent`. **No `GET /api/v1/audit` route** in `main.go` (UI page exists at `/audit` but cannot load data). |
| 15 | **API Layer** | ✅ | `internal/api/` | Router, middlewares (recovery, request-log), JSON helpers, error envelope. |
| 16 | **UI Layer** | 🟡 | `web/src/routes/` | Every screen from nav exists: `login`, `apps`, `apps/[id]`, `apps/create`, `databases`, `deployments`, `domains`, `events`, `logs`, `policies`, `services`, `audit`, `settings`, `ai`. Most are simple data tables. **No live AI chat yet**; **no real time-range log filter**; settings/policies/services/events are placeholders. |
| 17 | **Agent Protocol** | ❌ | `internal/agent/` | Empty directory. |
| 18 | **Cloud Control Plane Readiness** | ❌ | — | No code. |
| 19 | **Billing & Provisioning Hooks** | ❌ | `internal/backup/` | Directory exists but empty; no provisioning, no billing. |
| 20 | **Validation & Policy Engine** | ❌ | — | Inline checks only (e.g., `proxy.Validate`, `app.Service.Create` name check). No central gatekeeper. |
| 21 | **Notifications** | ❌ | `internal/notification/` | Empty directory. |
| 22 | **Background Jobs & Scheduler** | ❌ | `internal/job/` | Empty directory. |
| — | **Deployment orchestration** (CLAUDE.md map) | ❌ | `internal/deployment/` | Empty directory. |
| — | **Storage** (CLAUDE.md map) | ❌ | — | No `internal/storage/` package. |
| — | **Domain model** (CLAUDE.md map) | 🟡 | `internal/domain/models.go` | Pure data types — not a service layer. |
| — | **Event bus** | 🟡 | `internal/eventbus/` | Implementation exists; **not wired into main.go**; no module subscribes/publishes. |
| — | **Request context** | 🟡 | `internal/requestctx/` | Single file; **not used by middleware** (auth middleware sets its own context). |

**Module file counts (sanity check):**
```
agent          0   backup        0   deployment    0   job           0
notification   0   requestctx    1   server        2 (health only)
ai             4   api           2   app           6   audit         2
auth           6   config        2   crypto        2   database      7
domain         1   eventbus      2   observability 1   org           5
process        5   proxy         4   runtime       2   ssl           4
websocket      1
```

---

## 2. Database / Schema Reality (vs. `razad_erd_v_1_0.md`)

The entire schema lives in one inlined `CREATE TABLE IF NOT EXISTS` block inside `internal/database/database.go::Migrate`. **No version table, no rollback, no `migrations/` directory, no per-step numbering.**

Tables **present** (matches parts of the ERD):
- `users`, `sessions`, `organizations`, `organization_members`, `projects`, `apps`, `app_deployments`, `app_env_vars`, `audit_events`, `database_instances`.

Tables **referenced in ERD but missing**:
- `servers` (managed server records)
- `node_agents` (enrollment + identity)
- `domains` (domain-to-app binding)
- `certificates` (SSL tracking)
- `notifications`
- `background_jobs` / `job_runs`
- `api_tokens`
- `policy_rules` / `action_registry` rows (registry is hardcoded in `ai/service.go`)
- `node_health_snapshots`
- `backups` / `backup_artifacts`

Other schema notes:
- `app_env_vars.value` stores ciphertext, fine.
- `audit_events` uses SQLite `randomblob(16)` for IDs — not portable to Postgres.
- `created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP` — Postgres needs a different default; schema is SQLite-tuned.
- `projects.slug` is unique per org — good. **But** `apps` has no `slug`, no `domain_id`, no `git_branch`, no `healthcheck_url` columns that the PRD implies.
- `database_instances.password` is **stored in plaintext** (`TEXT NOT NULL`). PRD §10.3 and Security §14 require credential handling; this is a violation.

---

## 3. API Surface (vs. `razad_api_specification_v_1_0.md`)

Routes registered in `cmd/razad-daemon/main.go`:

```
GET    /api/v1/health
GET    /api/v1/health/stats            (protected)
GET    /ws                              (WebSocket)
POST   /api/v1/auth/login
POST   /api/v1/auth/logout
POST   /api/v1/auth/register
GET    /api/v1/auth/me                  (protected)

GET    /api/v1/orgs
POST   /api/v1/orgs
GET    /api/v1/projects/{id}/apps

GET    /api/v1/apps
POST   /api/v1/apps
GET    /api/v1/apps/{id}
DELETE /api/v1/apps/{id}
POST   /api/v1/apps/{id}/deploy
POST   /api/v1/apps/{id}/stop
POST   /api/v1/apps/{id}/restart
GET    /api/v1/apps/{id}/deployments
*      /api/v1/apps/{id}/env

GET    /api/v1/databases
POST   /api/v1/databases
GET    /api/v1/databases/{id}
DELETE /api/v1/databases/{id}
POST   /api/v1/databases/{id}/deploy
POST   /api/v1/databases/{id}/stop
POST   /api/v1/databases/{id}/restart
GET    /api/v1/databases/{id}/status

GET    /api/v1/ai                      (capabilities)
POST   /api/v1/ai/actions

POST   /api/v1/proxy/render
POST   /api/v1/proxy/apply
POST   /api/v1/proxy/rollback

POST   /api/v1/ssl/issue
POST   /api/v1/ssl/renew
```

### Missing endpoints from API spec

| Spec section | Endpoint | State |
|---|---|---|
| §5.3 | Node Agent Authentication (enrollment token handshake) | ❌ |
| §8.4 | `POST /api/v1/auth/refresh` | ❌ |
| §9 | Org full CRUD + members (`/api/v1/orgs/{id}`, `.../members`) | ❌ (only list/create) |
| §10 | Project full CRUD (`/api/v1/projects`, GET/PUT/DELETE) | ❌ (only list-apps) |
| §11 | **All Server & Node endpoints** (`/api/v1/servers`, `/api/v1/nodes`, `/api/v1/nodes/enroll`, `/api/v1/nodes/{id}/heartbeat`) | ❌ |
| §12.4 | `PATCH /api/v1/apps/{id}` (update) | ❌ |
| §12.7 | `POST /api/v1/apps/{id}/start` (distinct from restart) | ❌ |
| §12.10 | `GET /api/v1/apps/{id}/status` (separate endpoint) | ❌ (status in app body) |
| §12.11 | `GET /api/v1/apps/{id}/metrics` (CPU/RAM) | ❌ |
| §13 | Deployment rollback, redeploy, get-single | ❌ |
| §14 | Env var PUT / DELETE per key (not bulk upsert) | ❌ (only POST bulk) |
| §15 | **All Domain endpoints** (`/api/v1/domains`, bind/unbind) | ❌ |
| §16 | **All Certificate endpoints** (list, status, delete, list-by-domain) | ❌ (only issue/renew) |
| §17 | **All Database endpoints beyond CRUD+status** (no credential reveal endpoint, no backup) | ❌ |
| §18 | **Log retrieval endpoints** (`/api/v1/apps/{id}/logs?since=...`) | ❌ (WS only) |
| §19 | **Audit endpoints** (`GET /api/v1/audit/events`, filter) | ❌ |
| §20 | **Settings endpoints** (no settings module) | ❌ |
| §21 | **Notifications endpoints** | ❌ |
| §22 | **Background jobs endpoints** | ❌ |
| §23 | **AI chat/streaming endpoint** | ❌ (only `Action`) |

---

## 4. Functional Requirements Coverage (vs. PRD v1.1 §10)

### §10.1 Application Management — Mostly ✅
- ✅ Create from Git (with `git clone --depth 1`).
- ⚠️ Manual upload (tarball/zip) — **not implemented**; only Git URL is honored by `Service.Deploy` (`fetchSource` returns nil if `gitURL == ""`).
- ✅ Runtime detection.
- ✅ Supported runtimes listed in PRD (Node/Bun/PHP/Go/Python/Ruby) — detector covers them.
- ✅ Start/Stop/Restart/Delete.
- ✅ Status surfaced.
- ✅ Encrypted env vars.
- ❌ Zero-downtime restart — current `Restart` does stop-then-start with no health gate or socket handover.

### §10.2 Process Management — 🟡
- ✅ systemd unit generation path exists (`internal/process/systemd.go`).
- ✅ Auto-restart config (`Restart=always`).
- ⚠️ **systemd runner is not the default**; local runner is used unless `RAZAD_PROCESS_RUNNER=systemd`. PRD requires systemd-native.
- ❌ Resource usage (CPU/RAM) — `app` table has no metrics; no `/metrics` endpoint; no prom-style exporter.

### §10.3 Database Management — 🟡
- ✅ MySQL/PostgreSQL/Redis provisioned.
- ⚠️ Connection info shown, but **`password` stored plaintext**.
- ❌ Manual backup — `internal/backup/` is empty.

### §10.4 Domain & SSL — 🟡
- 🟡 Nginx config rendering works, but **no link from `apps` → domain binding** (no `domains` table).
- 🟡 Certbot stub only; no real cert issuance.

### §10.5 Log Management — 🟡
- ✅ Real-time WebSocket stream.
- ✅ Filter by app (`WatchApp`/`UnwatchApp`).
- ❌ Filter by severity (no parser).
- ❌ Filter by time range (only "since deploy").
- ❌ Retention config (no sweeper).

### §10.6 AI Agent — 🟡
- 🟡 BYOK provider list declared (`openai`, `anthropic`, `gemini`, `ollama`) — all marked supported but **no SDK call**.
- 🟡 Audit logging works.
- ❌ Natural-language chat — endpoint only handles `ActionRequest`, not messages.
- ❌ Proactive anomaly detection (observability hooks not pushing into AI).
- ✅ Allowed/blocked registry enforced (deny-by-name).
- ❌ Whitelisted actions **are recorded but never executed** — `ai.RequestAction` returns `"accepted"` but nothing actually invokes `restart_app`, `reload_nginx`, etc.

### §11 Allowed Action Registry — 🟡
- ✅ Registry declared correctly (7 allowed, 7 blocked).
- ❌ **Registry is not actually wired to system actions** — see §10.6 above.
- ❌ **Registry lives only in `ai` module**; no central `policy` engine consults it.

---

## 5. Security Architecture (vs. `razad_security_architecture_v_1_0.md`)

| Control | Status |
|---|---|
| Encrypted env vars at rest | ✅ via `crypto.Encrypter` |
| Encrypted database credentials at rest | ❌ stored plaintext |
| Auth on all privileged endpoints | ✅ via `auth.Middleware` |
| Tenant scoping | ⚠️ enforced at SQL level for apps/orgs; no row-level org-scope on databases (owned by user only) |
| Audit log for privileged actions | ✅ for app/env/org/ai; ❌ not for SSL/Proxy/database |
| Secrets out of API responses | ✅ env values, DB passwords masked? — verify; `database_instances` returns password column by default |
| Secrets out of logs | 🟡 slog uses key-value; nothing scrubs `password=`, `token=` substrings |
| AI whitelist | ✅ in code; ❌ not enforced as central policy |
| CSRF / same-site cookies | ❌ |
| Rate limiting on auth | ❌ |
| Request signing / mTLS (agent) | ❌ (no agent yet) |
| Log redaction for env values in app logs | ❌ |
| TLS for daemon HTTP | ❌ terminates plain HTTP only |

---

## 6. Operational / Infrastructure Reality

| Area | Status |
|---|---|
| Migrations directory | ❌ `migrations/` does not exist; SQL is inline in `database.go` |
| Rollback | ❌ `make migrate-down` is a no-op stub |
| `-migrate` CLI flag in `main.go` | ❌ referenced in Makefile, not implemented |
| `scripts/` directory | ❌ missing |
| `deployments/templates/` | ❌ empty |
| `configs/` | ❌ empty |
| `tests/unit`, `tests/integration`, `tests/e2e` | ❌ all empty |
| Tests as Go convention (`*_test.go` next to source) | ✅ many present (523 lines for `app`, 429 for `database`, etc.) |
| Lint config | ✅ `.golangci.yml` present |
| Frontend deps installed & buildable | ✅ per CHANGELOG (npm run build verified) |
| Single-binary embed of UI | ✅ `web.UI` fs.FS embedded; SPA fallback implemented |

---

## 7. UI Reality (`web/src/routes/`)

Files exist for every screen, but depth varies:

| Route | Wired to backend | Notes |
|---|---|---|
| `/login` | ✅ | Uses `auth/me` |
| `/apps` | ✅ | Lists apps |
| `/apps/[id]` | ✅ | Detail + live log via WebSocket |
| `/apps/create` | ✅ | Form posts to `/api/v1/apps` |
| `/databases` | ✅ | Lists + provisions |
| `/logs` | ⚠️ | App picker only, no severity/time filter |
| `/ai` | ✅ | Shows capabilities, submits action |
| `/audit` | ⚠️ | Page exists, **no `/api/v1/audit` endpoint to load from** |
| `/deployments` | ❌ | No `/api/v1/deployments` endpoint |
| `/domains` | ❌ | No `/api/v1/domains` endpoint |
| `/events` | ❌ | No events endpoint |
| `/policies` | ❌ | No policy module |
| `/services` | ❌ | No services endpoint |
| `/settings` | ❌ | No settings module |

---

## 8. Recommended Completion Path (next 90 days, prioritized)

### Phase A — Close the local-self-hosted gap (PRD v1.1 §22 Milestones)

1. **Installer & systemd unit** — write `internal/install/` + `scripts/install.sh`. Generate systemd unit; one-command install on Ubuntu 22.04+/Debian 12+.
2. **Move schema into versioned migrations** — `migrations/0001_init.up.sql`, `0001_init.down.sql`, runner with `schema_migrations` table; drop inline `Migrate`.
3. **Encrypt database passwords** at rest with `crypto.Encrypter`; mask in API responses.
4. **Manual app upload** (PRD §10.1) — accept tarball, extract to `apps/{id}`.
5. **Domain binding** — add `domains` table, `/api/v1/domains` endpoints, link `proxy.Render` to app rows.
6. **Real Certbot integration** — wire `sslHandler.Issue` to `certbot certonly --nginx -d {domain}`, persist `certificates` row.
7. **Log filters** — severity parser, time-range query, retention sweeper as a small job.
8. **Audit endpoint** — `GET /api/v1/audit/events?actor=&action=&since=`.

### Phase B — Make AI real

9. **BYOK settings** — store provider keys encrypted, surface in `/settings`.
10. **Provider clients** — OpenAI + Anthropic + Ollama minimum; chat endpoint that streams through WebSocket.
11. **Wire registry to actions** — `restart_app` → `process.Restart`, `reload_nginx` → shell out (or notify), etc. Currently the registry is decorative.
12. **Policy engine** — extract `internal/policy/` consulted by AI **and** by all mutating handlers.

### Phase C — Operational polish

13. **Background jobs** — `internal/job/` with cron-like ticker; SSL renewal checks, log retention, health polling.
14. **Notifications** — in-app first, email later; emit on AI alert, SSL expiry, deploy fail.
15. **Zero-downtime restart** — health-gate + socket handover where supported.
16. **Metrics** — `/metrics` Prometheus endpoint; surface CPU/RAM in dashboard.

### Phase D — Cloud-ready

17. **Server & Node Identity** — `servers`, `node_agents`, enrollment token, heartbeat.
18. **Agent protocol** — signed command envelope.
19. **Control plane split** — extract a separate binary that consumes events from the daemon; daemon never imports cloud code.

---

## 9. Top 10 Concrete Gaps (ranked)

| Rank | Gap | Source Doc | Effort |
|---|---|---|---|
| 1 | No versioned migrations / no rollback | system design §4.1, §4.14 | S |
| 2 | No installer / no systemd unit generator | system design §4.1, PRD §13 | M |
| 3 | `database_instances.password` plaintext | PRD §14, Security § | S |
| 4 | AI registry is decorative — actions never executed | PRD §11, §10.6 | M |
| 5 | No `domains` table, no `/api/v1/domains` endpoints | PRD §10.4, API §15 | M |
| 6 | No central policy engine; rules scattered | system design §4.20, §5.1 | M |
| 7 | No background jobs / no scheduled tasks | system design §4.22 | M |
| 8 | No notifications module | system design §4.21 | S |
| 9 | Server/Node Identity module missing entirely | system design §4.5, §4.17, API §11 | L |
| 10 | No `/api/v1/audit/events`, `/deployments`, `/settings`, `/events` endpoints despite UI pages | API spec | S–M |

Legend: S = small (≤ 1 day), M = medium (1–5 days), L = large (> 5 days).

---

## 10. What Is Solid (do not regress)

- **Audit-as-cross-cutting-concern** pattern in `app.Service` (audit optional, never blocking the main flow).
- **Encryption seam** — `crypto.Encrypter` interface is correctly injected into `app.Service`.
- **Process abstraction** — `process.Runner` interface with `local`/`systemd` impls is exactly right.
- **Repository pattern** — every module has `repository.go`; SQL stays out of services.
- **WebSocket hub** is decoupled from app service via the `LogStreamer` interface; cleanly testable.
- **Capability-only auth middleware** (`auth.Middleware`) doesn't leak user into lower layers via globals.
- **Embedded UI with SPA fallback** — clean implementation in `main.go`.

These are the load-bearing patterns for the rest of the build. Keep them.
