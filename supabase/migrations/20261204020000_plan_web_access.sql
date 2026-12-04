-- Two kinds of customers: desktop app only, or desktop app + web app (cloud).
-- Set per plan: plans.features->>'web_app' = 'true' gives the workspace the
-- web app and cloud sending. Missing or false = desktop only.

create or replace function public.workspace_web_access(p_workspace uuid) returns boolean
language sql stable security definer set search_path = public as $$
  select coalesce((
    select (p.features->>'web_app')::boolean
      from licenses l join plans p on p.id = l.plan_id
     where l.workspace_id = p_workspace and l.status = 'active' and l.expires_at >= now()
     order by l.expires_at desc limit 1), false)
$$;

-- Cloud sends need a plan with the web app. Otherwise unchanged.
create or replace function public.reserve_quota_ws(p_workspace uuid, p_key text)
returns table (reservation_id uuid, error text)
language plpgsql security definer set search_path = public as $$
declare
  v_lic public.licenses%rowtype; v_used int; v_existing uuid;
begin
  select id into v_existing from quota_reservations
   where workspace_id = p_workspace and idempotency_key = p_key and status <> 'released';
  if v_existing is not null then return query select v_existing, null::text; return; end if;

  select * into v_lic from licenses where workspace_id = p_workspace and status = 'active'
   order by expires_at desc limit 1 for update;
  if v_lic.id is null or v_lic.expires_at < now() then
    return query select null::uuid, 'license_expired'; return;
  end if;
  if not coalesce((select (features->>'web_app')::boolean from plans where id = v_lic.plan_id), false) then
    return query select null::uuid, 'web_app_not_included'; return;
  end if;

  select count(*) into v_used from quota_reservations
   where license_id = v_lic.id and status in ('reserved','consumed') and created_at >= v_lic.period_start;
  if v_used >= license_quota(v_lic.id) then return query select null::uuid, 'quota_exhausted'; return; end if;

  insert into quota_reservations (workspace_id, license_id, device_id, source, idempotency_key)
  values (p_workspace, v_lic.id, null, 'cloud', p_key)
  on conflict (workspace_id, idempotency_key) do update set status = 'reserved', settled_at = null
  returning id into v_existing;
  return query select v_existing, null::text;
end $$;

revoke execute on function public.reserve_quota_ws from public, anon, authenticated;
