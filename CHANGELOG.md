# Changelog

All notable changes to Razad will be documented in this file.

## [0.17.0] - 2026-12-15

### Added
- App Center in the panel: a fixed catalog of runtimes, database engines, PHP
  extensions, and binaries. Operators can install an entry; members can browse
  the catalog but cannot install.
- Root-helper `install_package` method. The daemon sends only a catalog ID;
  package names and shell steps stay in the helper's catalog. Installs are
  serialized, output is bounded, and default package services are disabled.
- Install attempts are audited as `appcenter.install`.

## [0.16.37] - 2026-12-15

### Fixed
- PostgreSQL data/config uses per-instance ownership and `0700` data, with
  `initdb`, a writable socket directory, and SCRAM `pg_hba.conf`. MySQL gets
  its own socket/pid paths and first-start initialization.
- Each database instance gets its own `razad-db-<id>` system user/group;
  service data is not shared across instances.
- MongoDB first start creates an admin user before enabling `--auth`.
- Deleting a database stops the unit, removes its nft port, deletes its
  directory, and removes the instance user.

## [0.16.36] - 2026-12-15

### Security
- Database engines run as the dedicated `razad-db` system user (created by the
  installer), not the daemon user, with group-shared data/config and the
  existing sandbox/resource limits. Existing installs need the new user.
- Database ports are registered in nftables set `inet razad db_ports`; app UIDs
  get a `tcp dport @db_ports drop` rule. Existing apps need a restart/upload to
  apply the new rule.

## [0.16.35] - 2026-12-15

### Fixed
- Redis database instances start from a `0600` config with `requirepass`;
  `CONFIG`, `MODULE`, and `DEBUG` are renamed away. MongoDB starts with
  `--auth`; PostgreSQL gets a SCRAM `pg_hba.conf`; MySQL uses
  `caching_sha2_password`.
- Database service units add `NoNewPrivileges`, `ProtectSystem=strict`,
  `ProtectHome`, `PrivateTmp`, `ReadWritePaths`, `MemoryMax=1G`, and
  `TasksMax=256`.
- `PrimaryDomainURL` now requires `domains.status = 'verified'`.

## [0.16.34] - 2026-12-15

### Fixed
- Database engines now run through the privileged helper in their own
  `razad-db-*` transient units as the `razad` user, instead of asking the app
  helper for an app release. VM: Redis started, accepted a write, and the key
  survived a daemon restart.
- Laravel `APP_URL` prefers the app's verified bound domain (with HTTPS when
  TLS is enabled) and falls back to `http://127.0.0.1:<port>`.
- Restart normalizes legacy auto-detected start commands, not only deploy.

## [0.16.33] - 2026-12-15

### Fixed
- Harden existing database instances at daemon startup: instance directory and
  data directory `0700`, SQLite `0600`, without requiring a new deploy.

## [0.16.32] - 2026-12-15

### Fixed
- Auto-detected Laravel starts bind `127.0.0.1` and use `${PORT:-8000}`
  instead of `0.0.0.0:8000`; legacy defaults are normalized on the next
  deploy. `APP_URL` uses the app's allocated port.
- Stop auto-selecting `npm run dev` for production; projects without a start
  script require an explicit command.
- Database instance directories are `0700` and SQLite files `0600`, including
  existing instances after this upgrade.

## [0.16.31] - 2026-12-15

### Changed
- Harden transient build units with `ProtectSystem=strict`, `ProtectHome=true`,
  `PrivateTmp=true`, and `ReadWritePaths=<build sandbox follow>`. The build
  keeps only its sandbox writable; system paths stay read-only.

## [0.16.30] - 2026-12-15

### Fixed
- Set `PORT=<app.Port>` for deploy/restart starts and show the app port in
  panel app detail. Verified on VM: app moved from 3000 to its allocated 3003.
- Restore build resource limits on the systemd-run path: `MemoryMax=2G`,
  `TasksMax=512`, `CPUQuota=200%`, and `RuntimeMaxSec` from the build timeout.
  Added a test that inspects the systemd-run arguments.

## [0.16.29] - 2026-12-15

### Changed
- **Git clone stages go through the inbox.** The daemon clones into
  `inbox/<appID>/release/<deploymentID>`; the helper builds that path and
  imports it with `StartDeployment`, keeping `apps/<id>.stage-*` compatible.

## [0.16.28] - 2026-12-15

### Fixed
- Keep the data root `0711` on daemon startup. `0o700` blocked app UIDs from
  traversing to their sandbox/tmp directories, so `systemd-run --working-directory`
  builds failed with `CHDIR`; v0.16.27 exposed this on restart.

## [0.16.27] - 2026-12-15

### Changed
- **Upload source goes through the helper inbox.** Uploads extract into the
  daemon-owned `inbox/<appID>/source`, then `ImportSource` promotes it to the
  app-owned `apps/<id>/source`; the daemon no longer writes source into the app
  tree. Legacy top-level uploads remain readable.
- **Builds run in a transient systemd unit.** `systemd-run --unit razad-build-…
  --wait --pipe` uses `KillMode=control-group`; after the client returns or
  times out, the helper stops the unit so `setsid` children are killed before
  artifacts are copied back.

### Fixed
- Prefer `apps/<id>/source` for legacy start/build when present, preserving
  existing top-level upload layouts.

## [0.16.26] - 2026-12-15

### Fixed
- **Repeated uploads keep the runtime tree.** Upload replaces only top-level
  source entries and preserves `releases/`, `shared/`, `source/`, and
  `current`; the helper removes stale `.upload-old` leftovers. Four consecutive
  uploads on a running app and delete were verified on the VM.
- **Proxy upstream is constrained.** Every app gets a system-allocated unique
  port (migration `0014`); `PortInOrg` checks app ownership, not a free-form
  domain `target_port`. Upstream host must be `127.0.0.1`.
- **Build artifact copy refuses symlinks.** Source files are opened with
  `O_NOFOLLOW` and verified as regular files; copy targets also use
  `O_NOFOLLOW`.

### Migration
- `0014_app_ports` assigns existing apps unique ports starting at 3000 and adds
  `apps.port`.

## [0.16.25] - 2026-12-15

### Added
- **Installer enables the privileged runner.** `install.sh` writes a
  `razad.service.d/10-appctl.conf` drop-in with `RAZAD_APPCTL_SOCKET`, so a fresh
  install no longer silently falls back to apps running under the daemon UID.
- **Effective runner is reported.** `/api/v1/system/info` and `/system/services`
  show `privileged` or `local` even when the runner was selected implicitly.

### Fixed
- **First upload starts and runs.** `apps/` and `apps/<id>` are daemon-owned
  `0711` (write for uploads, traverse for app users); `releases/` is root-owned
  `0711` with app-owned release contents, so systemd can chdir into `current`
  while uploads remain writable by the daemon.

## [0.16.24] - 2026-12-15

### Fixed
- **The daemon can read app logs again.** `logs/` was `root:root 0700`, so the
  `razad` process could not traverse to `logs/<id>`. The parent is now
  `root:razad 0750` (leaf `0640 root:razad`) and is repaired on every start.

## [0.16.23] - 2026-12-15

### Fixed
- **Restart stops the old unit and starts from `current`** instead of calling
  `systemctl restart` on a failed unit (which returned `exit status 5` and
  skipped the import/current path).
