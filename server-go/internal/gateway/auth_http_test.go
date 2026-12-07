package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"xiangqi-arena/internal/lobby"
	"xiangqi-arena/internal/rpc"
)

func TestCaptchaStoreSingleUseTTLAndEviction(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	store := NewCaptchaStore(
		WithCaptchaTTL(5*time.Minute),
		WithCaptchaMaxEntries(2),
		WithCaptchaNowFunc(func() time.Time { return now }),
	)

	id1, code1, img1, err := store.generateWithCode()
	if err != nil {
		t.Fatalf("generateWithCode #1 error = %v", err)
	}
	if len(code1) != captchaCodeLength {
		t.Fatalf("code length = %d, want %d", len(code1), captchaCodeLength)
	}
	for _, ch := range code1 {
		if strings.ContainsRune("0O1Il", ch) {
			t.Errorf("captcha code %q contains ambiguous char %q", code1, ch)
		}
	}
	if !strings.HasPrefix(img1, "data:image/svg+xml;base64,") {
		t.Fatalf("unexpected captcha image prefix: %q", img1[:min(32, len(img1))])
	}
	svgRaw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(img1, "data:image/svg+xml;base64,"))
	if err != nil || !strings.Contains(string(svgRaw), "<svg") {
		t.Fatalf("decoded SVG invalid: err=%v raw=%q", err, string(svgRaw))
	}

	// 大小写不敏感通过，且严格单次消费。
	if !store.Verify(id1, strings.ToLower(code1)) {
		t.Fatalf("first Verify(valid) = false, want true")
	}
	if store.Verify(id1, code1) {
		t.Fatalf("second Verify(replay) = true, want false")
	}

	// 错误答案同样立即销毁条目，防止暴力爆破。
	id2, code2, _, err := store.generateWithCode()
	if err != nil {
		t.Fatalf("generateWithCode #2 error = %v", err)
	}
	if store.Verify(id2, "ZZZZ") {
		t.Fatalf("Verify(wrong) = true, want false")
	}
	if store.Verify(id2, code2) {
		t.Fatalf("Verify(after wrong attempt) = true, want false")
	}

	// TTL 过期后必须拒绝。
	id3, code3, _, err := store.generateWithCode()
	if err != nil {
		t.Fatalf("generateWithCode #3 error = %v", err)
	}
	now = now.Add(5*time.Minute + time.Second)
	if store.Verify(id3, code3) {
		t.Fatalf("Verify(expired) = true, want false")
	}

	// 超过容量上限时淘汰最旧条目。
	idA, codeA, _, _ := store.generateWithCode()
	now = now.Add(time.Second)
	idB, codeB, _, _ := store.generateWithCode()
	now = now.Add(time.Second)
	idC, codeC, _, _ := store.generateWithCode()
	if store.Verify(idA, codeA) {
		t.Fatalf("oldest evicted captcha idA should fail verification")
	}
	if !store.Verify(idB, codeB) || !store.Verify(idC, codeC) {
		t.Fatalf("newer captchas idB/idC should succeed")
	}
}

