-- Locked accounts, roles, blocks, mutes, reports, hashtags and direct-message recipients.

ALTER TABLE users
  ADD COLUMN IF NOT EXISTS locked TINYINT(1) NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS role VARCHAR(16) NOT NULL DEFAULT 'user',
  ADD COLUMN IF NOT EXISTS suspended_at DATETIME NULL;

ALTER TABLE remote_actors ADD COLUMN IF NOT EXISTS locked TINYINT(1) NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS blocks (
  actor VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  target VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  activity_id VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
  created_at DATETIME NOT NULL,
  PRIMARY KEY (actor, target),
  INDEX idx_blocks_target (target)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS mutes (
  actor VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  target VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  created_at DATETIME NOT NULL,
  PRIMARY KEY (actor, target)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS reports (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  reporter VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  target VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  statuses TEXT NOT NULL,
  comment TEXT NOT NULL,
  created_at DATETIME NOT NULL,
  resolved_at DATETIME NULL,
  INDEX idx_reports_open (resolved_at, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS status_tags (
  tag VARCHAR(100) NOT NULL,
  uri VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  created_at DATETIME NOT NULL,
  PRIMARY KEY (tag, uri),
  INDEX idx_tags_uri (uri),
  INDEX idx_tags_created (tag, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS status_recipients (
  uri VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  actor VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  PRIMARY KEY (uri, actor),
  INDEX idx_rcpt_actor (actor)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE INDEX IF NOT EXISTS idx_rn_vis ON remote_notes (visibility, published)
