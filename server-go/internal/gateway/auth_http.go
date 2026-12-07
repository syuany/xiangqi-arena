package gateway

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"xiangqi-arena/internal/lobby"
	"xiangqi-arena/internal/shop"
)

const (
	// DefaultCaptchaTTL 是图形验证码的默认有效期（5 分钟）。
	DefaultCaptchaTTL = 5 * time.Minute

	// DefaultCaptchaMaxEntries 是内存中允许缓存的最大验证码条目数。
	DefaultCaptchaMaxEntries = 2000

	captchaCodeLength        = 4
	captchaIDBytes           = 16
	captchaSVGWidth          = 120
	captchaSVGHeight         = 42
	captchaInterferenceLines = 3
	captchaNoiseDots         = 12
	maxAuthRequestBytes      = 16 * 1024

	// 排除易混淆字符 0/O/1/I/l。
	captchaAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
)

var captchaCharColors = [...]string{
	"#1c2430",
	"#8b261d",
	"#1f4d3a",
	"#3d2b56",
	"#6e471b",
}

type captchaEntry struct {
	code      string
	createdAt time.Time
	expiresAt time.Time
}

// CaptchaOption 用于配置 CaptchaStore 的可选参数。
type CaptchaOption func(*CaptchaStore)

// WithCaptchaTTL 配置验证码有效期。
func WithCaptchaTTL(ttl time.Duration) CaptchaOption {
	return func(c *CaptchaStore) {
		if ttl > 0 {
			c.ttl = ttl
		}
	}
}

// WithCaptchaMaxEntries 配置内存最大验证码容量。
func WithCaptchaMaxEntries(max int) CaptchaOption {
	return func(c *CaptchaStore) {
		if max > 0 {
			c.maxEntries = max
		}
	}
}

// WithCaptchaNowFunc 注入自定义时钟函数，便于确定性测试过期行为。
func WithCaptchaNowFunc(fn func() time.Time) CaptchaOption {
	return func(c *CaptchaStore) {
		if fn != nil {
			c.nowFunc = fn
		}
	}
}

// CaptchaStore 提供线程安全、带 TTL 过期与单次消费语义的图形 SVG 验证码存储。
type CaptchaStore struct {
	mu         sync.Mutex
	entries    map[string]captchaEntry
	ttl        time.Duration
	maxEntries int
	nowFunc    func() time.Time
}

// NewCaptchaStore 创建一个图形验证码存储实例。
func NewCaptchaStore(opts ...CaptchaOption) *CaptchaStore {
	c := &CaptchaStore{
		entries:    make(map[string]captchaEntry),
		ttl:        DefaultCaptchaTTL,
		maxEntries: DefaultCaptchaMaxEntries,
		nowFunc:    time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// Generate 生成一个新的 4 位一次性图形验证码，返回 captcha_id 与 Base64 SVG DataURL。
func (c *CaptchaStore) Generate() (string, string, error) {
	id, code, svg, err := c.generateWithCode()
	if err != nil {
		return "", "", err
	}
	_ = code
	return id, svg, nil
}

func (c *CaptchaStore) generateWithCode() (string, string, string, error) {
	idRaw := make([]byte, captchaIDBytes)
	if _, err := rand.Read(idRaw); err != nil {
		return "", "", "", fmt.Errorf("generate captcha id: %w", err)
	}
	id := hex.EncodeToString(idRaw)

	var codeBuilder strings.Builder
	codeBuilder.Grow(captchaCodeLength)
	for i := 0; i < captchaCodeLength; i++ {
		idx, err := cryptoRandInt(len(captchaAlphabet))
		if err != nil {
			return "", "", "", fmt.Errorf("generate captcha code: %w", err)
		}
		codeBuilder.WriteByte(captchaAlphabet[idx])
	}
	code := codeBuilder.String()

	svgMarkup, err := renderCaptchaSVG(code)
	if err != nil {
		return "", "", "", fmt.Errorf("render captcha svg: %w", err)
	}
	imageDataURL := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svgMarkup))

	now := c.nowFunc()
	c.mu.Lock()
	c.pruneExpiredLocked(now)
	for len(c.entries) >= c.maxEntries {
		c.evictOldestLocked()
	}
	c.entries[id] = captchaEntry{
		code:      code,
		createdAt: now,
		expiresAt: now.Add(c.ttl),
	}
	c.mu.Unlock()

	return id, code, imageDataURL, nil
}