func TestHTTPAuthRegisterLoginUpgradeAndWSSecurity(t *testing.T) {
	battle := newMockBattleBackend()
	defer func() { _ = battle.Close() }()

	captchaStore := NewCaptchaStore()
	userStore := lobby.NewUserStore()
	gw := NewServer(
		NewHub(),
		NewRouter(),
		battle,
		WithUserStore(userStore),
		WithCaptchaStore(captchaStore),
		WithJWTSecret("test-auth-secret"),
	)
	defer gw.Shutdown()

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", gw.ServeWS)
	mux.HandleFunc("/api/auth/captcha", gw.ServeAuthCaptcha)
	mux.HandleFunc("/api/auth/register", gw.ServeAuthRegister)
	mux.HandleFunc("/api/auth/login", gw.ServeAuthLogin)
	mux.HandleFunc("/api/auth/upgrade-guest", gw.ServeAuthUpgradeGuest)

	ts := httptest.NewServer(mux)
	defer ts.Close()

	// 1. GET /api/auth/captcha 返回 no-store 与 SVG DataURL。
	resp, err := http.Get(ts.URL + "/api/auth/captcha")
	if err != nil {
		t.Fatalf("GET /api/auth/captcha error = %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/auth/captcha status = %d, want 200", resp.StatusCode)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	var capResp CaptchaResp
	if err := json.NewDecoder(resp.Body).Decode(&capResp); err != nil {
		t.Fatalf("decode captcha resp: %v", err)
	}
	if capResp.CaptchaID == "" || !strings.HasPrefix(capResp.Image, "data:image/svg+xml;base64,") {
		t.Fatalf("invalid captcha resp = %+v", capResp)
	}

	// 2. POST /api/auth/register 成功注册，绝不返回 password_hash。
	regCapID, regCode, _, err := captchaStore.generateWithCode()
	if err != nil {
		t.Fatalf("generateWithCode: %v", err)
	}
	regBody, _ := json.Marshal(AuthRegisterReq{
		Username:    "GrandMaster1",
		Nickname:    "楚河大师",
		Password:    "pass123456",
		CaptchaID:   regCapID,
		CaptchaCode: regCode,
	})
	regResp, err := http.Post(ts.URL+"/api/auth/register", "application/json", bytes.NewReader(regBody))
	if err != nil {
		t.Fatalf("POST /api/auth/register error = %v", err)
	}
	defer regResp.Body.Close()
	if regResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/auth/register status = %d, want 200", regResp.StatusCode)
	}
	var regRaw map[string]any
	if err := json.NewDecoder(regResp.Body).Decode(&regRaw); err != nil {
		t.Fatalf("decode register resp: %v", err)
	}
	if _, leaked := regRaw["password_hash"]; leaked {
		t.Fatalf("register response leaked password_hash")
	}
	if regRaw["username"] != "GrandMaster1" || regRaw["nickname"] != "楚河大师" || regRaw["is_guest"] != false {
		t.Fatalf("unexpected register payload: %+v", regRaw)
	}

	// 3. 重复用户名返回 409。
	dupCapID, dupCode, _, _ := captchaStore.generateWithCode()
	dupBody, _ := json.Marshal(AuthRegisterReq{
		Username:    "grandmaster1",
		Nickname:    "另一大师",
		Password:    "pass123456",
		CaptchaID:   dupCapID,
		CaptchaCode: dupCode,
	})
	dupResp, err := http.Post(ts.URL+"/api/auth/register", "application/json", bytes.NewReader(dupBody))
	if err != nil {
		t.Fatalf("POST duplicate register error = %v", err)
	}
	_ = dupResp.Body.Close()
	if dupResp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate username status = %d, want 409", dupResp.StatusCode)
	}

	// 4. 错误密码返回 401。
	badPassCapID, badPassCode, _, _ := captchaStore.generateWithCode()
	badPassBody, _ := json.Marshal(AuthLoginReq{
		Username:    "GrandMaster1",
		Password:    "wrongpass",
		CaptchaID:   badPassCapID,
		CaptchaCode: badPassCode,
	})
	badPassResp, err := http.Post(ts.URL+"/api/auth/login", "application/json", bytes.NewReader(badPassBody))
	if err != nil {
		t.Fatalf("POST bad password login error = %v", err)
	}
	_ = badPassResp.Body.Close()
	if badPassResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d, want 401", badPassResp.StatusCode)
	}

	// 5. 正确账号密码登录返回 JWT，且 WS 禁止用裸 Nickname 劫持该账号。
	loginCapID, loginCode, _, _ := captchaStore.generateWithCode()
	loginBody, _ := json.Marshal(AuthLoginReq{
		Username:    "grandmaster1",
		Password:    "pass123456",
		CaptchaID:   loginCapID,
		CaptchaCode: loginCode,
	})
	loginResp, err := http.Post(ts.URL+"/api/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatalf("POST login error = %v", err)
	}
	defer loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("valid login status = %d, want 200", loginResp.StatusCode)
	}
	var authData AuthResp
	if err := json.NewDecoder(loginResp.Body).Decode(&authData); err != nil {
		t.Fatalf("decode login resp: %v", err)
	}
	if authData.Token == "" || authData.UID <= 0 {
		t.Fatalf("unexpected login authData = %+v", authData)
	}

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws dial error = %v", err)
	}
	defer func() { _ = conn.Close() }()

	// 尝试用裸 Nickname 劫持已设密码的账号 -> 必须拒绝 ErrUnauthorized。
	hijackEnv := wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "楚河大师"})
	if hijackEnv.Code != ErrUnauthorized {
		t.Fatalf("WS raw nickname hijack code = %d, want %d (ErrUnauthorized)", hijackEnv.Code, ErrUnauthorized)
	}
	// 尝试用裸 UID 劫持已设密码的账号 -> 必须拒绝 ErrUnauthorized。
	hijackUIDEnv := wsSendAndRead(t, conn, CmdLoginReq, 2, LoginReq{UID: authData.UID})
	if hijackUIDEnv.Code != ErrUnauthorized {
		t.Fatalf("WS raw UID hijack code = %d, want %d (ErrUnauthorized)", hijackUIDEnv.Code, ErrUnauthorized)
	}
	// 使用 HTTP 登录签发的 JWT 连接 WS -> 正常通过并返回 Username。
	jwtEnv := wsSendAndRead(t, conn, CmdLoginReq, 3, LoginReq{Token: authData.Token})
	if jwtEnv.Code != ErrOK {
		t.Fatalf("WS JWT login code = %d (%s), want ErrOK", jwtEnv.Code, jwtEnv.Message)
	}
	var wsLoginResp LoginResp
	if err := json.Unmarshal(jwtEnv.Payload, &wsLoginResp); err != nil {
		t.Fatalf("unmarshal WS LoginResp: %v", err)
	}
	if wsLoginResp.UID != authData.UID || wsLoginResp.Username != "GrandMaster1" || wsLoginResp.Nickname != "楚河大师" {
		t.Fatalf("WS LoginResp = %+v, want UID=%d Username=GrandMaster1", wsLoginResp, authData.UID)
	}

	// 6. 游客通过 POST /api/auth/upgrade-guest 升级正式账号：对局中拒绝，非对局中成功并保留 UID 与战绩。
	guestConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("guest ws dial error = %v", err)
	}
	defer func() { _ = guestConn.Close() }()

	guestEnv := wsSendAndRead(t, guestConn, CmdLoginReq, 1, LoginReq{Nickname: "游客_4321", IsGuest: true})
	if guestEnv.Code != ErrOK {
		t.Fatalf("guest WS login code = %d, want ErrOK", guestEnv.Code)
	}
	var guestLogin LoginResp
	if err := json.Unmarshal(guestEnv.Payload, &guestLogin); err != nil {
		t.Fatalf("unmarshal guest LoginResp: %v", err)
	}
	userStore.RecordPvEResult(guestLogin.UID, 3, 1)

	// 模拟游客处于进行中对局：upgrade-guest 必须返回 409。
	_, _ = battle.CreateRoom(context.Background(), rpc.CreateRoomParams{
		RoomID:        "ROOM-PLAYING",
		MatchID:       "M-PLAYING",
		RedUID:        guestLogin.UID,
		RedNickname:   guestLogin.Nickname,
		BlackUID:      -1,
		BlackNickname: "AI",
	})
	gw.bindRoom("ROOM-PLAYING", &roomBinding{
		matchID:  "M-PLAYING",
		redUID:   guestLogin.UID,
		blackUID: -1,
		isPvE:    true,
	})

	upCap1, upCode1, _, _ := captchaStore.generateWithCode()
	upBody1, _ := json.Marshal(AuthUpgradeGuestReq{
		Username:    "upgraded_hero",
		Nickname:    "转正棋手",
		Password:    "hero12345",
		CaptchaID:   upCap1,
		CaptchaCode: upCode1,
	})
	req1, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/upgrade-guest", bytes.NewReader(upBody1))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("Authorization", "Bearer "+guestLogin.Token)
	upResp1, err := http.DefaultClient.Do(req1)
	if err != nil {
		t.Fatalf("upgrade-guest while playing error = %v", err)
	}
	_ = upResp1.Body.Close()
	if upResp1.StatusCode != http.StatusConflict {
		t.Fatalf("upgrade-guest while playing status = %d, want 409", upResp1.StatusCode)
	}

	// 结束对局后再次升级 -> 200，保留原 UID 与大师人机胜场。
	gw.unbindRoom("ROOM-PLAYING")
	upCap2, upCode2, _, _ := captchaStore.generateWithCode()
	upBody2, _ := json.Marshal(AuthUpgradeGuestReq{
		Username:    "upgraded_hero",
		Nickname:    "转正棋手",
		Password:    "hero12345",
		CaptchaID:   upCap2,
		CaptchaCode: upCode2,
	})
	req2, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/upgrade-guest", bytes.NewReader(upBody2))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Authorization", "Bearer "+guestLogin.Token)
	upResp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("upgrade-guest valid error = %v", err)
	}
	defer upResp2.Body.Close()
	if upResp2.StatusCode != http.StatusOK {
		t.Fatalf("upgrade-guest valid status = %d, want 200", upResp2.StatusCode)
	}
	var upData AuthResp
	if err := json.NewDecoder(upResp2.Body).Decode(&upData); err != nil {
		t.Fatalf("decode upgrade resp: %v", err)
	}
	if upData.UID != guestLogin.UID || upData.Username != "upgraded_hero" || upData.Nickname != "转正棋手" || upData.IsGuest {
		t.Fatalf("unexpected upgrade resp = %+v, want UID=%d IsGuest=false", upData, guestLogin.UID)
	}
	gotUser, ok := userStore.GetByUID(guestLogin.UID)
	if !ok || gotUser.PvEStats.Master.Wins != 1 || gotUser.IsGuest {
		t.Fatalf("upgraded stored user = (%+v, ok=%v), want Master.Wins=1 IsGuest=false", gotUser, ok)
	}

	// 7. 注册正式账号允许使用「游客」前缀昵称（is_guest 必须为 false），且登录严格只认用户名不认昵称。
	gpCapID, gpCode, _, _ := captchaStore.generateWithCode()
	gpBody, _ := json.Marshal(AuthRegisterReq{
		Username:    "guest_named_pro",
		Nickname:    "游客棋侠",
		Password:    "propass123",
		CaptchaID:   gpCapID,
		CaptchaCode: gpCode,
	})
	gpResp, err := http.Post(ts.URL+"/api/auth/register", "application/json", bytes.NewReader(gpBody))
	if err != nil {
		t.Fatalf("POST register guest-prefixed nick error = %v", err)
	}
	defer gpResp.Body.Close()
	if gpResp.StatusCode != http.StatusOK {
		t.Fatalf("register guest-prefixed nick status = %d, want 200", gpResp.StatusCode)
	}
	var gpData AuthResp
	if err := json.NewDecoder(gpResp.Body).Decode(&gpData); err != nil {
		t.Fatalf("decode guest-prefixed register resp: %v", err)
	}
	if gpData.IsGuest || gpData.Nickname != "游客棋侠" {
		t.Fatalf("guest-prefixed register resp = %+v, want IsGuest=false Nickname=游客棋侠", gpData)
	}

	nickLoginCapID, nickLoginCode, _, _ := captchaStore.generateWithCode()
	nickLoginBody, _ := json.Marshal(AuthLoginReq{
		Username:    "游客棋侠",
		Password:    "propass123",
		CaptchaID:   nickLoginCapID,
		CaptchaCode: nickLoginCode,
	})
	nickLoginResp, err := http.Post(ts.URL+"/api/auth/login", "application/json", bytes.NewReader(nickLoginBody))
	if err != nil {
		t.Fatalf("POST nickname login error = %v", err)
	}
	_ = nickLoginResp.Body.Close()
	if nickLoginResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("nickname-only login status = %d, want 401", nickLoginResp.StatusCode)
	}
}

