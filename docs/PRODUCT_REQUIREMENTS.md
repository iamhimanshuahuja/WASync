# WASync – Product Requirements

Status: v0.1 draft, 2026-12-03. Supersedes every earlier Electron-based desktop requirement.

> The original "master prompt" (full campaign, licensing, reporting and superadmin spec) has not been added to this repo yet. Sections marked **(needs master prompt)** use reasonable defaults and must be reconciled with it.

## 1. Product

WASync sends WhatsApp campaigns through the customer's own [WAHA](https://waha.devlike.pro/) server.

It ships in two forms that share one UI:

| | Desktop app (local) | Web app (cloud) |
|---|---|---|
| Runs on | Customer's Windows/macOS computer | Supabase + one server (cloud service, serves the web app) |
| UI | Browser at `http://127.0.0.1:<port>` served by the app | Browser at the hosted URL |
| Queue | Local Go worker + SQLite | Cloud worker + Postgres |
| Works when computer is off | No | Yes |
| Customer data | Stays on the computer by default | In the cloud workspace |
| Tier | Community (open-source candidate) + paid licensing | Paid |

**Every function must be manageable from the web app too.** The web app is the paid, more expansive tier: it adds cloud campaigns, team access, multi-device management and, for WASync operators, the admin area (`/admin` in the same web app). The desktop app must not have a feature the web app can't expose.

## 2. Open-core intent

The owner is considering open-sourcing WASync. Design for it now:

- `apps/local-app`, `apps/web` (local target) and `packages/*` must build and run with **no cloud account** (community edition: no quota, no license check).
- Cloud pieces (`apps/web` cloud target including its admin area, `apps/cloud-worker`, `supabase/`) are the commercial layer and depend on the open core, never the reverse.
- No secrets, customer names or internal URLs in the repo.
- The license file is **not chosen yet** (see `docs/OPEN_SOURCE.md`). Until it is, the repo stays private and "all rights reserved".

## 3. Desktop app behaviour (mandatory)

| User action | Behaviour |
|---|---|
| Double-click icon | Start local server, open browser |
| Click icon again | Open the running instance's dashboard; no second process |
| Close tab / whole browser / minimise | Processing continues |
| Restart browser | Can reconnect (session cookie lasts 30 days) |
| Internet or WAHA down | Queue pauses safely, resumes automatically |
| Restart computer | Queue state retained |
| Start on login enabled | App starts after OS login, without opening the browser |
| Preferred port busy | OS assigns another free port |
| Change port in settings | New listener bound first; old one drained; no queue impact |
| Exit from tray | Graceful stop; confirmation if campaigns are running |
| Computer off or asleep | Local processing stops (we never claim otherwise) |

Default config: `host 127.0.0.1, preferredPort 18765, autoSelectPort true, openBrowserOnLaunch true, backgroundProcessing true, startOnLogin false, desktopNotifications true`.

No Node.js, Python, Java, Go or database install is required from the customer. WAHA may need its own install or a remote server.

## 4. Local Server Settings screen

Editable: preferred port, auto port selection, open browser on launch, background processing, start on login, desktop notifications, WAHA URL/session/API key.
Displayed: active address, active port, preferred port, uptime, server status, worker status, version, edition, data folder, database path, retention window. Buttons to open and copy the active URL.

## 5. Tray / menu bar

Items: Open Dashboard, View Queue Status, Pause All Campaigns, Resume Campaigns, Server Settings, Restart Local Server, Check for Updates, About, Exit Application.
Status line: Running, Processing campaign, Paused, WAHA disconnected, Internet disconnected, License expired, Quota exhausted, Device not activated, Error.

## 6. Campaigns **(needs master prompt for full detail)**

- Contacts (E.164), lists, templates with `{{name}}` and one variable per spreadsheet column (`{{city}}`, `{{due_amount}}`; `{{attr.key}}` also works).
- Campaigns can start now or be scheduled for a later date and time.
- Consent: every import records how contacts opted in. Opted-out contacts and suppressed numbers are skipped.
- Campaign lifecycle: draft → running ⇄ paused → completed | cancelled.
- Random delay between messages (min/max per campaign) to stay within WhatsApp's usage norms.
- A campaign runs in exactly one mode, `local` or `cloud`, shown in the UI. Never both.
- Delivery-safety rule: a message whose outcome is unknown (crash mid-send, timeout, WAHA 5xx) is marked `unknown` and **never resent automatically**.
- Reports: per-campaign counts by status; per-message delivery events. **(needs master prompt)**
- Attachments, scheduling, A/B, reply handling: **(needs master prompt)**

## 7. Data

Local (SQLite, OS app-data folder, never the install folder): settings, contacts, lists, consent, suppressions, templates, campaigns, queue/history, delivery events, attachments, logs, sync state.
Message content is kept 30 days, then purged by an automatic cleanup that also removes temporary attachments.
Secrets (WAHA key, device token) live in the OS credential store.

Cloud (Supabase): users, workspaces, plans, licenses, devices, quota reservations, daily usage, feature entitlements, app versions, superadmin audit log.
Customer contacts and message content are **not** uploaded unless the workspace turns on cloud sync with explicit consent.

## 8. Licensing and quota

- Central authority: Supabase. Each send reserves 1 unit of quota first (`reserve_quota`), then settles it as `consumed` or `released`.
- Quota is shared across all devices of a workspace.
- Expired license or exhausted quota: new sends stop; queue and history are kept.
- License server unreachable: sending pauses (no offline grace by default) **(needs master prompt: grace period?)**.
- Community build (no cloud configured): no license or quota checks. Commercial builds will require activation (see ARCHITECTURE §9 for the trade-off).

## 9. Security

Loopback-only binding; Host-header validation (DNS rebinding); strict Origin checks; no CORS; session via single-use launch token in a URL fragment; CSRF header on mutations; rate limiting; strict CSP; secrets never sent to the browser; launch tokens never logged.

## 10. Packaging

Windows: GUI-subsystem exe (no console window), Inno Setup per-user installer, Start Menu + optional desktop shortcut, optional start on login, uninstaller.
macOS: universal `.app` (menu-bar only, no Dock icon), DMG, signing + notarization workflow.
Upgrades never touch the data folder.

## 11. Acceptance criteria

See `docs/ROADMAP.md` → "Acceptance criteria status" for the live checklist and test evidence.