// Verify 校验图形验证码并在首次尝试时立即删除条目（严格单次消费，不区分大小写）。
func (c *CaptchaStore) Verify(id, answer string) bool {
	trimmedID := strings.TrimSpace(id)
	trimmedAnswer := strings.TrimSpace(answer)
	if trimmedID == "" || trimmedAnswer == "" {
		return false
	}

	now := c.nowFunc()
	c.mu.Lock()
	entry, ok := c.entries[trimmedID]
	if ok {
		delete(c.entries, trimmedID)
	}
	c.mu.Unlock()

	if !ok || now.After(entry.expiresAt) {
		return false
	}
	return strings.EqualFold(entry.code, trimmedAnswer)
}

func (c *CaptchaStore) pruneExpiredLocked(now time.Time) {
	for id, entry := range c.entries {
		if now.After(entry.expiresAt) {
			delete(c.entries, id)
		}
	}
}

func (c *CaptchaStore) evictOldestLocked() {
	var (
		oldestID   string
		oldestTime time.Time
		found      bool
	)
	for id, entry := range c.entries {
		if !found || entry.createdAt.Before(oldestTime) {
			oldestID = id
			oldestTime = entry.createdAt
			found = true
		}
	}
	if found {
		delete(c.entries, oldestID)
	}
}

func cryptoRandInt(max int) (int, error) {
	if max <= 1 {
		return 0, nil
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(max)))
	if err != nil {
		return 0, err
	}
	return int(n.Int64()), nil
}

func renderCaptchaSVG(code string) (string, error) {
	var b strings.Builder
	b.Grow(1024)
	fmt.Fprintf(&b,
		`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" role="img" aria-label="图形验证码">`,
		captchaSVGWidth, captchaSVGHeight, captchaSVGWidth, captchaSVGHeight,
	)
	b.WriteString(`<defs><linearGradient id="bg" x1="0%" y1="0%" x2="100%" y2="100%"><stop offset="0%" stop-color="#f7f2e7"/><stop offset="100%" stop-color="#ebe1cf"/></linearGradient></defs>`)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" rx="6" fill="url(#bg)"/>`, captchaSVGWidth, captchaSVGHeight)

	// 3 条柔和干扰线
	for i := 0; i < captchaInterferenceLines; i++ {
		x1, err := cryptoRandInt(24)
		if err != nil {
			return "", err
		}
		y1, err := cryptoRandInt(captchaSVGHeight)
		if err != nil {
			return "", err
		}
		x2Off, err := cryptoRandInt(24)
		if err != nil {
			return "", err
		}
		y2, err := cryptoRandInt(captchaSVGHeight)
		if err != nil {
			return "", err
		}
		cx, err := cryptoRandInt(captchaSVGWidth - 20)
		if err != nil {
			return "", err
		}
		cy, err := cryptoRandInt(captchaSVGHeight)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b,
			`<path d="M%d %d Q%d %d %d %d" fill="none" stroke="#8a7a63" stroke-opacity="0.32" stroke-width="1.2"/>`,
			x1, y1, cx+10, cy, captchaSVGWidth-x2Off, y2,
		)
	}

	// 12 个微小噪点
	for i := 0; i < captchaNoiseDots; i++ {
		cx, err := cryptoRandInt(captchaSVGWidth - 4)
		if err != nil {
			return "", err
		}
		cy, err := cryptoRandInt(captchaSVGHeight - 4)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b,
			`<circle cx="%d" cy="%d" r="1.1" fill="#6f624e" fill-opacity="0.28"/>`,
			cx+2, cy+2,
		)
	}

	// 4 位清晰字符（轻微旋转与偏移）
	for i := 0; i < len(code); i++ {
		dx, err := cryptoRandInt(5)
		if err != nil {
			return "", err
		}
		dy, err := cryptoRandInt(7)
		if err != nil {
			return "", err
		}
		rot, err := cryptoRandInt(29) // -14..+14 deg
		if err != nil {
			return "", err
		}
		colorIdx, err := cryptoRandInt(len(captchaCharColors))
		if err != nil {
			return "", err
		}
		x := 16 + i*26 + dx - 2
		y := 27 + dy - 3
		angle := rot - 14
		fmt.Fprintf(&b,
			`<text x="%d" y="%d" fill="%s" font-family="ui-monospace, 'Cascadia Mono', 'SFMono-Regular', Consolas, monospace" font-size="24" font-weight="700" transform="rotate(%d %d %d)">%c</text>`,
			x, y, captchaCharColors[colorIdx], angle, x+7, y-6, code[i],
		)
	}

	b.WriteString(`</svg>`)
	return b.String(), nil
}

// CaptchaResp 表示 GET /api/auth/captcha 的响应结构。
type CaptchaResp struct {
	CaptchaID string `json:"captcha_id"`
	Image     string `json:"image"`
}

