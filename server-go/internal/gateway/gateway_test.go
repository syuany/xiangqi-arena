package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/prometheus/client_golang/prometheus"

	"xiangqi-arena/internal/lobby"
	"xiangqi-arena/internal/match"
	"xiangqi-arena/internal/metrics"
	"xiangqi-arena/internal/replay"
	"xiangqi-arena/internal/rpc"
	"xiangqi-arena/internal/shop"
)

// mockSession 用于单元测试 Hub 并发与顶号踢人逻辑
type mockSession struct {
	uid      int64
	nickname string
	mu       sync.Mutex
	sent     [][]byte
	kicked   bool
	kickMsg  string
	closed   bool
}

func (m *mockSession) UID() int64       { return m.uid }
func (m *mockSession) Nickname() string { return m.nickname }
func (m *mockSession) Send(frame []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrSessionClosed
	}
	cp := append([]byte(nil), frame...)
	m.sent = append(m.sent, cp)
	return nil
}
func (m *mockSession) KickOut(reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.kicked = true
	m.kickMsg = reason
	return nil
}
func (m *mockSession) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	return nil
}

func TestHubDuplicateLoginKickOutAndSafeUnregister(t *testing.T) {
	hub := NewHub()
	s1 := &mockSession{uid: 1001, nickname: "Alice"}
	s2 := &mockSession{uid: 1001, nickname: "Alice-New"}

	hub.Register(s1)
	if hub.OnlineCount() != 1 {
		t.Fatalf("expected 1 online, got %d", hub.OnlineCount())
	}

	// 同 UID 再次登录必须顶掉 s1
	hub.Register(s2)
	if !s1.kicked || s1.kickMsg != "duplicate_login" || !s1.closed {
		t.Fatalf("expected s1 to be kicked & closed, got kicked=%v reason=%q closed=%v",
			s1.kicked, s1.kickMsg, s1.closed)
	}
	if hub.OnlineCount() != 1 {
		t.Fatalf("expected 1 online after duplicate login, got %d", hub.OnlineCount())
	}

	// 旧连接 s1 退出调用 Unregister 时不得误删新连接 s2
	if hub.Unregister(s1) {
		t.Fatalf("Unregister(s1) should return false when s2 is active")
	}
	if !hub.SendTo(1001, []byte("hello")) {
		t.Fatalf("SendTo(1001) should reach s2")
	}
	if len(s2.sent) != 1 || string(s2.sent[0]) != "hello" {
		t.Fatalf("expected s2 to receive hello, got %v", s2.sent)
	}

	// 注销 s2 应成功
	if !hub.Unregister(s2) {
		t.Fatalf("Unregister(s2) should return true")
	}
	if hub.OnlineCount() != 0 {
		t.Fatalf("expected 0 online, got %d", hub.OnlineCount())
	}

	// 并发竞态压测（配合 go test -race 验证）
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				s := &mockSession{uid: int64(id%4 + 1)}
				hub.Register(s)
				hub.SendTo(s.uid, []byte("ping"))
				hub.Unregister(s)
			}
		}(i)
	}
	wg.Wait()
}

func TestRouterDispatchAndUnknownCmd(t *testing.T) {
	r := NewRouter()
	var called atomic.Bool
	r.Handle(CmdHeartbeatReq, func(_ context.Context, _ Session, seq uint64, payload []byte) error {
		if seq != 42 || string(payload) != "{}" {
			t.Errorf("unexpected args seq=%d payload=%q", seq, string(payload))
		}
		called.Store(true)
		return nil
	})

	sess := &mockSession{uid: 1}
	if err := r.Dispatch(context.Background(), sess, CmdHeartbeatReq, 42, []byte("{}")); err != nil {
		t.Fatalf("dispatch failed: %v", err)
	}
	if !called.Load() {
		t.Fatalf("expected handler to be invoked")
	}
	if err := r.Dispatch(context.Background(), sess, 9999, 1, nil); !errors.Is(err, ErrUnknownCommand) {
		t.Fatalf("expected ErrUnknownCommand, got %v", err)
	}
}

// mockBattleBackend 仅用于 Gateway 协议/会话层单测（验证不泄露暗子与状态流转）
type mockBattleBackend struct {
	mu          sync.Mutex
	rooms       map[string]*rpc.RoomSnapshot
	presenceLog []string
	eventsCh    chan rpc.RoomEvent
}

func newMockBattleBackend() *mockBattleBackend {
	return &mockBattleBackend{
		rooms:    make(map[string]*rpc.RoomSnapshot),
		eventsCh: make(chan rpc.RoomEvent, 16),
	}
}

func (m *mockBattleBackend) Target() string                           { return "mock://battle" }
func (m *mockBattleBackend) HealthCheck(context.Context) error        { return nil }
func (m *mockBattleBackend) Events() <-chan rpc.RoomEvent             { return m.eventsCh }
func (m *mockBattleBackend) Close() error                             { close(m.eventsCh); return nil }
func (m *mockBattleBackend) RemoveRoom(context.Context, string) error { return nil }

func (m *mockBattleBackend) CreateRoom(_ context.Context, p rpc.CreateRoomParams) (*rpc.RoomSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	totalMs := int64(600000)
	stepMs := int64(30000)
	if p.UnlimitedTime {
		totalMs = 0
		stepMs = 0
	}
	state := rpc.RoomStateWaiting
	var blackPlayer rpc.PlayerView
	if p.BlackUID != 0 {
		state = rpc.RoomStatePlaying
		blackPlayer = rpc.PlayerView{
			UID: p.BlackUID, Nickname: p.BlackNickname, Online: true,
			TotalLeftMs: totalMs, StepLeftMs: stepMs,
		}
	}
	snap := &rpc.RoomSnapshot{
		RoomID:      p.RoomID,
		MatchID:     p.MatchID,
		State:       state,
		Mode:        rpc.GameModeJieqi,
		SeqVersion:  1,
		CurrentTurn: rpc.SideRed,
		RedPlayer: rpc.PlayerView{
			UID: p.RedUID, Nickname: p.RedNickname, Online: true,
			TotalLeftMs: totalMs, StepLeftMs: stepMs,
		},
		BlackPlayer: blackPlayer,
		Pieces: []rpc.VisiblePiece{
			{PieceID: 1, Side: rpc.SideRed, Type: rpc.PieceGeneral, IsHidden: false, Row: 9, Col: 4},
			{PieceID: 2, Side: rpc.SideBlack, Type: rpc.PieceGeneral, IsHidden: false, Row: 0, Col: 4},
			{PieceID: 3, Side: rpc.SideRed, Type: rpc.PieceHidden, IsHidden: true, Row: 6, Col: 0},
			{PieceID: 4, Side: rpc.SideBlack, Type: rpc.PieceHidden, IsHidden: true, Row: 3, Col: 0},
		},
		RedCaptured:   []rpc.PieceType{},
		BlackCaptured: []rpc.PieceType{},
	}
	m.rooms[p.RoomID] = snap
	return cloneSnapshot(snap), nil
}

func (m *mockBattleBackend) JoinRoom(_ context.Context, roomID string, uid int64, nickname string) (*rpc.RoomSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snap, ok := m.rooms[roomID]
	if !ok {
		return nil, errors.New("room not found")
	}
	snap.BlackPlayer = rpc.PlayerView{
		UID: uid, Nickname: nickname, Online: true,
		TotalLeftMs: 600000, StepLeftMs: 30000,
	}
	snap.State = rpc.RoomStatePlaying
	return cloneSnapshot(snap), nil
}

func (m *mockBattleBackend) GetSnapshot(_ context.Context, roomID string, _ int64) (*rpc.RoomSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snap, ok := m.rooms[roomID]
	if !ok {
		return nil, errors.New("room not found")
	}
	return cloneSnapshot(snap), nil
}

