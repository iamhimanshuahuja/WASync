-- Public API (/api/v1): workspace API tokens, their usage, and single messages
-- queued through the API.

-- Only the SHA-256 of a token is stored; the token itself is shown once.
-- A token acts for the member who created it and stops working when they
-- leave the workspace.
create table public.api_tokens (
  id           bigserial primary key,
  workspace_id uuid not null references public.workspaces(id) on delete cascade,
  name         text not null check (length(name) between 1 and 80),
  token_hash   text not null unique,
  hint         text not null,
  access       text not null check (access in ('read','full')),
  created_by   uuid not null references auth.users(id) on delete cascade,
  created_at   timestamptz not null default now(),
  expires_at   timestamptz,
  last_used_at timestamptz,
  last_ip      text,
  -- Addresses or ranges (CIDR) the token may be used from; empty = anywhere.
  allowed_ips  text[] not null default '{}',
  denied_at    timestamptz, -- last request refused because of its address
  denied_ip    text,
  revoked_at   timestamptz
);
create index on public.api_tokens (workspace_id);

-- Requests per token, day (UTC) and endpoint.
create table public.api_token_usage (
  token_id bigint not null references public.api_tokens(id) on delete cascade,
  day      date not null,
  route    text not null,
  requests integer not null default 0,
  errors   integer not null default 0,
  primary key (token_id, day, route)
);

-- No policies: only the cloud service reads these, never the browser directly.
alter table public.api_tokens enable row level security;
alter table public.api_token_usage enable row level security;
revoke all on public.api_tokens, public.api_token_usage from anon, authenticated;
grant all on public.api_tokens, public.api_token_usage to service_role;
grant usage, select on sequence public.api_tokens_id_seq to service_role;

-- A message without a campaign was submitted one at a time through the API.
-- It goes through the same worker, quota, suppression list and status contract.
alter table public.cloud_messages alter column campaign_id drop not null;
alter table public.cloud_messages add column attachment_id bigint references public.cloud_attachments(id);
alter table public.cloud_messages add column api_token_id bigint references public.api_tokens(id) on delete set null;
create index cloud_messages_single on public.cloud_messages (workspace_id, id) where campaign_id is null;
create index cloud_messages_single_pending on public.cloud_messages (workspace_id, next_attempt_at)
  where campaign_id is null and status = 'pending';
create index cloud_messages_api_token on public.cloud_messages (api_token_id, created_at) where api_token_id is not null;

-- The token that started or scheduled a campaign (null: the web app). Its
-- messages carry the token too, so they count toward the token's daily limit
-- and are cancelled when it is revoked.
alter table public.cloud_campaigns add column api_token_id bigint references public.api_tokens(id) on delete set null;
create index cloud_campaigns_api_token on public.cloud_campaigns (api_token_id) where api_token_id is not null;

-- Messages one API token may queue in 24 hours; null = the default, 0 = none.
alter table public.workspaces add column api_daily_limit integer check (api_daily_limit >= 0);
create or replace function public.workspace_api_daily_limit(p_workspace uuid) returns integer
language sql stable security definer set search_path = public as $$
  select coalesce((select api_daily_limit from workspaces where id = p_workspace), 1000)
$$;
revoke execute on function public.workspace_api_daily_limit from public, anon, authenticated;

-- Stops a token and cancels everything it queued that hasn't been sent,
-- campaigns included. Returns false if it was already revoked.
create or replace function public.revoke_api_token(p_token bigint) returns boolean
language plpgsql security definer set search_path = public as $$
begin
  update api_tokens set revoked_at = now() where id = p_token and revoked_at is null;
  if not found then return false; end if;
  update cloud_campaigns set status = 'cancelled', updated_at = now()
   where api_token_id = p_token and status in ('running','paused');
  update cloud_campaigns set scheduled_at = null, updated_at = now(),
         schedule_error = 'Not scheduled any more: the API token that scheduled it was revoked.'
   where api_token_id = p_token and status = 'draft' and scheduled_at is not null;
  update cloud_messages set status = 'cancelled', last_error = 'the API token was revoked', updated_at = now()
   where api_token_id = p_token and status = 'pending';
  return true;
