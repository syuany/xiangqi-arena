package lobby

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

func TestTokenManagerSignVerifyTamperAndExpiry(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	tm := NewTokenManager("unit-test-secret", 1*time.Hour, WithTokenNowFunc(func() time.Time { return now }))

	token, err := tm.Sign(10001, "红帅棋友")
	if err != nil {
		t.Fatalf("Sign unexpected error: %v", err)
	}

	claims, err := tm.Verify(token)
	if err != nil {
		t.Fatalf("Verify valid token unexpected error: %v", err)
	}
	if claims.UID != 10001 || claims.Nickname != "红帅棋友" {
		t.Errorf("Verify claims = %+v, want UID=10001 Nickname=红帅棋友", claims)
	}

	// 篡改载荷部分必须拒绝。
	parts := strings.Split(token, ".")
	tamperedPayload := base64.RawURLEncoding.EncodeToString([]byte(`{"uid":99999,"nickname":"hacker","iat":0,"exp":9999999999}`))
	tampered := parts[0] + "." + tamperedPayload + "." + parts[2]
	if _, err := tm.Verify(tampered); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("Verify(tampered) = %v, want %v", err, ErrInvalidToken)
	}

	// alg=none 头部必须拒绝。
	noneHeader := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	if _, err := tm.Verify(noneHeader + "." + parts[1] + "."); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("Verify(alg=none) = %v, want %v", err, ErrInvalidToken)
	}

	// 不同密钥必须拒绝。
	other := NewTokenManager("wrong-secret", 1*time.Hour, WithTokenNowFunc(func() time.Time { return now }))
	if _, err := other.Verify(token); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("Verify(wrong secret) = %v, want %v", err, ErrInvalidToken)
	}

	// 过期后必须返回 ErrTokenExpired。
	now = now.Add(2 * time.Hour)
	if _, err := tm.Verify(token); !errors.Is(err, ErrTokenExpired) {
		t.Errorf("Verify(expired) = %v, want %v", err, ErrTokenExpired)
	}

	// exp <= 0 的畸形令牌必须拒绝（返回 ErrInvalidToken）。
	zeroExpToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"uid":      10001,
		"nickname": "x",
		"iat":      100,
		"exp":      0,
	}).SignedString([]byte("unit-test-secret"))
	if err != nil {
		t.Fatalf("sign zero exp token: %v", err)
	}
	if _, err := tm.Verify(zeroExpToken); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("Verify(exp=0) = %v, want %v", err, ErrInvalidToken)
	}

	// 缺少 exp 声明的令牌必须拒绝（返回 ErrInvalidToken）。
	missingExpToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"uid":      10001,
		"nickname": "x",
		"iat":      100,
	}).SignedString([]byte("unit-test-secret"))
	if err != nil {
		t.Fatalf("sign missing exp token: %v", err)
	}
	if _, err := tm.Verify(missingExpToken); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("Verify(missing exp) = %v, want %v", err, ErrInvalidToken)
	}
}

func TestUserStoreLoginAndIdempotentSettlement(t *testing.T) {
	store := NewUserStore()

	if _, err := store.LoginOrRegister("   "); !errors.Is(err, ErrInvalidNickname) {
		t.Errorf("LoginOrRegister(blank) = %v, want %v", err, ErrInvalidNickname)
	}

	red, err := store.LoginOrRegister("楚河红帅")
	if err != nil {
		t.Fatalf("LoginOrRegister red unexpected error: %v", err)
	}
	redAgain, err := store.LoginOrRegister("楚河红帅")
	if err != nil {
		t.Fatalf("LoginOrRegister red again unexpected error: %v", err)
	}
	if redAgain.UID != red.UID {
		t.Errorf("repeat login UID = %d, want %d", redAgain.UID, red.UID)
	}

	black, err := store.LoginOrRegister("汉界黑将")
	if err != nil {
		t.Fatalf("LoginOrRegister black unexpected error: %v", err)
	}

	// 红黑同 UID 对局必须拒绝结算。
	if _, _, err := store.SettleMatch("match-self", red.UID, red.UID, red.ELO, red.ELO, 1); !errors.Is(err, ErrSamePlayerMatch) {
		t.Errorf("SettleMatch(same UID) = %v, want %v", err, ErrSamePlayerMatch)
	}

	// 首次结算：红胜。
	s1, applied1, err := store.SettleMatch("match-001", red.UID, black.UID, red.ELO, black.ELO, 1)
	if err != nil {
		t.Fatalf("SettleMatch first unexpected error: %v", err)
	}
	if !applied1 {
		t.Fatalf("SettleMatch first applied = false, want true")
	}
	if s1.RedDelta != 16 || s1.BlackDelta != -16 {
		t.Errorf("SettleMatch deltas = (%d, %d), want (16, -16)", s1.RedDelta, s1.BlackDelta)
	}

	// 重复以相同 match_id 结算必须幂等不重复加减分。
	s2, applied2, err := store.SettleMatch("match-001", red.UID, black.UID, red.ELO, black.ELO, 1)
	if err != nil {
		t.Fatalf("SettleMatch duplicate unexpected error: %v", err)
	}
	if applied2 {
		t.Errorf("SettleMatch duplicate applied = true, want false")
	}
	if s2 != s1 {
		t.Errorf("SettleMatch duplicate result = %+v, want %+v", s2, s1)
	}

	gotRed, ok := store.GetByUID(red.UID)
	if !ok || gotRed.ELO != 1216 || gotRed.Wins != 1 || gotRed.Losses != 0 {
		t.Errorf("red after duplicate settle = %+v (ok=%v), want ELO=1216 Wins=1 Losses=0", gotRed, ok)
	}
	gotBlack, ok := store.GetByUID(black.UID)
	if !ok || gotBlack.ELO != 1184 || gotBlack.Wins != 0 || gotBlack.Losses != 1 {
		t.Errorf("black after duplicate settle = %+v (ok=%v), want ELO=1184 Wins=0 Losses=1", gotBlack, ok)
	}
}