func (m *mockBattleBackend) SubmitMove(_ context.Context, roomID string, _ int64, move rpc.Move) (*rpc.MoveOutcome, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snap, ok := m.rooms[roomID]
	if !ok {
		return nil, errors.New("room not found")
	}
	snap.SeqVersion++
	snap.MoveCount++
	if snap.CurrentTurn == rpc.SideRed {
		snap.CurrentTurn = rpc.SideBlack
	} else {
		snap.CurrentTurn = rpc.SideRed
	}
	for i := range snap.Pieces {
		if snap.Pieces[i].Row == move.From.Row && snap.Pieces[i].Col == move.From.Col {
			snap.Pieces[i].Row = move.To.Row
			snap.Pieces[i].Col = move.To.Col
			snap.Pieces[i].IsHidden = false
			snap.Pieces[i].Type = rpc.PieceChariot
		}
	}
	return &rpc.MoveOutcome{
		Revealed:      true,
		RevealedPiece: rpc.PieceChariot,
		Snapshot:      cloneSnapshot(snap),
	}, nil
}

func (m *mockBattleBackend) Resign(_ context.Context, roomID string, uid int64) (*rpc.GameOverInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snap, ok := m.rooms[roomID]
	if !ok {
		return nil, errors.New("room not found")
	}
	winner := rpc.SideBlack
	if uid == snap.BlackPlayer.UID {
		winner = rpc.SideRed
	}
	snap.State = rpc.RoomStateFinished
	snap.Winner = winner
	snap.GameOverReason = rpc.GameOverResign
	return &rpc.GameOverInfo{
		RoomID:   roomID,
		MatchID:  snap.MatchID,
		RedUID:   snap.RedPlayer.UID,
		BlackUID: snap.BlackPlayer.UID,
		Winner:   winner,
		Reason:   rpc.GameOverResign,
	}, nil
}

func (m *mockBattleBackend) UpdatePresence(_ context.Context, roomID string, uid int64, online bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := "offline"
	if online {
		state = "online"
	}
	m.presenceLog = append(m.presenceLog, roomID+":"+state)
	if snap, ok := m.rooms[roomID]; ok {
		if snap.RedPlayer.UID == uid {
			snap.RedPlayer.Online = online
		}
		if snap.BlackPlayer.UID == uid {
			snap.BlackPlayer.Online = online
		}
	}
	return nil
}

func cloneSnapshot(s *rpc.RoomSnapshot) *rpc.RoomSnapshot {
	cp := *s
	cp.Pieces = append([]rpc.VisiblePiece(nil), s.Pieces...)
	cp.RedCaptured = append([]rpc.PieceType(nil), s.RedCaptured...)
	cp.BlackCaptured = append([]rpc.PieceType(nil), s.BlackCaptured...)
	return &cp
}

func wsSendAndRead(t *testing.T, conn *websocket.Conn, cmd uint32, seq uint64, payload any) Envelope {
	t.Helper()
	frame, err := MarshalEnvelope(cmd, seq, ErrOK, "", payload)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, frame); err != nil {
		t.Fatalf("ws write: %v", err)
	}
	return wsReadEnv(t, conn)
}

func wsReadEnv(t *testing.T, conn *websocket.Conn) Envelope {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ws read: %v", err)
	}
	var env Envelope
	if err := json.Unmarshal(data, &env); err != nil {
		t.Fatalf("unmarshal envelope: %v", err)
	}
	return env
}

func TestGatewayWSFullRoomFlowAndReconnect(t *testing.T) {
	backend := newMockBattleBackend()
	defer backend.Close()

	hub := NewHub()
	router := NewRouter()
	gw := NewServer(hub, router, backend)
	defer gw.Shutdown()

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", gw.ServeWS)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"

	// 1. 红方登录并创建房间
	redConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial red: %v", err)
	}
	defer redConn.Close()

	loginRed := wsSendAndRead(t, redConn, CmdLoginReq, 1, LoginReq{UID: 101, Nickname: "RedHero"})
	if loginRed.Cmd != CmdLoginResp || loginRed.Code != ErrOK {
		t.Fatalf("unexpected red login resp: %+v", loginRed)
	}

	// 心跳验证
	hb := wsSendAndRead(t, redConn, CmdHeartbeatReq, 2, map[string]any{})
	if hb.Cmd != CmdHeartbeatResp || hb.Code != ErrOK {
		t.Fatalf("unexpected heartbeat resp: %+v", hb)
	}

	createEnv := wsSendAndRead(t, redConn, CmdRoomCreateReq, 3, RoomCreateReq{RoomID: "ROOM-1"})
	if createEnv.Cmd != CmdRoomSnapshotNotify || createEnv.Code != ErrOK {
		t.Fatalf("unexpected create room resp: %+v", createEnv)
	}

	// 2. 黑方登录并加入房间，双方均收到 PLAYING 快照
	blackConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial black: %v", err)
	}
	defer blackConn.Close()

	_ = wsSendAndRead(t, blackConn, CmdLoginReq, 1, LoginReq{UID: 102, Nickname: "BlackMaster"})

	// 活跃房间 ROOM-1 已存在，另一名玩家尝试同名创建必须被拒绝且不可覆写原房间
	dupCreate := wsSendAndRead(t, blackConn, CmdRoomCreateReq, 99, RoomCreateReq{RoomID: "ROOM-1"})
	if dupCreate.Code != ErrInvalidParam {
		t.Fatalf("expected ErrInvalidParam when creating duplicate active room, got %+v", dupCreate)
	}

	joinBlack := wsSendAndRead(t, blackConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: "ROOM-1"})
	joinRed := wsReadEnv(t, redConn)
	if joinBlack.Cmd != CmdRoomSnapshotNotify || joinRed.Cmd != CmdRoomSnapshotNotify {
		t.Fatalf("expected both players to receive snapshot on join")
	}

	// 3. 红方走子，双方收到 MoveBroadcast
	moveRed := wsSendAndRead(t, redConn, CmdMoveReq, 4, MoveReq{
		RoomID: "ROOM-1",
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 5, Col: 0},
	})
	moveBlack := wsReadEnv(t, blackConn)
	if moveRed.Cmd != CmdMoveBroadcast || moveBlack.Cmd != CmdMoveBroadcast {
		t.Fatalf("expected both players to receive MoveBroadcast")
	}

	// 4. 红方顶号重连：旧连接应收到 KickOutNotify，新连接登录自动收到最新快照
	redConn2, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial red2: %v", err)
	}
	defer redConn2.Close()

	loginRed2 := wsSendAndRead(t, redConn2, CmdLoginReq, 1, LoginReq{UID: 101, Nickname: "RedHero"})
	if loginRed2.Cmd != CmdLoginResp || loginRed2.Code != ErrOK {
		t.Fatalf("unexpected red2 login: %+v", loginRed2)
	}
	autoSnap := wsReadEnv(t, redConn2)
	if autoSnap.Cmd != CmdRoomSnapshotNotify {
		t.Fatalf("expected auto reconnect snapshot, got cmd=%d", autoSnap.Cmd)
	}
	kickEnv := wsReadEnv(t, redConn)
	if kickEnv.Cmd != CmdKickOutNotify {
		t.Fatalf("expected old redConn to receive KickOutNotify, got cmd=%d", kickEnv.Cmd)
	}

	// 5. 黑方认输，双方收到 GameOverNotify
	overBlack := wsSendAndRead(t, blackConn, CmdResignReq, 5, ResignReq{RoomID: "ROOM-1"})
	overRed := wsReadEnv(t, redConn2)
	if overBlack.Cmd != CmdGameOverNotify || overRed.Cmd != CmdGameOverNotify {
		t.Fatalf("expected GameOverNotify on both clients")
	}
}

