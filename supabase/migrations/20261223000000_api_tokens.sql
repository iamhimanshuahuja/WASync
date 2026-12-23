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
