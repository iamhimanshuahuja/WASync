# WASync – Architecture

## 1. Decision: local browser-based app, not Electron

The earlier plan used an Electron desktop UI. It is replaced by:

- one **Go executable** = launcher + loopback HTTP server + queue worker + tray icon,
- a **React/Vite/TypeScript/Tailwind (shadcn-style)** UI compiled into that executable (`go:embed`),
- the user's **default browser** as the window.

### Conflicts with the previous architecture and how they were resolved

| Earlier assumption | Resolution |
|---|---|
| Electron main process runs the queue | Go worker in the same process as the HTTP server; the browser is only a view |
| Electron IPC for privileged actions | Authenticated local REST API + SSE (see §6) |
| Node/TS business logic shared desktop↔cloud | Not shared across languages. Shared **contracts** in `packages/api-contracts` (OpenAPI, JSON Schema, status rules) with tests on both sides |
| App window close = quit | Closing the browser never quits. Quit is only via tray **Exit** |
| Electron auto-updater | Tray "Check for Updates" (opens releases page today; `application_versions` table later) |
| Electron builder installers | Inno Setup (Windows), `.app` + DMG script (macOS) |

## 2. Repository layout

```
WASync/
  apps/
    local-app/            Go: launcher, server, worker, tray            [open core]
      cmd/wasync/         main()
      internal/
        app/              launch sequence + lifecycle (wires everything)
        server/           listener bind / fallback / safe rebind
        instance/         single-instance lock + activation
        security/         host/origin checks, launch tokens, sessions, CSRF, rate limit
        api/              REST + SSE handlers
        queue/            persistent worker
        campaigns/        contacts, lists, templates, campaign → queue rows
        waha/             WAHA client + error classification
        license/          Authorizer: Community (offline) | Cloud (Supabase)
        retention/        30-day cleanup
        config/           settings.json
        credentials/      OS keychain
        autostart/        start on login (registry / LaunchAgent / XDG)
        tray/             systray (build tag notray = headless)
        browser/          open default browser
        webui/            embedded UI (dist/app built by apps/web)
        appdirs/          OS data directory
      migrations/         SQLite migrations (embedded)
      assets/             icons
    web/                  React UI. --mode desktop → embedded in the desktop app;        [open core + commercial adapter]
                          --mode cloud → the web app for customers AND operators:
                          src/admin/ is the admin area (/admin, superadmins only, lazy
                          chunk, `admin` edge function) and never ships in the desktop build
    cloud-worker/         web app API + cloud sender (Go, Postgres, workspace leases)  [commercial]
  packages/
    api-contracts/        OpenAPI + JSON Schema + message-status contract              [open core]
    ui/                   shared shadcn-style components + design tokens (web)
    shared/ validation/   reserved
  supabase/               control-plane schema, RLS, quota functions, edge functions   [commercial]
  installers/{windows,macos}
  scripts/                test-supabase.sh
  docs/
```

The folder named in the original spec was `wa-campaign-manager/`; the product is now **WASync** and the repo is `WASync`.

## 3. Launch sequence (`internal/app.Start`)

1. Try the single-instance lock (`flock` / `LockFileEx` on `<data>/wasync.lock`; the OS frees it if the process dies).
2. If held by another process: read `instance.json` (port + secret), `POST /internal/activate` to it so it opens a fresh signed-in tab, exit 0.
3. Load `settings.json` (defaults merged for keys added in newer versions).
4. Open SQLite (WAL, `busy_timeout`, foreign keys).
5. Apply embedded migrations, each in a transaction.
6. Read preferred port.
7. `net.Listen` on it directly (no check-then-bind race).
8. If `EADDRINUSE` and auto-select is on, `net.Listen(":0")` and read the OS-assigned port. If auto-select is off, fail with a clear message.
9. Serve HTTP; write `instance.json` with the **actual** port.
10. Start the queue worker goroutine.
11. Licensing is enforced per message by the Authorizer (§9), not once at start-up.
12. `Recover()`: rows left in `sending` → `unknown` (never resent).
13. Poll `/api/health` until it answers.
14. Open the browser at `http://127.0.0.1:<actual>/auth/launch#t=<one-time token>` (skipped with `--autostart`).
15. Show the tray icon (main thread; required on macOS).