- **The data root stays owned by `razad`** while remaining traversable by app
  UIDs (`0711`). `ensureParent` no longer chowns `/var/lib/razad` to root, which
  made SQLite read-only after helper startup.
- **H1 enforcement on existing installs:** root-owned `appenv` and logs survive
  the helper's ownership pass.

## [0.16.22] - 2026-12-15

### Fixed
- **Root-owned directories are actually chowned to root.** `safeLeaf` skipped
  `Chown` whenever uid and gid were both zero, so an `appenv` directory left
  app-owned by an older helper stayed app-owned. H1 now takes effect on
  existing installs.

## [0.16.21] - 2026-12-15

### Fixed
- Include the appctl round-trip peer hook in the repository so CI runs the
  `SO_PEERCRED`-gated test with a non-root runner.

## [0.16.20] - 2026-12-15

### Security
- **Shared env files are root-owned.** `appenv` is no longer chowned to each
  app; `Start` writes `<id>.env` with `O_NOFOLLOW`, so one app cannot plant a
  symlink that makes the next start overwrite a root file.
- **Logs and release parents are root-owned.** `logs/<id>` is
  `root:razad 0750`, the log is `0640 root:razad`, and `releases/` is root-owned
  while only the release contents belong to the app. Existing log symlinks are
  rejected. Build process groups are killed before artifacts are copied back.
- **Helper peers are checked with `SO_PEERCRED`** (root or the `razad`
  account), and proxy configs are restricted to the directives `proxy.Render`
  emits. `include`, `root`, `load_module`, and arbitrary TLS paths are refused.

### Fixed
- **Build sandbox traversal** (`0700` root blocked the app user) and executable
  bits are preserved when copying artifacts.
- **Restart no longer imports an empty `apps/<id>`**: privileged restart uses
  `current`; a first upload falls back to the legacy import once.
- **Delete asks the helper to remove app-owned files** and reports failure.
- **Socket call deadlines follow the operation** (build/migrate 15m, proxy 2m).
- **Proxy upstream port must be registered to the caller's organization.**

## [0.16.19] - 2026-12-15

### Security
- **Only `active` accounts can authenticate.** `Login` and `ValidateSession`
  now reject `pending` and `rejected` accounts; rejecting an account also
  deletes every session for that user, so an existing bearer token stops
  working immediately. Previously only `pending` was blocked, and a rejected
  account could still log in.

## [0.16.18] - 2026-12-14

### Added
- **Operator approval registration.** `RAZAD_REGISTRATION=approval` creates
  `pending` accounts; login answers `403 account_pending`. Operators list them
  with `GET /api/v1/admin/users` and approve/reject with
  `POST /api/v1/admin/users/{id}/approve|reject`.
- **Persistent IP and registration throttles.** Login IP counters and
  registration counters are stored in `0600` JSON files, so a restart does not
  clear them.
- **Build process limits.** Builds run under `prlimit`: 2 GiB address space,
  512 processes, and a CPU-time cap derived from the build timeout.
- **Private staging.** Clone stages and upload staging directories are `0700`
  with a `0600` archive, so another app UID cannot read source before the helper
  imports it.

### Changed
- `RAZAD_REGISTRATION` now distinguishes `open`, `approval`, and `closed`;
  unknown values still fail closed.

## [0.16.17] - 2026-12-14

### Added
- **Domain ownership verification.** New domains get a `verification_token`;
  `POST /api/v1/domains/{id}/verify` checks `_razad.<domain>` TXT and marks the
  domain `active`. Proxy apply and SSL issue refuse an unverified domain.
- **Persistent login throttle.** Failed login counters are stored in
  `<data>/login-throttle.json` (0600) and survive a daemon restart.
- **Registration throttle and invite token.** Registration is limited to five
  attempts per IP per hour; setting `RAZAD_REGISTRATION_TOKEN` requires a
  matching `invite` field.

### Fixed
- **Proxy dispatch reaches `proxy_apply`/`proxy_rollback`.** The helper accepted
  the protocol but the dispatcher had no cases, so a successful-looking call
  wrote nothing. Added the dispatch cases and a regression test; verified
  against real nginx on the VM with `nginx -t` and reload.
- `scripts/install.sh` installs and starts nginx as part of the stack.

### Changed
- **WebSocket authentication uses `Sec-WebSocket-Protocol`** (`bearer.<token>`);
  the `/ws?token=` query path is removed from the server and panel clients.

## [0.16.16] - 2026-12-14

### Added
- **Nginx apply is validated and reloaded through the root helper.** `proxy_apply`
  writes the candidate, tests a temporary `events {} http { include ...; }`
  wrapper with `nginx -t`, promotes atomically, reloads nginx, and restores the
  previous enabled config if reload fails. `proxy_rollback` does the same for
  the backup.
- **HTTPS enforcement for non-loopback clients.** Cleartext API requests get
  `426 https_required`; browser requests redirect to HTTPS. Loopback and
  `RAZAD_TRUSTED_NETWORKS` stay usable for a local reverse proxy.
- **Security headers** on every response: CSP, `X-Frame-Options: DENY`,
  `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`,
  `Permissions-Policy`, and HSTS on HTTPS.

### Notes
The panel still stores its bearer token in `localStorage`; moving it to an
HttpOnly cookie needs a CSRF token and login/session changes, so it is not part
of this release. CSP plus the stricter headers are the interim mitigation.

## [0.16.15] - 2026-12-14

### Added
- **Startup reconciliation.** Apps whose row says `running` but whose systemd
  unit is gone are marked `stopped` when the daemon starts.
- **Per-app resource limits.** Transient app units now set `CPUQuota=200%`,
  `MemoryMax=1G`, `TasksMax=512` and accounting.
- **Per-UID network isolation.** The appctl helper installs nftables output
  drops for each app UID to the daemon port (`8080`) and the app port range
  (`8000-8999`).

### Changed
- **Deployment promotion moves into the helper.** A Git deploy no longer
  renames the staging directory into `apps/<id>`; `start_deployment` imports
  the stage into an app-owned release and points `current`.
- **Privileged runner is the default when the appctl socket is configured.**
  `process.New` selects it automatically; `RAZAD_PROCESS_RUNNER=local` still
  forces the dev runner.
- `scripts/install.sh` installs `nftables`.

### Verified on the VM
`iso-a` and `iso-b` run under UID 997/995 with `CPUQuotaPerSecUSec=2s`,
`MemoryMax=1073741824`, and `TasksMax=512`; `iso-a` got `NET_BLOCKED timeout`
connecting to `127.0.0.1:8080`; a stopped unit plus daemon restart changed the
row to `stopped`.

## [0.16.14] - 2026-12-14

### Fixed
- **Appctl socket ownership/mode.** `ServeUnix` recreates the socket, so
  systemd's `SocketGroup` was lost; it now chmods `0660` and chowns the group
  `razad` after listening.
- **Restarting a failed transient unit.** Start stops and resets the unit before
  `systemd-run`, and uses `--collect`, so a previous failed unit no longer makes
  every retry fail with `exit status 1`.
- **First and repeated start.** The helper creates tmp/log/env parents and the
  app releases directory, skips the existing `current` symlink during import,
  only adds an existing app database to `ReadWritePaths`, and makes the data
  root traversable (`0711`) for the app UID without making it listable.

