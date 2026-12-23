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
app from the same origin (`WASYNC_WEB_DIR`) needs none.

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

## Public API (`/api/v1`) and API tokens

Customers' own software calls `/api/v1` with a workspace API token. The
contract is `public-api.json` (OpenAPI 3.1); a Go test fails if it and the
served routes differ. The web app shows it with Swagger UI under **API**
(`/developers/docs`), next to token management and a step-by-step guide.

- **Auth:** `Authorization: Bearer wsk_...`. The token decides the workspace.
  Only its SHA-256 is stored; the token is returned once, on creation. It acts
  for the member who created it and stops working when it is revoked, expires,
  the member leaves the workspace, or the plan loses the web app. It is looked
  up on every request, so revoking takes effect at once.
- **Access:** `read` (GET only) or `full`. Tokens work only on `/api/v1`: they
  can't manage tokens or the WhatsApp link, and sign-in sessions don't work there.
- **Limits:** 120 requests a minute per token (burst 30), then `429` with
  `Retry-After`. Counted in memory per service instance.
- **Daily limit:** each token may queue 1,000 messages in 24 hours, recipients of
  campaigns it starts or schedules included, then `429`. Operators change it per
  workspace in `/admin` (`workspaces.api_daily_limit`; 0 = no sending).
- **Revoking** also cancels the token's waiting messages, cancels campaigns it
  started and unschedules drafts it scheduled. Blocking a user in `/admin`
  revokes their tokens; unblocking doesn't bring them back.
- **Allowed addresses:** a token can be limited to IP addresses or ranges.
  Requests from elsewhere get `403`, and the token shows the refused address.
  The caller's address is the last `X-Forwarded-For` entry, trusted only from a
  proxy on the same machine or private network.
- **Campaign pace:** the cloud API refuses `minDelayMs` below 3000, in the web app too.
- **Single messages:** `POST /api/v1/messages` queues a `cloud_messages` row
  without a campaign. The same worker sends it under the same status contract,
  quota, suppression list and "Pause all", ahead of campaign messages and
  followed by a 3 to 8 second pause. `Idempotency-Key` makes repeating a request
  safe: same key and message returns the original (200), same key and another
  message is refused (409). `phones` (up to 100) instead of `phone` queues the
  same text to each number in one transaction and returns `{messages, errors}`.

For the web app (sign-in session + workspace header):

| | |
|---|---|
| `GET /api/tokens` | Owners and admins see all tokens of the workspace, members their own |
| `POST /api/tokens` `{name, access, expiresAt?}` | `{token, secret}`; at most 25 active per workspace |
| `POST /api/tokens/{id}/revoke` | Can't be undone; repeating it is harmless |
| `GET /api/tokens/{id}/usage` | Last 30 days (UTC) by day and by endpoint |
| `GET /api/messages` | Single messages, newest first |

| `POST /api/tokens/{id}/allowed-ips` `{allowedIps}` | Replaces the list; empty = anywhere |

Creating and revoking a token, and changing its addresses, is written to `audit_log`.

Operators: `/admin/api` (`api_usage` action, `api_usage_overview()` in SQL)
shows API use per customer. It flags a spike (100 or more messages in 24 hours
and over 3 times the usual day), a token near its daily limit, over 20% failed,
many STOP replies, requests from an address that isn't allowed, and mostly
failing requests. `revoke_api_tokens` stops all tokens of a workspace.

## STOP replies

With `WASYNC_PUBLIC_URL` set, WASync adds a webhook to the workspace's WAHA
session: `POST /api/hooks/waha/{workspace}` for incoming messages, signed with a
key derived per workspace (`X-Webhook-Hmac`, SHA-512). A message that is only a
stop word (STOP, UNSUBSCRIBE, बंद करो, ...) from a number this workspace has
messaged adds it to `cloud_suppressions`; START removes it. Other text is
neither stored nor logged. If WhatsApp hides the sender's number and WAHA can't
look it up, the reply can't be applied and a warning is logged.

New sessions get the webhook when they are created by the web app. For an
existing one, `POST /api/opt-outs/automatic` adds it while nothing is being
sent; WAHA restarts the session for that. `GET /api/opt-outs` lists blocked
numbers; `POST /api/opt-outs/remove` allows one again unless the person replied
STOP. The desktop app keeps its own list and doesn't see these replies.