func TestUserStorePersistenceAcrossRestart(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state", "users.json")

	// 1. 首次启动：注册玩家并结算一场对局。
	store1 := NewUserStore(WithStateFile(statePath))
	if err := store1.LoadErr(); err != nil {
		t.Fatalf("LoadErr(init) = %v, want nil", err)
	}
	red, err := store1.LoginOrRegister("持久红方")
	if err != nil {
		t.Fatalf("LoginOrRegister red: %v", err)
	}
	black, err := store1.LoginOrRegister("持久黑方")
	if err != nil {
		t.Fatalf("LoginOrRegister black: %v", err)
	}
	_, applied, err := store1.SettleMatch("persist-m-1", red.UID, black.UID, red.ELO, black.ELO, 1)
	if err != nil || !applied {
		t.Fatalf("SettleMatch = (applied=%v, err=%v), want (true, nil)", applied, err)
	}

	// 2. 模拟进程重启：从同一文件重建 UserStore。
	store2 := NewUserStore(WithStateFile(statePath))
	if err := store2.LoadErr(); err != nil {
		t.Fatalf("LoadErr(reload) = %v, want nil", err)
	}

	// 同昵称再次登录应恢复同一 UID 与战绩。
	redReloaded, err := store2.LoginOrRegister("持久红方")
	if err != nil {
		t.Fatalf("reloaded LoginOrRegister red: %v", err)
	}
	if redReloaded.UID != red.UID || redReloaded.ELO != 1216 || redReloaded.Wins != 1 {
		t.Fatalf("reloaded red = %+v, want UID=%d ELO=1216 Wins=1", redReloaded, red.UID)
	}

	// 新注册用户必须分配不冲突的新 UID。
	fresh, err := store2.LoginOrRegister("重启后新人")
	if err != nil {
		t.Fatalf("LoginOrRegister fresh: %v", err)
	}
	if fresh.UID <= black.UID {
		t.Fatalf("fresh UID = %d, want > %d", fresh.UID, black.UID)
	}

	// 已结算 match_id 重启后依然严格幂等。
	_, appliedAgain, err := store2.SettleMatch("persist-m-1", red.UID, black.UID, redReloaded.ELO, 1184, 1)
	if err != nil || appliedAgain {
		t.Fatalf("reloaded duplicate SettleMatch = (applied=%v, err=%v), want (false, nil)", appliedAgain, err)
	}

	// AllUsers 可用于重启后重建排行榜。
	all := store2.AllUsers()
	if len(all) != 3 {
		t.Fatalf("len(AllUsers) = %d, want 3", len(all))
	}
}

