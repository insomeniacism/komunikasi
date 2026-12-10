-- Media attachments (local uploads and remote references), avatars and sensitive flags.

CREATE TABLE IF NOT EXISTS attachments (
  id VARCHAR(64) NOT NULL PRIMARY KEY,
  user_id VARCHAR(64) NOT NULL DEFAULT '',
  status_uri VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
  position INT NOT NULL DEFAULT 0,
  url VARCHAR(1024) NOT NULL,
  file_name VARCHAR(128) NOT NULL DEFAULT '',
  content_type VARCHAR(100) NOT NULL,
  description VARCHAR(1500) NOT NULL DEFAULT '',
  width INT NOT NULL DEFAULT 0,
  height INT NOT NULL DEFAULT 0,
  size INT NOT NULL DEFAULT 0,
  created_at DATETIME NOT NULL,
  INDEX idx_att_status (status_uri, position),
  INDEX idx_att_user (user_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

ALTER TABLE users ADD COLUMN IF NOT EXISTS avatar_url VARCHAR(1024) NOT NULL DEFAULT '';
ALTER TABLE remote_actors ADD COLUMN IF NOT EXISTS avatar_url VARCHAR(1024) NOT NULL DEFAULT '';
ALTER TABLE posts ADD COLUMN IF NOT EXISTS is_sensitive TINYINT(1) NOT NULL DEFAULT 0;
ALTER TABLE remote_notes ADD COLUMN IF NOT EXISTS is_sensitive TINYINT(1) NOT NULL DEFAULT 0
