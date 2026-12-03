-- WAHA connection managed by operators. The desktop app receives it with its
-- device configuration (device-config edge function) after activation.
-- The API key is readable only by the service role: no RLS select policy.
create table public.workspace_waha (
  workspace_id uuid primary key references public.workspaces(id) on delete cascade,
  base_url     text not null check (base_url ~ '^https?://'),
  session      text not null default 'default',
  api_key      text,
  updated_by   uuid references auth.users(id) on delete set null,
  updated_at   timestamptz not null default now()
);
alter table public.workspace_waha enable row level security;