Verified on the local VM: `iso-a` and `iso-b` run as UID 997 and 995; both
`razad.db`, `secret.key`, `initial-admin-password.txt`, and the other app's
release are unreadable.

## [0.16.13] - 2026-12-14

### Added
- **Isolated build and migrate with the privileged runner.** `runCommandFor`
  and `migrateLaravelFor` delegate to appctl when the runner supports it. The
  helper copies `apps/<id>` (or the single `.stage-<deploymentID>`) into an
  app-owned sandbox, runs the command as that UID, and copies artifacts back.
  Relative symlinks from npm are preserved; absolute or escaping links are
  rejected.
- Stage builds write artifacts back to the stage, so Git deploys still promote
  the built directory after the build.

Clone/upload and final promotion still run as the daemon, network/CPU limits
are absent, and the privileged runner is not the default. C-1 remains partial.

## [0.16.12] - 2026-12-14

### Added
- **Installer support for `razad-appctl`.** The release tarball helper is
  installed to `/usr/local/libexec/razad-appctl`, with a
  `razad-appctl.socket`/`.service` pair on `/run/razad/appctl.sock` (root:razad,
  `0660`). `RAZAD_NO_SERVICE=1` skips the unit.

The helper is installed but not selected by default; builds/migrations still
run as the daemon. This is not full C-1.

## [0.16.11] - 2026-12-14

### Added
- **Legacy workdir bridge for the privileged runner.** On start, `appctl`
  imports `apps/<id>` into an app-owned release (excluding `releases/`,
  `shared/`, `current`), chowns it and the app SQLite files to the app UID,
  points `current` at it, and starts through systemd. The daemon keeps its
  existing build pipeline, but the running app no longer shares the daemon UID.
- `privilegedRunner` now uses this bridge, so it can start apps produced by the
  current deploy pipeline.

Runtime isolation is not full C-1: builds and migrations still run as the
daemon user, and loopback/CPU limits are not enforced yet.

## [0.16.10] - 2026-12-14

### Added
- **`privilegedRunner`** maps the process.Runner lifecycle to appctl:
  start-current, stop, restart, status, and PID. It is selected only with
  `RAZAD_PROCESS_RUNNER=privileged` and `RAZAD_APPCTL_SOCKET`.
- appctl now supports `start_current` and `restart`.

The deploy pipeline still writes the legacy `apps/<id>` layout, so the
privileged runner is not the default and must not be enabled until upload,
clone, release creation, and build move to appctl.

## [0.16.9] - 2026-12-14

### Added
- **`razad-appctl` helper binary.** Root-only Unix socket process that maps an
  app to `razad-app-<id>`, starts it through a transient systemd unit as that
  UID, writes a root-owned env file, redirects logs to the app log, and runs
  builds with dropped credentials. App source/release paths are always derived
  from the fixed root.
- `Promote`, `Start`, `Stop`, `Status`, `PID`, and `RunBuild` are implemented;
  tests assert the systemd-run arguments, UID/GID drop, and env file.
- Release tarballs now include `razad-appctl` alongside `razad-daemon`.

The daemon still uses the old runner; `privilegedRunner` and upload/deploy
integration are the next slice. C-1 remains open.

## [0.16.8] - 2026-12-14

### Added
- **Fixed-root appctl backend.** `Prepare`, `ReplaceSource` (keeping
  `source.prev`), `CreateRelease`, `SnapshotData`, and `Remove` derive every path
  from the root config. Import/release walks reject symlinks and special files;
  source is read-only at runtime and a release is a copy, never a mutation of
  source. Unit tests use an injected user manager and chown.

Process start/stop and the privileged runner are still not implemented; C-1
remains open.

## [0.16.7] - 2026-12-14

### Added
- **`internal/appctl` fixed-root protocol.** The future root supervisor accepts
  only method, app ID, deployment ID, command, env, and timeout; paths are
  derived from a root-owned config. Requests reject unknown methods, invalid
  IDs, daemon secrets in env, and malformed payloads. A Unix socket client and
  serial server are covered by round-trip tests.

This is C1a step 1 only. The helper binary, ownership/chown operations, and app
pipeline integration are not enabled yet; C-1 remains open.

## [0.16.6] - 2026-12-13

### Fixed
- **Proxy config names are organization-scoped.** Files are now
  `<orgID>--<name>.conf`, so two organizations can use the same name without
  overwriting each other; rollback uses the same name.
- **Proxy upstreams may not target the daemon port.** `SetForbiddenPorts` is
  wired to `cfg.Port`.
- **`file://`/local Git URLs are blocked in production.** The test-only
  `allowLocalGit` field is set only by the Go test setup; there is no env or
  production flag.

Nginx wrapper validation/reload is still pending the C-1 root helper.

## [0.16.5] - 2026-12-13

### Fixed
- **Git URL validation is shared by Create and Update** and `git clone` now
  places `--` before the URL. Uploading into a Git-backed app answers
  `409 upload_git_app` instead of silently replacing source that deploy would
  overwrite.
- **Upload limits are enforced end to end**: the handler wraps `/upload` in
  `http.MaxBytesReader`, and tar/zip extraction caps entries and total
  uncompressed bytes.
- **SQLite, log, and data directory modes are tightened**: database and WAL
  sidecars `0600`, app logs `0600`, data/log roots `0700`.
- **AI settings for a fresh personal organization** no longer return 403
  before the first project/app creates the membership row.

## [0.16.4] - 2026-12-13

### Fixed
- **Build/migrate always get a minimal environment.** `runCommand` and
  `migrateLaravel` use `process.EnvironmentForApp` even when the app has no env
  vars, so `RAZAD_SECRET_KEY`, `RAZAD_GIT_TOKEN`, and other daemon settings are
  never inherited by `postinstall`, Composer, or artisan.
- **Build output is redacted.** The Git token and known daemon secrets are
  stripped before a deployment row or failure notification is written.
- **The daemon is non-dumpable.** `PR_SET_DUMPABLE=0` makes
  `/proc/<daemon>/environ` unreadable to same-UID app code; verified on a live
  daemon.
- Added regression tests with a `RAZAD_TEST_SECRET` marker and a token echo.

## [0.16.3] - 2026-12-13

### Fixed
- **Delete removes every derived app path.** The workdir, `.prev`, staged
  releases, generated `appenv/<id>.env`, `appdata/<id>.sqlite`, and logs no
  longer survive `DELETE /api/v1/apps/{id}`.
- **Uploads are staged before replacing source.** A corrupt or rejected
  archive leaves the previous source untouched; extraction happens in a temp
  directory and is swapped in only after validation.
- **The shared Git token is operator-only.** `fetchSource` receives the token
  only when the caller passes the injected operator check; members clone
  without the operator credential.
- **Notification channels require an operator.** List/create/update/delete/
  test now answer `403 operator_required` for ordinary members.
- **AI settings writes require an org admin.** GET stays member-readable;
  PUT/PATCH/DELETE answer `403 admin_required` unless the caller is an
  organization admin/owner.
- **Process runner state is per process and serialized per app.** A `done`
  channel replaces the per-name boolean, Start/Stop take a per-app lock, and
  a stale Wait cannot mark a replacement process as finished.