func TestChatServiceRateLimitSanitizeAndChannelIsolation(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	svc := NewChatService(
		WithChatNowFunc(func() time.Time { return now }),
		WithChatRateLimit(2, 10*time.Second),
	)

	ctx := context.Background()
	var mu sync.Mutex
	var worldMsgs []ChatMessage
	var roomAMsgs []ChatMessage
	var roomBMsgs []ChatMessage

	cancelWorld, err := svc.SubscribeWorld(ctx, func(m ChatMessage) {
		mu.Lock()
		worldMsgs = append(worldMsgs, m)
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("SubscribeWorld unexpected error: %v", err)
	}
	defer cancelWorld()

	cancelRoomA, err := svc.SubscribeRoom(ctx, "room-A", func(m ChatMessage) {
		mu.Lock()
		roomAMsgs = append(roomAMsgs, m)
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("SubscribeRoom(A) unexpected error: %v", err)
	}
	defer cancelRoomA()

	cancelRoomB, err := svc.SubscribeRoom(ctx, "room-B", func(m ChatMessage) {
		mu.Lock()
		roomBMsgs = append(roomBMsgs, m)
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("SubscribeRoom(B) unexpected error: %v", err)
	}
	defer cancelRoomB()

	// 敏感词脱敏（含大小写折叠后 UTF-8 字节长度变化的 Unicode 字符，如 'İ' 与 'K'）。
	if got := svc.Sanitize("İ外挂与K作弊"); got != "İ**与K**" {
		t.Errorf("Sanitize(unicode fold) = %q, want %q", got, "İ**与K**")
	}

	// 敏感词脱敏 + 世界频道广播。
	pub1, err := svc.Publish(ctx, ChatMessage{
		Channel:        ChatChannelWorld,
		SenderUID:      101,
		SenderNickname: "棋友1",
		Content:        "这把绝对没有外挂和作弊行为",
	})
	if err != nil {
		t.Fatalf("Publish world unexpected error: %v", err)
	}
	wantSanitized := "这把绝对没有**和**行为"
	if pub1.Content != wantSanitized {
		t.Errorf("Sanitized content = %q, want %q", pub1.Content, wantSanitized)
	}

	// 房间频道广播与隔离。
	if _, err := svc.Publish(ctx, ChatMessage{
		Channel:        ChatChannelRoom,
		RoomID:         "room-A",
		SenderUID:      101,
		SenderNickname: "棋友1",
		Content:        "承让了",
	}); err != nil {
		t.Fatalf("Publish room-A unexpected error: %v", err)
	}

	// 第 3 条在 10 秒窗口内触发限流（窗口上限 2 条）。
	if _, err := svc.Publish(ctx, ChatMessage{
		Channel:        ChatChannelWorld,
		SenderUID:      101,
		SenderNickname: "棋友1",
		Content:        "刷屏测试",
	}); !errors.Is(err, ErrChatRateLimited) {
		t.Errorf("3rd Publish in window = %v, want %v", err, ErrChatRateLimited)
	}

	// 超过限流窗口后恢复允许发言。
	now = now.Add(11 * time.Second)
	if _, err := svc.Publish(ctx, ChatMessage{
		Channel:        ChatChannelRoom,
		RoomID:         "room-B",
		SenderUID:      101,
		SenderNickname: "棋友1",
		Content:        "房间B你好",
	}); err != nil {
		t.Fatalf("Publish after rate window unexpected error: %v", err)
	}

	// 超长消息（201 字符）拒绝。
	tooLong := strings.Repeat("棋", MaxChatContentRunes+1)
	if _, err := svc.Publish(ctx, ChatMessage{
		Channel:        ChatChannelWorld,
		SenderUID:      102,
		SenderNickname: "棋友2",
		Content:        tooLong,
	}); !errors.Is(err, ErrChatMessageTooLong) {
		t.Errorf("Publish(201 runes) = %v, want %v", err, ErrChatMessageTooLong)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(worldMsgs) != 1 || worldMsgs[0].Content != wantSanitized {
		t.Errorf("worldMsgs = %+v, want 1 sanitized message", worldMsgs)
	}
	if len(roomAMsgs) != 1 || roomAMsgs[0].Content != "承让了" {
		t.Errorf("roomAMsgs = %+v, want 1 message for room-A", roomAMsgs)
	}
	if len(roomBMsgs) != 1 || roomBMsgs[0].Content != "房间B你好" {
		t.Errorf("roomBMsgs = %+v, want 1 message for room-B", roomBMsgs)
	}
}

func TestMemoryLeaderboardRankingAndSelfRank(t *testing.T) {
	ctx := context.Background()
	lb := NewMemoryLeaderboard()

	entries := []LeaderboardEntry{
		{UID: 1001, Nickname: "甲", ELO: 1250, Wins: 5, Losses: 2},
		{UID: 1002, Nickname: "乙", ELO: 1400, Wins: 10, Losses: 1},
		{UID: 1003, Nickname: "丙", ELO: 1250, Wins: 8, Losses: 4},
		{UID: 1004, Nickname: "丁", ELO: 1100, Wins: 1, Losses: 3},
	}
	for _, e := range entries {
		if err := lb.Upsert(ctx, e); err != nil {
			t.Fatalf("Upsert(%d) unexpected error: %v", e.UID, err)
		}
	}

	top3, err := lb.TopN(ctx, 3)
	if err != nil {
		t.Fatalf("TopN(3) unexpected error: %v", err)
	}
	wantUIDs := []int64{1002, 1003, 1001}
	if len(top3) != len(wantUIDs) {
		t.Fatalf("len(TopN(3)) = %d, want %d", len(top3), len(wantUIDs))
	}
	for i, wantUID := range wantUIDs {
		if top3[i].UID != wantUID || top3[i].Rank != int32(i+1) {
			t.Errorf("top3[%d] = (UID=%d, Rank=%d), want (UID=%d, Rank=%d)",
				i, top3[i].UID, top3[i].Rank, wantUID, i+1)
		}
		if top3[i].RankTitle == "" {
			t.Errorf("top3[%d].RankTitle is empty, want non-empty rank title", i)
		}
	}

	rank, found, err := lb.RankOf(ctx, 1004)
	if err != nil || !found || rank != 4 {
		t.Errorf("RankOf(1004) = (%d, %v, %v), want (4, true, nil)", rank, found, err)
	}
	_, found, err = lb.RankOf(ctx, 9999)
	if err != nil || found {
		t.Errorf("RankOf(9999) = (_, %v, %v), want (_, false, nil)", found, err)
	}
}

func TestUserStoreGuestCleanupAndWeeklyRenameQuota(t *testing.T) {
	// 2026-11-01 是周日 10:00 CST（UTC+8），属于 2026-10-26 周一 05:00 开始的周期。
	cst := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 11, 1, 10, 0, 0, 0, cst)
	statePath := t.TempDir() + "/users.json"

	store := NewUserStore(
		WithStateFile(statePath),
		WithUserStoreNowFunc(func() time.Time { return now }),
		WithGuestInactiveTTL(7*24*time.Hour),
		WithProtectedNicknames("dev"),
	)

	regUser, err := store.LoginOrRegister("过客甲")
	if err != nil {
		t.Fatalf("LoginOrRegister(regUser) error = %v", err)
	}
	guest, err := store.LoginAsGuest("游客_1001")
	if err != nil {
		t.Fatalf("LoginAsGuest(guest) error = %v", err)
	}
	if !guest.IsGuest {
		t.Fatalf("LoginAsGuest IsGuest = false, want true")
	}
	devUser, err := store.LoginOrRegister("dev")
	if err != nil {
		t.Fatalf("LoginOrRegister(dev) error = %v", err)
	}

	// 1. 仅更换头像不消耗改名次数
	updated, rem, err := store.UpdateProfile(regUser.UID, "", "ink_jade")
	if err != nil || updated.AvatarID != "ink_jade" || rem != WeeklyFreeRenames {
		t.Fatalf("avatar-only update = (%+v, rem=%d, err=%v), want avatar=ink_jade rem=%d", updated, rem, err, WeeklyFreeRenames)
	}

	// 2. 本周首次改名成功（剩余 0），第二次触发每周限额
	u, r, uErr := store.UpdateProfile(regUser.UID, "棋客1号", "")
	if uErr != nil || u.Nickname != "棋客1号" || r != 0 {
		t.Fatalf("1st rename = (%+v, rem=%d, err=%v), want rem=0", u, r, uErr)
	}
	if _, _, err := store.UpdateProfile(regUser.UID, "棋客2号", ""); !errors.Is(err, ErrRenameLimitExceeded) {
		t.Fatalf("2nd rename error = %v, want %v", err, ErrRenameLimitExceeded)
	}

	// 3. 北京时间周一 04:59:59（即周日 20:59:59 UTC）尚未刷新，仍为 0 次
	now = time.Date(2026, 11, 1, 20, 59, 59, 0, time.UTC)
	if rem := store.RemainingRenames(regUser.UID); rem != 0 {
		t.Fatalf("Monday 04:59:59 CST remaining renames = %d, want 0", rem)
	}
	if _, _, err := store.UpdateProfile(regUser.UID, "棋客早鸟", ""); !errors.Is(err, ErrRenameLimitExceeded) {
		t.Fatalf("Monday 04:59:59 CST rename error = %v, want %v", err, ErrRenameLimitExceeded)
	}

	// 4. 北京时间周一 05:00:00（即周日 21:00:00 UTC）整点刷新为 1 次免费改名
	now = time.Date(2026, 11, 1, 21, 0, 0, 0, time.UTC)
	if rem := store.RemainingRenames(regUser.UID); rem != WeeklyFreeRenames {
		t.Fatalf("Monday 05:00:00 CST remaining renames = %d, want %d", rem, WeeklyFreeRenames)
	}
	if _, rem, err := store.UpdateProfile(regUser.UID, "新周棋客", ""); err != nil || rem != 0 {
		t.Fatalf("Monday 05:00:00 CST rename = (rem=%d, err=%v), want (0, nil)", rem, err)
	}

	// 5. 发放改名卡额外额度（GrantRenameCredit）后可再次改名，且持久化不丢失
	if _, err := store.GrantRenameCredit(regUser.UID, 0); !errors.Is(err, ErrInvalidRenameCredit) {
		t.Fatalf("GrantRenameCredit(0) error = %v, want %v", err, ErrInvalidRenameCredit)
	}
	afterGrant, err := store.GrantRenameCredit(regUser.UID, 1)
	if err != nil || afterGrant != 1 {
		t.Fatalf("GrantRenameCredit(1) = (%d, %v), want (1, nil)", afterGrant, err)
	}
	if _, rem, err := store.UpdateProfile(regUser.UID, "改名卡棋客", ""); err != nil || rem != 0 {
		t.Fatalf("rename with credit = (rem=%d, err=%v), want (0, nil)", rem, err)
	}
	if _, _, err := store.UpdateProfile(regUser.UID, "超额棋客", ""); !errors.Is(err, ErrRenameLimitExceeded) {
		t.Fatalf("rename after credit spent error = %v, want %v", err, ErrRenameLimitExceeded)
	}

	// 6. 超过 7 天未活跃：仅游客被清理，正式账号与受保护的 dev 账号均永不过期
	now = now.Add(8 * 24 * time.Hour)
	removed := store.CleanupInactiveGuests()
	if removed != 1 {
		t.Fatalf("CleanupInactiveGuests removed = %d, want 1", removed)
	}
	if _, exists := store.GetByUID(guest.UID); exists {
		t.Fatalf("expired guest UID %d should have been removed", guest.UID)
	}
	if _, exists := store.GetByUID(regUser.UID); !exists {
		t.Fatalf("registered user UID %d must NEVER expire", regUser.UID)
	}
	if _, exists := store.GetByUID(devUser.UID); !exists {
		t.Fatalf("protected dev UID %d should be preserved", devUser.UID)
	}
}

func TestUserStoreCustomAvatarDataURLValidationAndPersistence(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "users.json")
	store := NewUserStore(WithStateFile(statePath))

	u, err := store.LoginOrRegister("头像测试员")
	if err != nil {
		t.Fatalf("LoginOrRegister error = %v", err)
	}

	// 1. 合法 webp/png/jpeg DataURL（含真实魔数）应保存成功且不消耗改名次数。
	validWebP := "data:image/webp;base64," + base64.StdEncoding.EncodeToString([]byte{'R', 'I', 'F', 'F', 0x10, 0x00, 0x00, 0x00, 'W', 'E', 'B', 'P', 'V', 'P', '8', ' '})
	updated, rem, err := store.UpdateProfile(u.UID, "", validWebP)
	if err != nil {
		t.Fatalf("UpdateProfile(valid webp) error = %v", err)
	}
	if updated.AvatarID != validWebP || rem != WeeklyFreeRenames {
		t.Fatalf("UpdateProfile(valid webp) = (avatar=%q, rem=%d), want (%q, %d)", updated.AvatarID, rem, validWebP, WeeklyFreeRenames)
	}

	validPNG := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00})
	updated, rem, err = store.UpdateProfile(u.UID, "", validPNG)
	if err != nil || updated.AvatarID != validPNG || rem != WeeklyFreeRenames {
		t.Fatalf("UpdateProfile(valid png) = (avatar=%q, rem=%d, err=%v)", updated.AvatarID, rem, err)
	}

	validJPEG := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10})
	updated, rem, err = store.UpdateProfile(u.UID, "", validJPEG)
	if err != nil || updated.AvatarID != validJPEG || rem != WeeklyFreeRenames {
		t.Fatalf("UpdateProfile(valid jpeg) = (avatar=%q, rem=%d, err=%v)", updated.AvatarID, rem, err)
	}

	// 2. 重启加载后自定义头像持久化保持不变。
	reloaded := NewUserStore(WithStateFile(statePath))
	if err := reloaded.LoadErr(); err != nil {
		t.Fatalf("reloaded LoadErr = %v", err)
	}
	got, ok := reloaded.GetByUID(u.UID)
	if !ok || got.AvatarID != validJPEG {
		t.Fatalf("reloaded user avatar = %q (ok=%v), want %q", got.AvatarID, ok, validJPEG)
	}

	// 3. 严格拒绝 SVG / XSS / 伪造魔数 / 非法前缀 / 非法 Base64 / 超长 DataURL。
	oversizedPayload := base64.StdEncoding.EncodeToString(make([]byte, MaxAvatarDataURLBytes))
	invalidCases := []struct {
		name   string
		avatar string
	}{
		{"svg xss", "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte("<svg onload=alert(1)/>"))},
		{"html data url", "data:text/html;base64," + base64.StdEncoding.EncodeToString([]byte("<script>alert(1)</script>"))},
		{"spoofed png magic", "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("<script>alert(1)</script>"))},
		{"spoofed jpeg magic", "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})},
		{"spoofed webp magic", "data:image/webp;base64," + base64.StdEncoding.EncodeToString([]byte("RIFFfakewavdata!"))},
		{"truncated webp", "data:image/webp;base64," + base64.StdEncoding.EncodeToString([]byte("RIFF1234"))},
		{"javascript scheme", "javascript:alert(1)"},
		{"script tag preset", "<script>alert(1)</script>"},
		{"empty base64 payload", "data:image/png;base64,"},
		{"invalid base64", "data:image/png;base64,!!!not-base64!!!"},
		{"oversized data url", "data:image/webp;base64," + oversizedPayload},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := store.UpdateProfile(u.UID, "", tc.avatar); !errors.Is(err, ErrInvalidAvatar) {
				t.Errorf("UpdateProfile(%s) error = %v, want %v", tc.name, err, ErrInvalidAvatar)
			}
		})
	}

	// 拒绝无效头像后，原头像保持完好且改名次数未被消耗。
	after, _ := store.GetByUID(u.UID)
	if after.AvatarID != validJPEG {
		t.Errorf("avatar after rejected updates = %q, want %q", after.AvatarID, validJPEG)
	}
	if gotRem := store.RemainingRenames(u.UID); gotRem != WeeklyFreeRenames {
		t.Errorf("remaining renames after avatar updates = %d, want %d", gotRem, WeeklyFreeRenames)
	}
}

