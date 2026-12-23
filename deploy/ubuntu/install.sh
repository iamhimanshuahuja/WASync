#!/usr/bin/env bash
# Installs or upgrades WASync (web app + cloud sender) on Ubuntu as a systemd
# service. Run from the unpacked release folder:
#   sudo ./install.sh app.example.com
# The first run creates /etc/wasync/wasync.env; fill it in and run again.
set -euo pipefail
DOMAIN=${1:-}
HERE=$(cd "$(dirname "$0")" && pwd)
[ "$(id -u)" = 0 ] || { echo "run with sudo"; exit 1; }

id wasync >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin wasync

install -d -m 755 /opt/wasync
install -m 755 "$HERE/wasync-cloud" /opt/wasync/wasync-cloud.new
rm -rf /opt/wasync/web.new && cp -r "$HERE/web" /opt/wasync/web.new
mv /opt/wasync/wasync-cloud.new /opt/wasync/wasync-cloud
rm -rf /opt/wasync/web && mv /opt/wasync/web.new /opt/wasync/web
install -m 644 "$HERE/wasync-cloud.service" /etc/systemd/system/wasync-cloud.service

install -d -m 755 /var/lib/wasync /var/lib/wasync/downloads   # desktop installers, served at /downloads/
install -d -m 750 /etc/wasync
if [ ! -f /etc/wasync/wasync.env ]; then
  sed "s/^WASYNC_MEDIA_SECRET=.*/WASYNC_MEDIA_SECRET=$(openssl rand -hex 32)/" "$HERE/wasync.env.example" > /etc/wasync/wasync.env
  chmod 600 /etc/wasync/wasync.env
  echo "Created /etc/wasync/wasync.env: fill in DATABASE_URL, SUPABASE_URL and SUPABASE_ANON_KEY, then run this again."
  exit 0
fi
if grep -qE '^(DATABASE_URL=.*<|SUPABASE_URL=.*<|SUPABASE_ANON_KEY=$)' /etc/wasync/wasync.env; then
  echo "Fill in /etc/wasync/wasync.env first."; exit 1
fi

# WAHA reports STOP replies to this address.
if [ -n "$DOMAIN" ] && ! grep -q '^WASYNC_PUBLIC_URL=' /etc/wasync/wasync.env; then
  printf '\nWASYNC_PUBLIC_URL=https://%s\n' "$DOMAIN" >> /etc/wasync/wasync.env
fi

systemctl daemon-reload
systemctl enable wasync-cloud >/dev/null
systemctl restart wasync-cloud

# HTTPS with Caddy (automatic certificates).
if [ -n "$DOMAIN" ]; then
  if ! command -v caddy >/dev/null; then
    apt-get update -q && apt-get install -y -q debian-keyring debian-archive-keyring apt-transport-https curl gnupg
    curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
    curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' > /etc/apt/sources.list.d/caddy-stable.list
    apt-get update -q && apt-get install -y -q caddy
  fi
  sed "s/app.example.com/$DOMAIN/" "$HERE/Caddyfile" > /etc/caddy/Caddyfile
  systemctl reload caddy || systemctl restart caddy
fi

sleep 2
if curl -fsS http://127.0.0.1:8080/api/health >/dev/null; then
  echo "WASync is running.${DOMAIN:+ Open https://$DOMAIN}"
else
  echo "WASync did not start. Check: journalctl -u wasync-cloud -n 50"; exit 1
fi
