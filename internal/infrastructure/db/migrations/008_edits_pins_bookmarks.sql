-- Edits with history, pinned and bookmarked statuses.

ALTER TABLE posts ADD COLUMN IF NOT EXISTS edited_at DATETIME NULL;

ALTER TABLE remote_notes ADD COLUMN IF NOT EXISTS edited_at DATETIME NULL;

CREATE TABLE IF NOT EXISTS status_edits (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  uri VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  content TEXT NOT NULL,
  content_warning VARCHAR(512) NOT NULL DEFAULT '',
  is_sensitive TINYINT(1) NOT NULL DEFAULT 0,
  created_at DATETIME NOT NULL,
  INDEX idx_status_edits_uri (uri, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS pins (
  actor VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  uri VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  created_at DATETIME NOT NULL,
  PRIMARY KEY (actor, uri),
  INDEX idx_pins_uri (uri)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS bookmarks (
  actor VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  uri VARCHAR(512) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  created_at DATETIME NOT NULL,
  PRIMARY KEY (actor, uri),
  INDEX idx_bookmarks_actor_time (actor, created_at),
  INDEX idx_bookmarks_uri (uri)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
