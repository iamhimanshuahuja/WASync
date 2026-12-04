-- Downloads: app builds that operators share with customers.
-- application_versions gets one row per (version, platform), plus file details,
-- and a public "downloads" storage bucket that only superadmins can write to.

alter table public.application_versions drop constraint application_versions_pkey;
alter table public.application_versions add primary key (version, platform);
alter table public.application_versions
  add column file_name    text,
  add column size_bytes   bigint,
  add column storage_path text,
  add column notes        text,
  add constraint application_versions_platform_check check (platform in ('windows', 'macos-arm64', 'macos-amd64', 'linux'));

-- Storage exists on Supabase; plain Postgres (CI schema tests) has no storage schema.
-- Upload with "replace" (upsert) also needs to read existing objects, hence the select policy.
do $do$
begin
  if exists (select 1 from information_schema.schemata where schema_name = 'storage') then
    execute $sql$insert into storage.buckets (id, name, public, file_size_limit)
values ('downloads', 'downloads', true, 200 * 1024 * 1024)
on conflict (id) do update set public = excluded.public$sql$;
    execute $sql$create policy downloads_admin_insert on storage.objects for insert to authenticated
  with check (bucket_id = 'downloads' and public.is_superadmin())$sql$;
    execute $sql$create policy downloads_admin_update on storage.objects for update to authenticated
  using (bucket_id = 'downloads' and public.is_superadmin())$sql$;
    execute $sql$create policy downloads_admin_delete on storage.objects for delete to authenticated
  using (bucket_id = 'downloads' and public.is_superadmin())$sql$;
    execute $sql$create policy downloads_admin_select on storage.objects for select to authenticated
  using (bucket_id = 'downloads' and public.is_superadmin())$sql$;
  end if;
end
$do$;