## 4. Port management

- Bind only to `127.0.0.1` (settings reject non-loopback hosts).
- Ports < 1024 rejected (no admin rights needed, ever).
- **Change port** (`POST /api/settings/port`): bind the new listener → only on success persist `preferredPort` → respond with the new URL → drain the old `http.Server` after 750 ms. If binding fails (409), nothing changes and the old URL keeps working.
- The session cookie is host-scoped (cookies ignore ports), so the browser continues signed-in at the new port.
- The queue worker has no dependency on the HTTP server, so a port change cannot lose or duplicate messages.
- Tray **Restart Local Server** closes and re-binds (falls back like start-up; re-binds the previous port if all else fails).

## 5. Queue (`internal/queue`)

SQLite is the only source of truth; the worker loops every 2 s (or immediately when nudged).

```
pending ──reserve quota──▶ sending ──WAHA──▶ sent
   ▲                          │          ├──▶ failed   (4xx, or 5 provable non-deliveries)
   └── NotSent (backoff) ◀────┘          └──▶ unknown  (timeout, 5xx, crash) — never auto-resent
pending ──▶ skipped (suppressed/opted out) | cancelled
```

- `sending` and the quota reservation id are written **before** the HTTP call.
- WAHA errors are classified (`internal/waha`): dial/DNS/429 = NotSent (safe retry), 4xx = Permanent, everything else = Unknown.
- After a failure the worker pings WAHA before touching another message, so an outage pauses the queue instead of burning retries. Labels: `waha_disconnected` vs `internet_disconnected` (probe to 1.1.1.1/8.8.8.8).
- Exponential backoff 5 s → 5 min; reset on success or empty queue.
- Pause all (persisted in `sync_state`), per-campaign pause/resume/cancel.
- Random delay between sends per campaign (`min_delay_ms`..`max_delay_ms`).
- Worker status is pushed to the UI over SSE (`/api/events`) and to the tray.

## 6. Local API security (`internal/security`)

| Threat | Control |
|---|---|
| Any website fetches `http://127.0.0.1:18765/api/...` | Session cookie required; no CORS headers, so responses are unreadable cross-origin |
| CSRF (form/fetch POST from another site) | `Origin` must equal `http://<Host>`; `X-WASync-CSRF` header must equal the session's token (obtainable only by a same-origin read) |
| Another localhost port (cookies are not port-isolated) | Same Origin + CSRF checks; the CSRF token is never in a cookie |
| DNS rebinding | `Host` must be `127.0.0.1`/`localhost`/`::1` **with the port the connection arrived on** |
| Launch token leakage | Token in URL fragment (never sent to the server or logged); single-use; 2-minute TTL; page strips it with `history.replaceState` |
| Session theft from DB | Only SHA-256 of the cookie is stored |
| Secrets in browser | WAHA key / device token only in OS keychain; API returns `wahaApiKeyConfigured: true/false` |
| Clickjacking / injection | CSP `default-src 'self'`, `frame-ancestors 'none'`, nosniff, no-referrer |
| Abuse | Token-bucket rate limit (30 rps, burst 120) |
| Instance activation abuse | `/internal/activate` requires the 256-bit secret from `instance.json` (file mode 0600) and rejects browser requests |

Known limits: a malicious program already running as the same OS user can read `instance.json` and the browser's cookies; that is outside the threat model of any desktop app.

## 7. Data locations

| OS | Data | Install |
|---|---|---|
| Windows | `%LOCALAPPDATA%\WASync` | `%LOCALAPPDATA%\Programs\WASync` (per-user) |
| macOS | `~/Library/Application Support/WASync` | `/Applications/WASync.app` |
| Linux (dev) | `$XDG_DATA_HOME/wasync` | anywhere |

