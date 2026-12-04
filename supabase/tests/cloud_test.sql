-- Run: scripts/test-supabase.sh. Cloud workspace quota and member read access.
insert into auth.users values ('00000000-0000-0000-0000-0000000000c1'), ('00000000-0000-0000-0000-0000000000c2');
insert into plans values ('cloud2','Cloud 2',2,1,'{"web_app": true}'), ('desk','Desktop only',5,1,'{}');
insert into workspaces (id,name,owner_id) values
  ('10000000-0000-0000-0000-0000000000c1','Cloud A','00000000-0000-0000-0000-0000000000c1'),
  ('10000000-0000-0000-0000-0000000000c2','Cloud B','00000000-0000-0000-0000-0000000000c2');
insert into workspace_members values
  ('10000000-0000-0000-0000-0000000000c1','00000000-0000-0000-0000-0000000000c1','owner'),
  ('10000000-0000-0000-0000-0000000000c2','00000000-0000-0000-0000-0000000000c2','owner');
insert into licenses (id,workspace_id,plan_id,period_start,period_end,expires_at)
  values ('20000000-0000-0000-0000-0000000000c1','10000000-0000-0000-0000-0000000000c1','cloud2', now()-interval '1 day', now()+interval '29 days', now()+interval '29 days');
insert into devices (id,workspace_id,name,platform,token_hash) values
  ('30000000-0000-0000-0000-0000000000c1','10000000-0000-0000-0000-0000000000c1','laptop','windows','hc1');
insert into cloud_templates (workspace_id,name,body) values ('10000000-0000-0000-0000-0000000000c1','t','Hi {{name}}');
insert into cloud_templates (workspace_id,name,body) values ('10000000-0000-0000-0000-0000000000c2','t','secret of B');

do $$
declare r record; r2 record;
begin
  -- cloud and a desktop device share the license's quota of 2
  select * into r from reserve_quota_ws('10000000-0000-0000-0000-0000000000c1','cw1');
  assert r.error is null, 'cloud reservation';
  select * into r2 from reserve_quota_ws('10000000-0000-0000-0000-0000000000c1','cw1');
  assert r2.reservation_id = r.reservation_id, 'idempotent';
  assert (select source from quota_reservations where id = r.reservation_id) = 'cloud', 'source cloud';
  select * into r2 from reserve_quota('30000000-0000-0000-0000-0000000000c1','cd1');
  assert r2.error is null, 'device reservation';
  select * into r2 from reserve_quota_ws('10000000-0000-0000-0000-0000000000c1','cw2');
  assert r2.error = 'quota_exhausted', 'shared quota, got ' || coalesce(r2.error,'null');

  -- settle once; a second settle of the same reservation does not double count
  perform settle_quota_ws('10000000-0000-0000-0000-0000000000c1', r.reservation_id, 'consumed');
  perform settle_quota_ws('10000000-0000-0000-0000-0000000000c1', r.reservation_id, 'consumed');
  assert (select sent from usage_daily where workspace_id='10000000-0000-0000-0000-0000000000c1') = 1, 'usage once';
  -- another workspace cannot settle it
  perform settle_quota_ws('10000000-0000-0000-0000-0000000000c2', (select id from quota_reservations where idempotency_key='cd1'), 'released');
  assert (select status from quota_reservations where idempotency_key='cd1') = 'reserved', 'cross-workspace settle ignored';

  -- no license
  select * into r from reserve_quota_ws('10000000-0000-0000-0000-0000000000c2','x');
  assert r.error = 'license_expired', 'no license';

  -- quota override applies
  update licenses set quota_override = 5 where id='20000000-0000-0000-0000-0000000000c1';
  select * into r from reserve_quota_ws('10000000-0000-0000-0000-0000000000c1','cw2');
  assert r.error is null, 'override';
  -- desktop-only plan: no web app, no cloud sends; devices still work
  assert workspace_web_access('10000000-0000-0000-0000-0000000000c1'), 'web plan has web access';
  insert into licenses (workspace_id,plan_id,period_start,period_end,expires_at)
    values ('10000000-0000-0000-0000-0000000000c2','desk', now()-interval '1 day', now()+interval '29 days', now()+interval '29 days');
  assert not workspace_web_access('10000000-0000-0000-0000-0000000000c2'), 'desktop plan has no web access';
  select * into r from reserve_quota_ws('10000000-0000-0000-0000-0000000000c2','y');
  assert r.error = 'web_app_not_included', 'desktop plan cloud send, got ' || coalesce(r.error,'null');
  raise notice 'ALL CLOUD QUOTA TESTS PASSED';
end $$;

-- RLS: a member sees only their workspace's rows.
grant usage on schema public to authenticated;
grant select on public.cloud_templates to authenticated;
set role authenticated;
set request.jwt.claim.sub = '00000000-0000-0000-0000-0000000000c1';
do $$
begin
  assert (select count(*) from cloud_templates) = 1, 'member sees own workspace only';
  assert (select body from cloud_templates) = 'Hi {{name}}', 'own row';
  raise notice 'ALL CLOUD RLS TESTS PASSED';
end $$;
reset role;

-- WhatsApp session per workspace: named after the workspace, 'default' never used.
update auth.users set email = 'Ravi.Kumar@shop.in' where id = '00000000-0000-0000-0000-0000000000c2';
update workspaces set name = '  !!! ' where id = '10000000-0000-0000-0000-0000000000c2';
insert into workspace_waha (workspace_id, base_url, session) values
  ('10000000-0000-0000-0000-0000000000c1', 'http://waha:3000', 'default');
do $$
begin
  assert workspace_waha_session('10000000-0000-0000-0000-0000000000c1') = 'wasync-cloud-a-100000', 'named after workspace, got ' || workspace_waha_session('10000000-0000-0000-0000-0000000000c1');
  assert workspace_waha_session('10000000-0000-0000-0000-0000000000c2') = 'wasync-ravi-kumar-100000', 'falls back to email, got ' || workspace_waha_session('10000000-0000-0000-0000-0000000000c2');
  update workspace_waha set session = 'pinned' where workspace_id = '10000000-0000-0000-0000-0000000000c1';
  assert workspace_waha_session('10000000-0000-0000-0000-0000000000c1') = 'pinned', 'operator pin';
  raise notice 'ALL WAHA SESSION TESTS PASSED';
end $$;
