# WASync

Send WhatsApp campaigns through your own [WAHA](https://waha.devlike.pro/) server, from a desktop app that runs in your browser, or from the cloud.

- **Desktop app (Windows, macOS):** install, double-click, and WASync starts a private local server and opens `http://127.0.0.1:18765` in your default browser. Campaigns keep running after you close the browser. Your contacts and messages stay on your computer.
- **Web app (planned, paid):** the same interface in the cloud, with a cloud worker that keeps sending when your computer is off.

> Status: early development (phase 1 of `docs/ROADMAP.md`). Private repository; license not chosen yet (`docs/OPEN_SOURCE.md`).

## How it works

```
 ┌───────────── WASync.exe / WASync.app (one Go binary) ─────────────┐
 │  tray icon ─ launcher ─ HTTP server 127.0.0.1:<port> ─ queue worker │
 │                    │ embedded React UI           │ SQLite            │
 └────────────────────┼─────────────────────────────┼───────────────────┘
          default browser (just a view)        WAHA API ──▶ WhatsApp
                                              Supabase (license + quota)
```

## Develop

Requirements: Go (see `apps/local-app/go.mod`), Node 22.

```bash
npm ci
npm run build:local-ui
cd apps/local-app && go run ./cmd/wasync      # starts tray + opens browser
```

Tests: `make test` (Go + TypeScript), `make test-supabase` (needs Postgres).

### End to end with a local control plane (licensing + admin area)

Needs Docker and the Supabase CLI.

```bash
scripts/dev-supabase.sh               # local Supabase, plans, superadmin login admin@wasync.local / wasync-admin-123
supabase functions serve              # leave running
npm run dev:cloud -w apps/web         # web app; sign in as the superadmin and open /admin
                                      # (needs the cloud service on :8080, see apps/cloud-worker/README.md)
```

In the web app's admin area: create a user and a workspace, assign a license, set the WAHA connection, generate a license key.
Start the desktop app with the local license server (`"cloudUrl": "http://127.0.0.1:54321/functions/v1"` in its
`settings.json`, or `make build CLOUD_URL=...`); it asks for the key in a popup and then shows the plan.

Packaging: `make windows` + `installers/windows/wasync.iss` (Inno Setup); on macOS `make macos-arm64 macos-amd64 && installers/macos/build-app.sh`. CI builds both on demand.

Docs: [Requirements](docs/PRODUCT_REQUIREMENTS.md) · [Architecture](docs/ARCHITECTURE.md) · [Roadmap](docs/ROADMAP.md) · [Open-source plan](docs/OPEN_SOURCE.md)

## Deploy

Supabase, one Ubuntu server (systemd service + HTTPS), first admin and the desktop build: [docs/DEPLOY.md](docs/DEPLOY.md).

## Responsible use

WASync is not affiliated with WhatsApp or Meta. Only message people who opted in, honour opt-outs, and follow WhatsApp's terms. WASync records consent sources and skips suppressed numbers, but compliance is your responsibility.
