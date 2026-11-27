package lobby

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"xiangqi-arena/internal/match"
)

const (
	// DefaultTokenTTL 是签发 JWT 令牌的默认有效期。
	DefaultTokenTTL = 24 * time.Hour

	// MaxNicknameRunes 是玩家昵称允许的最大字符数。
	MaxNicknameRunes = 32

	initialUserUID int64 = 10001
	jwtAlgorithm         = "HS256"
	jwtType              = "JWT"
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

	// ErrInvalidMatchID 表示对局结算时缺少有效的 match_id。
	ErrInvalidMatchID = errors.New("invalid match id")

	// ErrSamePlayerMatch 表示红黑双方 UID 相同，无法作为有效对局结算。
	ErrSamePlayerMatch = errors.New("red and black player uid must differ")
)

type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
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

// TokenManager 基于标准库 HMAC-SHA256 提供零外部依赖的 HS256 JWT 签发与校验能力。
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

// Sign 为指定玩家签发 HS256 JWT 字符串。
func (m *TokenManager) Sign(uid int64, nickname string) (string, error) {
	if len(m.secret) == 0 {
		return "", ErrInvalidSecret
	}
	if uid <= 0 {
		return "", fmt.Errorf("%w: non-positive uid", ErrInvalidToken)
	}

	now := m.nowFunc().UTC()
	headerJSON, err := json.Marshal(jwtHeader{Alg: jwtAlgorithm, Typ: jwtType})
	if err != nil {
		return "", fmt.Errorf("marshal jwt header: %w", err)
	}
	payloadJSON, err := json.Marshal(Claims{
		UID:       uid,
		Nickname:  nickname,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(m.ttl).Unix(),
	})
	if err != nil {
		return "", fmt.Errorf("marshal jwt payload: %w", err)
	}

	enc := base64.RawURLEncoding
	signingInput := enc.EncodeToString(headerJSON) + "." + enc.EncodeToString(payloadJSON)
	sig := m.computeMAC(signingInput)
	return signingInput + "." + enc.EncodeToString(sig), nil
}

// Verify 校验 HS256 JWT 签名与有效期，并解析玩家身份载荷。
func (m *TokenManager) Verify(token string) (Claims, error) {
	if len(m.secret) == 0 {
		return Claims{}, ErrInvalidSecret
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, ErrInvalidToken
	}

	enc := base64.RawURLEncoding
	headerBytes, err := enc.DecodeString(parts[0])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	var hdr jwtHeader
	if err := json.Unmarshal(headerBytes, &hdr); err != nil {
		return Claims{}, ErrInvalidToken
	}
	if hdr.Alg != jwtAlgorithm || hdr.Typ != jwtType {
		return Claims{}, ErrInvalidToken
	}

	gotSig, err := enc.DecodeString(parts[2])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	expectedSig := m.computeMAC(parts[0] + "." + parts[1])
	if !hmac.Equal(gotSig, expectedSig) {
		return Claims{}, ErrInvalidToken
	}

	payloadBytes, err := enc.DecodeString(parts[1])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	var claims Claims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return Claims{}, ErrInvalidToken
	}
	if claims.UID <= 0 || claims.ExpiresAt <= 0 {
		return Claims{}, ErrInvalidToken
	}
	if m.nowFunc().UTC().Unix() >= claims.ExpiresAt {
		return Claims{}, ErrTokenExpired
	}
	return claims, nil
}

func (m *TokenManager) computeMAC(signingInput string) []byte {
	mac := hmac.New(sha256.New, m.secret)
	_, _ = mac.Write([]byte(signingInput))
	return mac.Sum(nil)
}

// User 表示大厅中存储的玩家基础档案与战绩。
type User struct {
	UID      int64
	Nickname string
	ELO      int32
	Wins     int32
	Losses   int32
	Draws    int32
}

// Settlement 记录单场对局的幂等 ELO 结算结果。
type Settlement struct {
	MatchID    string
	RedUID     int64
	BlackUID   int64
	RedELO     int32
	BlackELO   int32
	RedDelta   int32
	BlackDelta int32
	WinnerSide int32 // 0=和棋, 1=红胜, 2=黑胜
}

// UserStore 提供线程安全的玩家登录/注册、按 UID 查询与按 match_id 幂等结算能力。
type UserStore struct {
	mu         sync.RWMutex
	nextUID    int64
	byUID      map[int64]*User
	byNickname map[string]int64
	settled    map[string]Settlement
}

// NewUserStore 创建一个内存用户存储实例。
func NewUserStore() *UserStore {
	return &UserStore{
		nextUID:    initialUserUID,
		byUID:      make(map[int64]*User),
		byNickname: make(map[string]int64),
		settled:    make(map[string]Settlement),
	}
}

// LoginOrRegister 按昵称登录已有账号，或自动注册新玩家账号。
func (s *UserStore) LoginOrRegister(nickname string) (User, error) {
	trimmed := strings.TrimSpace(nickname)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > MaxNicknameRunes {
		return User{}, ErrInvalidNickname
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if uid, ok := s.byNickname[trimmed]; ok {
		return *s.byUID[uid], nil
	}

	uid := s.nextUID
	s.nextUID++
	u := &User{
		UID:      uid,
		Nickname: trimmed,
		ELO:      match.DefaultELO,
	}
	s.byUID[uid] = u
	s.byNickname[trimmed] = uid
	return *u, nil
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
	defer s.mu.Unlock()

	if existing, ok := s.byUID[uid]; ok {
		if existing.Nickname == "" && trimmed != "" {
			existing.Nickname = trimmed
		}
		return *existing
	}

	if trimmed == "" {
		trimmed = fmt.Sprintf("棋友%d", uid)
	}
	u := &User{
		UID:      uid,
		Nickname: trimmed,
		ELO:      match.DefaultELO,
	}
	s.byUID[uid] = u
	if _, taken := s.byNickname[trimmed]; !taken {
		s.byNickname[trimmed] = uid
	}
	if uid >= s.nextUID {
		s.nextUID = uid + 1
	}
	return *u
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
	defer s.mu.Unlock()

	if prev, exists := s.settled[matchID]; exists {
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
	return result, true, nil
}
