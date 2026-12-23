-- Minimal stand-in for Supabase's auth schema so migrations can be tested on plain Postgres.
create schema if not exists auth;
create table if not exists auth.users (id uuid primary key);
alter table auth.users add column if not exists email text;
alter table auth.users add column if not exists banned_until timestamptz;
create or replace function auth.uid() returns uuid language sql stable as $$ select nullif(current_setting('request.jwt.claim.sub', true), '')::uuid $$;
-- Roles are cluster-wide; tolerate another test database creating them concurrently.
do $$ begin create role anon; exception when duplicate_object or unique_violation then null; end $$;
do $$ begin create role authenticated; exception when duplicate_object or unique_violation then null; end $$;
do $$ begin create role service_role; exception when duplicate_object or unique_violation then null; end $$;
