-- WASync cloud control plane (commercial tier).
-- Holds accounts, licensing, devices and quota. It does NOT hold customer
-- contacts or message content unless the workspace opts into cloud sync.

create extension if not exists pgcrypto;

create table public.plans (
  id                 text primary key,             -- 'starter', 'pro', ...
  name               text not null,
  monthly_quota      integer not null check (monthly_quota >= 0),
  max_devices        integer not null default 1,
  features           jsonb not null default '{}',  -- feature entitlements
  created_at         timestamptz not null default now()
);

create table public.workspaces (
  id          uuid primary key default gen_random_uuid(),
  name        text not null,
  owner_id    uuid not null references auth.users(id),
  cloud_sync  boolean not null default false,      -- explicit consent to upload data
  created_at  timestamptz not null default now()
);

create table public.workspace_members (
  workspace_id uuid references public.workspaces(id) on delete cascade,
  user_id      uuid references auth.users(id) on delete cascade,
  role         text not null check (role in ('owner','admin','member')),
  primary key (workspace_id, user_id)
);

create table public.licenses (
  id            uuid primary key default gen_random_uuid(),
  workspace_id  uuid not null references public.workspaces(id) on delete cascade,
  plan_id       text not null references public.plans(id),
  status        text not null default 'active' check (status in ('active','suspended','cancelled')),
  period_start  timestamptz not null,
  period_end    timestamptz not null,
  expires_at    timestamptz not null,
  created_at    timestamptz not null default now()
);
create index on public.licenses (workspace_id, status);

create table public.devices (
  id            uuid primary key default gen_random_uuid(),
  workspace_id  uuid not null references public.workspaces(id) on delete cascade,
  name          text not null,
  platform      text not null check (platform in ('windows','macos','linux')),
  token_hash    text not null unique,              -- sha256 of device token
  app_version   text,
  activated_at  timestamptz not null default now(),
  last_seen_at  timestamptz,
  revoked_at    timestamptz
);

-- One row per authorized message. Reservation -> consumed | released.
create table public.quota_reservations (
  id               uuid primary key default gen_random_uuid(),
  workspace_id     uuid not null references public.workspaces(id) on delete cascade,
  license_id       uuid not null references public.licenses(id),
  device_id        uuid references public.devices(id),
  source           text not null check (source in ('local','cloud')),
  idempotency_key  text not null,
  status           text not null default 'reserved' check (status in ('reserved','consumed','released')),
  created_at       timestamptz not null default now(),
  settled_at       timestamptz,
  unique (workspace_id, idempotency_key)
);
create index on public.quota_reservations (license_id, status);

create table public.usage_daily (
  workspace_id uuid references public.workspaces(id) on delete cascade,
  day          date not null,
  sent         integer not null default 0,
  primary key (workspace_id, day)
);

create table public.application_versions (
  version      text primary key,
  platform     text not null,
  channel      text not null default 'stable',
  download_url text not null,
  min_supported boolean not null default false,
  released_at  timestamptz not null default now()
);

create table public.superadmins (
  user_id uuid primary key references auth.users(id) on delete cascade
);

create table public.audit_log (
  id          bigserial primary key,
  actor_id    uuid references auth.users(id),
  action      text not null,
  target      text,
  details     jsonb not null default '{}',
  created_at  timestamptz not null default now()
);

-- Atomic quota reservation. Serialized per license with a row lock, so
-- concurrent devices cannot overspend. Idempotent on (workspace, key).
create or replace function public.reserve_quota(p_device uuid, p_key text, p_source text default 'local')
returns table (reservation_id uuid, error text)
language plpgsql security definer set search_path = public as $$
declare
  v_ws uuid; v_lic public.licenses%rowtype; v_used int; v_quota int; v_existing uuid;
begin
  select workspace_id into v_ws from devices where id = p_device and revoked_at is null;
  if v_ws is null then return query select null::uuid, 'device_not_active'; return; end if;

  select id into v_existing from quota_reservations
   where workspace_id = v_ws and idempotency_key = p_key and status <> 'released';
  if v_existing is not null then return query select v_existing, null::text; return; end if;

  select * into v_lic from licenses where workspace_id = v_ws and status = 'active'
   order by expires_at desc limit 1 for update;
  if v_lic.id is null or v_lic.expires_at < now() then
    return query select null::uuid, 'license_expired'; return;
  end if;

  select monthly_quota into v_quota from plans where id = v_lic.plan_id;
  select count(*) into v_used from quota_reservations
   where license_id = v_lic.id and status in ('reserved','consumed') and created_at >= v_lic.period_start;
  if v_used >= v_quota then return query select null::uuid, 'quota_exhausted'; return; end if;

  insert into quota_reservations (workspace_id, license_id, device_id, source, idempotency_key)
  values (v_ws, v_lic.id, p_device, p_source, p_key)
  on conflict (workspace_id, idempotency_key) do update set status = 'reserved', settled_at = null
  returning id into v_existing;
  update devices set last_seen_at = now() where id = p_device;
  return query select v_existing, null::text;
end $$;

create or replace function public.settle_quota(p_device uuid, p_reservation uuid, p_result text)
returns void language plpgsql security definer set search_path = public as $$
declare v_ws uuid;
begin
  if p_result not in ('consumed','released') then raise exception 'invalid result'; end if;
  select workspace_id into v_ws from devices where id = p_device and revoked_at is null;
  update quota_reservations set status = p_result, settled_at = now()
   where id = p_reservation and workspace_id = v_ws and status = 'reserved';
  if p_result = 'consumed' then
    insert into usage_daily (workspace_id, day, sent) values (v_ws, current_date, 1)
    on conflict (workspace_id, day) do update set sent = usage_daily.sent + 1;
  end if;
end $$;

revoke execute on function public.reserve_quota, public.settle_quota from public, anon, authenticated;

-- Row-level security: members see their workspace; superadmins see all.
create or replace function public.is_member(ws uuid) returns boolean
language sql stable security definer set search_path = public as $$
  select exists (select 1 from workspace_members where workspace_id = ws and user_id = auth.uid())
$$;
create or replace function public.is_superadmin() returns boolean
language sql stable security definer set search_path = public as $$
  select exists (select 1 from superadmins where user_id = auth.uid())
$$;

alter table public.workspaces enable row level security;
alter table public.workspace_members enable row level security;
alter table public.licenses enable row level security;
alter table public.devices enable row level security;
alter table public.quota_reservations enable row level security;
alter table public.usage_daily enable row level security;
alter table public.audit_log enable row level security;
alter table public.superadmins enable row level security;
alter table public.plans enable row level security;
alter table public.application_versions enable row level security;

create policy ws_read on public.workspaces for select using (is_member(id) or is_superadmin());
create policy wm_read on public.workspace_members for select using (is_member(workspace_id) or is_superadmin());
create policy lic_read on public.licenses for select using (is_member(workspace_id) or is_superadmin());
create policy dev_read on public.devices for select using (is_member(workspace_id) or is_superadmin());
create policy qr_read on public.quota_reservations for select using (is_member(workspace_id) or is_superadmin());
create policy usage_read on public.usage_daily for select using (is_member(workspace_id) or is_superadmin());
create policy audit_read on public.audit_log for select using (is_superadmin());
create policy sa_read on public.superadmins for select using (is_superadmin());
create policy plans_read on public.plans for select using (true);
create policy versions_read on public.application_versions for select using (true);
-- Writes to licenses/plans/devices go through superadmin edge functions using
-- the service role, which also writes audit_log.