func TestGatewayWithRealCppBridge(t *testing.T) {
	binPath := rpc.DefaultBridgeBinary()
	if _, err := os.Stat(binPath); err != nil {
		t.Skipf("battle_bridge binary not present at %s; build server-cpp to run live bridge test", binPath)
	}

	bridge, err := rpc.NewSubprocessBattleClient(binPath)
	if err != nil {
		t.Fatalf("start battle_bridge: %v", err)
	}
	defer bridge.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := bridge.HealthCheck(ctx); err != nil {
		t.Fatalf("bridge health check failed: %v", err)
	}

	hub := NewHub()
	router := NewRouter()
	gw := NewServer(hub, router, bridge)
	defer gw.Shutdown()

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", gw.ServeWS)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	redConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial red: %v", err)
	}
	defer redConn.Close()

	blackConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial black: %v", err)
	}
	defer blackConn.Close()

	_ = wsSendAndRead(t, redConn, CmdLoginReq, 1, LoginReq{UID: 201, Nickname: "R"})
	_ = wsSendAndRead(t, blackConn, CmdLoginReq, 1, LoginReq{UID: 202, Nickname: "B"})

	createEnv := wsSendAndRead(t, redConn, CmdRoomCreateReq, 2, RoomCreateReq{RoomID: "CPP-1"})
	var snap rpc.RoomSnapshot
	if err := json.Unmarshal(createEnv.Payload, &snap); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	// 防透视安全断言：C++ 引擎返回的 30 枚暗子全部为 PieceHidden (1)
	hiddenCount := 0
	for _, p := range snap.Pieces {
		if p.IsHidden {
			if p.Type != rpc.PieceHidden {
				t.Fatalf("SECURITY VIOLATION: hidden piece leaked type=%d", p.Type)
			}
			hiddenCount++
		}
	}
	if hiddenCount != 30 {
		t.Fatalf("expected 30 hidden pieces, got %d", hiddenCount)
	}

	_ = wsSendAndRead(t, blackConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: "CPP-1"})
	_ = wsReadEnv(t, redConn)

	// 非法着法（未过河暗兵横走）必须被 C++ 引擎拦截
	illegalEnv := wsSendAndRead(t, redConn, CmdMoveReq, 3, MoveReq{
		RoomID: "CPP-1",
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 6, Col: 1},
	})
	if illegalEnv.Code != ErrIllegalMove {
		t.Fatalf("expected ErrIllegalMove for sideways uncrossed soldier, got code=%d", illegalEnv.Code)
	}

	// 合法着法（暗兵前进翻明）应广播给双方
	okMove := wsSendAndRead(t, redConn, CmdMoveReq, 4, MoveReq{
		RoomID: "CPP-1",
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 5, Col: 0},
	})
	okMoveBlack := wsReadEnv(t, blackConn)
	if okMove.Code != ErrOK || okMoveBlack.Code != ErrOK {
		t.Fatalf("expected legal move broadcast OK on both clients")
	}
	var bc MoveBroadcast
	if err := json.Unmarshal(okMove.Payload, &bc); err != nil {
		t.Fatalf("unmarshal MoveBroadcast: %v", err)
	}
	if !bc.Revealed || bc.RevealedPiece == rpc.PieceHidden || bc.RevealedPiece == rpc.PieceNone {
		t.Fatalf("expected revealed real piece after first move, got %+v", bc)
	}
}

func dialTestGateway(t *testing.T, opts ...ServerOption) (*Server, *mockBattleBackend, string, func()) {
	t.Helper()
	backend := newMockBattleBackend()
	hub := NewHub()
	router := NewRouter()
	gw := NewServer(hub, router, backend, opts...)

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", gw.ServeWS)
	ts := httptest.NewServer(mux)
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"

	cleanup := func() {
		ts.Close()
		gw.Shutdown()
		_ = backend.Close()
	}
	return gw, backend, wsURL, cleanup
}

func TestGatewayJWTLoginMatchmakingAndDisconnectCleanup(t *testing.T) {
	pool := match.NewPool(
		match.WithScanInterval(20*time.Millisecond),
		match.WithBotFallbackAfter(0),
	)
	_, _, wsURL, cleanup := dialTestGateway(t,
		WithJWTSecret("gw-test-secret"),
		WithMatchPool(pool),
	)
	defer cleanup()

	// 1. 玩家 A 通过昵称登录获取 JWT；校验篡改 JWT 被拒绝。
	connA, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial A: %v", err)
	}
	badLogin := wsSendAndRead(t, connA, CmdLoginReq, 1, LoginReq{Token: "bad.jwt.token"})
	if badLogin.Code != ErrUnauthorized {
		t.Fatalf("bad JWT code = %d, want %d", badLogin.Code, ErrUnauthorized)
	}

	loginAEnv := wsSendAndRead(t, connA, CmdLoginReq, 2, LoginReq{Nickname: "棋友甲"})
	if loginAEnv.Code != ErrOK {
		t.Fatalf("login A failed: %+v", loginAEnv)
	}
	var loginA LoginResp
	if err := json.Unmarshal(loginAEnv.Payload, &loginA); err != nil {
		t.Fatalf("unmarshal loginA: %v", err)
	}
	if loginA.Token == "" || loginA.ELO != match.DefaultELO {
		t.Fatalf("unexpected loginA = %+v", loginA)
	}

	// 2. 玩家 A 入队 -> 取消 -> 再入队 -> 断线必须自动移出队列（防幽灵匹配）。
	startEnv := wsSendAndRead(t, connA, CmdMatchStartReq, 3, MatchStartReq{Mode: rpc.GameModeJieqi})
	if startEnv.Cmd != CmdMatchStartResp || startEnv.Code != ErrOK {
		t.Fatalf("match start failed: %+v", startEnv)
	}
	cancelEnv := wsSendAndRead(t, connA, CmdMatchCancelReq, 4, MatchCancelReq{})
	if cancelEnv.Cmd != CmdMatchCancelResp || cancelEnv.Code != ErrOK {
		t.Fatalf("match cancel failed: %+v", cancelEnv)
	}
	_ = wsSendAndRead(t, connA, CmdMatchStartReq, 5, MatchStartReq{Mode: rpc.GameModeJieqi})
	if pool.QueueSize() != 1 {
		t.Fatalf("QueueSize before disconnect = %d, want 1", pool.QueueSize())
	}
	_ = connA.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && pool.QueueSize() != 0 {
		time.Sleep(15 * time.Millisecond)
	}
	if pool.QueueSize() != 0 {
		t.Fatalf("QueueSize after disconnect = %d, want 0 (ghost match leak)", pool.QueueSize())
	}

	// 3. 玩家 A 凭 JWT 恢复登录，与玩家 B 双人匹配成局。
	connA2, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial A2: %v", err)
	}
	defer connA2.Close()

	resumeEnv := wsSendAndRead(t, connA2, CmdLoginReq, 1, LoginReq{Token: loginA.Token})
	if resumeEnv.Code != ErrOK {
		t.Fatalf("JWT resume failed: %+v", resumeEnv)
	}
	var resumed LoginResp
	_ = json.Unmarshal(resumeEnv.Payload, &resumed)
	if resumed.UID != loginA.UID || resumed.Nickname != loginA.Nickname {
		t.Fatalf("JWT resumed identity = %+v, want UID=%d Nickname=%q", resumed, loginA.UID, loginA.Nickname)
	}

	connB, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial B: %v", err)
	}
	defer connB.Close()
	_ = wsSendAndRead(t, connB, CmdLoginReq, 1, LoginReq{Nickname: "棋友乙"})

	_ = wsSendAndRead(t, connA2, CmdMatchStartReq, 2, MatchStartReq{Mode: rpc.GameModeJieqi})
	_ = wsSendAndRead(t, connB, CmdMatchStartReq, 2, MatchStartReq{Mode: rpc.GameModeJieqi})

	foundA := wsReadEnv(t, connA2)
	snapA := wsReadEnv(t, connA2)
	foundB := wsReadEnv(t, connB)
	snapB := wsReadEnv(t, connB)

	if foundA.Cmd != CmdMatchFoundNotify || foundB.Cmd != CmdMatchFoundNotify {
		t.Fatalf("expected MatchFoundNotify on both clients, got A=%d B=%d", foundA.Cmd, foundB.Cmd)
	}
	if snapA.Cmd != CmdRoomSnapshotNotify || snapB.Cmd != CmdRoomSnapshotNotify {
		t.Fatalf("expected RoomSnapshotNotify on both clients, got A=%d B=%d", snapA.Cmd, snapB.Cmd)
	}

	var mfA, mfB MatchFoundNotify
	_ = json.Unmarshal(foundA.Payload, &mfA)
	_ = json.Unmarshal(foundB.Payload, &mfB)
	if mfA.RoomID == "" || mfA.RoomID != mfB.RoomID {
		t.Fatalf("mismatched RoomID: A=%q B=%q", mfA.RoomID, mfB.RoomID)
	}
	if mfA.YourSide == mfB.YourSide {
		t.Fatalf("expected opposite sides, both got %d", mfA.YourSide)
	}
}

