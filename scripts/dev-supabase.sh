#!/usr/bin/env bash
# Local control plane for end-to-end testing:
#   1. starts local Supabase (Docker) with migrations + supabase/seed.sql
#   2. creates a superadmin login (the admin area of the web app, /admin)
#   3. writes apps/web/.env.cloud.local
# Then run `supabase functions serve`, the cloud service and the web app (see MSG below).
set -euo pipefail
cd "$(dirname "$0")/.."
ADMIN_EMAIL=${ADMIN_EMAIL:-admin@wasync.local}
ADMIN_PASSWORD=${ADMIN_PASSWORD:-wasync-admin-123}

supabase status >/dev/null 2>&1 || supabase start
eval "$(supabase status -o env | grep -E '^(API_URL|ANON_KEY|SERVICE_ROLE_KEY)=')"

auth=(-H "apikey: $SERVICE_ROLE_KEY" -H "Authorization: Bearer $SERVICE_ROLE_KEY" -H "Content-Type: application/json")
id=$(curl -fsS "$API_URL/auth/v1/admin/users" "${auth[@]}" \
  -d "{\"email\":\"$ADMIN_EMAIL\",\"password\":\"$ADMIN_PASSWORD\",\"email_confirm\":true}" 2>/dev/null \
  | python3 -c 'import sys,json;print(json.load(sys.stdin)["id"])' || true)
if [ -z "$id" ]; then # already exists
  id=$(curl -fsS "$API_URL/auth/v1/admin/users?per_page=1000" "${auth[@]}" \
    | python3 -c "import sys,json;print(next(u['id'] for u in json.load(sys.stdin)['users'] if u.get('email')=='$ADMIN_EMAIL'))")
fi
curl -fsS -o /dev/null "$API_URL/rest/v1/superadmins?on_conflict=user_id" "${auth[@]}" \
  -H "Prefer: resolution=ignore-duplicates" -d "{\"user_id\":\"$id\"}"

printf 'VITE_SUPABASE_URL=%s\nVITE_SUPABASE_ANON_KEY=%s\n' "$API_URL" "$ANON_KEY" > apps/web/.env.cloud.local

cat <<MSG
Local control plane ready.
  Superadmin login:   $ADMIN_EMAIL / $ADMIN_PASSWORD
  Supabase Studio:    http://127.0.0.1:54323
  Desktop cloud URL:  $API_URL/functions/v1
Next:
  supabase functions serve            # admin, activate-device, reserve/settle-quota
  # cloud service + web app (customers and admins), see apps/cloud-worker/README.md:
  #   DATABASE_URL=... SUPABASE_URL=$API_URL SUPABASE_ANON_KEY=... go run ./apps/cloud-worker/cmd/wasync-cloud
  npm run dev:cloud -w apps/web       # http://127.0.0.1:5173, admin area at /admin
MSG
