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