func TestGatewayBotFallbackAndAutomatedMove(t *testing.T) {
	pool := match.NewPool(
		match.WithScanInterval(20*time.Millisecond),
		match.WithBotFallbackAfter(60*time.Millisecond),
	)
	_, _, wsURL, cleanup := dialTestGateway(t,
		WithMatchPool(pool),
		WithBotThinkDelay(10*time.Millisecond, 20*time.Millisecond),
	)
	defer cleanup()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial human: %v", err)
	}
	defer conn.Close()

	_ = wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "单人棋手"})
	_ = wsSendAndRead(t, conn, CmdMatchStartReq, 2, MatchStartReq{Mode: rpc.GameModeJieqi})

	foundEnv := wsReadEnv(t, conn)
	if foundEnv.Cmd != CmdMatchFoundNotify {
		t.Fatalf("expected CmdMatchFoundNotify, got %d", foundEnv.Cmd)
	}
	var mf MatchFoundNotify
	_ = json.Unmarshal(foundEnv.Payload, &mf)
	if !mf.Opponent.IsBot || mf.YourSide != rpc.SideRed {
		t.Fatalf("expected bot opponent & Red side, got %+v", mf)
	}

	snapEnv := wsReadEnv(t, conn)
	if snapEnv.Cmd != CmdRoomSnapshotNotify {
		t.Fatalf("expected CmdRoomSnapshotNotify, got %d", snapEnv.Cmd)
	}

	// 真人执红先走，Bot 随后应基于脱敏快照自动落子。
	humanMove := wsSendAndRead(t, conn, CmdMoveReq, 3, MoveReq{
		RoomID: mf.RoomID,
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 5, Col: 0},
	})
	if humanMove.Cmd != CmdMoveBroadcast || humanMove.Code != ErrOK {
		t.Fatalf("human move broadcast failed: %+v", humanMove)
	}

	botMoveEnv := wsReadEnv(t, conn)
	if botMoveEnv.Cmd != CmdMoveBroadcast || botMoveEnv.Code != ErrOK {
		t.Fatalf("expected bot MoveBroadcast, got %+v", botMoveEnv)
	}
	var botBC MoveBroadcast
	_ = json.Unmarshal(botMoveEnv.Payload, &botBC)
	if botBC.ActorUID != mf.Opponent.UID {
		t.Errorf("bot MoveBroadcast ActorUID = %d, want %d", botBC.ActorUID, mf.Opponent.UID)
	}
}

func TestGatewayChatWorldRoomIsolationLeaderboardAndIdempotentSettlement(t *testing.T) {
	_, backend, wsURL, cleanup := dialTestGateway(t)
	defer cleanup()

	dialAndLogin := func(nick string) (*websocket.Conn, LoginResp) {
		c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatalf("dial %s: %v", nick, err)
		}
		env := wsSendAndRead(t, c, CmdLoginReq, 1, LoginReq{Nickname: nick})
		if env.Code != ErrOK {
			t.Fatalf("login %s failed: %+v", nick, env)
		}
		var resp LoginResp
		_ = json.Unmarshal(env.Payload, &resp)
		return c, resp
	}

	redConn, redLogin := dialAndLogin("红方大侠")
	defer redConn.Close()
	blackConn, blackLogin := dialAndLogin("黑方高手")
	defer blackConn.Close()
	outsiderConn, _ := dialAndLogin("旁观路人")
	defer outsiderConn.Close()

	// 1. 创建并加入房间 CHAT-1。
	createEnv := wsSendAndRead(t, redConn, CmdRoomCreateReq, 2, RoomCreateReq{RoomID: "CHAT-1"})
	var createdSnap rpc.RoomSnapshot
	_ = json.Unmarshal(createEnv.Payload, &createdSnap)

	_ = wsSendAndRead(t, blackConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: "CHAT-1"})
	_ = wsReadEnv(t, redConn)

	// 2. 世界频道聊天：全员收到且敏感词已脱敏。
	worldFrame, _ := MarshalEnvelope(CmdChatSendReq, 3, ErrOK, "", ChatSendReq{
		Channel: lobby.ChatChannelWorld,
		Content: "大家文明对弈，禁止外挂",
	})
	_ = redConn.WriteMessage(websocket.TextMessage, worldFrame)

	for _, c := range []*websocket.Conn{redConn, blackConn, outsiderConn} {
		ev := wsReadEnv(t, c)
		if ev.Cmd != CmdChatBroadcast {
			t.Fatalf("expected world ChatBroadcast, got cmd=%d", ev.Cmd)
		}
		var msg lobby.ChatMessage
		_ = json.Unmarshal(ev.Payload, &msg)
		if msg.Content != "大家文明对弈，禁止**" {
			t.Errorf("world chat content = %q, want %q", msg.Content, "大家文明对弈，禁止**")
		}
	}

	// 3. 旁观者向房间 CHAT-1 发消息必须被拒绝。
	outsiderRoomChat := wsSendAndRead(t, outsiderConn, CmdChatSendReq, 4, ChatSendReq{
		Channel: lobby.ChatChannelRoom,
		RoomID:  "CHAT-1",
		Content: "我不在房间里",
	})
	if outsiderRoomChat.Code != ErrUnauthorized {
		t.Errorf("outsider room chat code = %d, want %d", outsiderRoomChat.Code, ErrUnauthorized)
	}

	// 4. 房间频道聊天：仅红黑双方收到，旁观者收不到。
	roomFrame, _ := MarshalEnvelope(CmdChatSendReq, 5, ErrOK, "", ChatSendReq{
		Channel: lobby.ChatChannelRoom,
		RoomID:  "CHAT-1",
		Content: "请指教",
	})
	_ = redConn.WriteMessage(websocket.TextMessage, roomFrame)
	rcRed := wsReadEnv(t, redConn)
	rcBlack := wsReadEnv(t, blackConn)
	if rcRed.Cmd != CmdChatBroadcast || rcBlack.Cmd != CmdChatBroadcast {
		t.Fatalf("expected room ChatBroadcast on red & black")
	}

	// 5. 黑方认输触发结算，再向 backend.eventsCh 注入同 match_id 重复 game_over 验证幂等性。
	overBlackEnv := wsSendAndRead(t, blackConn, CmdResignReq, 6, ResignReq{RoomID: "CHAT-1"})
	overRedEnv := wsReadEnv(t, redConn)
	if overBlackEnv.Cmd != CmdGameOverNotify || overRedEnv.Cmd != CmdGameOverNotify {
		t.Fatalf("expected GameOverNotify on both players")
	}
	var over GameOverNotify
	_ = json.Unmarshal(overRedEnv.Payload, &over)
	if over.RedELODelta != 16 || over.BlackELODelta != -16 {
		t.Errorf("GameOverNotify ELO deltas = (%d, %d), want (16, -16)", over.RedELODelta, over.BlackELODelta)
	}

	// 注入相同 match_id 的重复异步事件，绝不能再次加减 ELO。
	backend.eventsCh <- rpc.RoomEvent{
		Event:    "game_over",
		RoomID:   "CHAT-1",
		MatchID:  createdSnap.MatchID,
		RedUID:   redLogin.UID,
		BlackUID: blackLogin.UID,
		Winner:   rpc.SideRed,
		Reason:   rpc.GameOverResign,
	}
	time.Sleep(40 * time.Millisecond)

	// 6. 排行榜校验：红方 1216 第 1 名，黑方 1184（未重复扣分）。
	lbEnv := wsSendAndRead(t, redConn, CmdLeaderboardReq, 7, LeaderboardReq{TopN: 10})
	if lbEnv.Cmd != CmdLeaderboardResp || lbEnv.Code != ErrOK {
		t.Fatalf("leaderboard query failed: %+v", lbEnv)
	}
	var lbResp LeaderboardResp
	_ = json.Unmarshal(lbEnv.Payload, &lbResp)
	if lbResp.SelfRank != 1 {
		t.Errorf("red SelfRank = %d, want 1", lbResp.SelfRank)
	}
	if len(lbResp.Entries) < 2 {
		t.Fatalf("expected >= 2 leaderboard entries, got %d", len(lbResp.Entries))
	}
	if lbResp.Entries[0].UID != redLogin.UID || lbResp.Entries[0].ELO != 1216 || lbResp.Entries[0].Wins != 1 {
		t.Errorf("rank 1 entry = %+v, want red UID=%d ELO=1216 Wins=1", lbResp.Entries[0], redLogin.UID)
	}
	var foundBlack bool
	for _, e := range lbResp.Entries {
		if e.UID == blackLogin.UID {
			foundBlack = true
			if e.ELO != 1184 || e.Losses != 1 {
				t.Errorf("black entry = %+v, want ELO=1184 Losses=1 (no double settle)", e)
			}
		}
	}
	if !foundBlack {
		t.Errorf("black player UID=%d missing from leaderboard", blackLogin.UID)
	}
}

