-- Timestamps are Unix milliseconds.

CREATE TABLE meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
) STRICT;

CREATE TABLE users (
  id            INTEGER PRIMARY KEY,
  username      TEXT    NOT NULL UNIQUE,
  role          TEXT    NOT NULL CHECK (role IN ('admin', 'user')),
  -- PHC-style string; see nativeadmin/password.go for the accepted schemes.
  password_hash TEXT    NOT NULL,
  totp_secret   TEXT,
  -- Last accepted TOTP time step, so a code cannot be replayed.
  totp_step     INTEGER NOT NULL DEFAULT 0,
  created_by    TEXT    NOT NULL DEFAULT '',
  created_at    INTEGER NOT NULL,
  last_login_at INTEGER
) STRICT;

CREATE TABLE accounts (
  id                TEXT    PRIMARY KEY,
  platform          TEXT    NOT NULL CHECK (platform IN ('netease', 'tencent', 'kugou', 'qishui')),
  -- AES-256-GCM sealed cookie bound to id and platform; the key is kept outside the database.
  credential        TEXT    NOT NULL,
  note              TEXT    NOT NULL DEFAULT '',
  active            INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
  -- NULL until the account has been checked upstream.
  valid             INTEGER CHECK (valid IN (0, 1)),
  validation_error  TEXT    NOT NULL DEFAULT '',
  validated_at      INTEGER,
  upstream_user_id  TEXT    NOT NULL DEFAULT '',
  nickname          TEXT    NOT NULL DEFAULT '',
  membership        TEXT    NOT NULL DEFAULT 'free' CHECK (membership IN ('free', 'vip', 'svip')),
  source            TEXT    NOT NULL DEFAULT 'admin' CHECK (source IN ('admin', 'contribution')),
  contribution_key  TEXT    UNIQUE,
  contributor       TEXT    NOT NULL DEFAULT '',
  revoke_token_hash BLOB    UNIQUE,
  fm_priority       INTEGER NOT NULL DEFAULT 0 CHECK (fm_priority IN (0, 1)),
  created_by        TEXT    NOT NULL DEFAULT '',
  created_at        INTEGER NOT NULL,
  updated_at        INTEGER NOT NULL
) STRICT;

CREATE UNIQUE INDEX accounts_one_fm_priority ON accounts (platform) WHERE fm_priority = 1;
CREATE INDEX accounts_upstream_user ON accounts (platform, upstream_user_id) WHERE upstream_user_id <> '';

CREATE TABLE api_tokens (
  id           TEXT    PRIMARY KEY,
  name         TEXT    NOT NULL,
  -- SHA-256 of the bearer token; the token itself is shown once and never stored.
  token_hash   BLOB    NOT NULL UNIQUE,
  created_by   TEXT    NOT NULL DEFAULT '',
  created_at   INTEGER NOT NULL,
  last_used_at INTEGER,
  usage_count  INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE TABLE settings (
  id                    INTEGER PRIMARY KEY CHECK (id = 1),
  admin_path            TEXT    NOT NULL DEFAULT 'admin',
  openmusic_auth        INTEGER NOT NULL DEFAULT 1 CHECK (openmusic_auth IN (0, 1)),
  backup_enabled        INTEGER NOT NULL DEFAULT 1 CHECK (backup_enabled IN (0, 1)),
  qishui_signer_url     TEXT    NOT NULL DEFAULT '',
  loudness_service_url  TEXT    NOT NULL DEFAULT '',
  monitor_enabled       INTEGER NOT NULL DEFAULT 0 CHECK (monitor_enabled IN (0, 1)),
  monitor_interval      INTEGER NOT NULL DEFAULT 60 CHECK (monitor_interval BETWEEN 5 AND 1440),
  webhook_enabled       INTEGER NOT NULL DEFAULT 0 CHECK (webhook_enabled IN (0, 1)),
  webhook_url           TEXT    NOT NULL DEFAULT '',
  webhook_content_type  TEXT    NOT NULL DEFAULT 'application/json',
  webhook_headers       TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(webhook_headers)),
  webhook_body_template TEXT    NOT NULL DEFAULT ''
) STRICT;

INSERT INTO settings (id) VALUES (1);

CREATE TABLE monitor_events (
  id            INTEGER PRIMARY KEY,
  at            INTEGER NOT NULL,
  type          TEXT    NOT NULL,
  account_id    TEXT    NOT NULL DEFAULT '',
  platform      TEXT    NOT NULL DEFAULT '',
  note          TEXT    NOT NULL DEFAULT '',
  success       INTEGER CHECK (success IN (0, 1)),
  total_checked INTEGER,
  errors        INTEGER
) STRICT;
