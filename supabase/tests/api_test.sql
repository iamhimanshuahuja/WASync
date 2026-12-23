-- Run: scripts/test-supabase.sh. Operator view of API use, and revoking tokens.
insert into auth.users values ('00000000-0000-0000-0000-0000000000e1'), ('00000000-0000-0000-0000-0000000000e2');
insert into workspaces (id,name,owner_id) values
  ('10000000-0000-0000-0000-0000000000e1','Busy','00000000-0000-0000-0000-0000000000e1'),
  ('10000000-0000-0000-0000-0000000000e2','Quiet','00000000-0000-0000-0000-0000000000e2');
update workspaces set api_daily_limit = 160 where id = '10000000-0000-0000-0000-0000000000e1';
insert into api_tokens (id,workspace_id,name,token_hash,hint,access,created_by) values
  (9001,'10000000-0000-0000-0000-0000000000e1','a','h1','x','full','00000000-0000-0000-0000-0000000000e1'),
  (9002,'10000000-0000-0000-0000-0000000000e2','b','h2','x','full','00000000-0000-0000-0000-0000000000e2');
-- Busy: 10 a day for a week, then 150 with 40 failed and 6 STOP replies.
insert into cloud_messages (workspace_id,phone_e164,chat_id,idempotency_key,api_token_id,status,created_at,sent_at)
  select '10000000-0000-0000-0000-0000000000e1','+91900000'||lpad(i::text,4,'0'),'c','old'||i,9001,'sent',now()-interval '30 hours'-(i%6)*interval '1 day',now()-interval '30 hours' from generate_series(1,70) i;
insert into cloud_messages (workspace_id,phone_e164,chat_id,idempotency_key,api_token_id,status,sent_at)
  select '10000000-0000-0000-0000-0000000000e1','+91900001'||lpad(i::text,4,'0'),'c','new'||i,9001,case when i<=40 then 'failed' when i<=145 then 'sent' else 'pending' end,case when i between 41 and 145 then now() end from generate_series(1,150) i;
insert into cloud_suppressions select '10000000-0000-0000-0000-0000000000e1','+91900001'||lpad(i::text,4,'0'),'replied STOP' from generate_series(41,46) i;
insert into cloud_messages (workspace_id,phone_e164,chat_id,idempotency_key,api_token_id,status) values ('10000000-0000-0000-0000-0000000000e2','+919000020001','c','q1',9002,'pending');
do $$
declare r record;
begin
  select * into r from api_usage_overview() limit 1;
  assert r.name = 'Busy', 'alerts first, got ' || r.name;
  assert r.messages_24h = 150 and r.usual_per_day = 10 and r.failed_24h = 40, 'counts';
  assert r.alerts = array['spike','near_limit','failing','opt_outs'], 'alerts: ' || r.alerts::text;
  select * into r from api_usage_overview() where name = 'Quiet';
  assert cardinality(r.alerts) = 0 and r.daily_limit = 1000, 'quiet';
  -- blocking a user revokes only their tokens and cancels what waits
  assert revoke_api_tokens(p_user => '00000000-0000-0000-0000-0000000000e2') = 1, 'one token';
  assert (select status from cloud_messages where idempotency_key = 'q1') = 'cancelled', 'cancelled';
  assert (select revoked_at is null from api_tokens where id = 9001), 'other token untouched';
  assert revoke_api_tokens(p_workspace => '10000000-0000-0000-0000-0000000000e1') = 1, 'workspace tokens';
  assert (select count(*) from cloud_messages where api_token_id = 9001 and status = 'cancelled') = 5, 'pending cancelled';
  assert not revoke_api_token(9001), 'already revoked';
  raise notice 'ALL API TOKEN TESTS PASSED';
end $$;