func TestGatewaySwitchAccountAndDuplicateLoginMatchQueueSafety(t *testing.T) {
	pool := match.NewPool(
		match.WithScanInterval(50*time.Millisecond),
		match.WithBotFallbackAfter(0),
	)
	gw, _, wsURL, cleanup := dialTestGateway(t, WithMatchPool(pool))
	defer cleanup()

	// (a) 同连接切换账号：清理旧 UID 在 Hub 的注册与匹配池中的幽灵票据。
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial switch conn: %v", err)
	}
	defer conn.Close()

	envA := wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "切换前甲"})
	var loginA LoginResp
	_ = json.Unmarshal(envA.Payload, &loginA)

	_ = wsSendAndRead(t, conn, CmdMatchStartReq, 2, MatchStartReq{Mode: rpc.GameModeJieqi})
	if pool.QueueSize() != 1 {
		t.Fatalf("QueueSize before switch = %d, want 1", pool.QueueSize())
	}

	envB := wsSendAndRead(t, conn, CmdLoginReq, 3, LoginReq{Nickname: "切换后乙"})
	if envB.Code != ErrOK {
		t.Fatalf("switch account login failed: %+v", envB)
	}
	var loginB LoginResp
	_ = json.Unmarshal(envB.Payload, &loginB)
	if loginB.UID == loginA.UID {
		t.Fatalf("expected different UID after switch, both=%d", loginB.UID)
	}
	if gw.hub.OnlineCount() != 1 {
		t.Errorf("hub.OnlineCount() after switch = %d, want 1", gw.hub.OnlineCount())
	}
	if _, ok := gw.hub.Get(loginA.UID); ok {
		t.Errorf("old UID %d still present in Hub after switch", loginA.UID)
	}
	if pool.QueueSize() != 0 {
		t.Errorf("QueueSize after switch = %d, want 0 (stale ghost ticket)", pool.QueueSize())
	}

	// (b) 顶号登录：旧连接断开时不得误取消新连接在匹配池中的排队。
	conn2, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial duplicate conn2: %v", err)
	}
	defer conn2.Close()

	envB2 := wsSendAndRead(t, conn2, CmdLoginReq, 1, LoginReq{Token: loginB.Token})
	if envB2.Code != ErrOK {
		t.Fatalf("duplicate login on conn2 failed: %+v", envB2)
	}
	kick := wsReadEnv(t, conn)
	if kick.Cmd != CmdKickOutNotify {
		t.Fatalf("expected KickOutNotify on old conn, got cmd=%d", kick.Cmd)
	}

	// 新连接加入匹配队列后，显式关闭旧连接。
	_ = wsSendAndRead(t, conn2, CmdMatchStartReq, 2, MatchStartReq{Mode: rpc.GameModeJieqi})
	_ = conn.Close()
	time.Sleep(50 * time.Millisecond)

	if !pool.IsQueued(loginB.UID) {
		t.Errorf("new session UID %d was mistakenly removed from match pool when kicked old conn closed", loginB.UID)
	}
}

type mockAIBackend struct {
	mu          sync.Mutex
	calls       []rpc.AIDifficulty
	forcedMoves []rpc.Move
}

func (m *mockAIBackend) Target() string { return "mock://ai" }
func (m *mockAIBackend) Close() error   { return nil }

func (m *mockAIBackend) ComputeAIMove(_ context.Context, req rpc.AIMoveRequest) (*rpc.AIMoveResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, req.Difficulty)
	mv := rpc.Move{
		From: rpc.Position{Row: 3, Col: 0},
		To:   rpc.Position{Row: 4, Col: 0},
	}
	if len(m.forcedMoves) > 0 {
		mv = m.forcedMoves[0]
		m.forcedMoves = m.forcedMoves[1:]
	}
	return &rpc.AIMoveResult{
		BestMove:        mv,
		WinrateEstimate: 0.52,
		SearchDepth:     4,
		NodesSearched:   1234,
		ElapsedMs:       12,
	}, nil
}

