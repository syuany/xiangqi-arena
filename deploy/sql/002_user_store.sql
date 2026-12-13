-- Xiangqi Arena 用户档案与对局结算表 (MySQL 8.0)
-- 替代全量 users.json 同步写盘，支持高并发单行 INSERT/UPDATE 持久化。

USE xiangqi_arena;

CREATE TABLE IF NOT EXISTS user_profiles (
  uid BIGINT NOT NULL,
  username VARCHAR(64) NOT NULL DEFAULT '',
  password_hash VARCHAR(255) NOT NULL DEFAULT '',
  nickname VARCHAR(64) NOT NULL DEFAULT '',
  is_guest TINYINT(1) NOT NULL DEFAULT 0,
  avatar_id MEDIUMTEXT NOT NULL,
  elo INT NOT NULL DEFAULT 1200,
  wins INT NOT NULL DEFAULT 0,
  losses INT NOT NULL DEFAULT 0,
  draws INT NOT NULL DEFAULT 0,
  pve_stats_json TEXT NOT NULL,
  pvp_stats_json TEXT NOT NULL,
  last_active_at BIGINT NOT NULL DEFAULT 0,
  rename_week VARCHAR(16) NOT NULL DEFAULT '',
  rename_used_this_week TINYINT(1) NOT NULL DEFAULT 0,
  extra_rename_credits INT NOT NULL DEFAULT 0,
  escape_count INT NOT NULL DEFAULT 0,
  updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (uid),
  KEY idx_username (username),
  KEY idx_nickname (nickname),
  KEY idx_elo (elo)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS match_settlements (
  match_id VARCHAR(64) NOT NULL,
  red_uid BIGINT NOT NULL,
  black_uid BIGINT NOT NULL,
  red_elo INT NOT NULL,
  black_elo INT NOT NULL,
  red_delta INT NOT NULL,
  black_delta INT NOT NULL,
  winner_side TINYINT NOT NULL,
  settled_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (match_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
