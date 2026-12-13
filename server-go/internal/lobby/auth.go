package lobby

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"xiangqi-arena/internal/match"
)

const (
	// DefaultTokenTTL 是签发 JWT 令牌的默认有效期。
	DefaultTokenTTL = 24 * time.Hour

	// SessionTokenTTL 是非自动登录（单次会话）签发 JWT 的有效期（24 小时）。
	SessionTokenTTL = 24 * time.Hour

	// AutoLoginTokenTTL 是勾选"下次自动登录"后签发 JWT 的有效期（30 天）。
	AutoLoginTokenTTL = 30 * 24 * time.Hour

	// MaxNicknameRunes 是玩家昵称允许的最大字符数。
	MaxNicknameRunes = 32

	// MinRenameRunes / MaxRenameRunes 限制主动改名长度。
	MinRenameRunes = 2
	MaxRenameRunes = 16

	// MinUsernameLen / MaxUsernameLen 限制登录用户名长度（ASCII 字符数）。
	MinUsernameLen = 3
	MaxUsernameLen = 20

	// MinPasswordRunes / MaxPasswordRunes 限制账号密码长度（Unicode 字符数）。
	MinPasswordRunes = 8
	MaxPasswordRunes = 64

	// WeeklyFreeRenames 限制每个自然周（周一 05:00 刷新）免费改名次数。
	WeeklyFreeRenames = 1

	// renameResetHour 为每周免费改名额度刷新的小时数（周一 05:00）。
	renameResetHour = 5

	// MaxPresetAvatarRunes 是预设头像 ID 允许的最大字符数。
	MaxPresetAvatarRunes = 32

	// MaxAvatarDataURLBytes 限制自定义头像 DataURL 的最大字节数（80 KiB）。
	MaxAvatarDataURLBytes = 80 * 1024

	// DefaultGuestInactiveTTL 是匿名游客档超过该时长未活跃后自动清理的默认期限（7 天）。
	DefaultGuestInactiveTTL = 7 * 24 * time.Hour

	// CurrentUserStoreSchemaVersion 表示当前 users.json 持久化结构版本号。
	CurrentUserStoreSchemaVersion = 2

	guestNicknamePrefix                = "游客"
	initialUserUID         int64       = 10001
	jwtAlgorithm                       = "HS256"
	jwtType                            = "JWT"
	maxBcryptPasswordBytes             = 72
	userStateFilePerm      os.FileMode = 0o600
)

var (
	// ErrInvalidSecret 表示 JWT 签名密钥为空。
	ErrInvalidSecret = errors.New("jwt secret must not be empty")

	// ErrInvalidToken 表示 JWT 格式错误、签名校验失败或头部不合法。
	ErrInvalidToken = errors.New("invalid jwt token")

	// ErrTokenExpired 表示 JWT 令牌已超过有效期。
	ErrTokenExpired = errors.New("jwt token expired")

	// ErrInvalidNickname 表示玩家昵称为空或超出长度限制。
	ErrInvalidNickname = errors.New("invalid player nickname")

	// ErrInvalidUsername 表示登录用户名不符合 3~20 位 ASCII 字母/数字/下划线/连字符、字母开头且不以 _/- 结尾或连续重复的规则。
	ErrInvalidUsername = errors.New("invalid username")

	// ErrUsernameTaken 表示目标用户名已被其他账号占用。
	ErrUsernameTaken = errors.New("username already taken")

	// ErrInvalidPassword 表示密码不满足 8~64 位、至少两类字符、无空白/控制字符且不能与用户名相同等安全规则。
	ErrInvalidPassword = errors.New("invalid password")

	// ErrInvalidCredentials 表示用户名不存在或密码校验失败。
	ErrInvalidCredentials = errors.New("invalid username or password")

	// ErrInvalidAvatar 表示头像 ID 或自定义图片 DataURL 格式不合法或超出大小限制。
	ErrInvalidAvatar = errors.New("头像格式不支持或图片过大")

	// ErrNicknameTaken 表示目标昵称已被其他玩家占用。
	ErrNicknameTaken = errors.New("该昵称已被使用")

	// ErrRenameLimitExceeded 表示当前剩余改名次数不足。
	ErrRenameLimitExceeded = errors.New("当前剩余改名次数不足，可在商城兑换改名卡")

	// ErrInvalidRenameCredit 表示发放的额外改名次数不合法（必须大于 0）。
	ErrInvalidRenameCredit = errors.New("invalid rename credit delta")

	// ErrUserNotFound 表示用户不存在。
	ErrUserNotFound = errors.New("user not found")

	// ErrNotGuestUser 表示目标账号已是正式账号，无需执行游客升级。
	ErrNotGuestUser = errors.New("user is not a guest")

	// ErrArchivedUserNotFound 表示在已删除游客归档日志中未找到目标 UID。
	ErrArchivedUserNotFound = errors.New("archived guest user not found")

	// ErrInvalidMatchID 表示对局结算时缺少有效的 match_id。
	ErrInvalidMatchID = errors.New("invalid match id")

	// ErrSamePlayerMatch 表示红黑双方 UID 相同，无法作为有效对局结算。
	ErrSamePlayerMatch = errors.New("red and black player uid must differ")
)

type jwtClaims struct {
	UID      int64  `json:"uid"`
	Nickname string `json:"nickname"`
	jwt.RegisteredClaims
}

