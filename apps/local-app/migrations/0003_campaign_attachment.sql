-- One optional image per campaign, sent with the message text as its caption.
ALTER TABLE campaigns ADD COLUMN attachment_id INTEGER REFERENCES attachments(id);