- **Race-clean suites.** `systemdeps` no longer shares the password slice with
  its worker, and `eventbus` tests use atomics.

### Changed
- `RAZAD_REGISTRATION` fails closed for unknown values (including typos);
  only `open` or unset enables signup.

### CI
- Go tests now also run under `-race`.

## [0.16.2] - 2026-12-13

### Fixed
- **Deploy no longer destroys uploaded source.** Uploaded apps keep their
  workdir; Git deploys clone and build into a staging directory and promote it
  only after the old instance is stopped, keeping a `.prev` copy. A failed
  clone leaves the previous release on disk.
- **Process runner data race.** The local runner protects its process map with
  a mutex and tracks completion separately from `exec.Cmd.ProcessState`, so
  concurrent start/stop/status calls cannot panic the daemon.

### Added
- `RAZAD_REGISTRATION=closed` disables public signup with
  `403 registration_closed`; existing users and operator-created accounts are
  unaffected. Default remains open.
## [0.16.1] - 2026-12-13

Notifications default to Telegram, so a bot can be connected without a webhook.

### Added
- **Telegram notification channel**: add a bot token and chat ID under
  Notifications. The token is encrypted at rest as one JSON blob in the
  existing secret column, never returned by the API, and only the chat ID is
  shown as the hint. Delivery posts `sendMessage` with the event title and
  message, truncating text to Telegram's 4096-character limit.
- Telegram is the default channel type in the panel and for
  `POST /notifications` when `kind` is omitted; `webhook`, `slack`, and
  `discord` are unchanged. `POST /notifications/{id}/test` exercises the same
  bot path.

## [0.16.0] - 2026-12-13

Deploys now provision what the repository needs and can be driven by the
assistant without timing out.

### Added
- **`check_deploy` assistant tool**: clones the app repository into a scratch
  directory and reports runtime, start/build commands, required PHP version and
  extensions, missing host tools, and what Razad will download automatically.
  The assistant is instructed to call it before the first deploy and to ask
  when a system tool (PHP) is missing.
- **Automatic toolchain download** into `<data>/toolchains`: Node.js 20 with npm
  (checksum-verified from nodejs.org) when the host has no Node 18+, and
  `composer.phar` (checksum-verified) for PHP projects. Node is added to the
  build and app PATH; the host stays untouched.
- **Laravel bootstrap**: generates a persistent `.env` in `<data>/appenv`, sets
  `APP_KEY` once and reuses it, points SQLite at `<data>/appdata/<app>.sqlite`
  outside the workdir, and runs migrations after `composer install`.
- **System dependencies installer** (operator-only): a closed catalog
  (`php`, `php80` with the ondrej PPA, `nodejs`) in Settings → System
  dependencies. Installing asks for the sudo password once; it is written to
  `sudo -S` stdin for fixed `apt-get`/`add-apt-repository` steps, never stored,
  logged, or returned. The API only accepts it over TLS, from loopback, or from
  `RAZAD_TRUSTED_NETWORKS`; installs run one at a time with a pollable log and
  an audit record. `check_deploy` returns the matching `install_profile`.
- Apps pinned to a PHP 8.0 lock file use `/usr/bin/php8.0` for composer,
  migrations, and `artisan serve` even when the host default is newer.

### Changed
- **Confirmed deploys run in the background.** Confirm returns immediately with
  "Started in the background" and the pipeline runs detached (15-minute cap),
  fixing the "Cannot reach the daemon" timeout on long builds. The audit trail
  records `ai.action.accept` and the final result.
- Deployment logs name the resolved runtime and report Laravel env/migrations.

### Fixed
- **Private HTTPS repositories** accept `RAZAD_GIT_TOKEN` (repo scope) from the
  unit's optional `/etc/razad/git.env`; the token is applied as a git
  `insteadOf` rewrite only to the clone child and redacted from errors. The
  installer writes the `EnvironmentFile` line (0600 file).
- Start/build commands come from the repository's own scripts; a project
  without `npm start` no longer fails blindly (SvelteKit gets
  `npm run dev -- --host 0.0.0.0 --port=3000`).

## [0.15.1] - 2026-12-13

### Fixed
- Private repository deploys failed with `could not read Username for
  'https://github.com'`; `RAZAD_GIT_TOKEN` now authenticates the clone without
  putting the token in argv or logs.
- The runtime detector's `npm start` guess is only used when that script
  exists; SvelteKit/Vite needs an explicit start command.

## [0.15.0] - 2026-12-13

Assistant capabilities and safety release: the chat can now create and edit
apps, keeps its conversation, and leans on the same organization and operator
boundaries as the panel.

### Added
- **App authoring tools**: `create_app` (name, project, runtime, git URL, start
  command), `update_app`, `set_env` (values encrypted, never returned), and
  `delete_app`. Create/update/env apply immediately; delete is staged.
- **Conversation history** per user and organization (`ai_messages`, migration
  `0011`). The last 20 turns are fed back to the model, `GET/DELETE
  /api/v1/ai/history` manage it, and the panel restores it on load with a
  *Clear history* button.
- **Infrastructure reads**: `list_projects`, `list_databases` (no credentials),
  `list_domains`, `list_certificates`, `list_backups` (operator).
- **Progress streaming**: `POST /api/v1/ai/chat/stream` emits `tool`,
  `tool_result`, `done`, and `error` server-sent events; the panel renders tool
  progress while the turn runs.
- **Per-organization provider settings** (`ai_org_settings`): one key and model
  shared by the organization's members. Existing personal settings are copied
  into the personal organization by migration `0011`.

### Security
- `run_job` is now a **staged** action and, like `list_jobs` and
  `list_backups`, operator-only. Members do not see those tools and a direct
  call is refused, closing the path that let a member read or run daemon-wide
  jobs through chat.
- `delete_app` is staged; `create_app`/`update_app`/`set_env` keep the caller's
  ownership and organization checks.

## [0.14.1] - 2026-12-13

### Fixed
- **Login stayed on "Loading..." until a manual refresh.** The root layout ran
  its auth check once on mount; an unauthenticated visit redirected to `/login`
  without setting `authChecked`, and the client-side navigation back to `/` did
  not remount the layout. The gate is now lifted when authentication succeeds,
  and the redirect path sets it before leaving.

## [0.14.0] - 2026-12-13

### Added
- **Self-update from the CLI and the panel.** `sudo razad-daemon -update` (or
  `-update-version vX.Y.Z`) downloads the release, verifies `SHA256SUMS`,
  replaces `/usr/local/bin/razad-daemon` atomically (the previous binary stays
  as `razad-daemon.prev`), and restarts the unit. Data, config, and
  `<data>/secret.key` are not touched. `-update-no-restart` stages only.
- **Updates card in Settings.** Operators see the current and latest release and
  can press *Update now*; the daemon checks the GitHub release feed, and the
  installer writes `/etc/sudoers.d/razad-update` granting only
  `razad-daemon -update -update-no-restart` and
  `systemctl restart razad`. The panel never passes a version string to root, so
  the sudoers rule cannot be turned into arbitrary execution. Members do not see
  the card; the endpoint answers `403`.
- `GET /api/v1/system/update` reports current/latest/available; `POST` starts the
  update and returns `202` before the daemon restarts.