func TestGatewayShopBuyIdempotencyEquipAndSnapshotSync(t *testing.T) {
	_, backend, wsURL, cleanup := dialTestGateway(t)
	defer cleanup()

	dial := func(nick string) (*websocket.Conn, LoginResp) {
		c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatalf("dial %s: %v", nick, err)
		}
		env := wsSendAndRead(t, c, CmdLoginReq, 1, LoginReq{Nickname: nick})
		if env.Code != ErrOK {
			t.Fatalf("login %s failed: %+v", nick, env)
		}
		var resp LoginResp
		_ = json.Unmarshal(env.Payload, &resp)
		return c, resp
	}

	redConn, redLogin := dial("商城红方")
	defer redConn.Close()
	blackConn, blackLogin := dial("商城黑方")
	defer blackConn.Close()

	if redLogin.Points != shop.DefaultInitialPoints {
		t.Fatalf("red initial points = %d, want %d", redLogin.Points, shop.DefaultInitialPoints)
	}
	if redLogin.Skins.BoardSkinID != shop.DefaultBoardSkinID || redLogin.Skins.PieceSkinID != shop.DefaultPieceSkinID {
		t.Fatalf("red starter skins = %+v, want board=%d piece=%d", redLogin.Skins, shop.DefaultBoardSkinID, shop.DefaultPieceSkinID)
	}

	// 1. 拉取商城列表
	listEnv := wsSendAndRead(t, redConn, CmdShopListReq, 2, ShopListReq{})
	if listEnv.Cmd != CmdShopListResp || listEnv.Code != ErrOK {
		t.Fatalf("shop list failed: %+v", listEnv)
	}
	var listResp ShopListResp
	_ = json.Unmarshal(listEnv.Payload, &listResp)
	if listResp.CurrentPoints != 1000 || len(listResp.Items) != 6 {
		t.Fatalf("shop list = (points=%d, items=%d), want (1000, 6)", listResp.CurrentPoints, len(listResp.Items))
	}

	// 2. 幂等兑换皮肤 2（500 积分），重复提交同一 client_order_no 不二次扣款
	buy1 := wsSendAndRead(t, redConn, CmdShopBuyReq, 3, ShopBuyReq{SkinID: 2, ClientOrderNo: "ws-idem-001"})
	if buy1.Cmd != CmdShopBuyResp || buy1.Code != ErrOK {
		t.Fatalf("buy skin 2 failed: %+v", buy1)
	}
	var buyResp1 ShopBuyResp
	_ = json.Unmarshal(buy1.Payload, &buyResp1)
	if buyResp1.RemainingPoints != 500 || buyResp1.IdempotentHit {
		t.Fatalf("first buy resp = %+v, want remaining=500 idempotent=false", buyResp1)
	}

	buyRetry := wsSendAndRead(t, redConn, CmdShopBuyReq, 4, ShopBuyReq{SkinID: 2, ClientOrderNo: "ws-idem-001"})
	if buyRetry.Code != ErrOK {
		t.Fatalf("idempotent retry failed: %+v", buyRetry)
	}
	var buyResp2 ShopBuyResp
	_ = json.Unmarshal(buyRetry.Payload, &buyResp2)
	if buyResp2.RemainingPoints != 500 || !buyResp2.IdempotentHit {
		t.Fatalf("retry buy resp = %+v, want remaining=500 idempotent=true", buyResp2)
	}

	// 3. 余额 500 不足兑换 800 积分的皮肤 102，必须返回 ErrInsufficientPoints
	buyInsuff := wsSendAndRead(t, redConn, CmdShopBuyReq, 5, ShopBuyReq{SkinID: 102, ClientOrderNo: "ws-ord-102"})
	if buyInsuff.Code != ErrInsufficientPoints {
		t.Fatalf("insufficient points code = %d, want %d", buyInsuff.Code, ErrInsufficientPoints)
	}

	// 4. 装备未拥有的皮肤 102 必须被拒绝
	equipUnowned := wsSendAndRead(t, redConn, CmdSkinEquipReq, 6, SkinEquipReq{SkinID: 102})
	if equipUnowned.Code != ErrInvalidParam {
		t.Fatalf("equip unowned code = %d, want %d", equipUnowned.Code, ErrInvalidParam)
	}

	// 5. 开房对局并在局内换肤 -> 双方实时收到带最新皮肤的房间快照
	createEnv := wsSendAndRead(t, redConn, CmdRoomCreateReq, 7, RoomCreateReq{RoomID: "SHOP-ROOM"})
	var createdSnap rpc.RoomSnapshot
	_ = json.Unmarshal(createEnv.Payload, &createdSnap)

	_ = wsSendAndRead(t, blackConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: "SHOP-ROOM"})
	_ = wsReadEnv(t, redConn) // join snapshot on red

	equipRespEnv := wsSendAndRead(t, redConn, CmdSkinEquipReq, 8, SkinEquipReq{SkinID: 2})
	if equipRespEnv.Cmd != CmdSkinEquipResp || equipRespEnv.Code != ErrOK {
		t.Fatalf("equip owned skin 2 failed: %+v", equipRespEnv)
	}
	var equipResp SkinEquipResp
	_ = json.Unmarshal(equipRespEnv.Payload, &equipResp)
	if equipResp.Skins.BoardSkinID != 2 || equipResp.Skins.PieceSkinID != shop.DefaultPieceSkinID {
		t.Fatalf("equipResp skins = %+v, want board=2 piece=%d", equipResp.Skins, shop.DefaultPieceSkinID)
	}

	// 双方均应立刻收到同步的带皮肤快照
	syncRed := wsReadEnv(t, redConn)
	syncBlack := wsReadEnv(t, blackConn)
	if syncRed.Cmd != CmdRoomSnapshotNotify || syncBlack.Cmd != CmdRoomSnapshotNotify {
		t.Fatalf("expected snapshot sync after equip, got red=%d black=%d", syncRed.Cmd, syncBlack.Cmd)
	}
	var syncedSnap rpc.RoomSnapshot
	_ = json.Unmarshal(syncBlack.Payload, &syncedSnap)
	if syncedSnap.RedPlayer.Skins == nil || syncedSnap.RedPlayer.Skins.BoardSkinID != 2 {
		t.Fatalf("opponent snapshot missing updated red board skin: %+v", syncedSnap.RedPlayer.Skins)
	}

	// 6. 黑方认输 -> 校验赛后积分奖励（红胜 +100 -> 600，黑负 +20 -> 1020）与重复事件幂等
	overBlackEnv := wsSendAndRead(t, blackConn, CmdResignReq, 3, ResignReq{RoomID: "SHOP-ROOM"})
	overRedEnv := wsReadEnv(t, redConn)
	if overBlackEnv.Cmd != CmdGameOverNotify || overRedEnv.Cmd != CmdGameOverNotify {
		t.Fatalf("expected GameOverNotify on both players")
	}
	var over GameOverNotify
	_ = json.Unmarshal(overRedEnv.Payload, &over)
	if over.RedPointsReward != shop.RewardWinPoints || over.BlackPointsReward != shop.RewardLossPoints {
		t.Fatalf("points reward = (%d, %d), want (%d, %d)",
			over.RedPointsReward, over.BlackPointsReward, shop.RewardWinPoints, shop.RewardLossPoints)
	}
	if over.RedPoints != 600 || over.BlackPoints != 1020 {
		t.Fatalf("total points = (%d, %d), want (600, 1020)", over.RedPoints, over.BlackPoints)
	}

	// 注入相同 match_id 的重复异步事件，绝不能再次发放积分
	backend.eventsCh <- rpc.RoomEvent{
		Event:    "game_over",
		RoomID:   "SHOP-ROOM",
		MatchID:  createdSnap.MatchID,
		RedUID:   redLogin.UID,
		BlackUID: blackLogin.UID,
		Winner:   rpc.SideRed,
		Reason:   rpc.GameOverResign,
	}
	time.Sleep(40 * time.Millisecond)

	postList := wsSendAndRead(t, redConn, CmdShopListReq, 9, ShopListReq{})
	var postResp ShopListResp
	_ = json.Unmarshal(postList.Payload, &postResp)
	if postResp.CurrentPoints != 600 {
		t.Fatalf("red points after duplicate game_over = %d, want 600", postResp.CurrentPoints)
	}
}

