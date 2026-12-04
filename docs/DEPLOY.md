# Deploying WASync

WASync has two parts:

| Part | What it is | Where it runs |
|---|---|---|
| Desktop app | One file (`WASync.exe` on Windows), UI and database inside | The customer's computer |
| Web app | Customers' campaigns plus the admin area at `/admin` (superadmins only) | Netlify (pages) + one server (API and sender) |

Both use one **Supabase** project (sign-in, workspaces, plans, licenses, quota)
and your **WAHA** server (WhatsApp).

Netlify can only host the pages. Campaigns are sent by the cloud service
(`apps/cloud-worker`), which must run all the time on a server, ideally the one
that runs WAHA. That server can also serve the pages itself, so Netlify is
optional.

Order: Supabase → cloud service → Netlify (or skip it) → first admin → desktop build.

---

## 1. Supabase

1. Create a project at https://supabase.com (region **Mumbai / ap-south-1**).
2. On your computer, in this repository:

   ```bash
   supabase login
   supabase link --project-ref <project-ref>
   supabase db push                                   # all tables, functions, RLS, storage bucket
   supabase functions deploy admin
   supabase functions deploy activate-device --no-verify-jwt
   supabase functions deploy device-config --no-verify-jwt
   supabase functions deploy reserve-quota --no-verify-jwt
   supabase functions deploy settle-quota --no-verify-jwt
   ```

3. Function secret, so only your web app may call the admin functions:

   ```bash
   supabase secrets set ADMIN_ALLOWED_ORIGINS=https://app.example.com
   ```

   (`SUPABASE_URL` and `SUPABASE_SERVICE_ROLE_KEY` are provided to functions automatically.)

4. **Authentication → URL configuration**: set *Site URL* to the web app
   address (e.g. `https://app.example.com`) and add it under *Redirect URLs*,
   so password-reset links open the web app.
5. **Authentication → Providers → Email**: turn off public sign-ups. Admins
   create users from `/admin`.
6. Note these values for the next steps (Project Settings):
   - Project URL: `https://<ref>.supabase.co`
   - `anon` public key
   - Database connection string, **Session pooler**, port 5432

## 2. Cloud service (server)

On a Linux server with Docker (e.g. next to WAHA). Point a DNS name (e.g.
`app.example.com`) at it if it serves the pages, or `api.example.com` if
Netlify does.

```bash
git clone https://github.com/iamhimanshuahuja/WASync.git && cd WASync
docker build -f apps/cloud-worker/Dockerfile \
  --build-arg VITE_SUPABASE_URL=https://<ref>.supabase.co \
  --build-arg VITE_SUPABASE_ANON_KEY=<anon key> \
  -t wasync-cloud .
cd deploy/cloud
cp .env.example .env      # fill in, see below
docker compose up -d      # Caddy gets the HTTPS certificate automatically
```

`.env`:

| Variable | Value |
|---|---|
| `WASYNC_DOMAIN` | the server's DNS name (`app.example.com`, or `api.example.com` with Netlify) |
| `DATABASE_URL` | Supabase session pooler connection string |
| `SUPABASE_URL`, `SUPABASE_ANON_KEY` | from step 1.6 |
| `WASYNC_MEDIA_SECRET` | `openssl rand -hex 32`, keep it unchanged |
| `WASYNC_TIMEZONE` | `Asia/Kolkata` |
| `WASYNC_ALLOWED_ORIGINS` | only with Netlify: `https://app.example.com` |

Check: `https://<WASYNC_DOMAIN>/api/health` answers `{"status":"ok"}`, and `docker compose logs wasync`
shows `worker started`.

Run only **one** copy of the service per database at first. Several are safe
(workspaces are leased), but one is enough.

## 3. Netlify (optional)

Skip this if the server above serves the pages (`app.example.com` → server).

1. New site from Git → this repository. Leave **Base directory** empty: the
   root `netlify.toml` builds `apps/web` (`npm run build:web`) and publishes
   `apps/web/dist` with the SPA redirect.
2. Environment variables:
   - `VITE_SUPABASE_URL` = `https://<ref>.supabase.co`
   - `VITE_SUPABASE_ANON_KEY` = anon key
   - `VITE_CLOUD_API_URL` = `https://api.example.com` (the server from step 2)
3. Custom domain `app.example.com`. On the server set
   `WASYNC_ALLOWED_ORIGINS=https://app.example.com` and restart
   (`docker compose up -d`).

## 4. First admin

1. Supabase → Authentication → Users → **Add user** (your email, a password,
   *auto confirm*).
2. Supabase → SQL editor:

   ```sql
   insert into public.superadmins(user_id)
   select id from auth.users where email = 'you@example.com';
   ```

3. Sign in to the web app. You land on `/admin`. From there: create plans,
   users and workspaces, assign a license (choose *Desktop only* or
   *Desktop + Web app*), set the workspace's WAHA server, and generate license
   keys for desktop computers.

The customer then signs in to the same web app (if the plan includes it),
opens **WhatsApp** and scans the QR code once. The same link works in the
desktop app too.

## 5. Desktop app build

The license server address is built into the app:

```bash
make windows CLOUD_URL=https://<ref>.supabase.co/functions/v1 VERSION=1.0.0
# -> dist/windows/WASync.exe
```

macOS builds need a Mac (`make macos-arm64`, `make macos-amd64`). The
installer scripts are in `installers/`.

Then publish the file in `/admin` → **Downloads** (upload it or paste a link).
Customers see it on the download page and in the invite message.

## Checklist

- [ ] `supabase db push` and the five functions deployed
- [ ] `ADMIN_ALLOWED_ORIGINS`, Site URL and redirect URL set; sign-ups off
- [ ] Cloud service running, `/api/health` OK, HTTPS works
- [ ] Netlify variables set (if used) and `WASYNC_ALLOWED_ORIGINS` on the server
- [ ] First superadmin can open `/admin`
- [ ] A test workspace: license, WAHA server, QR scanned, test message to your own number
- [ ] Desktop build with `CLOUD_URL`, published in Downloads, license key activates it
