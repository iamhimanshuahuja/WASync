-- Superadmin portal support: per-license quota overrides, one-time device
-- activation codes, and atomic device activation.

-- An operator can give one license more (or fewer) messages than its plan.
alter table public.licenses add column quota_override integer check (quota_override >= 0);
alter table public.licenses add column notes text;

-- One-time codes an operator issues so a desktop app can activate itself.
-- Only the SHA-256 of the code is stored; the code is shown once.
create table public.device_activation_codes (
  id            uuid primary key default gen_random_uuid(),
  workspace_id  uuid not null references public.workspaces(id) on delete cascade,
  code_hash     text not null unique,
  created_by    uuid references auth.users(id) on delete set null,
  created_at    timestamptz not null default now(),
  expires_at    timestamptz not null,
  used_at       timestamptz,
  device_id     uuid references public.devices(id) on delete set null
);
create index on public.device_activation_codes (workspace_id);
alter table public.device_activation_codes enable row level security;
create policy dac_read on public.device_activation_codes for select using (is_member(workspace_id) or is_superadmin());

-- Effective quota of a license: its override, else its plan's quota.
create or replace function public.license_quota(p_license uuid) returns integer
language sql stable security definer set search_path = public as $$
  select coalesce(l.quota_override, p.monthly_quota)
    from licenses l join plans p on p.id = l.plan_id where l.id = p_license
$$;

-- Same contract as before; the quota now honours licenses.quota_override.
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

  v_quota := license_quota(v_lic.id);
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

-- Exchanges a one-time activation code for a device. Serialized per
-- workspace (row lock) so two apps can't exceed the plan's device limit.
create or replace function public.activate_device(
  p_code_hash text, p_token_hash text, p_name text, p_platform text, p_version text)
returns table (device_id uuid, workspace_id uuid, error text)
language plpgsql security definer set search_path = public as $$
declare
  v_code device_activation_codes%rowtype; v_lic licenses%rowtype; v_max int; v_active int; v_dev uuid;
begin
  select * into v_code from device_activation_codes where code_hash = p_code_hash for update;
  if v_code.id is null or v_code.used_at is not null or v_code.expires_at < now() then
    return query select null::uuid, null::uuid, 'invalid_code'; return;
  end if;
  perform 1 from workspaces w where w.id = v_code.workspace_id for update;

  select * into v_lic from licenses l where l.workspace_id = v_code.workspace_id and l.status = 'active'
   order by l.expires_at desc limit 1;
  if v_lic.id is null or v_lic.expires_at < now() then
    return query select null::uuid, v_code.workspace_id, 'license_expired'; return;
  end if;

  select max_devices into v_max from plans where id = v_lic.plan_id;
  select count(*) into v_active from devices d where d.workspace_id = v_code.workspace_id and d.revoked_at is null;
  if v_active >= v_max then
    return query select null::uuid, v_code.workspace_id, 'device_limit_reached'; return;
  end if;

  insert into devices (workspace_id, name, platform, token_hash, app_version)
  values (v_code.workspace_id, left(p_name, 100), p_platform, p_token_hash, left(p_version, 50))
  returning id into v_dev;
  update device_activation_codes set used_at = now(), device_id = v_dev where id = v_code.id;
  return query select v_dev, v_code.workspace_id, null::text;
end $$;

revoke execute on function public.reserve_quota, public.activate_device, public.license_quota from public, anon, authenticated;