Files: `settings.json`, `license.json` (cached plan details, no secrets), `wasync.db` (+WAL), `wasync.log` (rotates at 10 MB), `instance.json`, `wasync.lock`, `attachments/`. Override with `WASYNC_DATA_DIR`.

## 8. Cloud vs local separation

- **Supabase = control plane**: auth, workspaces, plans, licenses, devices, quota reservations, usage, app versions, superadmin + audit log. RLS on every table; quota functions are `security definer` and callable only by the service role via edge functions.
- **Local = data plane by default**: contacts, content and history stay in SQLite.
- Optional cloud sync requires `workspaces.cloud_sync = true` (explicit consent) – not built yet.
- **One owner per campaign**: `campaigns.mode` is `local` or `cloud`. The local worker only selects `mode='local'`; the cloud worker (`apps/cloud-worker`) only sends `cloud_campaigns` and leases one workspace at a time. The local API refuses to create `cloud` campaigns.

## 9. Licensing (`internal/license`)

`Authorizer` interface with two implementations:

- `Community` – no cloud URL configured. Always authorizes. Used by open-source builds.
- `Cloud` – calls `reserve-quota` / `settle-quota` edge functions with the device token. Errors map to `license_expired`, `quota_exhausted`, `device_not_active`, or unreachable (→ pause).

Activation: an operator generates a one-time license key in the admin area of the web app (`/admin`) (`device_activation_codes`, SHA-256 only). When a license server is configured (settings `cloudUrl` or the build-time `config.DefaultCloudURL`) and the computer isn't activated, the dashboard shows a popup asking for it, and the local API refuses to create/start campaigns (`403 license_required`). The app sends the key to `activate-device`; `activate_device()` checks the key, the active license and the plan's `max_devices` under a workspace row lock, creates the device and returns a fresh device token once, plus the device configuration. `license.Manager` stores the token in the OS keychain and refreshes the configuration from `device-config` on start and every 10 minutes: plan details (cached in `license.json`, no secrets) and the operator-managed WAHA connection (`workspace_waha`; URL/session to settings.json, API key to the keychain; the WAHA fields are then read-only locally). A revoked device is detected on the next check and the popup asks for a new key. A license's `quota_override` replaces the plan quota.

`reserve_quota` locks the license row (`FOR UPDATE`) so concurrent devices can't overspend, and is idempotent on `(workspace, idempotency_key)`; tested in `supabase/tests/quota_test.sql`.

**Open-core trade-off:** in an open-source local app anyone can compile it with the `Community` authorizer, so local license checks are a convenience, not DRM. Revenue protection must come from what only the cloud provides (cloud worker, web app, team features, hosted WAHA, support, signed builds). Decide this before publishing (see `docs/OPEN_SOURCE.md`).

## 10. Code sharing

- One React codebase (`apps/web`) with a `Backend` interface (`src/lib/api.ts`): `LocalBackend` (cookie + CSRF to the Go app) and `CloudBackend` (Supabase JWT to the cloud API). Pages only use the interface, which is how "everything manageable from the web app" is kept true.
- Go ↔ TS: contracts in `packages/api-contracts`; `internal/config/contract_test.go` fails if Go settings drift from the JSON Schema.
- `packages/ui` holds the components and tokens used by `apps/web` (shipped as source, compiled by each Vite build). `packages/shared|validation` are still reserved.

## 11. Lifecycle

| Event | Handling |
|---|---|
| Tray Exit / SIGTERM | Cancel worker context; an in-flight send finishes and its outcome is recorded (≤45 s); drain HTTP; WAL checkpoint; release lock |
| Crash / power loss | Lock freed by OS; on restart `sending` → `unknown` |
| Sleep / wake | Timers resume; worker continues; WAHA ping before next send |
| DB errors | Worker state `error` with detail; retries next tick |
| OS shutdown | SIGTERM path on macOS/Linux. Windows sends no signal to GUI apps: state is already persisted per transition, so the worst case is one `unknown` row |
