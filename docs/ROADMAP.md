# WASync – Implementation Roadmap

## Phase 1 – Local app foundation ✅ (this commit)

Go launcher/server/worker, SQLite + migrations, port fallback and safe port change, single instance, local API security, persistent queue with crash recovery, WAHA client, Community/Cloud authorizers, 30-day retention, autostart, tray, embedded React UI (dashboard, campaigns, queue, Local Server Settings, about, exit confirmation), Supabase control-plane schema + quota functions, installers scripts, CI.

## Phase 2 – Ship-ready desktop app

- [ ] Run CI on Windows + macOS runners; fix platform issues found there
- [ ] Test installers by hand on real Windows 10/11 and macOS (Intel + Apple Silicon)
- [ ] Code signing (Windows certificate, Apple Developer ID + notarization secrets)
- [ ] Proper icon set (monochrome template icon for the macOS menu bar)
- [ ] Desktop notifications (campaign finished, queue paused)
- [x] CSV/TSV/XLSX import with column mapping (a numbers-only sheet works; extra columns become `{{city}}`-style variables, `{{attr.city}}` still works), pasted number lists, default country code
- [x] Scheduled campaigns: pick a start time in the wizard; the desktop app and the cloud worker start due drafts every 15 s (`campaigns/schedule_test.go`, `worker/schedule_test.go`)
- [ ] Contact & suppression management screens
- [ ] Per-message history view and CSV export
- [ ] WAHA webhook/ack polling → `delivery_events` (delivered/read)
- [x] Image attachments (JPEG/PNG/WebP ≤ 5 MB) via WAHA `sendImage`, message as caption; "Send test message" before starting
- [ ] Document attachments via WAHA `sendFile` (images and files may need WAHA Plus depending on the engine)
- [x] Device activation with a one-time code from the admin area → device token in keychain (Server settings → License)
- [ ] Optional: activate by signing in with Supabase in the browser instead of a code
- [x] Downloads page in the portal: publish builds per platform, share links (copy, WhatsApp, email), invite message with key
- [x] Step-by-step campaign flow (recipients → message with live preview → review, test, start) and live progress
- [ ] Update check against `application_versions`
- [ ] Merge the original "master prompt" requirements

## Phase 3 – Cloud web app (commercial)

- [x] Cloud API (same resources as local API) with Supabase auth and a workspace header (`apps/cloud-worker`, `packages/api-contracts/openapi/cloud-api.md`)
- [x] `cloud_*` workspace tables with member read access, shared quota via `reserve_quota_ws`/`settle_quota_ws` (`supabase/tests/cloud_test.sql`)
- [x] `CloudBackend` in `apps/web`: sign-in, password reset, workspace switcher, polling status, signed image links
- [x] Cloud worker with workspace leases (Go, reusing `pkg/{waha,importer,message}` over Postgres); tests for outcomes, recovery, leases across 4 workers, quota, pause
- [x] One-time WhatsApp setup in both apps: own WAHA session per workspace, QR code to link the phone, sending waits until linked
- [x] Two kinds of customers, set per plan: Desktop only, or Desktop + Web app (`plans.features.web_app`, enforced by the cloud API and `reserve_quota_ws`)
- [x] Public API (`/api/v1`) with workspace API tokens (usage, revoke), single messages, step-by-step guide and Swagger docs in the web app
- [x] API misuse protection: daily limits, allowed addresses, STOP replies, admin usage page with alerts
- [x] Docker image (web app + API + sender) and `deploy/cloud` Compose with Caddy HTTPS
- [ ] Deploy: Supabase project, server/domain (one web app for customers and admins)
- [ ] Optional cloud sync of desktop data with explicit consent
- [ ] Delivery/read receipts via WAHA webhooks for cloud campaigns

## Phase 4 – Admin area (commercial; `/admin` in the web app, superadmins only)

- [x] Operator sign-in (Supabase Auth, `superadmins` only)
- [x] Users (create, password reset, block, superadmin role), workspaces and members
- [x] Plans, licenses (assign, edit, suspend, renew period), per-license quota overrides
- [x] Devices: one-time activation codes, rename, revoke; usage chart; audit log
- [x] Service-role edge function (`supabase/functions/admin`) that always writes `audit_log`
- [x] Application versions management (Downloads page)
- [ ] Hosted deployment (Supabase + Ubuntu server, docs/DEPLOY.md) and MFA for operators

## Phase 5 – Open-source release (if chosen)

- [ ] Pick license(s) (`docs/OPEN_SOURCE.md`), add LICENSE, CONTRIBUTING, SECURITY.md
- [ ] Split or mark commercial directories
- [ ] Public issue templates, release automation

## Acceptance criteria status

| Criterion | Status | Evidence |
|---|---|---|
| Clicking the icon starts the local server | ✅ Linux | ran the binary; `app_test: TestLaunchOpensBrowser…` |
| Default browser opens automatically | ✅ (launcher calls OS opener) | `TestLaunchOpensBrowser…`; manual on Win/mac pending |
| No separate runtime needed | ✅ | single static Go binary, UI embedded, pure-Go SQLite (no CGO on Windows) |
| Local dashboard loads | ✅ | Playwright run against the real binary |
| Port conflict handled automatically | ✅ | `server: TestBindFallsBack…`, `app: TestPortConflictFallsBack`, real run with 18765 occupied |
| User can change preferred port | ✅ | `TestChangePortKeepsQueueAndSession`, Playwright 41915 → 18766 |
| Port change doesn't interrupt queue | ✅ | worker has no HTTP dependency; same test checks worker + session |
| Multiple clicks don't duplicate | ✅ | `instance` tests + real second launch exits 0, 1 process |
| Browser closure doesn't stop processing | ✅ | Playwright: browser closed, WAHA stub still received messages; `TestWorkerRunsWithoutAnyClient` |
| Campaign state survives restart | ✅ | `TestExitRequires…` restarts app; `TestCrashRecoveryDoesNotResendUnknown` |
| Tray controls work | ⚠️ code done, compiled for Windows; not run on a desktop | needs manual test |
| License expiry blocks sending | ✅ | `queue: TestLicenseExpired…`, `quota_test.sql` |
| Quota enforced across devices | ✅ (DB level) | `supabase/tests/quota_test.sql` (two devices, one quota) |
| 30-day cleanup | ✅ | `retention: TestRetention` |
| Local APIs protected | ✅ | `app: TestSecurity` (no session, rebinding, replay, cross-origin, CSRF, CORS, secret leak) |
| Windows & macOS installers built and tested | ❌ | scripts + CI job written; not run (no Windows/macOS machine here) |
