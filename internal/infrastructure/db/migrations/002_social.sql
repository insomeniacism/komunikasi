-- Social graph & federation. URI columns use ascii so composite keys fit InnoDB limits.

CREATE TABLE IF NOT EXISTS schema_migrations (
  version VARCHAR(64) PRIMARY KEY,
  applied_at DATETIME NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

ALTER TABLE remote_actors
  ADD COLUMN IF NOT EXISTS display_name VARCHAR(255) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS bio TEXT NULL,
  ADD COLUMN IF NOT EXISTS url VARCHAR(512) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS outbox_url VARCHAR(512) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS followers_url VARCHAR(512) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS key_id VARCHAR(512) NOT NULL DEFAULT '';

-- The 001 placeholder table was never used, so replace it with a URI-based graph
-- that covers local<->local and local<->remote follows alike.
DROP TABLE IF EXISTS follows;

CREATE TABLE follows (
  follower VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  followee VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  activity_id VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
  created_at DATETIME NOT NULL,
  PRIMARY KEY (follower, followee),
  INDEX idx_follows_followee (followee, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

ALTER TABLE posts
  ADD COLUMN IF NOT EXISTS content_warning VARCHAR(512) NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS in_reply_to VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS mentions TEXT NULL;

CREATE INDEX IF NOT EXISTS idx_posts_in_reply_to ON posts (in_reply_to);

CREATE TABLE IF NOT EXISTS remote_notes (
  uri VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL PRIMARY KEY,
  actor VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  url VARCHAR(512) NOT NULL DEFAULT '',
  content TEXT NOT NULL,
  content_warning VARCHAR(512) NOT NULL DEFAULT '',
  in_reply_to VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
  visibility VARCHAR(16) NOT NULL DEFAULT 'public',
  published DATETIME NOT NULL,
  created_at DATETIME NOT NULL,
  INDEX idx_rn_actor (actor, published),
  INDEX idx_rn_published (published),
  INDEX idx_rn_reply (in_reply_to)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS interactions (
  type VARCHAR(16) CHARACTER SET ascii NOT NULL,
  actor VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  object VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  activity_id VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
  created_at DATETIME NOT NULL,
  PRIMARY KEY (type, object, actor),
  INDEX idx_inter_actor (actor, type, created_at),
  INDEX idx_inter_activity (activity_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS notifications (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  user_id VARCHAR(64) NOT NULL,
  type VARCHAR(16) NOT NULL,
  actor VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  object VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
  created_at DATETIME NOT NULL,
  read_at DATETIME NULL,
  INDEX idx_notif_user (user_id, id),
  CONSTRAINT fk_notif_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS deliveries (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  inbox VARCHAR(512) NOT NULL,
  user_id VARCHAR(64) NOT NULL,
  payload MEDIUMTEXT NOT NULL,
  attempts INT NOT NULL DEFAULT 0,
  next_attempt_at DATETIME NOT NULL,
  last_error VARCHAR(512) NOT NULL DEFAULT '',
  created_at DATETIME NOT NULL,
  INDEX idx_deliv_next (next_attempt_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions (expires_at)
