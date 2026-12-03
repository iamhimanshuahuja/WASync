-- Run: scripts/test-supabase.sh. Device activation and quota overrides.
insert into auth.users values ('00000000-0000-0000-0000-0000000000b1');
insert into plans values ('duo','Duo',1,1,'{}');
insert into workspaces (id,name,owner_id) values ('10000000-0000-0000-0000-0000000000b1','A','00000000-0000-0000-0000-0000000000b1');
insert into licenses (id,workspace_id,plan_id,period_start,period_end,expires_at)
  values ('20000000-0000-0000-0000-0000000000b1','10000000-0000-0000-0000-0000000000b1','duo', now()-interval '1 day', now()+interval '29 days', now()+interval '29 days');
insert into device_activation_codes (workspace_id, code_hash, expires_at) values
  ('10000000-0000-0000-0000-0000000000b1','c1', now()+interval '1 day'),
  ('10000000-0000-0000-0000-0000000000b1','c2', now()+interval '1 day'),
  ('10000000-0000-0000-0000-0000000000b1','c3', now()-interval '1 minute');

do $$
declare r record; d uuid;
begin
  select * into r from activate_device('nope','t0','x','macos','1');
  assert r.error = 'invalid_code', 'unknown code';
  select * into r from activate_device('c3','t0','x','macos','1');
  assert r.error = 'invalid_code', 'expired code';
  select * into r from activate_device('c1','t1','mac','macos','1');
  assert r.error is null and r.device_id is not null, 'activation';
  d := r.device_id;
  select * into r from activate_device('c1','t2','mac','macos','1');
  assert r.error = 'invalid_code', 'code is single use';
  select * into r from activate_device('c2','t2','pc','windows','1');
  assert r.error = 'device_limit_reached', 'plan device limit, got ' || coalesce(r.error,'null');
  -- revoking frees a device slot
  update devices set revoked_at = now() where id = d;
  select * into r from activate_device('c2','t2','pc','windows','1');
  assert r.error is null, 'slot freed after revoke';
  d := r.device_id;
  -- plan quota is 1; an override raises it
  select * into r from reserve_quota(d,'a1');
  assert r.error is null, 'first send';
  select * into r from reserve_quota(d,'a2');
  assert r.error = 'quota_exhausted', 'plan quota';
  update licenses set quota_override = 3 where id = '20000000-0000-0000-0000-0000000000b1';
  select * into r from reserve_quota(d,'a2');
  assert r.error is null, 'override quota';
  raise notice 'ALL ADMIN TESTS PASSED';
end $$;
