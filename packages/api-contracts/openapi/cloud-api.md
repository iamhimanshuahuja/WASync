# Cloud API (WASync web app)

Served by `apps/cloud-worker`. It exposes the **same paths and JSON shapes** as
the desktop API in `local-api.yaml` (`/api/status`, `/api/campaigns…`,
`/api/lists…`, `/api/templates`, `/api/import/parse`, `/api/attachments`,
`/api/test-message`, `/api/queue/pause|resume`, `/api/suppressions`), so the
React pages are shared. Differences:

| | Desktop (`LocalBackend`) | Cloud (`CloudBackend`) |
|---|---|---|
| Auth | loopback cookie session + `X-WASync-CSRF` | `Authorization: Bearer <Supabase access token>` |
| Scope | the one local database | `X-WASync-Workspace: <workspace uuid>`; caller must be a member (403 otherwise) |
| Live status | `GET /api/events` (SSE) | poll `GET /api/status` |
| Images in `<img>` | `/api/attachments/{id}` (cookie) | `/api/attachments/{id}?ws=<uuid>&mt=<mediaToken>`; `mediaToken` comes from `/api/status`, valid ≤ 12 h, bound to the workspace |
| Campaign `mode` | `local` (cloud is refused) | always `cloud` |
| Desktop-only | `/api/settings`, `/api/license`, `/api/app/exit`, … | not served |

Extra endpoint:

`GET /api/me` (bearer only, no workspace header) →
`{ "user": {id, email}, "workspaces": [{ id, name, role, wahaConnected, license: {status, planName, quota, used, expiresAt} | null }] }`

`GET /api/status` adds `"mediaToken"` and reports `"edition": "cloud"`.
Worker states are the desktop ones (`idle`, `processing`, `paused`,
`waha_disconnected`, `license_expired`, `quota_exhausted`, `error`).

CORS is allowed only for origins in `WASYNC_ALLOWED_ORIGINS`; serving the web
app from the same origin (`WASYNC_WEB_DIR`, or a Netlify `/api/*` proxy) needs none.

## Plan access: desktop only, or desktop + web app

Each plan has an access level, set on the portal's Plans page
(`plans.features.web_app`):

- **Desktop only** (default): the workspace uses the desktop app. `/api/me`
  lists the workspace with `"webApp": false`; every workspace-scoped call
  returns `403` ("desktop app only"), and `reserve_quota_ws` refuses cloud
  sends with `web_app_not_included`. The web app shows a "your plan uses the
  desktop app" screen with download links.
- **Desktop + Web app**: also the web app and cloud sending.

Desktop activation and sending work on both. Downgrading a plan stops cloud
campaigns from sending (they wait, nothing is lost) until it includes the web app again.

## WhatsApp setup (both apps)

`GET /api/whatsapp`, `POST /api/whatsapp/connect`, `GET /api/whatsapp/qr`,
`POST /api/whatsapp/logout` (see `local-api.yaml`). The operator sets only the
WAHA server for a workspace; the workspace's session name comes from
`workspace_waha_session()` (an operator-pinned name, else
`wasync-<workspace name or owner email>-<id>`). The shared `default` session is
never used for this. Both workers check the session is `WORKING` at least every
minute and wait (state `waha_disconnected`) instead of failing messages.

## Scheduled campaigns (both apps)

`POST /api/campaigns` accepts `scheduledAt` (unix ms, must be in the future).
The campaign stays a `draft` until then; `POST /api/campaigns/{id}/schedule`
with `{"scheduledAt": ms}` or `{"scheduledAt": null}` changes or removes the
time, `start` starts it now and `cancel` drops it. The desktop app checks every
15 seconds while it runs (a campaign due while the computer was off starts when
WASync opens); the cloud worker checks every 15 seconds and several workers
starting the same campaign is safe (row lock + draft check). A due campaign
whose list is empty is not started: its schedule is cleared and
`scheduleError` says why.

## Message variables

`{{name}}` is the contact's name. Every other spreadsheet column is available
as `{{<column>}}`, the header lower-cased with spaces and symbols turned into
`_` (`Due Amount` → `{{due_amount}}`; `{{Due Amount}}` also works). The older
`{{attr.<column>}}` form still works. Unknown variables render empty.
