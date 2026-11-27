-- Xiangqi Arena 核心表结构初始化 (MySQL 8.0)

CREATE DATABASE IF NOT EXISTS xiangqi_arena
  DEFAULT CHARACTER SET utf8mb4
  DEFAULT COLLATE utf8mb4_unicode_ci;

USE xiangqi_arena;

-- 1. 用户基础与战绩表
CREATE TABLE IF NOT EXISTS users (
  uid BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  username VARCHAR(64) NOT NULL,
  password_hash VARCHAR(255) NOT NULL,
  nickname VARCHAR(64) NOT NULL,
  avatar_url VARCHAR(255) NOT NULL DEFAULT '',
  elo_jieqi INT NOT NULL DEFAULT 1200,
  elo_xiangqi INT NOT NULL DEFAULT 1200,
  wins INT NOT NULL DEFAULT 0,
  losses INT NOT NULL DEFAULT 0,
  draws INT NOT NULL DEFAULT 0,
  created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (uid),
  UNIQUE KEY uk_username (username),
  KEY idx_elo_jieqi (elo_jieqi)
) ENGINE=InnoDB;

-- 2. 积分钱包表（条件更新防负积分: WHERE uid = ? AND points >= ?）
CREATE TABLE IF NOT EXISTS user_wallets (
  uid BIGINT UNSIGNED NOT NULL,
  points BIGINT NOT NULL DEFAULT 1000,
  version INT NOT NULL DEFAULT 0,
  updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (uid)
) ENGINE=InnoDB;

-- 3. 商城皮肤配置表
CREATE TABLE IF NOT EXISTS skins (
  skin_id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  name VARCHAR(64) NOT NULL,
  category TINYINT NOT NULL COMMENT '1=棋盘, 2=棋子, 3=头像框',
  price_points BIGINT NOT NULL,
  asset_key VARCHAR(128) NOT NULL,
  is_active TINYINT(1) NOT NULL DEFAULT 1,
  PRIMARY KEY (skin_id)
) ENGINE=InnoDB;

-- 4. 用户皮肤背包与装备表
CREATE TABLE IF NOT EXISTS user_inventory (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  uid BIGINT UNSIGNED NOT NULL,
  skin_id BIGINT UNSIGNED NOT NULL,
  equipped TINYINT(1) NOT NULL DEFAULT 0,
  acquired_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_uid_skin (uid, skin_id)
) ENGINE=InnoDB;

-- 5. 商城兑换幂等订单表
CREATE TABLE IF NOT EXISTS shop_orders (
  order_no VARCHAR(64) NOT NULL COMMENT '幂等订单号',
  uid BIGINT UNSIGNED NOT NULL,
  skin_id BIGINT UNSIGNED NOT NULL,
  cost_points BIGINT NOT NULL,
  status TINYINT NOT NULL DEFAULT 1 COMMENT '1=成功, 2=退款',
  created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (order_no),
  KEY idx_uid_created (uid, created_at)
) ENGINE=InnoDB;

-- 6. 对局记录与结算幂等表
CREATE TABLE IF NOT EXISTS matches (
  match_id VARCHAR(64) NOT NULL COMMENT '全局唯一对局号（用于结算幂等）',
  mode TINYINT NOT NULL COMMENT '1=揭棋, 2=象棋, 3=翻翻棋',
  red_uid BIGINT UNSIGNED NOT NULL,
  black_uid BIGINT UNSIGNED NOT NULL,
  black_is_bot TINYINT(1) NOT NULL DEFAULT 0,
  winner_side TINYINT NOT NULL DEFAULT 0 COMMENT '0=和, 1=红, 2=黑',
  end_reason TINYINT NOT NULL,
  red_elo_delta INT NOT NULL DEFAULT 0,
  black_elo_delta INT NOT NULL DEFAULT 0,
  moves_json JSON NULL,
  ai_review_markdown MEDIUMTEXT NULL,
  finished_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (match_id),
  KEY idx_red_uid (red_uid, finished_at),
  KEY idx_black_uid (black_uid, finished_at)
) ENGINE=InnoDB;

-- 初始商城皮肤数据（3 套经典 + 7 套天天象棋参考棋盘 + 4 套天天象棋参考棋子）
INSERT IGNORE INTO skins (skin_id, name, category, price_points, asset_key) VALUES
  (1, '经典红木棋盘', 1, 0, 'board_classic_wood'),
  (2, '青花瓷韵棋盘', 1, 500, 'board_blue_porcelain'),
  (3, '墨玉鎏金棋盘', 1, 1200, 'board_jade_gold'),
  (4, '游园惊梦棋盘', 1, 800, 'board_peony_garden'),
  (5, '鎏金岁月棋盘', 1, 1200, 'board_gilded_years'),
  (6, '龙腾天坛棋盘', 1, 1500, 'board_dragon_tiantan'),
  (7, '皮影戏棋盘', 1, 1600, 'board_shadow_puppet'),
  (8, '朱漆雕龙棋盘', 1, 1500, 'board_cinnabar_dragon'),
  (9, '问道武当棋盘', 1, 1800, 'board_wudang_ink'),
  (10, '盘古开天棋盘', 1, 1800, 'board_pangu_stone'),
  (101, '传统檀木棋子', 2, 0, 'piece_classic_wood'),
  (102, '翡翠玉石棋子', 2, 800, 'piece_emerald_jade'),
  (103, '玄铁战甲棋子', 2, 1500, 'piece_obsidian_iron'),
  (104, '宋韵通宝棋子', 2, 1000, 'piece_song_coin'),
  (105, '林间石径棋子', 2, 800, 'piece_forest_stone'),
  (106, '烽火棋驹棋子', 2, 1400, 'piece_beacon_gold'),
  (107, '墨染武当棋子', 2, 1500, 'piece_wudang_ink');
