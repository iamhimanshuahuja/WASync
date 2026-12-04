-- Scheduled campaigns: a draft with scheduled_at set is started by the cloud
-- worker when the time comes. schedule_error says why a due campaign could not start.
alter table public.cloud_campaigns add column scheduled_at timestamptz;
alter table public.cloud_campaigns add column schedule_error text;
create index cloud_campaigns_scheduled on public.cloud_campaigns(scheduled_at)
  where status = 'draft' and scheduled_at is not null;