### Fixed
- **The generated config was never read.** `config.Load` only applied defaults
  and `RAZAD_*` variables, while the unit passed the YAML through
  `EnvironmentFile`, which systemd cannot parse. The daemon now reads the file
  named by `RAZAD_CONFIG`, and the unit sets
  `Environment=RAZAD_CONFIG=/etc/razad/razad.yaml`. A configured `host: 0.0.0.0`
  now actually takes effect, so a forwarded port reaches the panel instead of a
  loopback-only listener.
- The config file is written `0640 root:razad` (previously `0640 root:root`),
  so the service user can read it without exposing it to other accounts.
- Invalid or unreadable `RAZAD_CONFIG` fails startup with a clear error instead
  of silently falling back to defaults.

## [0.13.2] - 2026-12-13

### Fixed
- A fresh `-install` unit started with an empty `secret_key` because the
  generated config leaves it commented out, so `razad.service` crash-looped on
  `crypto: invalid key: secret must not be empty`. The daemon now loads
  `<data>/secret.key`, or creates a random 32-byte key there with mode `0600`,
  when neither the config nor `RAZAD_SECRET_KEY` provides one. Existing installs
  recover on the next restart; the key never changes once written.
- Installer output no longer prints literal `\033[...]` escapes.

## [0.13.1] - 2026-12-12

### Fixed
- `scripts/install.sh` downloaded `/raw/<tag>/razad-daemon`, which always answered
  `404` because the binary is a release asset. It now fetches
  `razad-daemon_<version>_linux_<arch>.tar.gz` from the release, verifies it
  against the published `SHA256SUMS`, extracts the binary, and cleans its temp
  directory without tripping `set -u`.
- The installer no longer advertises the old fixed `razadadmin` password; it
  points at `RAZAD_ADMIN_PASSWORD` / `<data>/initial-admin-password.txt` and
  uses `journalctl` instead of the non-existent `systemctl logs`.

## [0.13.0] - 2026-12-12

Security release from the `razad/run-1` audit. Six confirmed findings and the
runtime-independent half of the needs-validation list are fixed; every tenant
boundary that used to trust a path id now carries an organization or operator
check.

### Security
- **Backups, jobs, the all-app log feed and the audit wildcard are operator-only.**
  The seeded `admin@razad.local` account is an operator; `RAZAD_OPERATOR_EMAILS`
  grants the role to named accounts. A member now gets `403` instead of every
  tenant's database archive, job output or audit trail.
- **Session tokens are stored as SHA-256 digests.** A stolen database or backup
  can no longer be replayed as a live session. The sessions table is rebuilt by
  migration `0010`, so everyone signs in once after upgrading.
- **The bootstrap admin no longer uses a fixed password.** `RAZAD_ADMIN_PASSWORD`
  is honoured when set; otherwise a random password is written to
  `<data>/initial-admin-password.txt` (0600) and only the path is logged.
- **Domains belong to their organization.** `GET/PATCH/DELETE /domains/{id}` and
  bind/unbind are scoped by `organization_id`, and bind verifies the app is in
  the same organization.
- **Certificates carry `organization_id`.** List/get/status filter by the active
  organization; delete and renew require an admin of the certificate's own
  organization. Renewal preserves the tenant link and issuance history.
- **Proxy apply is name-safe and domain-owned.** The binding name must match
  `^[a-z0-9][a-z0-9-]{0,62}$`, and the domain must belong to the caller's
  organization, so `../` can no longer write outside the nginx tree.
- **Outbound URLs are guarded (`internal/safeurl`).** Webhooks and AI provider
  URLs reject loopback, private, link-local and multicast destinations at
  validation and again at dial time; redirects are re-validated. Local Ollama
  remains allowed on loopback; set `RAZAD_ALLOW_PRIVATE_EGRESS=1` for other
  intentional private endpoints (and in tests).
- **App processes get a minimal environment.** `RAZAD_*` settings, including
  `RAZAD_SECRET_KEY`, are no longer inherited by build or start commands.
- **Restore no longer follows destination symlinks.** The data-directory copy
  uses `os.Root` and refuses symlinked or non-regular entries.
- **Request bodies are capped at 1 MiB** by router middleware (uploads keep
  their own multipart limit).
- **Login is also throttled per client address** (30 failures per 5 minutes) in
  addition to the per-address-and-email limit.
- **WebSocket subscriptions are authorized.** An app id must be visible to the
  caller, the all-apps stream is operator-only, and revoked sessions are closed
  at the next ping.

### Changed
- App creation without `project_id` resolves the default project inside the
  active organization instead of the caller's oldest project across orgs.
- Database provisioning is capped at 20 instances per owner.
- Deleting an app removes its work directory and logs.
- Installer validation accepts only safe characters for the service user,
  group and unit name.
- Release workflow: `contents: read` by default with write only on the publish
  job, `persist-credentials: false`, tag format validation, QEMU via
  `docker/setup-qemu-action` instead of a privileged helper, and
  `GOTOOLCHAIN=local`.
- The sidebar hides Backups, Jobs and the global Logs feed from non-operators;
  those surfaces answer `403` rather than leaking data.

## [0.12.0] - 2026-12-12

### Added
- **Per-app live usage.** `GET /api/v1/apps/{id}/metrics` reports CPU percent, resident memory,
  process count, pid, and the sample time for an app's process group. The app page shows a **Live
  usage** card and refreshes it every five seconds; a stopped app says there is no running process.
- `process.Runner.PID`: the local runner reads the pid file (or the live `exec.Cmd`), the systemd
  runner reads `MainPID` from `systemctl show`.

### Changed
- Usage is summed over the whole process group, not just the leader, so a `npm start` wrapper does not
  hide the node server's CPU or memory. CPU is measured across two `/proc` samples 100 ms apart.
- Metrics are owner-scoped like every other app route: a foreign app answers `404`, a stopped app
  answers `available: false` with `reason: "not running"` instead of an error.
- The dashboard no longer claims "AI monitoring coming soon" or "Log streaming coming in Phase 7".
  The Advisor card points at the assistant and its approval step; the log card points at the app pages
  and Logs, both of which exist.

## [0.11.0] - 2026-12-12

### Added
- **Confirmed assistant actions.** `deploy_app`, `restart_app`, and `stop_app` no longer run while the
  model is thinking. The chat answer carries a `pending` action and the panel shows an Approval needed
  card with Confirm and Cancel; the action is executed only by `POST /api/v1/ai/actions/{id}/confirm`.
- `POST /api/v1/ai/actions/{id}/cancel` drops a staged action without running it.
- Both decisions are audited as `ai.action.confirm` and `ai.action.cancel`; a failed confirmed action
  records its error too.

### Changed
- A staged action belongs to the user who asked, expires after five minutes, and can be confirmed once;
  the second attempt answers `404 action_not_found`. Another user cannot confirm it.
- Only one action may wait per user at a time; a second risky call answers `409 action_pending` so the
  model cannot queue a pile of deploys behind one click.
- The model receives `awaiting_confirmation` as the tool result and is instructed not to claim the
  action ran. The safety notes in `GET /api/v1/ai` say the same.
- Confirming runs the exact same tool with the caller's identity, so ownership and organization
  policies still apply; a refusal is returned as `422 action_failed`.

## [0.10.0] - 2026-12-12