// AuthRegisterReq 表示 POST /api/auth/register 请求载荷。
type AuthRegisterReq struct {
	Username    string `json:"username"`
	Nickname    string `json:"nickname,omitempty"`
	Password    string `json:"password"`
	CaptchaID   string `json:"captcha_id"`
	CaptchaCode string `json:"captcha_code"`
}

// AuthLoginReq 表示 POST /api/auth/login 请求载荷。
type AuthLoginReq struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	CaptchaID   string `json:"captcha_id"`
	CaptchaCode string `json:"captcha_code"`
	RememberMe  *bool  `json:"remember_me,omitempty"`
}

// AuthUpgradeGuestReq 表示 POST /api/auth/upgrade-guest 请求载荷。
type AuthUpgradeGuestReq struct {
	Username    string `json:"username"`
	Nickname    string `json:"nickname,omitempty"`
	Password    string `json:"password"`
	CaptchaID   string `json:"captcha_id"`
	CaptchaCode string `json:"captcha_code"`
}

// AuthResp 表示 HTTP 注册/登录/游客转正成功后的统一响应结构（绝不包含密码哈希）。
type AuthResp struct {
	Token    string `json:"token"`
	UID      int64  `json:"uid"`
	Username string `json:"username,omitempty"`
	Nickname string `json:"nickname"`
	AvatarID string `json:"avatar_id,omitempty"`
	ELO      int32  `json:"elo"`
	IsGuest  bool   `json:"is_guest"`
}

type authErrorResp struct {
	Error string `json:"error"`
}

func writeAuthJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeAuthError(w http.ResponseWriter, status int, msg string) {
	writeAuthJSON(w, status, authErrorResp{Error: msg})
}

func decodeAuthJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthRequestBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func defaultNicknameFromUsername(username, nickname string) string {
	trimmedNick := strings.TrimSpace(nickname)
	if trimmedNick != "" {
		return trimmedNick
	}
	trimmedUser := strings.TrimSpace(username)
	if utf8.RuneCountInString(trimmedUser) > lobby.MaxRenameRunes {
		runes := []rune(trimmedUser)
		return string(runes[:lobby.MaxRenameRunes])
	}
	return trimmedUser
}

func mapAuthStoreError(err error) (int, string) {
	switch {
	case errors.Is(err, lobby.ErrInvalidUsername):
		return http.StatusBadRequest, "用户名需为 3~20 位字母、数字、下划线或连字符，以字母开头，不可用 _/- 结尾或连续重复"
	case errors.Is(err, lobby.ErrUsernameTaken):
		return http.StatusConflict, "该用户名已被注册"
	case errors.Is(err, lobby.ErrInvalidNickname):
		return http.StatusBadRequest, "昵称需为 2~16 个字符"
	case errors.Is(err, lobby.ErrNicknameTaken):
		return http.StatusConflict, "该昵称已被使用"
	case errors.Is(err, lobby.ErrInvalidPassword):
		return http.StatusBadRequest, "密码需为 8~64 位（不含空格），至少包含字母、数字、符号中的两种，且不能与用户名相同"
	case errors.Is(err, lobby.ErrInvalidCredentials):
		return http.StatusUnauthorized, "用户名或密码错误"
	case errors.Is(err, lobby.ErrUserNotFound):
		return http.StatusNotFound, "账号不存在"
	case errors.Is(err, lobby.ErrNotGuestUser):
		return http.StatusBadRequest, "当前账号已是正式账号，无需重复升级"
	default:
		return http.StatusInternalServerError, "认证服务暂不可用，请稍后重试"
	}
}

// ServeAuthCaptcha 处理 GET /api/auth/captcha，生成一次性图形 SVG 验证码。
func (s *Server) ServeAuthCaptcha(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAuthError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	id, image, err := s.captcha.Generate()
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "验证码生成失败")
		return
	}
	writeAuthJSON(w, http.StatusOK, CaptchaResp{
		CaptchaID: id,
		Image:     image,
	})
}

// ServeAuthRegister 处理 POST /api/auth/register，校验图形验证码并注册正式账号。
func (s *Server) ServeAuthRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAuthError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req AuthRegisterReq
	if err := decodeAuthJSON(w, r, &req); err != nil {
		writeAuthError(w, http.StatusBadRequest, "请求参数格式无效")
		return
	}
	if !s.captcha.Verify(req.CaptchaID, req.CaptchaCode) {
		writeAuthError(w, http.StatusBadRequest, "图形验证码错误或已过期")
		return
	}

	nick := defaultNicknameFromUsername(req.Username, req.Nickname)
	user, err := s.users.RegisterWithPassword(req.Username, nick, req.Password)
	if err != nil {
		status, msg := mapAuthStoreError(err)
		writeAuthError(w, status, msg)
		return
	}

	token, err := s.tokens.Sign(user.UID, user.Nickname)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "登录凭证签发失败")
		return
	}
	s.syncUserToLeaderboard(r.Context(), user)
	if (s.isDevAccount(user.Nickname) || s.isDevAccount(user.Username)) && s.shop != nil {
		_, _ = s.shop.EnsureMinPoints(r.Context(), user.UID, shop.DevAccountMinPoints)
	}

	writeAuthJSON(w, http.StatusOK, AuthResp{
		Token:    token,
		UID:      user.UID,
		Username: user.Username,
		Nickname: user.Nickname,
		AvatarID: user.AvatarID,
		ELO:      user.ELO,
		IsGuest:  false,
	})
}

