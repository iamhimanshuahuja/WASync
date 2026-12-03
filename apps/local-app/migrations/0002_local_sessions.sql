-- Dashboard sessions. Only a SHA-256 hash of the cookie value is stored.
CREATE TABLE local_sessions (
  token_hash  TEXT PRIMARY KEY,
  csrf_token  TEXT NOT NULL,
  created_at  INTEGER NOT NULL,
  expires_at  INTEGER NOT NULL
);