### Added
- **Delete SSL certificate records.** `DELETE /api/v1/ssl/certificates/{id}` and a Certificates table
  on the Domains → SSL tab showing domain, status, expiry, and a Delete button. Deleting removes the
  record and Razad's local copy (`<data>/live/<domain>`); it does not revoke the certificate at the
  CA and does not touch certbot's own store.
- Deletions are audited as `ssl.delete` with the domain and the status it had.

### Changed
- Because certificates are daemon-wide records without an owner column, deletion requires an admin
  of the caller's active organization; a plain member answers `403 forbidden`, and a request without
  an active organization answers `400 missing_org`.
- A certificate whose status is `issuing` or `renewing` cannot be deleted (`409 in_progress`) so a
  running certbot run cannot write files back after the record is gone.

## [0.9.0] - 2026-12-12

### Added
- **Organization members page** (`/organization`, sidebar → System). Lists every member with name,
  email, role, and join date; admins can add an existing account by email, promote or demote, and
  remove members. The owner is marked and cannot be removed or demoted.
- Endpoints: `GET|POST /api/v1/orgs/{id}/members`, `PATCH|DELETE /api/v1/orgs/{id}/members/{userID}`.
- Membership changes are audited as `org.member.add`, `org.member.role`, and `org.member.remove`.

### Changed
- `GET /api/v1/orgs` now returns the caller's `role` and the organization's `owner_user_id`, which
  the member page needs to decide who may manage. Both fields are additive.
- Any member can read the member list; only admins can change it. Outsiders get `404 not_found`
  rather than a hint that the organization exists.
- Adding an account that is already a member answers `409 already_exists`; an unknown email answers
  `404 user_not_found`; an invalid role answers `400 validation_error`.
- Registration now stores the posted `name`. It used to be overwritten with the email address, so
  every account created through the panel was named after its email.

### Fixed
- The add-member response carried an empty id and a zero timestamp because it was rebuilt instead of
  returning the stored row.

## [0.8.0] - 2026-12-12

### Added
- **Database credentials are reachable from the panel.** `GET /api/v1/databases/{id}/credentials`
  now has a route (the handler existed but was never registered). The Databases page shows the
  host, username, password, and connection string behind a **Show password** button; each value has
  a **Copy** button and the field selects itself on click when the clipboard API is blocked.
- Credentials created in the session are revealed once automatically; later reveals come from the
  audited endpoint.
- Every explicit reveal is recorded as `database.reveal_credentials` with the engine and instance
  name. Provisioning is not audited as a reveal.

### Changed
- The credentials response is sent with `Cache-Control: no-store` and `Pragma: no-cache`, so
  passwords do not sit in a browser or proxy cache.
- The instance list still omits passwords and connection strings; only the reveal endpoint returns
  them.
- Fixed the provision response shape in the panel: `POST /api/v1/databases` answers
  `{instance, initial_credentials}`, which the page previously treated as the instance itself, so a
  freshly provisioned database rendered blank fields.

## [0.7.1] - 2026-12-12

### Fixed
- The `PATCH /api/v1/apps/{id}` route was not committed with the v0.7.0 tag, so the released v0.7.0
  binary answered `405 method_not_allowed` to the edit form even though the endpoint existed.
  v0.7.1 registers the route; editing works in the packaged binary, not just in a local build.

## [0.7.0] - 2026-12-12

### Added
- **Edit an application from the panel**: `PATCH /api/v1/apps/{id}` and an Edit form on the app
  detail page change the name, git URL, runtime, and start command. Only the fields sent in the body
  are touched; the slug stays stable so deployment directories and URLs do not move.
- App updates are audited as `app.update` with the changed fields.

### Changed
- `PATCH` on an app owned by another account answers `404 not_found`, matching the rest of the app
  endpoints instead of leaking existence.
- Runtime edits accept `node`, `bun`, `go`, `python`, `php`, `ruby`, `container`, `unknown`, or empty
  for auto-detect; an unknown runtime is a `400 validation_error`.
- A git URL must start with `http://`, `https://`, `ssh://`, or `git@`; an empty value clears the
  repository so an uploaded source keeps working.
- Edits apply to the next deploy or restart; a running process is not restarted implicitly and the
  form says so.

## [0.6.0] - 2026-12-12

### Added
- **Projects page** (`/projects` and `/projects/{id}`): create, rename, re-slug, and delete projects;
  every card shows its app count. The detail page lists the project's apps and links to each one.
- The **New Application** form now has a project picker and accepts `?project=<id>` from the project
  page, so an app lands in the chosen project instead of always in the personal default.
- The applications table shows a **Project** column.
- New accounts get a personal workspace on their first visit to Projects: the daemon creates the
  organization, admin membership, and a `Default Project` on demand. Previously a fresh account had
  no organization at all until it deployed an app, so the projects API answered `missing_org`.

### Changed
- `GET /api/v1/projects` and `GET /api/v1/projects/{id}` now include `app_count`.
- Deleting a project that still holds apps is refused with `409 project_not_empty` instead of failing
  on the foreign key or leaving orphaned apps behind.
- Renaming a project to a slug already used in the organization returns `409 already_exists`; slugs
  are trimmed and lowercased before validation.
- The sidebar keeps the parent item active on nested pages (`/projects/{id}` highlights Projects).

## [0.5.2] - 2026-12-12

### Fixed
- The session list ordered rows by `created_at DESC, id DESC`, but `id` is random hex and
  `created_at` has second resolution, so two logins in the same second could come back in any
  order and the panel marked the wrong session as "this session". The tiebreaker is now `rowid`,
  which preserves insertion order. CI caught this as a flaky test.

## [0.5.1] - 2026-12-12

### Added
- Continuous integration: `.github/workflows/ci.yml` runs `svelte-check`, the panel build, `go vet`,
  `go test`, and a daemon build on every push and pull request to `main`.
- Automated releases: `.github/workflows/release.yml` triggers on `v*` tags, verifies the tree,
  builds `linux/amd64` and `linux/arm64` (CGO cross toolchain installed on the runner), and attaches
  the tarballs, bare binaries, and combined `SHA256SUMS` to the GitHub release. Re-running it for an
  existing tag is `gh workflow run release.yml -f tag=vX.Y.Z`.

### Changed
- `web/package-lock.json` is tracked so CI installs the exact dependency tree with `npm ci`; it was
  previously ignored, which made a clean checkout non-reproducible.
- Release binaries now include an **arm64** build, so a Raspberry Pi or ARM VPS no longer needs a
  source build.

> Tag `v0.5.1` was cut while the workflow was still being fixed and was never published;
> everything above ships in `v0.5.2`.

## [0.5.0] - 2026-12-12