func TestUserStorePvPStatsPersistence(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "users.json")
	store := NewUserStore(WithStateFile(statePath))

	u, err := store.LoginOrRegister("对局战绩测试员")
	if err != nil {
		t.Fatalf("LoginOrRegister error = %v", err)
	}

	rec, ok := store.RecordPvPResult(u.UID, 1)
	if !ok || rec.Wins != 1 || rec.Losses != 0 || rec.Draws != 0 {
		t.Fatalf("RecordPvPResult(win) = (%+v, %v), want Wins=1", rec, ok)
	}
	rec, ok = store.RecordPvPResult(u.UID, -1)
	if !ok || rec.Wins != 1 || rec.Losses != 1 || rec.Draws != 0 {
		t.Fatalf("RecordPvPResult(loss) = (%+v, %v), want Wins=1 Losses=1", rec, ok)
	}
	rec, ok = store.RecordPvPResult(u.UID, 0)
	if !ok || rec.Wins != 1 || rec.Losses != 1 || rec.Draws != 1 {
		t.Fatalf("RecordPvPResult(draw) = (%+v, %v), want 1/1/1", rec, ok)
	}

	reloaded := NewUserStore(WithStateFile(statePath))
	if err := reloaded.LoadErr(); err != nil {
		t.Fatalf("reloaded LoadErr = %v", err)
	}
	got, exists := reloaded.GetByUID(u.UID)
	if !exists || got.PvPStats != (DifficultyRecord{Wins: 1, Losses: 1, Draws: 1}) {
		t.Fatalf("reloaded PvPStats = %+v (exists=%v), want 1/1/1", got.PvPStats, exists)
	}
}

