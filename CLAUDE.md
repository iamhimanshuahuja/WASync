# CLAUDE.md – working on WASync

Read `docs/ARCHITECTURE.md` first. Requirements: `docs/PRODUCT_REQUIREMENTS.md`. Plan and acceptance status: `docs/ROADMAP.md`.

## Commands

```bash
# Go (apps/local-app)
cd apps/local-app && go vet ./... && go test -race ./...
go test -tags notray ./...                 # headless
GOOS=windows go build -ldflags "-H=windowsgui" ./cmd/wasync   # cross-compile check (tray works without CGO on Windows)
# macOS with tray needs CGO -> build on macOS. `-tags notray` cross-compiles anywhere.

# UI (apps/web)
npm ci
npm run build:local-ui                     # -> apps/local-app/internal/webui/dist/app (embedded)
npm run typecheck

# Run locally without tray/browser, then open the dev UI
make dev                                   # data in apps/local-app/.devdata
npm run dev -w apps/web                    # proxies /api and /auth to 127.0.0.1:18765

# Supabase schema + quota tests (needs Postgres)
scripts/test-supabase.sh
```

## Non-negotiable rules

1. **Never resend a message whose outcome is unknown.** Write `sending` before the WAHA call; on start-up `sending` → `unknown`. Only provable non-delivery (dial error, DNS, 429) may go back to `pending`. Contract: `packages/api-contracts/schemas/message-status.md`.
2. **The browser is only a view.** No campaign logic in React timers, service workers or localStorage.
3. **Bind, don't probe.** Never check a port and release it; bind directly, fall back to port 0.
4. **Port change = bind new first, persist after, drain old.** Never touch the worker.
5. **Loopback only.** Don't add CORS, don't weaken Host/Origin/CSRF checks, don't log launch URLs.
6. **Secrets live in the OS keychain** (`internal/credentials`). Never in settings.json, SQLite, API responses or logs.
7. **Data dir ≠ install dir.** Migrations are append-only (`apps/local-app/migrations/NNNN_name.sql`); never edit a released one.
8. **One owner per campaign** (`mode` local|cloud).
9. **Open-core boundary:** code under `apps/local-app`, `apps/web` (desktop target) and `packages/` must not import or require cloud-only code or credentials.
10. Contracts change in `packages/api-contracts` first; keep `internal/config/contract_test.go` green.

## Conventions

- Go: stdlib `net/http` routing (Go 1.22+ patterns), `log/slog`, pure-Go SQLite (`modernc.org/sqlite`), one DB connection.
- Timestamps: unix milliseconds UTC in SQLite.
- UI: Tailwind v4 tokens in `src/index.css`, shadcn-style components in `src/components/ui`, all data access through `src/lib/api.ts` `Backend`.
- Tests next to code; end-to-end app tests in `internal/app/app_test.go` drive the real server like a browser.