// Claims 表示 JWT 令牌中携带的玩家身份载荷。
type Claims struct {
	UID       int64  `json:"uid"`
	Nickname  string `json:"nickname"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// TokenOption 用于配置 TokenManager 的可选行为。
type TokenOption func(*TokenManager)

// WithTokenNowFunc 注入自定义时钟函数，便于确定性测试 JWT 过期逻辑。
func WithTokenNowFunc(fn func() time.Time) TokenOption {
	return func(m *TokenManager) {
		if fn != nil {
			m.nowFunc = fn
		}
	}
}

// TokenManager 基于 github.com/golang-jwt/jwt/v5 提供标准 HS256 JWT 签发与校验能力。
type TokenManager struct {
	secret  []byte
	ttl     time.Duration
	nowFunc func() time.Time
}

// NewTokenManager 创建一个 HS256 JWT 令牌管理器。
func NewTokenManager(secret string, ttl time.Duration, opts ...TokenOption) *TokenManager {
	if ttl <= 0 {
		ttl = DefaultTokenTTL
	}
	m := &TokenManager{
		secret:  []byte(secret),
		ttl:     ttl,
		nowFunc: time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	return m
}

// Sign 为指定玩家签发默认有效期的 HS256 JWT 字符串。
func (m *TokenManager) Sign(uid int64, nickname string) (string, error) {
	return m.SignWithTTL(uid, nickname, m.ttl)
}

// SignWithTTL 为指定玩家签发指定有效期的 HS256 JWT 字符串（ttl <= 0 时回退至默认有效期）。
func (m *TokenManager) SignWithTTL(uid int64, nickname string, ttl time.Duration) (string, error) {
	if len(m.secret) == 0 {
		return "", ErrInvalidSecret
	}
	if uid <= 0 {
		return "", fmt.Errorf("%w: non-positive uid", ErrInvalidToken)
	}
	if ttl <= 0 {
		ttl = m.ttl
	}

	now := m.nowFunc().UTC()
	jc := jwtClaims{
		UID:      uid,
		Nickname: nickname,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jc)
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", fmt.Errorf("sign jwt token: %w", err)
	}
	return signed, nil
}

// Verify 校验 HS256 JWT 签名与有效期，并解析玩家身份载荷。
func (m *TokenManager) Verify(token string) (Claims, error) {
	if len(m.secret) == 0 {
		return Claims{}, ErrInvalidSecret
	}

	var jc jwtClaims
	parsed, err := jwt.ParseWithClaims(
		token,
		&jc,
		func(t *jwt.Token) (any, error) {
			if t.Method != jwt.SigningMethodHS256 {
				return nil, ErrInvalidToken
			}
			return m.secret, nil
		},
		jwt.WithValidMethods([]string{jwtAlgorithm}),
		jwt.WithTimeFunc(func() time.Time { return m.nowFunc().UTC() }),
		jwt.WithExpirationRequired(),
	)

	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			if jc.UID <= 0 || jc.ExpiresAt == nil || jc.ExpiresAt.Unix() <= 0 {
				return Claims{}, ErrInvalidToken
			}
			if parsed != nil {
				if typ, ok := parsed.Header["typ"].(string); !ok || typ != jwtType {
					return Claims{}, ErrInvalidToken
				}
			}
			return Claims{}, ErrTokenExpired
		}
		return Claims{}, ErrInvalidToken
	}

	if parsed == nil || !parsed.Valid {
		return Claims{}, ErrInvalidToken
	}
	if typ, ok := parsed.Header["typ"].(string); !ok || typ != jwtType {
		return Claims{}, ErrInvalidToken
	}
	if jc.UID <= 0 || jc.ExpiresAt == nil || jc.ExpiresAt.Unix() <= 0 {
		return Claims{}, ErrInvalidToken
	}
	if m.nowFunc().UTC().Unix() >= jc.ExpiresAt.Unix() {
		return Claims{}, ErrTokenExpired
	}

	var issuedAt int64
	if jc.IssuedAt != nil {
		issuedAt = jc.IssuedAt.Unix()
	}
	return Claims{
		UID:       jc.UID,
		Nickname:  jc.Nickname,
		IssuedAt:  issuedAt,
		ExpiresAt: jc.ExpiresAt.Unix(),
	}, nil
}

// DifficultyRecord 记录单个 AI 难度下的胜/负/和场次。
type DifficultyRecord struct {
	Wins   int32 `json:"wins"`
	Losses int32 `json:"losses"`
	Draws  int32 `json:"draws"`
}

// PvEStats 记录玩家在不同 AI 难度下的人机对战战绩。
type PvEStats struct {
	Easy   DifficultyRecord `json:"easy"`
	Medium DifficultyRecord `json:"medium"`
	Master DifficultyRecord `json:"master"`
}

// User 表示大厅中存储的玩家基础档案与战绩。
type User struct {
	UID                int64            `json:"uid"`
	Username           string           `json:"username,omitempty"`
	PasswordHash       string           `json:"password_hash,omitempty"`
	Nickname           string           `json:"nickname"`
	IsGuest            bool             `json:"is_guest,omitempty"`
	AvatarID           string           `json:"avatar_id,omitempty"`
	ELO                int32            `json:"elo"`
	Wins               int32            `json:"wins"`
	Losses             int32            `json:"losses"`
	Draws              int32            `json:"draws"`
	PvEStats           PvEStats         `json:"pve_stats,omitempty"`
	PvPStats           DifficultyRecord `json:"pvp_stats,omitempty"`
	LastActiveAt       int64            `json:"last_active_at,omitempty"`
	RenameWeek         string           `json:"rename_week,omitempty"`
	RenameUsedThisWeek bool             `json:"rename_used_this_week,omitempty"`
	ExtraRenameCredits int              `json:"extra_rename_credits,omitempty"`
	EscapeCount        int              `json:"escape_count,omitempty"`
}

// DeletedGuestRecord 表示过期游客被清理前写入归档日志（JSONL）的完整用户快照。
type DeletedGuestRecord struct {
	DeletedAt int64  `json:"deleted_at"`
	Reason    string `json:"reason"`
	User      User   `json:"user"`
}

// Settlement 记录单场对局的幂等 ELO 结算结果。
type Settlement struct {
	MatchID    string `json:"match_id"`
	RedUID     int64  `json:"red_uid"`
	BlackUID   int64  `json:"black_uid"`
	RedELO     int32  `json:"red_elo"`
	BlackELO   int32  `json:"black_elo"`
	RedDelta   int32  `json:"red_delta"`
	BlackDelta int32  `json:"black_delta"`
	WinnerSide int32  `json:"winner_side"` // 0=和棋, 1=红胜, 2=黑胜
}

// UserStoreOption 用于配置 UserStore 的可选持久化行为。
type UserStoreOption func(*UserStore)

// WithStateFile 启用基于原子临时文件 + Rename 的用户档案 JSON 持久化。
func WithStateFile(path string) UserStoreOption {
	return func(s *UserStore) {
		s.stateFile = strings.TrimSpace(path)
	}
}

// WithDeletedArchiveFile 配置过期游客清理前的 JSONL 归档日志路径。
func WithDeletedArchiveFile(path string) UserStoreOption {
	return func(s *UserStore) {
		s.deletedArchiveFile = strings.TrimSpace(path)
	}
}

// WithUserStoreNowFunc 注入自定义时钟函数，便于确定性测试游客清理与跨天改名限额。
func WithUserStoreNowFunc(fn func() time.Time) UserStoreOption {
	return func(s *UserStore) {
		if fn != nil {
			s.nowFunc = fn
		}
	}
}

// WithGuestInactiveTTL 配置匿名游客档不活跃自动清理阈值（默认 7 天）。
func WithGuestInactiveTTL(ttl time.Duration) UserStoreOption {
	return func(s *UserStore) {
		if ttl > 0 {
			s.guestTTL = ttl
		}
	}
}

// WithProtectedNicknames 配置免于不活跃自动清理的受保护账号昵称（不区分大小写）。
func WithProtectedNicknames(nicks ...string) UserStoreOption {
	return func(s *UserStore) {
		set := make(map[string]struct{}, len(nicks))
		for _, n := range nicks {
			if trimmed := strings.ToLower(strings.TrimSpace(n)); trimmed != "" {
				set[trimmed] = struct{}{}
			}
		}
		s.protectedNicks = set
	}
}

type persistedUserStore struct {
	SchemaVersion int                   `json:"schema_version,omitempty"`
	NextUID       int64                 `json:"next_uid"`
	Users         []User                `json:"users"`
	Settled       map[string]Settlement `json:"settled"`
}

// UserStore 提供线程安全的玩家登录/注册、按 UID 查询与按 match_id 幂等结算能力。
type UserStore struct {
	mu                 sync.RWMutex
	db                 *sql.DB
	stateFile          string
	deletedArchiveFile string
	loadErr            error
	nowFunc            func() time.Time
	guestTTL           time.Duration
	protectedNicks     map[string]struct{}
	nextUID            int64
	byUID              map[int64]*User
	byNickname         map[string]int64
	byUsername         map[string]int64
	settled            map[string]Settlement
}

// NewUserStore 创建一个用户存储实例；配置 WithMySQL 时优先使用 MySQL 单行持久化，
// 否则若配置 WithStateFile 时启动自动加载历史 JSON 档案。
func NewUserStore(opts ...UserStoreOption) *UserStore {
	s := &UserStore{
		nowFunc:        time.Now,
		guestTTL:       DefaultGuestInactiveTTL,
		protectedNicks: map[string]struct{}{"dev": {}},
		nextUID:        initialUserUID,
		byUID:          make(map[int64]*User),
		byNickname:     make(map[string]int64),
		byUsername:     make(map[string]int64),
		settled:        make(map[string]Settlement),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	if s.stateFile != "" && s.deletedArchiveFile == "" {
		s.deletedArchiveFile = filepath.Join(filepath.Dir(s.stateFile), "deleted_guests.jsonl")
	}
	if s.db != nil {
		s.loadErr = s.loadFromMySQL()
	} else if s.stateFile != "" {
		s.loadErr = s.loadFromDisk()
	}
	return s
}

// LoadErr 返回启动时加载持久化文件的错误（若文件不存在则为 nil）。
func (s *UserStore) LoadErr() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.loadErr
}

// AllUsers 返回当前所有已注册玩家的副本列表（用于启动时重建排行榜）。
func (s *UserStore) AllUsers() []User {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]User, 0, len(s.byUID))
	for _, u := range s.byUID {
		out = append(out, *u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UID < out[j].UID })
	return out
}

// IsGuestNickname 判断昵称是否以匿名游客前缀开头。
func IsGuestNickname(nickname string) bool {
	return strings.HasPrefix(strings.TrimSpace(nickname), guestNicknamePrefix)
}

func (s *UserStore) loadFromDisk() error {
	needPersist, err := s.loadFromDiskInternal()
	if err != nil {
		return err
	}
	if needPersist {
		_ = s.persistLocked()
	}
	return nil
}

func (s *UserStore) loadFromDiskNoPersist() error {
	_, err := s.loadFromDiskInternal()
	return err
}

func (s *UserStore) loadFromDiskInternal() (bool, error) {
	raw, err := os.ReadFile(s.stateFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("read user state file %q: %w", s.stateFile, err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return false, nil
	}
	var st persistedUserStore
	if err := json.Unmarshal(raw, &st); err != nil {
		return false, fmt.Errorf("parse user state file %q: %w", s.stateFile, err)
	}
	if st.NextUID > s.nextUID {
		s.nextUID = st.NextUID
	}
	migratedV1 := st.SchemaVersion < 1
	migratedV2 := st.SchemaVersion < CurrentUserStoreSchemaVersion
	now := s.nowFunc()
	nowMs := now.UnixMilli()
	pruned := false
	loadedUIDs := make([]int64, 0, len(st.Users))
	for _, u := range st.Users {
		if u.UID <= 0 {
			continue
		}
		cp := u
		if migratedV1 {
			cp.IsGuest = IsGuestNickname(cp.Nickname) && !s.isProtectedNickLocked(cp.Nickname)
		}
		if cp.ELO <= 0 {
			cp.ELO = match.DefaultELO
		}
		if cp.LastActiveAt <= 0 {
			cp.LastActiveAt = nowMs
		}
		if cp.UID >= s.nextUID {
			s.nextUID = cp.UID + 1
		}
		if s.isExpiredGuestLocked(&cp, now) {
			if err := s.archiveDeletedGuestLocked(cp, now, "inactive_ttl_load"); err == nil {
				pruned = true
				continue
			}
		}
		s.byUID[cp.UID] = &cp
		loadedUIDs = append(loadedUIDs, cp.UID)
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
	if migratedV2 {
		for _, uid := range loadedUIDs {
			u := s.byUID[uid]
			if u == nil || u.IsGuest || u.Username != "" {
				continue
			}
			if _, vErr := ValidateUsername(u.Nickname); vErr != nil {
				continue
			}
			normUser := normalizeUsername(u.Nickname)
			if _, taken := s.byUsername[normUser]; !taken {
				u.Username = normUser
				s.byUsername[normUser] = u.UID
			}
		}
	}
	for matchID, settlement := range st.Settled {
		if matchID != "" {
			s.settled[matchID] = settlement
		}
	}
	return pruned || migratedV1 || migratedV2, nil
}

func (s *UserStore) isProtectedNickLocked(nickname string) bool {
	if len(s.protectedNicks) == 0 {
		return false
	}
	_, ok := s.protectedNicks[strings.ToLower(strings.TrimSpace(nickname))]
	return ok
}

func (s *UserStore) isExpiredGuestLocked(u *User, now time.Time) bool {
	if u == nil || !u.IsGuest || s.guestTTL <= 0 || u.LastActiveAt <= 0 {
		return false
	}
	if s.isProtectedNickLocked(u.Nickname) {
		return false
	}
	return now.Sub(time.UnixMilli(u.LastActiveAt)) > s.guestTTL
}

func (s *UserStore) archiveDeletedGuestLocked(u User, now time.Time, reason string) error {
	if s.deletedArchiveFile == "" {
		return nil
	}
	dir := filepath.Dir(s.deletedArchiveFile)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create deleted archive dir %q: %w", dir, err)
	}
	line, err := json.Marshal(DeletedGuestRecord{
		DeletedAt: now.UnixMilli(),
		Reason:    reason,
		User:      u,
	})
	if err != nil {
		return fmt.Errorf("marshal deleted guest record: %w", err)
	}
	f, err := os.OpenFile(s.deletedArchiveFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("open deleted archive file %q: %w", s.deletedArchiveFile, err)
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		_ = f.Close()
		return fmt.Errorf("write deleted archive file %q: %w", s.deletedArchiveFile, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("sync deleted archive file %q: %w", s.deletedArchiveFile, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close deleted archive file %q: %w", s.deletedArchiveFile, err)
	}
	return nil
}

// CleanupInactiveGuests 清理超过不活跃期限（默认 7 天）的游客账号并返回清理数量。
func (s *UserStore) CleanupInactiveGuests() int {
	return s.CleanupInactiveGuestsExcluding(nil)
}

// CleanupInactiveGuestsExcluding 清理超过不活跃期限的游客账号，跳过 skip 返回 true 的在线用户。
func (s *UserStore) CleanupInactiveGuestsExcluding(skip func(uid int64) bool) int {
	s.mu.Lock()
	now := s.nowFunc()
	var removedUIDs []int64
	for uid, u := range s.byUID {
		if skip != nil && skip(uid) {
			continue
		}
		if s.isExpiredGuestLocked(u, now) {
			if err := s.archiveDeletedGuestLocked(*u, now, "inactive_ttl_cleanup"); err != nil {
				// 归档落盘失败时宁可跳过删除，绝不丢失用户数据。
				continue
			}
			delete(s.byUID, uid)
			if curUID, ok := s.byNickname[u.Nickname]; ok && curUID == uid {
				delete(s.byNickname, u.Nickname)
			}
			if normUser := normalizeUsername(u.Username); normUser != "" {
				if curUID, ok := s.byUsername[normUser]; ok && curUID == uid {
					delete(s.byUsername, normUser)
				}
			}
			removedUIDs = append(removedUIDs, uid)
		}
	}
	if len(removedUIDs) > 0 {
		_ = s.persistLocked()
	}
	s.mu.Unlock()

	for _, uid := range removedUIDs {
		_ = s.deleteUserMySQL(uid)
	}
	return len(removedUIDs)
}

// RestoreDeletedGuest 从已删除游客归档日志中查找指定 UID 的最新快照并恢复至用户存储。
// 若原昵称已被其他玩家占用，则按 "<nick>_<uid>" 确定性加后缀以避免冲突。
func (s *UserStore) RestoreDeletedGuest(uid int64) (User, error) {
	if uid <= 0 {
		return User{}, ErrArchivedUserNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.deletedArchiveFile == "" {
		return User{}, ErrArchivedUserNotFound
	}
	raw, err := os.ReadFile(s.deletedArchiveFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return User{}, ErrArchivedUserNotFound
		}
		return User{}, fmt.Errorf("read deleted archive file %q: %w", s.deletedArchiveFile, err)
	}

	var (
		latest DeletedGuestRecord
		found  bool
	)
	for _, line := range bytes.Split(raw, []byte("\n")) {
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		var rec DeletedGuestRecord
		if err := json.Unmarshal(trimmed, &rec); err != nil {
			continue
		}
		if rec.User.UID == uid {
			latest = rec
			found = true
		}
	}
	if !found {
		return User{}, ErrArchivedUserNotFound
	}

	restored := latest.User
	if restored.ELO <= 0 {
		restored.ELO = match.DefaultELO
	}
	if strings.TrimSpace(restored.Nickname) == "" {
		restored.Nickname = fmt.Sprintf("棋友%d", restored.UID)
	}
	if takenUID, taken := s.byNickname[restored.Nickname]; taken && takenUID != restored.UID {
		candidate := fmt.Sprintf("%s_%d", restored.Nickname, restored.UID)
		for {
			if cUID, cTaken := s.byNickname[candidate]; !cTaken || cUID == restored.UID {
				break
			}
			candidate += "_r"
		}
		restored.Nickname = candidate
	}
	if prev, exists := s.byUID[restored.UID]; exists && prev != nil && prev.Nickname != restored.Nickname {
		if curUID, ok := s.byNickname[prev.Nickname]; ok && curUID == restored.UID {
			delete(s.byNickname, prev.Nickname)
		}
	}
	restored.LastActiveAt = s.nowFunc().UnixMilli()
	s.byUID[restored.UID] = &restored
	s.byNickname[restored.Nickname] = restored.UID
	if normUser := normalizeUsername(restored.Username); normUser != "" {
		if takenUID, taken := s.byUsername[normUser]; !taken || takenUID == restored.UID {
			s.byUsername[normUser] = restored.UID
		} else {
			restored.Username = ""
		}
	}
	if restored.UID >= s.nextUID {
		s.nextUID = restored.UID + 1
	}
	_ = s.persistLocked()
	// RestoreDeletedGuest uses defer s.mu.Unlock(); upsert happens right before return
	// or we release lock explicitly below.
	go func(u User) { _ = s.upsertUserMySQL(u) }(restored)
	return restored, nil
}

func (s *UserStore) persistLocked() error {
	if s.db != nil || s.stateFile == "" {
		return nil
	}
	users := make([]User, 0, len(s.byUID))
	for _, u := range s.byUID {
		users = append(users, *u)
	}
	sort.Slice(users, func(i, j int) bool { return users[i].UID < users[j].UID })

	settled := make(map[string]Settlement, len(s.settled))
	for k, v := range s.settled {
		settled[k] = v
	}

	raw, err := json.MarshalIndent(persistedUserStore{
		SchemaVersion: CurrentUserStoreSchemaVersion,
		NextUID:       s.nextUID,
		Users:         users,
		Settled:       settled,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal user state: %w", err)
	}
	dir := filepath.Dir(s.stateFile)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create user state dir %q: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".users-state-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp user state file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(userStateFilePerm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp user state file: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp user state file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp user state file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp user state file: %w", err)
	}
	if err := os.Rename(tmpName, s.stateFile); err != nil {
		return fmt.Errorf("rename temp user state file to %q: %w", s.stateFile, err)
	}
	cleanup = false
	return nil
}

// LoginOrRegister 按昵称登录已有账号，或自动注册新玩家账号。
func (s *UserStore) LoginOrRegister(nickname string) (User, error) {
	trimmed := strings.TrimSpace(nickname)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > MaxNicknameRunes {
		return User{}, ErrInvalidNickname
	}

	s.mu.Lock()
	nowMs := s.nowFunc().UnixMilli()
	var result User
	if uid, ok := s.byNickname[trimmed]; ok {
		existing := s.byUID[uid]
		existing.LastActiveAt = nowMs
		_ = s.persistLocked()
		result = *existing
	} else {
		uid := s.nextUID
		s.nextUID++
		u := &User{
			UID:          uid,
			Nickname:     trimmed,
			IsGuest:      false,
			ELO:          match.DefaultELO,
			LastActiveAt: nowMs,
		}
		s.byUID[uid] = u
		s.byNickname[trimmed] = uid
		_ = s.persistLocked()
		result = *u
	}
	s.mu.Unlock()

	_ = s.upsertUserMySQL(result)
	return result, nil
}

// LoginAsGuest 创建或返回指定游客昵称的临时游客账号（IsGuest=true）。
func (s *UserStore) LoginAsGuest(nickname string) (User, error) {
	trimmed := strings.TrimSpace(nickname)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > MaxNicknameRunes {
		return User{}, ErrInvalidNickname
	}

	s.mu.Lock()
	nowMs := s.nowFunc().UnixMilli()
	var result User
	if uid, ok := s.byNickname[trimmed]; ok {
		existing := s.byUID[uid]
		existing.LastActiveAt = nowMs
		_ = s.persistLocked()
		result = *existing
	} else {
		uid := s.nextUID
		s.nextUID++
		u := &User{
			UID:          uid,
			Nickname:     trimmed,
			IsGuest:      true,
			ELO:          match.DefaultELO,
			LastActiveAt: nowMs,
		}
		s.byUID[uid] = u
		s.byNickname[trimmed] = uid
		_ = s.persistLocked()
		result = *u
	}
	s.mu.Unlock()

	_ = s.upsertUserMySQL(result)
	return result, nil
}

// UpgradeGuest 将指定游客账号就地升级为正式账号，保留原 UID 与全部 ELO/战绩/积分/皮肤数据。
func (s *UserStore) UpgradeGuest(uid int64, newNickname string) (User, error) {
	if uid <= 0 {
		return User{}, ErrUserNotFound
	}
	trimmed := strings.TrimSpace(newNickname)
	runeLen := utf8.RuneCountInString(trimmed)
	if runeLen < MinRenameRunes || runeLen > MaxRenameRunes {
		return User{}, ErrInvalidNickname
	}

	s.mu.Lock()
	u, ok := s.byUID[uid]
	if !ok {
		s.mu.Unlock()
		return User{}, ErrUserNotFound
	}
	if !u.IsGuest {
		s.mu.Unlock()
		return User{}, ErrNotGuestUser
	}
	if existingUID, taken := s.byNickname[trimmed]; taken && existingUID != uid {
		s.mu.Unlock()
		return User{}, ErrNicknameTaken
	}

	if curUID, exists := s.byNickname[u.Nickname]; exists && curUID == uid {
		delete(s.byNickname, u.Nickname)
	}
	u.Nickname = trimmed
	u.IsGuest = false
	u.LastActiveAt = s.nowFunc().UnixMilli()
	s.byNickname[trimmed] = uid
	_ = s.persistLocked()
	result := *u
	s.mu.Unlock()

	_ = s.upsertUserMySQL(result)
	return result, nil
}

func normalizeUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// ValidateUsername 校验登录用户名格式（3~20 位 ASCII 字母/数字/下划线/连字符，必须以字母开头，
// 不得以 _ 或 - 结尾，且不允许连续的 __ 或 --），返回去除首尾空白后的用户名。
func ValidateUsername(username string) (string, error) {
	trimmed := strings.TrimSpace(username)
	if len(trimmed) < MinUsernameLen || len(trimmed) > MaxUsernameLen {
		return "", ErrInvalidUsername
	}
	var prev byte
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		isLetter := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
		isDigit := ch >= '0' && ch <= '9'
		isSep := ch == '_' || ch == '-'
		if i == 0 {
			if !isLetter {
				return "", ErrInvalidUsername
			}
			prev = ch
			continue
		}
		if !isLetter && !isDigit && !isSep {
			return "", ErrInvalidUsername
		}
		if isSep && (i == len(trimmed)-1 || prev == '_' || prev == '-') {
			return "", ErrInvalidUsername
		}
		prev = ch
	}
	return trimmed, nil
}

func validatePassword(password string) error {
	return validatePasswordForAccount(password, "")
}

// validatePasswordForAccount 校验注册/升级/首次绑定密码强度（对齐 OWASP / NIST SP 800-63B 与主流应用标准）：
// 8~64 位、UTF-8 编码不超过 72 字节（避免 bcrypt 截断）、不含空白与控制字符、
// 至少包含字母/数字/符号中的 2 类，且不得与用户名相同（忽略大小写）。
func validatePasswordForAccount(password, username string) error {
	runeLen := utf8.RuneCountInString(password)
	if runeLen < MinPasswordRunes || runeLen > MaxPasswordRunes || len(password) > maxBcryptPasswordBytes {
		return ErrInvalidPassword
	}
	if u := strings.TrimSpace(username); u != "" && strings.EqualFold(password, u) {
		return ErrInvalidPassword
	}
	var hasLetter, hasDigit, hasSymbol bool
	for _, r := range password {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return ErrInvalidPassword
		}
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			hasLetter = true
		case r >= '0' && r <= '9':
			hasDigit = true
		default:
			hasSymbol = true
		}
	}
	categories := 0
	if hasLetter {
		categories++
	}
	if hasDigit {
		categories++
	}
	if hasSymbol {
		categories++
	}
	if categories < 2 {
		return ErrInvalidPassword
	}
	return nil
}

func validateFormalNickname(nickname string) (string, error) {
	trimmed := strings.TrimSpace(nickname)
	runeLen := utf8.RuneCountInString(trimmed)
	if runeLen < MinRenameRunes || runeLen > MaxRenameRunes {
		return "", ErrInvalidNickname
	}
	return trimmed, nil
}

// RegisterWithPassword 使用用户名、正式昵称与密码注册新正式账号（bcrypt 哈希存储并原子落盘）。
func (s *UserStore) RegisterWithPassword(username, nickname, password string) (User, error) {
	validUser, err := ValidateUsername(username)
	if err != nil {
		return User{}, err
	}
	validNick, err := validateFormalNickname(nickname)
	if err != nil {
		return User{}, err
	}
	if err := validatePasswordForAccount(password, validUser); err != nil {
		return User{}, err
	}
	normUser := normalizeUsername(validUser)

	// 先在读锁下快速预检唯一性，避免重复用户名/昵称浪费 bcrypt 算力。
	s.mu.RLock()
	if _, taken := s.byUsername[normUser]; taken {
		s.mu.RUnlock()
		return User{}, ErrUsernameTaken
	}
	if _, taken := s.byNickname[validNick]; taken {
		s.mu.RUnlock()
		return User{}, ErrNicknameTaken
	}
	s.mu.RUnlock()

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, fmt.Errorf("hash password: %w", err)
	}

	s.mu.Lock()
	if _, taken := s.byUsername[normUser]; taken {
		s.mu.Unlock()
		return User{}, ErrUsernameTaken
	}
	if _, taken := s.byNickname[validNick]; taken {
		s.mu.Unlock()
		return User{}, ErrNicknameTaken
	}

	nowMs := s.nowFunc().UnixMilli()
	uid := s.nextUID
	s.nextUID++
	u := &User{
		UID:          uid,
		Username:     validUser,
		PasswordHash: string(hash),
		Nickname:     validNick,
		IsGuest:      false,
		ELO:          match.DefaultELO,
		LastActiveAt: nowMs,
	}
	s.byUID[uid] = u
	s.byUsername[normUser] = uid
	s.byNickname[validNick] = uid
	_ = s.persistLocked()
	result := *u
	s.mu.Unlock()

	_ = s.upsertUserMySQL(result)
	return result, nil
}

// AuthenticateWithPassword 仅使用用户名（不区分大小写）与密码完成登录校验。
//
// 兼容旧版无密码正式账号的一次性平滑迁移策略：若目标账号为已存在的正式账号（!IsGuest）
// 且已通过 schema v2 迁移回填 Username 但 PasswordHash 为空（如历史账号 dev / Sean），
// 首次凭用户名及合法密码登录时将即时生成 bcrypt 哈希并永久绑定。
func (s *UserStore) AuthenticateWithPassword(username, password string) (User, error) {
	ident := strings.TrimSpace(username)
	if ident == "" || password == "" {
		return User{}, ErrInvalidCredentials
	}
	normIdent := normalizeUsername(ident)

	s.mu.RLock()
	uid, found := s.byUsername[normIdent]
	if !found {
		s.mu.RUnlock()
		return User{}, ErrInvalidCredentials
	}
	u, ok := s.byUID[uid]
	if !ok || u == nil {
		s.mu.RUnlock()
		return User{}, ErrInvalidCredentials
	}
	snapshot := *u
	s.mu.RUnlock()

	if snapshot.PasswordHash != "" {
		if err := bcrypt.CompareHashAndPassword([]byte(snapshot.PasswordHash), []byte(password)); err != nil {
			return User{}, ErrInvalidCredentials
		}
		s.mu.Lock()
		existing, ok := s.byUID[uid]
		if !ok {
			s.mu.Unlock()
			return User{}, ErrInvalidCredentials
		}
		existing.LastActiveAt = s.nowFunc().UnixMilli()
		_ = s.persistLocked()
		result := *existing
		s.mu.Unlock()
		_ = s.upsertUserMySQL(result)
		return result, nil
	}

	// 旧版无密码正式账号一次性迁移：仅允许非游客正式账号首次设置密码。
	if snapshot.IsGuest {
		return User{}, ErrInvalidCredentials
	}
	if err := validatePasswordForAccount(password, ident); err != nil {
		return User{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, fmt.Errorf("hash legacy password: %w", err)
	}

	s.mu.Lock()
	existing, ok := s.byUID[uid]
	if !ok || existing.IsGuest {
		s.mu.Unlock()
		return User{}, ErrInvalidCredentials
	}
	// 并发双检：若期间已有其他协程完成密码绑定，则转为正常校验新哈希。
	if existing.PasswordHash != "" {
		currentHash := existing.PasswordHash
		s.mu.Unlock()
		if err := bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(password)); err != nil {
			return User{}, ErrInvalidCredentials
		}
		s.mu.Lock()
		if cur, exists := s.byUID[uid]; exists {
			cur.LastActiveAt = s.nowFunc().UnixMilli()
			_ = s.persistLocked()
			result := *cur
			s.mu.Unlock()
			_ = s.upsertUserMySQL(result)
			return result, nil
		}
		s.mu.Unlock()
		return User{}, ErrInvalidCredentials
	}

	existing.PasswordHash = string(hash)
	if existing.Username == "" {
		if validUser, vErr := ValidateUsername(ident); vErr == nil {
			normUser := normalizeUsername(validUser)
			if takenUID, taken := s.byUsername[normUser]; !taken || takenUID == uid {
				existing.Username = validUser
				s.byUsername[normUser] = uid
			}
		}
	}
	existing.LastActiveAt = s.nowFunc().UnixMilli()
	_ = s.persistLocked()
	result := *existing
	s.mu.Unlock()
	_ = s.upsertUserMySQL(result)
	return result, nil
}

// UpgradeGuestWithPassword 将指定游客账号就地升级为带用户名和密码的正式账号，
// 完整保留原 UID 与全部 ELO、战绩、积分及皮肤装扮。
func (s *UserStore) UpgradeGuestWithPassword(uid int64, username, nickname, password string) (User, error) {
	if uid <= 0 {
		return User{}, ErrUserNotFound
	}
	validUser, err := ValidateUsername(username)
	if err != nil {
		return User{}, err
	}
	validNick, err := validateFormalNickname(nickname)
	if err != nil {
		return User{}, err
	}
	if err := validatePasswordForAccount(password, validUser); err != nil {
		return User{}, err
	}
	normUser := normalizeUsername(validUser)

	s.mu.RLock()
	u, ok := s.byUID[uid]
	if !ok {
		s.mu.RUnlock()
		return User{}, ErrUserNotFound
	}
	if !u.IsGuest {
		s.mu.RUnlock()
		return User{}, ErrNotGuestUser
	}
	if existingUID, taken := s.byUsername[normUser]; taken && existingUID != uid {
		s.mu.RUnlock()
		return User{}, ErrUsernameTaken
	}
	if existingUID, taken := s.byNickname[validNick]; taken && existingUID != uid {
		s.mu.RUnlock()
		return User{}, ErrNicknameTaken
	}
	s.mu.RUnlock()

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, fmt.Errorf("hash upgrade password: %w", err)
	}

	s.mu.Lock()
	u, ok = s.byUID[uid]
	if !ok {
		s.mu.Unlock()
		return User{}, ErrUserNotFound
	}
	if !u.IsGuest {
		s.mu.Unlock()
		return User{}, ErrNotGuestUser
	}
	if existingUID, taken := s.byUsername[normUser]; taken && existingUID != uid {
		s.mu.Unlock()
		return User{}, ErrUsernameTaken
	}
	if existingUID, taken := s.byNickname[validNick]; taken && existingUID != uid {
		s.mu.Unlock()
		return User{}, ErrNicknameTaken
	}

	if curUID, exists := s.byNickname[u.Nickname]; exists && curUID == uid {
		delete(s.byNickname, u.Nickname)
	}
	if oldNorm := normalizeUsername(u.Username); oldNorm != "" {
		if curUID, exists := s.byUsername[oldNorm]; exists && curUID == uid {
			delete(s.byUsername, oldNorm)
		}
	}

	u.Username = validUser
	u.Nickname = validNick
	u.PasswordHash = string(hash)
	u.IsGuest = false
	u.LastActiveAt = s.nowFunc().UnixMilli()
	s.byUsername[normUser] = uid
	s.byNickname[validNick] = uid
	_ = s.persistLocked()
	result := *u
	s.mu.Unlock()

	_ = s.upsertUserMySQL(result)
	return result, nil
}

// HasPasswordByNickname 判断指定昵称或用户名对应的账号是否已设置密码保护。
func (s *UserStore) HasPasswordByNickname(nicknameOrUser string) bool {
	trimmed := strings.TrimSpace(nicknameOrUser)
	if trimmed == "" {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	if uid, ok := s.byNickname[trimmed]; ok {
		if u := s.byUID[uid]; u != nil && u.PasswordHash != "" {
			return true
		}
	}
	if uid, ok := s.byUsername[normalizeUsername(trimmed)]; ok {
		if u := s.byUID[uid]; u != nil && u.PasswordHash != "" {
			return true
		}
	}
	return false
}

// HasPasswordByUID 判断指定 UID 对应的账号是否已设置密码保护。
func (s *UserStore) HasPasswordByUID(uid int64) bool {
	if uid <= 0 {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if u := s.byUID[uid]; u != nil && u.PasswordHash != "" {
		return true
	}
	return false
}

// GetByUID 按 UID 查询玩家档案副本。
func (s *UserStore) GetByUID(uid int64) (User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.byUID[uid]
	if !ok {
		return User{}, false
	}
	return *u, true
}

// EnsureUser 确保指定 UID 对应的玩家记录存在（用于 JWT 令牌恢复或显式 UID 登录）。
func (s *UserStore) EnsureUser(uid int64, nickname string) User {
	trimmed := strings.TrimSpace(nickname)
	s.mu.Lock()

	nowMs := s.nowFunc().UnixMilli()
	if existing, ok := s.byUID[uid]; ok {
		changed := false
		if existing.Nickname == "" && trimmed != "" {
			existing.Nickname = trimmed
			changed = true
		}
		if existing.LastActiveAt < nowMs {
			existing.LastActiveAt = nowMs
			changed = true
		}
		if changed {
			_ = s.persistLocked()
		}
		result := *existing
		s.mu.Unlock()
		if changed {
			_ = s.upsertUserMySQL(result)
		}
		return result
	}

	if trimmed == "" {
		trimmed = fmt.Sprintf("棋友%d", uid)
	}
	u := &User{
		UID:          uid,
		Nickname:     trimmed,
		IsGuest:      IsGuestNickname(trimmed) && !s.isProtectedNickLocked(trimmed),
		ELO:          match.DefaultELO,
		LastActiveAt: nowMs,
	}
	s.byUID[uid] = u
	if _, taken := s.byNickname[trimmed]; !taken {
		s.byNickname[trimmed] = uid
	}
	if uid >= s.nextUID {
		s.nextUID = uid + 1
	}
	_ = s.persistLocked()
	result := *u
	s.mu.Unlock()

	_ = s.upsertUserMySQL(result)
	return result
}

// SettleMatch 按 matchID 幂等执行 ELO 与胜负战绩结算。
// applied 为 true 表示本次为首次结算；重复传入相同 matchID 时 applied 为 false 且返回原结算结果。
func (s *UserStore) SettleMatch(
	matchID string,
	redUID, blackUID int64,
	redFallbackELO, blackFallbackELO int32,
	winnerSide int32,
) (result Settlement, applied bool, err error) {
	if strings.TrimSpace(matchID) == "" {
		return Settlement{}, false, ErrInvalidMatchID
	}
	if redUID == blackUID {
		return Settlement{}, false, ErrSamePlayerMatch
	}

	s.mu.Lock()
	if prev, exists := s.settled[matchID]; exists {
		s.mu.Unlock()
		return prev, false, nil
	}

	redUser := s.byUID[redUID]
	blackUser := s.byUID[blackUID]

	redELO := redFallbackELO
	if redUser != nil {
		redELO = redUser.ELO
	}
	if redELO <= 0 {
		redELO = match.DefaultELO
	}

	blackELO := blackFallbackELO
	if blackUser != nil {
		blackELO = blackUser.ELO
	}
	if blackELO <= 0 {
		blackELO = match.DefaultELO
	}

	scoreRed := match.OutcomeDraw
	switch winnerSide {
	case 1:
		scoreRed = match.OutcomeWin
	case 2:
		scoreRed = match.OutcomeLoss
	}

	newRed, newBlack, deltaRed, deltaBlack := match.ApplyOutcome(redELO, blackELO, scoreRed)

	var redSnap, blackSnap *User
	if redUser != nil {
		redUser.ELO = newRed
		switch winnerSide {
		case 1:
			redUser.Wins++
		case 2:
			redUser.Losses++
		default:
			redUser.Draws++
		}
		cp := *redUser
		redSnap = &cp
	}
	if blackUser != nil {
		blackUser.ELO = newBlack
		switch winnerSide {
		case 1:
			blackUser.Losses++
		case 2:
			blackUser.Wins++
		default:
			blackUser.Draws++
		}
		cp := *blackUser
		blackSnap = &cp
	}

	result = Settlement{
		MatchID:    matchID,
		RedUID:     redUID,
		BlackUID:   blackUID,
		RedELO:     newRed,
		BlackELO:   newBlack,
		RedDelta:   deltaRed,
		BlackDelta: deltaBlack,
		WinnerSide: winnerSide,
	}
	s.settled[matchID] = result
	_ = s.persistLocked()
	s.mu.Unlock()

	if redSnap != nil {
		_ = s.upsertUserMySQL(*redSnap)
	}
	if blackSnap != nil {
		_ = s.upsertUserMySQL(*blackSnap)
	}
	_ = s.upsertSettlementMySQL(result)
	return result, true, nil
}

// RecordPvEResult 记录指定玩家在对应 AI 难度（1=入门, 2=进阶, 3=大师）下的人机胜/负/和战绩并持久化。
// outcome: 1=胜, -1=负, 0=和。
func (s *UserStore) RecordPvEResult(uid int64, difficulty int32, outcome int32) (PvEStats, bool) {
	if uid <= 0 {
		return PvEStats{}, false
	}
	s.mu.Lock()
	u, ok := s.byUID[uid]
	if !ok {
		s.mu.Unlock()
		return PvEStats{}, false
	}
	var rec *DifficultyRecord
	switch difficulty {
	case 1:
		rec = &u.PvEStats.Easy
	case 3:
		rec = &u.PvEStats.Master
	default:
		rec = &u.PvEStats.Medium
	}
	switch {
	case outcome > 0:
		rec.Wins++
	case outcome < 0:
		rec.Losses++
	default:
		rec.Draws++
	}
	u.LastActiveAt = s.nowFunc().UnixMilli()
	_ = s.persistLocked()
	snap := *u
	s.mu.Unlock()

	_ = s.upsertUserMySQL(snap)
	return snap.PvEStats, true
}

// RecordPvPResult 记录指定玩家在真人 PVP 对局中的胜/负/和战绩并持久化。
// outcome: 1=胜, -1=负, 0=和。
func (s *UserStore) RecordPvPResult(uid int64, outcome int32) (DifficultyRecord, bool) {
	if uid <= 0 {
		return DifficultyRecord{}, false
	}
	s.mu.Lock()
	u, ok := s.byUID[uid]
	if !ok {
		s.mu.Unlock()
		return DifficultyRecord{}, false
	}
	switch {
	case outcome > 0:
		u.PvPStats.Wins++
	case outcome < 0:
		u.PvPStats.Losses++
	default:
		u.PvPStats.Draws++
	}
	u.LastActiveAt = s.nowFunc().UnixMilli()
	_ = s.persistLocked()
	snap := *u
	s.mu.Unlock()

	_ = s.upsertUserMySQL(snap)
	return snap.PvPStats, true
}

// IncrementEscapeCount 为指定玩家累加一次对局逃跑次数并持久化（仅后端记录，不对外暴露）。
func (s *UserStore) IncrementEscapeCount(uid int64) (int, bool) {
	if uid <= 0 {
		return 0, false
	}
	s.mu.Lock()
	u, ok := s.byUID[uid]
	if !ok {
		s.mu.Unlock()
		return 0, false
	}
	u.EscapeCount++
	u.LastActiveAt = s.nowFunc().UnixMilli()
	_ = s.persistLocked()
	snap := *u
	s.mu.Unlock()

	_ = s.upsertUserMySQL(snap)
	return snap.EscapeCount, true
}

var renameResetZone = time.FixedZone("CST", 8*3600)

// renameWeekKey 返回指定时间所属的改名周期键（以北京时间 UTC+8 每周一 05:00 刷新，格式为该周周一的 "2006-01-02"）。
func renameWeekKey(t time.Time) string {
	shifted := t.In(renameResetZone).Add(-time.Duration(renameResetHour) * time.Hour)
	offset := (int(shifted.Weekday()) + 6) % 7 // Monday=0 .. Sunday=6
	monday := time.Date(shifted.Year(), shifted.Month(), shifted.Day()-offset, 0, 0, 0, 0, renameResetZone)
	return monday.Format("2006-01-02")
}

func (s *UserStore) remainingRenamesLocked(u *User, now time.Time) int {
	free := WeeklyFreeRenames
	if u.RenameWeek == renameWeekKey(now) && u.RenameUsedThisWeek {
		free = 0
	}
	extra := u.ExtraRenameCredits
	if extra < 0 {
		extra = 0
	}
	return free + extra
}

// RemainingRenames 返回指定玩家当前可用改名总次数（本周剩余免费次数 + 改名卡额外次数）。
func (s *UserStore) RemainingRenames(uid int64) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.byUID[uid]
	if !ok {
		return WeeklyFreeRenames
	}
	return s.remainingRenamesLocked(u, s.nowFunc())
}

// RemainingRenamesToday 为 RemainingRenames 的兼容别名。
func (s *UserStore) RemainingRenamesToday(uid int64) int {
	return s.RemainingRenames(uid)
}

// GrantRenameCredit 为指定玩家增加 delta 次额外改名机会（如使用改名卡），并返回最新剩余改名总次数。
func (s *UserStore) GrantRenameCredit(uid int64, delta int) (int, error) {
	if uid <= 0 {
		return 0, ErrUserNotFound
	}
	if delta <= 0 {
		return 0, ErrInvalidRenameCredit
	}
	s.mu.Lock()
	u, ok := s.byUID[uid]
	if !ok {
		s.mu.Unlock()
		return 0, ErrUserNotFound
	}
	now := s.nowFunc()
	u.ExtraRenameCredits += delta
	u.LastActiveAt = now.UnixMilli()
	_ = s.persistLocked()
	snap := *u
	rem := s.remainingRenamesLocked(u, now)
	s.mu.Unlock()

	_ = s.upsertUserMySQL(snap)
	return rem, nil
}

// validateAvatarID 校验头像标识：支持安全的预设国风头像 ID 或
// 经过严格前缀、大小、Base64 与真实图片魔数（Magic Bytes）校验的 PNG/JPEG/WEBP DataURL（拒绝 SVG 与 XSS 载荷）。
func validateAvatarID(avatar string) error {
	if avatar == "" {
		return nil
	}
	if strings.HasPrefix(avatar, "data:") {
		if len(avatar) > MaxAvatarDataURLBytes {
			return ErrInvalidAvatar
		}
		var (
			mime string
			b64  string
		)
		switch {
		case strings.HasPrefix(avatar, "data:image/png;base64,"):
			mime = "png"
			b64 = avatar[len("data:image/png;base64,"):]
		case strings.HasPrefix(avatar, "data:image/jpeg;base64,"):
			mime = "jpeg"
			b64 = avatar[len("data:image/jpeg;base64,"):]
		case strings.HasPrefix(avatar, "data:image/webp;base64,"):
			mime = "webp"
			b64 = avatar[len("data:image/webp;base64,"):]
		default:
			return ErrInvalidAvatar
		}
		if b64 == "" || strings.ContainsAny(b64, " \t\r\n<>\"'") {
			return ErrInvalidAvatar
		}
		decoded, err := base64.StdEncoding.DecodeString(b64)
		if err != nil || len(decoded) == 0 {
			return ErrInvalidAvatar
		}
		switch mime {
		case "png":
			if !bytes.HasPrefix(decoded, []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}) {
				return ErrInvalidAvatar
			}
		case "jpeg":
			if len(decoded) < 3 || decoded[0] != 0xff || decoded[1] != 0xd8 || decoded[2] != 0xff {
				return ErrInvalidAvatar
			}
		case "webp":
			if len(decoded) < 12 || string(decoded[0:4]) != "RIFF" || string(decoded[8:12]) != "WEBP" {
				return ErrInvalidAvatar
			}
		}
		return nil
	}

	if utf8.RuneCountInString(avatar) > MaxPresetAvatarRunes {
		return ErrInvalidAvatar
	}
	for _, r := range avatar {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
			return ErrInvalidAvatar
		}
	}
	return nil
}

// UpdateProfile 更新玩家昵称与/或头像（支持预设头像 ID 或安全校验后的自定义图片 DataURL）。
// 改名每周一 05:00 刷新 1 次免费额度，用完后可消耗改名卡额度；仅更换头像或昵称未变化时不消耗改名次数。
func (s *UserStore) UpdateProfile(uid int64, newNickname, newAvatarID string) (User, int, error) {
	if uid <= 0 {
		return User{}, 0, ErrUserNotFound
	}
	trimmedNick := strings.TrimSpace(newNickname)
	trimmedAvatar := strings.TrimSpace(newAvatarID)
	if trimmedAvatar != "" {
		if err := validateAvatarID(trimmedAvatar); err != nil {
			return User{}, s.RemainingRenames(uid), err
		}
	}

	s.mu.Lock()
	u, ok := s.byUID[uid]
	if !ok {
		s.mu.Unlock()
		return User{}, 0, ErrUserNotFound
	}

	now := s.nowFunc()
	weekKey := renameWeekKey(now)
	if u.RenameWeek != weekKey {
		u.RenameWeek = weekKey
		u.RenameUsedThisWeek = false
	}

	if trimmedNick != "" && trimmedNick != u.Nickname {
		runeLen := utf8.RuneCountInString(trimmedNick)
		if runeLen < MinRenameRunes || runeLen > MaxRenameRunes {
			rem := s.remainingRenamesLocked(u, now)
			s.mu.Unlock()
			return User{}, rem, ErrInvalidNickname
		}
		if existingUID, taken := s.byNickname[trimmedNick]; taken && existingUID != uid {
			rem := s.remainingRenamesLocked(u, now)
			s.mu.Unlock()
			return User{}, rem, ErrNicknameTaken
		}
		if !u.RenameUsedThisWeek {
			u.RenameUsedThisWeek = true
		} else if u.ExtraRenameCredits > 0 {
			u.ExtraRenameCredits--
		} else {
			s.mu.Unlock()
			return User{}, 0, ErrRenameLimitExceeded
		}
		if curUID, exists := s.byNickname[u.Nickname]; exists && curUID == uid {
			delete(s.byNickname, u.Nickname)
		}
		u.Nickname = trimmedNick
		s.byNickname[trimmedNick] = uid
	}

	if trimmedAvatar != "" {
		u.AvatarID = trimmedAvatar
	}

	u.LastActiveAt = now.UnixMilli()
	_ = s.persistLocked()
	snap := *u
	rem := s.remainingRenamesLocked(u, now)
	s.mu.Unlock()

	_ = s.upsertUserMySQL(snap)
	return snap, rem, nil
}
