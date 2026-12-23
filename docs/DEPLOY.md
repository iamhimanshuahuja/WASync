# Deploying WASync

WASync has two parts:

| Part | What it is | Where it runs |
|---|---|---|
| Desktop app | One file (`WASync.exe` on Windows), UI and database inside | The customer's computer |
| Web app | Customers' campaigns plus the admin area at `/admin` (superadmins only) | One Ubuntu server, e.g. the one running WAHA |

Two things to deploy:

1. **Supabase**: sign-in, workspaces, plans, licenses, quota, desktop downloads.
2. **The WASync service** on an Ubuntu server: serves the web app pages and sends
   cloud campaigns. It is one program (`wasync-cloud`) run by systemd, behind
   HTTPS on one domain, e.g. `app.example.com`.

Order: Supabase → Ubuntu server → first admin → desktop build.

---

## 1. Supabase

1. Create a project at https://supabase.com (region **Mumbai / ap-south-1**).
2. On your computer, in this repository:

   ```bash
   supabase login
   supabase link --project-ref <project-ref>
   supabase db push                                   # tables, functions, RLS, storage bucket
   supabase functions deploy admin
   supabase functions deploy activate-device --no-verify-jwt
   supabase functions deploy device-config --no-verify-jwt
   supabase functions deploy reserve-quota --no-verify-jwt
   supabase functions deploy settle-quota --no-verify-jwt
   supabase secrets set ADMIN_ALLOWED_ORIGINS=https://app.example.com
   ```

   (`SUPABASE_URL` and `SUPABASE_SERVICE_ROLE_KEY` are given to functions automatically.)

3. **Authentication → URL configuration**: *Site URL* = `https://app.example.com`,
   and add it under *Redirect URLs* (password-reset links open the web app).
4. **Authentication → Providers → Email**: turn off sign-ups. Admins create
   users from `/admin`.
5. Note for the next steps (Project Settings):
   - Project URL `https://<ref>.supabase.co`
   - `anon` public key
   - Database connection string, **Session pooler**, port 5432

## 2. Ubuntu server

DNS: point `app.example.com` (A record) at the server. Ports 80 and 443 must be
open. Tested on Ubuntu 24.04 (x86-64).

**On your computer** (needs Go and Node), build the package. The Supabase URL
and anon key are built into the web pages:

```bash
make cloud-linux VITE_SUPABASE_URL=https://<ref>.supabase.co VITE_SUPABASE_ANON_KEY=<anon key>
# -> dist/wasync-cloud-linux-amd64.tar.gz   (ARCH=arm64 for ARM servers)
scp dist/wasync-cloud-linux-amd64.tar.gz user@server:
```

**On the server:**

```bash
tar xzf wasync-cloud-linux-amd64.tar.gz && cd wasync-cloud
sudo ./install.sh app.example.com        # 1st run: creates /etc/wasync/wasync.env
sudo nano /etc/wasync/wasync.env         # DATABASE_URL, SUPABASE_URL, SUPABASE_ANON_KEY
sudo ./install.sh app.example.com        # 2nd run: starts the service + HTTPS
```

`install.sh`:
- creates a `wasync` system user and installs to `/opt/wasync` (program + pages);
- installs the systemd service `wasync-cloud` (starts on boot, restarts on failure,
  listens only on `127.0.0.1:8080`);
- installs **Caddy** and gets the HTTPS certificate for the domain automatically.

If the server already uses **nginx** on ports 80/443 (e.g. for another app), run
`sudo ./install.sh` without the domain (no Caddy), then use the included
`nginx.conf` as a site and `sudo certbot --nginx -d app.example.com`.

Useful commands:

```bash
systemctl status wasync-cloud
journalctl -u wasync-cloud -f            # logs ("worker started", sends)
curl http://127.0.0.1:8080/api/health    # {"status":"ok"}
```

**Upgrade:** first apply new database migrations from your computer (`supabase db push`;
the new program needs them, the old one keeps working with them) and
`supabase functions deploy admin`. Then build a new package, copy it, unpack, `sudo ./install.sh app.example.com`.
Settings in `/etc/wasync/wasync.env` are kept; the domain is added as `WASYNC_PUBLIC_URL`
if missing (WAHA reports STOP replies there, so it must be able to reach it). Messages being sent during the
restart are marked "unknown" and never resent, as in the desktop app.

Run one copy of the service per Supabase project to start with. More copies are
safe (each workspace is leased to one sender), but one is enough.

(A Docker setup is also in `deploy/cloud/` if you prefer containers.)

## 3. First admin

1. Supabase → Authentication → Users → **Add user** (your email, a password,
   *auto confirm*).
2. Supabase → SQL editor:

   ```sql
   insert into public.superadmins(user_id)
   select id from auth.users where email = 'you@example.com';
   ```

3. Open `https://app.example.com` and sign in. You land on `/admin`. Create
   plans, users and workspaces; assign a license (*Desktop only* or
   *Desktop + Web app*); set the workspace's WAHA server; generate license keys
   for desktop computers.

Customers sign in at the same address (if their plan includes the web app),
open **WhatsApp** and scan the QR code once. The desktop app uses the same link.

## 4. Desktop app build

The license server address is built into the app:

```bash
make windows CLOUD_URL=https://<ref>.supabase.co/functions/v1 VERSION=1.0.0
# -> dist/windows/WASync.exe
```

macOS builds need a Mac (`make macos-arm64`, `make macos-amd64`). Installer
scripts are in `installers/`.

Publish the file in `/admin` → **Downloads** (upload it or paste a link).

To host the files on your own server instead, copy them to `/var/lib/wasync/downloads/`
on the server (served at `https://app.example.com/downloads/<file>`), then paste that
link in **Downloads**. For macOS, zip the app: `ditto -c -k --keepParent dist/macos/WASync.app WASync-mac.zip`.
Unsigned builds show a warning on first open (Windows: *More info → Run anyway*;
macOS: right-click → *Open*).
Customers see it on the download page and in the invite message.

## Checklist

- [ ] `supabase db push`, five functions, `ADMIN_ALLOWED_ORIGINS`
- [ ] Site URL + redirect URL set, sign-ups off
- [ ] DNS for `app.example.com` → server; ports 80/443 open
- [ ] `install.sh` ran twice; `https://app.example.com` shows the sign-in page
- [ ] First superadmin opens `/admin`
- [ ] Test workspace: license, WAHA server, QR scanned, test message to your own number
- [ ] Desktop build with `CLOUD_URL`, published in Downloads, a license key activates it
