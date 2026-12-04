# WASync cloud service (commercial)

One Go binary that serves the **WASync web app** and its API, and sends
`mode = 'cloud'` campaigns so they keep going when every computer is off.

- **API**: the desktop API's paths and JSON (`/api/...`), authenticated with a
  Supabase access token and scoped to a workspace header. See
  `packages/api-contracts/openapi/cloud-api.md`.
- **Data**: the `cloud_*` tables in the Supabase Postgres
  (`supabase/migrations/20261204010000_cloud_workspace.sql`). Members can read
  their workspace's rows (RLS); all writes go through this service.
- **Sender**: workers lease one workspace at a time (`cloud_workspace_state`),
  so a workspace's WhatsApp number sends one message at a time with the
  campaign's delay, and two instances never send the same message. Same status
  contract as the desktop queue (`packages/api-contracts/schemas/message-status.md`):
  `sending` is written before the WAHA call, an interrupted send becomes
  `unknown` and is never resent. Quota is shared with the workspace's desktop
  devices (`reserve_quota_ws` / `settle_quota_ws`).
- **WhatsApp**: the workspace's WAHA connection set by an operator in the
  admin area of the web app (`workspace_waha`).
- **Reuses** `apps/local-app/pkg/{waha,importer,message}`; nothing from the
  desktop app depends on this directory (open-core boundary).

## Run locally against local Supabase

```bash
npm run build:cloud -w apps/web          # needs apps/web/.env.cloud.local with VITE_SUPABASE_URL / VITE_SUPABASE_ANON_KEY
cd apps/cloud-worker && go build -o bin/wasync-cloud ./cmd/wasync-cloud
DATABASE_URL=postgresql://postgres:postgres@127.0.0.1:54322/postgres \
SUPABASE_URL=http://127.0.0.1:54321 SUPABASE_ANON_KEY=<anon key from `supabase status`> \
WASYNC_MEDIA_SECRET=$(openssl rand -hex 32) WASYNC_WEB_DIR=../web/dist WASYNC_ADDR=127.0.0.1:8080 \
  bin/wasync-cloud
# open http://127.0.0.1:8080 and sign in with a user that is a member of a workspace
```

For UI work, `npm run dev:cloud -w apps/web` proxies `/api` to `127.0.0.1:8080`.

## Tests

Needs a Postgres where the user may create databases (each test gets a fresh
one with all migrations applied):

```bash
docker run -d --name wasync-pg -e POSTGRES_PASSWORD=pw -p 55439:5432 postgres:16
WASYNC_TEST_DATABASE_URL=postgres://postgres:pw@127.0.0.1:55439/postgres go test -race ./...
```

## Configuration

See the comment at the top of `cmd/wasync-cloud/main.go`. `WASYNC_ROLE=api` or
`worker` splits the API and the sender into separate processes if needed.

## Deploy

`Dockerfile` (build from the repo root) produces one small image with the web
app inside. `deploy/cloud/` has a Docker Compose file with Caddy for HTTPS.
