-- Explicit privileges. Newer Supabase projects no longer grant public-schema
-- tables and functions to the API roles by default, so the edge functions
-- (service role) got "permission denied" and every admin call failed.
--
-- service_role: full access (edge functions; bypasses RLS).
-- anon/authenticated: read only, and RLS policies decide which rows.
grant usage on schema public to anon, authenticated, service_role;

grant all on all tables in schema public to service_role;
grant all on all sequences in schema public to service_role;
grant execute on all functions in schema public to service_role;

grant select on all tables in schema public to anon, authenticated;

alter default privileges in schema public grant all on tables to service_role;
alter default privileges in schema public grant all on sequences to service_role;
alter default privileges in schema public grant execute on functions to service_role;