func TestUserStoreLegacyMigrationArchiveAndRestore(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "users.json")
	archivePath := filepath.Join(dir, "deleted_guests.jsonl")

	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	thirtyDaysAgo := now.Add(-30 * 24 * time.Hour).UnixMilli()
	oneDayAgo := now.Add(-24 * time.Hour).UnixMilli()

	// 写入不含 schema_version 与 is_guest 的旧版 users.json。
	legacyJSON := fmt.Sprintf(`{
  "next_uid": 10005,
  "users": [
    {"uid": 10001, "nickname": "正式棋友", "elo": 1420, "wins": 10, "last_active_at": %d},
    {"uid": 10002, "nickname": "游客_8888", "elo": 1350, "wins": 4, "last_active_at": %d},
    {"uid": 10003, "nickname": "游客_9999", "elo": 1200, "wins": 1, "last_active_at": %d}
  ],
  "settled": {}
}`, thirtyDaysAgo, thirtyDaysAgo, oneDayAgo)
	if err := os.WriteFile(statePath, []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy users.json: %v", err)
	}

	store := NewUserStore(
		WithStateFile(statePath),
		WithDeletedArchiveFile(archivePath),
		WithUserStoreNowFunc(func() time.Time { return now }),
		WithGuestInactiveTTL(7*24*time.Hour),
	)
	if err := store.LoadErr(); err != nil {
		t.Fatalf("LoadErr = %v, want nil", err)
	}

	// 正式棋友即使 30 天未活跃也绝不被清理且 IsGuest=false。
	reg, ok := store.GetByUID(10001)
	if !ok || reg.IsGuest || reg.ELO != 1420 {
		t.Fatalf("migrated registered user = (%+v, ok=%v), want IsGuest=false ELO=1420", reg, ok)
	}
	// 活跃游客被迁移为 IsGuest=true 且保留。
	activeGuest, ok := store.GetByUID(10003)
	if !ok || !activeGuest.IsGuest {
		t.Fatalf("migrated active guest = (%+v, ok=%v), want IsGuest=true", activeGuest, ok)
	}
	// 过期游客被清理并写入归档日志。
	if _, ok := store.GetByUID(10002); ok {
		t.Fatalf("expired legacy guest 10002 should have been pruned on load")
	}

	// 校验 users.json 已升级 schema_version=1。
	persistedRaw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read migrated users.json: %v", err)
	}
	var st persistedUserStore
	if err := json.Unmarshal(persistedRaw, &st); err != nil {
		t.Fatalf("unmarshal migrated users.json: %v", err)
	}
	if st.SchemaVersion != CurrentUserStoreSchemaVersion {
		t.Fatalf("migrated schema_version = %d, want %d", st.SchemaVersion, CurrentUserStoreSchemaVersion)
	}

	// 校验 deleted_guests.jsonl 已归档过期游客完整数据。
	archiveRaw, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("read archive file: %v", err)
	}
	if !strings.Contains(string(archiveRaw), `"游客_8888"`) {
		t.Fatalf("archive file missing deleted guest record: %s", string(archiveRaw))
	}

	// 占用原昵称后恢复，验证确定性后缀与完整数据还原。
	if _, err := store.LoginAsGuest("游客_8888"); err != nil {
		t.Fatalf("LoginAsGuest collision setup: %v", err)
	}
	restored, err := store.RestoreDeletedGuest(10002)
	if err != nil {
		t.Fatalf("RestoreDeletedGuest(10002) error = %v", err)
	}
	if restored.UID != 10002 || restored.ELO != 1350 || restored.Wins != 4 || restored.Nickname != "游客_8888_10002" {
		t.Fatalf("restored guest = %+v, want UID=10002 ELO=1350 Wins=4 Nickname=游客_8888_10002", restored)
	}
	if _, err := store.RestoreDeletedGuest(99999); !errors.Is(err, ErrArchivedUserNotFound) {
		t.Fatalf("RestoreDeletedGuest(missing) = %v, want %v", err, ErrArchivedUserNotFound)
	}
}