// ServeAuthLogin 处理 POST /api/auth/login，校验图形验证码与用户名密码后签发 JWT。
func (s *Server) ServeAuthLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAuthError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req AuthLoginReq
	if err := decodeAuthJSON(w, r, &req); err != nil {
		writeAuthError(w, http.StatusBadRequest, "请求参数格式无效")
		return
	}
	if !s.captcha.Verify(req.CaptchaID, req.CaptchaCode) {
		writeAuthError(w, http.StatusBadRequest, "图形验证码错误或已过期")
		return
	}

	user, err := s.users.AuthenticateWithPassword(req.Username, req.Password)
	if err != nil {
		status, msg := mapAuthStoreError(err)
		writeAuthError(w, status, msg)
		return
	}

	tokenTTL := lobby.AutoLoginTokenTTL
	if req.RememberMe != nil && !*req.RememberMe {
		tokenTTL = lobby.SessionTokenTTL
	}
	token, err := s.tokens.SignWithTTL(user.UID, user.Nickname, tokenTTL)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "登录凭证签发失败")
		return
	}
	s.syncUserToLeaderboard(r.Context(), user)
	if (s.isDevAccount(user.Nickname) || s.isDevAccount(user.Username)) && s.shop != nil {
		_, _ = s.shop.EnsureMinPoints(r.Context(), user.UID, shop.DevAccountMinPoints)
	}

	writeAuthJSON(w, http.StatusOK, AuthResp{
		Token:    token,
		UID:      user.UID,
		Username: user.Username,
		Nickname: user.Nickname,
		AvatarID: user.AvatarID,
		ELO:      user.ELO,
		IsGuest:  user.IsGuest,
	})
}

// ServeAuthUpgradeGuest 处理 POST /api/auth/upgrade-guest，将当前游客 JWT 账号就地升级为密码保护的正式账号。
func (s *Server) ServeAuthUpgradeGuest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAuthError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		writeAuthError(w, http.StatusUnauthorized, "缺少有效的游客登录凭证")
		return
	}
	bearerToken := strings.TrimSpace(authHeader[len("bearer "):])
	claims, err := s.tokens.Verify(bearerToken)
	if err != nil {
		writeAuthError(w, http.StatusUnauthorized, "登录凭证无效或已过期，请重新进入")
		return
	}

	var req AuthUpgradeGuestReq
	if err := decodeAuthJSON(w, r, &req); err != nil {
		writeAuthError(w, http.StatusBadRequest, "请求参数格式无效")
		return
	}
	if !s.captcha.Verify(req.CaptchaID, req.CaptchaCode) {
		writeAuthError(w, http.StatusBadRequest, "图形验证码错误或已过期")
		return
	}
	if s.isUserInPlayingMatch(r.Context(), claims.UID) {
		writeAuthError(w, http.StatusConflict, "对局进行中暂不支持升级正式账号")
		return
	}

	nick := defaultNicknameFromUsername(req.Username, req.Nickname)
	user, err := s.users.UpgradeGuestWithPassword(claims.UID, req.Username, nick, req.Password)
	if err != nil {
		status, msg := mapAuthStoreError(err)
		writeAuthError(w, status, msg)
		return
	}

	token, err := s.tokens.Sign(user.UID, user.Nickname)
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "登录凭证签发失败")
		return
	}
	if sess, online := s.hub.Get(user.UID); online {
		if ws, ok := sess.(*wsSession); ok {
			ws.SetIdentity(user.UID, user.Nickname)
		}
	}
	s.syncUserToLeaderboard(r.Context(), user)
	if (s.isDevAccount(user.Nickname) || s.isDevAccount(user.Username)) && s.shop != nil {
		_, _ = s.shop.EnsureMinPoints(r.Context(), user.UID, shop.DevAccountMinPoints)
	}

	writeAuthJSON(w, http.StatusOK, AuthResp{
		Token:    token,
		UID:      user.UID,
		Username: user.Username,
		Nickname: user.Nickname,
		AvatarID: user.AvatarID,
		ELO:      user.ELO,
		IsGuest:  false,
	})
}
