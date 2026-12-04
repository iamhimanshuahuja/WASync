-- Run: scripts/test-supabase.sh. Fails (raises) on any broken expectation.
insert into auth.users values ('00000000-0000-0000-0000-000000000001');
insert into plans values ('tiny','Tiny',2,2,'{}');
insert into workspaces (id,name,owner_id) values ('10000000-0000-0000-0000-000000000001','W','00000000-0000-0000-0000-000000000001');
insert into licenses (id,workspace_id,plan_id,period_start,period_end,expires_at)
  values ('20000000-0000-0000-0000-000000000001','10000000-0000-0000-0000-000000000001','tiny', now()-interval '1 day', now()+interval '29 days', now()+interval '29 days');
insert into devices (id,workspace_id,name,platform,token_hash) values
  ('30000000-0000-0000-0000-000000000001','10000000-0000-0000-0000-000000000001','laptop','windows','h1'),
  ('30000000-0000-0000-0000-000000000002','10000000-0000-0000-0000-000000000001','mac','macos','h2');

do $$
declare r record; r2 record;
begin
  -- two devices share one quota of 2
  select * into r from reserve_quota('30000000-0000-0000-0000-000000000001','k1');
  assert r.error is null, 'first reservation';
  -- idempotent retry returns same reservation and does not double-count
  select * into r2 from reserve_quota('30000000-0000-0000-0000-000000000001','k1');
  assert r2.reservation_id = r.reservation_id, 'idempotent';
  select * into r from reserve_quota('30000000-0000-0000-0000-000000000002','k2');
  assert r.error is null, 'second device reservation';
  select * into r from reserve_quota('30000000-0000-0000-0000-000000000002','k3');
  assert r.error = 'quota_exhausted', 'quota across devices, got ' || coalesce(r.error,'null');
  -- releasing frees quota
  perform settle_quota('30000000-0000-0000-0000-000000000002', (select id from quota_reservations where idempotency_key='k2'), 'released');
  select * into r from reserve_quota('30000000-0000-0000-0000-000000000002','k3');
  assert r.error is null, 'released quota reusable';
  -- consumed counts usage
  perform settle_quota('30000000-0000-0000-0000-000000000001', (select id from quota_reservations where idempotency_key='k1'), 'consumed');
  assert (select sent from usage_daily where workspace_id='10000000-0000-0000-0000-000000000001') = 1, 'usage';
  -- expiry
  update licenses set expires_at = now() - interval '1 minute';
  select * into r from reserve_quota('30000000-0000-0000-0000-000000000001','k9');
  assert r.error = 'license_expired', 'expired';
  -- revoked device
  update devices set revoked_at = now() where id='30000000-0000-0000-0000-000000000001';
  select * into r from reserve_quota('30000000-0000-0000-0000-000000000001','k10');
  assert r.error = 'device_not_active', 'revoked';
  raise notice 'ALL QUOTA TESTS PASSED';
end $$;
