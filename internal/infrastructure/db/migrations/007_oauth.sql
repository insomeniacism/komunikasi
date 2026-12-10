-- OAuth apps/tokens for Mastodon-compatible clients, and stable numeric ids for the client API.

CREATE TABLE IF NOT EXISTS oauth_apps (
  client_id VARCHAR(64) CHARACTER SET ascii NOT NULL PRIMARY KEY,
  client_secret_hash CHAR(64) CHARACTER SET ascii NOT NULL,
  name VARCHAR(200) NOT NULL,
  website VARCHAR(500) NOT NULL DEFAULT '',
  redirect_uris TEXT NOT NULL,
  scopes VARCHAR(500) NOT NULL DEFAULT 'read',
  created_at DATETIME NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS oauth_codes (
  code_hash CHAR(64) CHARACTER SET ascii NOT NULL PRIMARY KEY,
  client_id VARCHAR(64) CHARACTER SET ascii NOT NULL,
  user_id VARCHAR(64) NOT NULL,
  redirect_uri TEXT NOT NULL,
  scopes VARCHAR(500) NOT NULL,
  code_challenge VARCHAR(128) CHARACTER SET ascii NOT NULL DEFAULT '',
  challenge_method VARCHAR(8) CHARACTER SET ascii NOT NULL DEFAULT '',
  expires_at DATETIME NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS oauth_tokens (
  token_hash CHAR(64) CHARACTER SET ascii NOT NULL PRIMARY KEY,
  client_id VARCHAR(64) CHARACTER SET ascii NOT NULL,
  user_id VARCHAR(64) NOT NULL DEFAULT '',
  scopes VARCHAR(500) NOT NULL,
  created_at DATETIME NOT NULL,
  INDEX idx_oauth_tokens_user (user_id),
  INDEX idx_oauth_tokens_client (client_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS client_ids (
  id BIGINT UNSIGNED NOT NULL PRIMARY KEY,
  k VARCHAR(600) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  uri VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  booster VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
  UNIQUE KEY uk_client_ids_k (k)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