func TestHTTPAuthLoginRememberMeTokenTTL(t *testing.T) {
	battle := newMockBattleBackend()
	defer func() { _ = battle.Close() }()

	captchaStore := NewCaptchaStore()
	userStore := lobby.NewUserStore()
	if _, err := userStore.RegisterWithPassword("remember_hero", "自动登录棋手", "pass123456"); err != nil {
		t.Fatalf("RegisterWithPassword error = %v", err)
	}

	gw := NewServer(
		NewHub(),
		NewRouter(),
		battle,
		WithUserStore(userStore),
		WithCaptchaStore(captchaStore),
		WithJWTSecret("test-remember-me-secret"),
	)
	defer gw.Shutdown()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/auth/login", gw.ServeAuthLogin)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	boolPtr := func(v bool) *bool { return &v }
	cases := []struct {
		name       string
		rememberMe *bool
		wantTTL    time.Duration
	}{
		{
			name:       "default_omitted_30d",
			rememberMe: nil,
			wantTTL:    lobby.AutoLoginTokenTTL,
		},
		{
			name:       "remember_me_true_30d",
			rememberMe: boolPtr(true),
			wantTTL:    lobby.AutoLoginTokenTTL,
		},
		{
			name:       "remember_me_false_24h",
			rememberMe: boolPtr(false),
			wantTTL:    lobby.SessionTokenTTL,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			capID, capCode, _, err := captchaStore.generateWithCode()
			if err != nil {
				t.Fatalf("generateWithCode error = %v", err)
			}
			body, _ := json.Marshal(AuthLoginReq{
				Username:    "remember_hero",
				Password:    "pass123456",
				CaptchaID:   capID,
				CaptchaCode: capCode,
				RememberMe:  tc.rememberMe,
			})
			resp, err := http.Post(ts.URL+"/api/auth/login", "application/json", bytes.NewReader(body))
			if err != nil {
				t.Fatalf("POST /api/auth/login error = %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			var authData AuthResp
			if err := json.NewDecoder(resp.Body).Decode(&authData); err != nil {
				t.Fatalf("decode login resp: %v", err)
			}
			claims, err := gw.tokens.Verify(authData.Token)
			if err != nil {
				t.Fatalf("Verify token error = %v", err)
			}
			gotTTL := time.Duration(claims.ExpiresAt-claims.IssuedAt) * time.Second
			if gotTTL != tc.wantTTL {
				t.Fatalf("token TTL = %v, want %v", gotTTL, tc.wantTTL)
			}
		})
	}
}