end $$;

-- Operators: every active token of a workspace, or of a user being blocked.
create or replace function public.revoke_api_tokens(p_workspace uuid default null, p_user uuid default null) returns integer
language sql security definer set search_path = public as $$
  select count(*)::int from (
    select revoke_api_token(id) from api_tokens
     where revoked_at is null and (workspace_id = p_workspace or created_by = p_user) order by id) r
$$;

-- API use per customer for the admin area, with the reasons to look closer.
create or replace function public.api_usage_overview()
returns table (workspace_id uuid, name text, active_tokens int, daily_limit int, messages_24h int, usual_per_day int,
               sent_24h int, failed_24h int, requests_today int, errors_today int, stops_7d int, last_used_at timestamptz, alerts text[])
language sql stable security definer set search_path = public as $$
  with x as (
    select w.id, w.name,
      (select count(*) from api_tokens t where t.workspace_id = w.id and t.revoked_at is null and (t.expires_at is null or t.expires_at > now()))::int as tokens,
      workspace_api_daily_limit(w.id) as lim,
      m.m24, round(m.before / 7.0)::int as usual, m.s24, m.f24, u.req, u.err,
      (select count(*) from cloud_suppressions s where s.workspace_id = w.id and s.reason = 'replied STOP' and s.created_at > now() - interval '7 days')::int as stops,
      (select count(*) from cloud_messages c where c.workspace_id = w.id and c.status = 'sent' and c.sent_at > now() - interval '7 days')::int as sent7,
      (select max(t.last_used_at) from api_tokens t where t.workspace_id = w.id) as used,
      exists (select 1 from api_tokens t where t.workspace_id = w.id and t.denied_at > now() - interval '24 hours') as denied,
      coalesce((select max(n) from (select count(*) n from cloud_messages c join api_tokens t on t.id = c.api_token_id
        where t.workspace_id = w.id and t.revoked_at is null and c.created_at > now() - interval '24 hours' and c.status <> 'skipped' group by t.id) y), 0) as busiest
    from workspaces w
    cross join lateral (
      select count(*) filter (where c.created_at > now() - interval '24 hours')::int as m24,
             count(*) filter (where c.created_at <= now() - interval '24 hours')::int as before,
             count(*) filter (where c.created_at > now() - interval '24 hours' and c.status = 'sent')::int as s24,
             count(*) filter (where c.created_at > now() - interval '24 hours' and c.status in ('failed','unknown'))::int as f24
        from cloud_messages c join api_tokens t on t.id = c.api_token_id
       where t.workspace_id = w.id and c.created_at > now() - interval '8 days') m
    cross join lateral (
      select coalesce(sum(a.requests), 0)::int as req, coalesce(sum(a.errors), 0)::int as err
        from api_token_usage a join api_tokens t on t.id = a.token_id
       where t.workspace_id = w.id and a.day = (now() at time zone 'utc')::date) u
    where exists (select 1 from api_tokens t where t.workspace_id = w.id)
  )
  , y as (select x.*, array_remove(array[
      case when m24 >= 100 and m24 > 3 * usual then 'spike' end,
      case when lim > 0 and busiest >= 0.9 * lim then 'near_limit' end,
      case when s24 + f24 >= 20 and f24 > 0.2 * (s24 + f24) then 'failing' end,
      case when stops >= 5 and stops > 0.03 * sent7 then 'opt_outs' end,
      case when denied then 'wrong_address' end,
      case when err >= 50 and err > 0.5 * req then 'errors' end], null) as why
  from x)
  select id, y.name, tokens, lim, m24, usual, s24, f24, req, err, stops, used, why
    from y order by cardinality(why) desc, m24 desc, y.name
$$;

revoke execute on function public.revoke_api_token, public.revoke_api_tokens, public.api_usage_overview from public, anon, authenticated;
grant execute on function public.workspace_api_daily_limit, public.revoke_api_token, public.revoke_api_tokens, public.api_usage_overview to service_role;