func TestGatewayPvEWithMockAIBackend(t *testing.T) {
	aiMock := &mockAIBackend{}
	_, _, wsURL, cleanup := dialTestGateway(t,
		WithAIBackend(aiMock),
		WithBotThinkDelay(10*time.Millisecond, 15*time.Millisecond),
	)
	defer cleanup()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial pve: %v", err)
	}
	defer conn.Close()

	_ = wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "人机棋手"})

	for idx, diff := range []rpc.AIDifficulty{rpc.AIDifficultyEasy, rpc.AIDifficultyMedium, rpc.AIDifficultyMaster} {
		seq := uint64(10 + idx*10)
		startResp := wsSendAndRead(t, conn, CmdMatchStartReq, seq, MatchStartReq{
			Mode:         rpc.GameModeJieqi,
			MatchType:    MatchTypePvEAI,
			AIDifficulty: diff,
		})
		if startResp.Cmd != CmdMatchStartResp || startResp.Code != ErrOK {
			t.Fatalf("PvE match start (diff=%d) failed: %+v", diff, startResp)
		}
		foundEnv := wsReadEnv(t, conn)
		if foundEnv.Cmd != CmdMatchFoundNotify {
			t.Fatalf("expected MatchFoundNotify, got cmd=%d", foundEnv.Cmd)
		}
		var mf MatchFoundNotify
		_ = json.Unmarshal(foundEnv.Payload, &mf)
		if !mf.Opponent.IsBot || mf.YourSide != rpc.SideRed {
			t.Fatalf("unexpected PvE MatchFoundNotify: %+v", mf)
		}
		snapEnv := wsReadEnv(t, conn)
		if snapEnv.Cmd != CmdRoomSnapshotNotify {
			t.Fatalf("expected RoomSnapshotNotify, got cmd=%d", snapEnv.Cmd)
		}
		var initSnap rpc.RoomSnapshot
		_ = json.Unmarshal(snapEnv.Payload, &initSnap)
		if initSnap.RedPlayer.StepLeftMs != 0 || initSnap.RedPlayer.TotalLeftMs != 0 ||
			initSnap.BlackPlayer.StepLeftMs != 0 || initSnap.BlackPlayer.TotalLeftMs != 0 {
			t.Fatalf("expected PvE unlimited time clocks (0/0), got red=(%d/%d) black=(%d/%d)",
				initSnap.RedPlayer.StepLeftMs, initSnap.RedPlayer.TotalLeftMs,
				initSnap.BlackPlayer.StepLeftMs, initSnap.BlackPlayer.TotalLeftMs)
		}

		// 真人走一步，AI 后端应收到对应难度的 ComputeAIMove 调用并自动应答
		humanMove := wsSendAndRead(t, conn, CmdMoveReq, seq+1, MoveReq{
			RoomID: mf.RoomID,
			From:   rpc.Position{Row: 6, Col: 0},
			To:     rpc.Position{Row: 5, Col: 0},
		})
		if humanMove.Cmd != CmdMoveBroadcast || humanMove.Code != ErrOK {
			t.Fatalf("human move failed: %+v", humanMove)
		}

		aiMove := wsReadEnv(t, conn)
		if aiMove.Cmd != CmdMoveBroadcast || aiMove.Code != ErrOK {
			t.Fatalf("AI move broadcast failed: %+v", aiMove)
		}

		overEnv := wsSendAndRead(t, conn, CmdResignReq, seq+2, ResignReq{RoomID: mf.RoomID})
		if overEnv.Cmd != CmdGameOverNotify || overEnv.Code != ErrOK {
			t.Fatalf("PvE resign failed: %+v", overEnv)
		}
	}

	aiMock.mu.Lock()
	gotCalls := append([]rpc.AIDifficulty(nil), aiMock.calls...)
	aiMock.mu.Unlock()
	if len(gotCalls) != 3 ||
		gotCalls[0] != rpc.AIDifficultyEasy ||
		gotCalls[1] != rpc.AIDifficultyMedium ||
		gotCalls[2] != rpc.AIDifficultyMaster {
		t.Fatalf("AI difficulty calls = %v, want [1 2 3]", gotCalls)
	}
}

func TestGatewayPvEWithRealCppBridgeAI(t *testing.T) {
	binPath := rpc.DefaultBridgeBinary()
	if _, err := os.Stat(binPath); err != nil {
		t.Skipf("battle_bridge binary not present at %s; build server-cpp to run live C++ AI PvE test", binPath)
	}

	bridge, err := rpc.NewSubprocessBattleClient(binPath)
	if err != nil {
		t.Fatalf("start battle_bridge: %v", err)
	}
	defer bridge.Close()

	hub := NewHub()
	router := NewRouter()
	gw := NewServer(hub, router, bridge,
		WithBotThinkDelay(10*time.Millisecond, 20*time.Millisecond),
		WithAITimeBudgetMs(150),
	)
	defer gw.Shutdown()

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", gw.ServeWS)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial pve cpp: %v", err)
	}
	defer conn.Close()

	_ = wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "实战AI测试"})

	for idx, diff := range []rpc.AIDifficulty{rpc.AIDifficultyEasy, rpc.AIDifficultyMedium, rpc.AIDifficultyMaster} {
		seq := uint64(10 + idx*10)
		_ = wsSendAndRead(t, conn, CmdMatchStartReq, seq, MatchStartReq{
			Mode:         rpc.GameModeJieqi,
			MatchType:    MatchTypePvEAI,
			AIDifficulty: diff,
		})
		foundEnv := wsReadEnv(t, conn)
		var mf MatchFoundNotify
		_ = json.Unmarshal(foundEnv.Payload, &mf)
		initSnapEnv := wsReadEnv(t, conn) // initial snapshot
		var initSnap rpc.RoomSnapshot
		_ = json.Unmarshal(initSnapEnv.Payload, &initSnap)
		if initSnap.RedPlayer.StepLeftMs != 0 || initSnap.RedPlayer.TotalLeftMs != 0 ||
			initSnap.BlackPlayer.StepLeftMs != 0 || initSnap.BlackPlayer.TotalLeftMs != 0 {
			t.Fatalf("real C++ bridge PvE room clocks should be 0/0 (unlimited), got red=(%d/%d) black=(%d/%d)",
				initSnap.RedPlayer.StepLeftMs, initSnap.RedPlayer.TotalLeftMs,
				initSnap.BlackPlayer.StepLeftMs, initSnap.BlackPlayer.TotalLeftMs)
		}

		humanMove := wsSendAndRead(t, conn, CmdMoveReq, seq+1, MoveReq{
			RoomID: mf.RoomID,
			From:   rpc.Position{Row: 6, Col: 0},
			To:     rpc.Position{Row: 5, Col: 0},
		})
		if humanMove.Code != ErrOK {
			t.Fatalf("human move (diff=%d) failed: %+v", diff, humanMove)
		}

		aiMove := wsReadEnv(t, conn)
		if aiMove.Cmd != CmdMoveBroadcast || aiMove.Code != ErrOK {
			t.Fatalf("real C++ AI move (diff=%d) failed: %+v", diff, aiMove)
		}
		var bc MoveBroadcast
		_ = json.Unmarshal(aiMove.Payload, &bc)
		if bc.ActorUID != mf.Opponent.UID || bc.Snapshot == nil || bc.Snapshot.MoveCount != 2 {
			t.Fatalf("unexpected real C++ AI broadcast (diff=%d): %+v", diff, bc)
		}

		overEnv := wsSendAndRead(t, conn, CmdResignReq, seq+2, ResignReq{RoomID: mf.RoomID})
		if overEnv.Cmd != CmdGameOverNotify {
			t.Fatalf("expected GameOverNotify after PvE resign, got %+v", overEnv)
		}
	}
}

