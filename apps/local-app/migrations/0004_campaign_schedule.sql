-- Campaigns can be scheduled: a draft with scheduled_at set is started by the
-- app when the time comes. schedule_error says why a due campaign could not start.
ALTER TABLE campaigns ADD COLUMN scheduled_at INTEGER;
ALTER TABLE campaigns ADD COLUMN schedule_error TEXT;
CREATE INDEX campaigns_scheduled ON campaigns(scheduled_at) WHERE status = 'draft' AND scheduled_at IS NOT NULL;
