-- Local development seed (applied by `supabase start` / `supabase db reset`).
-- Plans only; create the first operator with scripts/dev-supabase.sh.
insert into public.plans (id, name, monthly_quota, max_devices) values
  ('trial',   'Trial',     100, 1),
  ('starter', 'Starter',  5000, 2),
  ('pro',     'Pro',     50000, 5)
on conflict (id) do nothing;