### Added
- Razad Assistant: bring your own key for OpenAI, Anthropic, Google Gemini, DeepSeek, OpenRouter, Groq, Mistral, Ollama (local), or any OpenAI-compatible endpoint. Every preset fills in the base URL, a suggested model, and a link to the provider's key page, so the only thing left is pasting the key. Migration `0009_ai_settings` stores one configuration per user; the key is encrypted with `RAZAD_SECRET_KEY` and never returned by the API.
- `POST /api/v1/ai/test` sends a one-word prompt so a wrong key or unreachable URL is caught before the first question; a provider failure answers `502 provider_error` with the provider's message.
- A real assistant loop over nine tools, each running with the signed-in user's identity: `list_apps`, `get_app`, `app_logs`, `list_deployments`, `deploy_app`, `restart_app`, `stop_app`, `list_jobs`, and `run_job`. Deploy and restart therefore obey the same ownership checks and the organization's `deploy_disabled` / `max_running_apps` / `allowed_runtimes` policies.
- The chat panel shows the tools used for each answer, with the raw tool result expandable, and the assistant can reply in the user's language. Every conversation is audited as `ai.chat` with provider, model, and tool names.
- Two wire adapters: OpenAI-compatible (`/chat/completions`) covers eight presets, and Anthropic's Messages API (`/v1/messages`) covers Claude, including its tool-use blocks.

### Changed
- `GET /api/v1/ai` now lists provider presets and the tool registry instead of the decorative "approved actions" catalogue; `/api/v1/ai/actions` is gone. Settings live at `GET|PUT|DELETE /api/v1/ai/settings`, and the conversation at `POST /api/v1/ai/chat`.
- The sidebar entry is now "Assistant" and opens the setup-plus-chat page instead of a placeholder.

## [0.4.0] - 2026-12-12

### Added
- Per-organization policy overrides (migration `0008_policy_overrides`): `deploy_disabled` (pause every deploy in the organization), `max_running_apps` (cap concurrent apps, 0 = no limit), and `allowed_runtimes` (only deploy detected runtimes on the list). `PUT`/`PATCH /api/v1/policies/{key}` stores an override, `DELETE` drops it, and every change is written to the audit log as `policy.update` / `policy.reset`.
- Enforcement is real, not a form: deploy, restart, redeploy, and rollback answer `403 policy_denied` with the reason when the organization's policy refuses; a runtime the detector reports as `unknown` is never guessed into a denial.
- The Policies page splits into organization policies (with a checkbox, a number input, or runtime checkboxes, Save, and Reset) and the daemon guardrails that stay read-only.

### Changed
- `app.Service` gained `SetPolicyGuard`; the guard runs before a deploy or restart and counts running apps per organization. The deployment handler checks the same guard for rollback and redeploy, so the background pipeline cannot bypass a paused organization.

## [0.3.0] - 2026-12-12

### Added
- An Events feed that merges three sources into one chronological list: audit actions (scoped to the caller), deployments across the caller's apps, and background job runs. Each row carries a severity, the source, a link to the detail page, and the last line of output; `GET /api/v1/events?kind=&severity=&limit=` filters it.
- A Services page that reports the daemon's own workers instead of a fake process list: uptime, goroutines, version, scheduler schedules enabled and next due, active log tailers, connected WebSocket clients, and notification channels enabled. `GET /api/v1/system/services`, refreshed every 15 seconds.
- A Policies page listing the guardrails the daemon really enforces — login throttle (5 failures per 5 minutes), session TTL, WebSocket origin, disk thresholds, one schedule per job kind, minimum job interval, run-history page size, backup retention, offline-only restore, secrets at rest, tenant isolation, auto-migrate, and the process runner. `GET /api/v1/policies`; values come from config and from the constants the code uses, so the page cannot claim a rule the daemon does not run.
- The sidebar version label now comes from `GET /api/v1/system/info` instead of a hardcoded `v0.1`.

### Changed
- `job.Service` exposes `Stats` and `RecentRuns` so the Services page and the event feed use one query each instead of loading every run.

## [0.2.0] - 2026-12-12

### Added
- A Settings page with real data instead of four placeholder cards: the profile (display name, email, organizations and role), a password change form, the sessions attached to the account with client label, address, open and expiry time, and a read-only Node card (version, mode, Go version, platform, uptime, port, data directory, database path, process runner, session TTL, disk thresholds).
- `GET` and `PATCH /api/v1/settings/profile`, `POST /api/v1/settings/password`, `GET` and `DELETE /api/v1/settings/sessions`, `DELETE /api/v1/settings/sessions/{id}`, and `GET /api/v1/system/info`.
- Migration `0007_session_context` adds `ip` and `user_agent` to `sessions`, so a session list can name the device that opened it; logins recorded them from this release on (older rows show "Unknown client").
- The panel's session list marks the caller's own session, lets one session be signed out, and offers "Sign out others".

### Changed
- Changing the password now signs out every other session; the session that made the change keeps working, so the panel does not bounce to login.
- The request context carries the session token, which lets handlers tell the caller's session apart without trusting anything in the request body.

## [0.1.0] - 2026-12-12

First tagged release. The daemon, panel, migrations 0001–0006 and the CLI flags below ship as one binary.

### Added
- Live log streaming on the app detail page, including an in-page live log panel with connection state.
- App lifecycle hooks that attach and detach the log streamer when apps are started or removed.
- WebSocket routing safeguards so log upgrades remain compatible with request logging middleware.
- Regression coverage for WebSocket-capable routing and app lifecycle integration.
- AI orchestration scaffold with a protected `/api/v1/ai` endpoint, safe action registry, and audit logging.
- Database management API and UI for listing, provisioning, and lifecycle control of database instances, with real daemon-backed provisioning via the process runner/service manager.
- Regression coverage for public Git-based app deploys, including clone, runtime detection, and short-lived process failure handling.
- Deployment service and `/api/v1/deployments` routes: list history per app, roll back to the prior successful deployment, redeploy the latest version, and read a single deployment.
- Domain bindings (`internal/domains`) with validation, repository access, and `/api/v1/domains` routes.
- Project CRUD scoped to an organization (`internal/projects`) with `/api/v1/projects` routes.
- Installer package (`internal/install`) that renders a systemd unit, plus `scripts/install.sh` for a first-run setup.
- SSL certificate tracking: `internal/ssl` now persists certificates and drives issue/renew instead of returning stubs, with `/api/v1/ssl/*` routes wired in the daemon.
- Background job scheduler (`internal/job`, migration `0004_jobs`): jobs and runs are persisted, a ticker executes what is due, and each run stores its output and error. `/api/v1/jobs` lists and creates jobs, `PATCH /api/v1/jobs/{id}` toggles one, `POST /api/v1/jobs/{id}/run` runs it now, and `GET /api/v1/jobs/{id}/runs` returns the history.
- Two built-in job kinds: `log_retention` deletes log files older than 14 days under the data directory and reports what it freed, and `certificate_check` lists certificates expiring within 30 days. Both are created on first boot if they do not exist yet.
- Backups (`internal/backup`, migration `0005_backups`): `POST /api/v1/backups` snapshots the database through SQLite (`VACUUM INTO`, consistent while the daemon writes) or packs the whole data directory into a gzipped tar with a fresh database snapshot inside. `GET /api/v1/backups` lists archives, `GET /api/v1/backups/{id}/download` streams one, and `DELETE` removes the row and the file. Files are written `0600`, names stay unique when two backups land in the same second, and the newest seven are kept.
- A `backup` job kind, scheduled daily by default, takes a database backup and reports its filename and size.
- `razad-daemon -restore <file>` restores a `.db` snapshot or a `.tar.gz` data archive with the daemon stopped: it runs `PRAGMA integrity_check` first and copies the current database to `razad.db.pre-restore-<stamp>` before replacing anything.
- A `Backups` page in the panel lists archives with kind, size, time, and status, takes a backup of either kind, downloads one with the auth token attached, and deletes one.
- A `Jobs` page in the panel: each job shows its kind, interval, state, last and next run, with run-now, pause/resume, delete, and an expandable run history. The create form only offers kinds that do not have a schedule yet, because the daemon keeps one schedule per kind.
- Notification channels (`internal/notification`, migration `0006_notifications`): webhook, Slack, and Discord destinations that receive a message when a background job fails. The URL is encrypted at rest and only `scheme://host/…` is ever returned to the panel. `/api/v1/notifications` lists and creates channels, `PATCH` pauses one, `POST /api/v1/notifications/{id}/test` sends a test message, and every delivery records its HTTP status.
- A `Notifications` page in the panel lists channels with their masked URL, subscription, last delivery status, and actions to send a test, pause, or delete one.
- Disk capacity checks: `GET /api/v1/system/disk` reports the volume holding the data directory (percent used, free and total bytes, thresholds) plus the size of the database, the backups and the whole data directory. An hourly `disk_check` job reports the same numbers in the run history.
- A `disk_warning` notification event fires when usage crosses the warn (default 80%) or critical (default 90%) threshold and when it drops back down — one message per level transition, so a full disk does not notify every hour. Thresholds are configurable with `RAZAD_DISK_WARN_PERCENT` and `RAZAD_DISK_CRIT_PERCENT`; a warn threshold above or equal to crit is rejected at startup.
- The Backups page shows a capacity card with a usage bar, the three sizes, and a hint when the volume is nearly full.
- Deployments and audit are now real pages instead of empty states: `GET /api/v1/deployments` without `app_id` returns the newest deployments across every app the caller can see (with `app_name`), and the panel lists them with status counts, a status filter, expandable logs, and a rollback action. The Audit Log page reads `/api/v1/audit/events` with action and entity filters, a row limit, and expandable metadata.
- Deployment reads are scoped: listing, fetching, and rolling back a deployment from another organization answers `404` instead of leaking the history.
- The application detail page now has a rollback action per deployment, a Remove button per environment variable, and a Live logs panel that opens with the last 200 lines already in place instead of an empty box.
- `GET /api/v1/apps/{id}/logs?lines=200` returns the tail of the process log file for an app the caller can see, so a page opened after the process started is not blank.
- `razad-daemon -version` prints the build version injected with `-ldflags`; a plain `go build` reports `dev`.

