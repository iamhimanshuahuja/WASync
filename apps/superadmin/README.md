# Superadmin portal (commercial)

React + Supabase app for WASync operators: users, workspaces and members, plans, licenses (with quota
overrides), device activation codes and revocation, usage, and the audit log.

- Sign-in: Supabase Auth (email + password). Only users listed in `public.superadmins` get in.
- Data: every read and write goes through the `admin` edge function (`supabase/functions/admin`), which checks
  the caller is a superadmin, uses the service role, and writes `audit_log` for every change.
- Devices: the portal issues a one-time activation code (shown once, only its SHA-256 is stored). The customer
  enters it in the desktop app under *Server settings → License*; the app calls `activate-device` and keeps the
  returned device token in the OS keychain.

## Run locally

```bash
scripts/dev-supabase.sh                 # local Supabase in Docker + superadmin login + .env.local
supabase functions serve                # admin, activate-device, reserve-quota, settle-quota
npm run dev -w apps/superadmin          # http://127.0.0.1:5174
```

Default login: `admin@wasync.local` / `wasync-admin-123` (override with `ADMIN_EMAIL` / `ADMIN_PASSWORD`).
Point the desktop app at `http://127.0.0.1:54321/functions/v1` in *Server settings → License*.

## Production

Build with `VITE_SUPABASE_URL` and `VITE_SUPABASE_ANON_KEY`, deploy `apps/superadmin/dist` (see `netlify.toml`),
set `ADMIN_ALLOWED_ORIGINS` on the `admin` function to the portal's origin, and add the first operator with
`insert into public.superadmins (user_id) values ('<auth user id>');`.
