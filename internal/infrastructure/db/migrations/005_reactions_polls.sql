-- Emoji reactions and polls.

CREATE TABLE IF NOT EXISTS reactions (
  object VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  actor VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  emoji VARCHAR(64) NOT NULL,
  activity_id VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
  created_at DATETIME NOT NULL,
  PRIMARY KEY (object, actor, emoji),
  INDEX idx_react_actor (actor),
  INDEX idx_react_activity (activity_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS polls (
  status_uri VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL PRIMARY KEY,
  options TEXT NOT NULL,
  multiple TINYINT(1) NOT NULL DEFAULT 0,
  expires_at DATETIME NULL,
  voters_count INT NOT NULL DEFAULT 0,
  updated_at DATETIME NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS poll_votes (
  status_uri VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  actor VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  choice INT NOT NULL,
  created_at DATETIME NOT NULL,
  PRIMARY KEY (status_uri, actor, choice),
  INDEX idx_votes_actor (actor)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

ALTER TABLE notifications ADD COLUMN IF NOT EXISTS extra VARCHAR(64) NOT NULL DEFAULT ''