### Changed
- Login is throttled: five wrong passwords for one client address and account within five minutes now answer `429` with `Retry-After`, and a successful login clears the counter. The key ignores `X-Forwarded-For`, which is spoofable.
- The WebSocket handshake rejects cross-origin requests: same host and scheme pass (scheme read from `X-Forwarded-Proto` behind a proxy), as do non-browser clients without an `Origin` header, and `RAZAD_ALLOWED_ORIGINS` lists extra origins such as a dev panel on `http://localhost:5173`.
- Deploy failures now emit a `deploy_failed` event to notification channels, and a channel can subscribe to several events (job failures, deploy failures).
- `npm run build` rewrites the tracked `web/build/.placeholder` after `vite build`, so building the panel no longer leaves a deleted file in `git status`.
- Run history is now a proper listing: `GET /api/v1/jobs/{id}/runs` accepts `status`, `since`, `limit`, and `offset`, and answers `{runs, total, limit, offset}` so the panel can show "11–20 of 63" without a second call. The Jobs page gained status, period, and rows-per-page controls plus a Previous/Next pager; changing a filter returns to page one.
- The panel's API client supports `PATCH` and treats an empty `204` response as success instead of throwing on `.json()`.
- The active organization is resolved per request: `X-Org-Id` when the user is a member, otherwise the user's first organization. Before this, project and domain handlers always answered `missing_org` because nothing populated the request context.
- Database instances store passwords and connection strings in `*_encrypted` columns; encryption and decryption happen in the service layer, so plaintext credentials no longer sit in the table.
- Backend startup wires the observability log streamer into the app service.
- Backend startup now also wires the AI and database handlers into the main router.
- App deploys now clone Git sources into the app workspace, execute commands through `/bin/sh -lc`, infer runtime defaults when `start_cmd` is omitted, run build/install steps before launch, and only report success after the process stays alive past initial verification.

### Fixed
- A rollback now actually deploys: previously it only inserted a `pending` row that nothing ever ran. The deployments adapter starts the app pipeline in the background with a 15-minute bound, using the same deployment row, so the status moves through running and success.
- The local process runner starts each app in its own process group and signals the whole group on stop, so a restart really releases the port. Before this, the child `node` process survived, held the port, and the next deploy failed with `start verification: process not running`.
- The daemon binds the port before it logs `listening` or starts the scheduler. A second instance now exits `1` with `cannot listen … another razad daemon may own this port`, instead of announcing a listener it does not have and briefly running a second scheduler over the same data directory.
- A backup against an unwritable directory now fails in milliseconds with `directory … is not writable` instead of holding the request for minutes, and the SQLite snapshot respects the caller's context.
- Scheduling a second job for a kind that already has one now answers `409 job_exists` instead of failing on the database's unique index, and the panel hides such kinds from the form.
- Rollback now only considers deployments older than the one being rolled back; the previous adapter could pick a newer successful deployment when the reference was not the latest.
- Dashboard system health now sends the stored bearer token when calling `/api/v1/health/stats`, fixing post-login 401s in local dev and browser sessions.
- App creation now auto-resolves or bootstraps a personal default workspace for users who do not yet belong to any organization/project, avoiding `sql: no rows in result set` / `403` failures on first app creation.
- App detail page now connects to the backend WebSocket origin during local development so live logs work from Vite dev servers.
- App processes no longer die when the HTTP request that started them finishes: the local runner detaches the command from the request context. Before this, a restart logged `process started` and immediately `process exited … signal: killed`.
- Success and error messages on the app detail page survive the refresh that follows an action.

### Verified
- `go test github.com/razad/razad/... -count=1 -short`
- `npm run check`
- `npm run build`
- Browser smoke test: login → open AI page / databases page → submit safe action / provision database

[0.16.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.16.0
[0.15.1]: https://github.com/halimdirgantara/razad/releases/tag/v0.15.1
[0.15.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.15.0
[0.14.1]: https://github.com/halimdirgantara/razad/releases/tag/v0.14.1
[0.14.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.14.0
[0.13.2]: https://github.com/halimdirgantara/razad/releases/tag/v0.13.2
[0.13.1]: https://github.com/halimdirgantara/razad/releases/tag/v0.13.1
[0.13.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.13.0
[0.12.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.12.0
[0.11.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.11.0
[0.10.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.10.0
[0.9.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.9.0
[0.8.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.8.0
[0.7.1]: https://github.com/halimdirgantara/razad/releases/tag/v0.7.1
[0.7.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.7.0
[0.6.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.6.0
[0.5.2]: https://github.com/halimdirgantara/razad/releases/tag/v0.5.2
[0.5.1]: https://github.com/halimdirgantara/razad/releases/tag/v0.5.1
[0.5.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.5.0
[0.4.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.4.0
[0.3.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.3.0
[0.2.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.2.0
[0.1.0]: https://github.com/halimdirgantara/razad/releases/tag/v0.1.0