func TestGatewayReplayRecordingAndHTTPAPI(t *testing.T) {
	replayDir := t.TempDir()
	rec, err := replay.NewRecorder(replayDir)
	if err != nil {
		t.Fatalf("NewRecorder: %v", err)
	}
	aiMock := &mockAIBackend{}
	backend := newMockBattleBackend()
	defer backend.Close()

	hub := NewHub()
	router := NewRouter()
	gw := NewServer(hub, router, backend,
		WithAIBackend(aiMock),
		WithReplayRecorder(rec),
		WithBotThinkDelay(10*time.Millisecond, 15*time.Millisecond),
	)
	defer gw.Shutdown()

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", gw.ServeWS)
	mux.HandleFunc("/api/replays", gw.ServeReplays)
	mux.HandleFunc("/api/replays/", gw.ServeReplays)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer conn.Close()

	_ = wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "复盘棋手"})
	_ = wsSendAndRead(t, conn, CmdMatchStartReq, 2, MatchStartReq{
		Mode:         rpc.GameModeJieqi,
		MatchType:    MatchTypePvEAI,
		AIDifficulty: rpc.AIDifficultyMedium,
	})
	foundEnv := wsReadEnv(t, conn)
	var mf MatchFoundNotify
	_ = json.Unmarshal(foundEnv.Payload, &mf)
	_ = wsReadEnv(t, conn) // initial snapshot

	// Human plays a3a4, AI responds automatically, then human resigns.
	_ = wsSendAndRead(t, conn, CmdMoveReq, 3, MoveReq{
		RoomID: mf.RoomID,
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 5, Col: 0},
	})
	_ = wsReadEnv(t, conn) // AI move broadcast
	_ = wsSendAndRead(t, conn, CmdResignReq, 4, ResignReq{RoomID: mf.RoomID})

	// 1. GET /api/replays lists the recorded match.
	listResp, err := http.Get(ts.URL + "/api/replays?limit=10")
	if err != nil {
		t.Fatalf("GET /api/replays: %v", err)
	}
	defer listResp.Body.Close()
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/replays status = %d, want 200", listResp.StatusCode)
	}
	var listBody struct {
		Replays []replay.GameSummary `json:"replays"`
	}
	if err := json.NewDecoder(listResp.Body).Decode(&listBody); err != nil {
		t.Fatalf("decode replays list: %v", err)
	}
	if len(listBody.Replays) != 1 || listBody.Replays[0].MatchID != mf.MatchID || listBody.Replays[0].MoveCount != 2 {
		t.Fatalf("unexpected replay summaries: %+v", listBody.Replays)
	}

	// 2. GET /api/replays/{match_id}?download=1 returns full JSON with attachment header.
	detailResp, err := http.Get(ts.URL + "/api/replays/" + mf.MatchID + "?download=1")
	if err != nil {
		t.Fatalf("GET /api/replays/%s: %v", mf.MatchID, err)
	}
	defer detailResp.Body.Close()
	if detailResp.StatusCode != http.StatusOK {
		t.Fatalf("detail status = %d, want 200", detailResp.StatusCode)
	}
	cd := detailResp.Header.Get("Content-Disposition")
	if !strings.Contains(cd, "attachment") || !strings.Contains(cd, mf.MatchID) {
		t.Fatalf("unexpected Content-Disposition: %q", cd)
	}
	var record replay.GameRecord
	if err := json.NewDecoder(detailResp.Body).Decode(&record); err != nil {
		t.Fatalf("decode replay detail: %v", err)
	}
	if !record.IsPvE || !record.UnlimitedTime || len(record.Moves) != 2 || record.Moves[0].UCI != "a3a4" {
		t.Fatalf("unexpected replay record: %+v", record)
	}
	if record.Winner != "black" || record.EndReason != "resign" {
		t.Fatalf("unexpected replay outcome: winner=%q reason=%q", record.Winner, record.EndReason)
	}

	// 3. Invalid match_id returns 400; missing match_id returns 404.
	badResp, err := http.Get(ts.URL + "/api/replays/bad..id")
	if err != nil {
		t.Fatalf("GET bad id: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad match_id status = %d, want 400", badResp.StatusCode)
	}
	missResp, err := http.Get(ts.URL + "/api/replays/M-DOES-NOT-EXIST")
	if err != nil {
		t.Fatalf("GET missing id: %v", err)
	}
	_ = missResp.Body.Close()
	if missResp.StatusCode != http.StatusNotFound {
		t.Errorf("missing match_id status = %d, want 404", missResp.StatusCode)
	}
}

func TestGatewayMetricsEndpoint(t *testing.T) {
	backend := newMockBattleBackend()
	defer backend.Close()

	reg := prometheus.NewRegistry()
	m := metrics.New(reg)
	shopSvc := shop.NewService()

	hub := NewHub()
	router := NewRouter()
	gw := NewServer(hub, router, backend,
		WithMetrics(m),
		WithShopService(shopSvc),
	)
	defer gw.Shutdown()

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", gw.ServeWS)
	mux.Handle("/metrics", gw.MetricsHandler())
	ts := httptest.NewServer(mux)
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
	conn1, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws1: %v", err)
	}
	defer conn1.Close()

	conn2, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws2: %v", err)
	}
	defer conn2.Close()

	login1 := wsSendAndRead(t, conn1, CmdLoginReq, 1, LoginReq{UID: 8101, Nickname: "指标红方"})
	if login1.Code != ErrOK {
		t.Fatalf("login1 failed: %+v", login1)
	}
	login2 := wsSendAndRead(t, conn2, CmdLoginReq, 1, LoginReq{UID: 8102, Nickname: "指标黑方"})
	if login2.Code != ErrOK {
		t.Fatalf("login2 failed: %+v", login2)
	}

	// Create and join a room, then play one valid move.
	createResp := wsSendAndRead(t, conn1, CmdRoomCreateReq, 2, RoomCreateReq{
		RoomID: "ROOM-METRIC-1",
		Mode:   rpc.GameModeJieqi,
	})
	if createResp.Code != ErrOK {
		t.Fatalf("create room failed: %+v", createResp)
	}
	joinResp := wsSendAndRead(t, conn2, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: "ROOM-METRIC-1"})
	if joinResp.Code != ErrOK {
		t.Fatalf("join room failed: %+v", joinResp)
	}
	_ = wsReadEnv(t, conn1) // join broadcast

	mvResp := wsSendAndRead(t, conn1, CmdMoveReq, 3, MoveReq{
		RoomID: "ROOM-METRIC-1",
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 5, Col: 0},
	})
	if mvResp.Code != ErrOK {
		t.Fatalf("move failed: %+v", mvResp)
	}
	_ = wsReadEnv(t, conn2) // move broadcast

	// Trigger shop purchases: ok (skin 2, 500 pts), idempotent retry, and error (skin 102, 800 pts with 500 left).
	buyOK := wsSendAndRead(t, conn1, CmdShopBuyReq, 4, ShopBuyReq{
		SkinID:        2,
		ClientOrderNo: "ord-metric-ok",
	})
	if buyOK.Code != ErrOK {
		t.Fatalf("shop buy ok failed: %+v", buyOK)
	}
	buyIdem := wsSendAndRead(t, conn1, CmdShopBuyReq, 5, ShopBuyReq{
		SkinID:        2,
		ClientOrderNo: "ord-metric-ok",
	})
	if buyIdem.Code != ErrOK {
		t.Fatalf("shop buy idempotent failed: %+v", buyIdem)
	}
	buyErr := wsSendAndRead(t, conn1, CmdShopBuyReq, 6, ShopBuyReq{
		SkinID:        102,
		ClientOrderNo: "ord-metric-insufficient",
	})
	if buyErr.Code != ErrInsufficientPoints {
		t.Fatalf("shop buy insufficient code = %d, want %d", buyErr.Code, ErrInsufficientPoints)
	}

	resp, err := http.Get(ts.URL + "/metrics")
	if err != nil {
		t.Fatalf("GET /metrics: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /metrics status = %d, want 200", resp.StatusCode)
	}
	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read /metrics body: %v", err)
	}
	body := string(bodyBytes)

	expectedSnippets := []string{
		"xiangqi_ws_online_connections 2",
		"xiangqi_active_rooms 1",
		`xiangqi_moves_total{mode="jieqi",result="ok"} 1`,
		"xiangqi_move_latency_seconds_count 1",
		`xiangqi_shop_purchases_total{status="ok"} 1`,
		`xiangqi_shop_purchases_total{status="idempotent"} 1`,
		`xiangqi_shop_purchases_total{status="error"} 1`,
	}
	for _, want := range expectedSnippets {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics missing expected line %q\nbody:\n%s", want, body)
		}
	}
}