func TestUserStoreGuestUpgradePreservesUIDAndPreventsExpiry(t *testing.T) {
	now := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	statePath := filepath.Join(t.TempDir(), "users.json")
	store := NewUserStore(
		WithStateFile(statePath),
		WithUserStoreNowFunc(func() time.Time { return now }),
		WithGuestInactiveTTL(7*24*time.Hour),
	)

	existing, err := store.LoginOrRegister("已占昵称")
	if err != nil {
		t.Fatalf("LoginOrRegister existing: %v", err)
	}
	guest, err := store.LoginAsGuest("游客_2026")
	if err != nil {
		t.Fatalf("LoginAsGuest: %v", err)
	}
	store.RecordPvEResult(guest.UID, 1, 1)
	store.RecordPvPResult(guest.UID, 1)

	if _, err := store.UpgradeGuest(guest.UID, "a"); !errors.Is(err, ErrInvalidNickname) {
		t.Fatalf("UpgradeGuest(short) = %v, want %v", err, ErrInvalidNickname)
	}
	if _, err := store.UpgradeGuest(guest.UID, existing.Nickname); !errors.Is(err, ErrNicknameTaken) {
		t.Fatalf("UpgradeGuest(taken) = %v, want %v", err, ErrNicknameTaken)
	}

	upgraded, err := store.UpgradeGuest(guest.UID, "正式棋王")
	if err != nil {
		t.Fatalf("UpgradeGuest valid error = %v", err)
	}
	if upgraded.UID != guest.UID || upgraded.IsGuest || upgraded.Nickname != "正式棋王" {
		t.Fatalf("upgraded user = %+v, want UID=%d IsGuest=false Nickname=正式棋王", upgraded, guest.UID)
	}
	if upgraded.PvEStats.Easy.Wins != 1 || upgraded.PvPStats.Wins != 1 {
		t.Fatalf("upgraded stats lost: PvE=%+v PvP=%+v", upgraded.PvEStats, upgraded.PvPStats)
	}
	if _, err := store.UpgradeGuest(guest.UID, "再次升级"); !errors.Is(err, ErrNotGuestUser) {
		t.Fatalf("second UpgradeGuest = %v, want %v", err, ErrNotGuestUser)
	}

	// 30 天不活跃后升级后的正式账号绝不被清理。
	now = now.Add(30 * 24 * time.Hour)
	if removed := store.CleanupInactiveGuests(); removed != 0 {
		t.Fatalf("CleanupInactiveGuests removed = %d, want 0", removed)
	}
	if _, ok := store.GetByUID(guest.UID); !ok {
		t.Fatalf("upgraded user UID %d must NEVER expire", guest.UID)
	}
}

func TestUserStorePasswordRegisterLoginAndPersistence(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "users.json")
	store := NewUserStore(WithStateFile(statePath))

	for _, badUser := range []string{"", "ab", "_abc", "-abc", "a b", "中文用户", strings.Repeat("a", MaxUsernameLen+1)} {
		if _, err := store.RegisterWithPassword(badUser, "合法昵称", "secret123"); !errors.Is(err, ErrInvalidUsername) {
			t.Errorf("RegisterWithPassword(user=%q) = %v, want %v", badUser, err, ErrInvalidUsername)
		}
	}
	if _, err := store.RegisterWithPassword("valid_user", "a", "secret123"); !errors.Is(err, ErrInvalidNickname) {
		t.Errorf("RegisterWithPassword(short nick) = %v, want %v", err, ErrInvalidNickname)
	}
	if _, err := store.RegisterWithPassword("valid_user", "合法昵称", "12345"); !errors.Is(err, ErrInvalidPassword) {
		t.Errorf("RegisterWithPassword(short pass) = %v, want %v", err, ErrInvalidPassword)
	}

	u, err := store.RegisterWithPassword("Player_01", "棋坛新秀", "secret123")
	if err != nil {
		t.Fatalf("RegisterWithPassword valid error = %v", err)
	}
	if u.IsGuest || u.Username != "Player_01" || u.Nickname != "棋坛新秀" || u.PasswordHash == "" || u.PasswordHash == "secret123" {
		t.Fatalf("unexpected registered user = %+v", u)
	}

	// 用户名不区分大小写唯一。
	if _, err := store.RegisterWithPassword("player_01", "另一昵称", "secret123"); !errors.Is(err, ErrUsernameTaken) {
		t.Errorf("duplicate username (case-insensitive) = %v, want %v", err, ErrUsernameTaken)
	}
	if _, err := store.RegisterWithPassword("Player_02", "棋坛新秀", "secret123"); !errors.Is(err, ErrNicknameTaken) {
		t.Errorf("duplicate nickname = %v, want %v", err, ErrNicknameTaken)
	}

	// 仅允许大小写不敏感用户名登录，昵称登录与错误密码均必须拒绝。
	if got, err := store.AuthenticateWithPassword("PLAYER_01", "secret123"); err != nil || got.UID != u.UID {
		t.Fatalf("AuthenticateWithPassword(username) = (%+v, %v), want UID=%d", got, err, u.UID)
	}
	if _, err := store.AuthenticateWithPassword("棋坛新秀", "secret123"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("AuthenticateWithPassword(nickname) = %v, want %v", err, ErrInvalidCredentials)
	}
	if _, err := store.AuthenticateWithPassword("player_01", "wrongpass"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("AuthenticateWithPassword(wrong pass) = %v, want %v", err, ErrInvalidCredentials)
	}
	if !store.HasPasswordByNickname("棋坛新秀") || !store.HasPasswordByNickname("player_01") || !store.HasPasswordByUID(u.UID) {
		t.Errorf("expected HasPasswordByNickname and HasPasswordByUID to be true")
	}

	// 重启加载后依然保持密码校验能力。
	reloaded := NewUserStore(WithStateFile(statePath))
	if err := reloaded.LoadErr(); err != nil {
		t.Fatalf("reloaded LoadErr = %v", err)
	}
	if got, err := reloaded.AuthenticateWithPassword("player_01", "secret123"); err != nil || got.UID != u.UID {
		t.Fatalf("reloaded AuthenticateWithPassword = (%+v, %v), want UID=%d", got, err, u.UID)
	}
}

