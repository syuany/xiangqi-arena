package lobby

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"xiangqi-arena/internal/match"
)

const mysqlOpTimeout = 5 * time.Second

// WithMySQL 启用基于 MySQL 单行读写的持久化后端（替代全量 users.json 写盘）。
// 若首次启动时 MySQL 表为空且同时配置了 WithStateFile，将自动一次性迁移历史 users.json 数据。
func WithMySQL(db *sql.DB) UserStoreOption {
	return func(s *UserStore) {
		s.db = db
	}
}

func (s *UserStore) ensureMySQLSchema() error {
	ctx, cancel := context.WithTimeout(context.Background(), mysqlOpTimeout)
	defer cancel()

	const createProfilesSQL = `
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
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`

	const createSettlementsSQL = `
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
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`

	if _, err := s.db.ExecContext(ctx, createProfilesSQL); err != nil {
		return fmt.Errorf("create user_profiles table: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, createSettlementsSQL); err != nil {
		return fmt.Errorf("create match_settlements table: %w", err)
	}
	return nil
}

func (s *UserStore) loadFromMySQL() error {
	if err := s.ensureMySQLSchema(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	rows, err := s.db.QueryContext(ctx, `
		SELECT uid, username, password_hash, nickname, is_guest, avatar_id,
		       elo, wins, losses, draws, pve_stats_json, pvp_stats_json,
		       last_active_at, rename_week, rename_used_this_week,
		       extra_rename_credits, escape_count
		FROM user_profiles`)
	if err != nil {
		return fmt.Errorf("query user_profiles: %w", err)
	}
	defer rows.Close()

	now := s.nowFunc()
	nowMs := now.UnixMilli()
	var expiredUIDs []int64

	for rows.Next() {
		var (
			u           User
			pveJSON     string
			pvpJSON     string
			isGuestInt  int
			renameUsedI int
		)
		if err := rows.Scan(
			&u.UID, &u.Username, &u.PasswordHash, &u.Nickname, &isGuestInt, &u.AvatarID,
			&u.ELO, &u.Wins, &u.Losses, &u.Draws, &pveJSON, &pvpJSON,
			&u.LastActiveAt, &u.RenameWeek, &renameUsedI,
			&u.ExtraRenameCredits, &u.EscapeCount,
		); err != nil {
			return fmt.Errorf("scan user_profiles: %w", err)
		}
		if u.UID <= 0 {
			continue
		}
		u.IsGuest = isGuestInt != 0
		u.RenameUsedThisWeek = renameUsedI != 0
		if strings.TrimSpace(pveJSON) != "" {
			_ = json.Unmarshal([]byte(pveJSON), &u.PvEStats)
		}
		if strings.TrimSpace(pvpJSON) != "" {
			_ = json.Unmarshal([]byte(pvpJSON), &u.PvPStats)
		}
		if u.ELO <= 0 {
			u.ELO = match.DefaultELO
		}
		if u.LastActiveAt <= 0 {
			u.LastActiveAt = nowMs
		}
		if u.UID >= s.nextUID {
			s.nextUID = u.UID + 1
		}
		if s.isExpiredGuestLocked(&u, now) {
			if err := s.archiveDeletedGuestLocked(u, now, "inactive_ttl_load"); err == nil {
				expiredUIDs = append(expiredUIDs, u.UID)
				continue
			}
		}
		cp := u
		s.byUID[cp.UID] = &cp
		if cp.Nickname != "" {
			if _, taken := s.byNickname[cp.Nickname]; !taken {
				s.byNickname[cp.Nickname] = cp.UID
			}
		}
		if normUser := normalizeUsername(cp.Username); normUser != "" {
			if _, taken := s.byUsername[normUser]; !taken {
				s.byUsername[normUser] = cp.UID
			}
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate user_profiles: %w", err)
	}

	sRows, err := s.db.QueryContext(ctx, `
		SELECT match_id, red_uid, black_uid, red_elo, black_elo, red_delta, black_delta, winner_side
		FROM match_settlements`)
	if err != nil {
		return fmt.Errorf("query match_settlements: %w", err)
	}
	defer sRows.Close()

	for sRows.Next() {
		var st Settlement
		if err := sRows.Scan(
			&st.MatchID, &st.RedUID, &st.BlackUID,
			&st.RedELO, &st.BlackELO, &st.RedDelta, &st.BlackDelta, &st.WinnerSide,
		); err != nil {
			return fmt.Errorf("scan match_settlements: %w", err)
		}
		if st.MatchID != "" {
			s.settled[st.MatchID] = st
		}
	}
	if err := sRows.Err(); err != nil {
		return fmt.Errorf("iterate match_settlements: %w", err)
	}

	for _, uid := range expiredUIDs {
		_ = s.deleteUserMySQL(uid)
	}

	// 一次性自动迁移：若 MySQL 尚无数据且本地存在历史 users.json，导入至 MySQL。
	if len(s.byUID) == 0 && len(s.settled) == 0 && s.stateFile != "" {
		if err := s.loadFromDiskNoPersist(); err != nil {
			return err
		}
		for _, u := range s.byUID {
			if err := s.upsertUserMySQL(*u); err != nil {
				return fmt.Errorf("migrate user %d to mysql: %w", u.UID, err)
			}
		}
		for _, st := range s.settled {
			if err := s.upsertSettlementMySQL(st); err != nil {
				return fmt.Errorf("migrate settlement %s to mysql: %w", st.MatchID, err)
			}
		}
	}

	return nil
}

func (s *UserStore) upsertUserMySQL(u User) error {
	if s.db == nil {
		return nil
	}
	pveBytes, _ := json.Marshal(u.PvEStats)
	pvpBytes, _ := json.Marshal(u.PvPStats)

	ctx, cancel := context.WithTimeout(context.Background(), mysqlOpTimeout)
	defer cancel()

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO user_profiles (
			uid, username, password_hash, nickname, is_guest, avatar_id,
			elo, wins, losses, draws, pve_stats_json, pvp_stats_json,
			last_active_at, rename_week, rename_used_this_week,
			extra_rename_credits, escape_count
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			username = VALUES(username),
			password_hash = VALUES(password_hash),
			nickname = VALUES(nickname),
			is_guest = VALUES(is_guest),
			avatar_id = VALUES(avatar_id),
			elo = VALUES(elo),
			wins = VALUES(wins),
			losses = VALUES(losses),
			draws = VALUES(draws),
			pve_stats_json = VALUES(pve_stats_json),
			pvp_stats_json = VALUES(pvp_stats_json),
			last_active_at = VALUES(last_active_at),
			rename_week = VALUES(rename_week),
			rename_used_this_week = VALUES(rename_used_this_week),
			extra_rename_credits = VALUES(extra_rename_credits),
			escape_count = VALUES(escape_count)`,
		u.UID, u.Username, u.PasswordHash, u.Nickname, boolToTinyInt(u.IsGuest), u.AvatarID,
		u.ELO, u.Wins, u.Losses, u.Draws, string(pveBytes), string(pvpBytes),
		u.LastActiveAt, u.RenameWeek, boolToTinyInt(u.RenameUsedThisWeek),
		u.ExtraRenameCredits, u.EscapeCount,
	)
	return err
}

func (s *UserStore) upsertSettlementMySQL(st Settlement) error {
	if s.db == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), mysqlOpTimeout)
	defer cancel()

	_, err := s.db.ExecContext(ctx, `
		INSERT IGNORE INTO match_settlements (
			match_id, red_uid, black_uid, red_elo, black_elo, red_delta, black_delta, winner_side
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		st.MatchID, st.RedUID, st.BlackUID,
		st.RedELO, st.BlackELO, st.RedDelta, st.BlackDelta, st.WinnerSide,
	)
	return err
}

func (s *UserStore) deleteUserMySQL(uid int64) error {
	if s.db == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), mysqlOpTimeout)
	defer cancel()

	_, err := s.db.ExecContext(ctx, `DELETE FROM user_profiles WHERE uid = ?`, uid)
	return err
}

func boolToTinyInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
