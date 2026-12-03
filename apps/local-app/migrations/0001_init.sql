-- WASync local schema v1. All timestamps are unix milliseconds (UTC).

CREATE TABLE contacts (
  id          INTEGER PRIMARY KEY,
  phone_e164  TEXT NOT NULL UNIQUE,          -- +919876543210
  name        TEXT NOT NULL DEFAULT '',
  attributes  TEXT NOT NULL DEFAULT '{}',    -- JSON, used for template variables
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
);

CREATE TABLE contact_lists (
  id          INTEGER PRIMARY KEY,
  name        TEXT NOT NULL,
  created_at  INTEGER NOT NULL
);

CREATE TABLE contact_list_members (
  list_id     INTEGER NOT NULL REFERENCES contact_lists(id) ON DELETE CASCADE,
  contact_id  INTEGER NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
  PRIMARY KEY (list_id, contact_id)
);

CREATE TABLE consent_records (
  id          INTEGER PRIMARY KEY,
  contact_id  INTEGER NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
  granted     INTEGER NOT NULL,              -- 1 opt-in, 0 opt-out
  source      TEXT NOT NULL,                 -- import, form, manual, reply-STOP
  evidence    TEXT NOT NULL DEFAULT '',
  recorded_at INTEGER NOT NULL
);
CREATE INDEX idx_consent_contact ON consent_records(contact_id, recorded_at);

CREATE TABLE suppressions (
  phone_e164  TEXT PRIMARY KEY,
  reason      TEXT NOT NULL,
  created_at  INTEGER NOT NULL
);

CREATE TABLE templates (
  id          INTEGER PRIMARY KEY,
  name        TEXT NOT NULL,
  body        TEXT NOT NULL,                 -- supports {{name}} and {{attr.key}}
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
);

CREATE TABLE campaigns (
  id           INTEGER PRIMARY KEY,
  name         TEXT NOT NULL,
  template_id  INTEGER REFERENCES templates(id),
  list_id      INTEGER REFERENCES contact_lists(id),
  status       TEXT NOT NULL DEFAULT 'draft'
               CHECK (status IN ('draft','running','paused','completed','cancelled')),
  mode         TEXT NOT NULL DEFAULT 'local' CHECK (mode IN ('local','cloud')),
  min_delay_ms INTEGER NOT NULL DEFAULT 8000,
  max_delay_ms INTEGER NOT NULL DEFAULT 20000,
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER NOT NULL,
  started_at   INTEGER,
  completed_at INTEGER
);

-- One row per recipient per campaign. Doubles as the persistent queue and the
-- message history. status transitions:
--   pending -> sending -> sent | failed | unknown
--   pending -> skipped (suppressed / no consent) | cancelled
-- 'unknown' means the request may have reached WAHA but we never saw the
-- outcome (crash, timeout). Unknown rows are NEVER resent automatically.
CREATE TABLE messages (
  id               INTEGER PRIMARY KEY,
  campaign_id      INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
  contact_id       INTEGER REFERENCES contacts(id) ON DELETE SET NULL,
  chat_id          TEXT NOT NULL,           -- 919876543210@c.us
  body             TEXT,                    -- purged after retention window
  status           TEXT NOT NULL DEFAULT 'pending'
                   CHECK (status IN ('pending','sending','sent','failed','unknown','skipped','cancelled')),
  attempts         INTEGER NOT NULL DEFAULT 0,
  next_attempt_at  INTEGER NOT NULL DEFAULT 0,
  idempotency_key  TEXT NOT NULL UNIQUE,
  quota_reservation TEXT,                   -- cloud reservation id, if any
  waha_message_id  TEXT,
  last_error       TEXT,
  created_at       INTEGER NOT NULL,
  updated_at       INTEGER NOT NULL,
  sent_at          INTEGER,
  body_purged_at   INTEGER,
  UNIQUE (campaign_id, chat_id)
);
CREATE INDEX idx_messages_queue ON messages(status, next_attempt_at);
CREATE INDEX idx_messages_campaign ON messages(campaign_id, status);

CREATE TABLE delivery_events (
  id          INTEGER PRIMARY KEY,
  message_id  INTEGER NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
  event       TEXT NOT NULL,                -- sent, delivered, read, failed, ack:<n>
  payload     TEXT NOT NULL DEFAULT '{}',
  created_at  INTEGER NOT NULL
);
CREATE INDEX idx_events_message ON delivery_events(message_id);
CREATE INDEX idx_events_created ON delivery_events(created_at);

CREATE TABLE attachments (
  id          INTEGER PRIMARY KEY,
  campaign_id INTEGER REFERENCES campaigns(id) ON DELETE CASCADE,
  file_name   TEXT NOT NULL,
  mime_type   TEXT NOT NULL,
  local_path  TEXT NOT NULL,                -- inside <data>/attachments
  temporary   INTEGER NOT NULL DEFAULT 0,
  created_at  INTEGER NOT NULL
);

CREATE TABLE app_logs (
  id          INTEGER PRIMARY KEY,
  level       TEXT NOT NULL,
  message     TEXT NOT NULL,
  created_at  INTEGER NOT NULL
);
CREATE INDEX idx_logs_created ON app_logs(created_at);

CREATE TABLE sync_state (
  key         TEXT PRIMARY KEY,
  value       TEXT NOT NULL,
  updated_at  INTEGER NOT NULL
);