func TestUserStoreLegacyPasswordlessMigration(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "users.json")
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

	// 写入 schema_version=1 且不含 username/password_hash 的历史正式账号（如 Dev、Sean）与游客账号。
	legacyV1 := fmt.Sprintf(`{
  "schema_version": 1,
  "next_uid": 10005,
  "users": [
    {"uid": 10001, "nickname": "Dev", "elo": 1500, "last_active_at": %d},
    {"uid": 10002, "nickname": "中文旧号", "elo": 1200, "last_active_at": %d},
    {"uid": 10003, "nickname": "游客_7777", "is_guest": true, "elo": 1200, "last_active_at": %d}
  ],
  "settled": {}
}`, now.UnixMilli(), now.UnixMilli(), now.UnixMilli())
	if err := os.WriteFile(statePath, []byte(legacyV1), 0o644); err != nil {
		t.Fatalf("write legacy v1 users.json: %v", err)
	}

	store := NewUserStore(
		WithStateFile(statePath),
		WithUserStoreNowFunc(func() time.Time { return now }),
	)
	if err := store.LoadErr(); err != nil {
		t.Fatalf("LoadErr = %v, want nil", err)
	}

	dev, ok := store.GetByUID(10001)
	if !ok || dev.Username != "dev" || dev.Nickname != "Dev" || dev.IsGuest {
		t.Fatalf("migrated Dev = (%+v, ok=%v), want Username=dev Nickname=Dev IsGuest=false", dev, ok)
	}
	cnUser, ok := store.GetByUID(10002)
	if !ok || cnUser.Username != "" {
		t.Fatalf("migrated cnUser = (%+v, ok=%v), want empty Username", cnUser, ok)
	}

	// 校验已持久化 schema_version=2 及回填后的 username。
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read migrated users.json: %v", err)
	}
	var persisted persistedUserStore
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatalf("unmarshal migrated users.json: %v", err)
	}
	if persisted.SchemaVersion != CurrentUserStoreSchemaVersion {
		t.Fatalf("persisted schema_version = %d, want %d", persisted.SchemaVersion, CurrentUserStoreSchemaVersion)
	}

	// 游客不允许走旧账号平滑迁移。
	if _, err := store.AuthenticateWithPassword("游客_7777", "guestpass"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("AuthenticateWithPassword(guest) = %v, want %v", err, ErrInvalidCredentials)
	}
	// 旧正式账号首次凭回填用户名登录时，密码过短必须拒绝。
	if _, err := store.AuthenticateWithPassword("dev", "123"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("AuthenticateWithPassword(legacy short pass) = %v, want %v", err, ErrInvalidPassword)
	}
	// 首次合法密码登录自动绑定 bcrypt 哈希（大小写不敏感匹配 backfilled username）。
	migrated, err := store.AuthenticateWithPassword("Dev", "devpass123")
	if err != nil {
		t.Fatalf("AuthenticateWithPassword(legacy bind) error = %v", err)
	}
	if migrated.UID != dev.UID || migrated.Username != "dev" || migrated.PasswordHash == "" {
		t.Fatalf("migrated legacy user = %+v, want UID=%d Username=dev non-empty hash", migrated, dev.UID)
	}
	// 绑定完成后即刻受 bcrypt 保护，错误密码拒绝，正确密码通过。
	if _, err := store.AuthenticateWithPassword("dev", "anotherpass"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("AuthenticateWithPassword(after bind wrong pass) = %v, want %v", err, ErrInvalidCredentials)
	}
	if got, err := store.AuthenticateWithPassword("DEV", "devpass123"); err != nil || got.UID != dev.UID {
		t.Fatalf("AuthenticateWithPassword(after bind valid pass) = (%+v, %v), want UID=%d", got, err, dev.UID)
	}
}

func TestUserStoreUpgradeGuestWithPassword(t *testing.T) {
	store := NewUserStore()
	if _, err := store.RegisterWithPassword("taken_user", "已占棋友", "secret123"); err != nil {
		t.Fatalf("setup RegisterWithPassword error = %v", err)
	}
	guest, err := store.LoginAsGuest("游客_5555")
	if err != nil {
		t.Fatalf("LoginAsGuest error = %v", err)
	}
	store.RecordPvEResult(guest.UID, 2, 1)
	store.RecordPvPResult(guest.UID, 1)

	if _, err := store.UpgradeGuestWithPassword(guest.UID, "taken_user", "新昵称", "secret123"); !errors.Is(err, ErrUsernameTaken) {
		t.Errorf("UpgradeGuestWithPassword(taken user) = %v, want %v", err, ErrUsernameTaken)
	}
	if _, err := store.UpgradeGuestWithPassword(guest.UID, "guest_up", "a", "secret123"); !errors.Is(err, ErrInvalidNickname) {
		t.Errorf("UpgradeGuestWithPassword(short nick) = %v, want %v", err, ErrInvalidNickname)
	}
	if _, err := store.UpgradeGuestWithPassword(guest.UID, "guest_up", "升级棋王", "123"); !errors.Is(err, ErrInvalidPassword) {
		t.Errorf("UpgradeGuestWithPassword(short pass) = %v, want %v", err, ErrInvalidPassword)
	}

	upgraded, err := store.UpgradeGuestWithPassword(guest.UID, "guest_up", "升级棋王", "upgrade123")
	if err != nil {
		t.Fatalf("UpgradeGuestWithPassword valid error = %v", err)
	}
	if upgraded.UID != guest.UID || upgraded.IsGuest || upgraded.Username != "guest_up" || upgraded.Nickname != "升级棋王" {
		t.Fatalf("upgraded user = %+v, want UID=%d IsGuest=false", upgraded, guest.UID)
	}
	if upgraded.PvEStats.Medium.Wins != 1 || upgraded.PvPStats.Wins != 1 {
		t.Fatalf("upgraded stats lost: PvE=%+v PvP=%+v", upgraded.PvEStats, upgraded.PvPStats)
	}
	if _, err := store.UpgradeGuestWithPassword(guest.UID, "guest_up2", "再次升级", "upgrade123"); !errors.Is(err, ErrNotGuestUser) {
		t.Errorf("second UpgradeGuestWithPassword = %v, want %v", err, ErrNotGuestUser)
	}
	if got, err := store.AuthenticateWithPassword("GUEST_UP", "upgrade123"); err != nil || got.UID != guest.UID {
		t.Fatalf("AuthenticateWithPassword after upgrade = (%+v, %v), want UID=%d", got, err, guest.UID)
	}
}

