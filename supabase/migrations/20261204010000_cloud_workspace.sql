-- Cloud workspace data for the WASync web app (commercial tier).
--
-- Campaigns created in the web app live here (mode = 'cloud') and are sent by
-- the cloud service, so they keep going when every computer is off. Desktop
-- campaigns never come here: one owner per campaign.
--
-- Members can read their workspace's rows (RLS). All writes go through the
-- cloud service, which connects with a privileged role and checks membership
-- from the caller's Supabase token.

-- Worker state and pacing per workspace. One WhatsApp number per workspace,
-- so messages of one workspace go out one at a time with the campaign's delay.
-- lease_owner/lease_until make sure only one worker sends for a workspace.
create table public.cloud_workspace_state (
  workspace_id uuid primary key references public.workspaces(id) on delete cascade,
  paused       boolean not null default false,
  state        text not null default 'idle',
  detail       text not null default '',
  next_send_at timestamptz not null default now(),
  lease_owner  text,
  lease_until  timestamptz,
  updated_at   timestamptz not null default now()
);

create table public.cloud_contact_lists (
  id           bigserial primary key,
  workspace_id uuid not null references public.workspaces(id) on delete cascade,
  name         text not null,
  created_at   timestamptz not null default now()
);
create index on public.cloud_contact_lists (workspace_id);

create table public.cloud_contacts (
  id             bigserial primary key,
  workspace_id   uuid not null references public.workspaces(id) on delete cascade,
  phone_e164     text not null check (phone_e164 ~ '^\+[1-9][0-9]{6,14}$'),
  name           text not null default '',
  attributes     jsonb not null default '{}',
  consent_source text not null default '',
  opted_out      boolean not null default false,
  created_at     timestamptz not null default now(),
  updated_at     timestamptz not null default now(),
  unique (workspace_id, phone_e164)
);

create table public.cloud_list_members (
  list_id    bigint not null references public.cloud_contact_lists(id) on delete cascade,
  contact_id bigint not null references public.cloud_contacts(id) on delete cascade,
  primary key (list_id, contact_id)
);
create index on public.cloud_list_members (contact_id);

create table public.cloud_suppressions (
  workspace_id uuid not null references public.workspaces(id) on delete cascade,
  phone_e164   text not null,
  reason       text not null,
  created_at   timestamptz not null default now(),
  primary key (workspace_id, phone_e164)
);

create table public.cloud_templates (
  id           bigserial primary key,
  workspace_id uuid not null references public.workspaces(id) on delete cascade,
  name         text not null,
  body         text not null,
  created_at   timestamptz not null default now(),
  updated_at   timestamptz not null default now()
);
create index on public.cloud_templates (workspace_id);

-- Images up to 5 MB, stored in the row so the worker needs nothing else.
create table public.cloud_attachments (
  id           bigserial primary key,
  workspace_id uuid not null references public.workspaces(id) on delete cascade,
  file_name    text not null,
  mime_type    text not null check (mime_type in ('image/jpeg','image/png','image/webp')),
  size_bytes   integer not null check (size_bytes between 1 and 5242880),
  data         bytea not null,
  temporary    boolean not null default true,
  created_at   timestamptz not null default now()
);
create index on public.cloud_attachments (workspace_id);

create table public.cloud_campaigns (
  id            bigserial primary key,
  workspace_id  uuid not null references public.workspaces(id) on delete cascade,
  name          text not null,
  template_id   bigint references public.cloud_templates(id),
  list_id       bigint references public.cloud_contact_lists(id),
  attachment_id bigint references public.cloud_attachments(id),
  status        text not null default 'draft'
                check (status in ('draft','running','paused','completed','cancelled')),
  min_delay_ms  integer not null default 8000 check (min_delay_ms >= 0),
  max_delay_ms  integer not null default 20000,
  created_by    uuid references auth.users(id) on delete set null,
  created_at    timestamptz not null default now(),
  updated_at    timestamptz not null default now(),
  started_at    timestamptz,
  completed_at  timestamptz,
  check (max_delay_ms >= min_delay_ms)
);
create index on public.cloud_campaigns (workspace_id, status);

-- Same status contract as the desktop queue
-- (packages/api-contracts/schemas/message-status.md):
--   pending -> sending -> sent | failed | unknown ; pending -> skipped | cancelled
-- 'unknown' rows are never resent automatically.
create table public.cloud_messages (
  id                bigserial primary key,
  workspace_id      uuid not null references public.workspaces(id) on delete cascade,
  campaign_id       bigint not null references public.cloud_campaigns(id) on delete cascade,
  contact_id        bigint references public.cloud_contacts(id) on delete set null,
  phone_e164        text not null,
  name              text not null default '',
  chat_id           text not null,
  body              text,
  status            text not null default 'pending'
                    check (status in ('pending','sending','sent','failed','unknown','skipped','cancelled')),
  attempts          integer not null default 0,
  next_attempt_at   timestamptz not null default now(),
  idempotency_key   text not null unique,
  quota_reservation uuid,
  waha_message_id   text,
  last_error        text,
  created_at        timestamptz not null default now(),
  updated_at        timestamptz not null default now(),
  sent_at           timestamptz,
  unique (campaign_id, chat_id)
);
create index on public.cloud_messages (campaign_id, status, next_attempt_at);
create index on public.cloud_messages (workspace_id, status, sent_at);

-- Read access for members; writes only through the cloud service.
do $$
declare t text;
begin
  foreach t in array array['cloud_workspace_state','cloud_contact_lists','cloud_contacts','cloud_suppressions',
                           'cloud_templates','cloud_attachments','cloud_campaigns','cloud_messages'] loop
    execute format('alter table public.%I enable row level security', t);
    execute format('create policy %I on public.%I for select using (is_member(workspace_id) or is_superadmin())', t || '_read', t);
  end loop;
end $$;
alter table public.cloud_list_members enable row level security;
create policy cloud_list_members_read on public.cloud_list_members for select
  using (exists (select 1 from cloud_contact_lists l where l.id = list_id and (is_member(l.workspace_id) or is_superadmin())));

-- Quota for cloud sends: same rules as reserve_quota (active license, not
-- expired, effective quota incl. override, idempotent per key) but keyed by
-- workspace instead of device. Shares the license's counter with devices.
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

  select count(*) into v_used from quota_reservations
   where license_id = v_lic.id and status in ('reserved','consumed') and created_at >= v_lic.period_start;
  if v_used >= license_quota(v_lic.id) then return query select null::uuid, 'quota_exhausted'; return; end if;

  insert into quota_reservations (workspace_id, license_id, device_id, source, idempotency_key)
  values (p_workspace, v_lic.id, null, 'cloud', p_key)
  on conflict (workspace_id, idempotency_key) do update set status = 'reserved', settled_at = null
  returning id into v_existing;
  return query select v_existing, null::text;
end $$;

create or replace function public.settle_quota_ws(p_workspace uuid, p_reservation uuid, p_result text)
returns void language plpgsql security definer set search_path = public as $$
declare v_n int;
begin
  if p_result not in ('consumed','released') then raise exception 'invalid result'; end if;
  update quota_reservations set status = p_result, settled_at = now()
   where id = p_reservation and workspace_id = p_workspace and status = 'reserved';
  get diagnostics v_n = row_count;
  if v_n > 0 and p_result = 'consumed' then
    insert into usage_daily (workspace_id, day, sent) values (p_workspace, current_date, 1)
    on conflict (workspace_id, day) do update set sent = usage_daily.sent + 1;
  end if;
end $$;

revoke execute on function public.reserve_quota_ws, public.settle_quota_ws from public, anon, authenticated;
