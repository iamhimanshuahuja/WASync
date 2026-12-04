# Superadmin portal (commercial)

React + Supabase app for WASync operators: users, workspaces and members, plans, licenses (with quota
overrides), device activation codes and revocation, usage, and the audit log.

- Sign-in: Supabase Auth (email + password). Only users listed in `public.superadmins` get in.
- Data: every read and write goes through the `admin` edge function (`supabase/functions/admin`), which checks
  the caller is a superadmin, uses the service role, and writes `audit_log` for every change.
- License keys: the portal generates a long one-time key (`WASYNC-XXXXX-XXXXX-XXXXX-XXXXX-XXXXX`, ~124 bits,
  shown once, only its SHA-256 is stored). WASync asks for it in a popup on start; the app calls `activate-device`,
  keeps the returned device token in the OS keychain and shows the plan (quota, usage, period, expiry).
  Campaigns can't be created or started until the computer is activated.
- WAHA: operators set each workspace's WAHA URL, session and API key. Activated apps receive it from
  `device-config` (on activation, on start and every 10 minutes), store the key in the keychain, and lock the
  WAHA fields in Server settings.
- Downloads: publish app builds (upload to the public `downloads` Storage bucket, or link a GitHub release) and
  share the newest link per platform by copy, WhatsApp or email. After generating a license key, the workspace
  page offers a ready-to-send message with the download link and the key.

## Run locally

```bash
scripts/dev-supabase.sh                 # local Supabase in Docker + superadmin login + .env.local
supabase functions serve                # admin, activate-device, reserve-quota, settle-quota
npm run dev -w apps/superadmin          # http://127.0.0.1:5174
```

Default login: `admin@wasync.local` / `wasync-admin-123` (override with `ADMIN_EMAIL` / `ADMIN_PASSWORD`).
For a local desktop build, set `"cloudUrl": "http://127.0.0.1:54321/functions/v1"` in its `settings.json` (or enter
it in the activation popup). Release builds get it with `make build CLOUD_URL=...` / `make windows CLOUD_URL=...`. The license
server must be `https://` for anyone else's computer (plain http is accepted only on loopback).

## Production

Build with `VITE_SUPABASE_URL` and `VITE_SUPABASE_ANON_KEY`, deploy `apps/superadmin/dist` (see `netlify.toml`),
set `ADMIN_ALLOWED_ORIGINS` on the `admin` function to the portal's origin, and add the first operator with
`insert into public.superadmins (user_id) values ('<auth user id>');`.