func TestUserStoreRegisteredGuestPrefixedNicknameNeverExpires(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	statePath := filepath.Join(t.TempDir(), "users.json")
	store := NewUserStore(
		WithStateFile(statePath),
		WithUserStoreNowFunc(func() time.Time { return now }),
		WithGuestInactiveTTL(7*24*time.Hour),
	)

	reg, err := store.RegisterWithPassword("traveler_01", "游客棋圣", "secret123")
	if err != nil {
		t.Fatalf("RegisterWithPassword(guest-prefixed nick) error = %v", err)
	}
	if reg.IsGuest || reg.Nickname != "游客棋圣" {
		t.Fatalf("registered user = %+v, want IsGuest=false Nickname=游客棋圣", reg)
	}

	guest, err := store.LoginAsGuest("游客_6666")
	if err != nil {
		t.Fatalf("LoginAsGuest error = %v", err)
	}
	upgraded, err := store.UpgradeGuestWithPassword(guest.UID, "traveler_02", "游客转正号", "secret123")
	if err != nil {
		t.Fatalf("UpgradeGuestWithPassword(guest-prefixed nick) error = %v", err)
	}
	if upgraded.IsGuest || upgraded.Nickname != "游客转正号" {
		t.Fatalf("upgraded user = %+v, want IsGuest=false Nickname=游客转正号", upgraded)
	}

	// 30 天未活跃后，以「游客」开头的正式账号绝不被当作游客清理。
	now = now.Add(30 * 24 * time.Hour)
	if removed := store.CleanupInactiveGuests(); removed != 0 {
		t.Fatalf("CleanupInactiveGuests removed = %d, want 0", removed)
	}
	if _, ok := store.GetByUID(reg.UID); !ok {
		t.Fatalf("registered user UID %d with guest-prefixed nickname must NEVER expire", reg.UID)
	}
	if _, ok := store.GetByUID(upgraded.UID); !ok {
		t.Fatalf("upgraded user UID %d with guest-prefixed nickname must NEVER expire", upgraded.UID)
	}
}

func TestUsernameAndPasswordPolicyWithLegacyLoginCompat(t *testing.T) {
	store := NewUserStore()

	// 1. 用户名规则：3~20 位，必须以字母开头，不可用 _/- 结尾或连续重复，不可纯数字。
	invalidUsers := []string{
		"ab",
		"123abc",
		"123456",
		"_abc",
		"-abc",
		"abc_",
		"abc-",
		"ab__cd",
		"ab--cd",
		"ab_-cd",
		"中文用户名",
		"a12345678901234567890", // 21 chars
	}
	for _, u := range invalidUsers {
		if _, err := ValidateUsername(u); !errors.Is(err, ErrInvalidUsername) {
			t.Errorf("ValidateUsername(%q) = %v, want %v", u, err, ErrInvalidUsername)
		}
	}
	validUsers := []string{"dev", "Player_01", "xi-ang_qi99", "a1b"}
	for _, u := range validUsers {
		if _, err := ValidateUsername(u); err != nil {
			t.Errorf("ValidateUsername(%q) unexpected error: %v", u, err)
		}
	}

	// 2. 密码规则：8~64 位、无空白/控制字符、至少 2 类字符、不得与用户名相同。
	invalidPasses := []string{
		"ab12345",                // 7 chars (< 8)
		"12345678",               // digits only
		"abcdefgh",               // letters only
		"!@#$%^&*",               // symbols only
		"abc 12345",              // whitespace
		"abc\t12345",             // control/whitespace
		"PolicyUser01",           // equals username (case-insensitive)
		"policyuser01",           // equals username (lowercase)
		strings.Repeat("a1", 33), // 66 chars (> 64)
	}
	for _, p := range invalidPasses {
		if _, err := store.RegisterWithPassword("PolicyUser01", "策略测试", p); !errors.Is(err, ErrInvalidPassword) {
			t.Errorf("RegisterWithPassword(pass=%q) = %v, want %v", p, err, ErrInvalidPassword)
		}
	}

	// 合法密码组合：字母+数字、字母+符号、数字+符号。
	for i, p := range []string{"secret123", "Xiangqi!@#", "1234567!"} {
		uname := fmt.Sprintf("PolicyOK_%d", i)
		nick := fmt.Sprintf("策略合格%d", i)
		if _, err := store.RegisterWithPassword(uname, nick, p); err != nil {
			t.Errorf("RegisterWithPassword(pass=%q) unexpected error: %v", p, err)
		}
	}

	// 3. 历史旧账号向后兼容：已落盘的 6 位纯数字旧密码 + 数字开头旧用户名仍可正常登录。
	statePath := filepath.Join(t.TempDir(), "users.json")
	legacyHash, err := bcrypt.GenerateFromPassword([]byte("123456"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt legacy hash: %v", err)
	}
	legacyState := persistedUserStore{
		SchemaVersion: CurrentUserStoreSchemaVersion,
		NextUID:       10005,
		Users: []User{
			{
				UID:          10001,
				Username:     "123legacy",
				Nickname:     "老玩家",
				PasswordHash: string(legacyHash),
				ELO:          1200,
			},
		},
	}
	raw, _ := json.Marshal(legacyState)
	if err := os.WriteFile(statePath, raw, 0o600); err != nil {
		t.Fatalf("write legacy state: %v", err)
	}

	reloaded := NewUserStore(WithStateFile(statePath))
	got, err := reloaded.AuthenticateWithPassword("123legacy", "123456")
	if err != nil || got.UID != 10001 {
		t.Fatalf("legacy AuthenticateWithPassword = (%+v, %v), want UID=10001", got, err)
	}
}

func TestUserStoreIncrementEscapeCountPersists(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "users.json")
	store := NewUserStore(WithStateFile(statePath))

	u := store.EnsureUser(10001, "逃跑测试")
	if u.EscapeCount != 0 {
		t.Fatalf("initial EscapeCount = %d, want 0", u.EscapeCount)
	}

	if count, ok := store.IncrementEscapeCount(0); ok || count != 0 {
		t.Fatalf("IncrementEscapeCount(0) = (%d, %v), want (0, false)", count, ok)
	}
	if count, ok := store.IncrementEscapeCount(999999); ok || count != 0 {
		t.Fatalf("IncrementEscapeCount(missing) = (%d, %v), want (0, false)", count, ok)
	}

	count1, ok1 := store.IncrementEscapeCount(u.UID)
	if !ok1 || count1 != 1 {
		t.Fatalf("IncrementEscapeCount #1 = (%d, %v), want (1, true)", count1, ok1)
	}
	count2, ok2 := store.IncrementEscapeCount(u.UID)
	if !ok2 || count2 != 2 {
		t.Fatalf("IncrementEscapeCount #2 = (%d, %v), want (2, true)", count2, ok2)
	}

	reloaded := NewUserStore(WithStateFile(statePath))
	persisted, found := reloaded.GetByUID(u.UID)
	if !found || persisted.EscapeCount != 2 {
		t.Fatalf("reloaded user = (%+v, %v), want EscapeCount=2", persisted, found)
	}
}
