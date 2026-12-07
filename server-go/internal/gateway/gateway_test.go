package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	history     map[string][]*rpc.RoomSnapshot
	presenceLog []string
	eventsCh    chan rpc.RoomEvent
}

func newMockBattleBackend() *mockBattleBackend {
	return &mockBattleBackend{
		rooms:    make(map[string]*rpc.RoomSnapshot),
		history:  make(map[string][]*rpc.RoomSnapshot),
		eventsCh: make(chan rpc.RoomEvent, 16),
	}
}

func (m *mockBattleBackend) Target() string                    { return "mock://battle" }
func (m *mockBattleBackend) HealthCheck(context.Context) error { return nil }
func (m *mockBattleBackend) Events() <-chan rpc.RoomEvent      { return m.eventsCh }
func (m *mockBattleBackend) Close() error                      { close(m.eventsCh); return nil }
func (m *mockBattleBackend) RemoveRoom(_ context.Context, roomID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rooms, roomID)
	delete(m.history, roomID)
	return nil
}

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
		RedCaptured:         []rpc.PieceType{},
		RedCapturedHidden:   []bool{},
		BlackCaptured:       []rpc.PieceType{},
		BlackCapturedHidden: []bool{},
	}
	m.rooms[p.RoomID] = snap
	m.history[p.RoomID] = nil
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
	m.history[roomID] = append(m.history[roomID], cloneSnapshot(snap))
	actor := snap.CurrentTurn
	snap.SeqVersion++
	snap.MoveCount++
	if snap.CurrentTurn == rpc.SideRed {
		snap.CurrentTurn = rpc.SideBlack
	} else {
		snap.CurrentTurn = rpc.SideRed
	}
	var (
		captured          bool
		capturedPiece     rpc.PieceType
		capturedWasHidden bool
	)
	dstIdx := -1
	for i := range snap.Pieces {
		if snap.Pieces[i].Row == move.To.Row && snap.Pieces[i].Col == move.To.Col {
			dstIdx = i
			break
		}
	}
	if dstIdx >= 0 {
		dst := snap.Pieces[dstIdx]
		captured = true
		capturedWasHidden = dst.IsHidden
		capturedPiece = dst.Type
		if dst.IsHidden {
			capturedPiece = rpc.PieceHorse
		}
		if actor == rpc.SideRed {
			snap.RedCaptured = append(snap.RedCaptured, capturedPiece)
			snap.RedCapturedHidden = append(snap.RedCapturedHidden, capturedWasHidden)
		} else {
			snap.BlackCaptured = append(snap.BlackCaptured, capturedPiece)
			snap.BlackCapturedHidden = append(snap.BlackCapturedHidden, capturedWasHidden)
		}
		snap.Pieces = append(snap.Pieces[:dstIdx], snap.Pieces[dstIdx+1:]...)
	}
	for i := range snap.Pieces {
		if snap.Pieces[i].Row == move.From.Row && snap.Pieces[i].Col == move.From.Col {
			snap.Pieces[i].Row = move.To.Row
			snap.Pieces[i].Col = move.To.Col
			snap.Pieces[i].IsHidden = false
			snap.Pieces[i].Type = rpc.PieceChariot
			break
		}
	}
	return &rpc.MoveOutcome{
		Revealed:          true,
		RevealedPiece:     rpc.PieceChariot,
		Captured:          captured,
		CapturedPiece:     capturedPiece,
		CapturedWasHidden: capturedWasHidden,
		Snapshot:          cloneSnapshot(snap),
	}, nil
}

func (m *mockBattleBackend) UndoMove(_ context.Context, roomID string, _ int64, steps int32) (*rpc.RoomSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.rooms[roomID]; !ok {
		return nil, errors.New("room not found")
	}
	hist := m.history[roomID]
	if len(hist) == 0 || steps < 1 {
		return nil, errors.New("no moves to undo")
	}
	n := int(steps)
	if n > len(hist) {
		n = len(hist)
	}
	restored := cloneSnapshot(hist[len(hist)-n])
	m.history[roomID] = hist[:len(hist)-n]
	m.rooms[roomID] = restored
	return cloneSnapshot(restored), nil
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
	cp.RedCapturedHidden = append([]bool(nil), s.RedCapturedHidden...)
	cp.BlackCaptured = append([]rpc.PieceType(nil), s.BlackCaptured...)
	cp.BlackCapturedHidden = append([]bool(nil), s.BlackCapturedHidden...)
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
	presEnv := wsReadEnv(t, blackConn)
	if presEnv.Cmd != CmdPeerPresenceNotify {
		t.Fatalf("expected blackConn to receive PeerPresenceNotify on red reconnect, got cmd=%d", presEnv.Cmd)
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
	winrate     float32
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
	wr := m.winrate
	if wr <= 0 {
		wr = 0.52
	}
	return &rpc.AIMoveResult{
		BestMove:        mv,
		WinrateEstimate: wr,
		SearchDepth:     4,
		NodesSearched:   1234,
		ElapsedMs:       12,
	}, nil
}

func TestGatewayShopBuyIdempotencyEquipAndSnapshotSync(t *testing.T) {
	srv, backend, wsURL, cleanup := dialTestGateway(t)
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
	// 为红方补充 15,000 积分用于测试 12,000 积分皮肤兑换与余额不足场景。
	if _, err := srv.shop.EnsureMinPoints(context.Background(), redLogin.UID, 15000); err != nil {
		t.Fatalf("EnsureMinPoints(red) error = %v", err)
	}

	// 1. 拉取商城列表
	listEnv := wsSendAndRead(t, redConn, CmdShopListReq, 2, ShopListReq{})
	if listEnv.Cmd != CmdShopListResp || listEnv.Code != ErrOK {
		t.Fatalf("shop list failed: %+v", listEnv)
	}
	var listResp ShopListResp
	_ = json.Unmarshal(listEnv.Payload, &listResp)
	if listResp.CurrentPoints != 15000 || len(listResp.Items) != 15 {
		t.Fatalf("shop list = (points=%d, items=%d), want (15000, 15)", listResp.CurrentPoints, len(listResp.Items))
	}

	// 2. 幂等兑换皮肤 4（12,000 积分），重复提交同一 client_order_no 不二次扣款
	buy1 := wsSendAndRead(t, redConn, CmdShopBuyReq, 3, ShopBuyReq{SkinID: 4, ClientOrderNo: "ws-idem-001"})
	if buy1.Cmd != CmdShopBuyResp || buy1.Code != ErrOK {
		t.Fatalf("buy skin 4 failed: %+v", buy1)
	}
	var buyResp1 ShopBuyResp
	_ = json.Unmarshal(buy1.Payload, &buyResp1)
	if buyResp1.RemainingPoints != 3000 || buyResp1.IdempotentHit {
		t.Fatalf("first buy resp = %+v, want remaining=3000 idempotent=false", buyResp1)
	}

	buyRetry := wsSendAndRead(t, redConn, CmdShopBuyReq, 4, ShopBuyReq{SkinID: 4, ClientOrderNo: "ws-idem-001"})
	if buyRetry.Code != ErrOK {
		t.Fatalf("idempotent retry failed: %+v", buyRetry)
	}
	var buyResp2 ShopBuyResp
	_ = json.Unmarshal(buyRetry.Payload, &buyResp2)
	if buyResp2.RemainingPoints != 3000 || !buyResp2.IdempotentHit {
		t.Fatalf("retry buy resp = %+v, want remaining=3000 idempotent=true", buyResp2)
	}

	// 3. 余额 3000 不足兑换 12,000 积分的皮肤 105，必须返回 ErrInsufficientPoints
	buyInsuff := wsSendAndRead(t, redConn, CmdShopBuyReq, 5, ShopBuyReq{SkinID: 105, ClientOrderNo: "ws-ord-105"})
	if buyInsuff.Code != ErrInsufficientPoints {
		t.Fatalf("insufficient points code = %d, want %d", buyInsuff.Code, ErrInsufficientPoints)
	}

	// 4. 装备未拥有的皮肤 105 必须被拒绝
	equipUnowned := wsSendAndRead(t, redConn, CmdSkinEquipReq, 6, SkinEquipReq{SkinID: 105})
	if equipUnowned.Code != ErrInvalidParam {
		t.Fatalf("equip unowned code = %d, want %d", equipUnowned.Code, ErrInvalidParam)
	}

	// 5. 开房对局并在局内换肤 -> 双方实时收到带最新皮肤的房间快照
	createEnv := wsSendAndRead(t, redConn, CmdRoomCreateReq, 7, RoomCreateReq{RoomID: "SHOP-ROOM"})
	var createdSnap rpc.RoomSnapshot
	_ = json.Unmarshal(createEnv.Payload, &createdSnap)

	_ = wsSendAndRead(t, blackConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: "SHOP-ROOM"})
	_ = wsReadEnv(t, redConn) // join snapshot on red

	equipRespEnv := wsSendAndRead(t, redConn, CmdSkinEquipReq, 8, SkinEquipReq{SkinID: 4})
	if equipRespEnv.Cmd != CmdSkinEquipResp || equipRespEnv.Code != ErrOK {
		t.Fatalf("equip owned skin 4 failed: %+v", equipRespEnv)
	}
	var equipResp SkinEquipResp
	_ = json.Unmarshal(equipRespEnv.Payload, &equipResp)
	if equipResp.Skins.BoardSkinID != 4 || equipResp.Skins.PieceSkinID != shop.DefaultPieceSkinID {
		t.Fatalf("equipResp skins = %+v, want board=4 piece=%d", equipResp.Skins, shop.DefaultPieceSkinID)
	}

	// 双方均应立刻收到同步的带皮肤快照
	syncRed := wsReadEnv(t, redConn)
	syncBlack := wsReadEnv(t, blackConn)
	if syncRed.Cmd != CmdRoomSnapshotNotify || syncBlack.Cmd != CmdRoomSnapshotNotify {
		t.Fatalf("expected snapshot sync after equip, got red=%d black=%d", syncRed.Cmd, syncBlack.Cmd)
	}
	var syncedSnap rpc.RoomSnapshot
	_ = json.Unmarshal(syncBlack.Payload, &syncedSnap)
	if syncedSnap.RedPlayer.Skins == nil || syncedSnap.RedPlayer.Skins.BoardSkinID != 4 {
		t.Fatalf("opponent snapshot missing updated red board skin: %+v", syncedSnap.RedPlayer.Skins)
	}

	// 6. PVP 黑方认输 -> PVP 不发放人机积分（奖励为 0，余额保持 3000 / 1000）
	overBlackEnv := wsSendAndRead(t, blackConn, CmdResignReq, 3, ResignReq{RoomID: "SHOP-ROOM"})
	overRedEnv := wsReadEnv(t, redConn)
	if overBlackEnv.Cmd != CmdGameOverNotify || overRedEnv.Cmd != CmdGameOverNotify {
		t.Fatalf("expected GameOverNotify on both players")
	}
	var over GameOverNotify
	_ = json.Unmarshal(overRedEnv.Payload, &over)
	if over.RedPointsReward != 0 || over.BlackPointsReward != 0 {
		t.Fatalf("PVP points reward = (%d, %d), want (0, 0)", over.RedPointsReward, over.BlackPointsReward)
	}

	// 注入相同 match_id 的重复异步事件，余额仍保持不变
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
	if postResp.CurrentPoints != 3000 {
		t.Fatalf("red points after PVP game_over = %d, want 3000", postResp.CurrentPoints)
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

	// Trigger shop purchases: ok (skin 4, 12,000 pts), idempotent retry, and error (skin 105, 12,000 pts with 3,000 left).
	if _, err := shopSvc.EnsureMinPoints(context.Background(), 8101, 15000); err != nil {
		t.Fatalf("EnsureMinPoints(8101) error = %v", err)
	}
	buyOK := wsSendAndRead(t, conn1, CmdShopBuyReq, 4, ShopBuyReq{
		SkinID:        4,
		ClientOrderNo: "ord-metric-ok",
	})
	if buyOK.Code != ErrOK {
		t.Fatalf("shop buy ok failed: %+v", buyOK)
	}
	buyIdem := wsSendAndRead(t, conn1, CmdShopBuyReq, 5, ShopBuyReq{
		SkinID:        4,
		ClientOrderNo: "ord-metric-ok",
	})
	if buyIdem.Code != ErrOK {
		t.Fatalf("shop buy idempotent failed: %+v", buyIdem)
	}
	buyErr := wsSendAndRead(t, conn1, CmdShopBuyReq, 6, ShopBuyReq{
		SkinID:        105,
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

type blockingAIBackend struct {
	startedCh chan struct{}
	releaseCh chan struct{}
	calls     atomic.Int32
}

func (b *blockingAIBackend) Target() string { return "mock://blocking-ai" }
func (b *blockingAIBackend) Close() error   { return nil }

func (b *blockingAIBackend) ComputeAIMove(ctx context.Context, _ rpc.AIMoveRequest) (*rpc.AIMoveResult, error) {
	callNum := b.calls.Add(1)
	if callNum == 1 {
		select {
		case b.startedCh <- struct{}{}:
		default:
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-b.releaseCh:
		}
	}
	return &rpc.AIMoveResult{
		BestMove: rpc.Move{
			From: rpc.Position{Row: 3, Col: 0},
			To:   rpc.Position{Row: 4, Col: 0},
		},
		WinrateEstimate: 0.5,
		SearchDepth:     2,
		NodesSearched:   64,
		ElapsedMs:       5,
	}, nil
}

func TestGatewayPvEUndoAndNicknameAndCapturedHidden(t *testing.T) {
	rec, err := replay.NewRecorder(t.TempDir())
	if err != nil {
		t.Fatalf("NewRecorder: %v", err)
	}
	aiMock := &mockAIBackend{}
	_, _, wsURL, cleanup := dialTestGateway(t,
		WithAIBackend(aiMock),
		WithReplayRecorder(rec),
		WithBotThinkDelay(10*time.Millisecond, 15*time.Millisecond),
	)
	defer cleanup()

	// 1. PvP 房间禁止悔棋
	pvpRed, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial pvp red: %v", err)
	}
	defer pvpRed.Close()
	pvpBlack, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial pvp black: %v", err)
	}
	defer pvpBlack.Close()

	_ = wsSendAndRead(t, pvpRed, CmdLoginReq, 1, LoginReq{Nickname: "PVP红"})
	_ = wsSendAndRead(t, pvpBlack, CmdLoginReq, 1, LoginReq{Nickname: "PVP黑"})
	_ = wsSendAndRead(t, pvpRed, CmdRoomCreateReq, 2, RoomCreateReq{RoomID: "PVP-UNDO-1"})
	_ = wsSendAndRead(t, pvpBlack, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: "PVP-UNDO-1"})
	_ = wsReadEnv(t, pvpRed)

	pvpUndo := wsSendAndRead(t, pvpRed, CmdUndoReq, 3, UndoReq{RoomID: "PVP-UNDO-1"})
	if pvpUndo.Code != ErrInvalidParam {
		t.Fatalf("expected ErrInvalidParam for PvP undo, got %+v", pvpUndo)
	}

	// 2. PvE 入门房间校验精简 AI 昵称（入门）、吃暗子透传 captured_was_hidden / red_captured_hidden 及 2 步悔棋 + 复盘弹出
	pveConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial pve: %v", err)
	}
	defer pveConn.Close()

	_ = wsSendAndRead(t, pveConn, CmdLoginReq, 1, LoginReq{Nickname: "悔棋棋手"})
	_ = wsSendAndRead(t, pveConn, CmdMatchStartReq, 2, MatchStartReq{
		Mode:         rpc.GameModeJieqi,
		MatchType:    MatchTypePvEAI,
		AIDifficulty: rpc.AIDifficultyEasy,
	})
	foundEnv := wsReadEnv(t, pveConn)
	var mf MatchFoundNotify
	_ = json.Unmarshal(foundEnv.Payload, &mf)
	if mf.Opponent.Nickname != "入门" {
		t.Fatalf("PvE easy AI nickname = %q, want %q", mf.Opponent.Nickname, "入门")
	}
	_ = wsReadEnv(t, pveConn) // initial snapshot

	// 红暗子 (6,0) 吃掉黑暗子 (3,0)（mock 后端放行），校验 captured_was_hidden 与 red_captured_hidden 透传
	capMoveEnv := wsSendAndRead(t, pveConn, CmdMoveReq, 3, MoveReq{
		RoomID: mf.RoomID,
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 3, Col: 0},
	})
	if capMoveEnv.Code != ErrOK {
		t.Fatalf("capture move failed: %+v", capMoveEnv)
	}
	var capBC MoveBroadcast
	_ = json.Unmarshal(capMoveEnv.Payload, &capBC)
	if !capBC.Captured || capBC.CapturedPiece != rpc.PieceHorse || !capBC.CapturedWasHidden {
		t.Fatalf("expected captured hidden horse broadcast, got %+v", capBC)
	}
	if capBC.Snapshot == nil || len(capBC.Snapshot.RedCaptured) != 1 || len(capBC.Snapshot.RedCapturedHidden) != 1 ||
		capBC.Snapshot.RedCaptured[0] != rpc.PieceHorse || !capBC.Snapshot.RedCapturedHidden[0] {
		t.Fatalf("expected snapshot red_captured=[horse] hidden=[true], got %+v", capBC.Snapshot)
	}

	// 等待 AI 走完第 2 步
	aiMoveEnv := wsReadEnv(t, pveConn)
	if aiMoveEnv.Cmd != CmdMoveBroadcast || aiMoveEnv.Code != ErrOK {
		t.Fatalf("expected AI MoveBroadcast, got %+v", aiMoveEnv)
	}
	if gotRec, ok := rec.Get(mf.MatchID); !ok || len(gotRec.Moves) != 2 {
		t.Fatalf("replay moves before undo = %+v, want 2", gotRec)
	}

	// 轮到玩家时悔棋：撤销 AI 与玩家共 2 步，吃子栏清空、步数归 0、复盘同步清空
	undoEnv := wsSendAndRead(t, pveConn, CmdUndoReq, 4, UndoReq{RoomID: mf.RoomID})
	if undoEnv.Cmd != CmdRoomSnapshotNotify || undoEnv.Code != ErrOK {
		t.Fatalf("PvE undo failed: %+v", undoEnv)
	}
	var undoneSnap rpc.RoomSnapshot
	_ = json.Unmarshal(undoEnv.Payload, &undoneSnap)
	if undoneSnap.MoveCount != 0 || undoneSnap.CurrentTurn != rpc.SideRed ||
		len(undoneSnap.RedCaptured) != 0 || len(undoneSnap.RedCapturedHidden) != 0 {
		t.Fatalf("unexpected snapshot after 2-step undo: %+v", undoneSnap)
	}
	if gotRec, ok := rec.Get(mf.MatchID); !ok || len(gotRec.Moves) != 0 {
		t.Fatalf("replay moves after undo = %+v, want 0", gotRec)
	}
}

func TestGatewayPvEUndoWhileBotThinkingPreventsStaleMove(t *testing.T) {
	blockAI := &blockingAIBackend{
		startedCh: make(chan struct{}, 1),
		releaseCh: make(chan struct{}),
	}
	defer close(blockAI.releaseCh)

	_, backend, wsURL, cleanup := dialTestGateway(t,
		WithAIBackend(blockAI),
		WithBotThinkDelay(5*time.Millisecond, 10*time.Millisecond),
	)
	defer cleanup()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial pve: %v", err)
	}
	defer conn.Close()

	_ = wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "并发悔棋棋手"})
	_ = wsSendAndRead(t, conn, CmdMatchStartReq, 2, MatchStartReq{
		Mode:         rpc.GameModeJieqi,
		MatchType:    MatchTypePvEAI,
		AIDifficulty: rpc.AIDifficultyEasy,
	})
	foundEnv := wsReadEnv(t, conn)
	var mf MatchFoundNotify
	_ = json.Unmarshal(foundEnv.Payload, &mf)
	if mf.Opponent.Nickname != "入门" {
		t.Fatalf("PvE easy AI nickname = %q, want %q", mf.Opponent.Nickname, "入门")
	}
	_ = wsReadEnv(t, conn) // initial snapshot

	// 玩家落子，等待 AI 进入思考中
	mvEnv := wsSendAndRead(t, conn, CmdMoveReq, 3, MoveReq{
		RoomID: mf.RoomID,
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 5, Col: 0},
	})
	if mvEnv.Code != ErrOK {
		t.Fatalf("human move failed: %+v", mvEnv)
	}

	select {
	case <-blockAI.startedCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("blocking AI did not start thinking")
	}

	// AI 正在思考时玩家立刻悔棋：取消旧 AI 思考、仅撤 1 步把回合还给玩家
	undoEnv := wsSendAndRead(t, conn, CmdUndoReq, 4, UndoReq{RoomID: mf.RoomID})
	if undoEnv.Cmd != CmdRoomSnapshotNotify || undoEnv.Code != ErrOK {
		t.Fatalf("undo while AI thinking failed: %+v", undoEnv)
	}
	var undoneSnap rpc.RoomSnapshot
	_ = json.Unmarshal(undoEnv.Payload, &undoneSnap)
	if undoneSnap.MoveCount != 0 || undoneSnap.CurrentTurn != rpc.SideRed {
		t.Fatalf("after mid-think undo: move_count=%d turn=%d, want 0/Red", undoneSnap.MoveCount, undoneSnap.CurrentTurn)
	}

	// 等待片刻确认 AI 不会在悔棋后落盘旧走法
	time.Sleep(60 * time.Millisecond)
	curSnap, snapErr := backend.GetSnapshot(context.Background(), mf.RoomID, 0)
	if snapErr != nil {
		t.Fatalf("GetSnapshot failed: %v", snapErr)
	}
	if curSnap.MoveCount != 0 || curSnap.CurrentTurn != rpc.SideRed {
		t.Fatalf("stale AI move leaked after undo! move_count=%d turn=%d", curSnap.MoveCount, curSnap.CurrentTurn)
	}

	// 玩家重新落子后，Bot 必须恢复正常思考并落子
	mv2 := wsSendAndRead(t, conn, CmdMoveReq, 5, MoveReq{
		RoomID: mf.RoomID,
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 5, Col: 0},
	})
	if mv2.Code != ErrOK {
		t.Fatalf("second human move failed: %+v", mv2)
	}
	aiMove := wsReadEnv(t, conn)
	if aiMove.Cmd != CmdMoveBroadcast || aiMove.Code != ErrOK {
		t.Fatalf("expected clean AI MoveBroadcast after re-move, got %+v", aiMove)
	}
}

func TestGatewayAsymmetricCapturedHiddenFogOfWar(t *testing.T) {
	_, _, wsURL, cleanup := dialTestGateway(t)
	defer cleanup()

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

	_ = wsSendAndRead(t, redConn, CmdLoginReq, 1, LoginReq{UID: 9101, Nickname: "AsymRed"})
	_ = wsSendAndRead(t, blackConn, CmdLoginReq, 1, LoginReq{UID: 9102, Nickname: "AsymBlack"})

	_ = wsSendAndRead(t, redConn, CmdRoomCreateReq, 2, RoomCreateReq{RoomID: "ASYM-1"})
	_ = wsSendAndRead(t, blackConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: "ASYM-1"})
	_ = wsReadEnv(t, redConn) // join snapshot on red

	// 红方 (6,0) 吃掉黑方暗子 (3,0)（mock 真实兵种为马）
	redMoveEnv := wsSendAndRead(t, redConn, CmdMoveReq, 3, MoveReq{
		RoomID: "ASYM-1",
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 3, Col: 0},
	})
	blackMoveEnv := wsReadEnv(t, blackConn)
	if redMoveEnv.Code != ErrOK || blackMoveEnv.Code != ErrOK {
		t.Fatalf("capture move broadcast failed: red=%+v black=%+v", redMoveEnv, blackMoveEnv)
	}

	var redBC, blackBC MoveBroadcast
	_ = json.Unmarshal(redMoveEnv.Payload, &redBC)
	_ = json.Unmarshal(blackMoveEnv.Payload, &blackBC)

	// 吃子方（红方）必须看到对方被吃暗子的真实子力（马）
	if !redBC.Captured || !redBC.CapturedWasHidden || redBC.CapturedPiece != rpc.PieceHorse {
		t.Fatalf("red (capturer) broadcast = %+v, want CapturedPiece=Horse", redBC)
	}
	if redBC.Snapshot == nil || len(redBC.Snapshot.RedCaptured) != 1 || redBC.Snapshot.RedCaptured[0] != rpc.PieceHorse ||
		len(redBC.Snapshot.RedCapturedHidden) != 1 || !redBC.Snapshot.RedCapturedHidden[0] {
		t.Fatalf("red (capturer) snapshot red_captured = %+v/%+v, want [Horse]/[true]",
			redBC.Snapshot.RedCaptured, redBC.Snapshot.RedCapturedHidden)
	}

	// 被吃方（黑方）收到的广播与快照必须全部脱敏为 PieceHidden，绝不泄露己方被吃暗子身份！
	if !blackBC.Captured || !blackBC.CapturedWasHidden || blackBC.CapturedPiece != rpc.PieceHidden {
		t.Fatalf("SECURITY VIOLATION: black (victim) MoveBroadcast leaked captured piece = %+v, want PieceHidden", blackBC)
	}
	if blackBC.Snapshot == nil || len(blackBC.Snapshot.RedCaptured) != 1 || blackBC.Snapshot.RedCaptured[0] != rpc.PieceHidden ||
		len(blackBC.Snapshot.RedCapturedHidden) != 1 || !blackBC.Snapshot.RedCapturedHidden[0] {
		t.Fatalf("SECURITY VIOLATION: black (victim) snapshot leaked red_captured = %+v/%+v, want [Hidden]/[true]",
			blackBC.Snapshot.RedCaptured, blackBC.Snapshot.RedCapturedHidden)
	}

	// 主动拉取快照同样必须保持非对称隔离
	redSnapEnv := wsSendAndRead(t, redConn, CmdRoomSnapshotReq, 4, RoomSnapshotReq{RoomID: "ASYM-1"})
	blackSnapEnv := wsSendAndRead(t, blackConn, CmdRoomSnapshotReq, 4, RoomSnapshotReq{RoomID: "ASYM-1"})
	var redSnap, blackSnap rpc.RoomSnapshot
	_ = json.Unmarshal(redSnapEnv.Payload, &redSnap)
	_ = json.Unmarshal(blackSnapEnv.Payload, &blackSnap)
	if len(redSnap.RedCaptured) != 1 || redSnap.RedCaptured[0] != rpc.PieceHorse {
		t.Fatalf("red snapshot request red_captured = %+v, want [Horse]", redSnap.RedCaptured)
	}
	if len(blackSnap.RedCaptured) != 1 || blackSnap.RedCaptured[0] != rpc.PieceHidden {
		t.Fatalf("black snapshot request red_captured = %+v, want [Hidden]", blackSnap.RedCaptured)
	}

	// 反向验证（新房间）：黑方吃掉红方暗子 -> 黑方可见真实子力，红方（被吃方）广播与快照均为 PieceHidden
	_ = wsSendAndRead(t, blackConn, CmdResignReq, 5, ResignReq{RoomID: "ASYM-1"})
	_ = wsReadEnv(t, redConn) // GameOverNotify

	_ = wsSendAndRead(t, redConn, CmdRoomCreateReq, 6, RoomCreateReq{RoomID: "ASYM-2"})
	_ = wsSendAndRead(t, blackConn, CmdRoomJoinReq, 6, RoomJoinReq{RoomID: "ASYM-2"})
	_ = wsReadEnv(t, redConn)

	// 红方先走非吃子步，保留红暗子 (6,0)
	_ = wsSendAndRead(t, redConn, CmdMoveReq, 7, MoveReq{
		RoomID: "ASYM-2",
		From:   rpc.Position{Row: 9, Col: 4},
		To:     rpc.Position{Row: 8, Col: 4},
	})
	_ = wsReadEnv(t, blackConn)

	// 黑方吃掉红暗子 (6,0)
	blackCapEnv := wsSendAndRead(t, blackConn, CmdMoveReq, 8, MoveReq{
		RoomID: "ASYM-2",
		From:   rpc.Position{Row: 3, Col: 0},
		To:     rpc.Position{Row: 6, Col: 0},
	})
	redVictimEnv := wsReadEnv(t, redConn)
	var blackCapBC, redVictimBC MoveBroadcast
	_ = json.Unmarshal(blackCapEnv.Payload, &blackCapBC)
	_ = json.Unmarshal(redVictimEnv.Payload, &redVictimBC)

	if !blackCapBC.Captured || !blackCapBC.CapturedWasHidden || blackCapBC.CapturedPiece != rpc.PieceHorse {
		t.Fatalf("black (capturer) broadcast = %+v, want CapturedPiece=Horse", blackCapBC)
	}
	if blackCapBC.Snapshot == nil || len(blackCapBC.Snapshot.BlackCaptured) != 1 || blackCapBC.Snapshot.BlackCaptured[0] != rpc.PieceHorse {
		t.Fatalf("black (capturer) snapshot black_captured = %+v, want [Horse]", blackCapBC.Snapshot.BlackCaptured)
	}
	if !redVictimBC.Captured || !redVictimBC.CapturedWasHidden || redVictimBC.CapturedPiece != rpc.PieceHidden {
		t.Fatalf("SECURITY VIOLATION: red (victim) MoveBroadcast leaked captured piece = %+v, want PieceHidden", redVictimBC)
	}
	if redVictimBC.Snapshot == nil || len(redVictimBC.Snapshot.BlackCaptured) != 1 || redVictimBC.Snapshot.BlackCaptured[0] != rpc.PieceHidden {
		t.Fatalf("SECURITY VIOLATION: red (victim) snapshot leaked black_captured = %+v, want [Hidden]", redVictimBC.Snapshot.BlackCaptured)
	}
}

func TestGatewayDevAccountAutoTopUpAndPersistenceRestart(t *testing.T) {
	dataDir := t.TempDir()
	usersPath := filepath.Join(dataDir, "users.json")
	shopPath := filepath.Join(dataDir, "shop.json")

	startInstance := func() (*Server, string, func()) {
		userStore := lobby.NewUserStore(lobby.WithStateFile(usersPath))
		if err := userStore.LoadErr(); err != nil {
			t.Fatalf("userStore.LoadErr: %v", err)
		}
		shopRepo, err := shop.NewFileBackedRepository(shopPath)
		if err != nil {
			t.Fatalf("NewFileBackedRepository: %v", err)
		}
		shopSvc := shop.NewService(shop.WithRepository(shopRepo))
		gw, _, wsURL, cleanup := dialTestGateway(t,
			WithUserStore(userStore),
			WithShopService(shopSvc),
			WithDevAccounts("dev", "admin"),
		)
		return gw, wsURL, cleanup
	}

	// 1. 首次启动：dev 登录自动充至 999,999 积分，兑换并装备最贵棋盘(3)和棋子(103)皮肤。
	_, wsURL1, cleanup1 := startInstance()
	conn1, _, err := websocket.DefaultDialer.Dial(wsURL1, nil)
	if err != nil {
		t.Fatalf("dial instance 1: %v", err)
	}
	loginEnv1 := wsSendAndRead(t, conn1, CmdLoginReq, 1, LoginReq{Nickname: "DEV"})
	if loginEnv1.Code != ErrOK {
		t.Fatalf("dev login failed: %+v", loginEnv1)
	}
	var login1 LoginResp
	_ = json.Unmarshal(loginEnv1.Payload, &login1)
	if login1.Points != shop.DevAccountMinPoints {
		t.Fatalf("dev initial points = %d, want %d", login1.Points, shop.DevAccountMinPoints)
	}

	if buyBoard := wsSendAndRead(t, conn1, CmdShopBuyReq, 2, ShopBuyReq{
		SkinID: 3, ClientOrderNo: "dev-ord-board-3",
	}); buyBoard.Code != ErrOK {
		t.Fatalf("dev buy board 3 failed: %+v", buyBoard)
	}
	if buyPiece := wsSendAndRead(t, conn1, CmdShopBuyReq, 3, ShopBuyReq{
		SkinID: 104, ClientOrderNo: "dev-ord-piece-104",
	}); buyPiece.Code != ErrOK {
		t.Fatalf("dev buy piece 104 failed: %+v", buyPiece)
	}
	if eqBoard := wsSendAndRead(t, conn1, CmdSkinEquipReq, 4, SkinEquipReq{SkinID: 3}); eqBoard.Code != ErrOK {
		t.Fatalf("dev equip board 3 failed: %+v", eqBoard)
	}
	if eqPiece := wsSendAndRead(t, conn1, CmdSkinEquipReq, 5, SkinEquipReq{SkinID: 104}); eqPiece.Code != ErrOK {
		t.Fatalf("dev equip piece 104 failed: %+v", eqPiece)
	}
	_ = conn1.Close()
	cleanup1()

	// 2. 重启 Gateway 实例：校验账号 UID、已购皮肤、装备状态与排行榜自动恢复，dev 登录保持 >= 999,999 积分。
	_, wsURL2, cleanup2 := startInstance()
	defer cleanup2()
	conn2, _, err := websocket.DefaultDialer.Dial(wsURL2, nil)
	if err != nil {
		t.Fatalf("dial instance 2: %v", err)
	}
	defer conn2.Close()

	loginEnv2 := wsSendAndRead(t, conn2, CmdLoginReq, 1, LoginReq{Nickname: "DEV"})
	if loginEnv2.Code != ErrOK {
		t.Fatalf("dev relogin after restart failed: %+v", loginEnv2)
	}
	var login2 LoginResp
	_ = json.Unmarshal(loginEnv2.Payload, &login2)
	if login2.UID != login1.UID {
		t.Fatalf("dev UID after restart = %d, want %d", login2.UID, login1.UID)
	}
	if login2.Points != shop.DevAccountMinPoints {
		t.Fatalf("dev points after restart = %d, want %d", login2.Points, shop.DevAccountMinPoints)
	}
	if login2.Skins.BoardSkinID != 3 || login2.Skins.PieceSkinID != 104 {
		t.Fatalf("dev skins after restart = %+v, want board=3 piece=104", login2.Skins)
	}

	lbEnv := wsSendAndRead(t, conn2, CmdLeaderboardReq, 2, LeaderboardReq{TopN: 10})
	var lb LeaderboardResp
	_ = json.Unmarshal(lbEnv.Payload, &lb)
	if len(lb.Entries) == 0 || lb.Entries[0].UID != login1.UID {
		t.Fatalf("rebuilt leaderboard after restart = %+v, want DEV UID=%d", lb.Entries, login1.UID)
	}
}

func TestGatewayPvERestartDirectWithoutScoring(t *testing.T) {
	mockAI := &mockAIBackend{}
	srv, _, wsURL, cleanup := dialTestGateway(t,
		WithAIBackend(mockAI),
		WithBotThinkDelay(15*time.Millisecond, 25*time.Millisecond),
	)
	defer cleanup()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial pve restart: %v", err)
	}
	defer conn.Close()

	loginEnv := wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "人机重开玩家"})
	if loginEnv.Code != ErrOK {
		t.Fatalf("login failed: %+v", loginEnv)
	}
	var loginResp LoginResp
	_ = json.Unmarshal(loginEnv.Payload, &loginResp)
	initialELO := loginResp.ELO
	initialWins := loginResp.Wins
	initialLosses := loginResp.Losses

	// 1. 开启第一局人机对局
	start1 := wsSendAndRead(t, conn, CmdMatchStartReq, 2, MatchStartReq{
		Mode:         rpc.GameModeJieqi,
		MatchType:    MatchTypePvEAI,
		AIDifficulty: rpc.AIDifficultyEasy,
	})
	if start1.Code != ErrOK {
		t.Fatalf("first PvE start failed: %+v", start1)
	}
	mf1Env := wsReadEnv(t, conn)
	var mf1 MatchFoundNotify
	_ = json.Unmarshal(mf1Env.Payload, &mf1)
	_ = wsReadEnv(t, conn) // initial snapshot

	// 2. 不发 RESIGN_REQ，直接发第二次 MatchStartReq(MatchTypePvEAI) 触发直接重开
	start2 := wsSendAndRead(t, conn, CmdMatchStartReq, 3, MatchStartReq{
		Mode:         rpc.GameModeJieqi,
		MatchType:    MatchTypePvEAI,
		AIDifficulty: rpc.AIDifficultyMaster,
	})
	if start2.Cmd != CmdMatchStartResp || start2.Code != ErrOK {
		t.Fatalf("direct PvE restart failed: %+v", start2)
	}
	mf2Env := wsReadEnv(t, conn)
	if mf2Env.Cmd != CmdMatchFoundNotify {
		t.Fatalf("expected CmdMatchFoundNotify (no GameOverNotify), got cmd=%d", mf2Env.Cmd)
	}
	var mf2 MatchFoundNotify
	_ = json.Unmarshal(mf2Env.Payload, &mf2)
	if mf2.RoomID == mf1.RoomID {
		t.Fatalf("expected new PvE room ID, got same %q", mf2.RoomID)
	}
	snap2Env := wsReadEnv(t, conn)
	if snap2Env.Cmd != CmdRoomSnapshotNotify {
		t.Fatalf("expected CmdRoomSnapshotNotify, got cmd=%d", snap2Env.Cmd)
	}

	// 3. 校验旧房间已解绑且旧 Bot 已清理，且玩家 ELO/胜负未变化
	if srv.getRoomBinding(mf1.RoomID) != nil {
		t.Fatalf("old PvE room %s should have been unbound", mf1.RoomID)
	}
	srv.botMu.Lock()
	_, oldBotExists := srv.bots[mf1.RoomID]
	srv.botMu.Unlock()
	if oldBotExists {
		t.Fatalf("old PvE bot for room %s should have been stopped", mf1.RoomID)
	}

	u, ok := srv.users.GetByUID(loginResp.UID)
	if !ok {
		t.Fatalf("user %d not found", loginResp.UID)
	}
	if u.ELO != initialELO || u.Wins != initialWins || u.Losses != initialLosses {
		t.Fatalf("PvE direct restart should not alter score: got (elo=%d,w=%d,l=%d), want (%d,%d,%d)",
			u.ELO, u.Wins, u.Losses, initialELO, initialWins, initialLosses)
	}
}

func TestGatewayPvETieredRewardsAndHint(t *testing.T) {
	mockAI := &mockAIBackend{}
	_, _, wsURL, cleanup := dialTestGateway(t,
		WithAIBackend(mockAI),
		WithBotThinkDelay(15*time.Millisecond, 25*time.Millisecond),
	)
	defer cleanup()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial pve rewards/hint: %v", err)
	}
	defer conn.Close()

	loginEnv := wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "人机分级玩家"})
	if loginEnv.Code != ErrOK {
		t.Fatalf("login failed: %+v", loginEnv)
	}

	cases := []struct {
		diff        rpc.AIDifficulty
		wantLossPts int64
	}{
		{diff: rpc.AIDifficultyEasy, wantLossPts: shop.RewardEasyLossPoints},
		{diff: rpc.AIDifficultyMedium, wantLossPts: shop.RewardMediumLossPoints},
		{diff: rpc.AIDifficultyMaster, wantLossPts: shop.RewardMasterLossPoints},
	}

	var seq uint64 = 10
	for _, tc := range cases {
		seq++
		startEnv := wsSendAndRead(t, conn, CmdMatchStartReq, seq, MatchStartReq{
			Mode:         rpc.GameModeJieqi,
			MatchType:    MatchTypePvEAI,
			AIDifficulty: tc.diff,
		})
		if startEnv.Code != ErrOK {
			t.Fatalf("start PvE diff=%d failed: %+v", tc.diff, startEnv)
		}
		mfEnv := wsReadEnv(t, conn)
		var mf MatchFoundNotify
		_ = json.Unmarshal(mfEnv.Payload, &mf)
		_ = wsReadEnv(t, conn) // initial snapshot

		// Test CmdHintReq on player's turn (Red)
		seq++
		hintEnv := wsSendAndRead(t, conn, CmdHintReq, seq, HintReq{RoomID: mf.RoomID})
		if hintEnv.Cmd != CmdHintResp || hintEnv.Code != ErrOK {
			t.Fatalf("hint req (diff=%d) failed: %+v", tc.diff, hintEnv)
		}
		var hintResp HintResp
		_ = json.Unmarshal(hintEnv.Payload, &hintResp)
		if hintResp.RoomID != mf.RoomID || hintResp.MoveCount != 0 {
			t.Fatalf("hint resp = %+v, want room_id=%q move_count=0", hintResp, mf.RoomID)
		}

		// Resign as Red -> loss points should match difficulty tier
		seq++
		overEnv := wsSendAndRead(t, conn, CmdResignReq, seq, ResignReq{RoomID: mf.RoomID})
		if overEnv.Cmd != CmdGameOverNotify || overEnv.Code != ErrOK {
			t.Fatalf("resign (diff=%d) failed: %+v", tc.diff, overEnv)
		}
		var over GameOverNotify
		_ = json.Unmarshal(overEnv.Payload, &over)
		if over.RedPointsReward != tc.wantLossPts {
			t.Fatalf("diff=%d red loss reward = %d, want %d", tc.diff, over.RedPointsReward, tc.wantLossPts)
		}
	}
}

func TestGatewayDrawOfferAcceptAndDeclineAndPvEStats(t *testing.T) {
	mockAI := &mockAIBackend{winrate: 0.78}
	_, _, wsURL, cleanup := dialTestGateway(t,
		WithAIBackend(mockAI),
		WithBotThinkDelay(15*time.Millisecond, 25*time.Millisecond),
	)
	defer cleanup()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial draw offer test: %v", err)
	}
	defer conn.Close()

	loginEnv := wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "求和测试棋手"})
	if loginEnv.Code != ErrOK {
		t.Fatalf("login failed: %+v", loginEnv)
	}

	// 1. 开启进阶人机对局，AI 胜率 0.78 -> 应婉拒和棋
	start1 := wsSendAndRead(t, conn, CmdMatchStartReq, 2, MatchStartReq{
		Mode:         rpc.GameModeJieqi,
		MatchType:    MatchTypePvEAI,
		AIDifficulty: rpc.AIDifficultyMedium,
	})
	if start1.Code != ErrOK {
		t.Fatalf("start PvE 1 failed: %+v", start1)
	}
	mf1Env := wsReadEnv(t, conn)
	var mf1 MatchFoundNotify
	_ = json.Unmarshal(mf1Env.Payload, &mf1)
	_ = wsReadEnv(t, conn) // initial snapshot

	declineEnv := wsSendAndRead(t, conn, CmdDrawOfferReq, 3, DrawOfferReq{RoomID: mf1.RoomID})
	if declineEnv.Cmd != CmdDrawOfferResp || declineEnv.Code != ErrOK {
		t.Fatalf("decline draw resp failed: %+v", declineEnv)
	}
	var declineResp DrawOfferResp
	_ = json.Unmarshal(declineEnv.Payload, &declineResp)
	if declineResp.Accepted {
		t.Fatalf("expected AI to decline draw when winrate=0.78, got accepted=true")
	}

	// 立即连点应触发冷却拒绝
	coolEnv := wsSendAndRead(t, conn, CmdDrawOfferReq, 4, DrawOfferReq{RoomID: mf1.RoomID})
	if coolEnv.Code != ErrInvalidParam {
		t.Fatalf("expected cooldown error, got %+v", coolEnv)
	}

	// 2. 直接重开大师局，切换 AI 胜率至 0.45 -> AI 应同意和棋并发放大师和棋积分 (+40) 且记录大师和棋战绩
	mockAI.mu.Lock()
	mockAI.winrate = 0.45
	mockAI.mu.Unlock()

	start2 := wsSendAndRead(t, conn, CmdMatchStartReq, 5, MatchStartReq{
		Mode:         rpc.GameModeJieqi,
		MatchType:    MatchTypePvEAI,
		AIDifficulty: rpc.AIDifficultyMaster,
	})
	if start2.Code != ErrOK {
		t.Fatalf("start PvE 2 failed: %+v", start2)
	}
	mf2Env := wsReadEnv(t, conn)
	var mf2 MatchFoundNotify
	_ = json.Unmarshal(mf2Env.Payload, &mf2)
	_ = wsReadEnv(t, conn) // initial snapshot

	acceptEnv := wsSendAndRead(t, conn, CmdDrawOfferReq, 6, DrawOfferReq{RoomID: mf2.RoomID})
	if acceptEnv.Cmd != CmdDrawOfferResp || acceptEnv.Code != ErrOK {
		t.Fatalf("accept draw resp failed: %+v", acceptEnv)
	}
	var acceptResp DrawOfferResp
	_ = json.Unmarshal(acceptEnv.Payload, &acceptResp)
	if !acceptResp.Accepted {
		t.Fatalf("expected AI to accept draw when winrate=0.45, got accepted=false")
	}

	overEnv := wsReadEnv(t, conn)
	if overEnv.Cmd != CmdGameOverNotify {
		t.Fatalf("expected CmdGameOverNotify after accepted draw, got cmd=%d", overEnv.Cmd)
	}
	var over GameOverNotify
	_ = json.Unmarshal(overEnv.Payload, &over)
	if over.Winner != rpc.SideNone || over.Reason != rpc.GameOverDrawAgreed {
		t.Fatalf("draw game over = (winner=%d, reason=%d), want (0, %d)", over.Winner, over.Reason, rpc.GameOverDrawAgreed)
	}
	if over.RedPointsReward != shop.RewardMasterDrawPoints {
		t.Fatalf("master draw points reward = %d, want %d", over.RedPointsReward, shop.RewardMasterDrawPoints)
	}
	if over.RedPvEStats == nil || over.RedPvEStats.Master.Draws != 1 {
		t.Fatalf("expected master pve_stats draws=1, got %+v", over.RedPvEStats)
	}
}

func TestGatewayUpdateProfileAndAnalyze(t *testing.T) {
	mockAI := &mockAIBackend{winrate: 0.61}
	_, _, wsURL, cleanup := dialTestGateway(t, WithAIBackend(mockAI))
	defer cleanup()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial profile/analyze test: %v", err)
	}
	defer conn.Close()

	loginEnv := wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "初始昵称"})
	if loginEnv.Code != ErrOK {
		t.Fatalf("login failed: %+v", loginEnv)
	}
	var loginResp LoginResp
	_ = json.Unmarshal(loginEnv.Payload, &loginResp)
	if loginResp.RemainingRenames != lobby.WeeklyFreeRenames {
		t.Fatalf("initial remaining_renames = %d, want %d", loginResp.RemainingRenames, lobby.WeeklyFreeRenames)
	}

	// 1. 仅更新头像（预设 + 自定义 DataURL），均不消耗改名次数
	upd1Env := wsSendAndRead(t, conn, CmdUpdateProfileReq, 2, UpdateProfileReq{AvatarID: "gold_dragon"})
	if upd1Env.Cmd != CmdUpdateProfileResp || upd1Env.Code != ErrOK {
		t.Fatalf("avatar update failed: %+v", upd1Env)
	}
	var upd1 UpdateProfileResp
	_ = json.Unmarshal(upd1Env.Payload, &upd1)
	if upd1.AvatarID != "gold_dragon" || upd1.RemainingRenames != lobby.WeeklyFreeRenames {
		t.Fatalf("avatar update resp = %+v", upd1)
	}

	customDataURL := "data:image/webp;base64,UklGRh4AAABXRUJQVlA4TBEAAAAvAAAAAAfQ//73v/+BiOh/AAA="
	upd1bEnv := wsSendAndRead(t, conn, CmdUpdateProfileReq, 21, UpdateProfileReq{AvatarID: customDataURL})
	if upd1bEnv.Cmd != CmdUpdateProfileResp || upd1bEnv.Code != ErrOK {
		t.Fatalf("custom data url avatar update failed: %+v", upd1bEnv)
	}
	var upd1b UpdateProfileResp
	_ = json.Unmarshal(upd1bEnv.Payload, &upd1b)
	if upd1b.AvatarID != customDataURL || upd1b.RemainingRenames != lobby.WeeklyFreeRenames {
		t.Fatalf("custom avatar update resp = %+v", upd1b)
	}

	// 非法 SVG DataURL 必须被拒绝
	badSvgEnv := wsSendAndRead(t, conn, CmdUpdateProfileReq, 22, UpdateProfileReq{AvatarID: "data:image/svg+xml;base64,PHN2Zy8+"})
	if badSvgEnv.Cmd != CmdUpdateProfileResp || badSvgEnv.Code != ErrInvalidParam {
		t.Fatalf("svg avatar update = %+v, want ErrInvalidParam", badSvgEnv)
	}

	// 2. 修改昵称，消耗 1 次本周免费改名额度
	upd2Env := wsSendAndRead(t, conn, CmdUpdateProfileReq, 3, UpdateProfileReq{Nickname: "新棋手名"})
	if upd2Env.Cmd != CmdUpdateProfileResp || upd2Env.Code != ErrOK {
		t.Fatalf("nickname update failed: %+v", upd2Env)
	}
	var upd2 UpdateProfileResp
	_ = json.Unmarshal(upd2Env.Payload, &upd2)
	if upd2.Nickname != "新棋手名" || upd2.RemainingRenames != lobby.WeeklyFreeRenames-1 {
		t.Fatalf("nickname update resp = %+v", upd2)
	}

	// 3. 复盘只读局面 AI 分析
	analyzeEnv := wsSendAndRead(t, conn, CmdAnalyzeReq, 4, AnalyzeReq{
		RequestID:   "step-0",
		Mode:        rpc.GameModeJieqi,
		CurrentTurn: rpc.SideRed,
		Pieces: []rpc.VisiblePiece{
			{PieceID: 1, Side: rpc.SideRed, Type: rpc.PieceGeneral, IsHidden: false, Row: 9, Col: 4},
			{PieceID: 2, Side: rpc.SideBlack, Type: rpc.PieceGeneral, IsHidden: false, Row: 0, Col: 4},
			{PieceID: 3, Side: rpc.SideRed, Type: rpc.PieceHidden, IsHidden: true, Row: 6, Col: 0},
		},
	})
	if analyzeEnv.Cmd != CmdAnalyzeResp || analyzeEnv.Code != ErrOK {
		t.Fatalf("analyze req failed: %+v", analyzeEnv)
	}
	var analyzeResp AnalyzeResp
	_ = json.Unmarshal(analyzeEnv.Payload, &analyzeResp)
	if analyzeResp.RequestID != "step-0" || analyzeResp.WinrateEstimate < 0.60 || analyzeResp.WinrateEstimate > 0.62 {
		t.Fatalf("analyze resp = %+v, want request_id=step-0 winrate~0.61", analyzeResp)
	}
}

func TestGatewayRecoverPvEAfterRestart(t *testing.T) {
	mockAI := &mockAIBackend{winrate: 0.45}
	srv, _, wsURL, cleanup := dialTestGateway(t,
		WithAIBackend(mockAI),
		WithBotThinkDelay(15*time.Millisecond, 25*time.Millisecond),
	)
	defer cleanup()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial recover pve: %v", err)
	}
	defer conn.Close()

	_ = wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "重启恢复棋手"})

	startEnv := wsSendAndRead(t, conn, CmdMatchStartReq, 2, MatchStartReq{
		Mode:         rpc.GameModeJieqi,
		MatchType:    MatchTypePvEAI,
		AIDifficulty: rpc.AIDifficultyMaster,
	})
	if startEnv.Code != ErrOK {
		t.Fatalf("start PvE failed: %+v", startEnv)
	}
	mfEnv := wsReadEnv(t, conn)
	var mf MatchFoundNotify
	_ = json.Unmarshal(mfEnv.Payload, &mf)
	_ = wsReadEnv(t, conn) // initial snapshot

	// 模拟 gateway 重启：停止旧 Bot 并清空内存 rooms/uidRoom 映射（battle 后端房间仍存活）
	srv.stopBotForRoom(mf.RoomID)
	srv.unbindRoom(mf.RoomID)

	// 玩家落子：应自动触发 ensureRoomRuntime 恢复 isPvE + aiDifficulty 并拉起 Bot 自动应答
	mv1 := wsSendAndRead(t, conn, CmdMoveReq, 3, MoveReq{
		RoomID: mf.RoomID,
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 5, Col: 0},
	})
	if mv1.Cmd != CmdMoveBroadcast || mv1.Code != ErrOK {
		t.Fatalf("human move after restart failed: %+v", mv1)
	}
	aiMv := wsReadEnv(t, conn)
	if aiMv.Cmd != CmdMoveBroadcast {
		t.Fatalf("expected AI reply MoveBroadcast after restart recovery, got cmd=%d", aiMv.Cmd)
	}

	// 再次验证「和棋」请求可正常识别人机模式并成功同意和棋
	drawEnv := wsSendAndRead(t, conn, CmdDrawOfferReq, 4, DrawOfferReq{RoomID: mf.RoomID})
	if drawEnv.Cmd != CmdDrawOfferResp || drawEnv.Code != ErrOK {
		t.Fatalf("draw offer after restart recovery failed: %+v", drawEnv)
	}
	var drawResp DrawOfferResp
	_ = json.Unmarshal(drawEnv.Payload, &drawResp)
	if !drawResp.Accepted {
		t.Fatalf("expected AI to accept draw after recovery")
	}
	overEnv := wsReadEnv(t, conn)
	if overEnv.Cmd != CmdGameOverNotify {
		t.Fatalf("expected CmdGameOverNotify after accepted draw, got cmd=%d", overEnv.Cmd)
	}
}

func TestGatewayPvEPreferredBlackSideBotMovesFirst(t *testing.T) {
	mockAI := &mockAIBackend{
		forcedMoves: []rpc.Move{
			{From: rpc.Position{Row: 6, Col: 0}, To: rpc.Position{Row: 5, Col: 0}},
		},
	}
	_, _, wsURL, cleanup := dialTestGateway(t,
		WithAIBackend(mockAI),
		WithBotThinkDelay(15*time.Millisecond, 25*time.Millisecond),
	)
	defer cleanup()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial pve black side: %v", err)
	}
	defer conn.Close()

	_ = wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "执黑后手玩家"})

	startEnv := wsSendAndRead(t, conn, CmdMatchStartReq, 2, MatchStartReq{
		Mode:          rpc.GameModeJieqi,
		MatchType:     MatchTypePvEAI,
		AIDifficulty:  rpc.AIDifficultyMedium,
		PreferredSide: rpc.SideBlack,
	})
	if startEnv.Code != ErrOK {
		t.Fatalf("start PvE as Black failed: %+v", startEnv)
	}
	mfEnv := wsReadEnv(t, conn)
	var mf MatchFoundNotify
	_ = json.Unmarshal(mfEnv.Payload, &mf)
	if mf.YourSide != rpc.SideBlack {
		t.Fatalf("YourSide = %d, want SideBlack (%d)", mf.YourSide, rpc.SideBlack)
	}
	snapEnv := wsReadEnv(t, conn)
	var snap rpc.RoomSnapshot
	_ = json.Unmarshal(snapEnv.Payload, &snap)
	if snap.RedPlayer.UID >= 0 || snap.BlackPlayer.UID <= 0 {
		t.Fatalf("expected bot as Red and human as Black, got red=%d black=%d", snap.RedPlayer.UID, snap.BlackPlayer.UID)
	}

	// Bot 执红应自动走第一步
	firstMoveEnv := wsReadEnv(t, conn)
	if firstMoveEnv.Cmd != CmdMoveBroadcast {
		t.Fatalf("expected bot first MoveBroadcast, got cmd=%d", firstMoveEnv.Cmd)
	}
	var bc MoveBroadcast
	_ = json.Unmarshal(firstMoveEnv.Payload, &bc)
	if bc.ActorUID != snap.RedPlayer.UID {
		t.Fatalf("first move actor = %d, want bot Red UID %d", bc.ActorUID, snap.RedPlayer.UID)
	}
}

func TestGatewayRenameBlockedDuringMatchAndPvPStatsSettled(t *testing.T) {
	_, _, wsURL, cleanup := dialTestGateway(t)
	defer cleanup()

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

	_ = wsSendAndRead(t, redConn, CmdLoginReq, 1, LoginReq{Nickname: "红方棋士"})
	_ = wsSendAndRead(t, blackConn, CmdLoginReq, 1, LoginReq{Nickname: "黑方棋士"})

	createEnv := wsSendAndRead(t, redConn, CmdRoomCreateReq, 2, RoomCreateReq{
		RoomID: "PVP-RENAME-TEST",
		Mode:   rpc.GameModeJieqi,
	})
	if createEnv.Code != ErrOK {
		t.Fatalf("create room failed: %+v", createEnv)
	}

	joinEnv := wsSendAndRead(t, blackConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: "PVP-RENAME-TEST"})
	if joinEnv.Code != ErrOK {
		t.Fatalf("join room failed: %+v", joinEnv)
	}
	// 消费红方收到的房间开局快照
	_ = wsReadEnv(t, redConn)

	// 1. 对局进行中尝试改名必须被拒绝
	renameDuringMatch := wsSendAndRead(t, redConn, CmdUpdateProfileReq, 3, UpdateProfileReq{Nickname: "中途改名"})
	if renameDuringMatch.Cmd != CmdUpdateProfileResp || renameDuringMatch.Code != ErrInvalidParam {
		t.Fatalf("rename during playing match = %+v, want ErrInvalidParam", renameDuringMatch)
	}
	if !strings.Contains(renameDuringMatch.Message, "对局进行中") {
		t.Fatalf("rename error message = %q, want mention 对局进行中", renameDuringMatch.Message)
	}

	// 2. 对局进行中仅更换头像依然允许
	validWebP := "data:image/webp;base64,UklGRh4AAABXRUJQVlA4TBEAAAAvAAAAAAfQ//73v/+BiOh/AAA="
	avatarDuringMatch := wsSendAndRead(t, redConn, CmdUpdateProfileReq, 4, UpdateProfileReq{AvatarID: validWebP})
	if avatarDuringMatch.Cmd != CmdUpdateProfileResp || avatarDuringMatch.Code != ErrOK {
		t.Fatalf("avatar update during playing match = %+v, want ErrOK", avatarDuringMatch)
	}

	// 3. 黑方认输结束 PVP 对局，验证双方 GameOverNotify 与再次登录携带 PvPStats
	resignEnv := wsSendAndRead(t, blackConn, CmdResignReq, 3, ResignReq{RoomID: "PVP-RENAME-TEST"})
	var over GameOverNotify
	if resignEnv.Cmd == CmdGameOverNotify {
		_ = json.Unmarshal(resignEnv.Payload, &over)
	} else {
		overEnv := wsReadEnv(t, blackConn)
		_ = json.Unmarshal(overEnv.Payload, &over)
	}
	if over.RedPvPStats == nil || over.RedPvPStats.Wins != 1 || over.RedPvPStats.Losses != 0 {
		t.Fatalf("RedPvPStats = %+v, want Wins=1 Losses=0", over.RedPvPStats)
	}
	if over.BlackPvPStats == nil || over.BlackPvPStats.Wins != 0 || over.BlackPvPStats.Losses != 1 {
		t.Fatalf("BlackPvPStats = %+v, want Wins=0 Losses=1", over.BlackPvPStats)
	}

	// 消费红方收到的 GameOverNotify 后，对局已结束，允许改名
	_ = wsReadEnv(t, redConn)
	renameAfterMatch := wsSendAndRead(t, redConn, CmdUpdateProfileReq, 5, UpdateProfileReq{Nickname: "终局新名"})
	if renameAfterMatch.Cmd != CmdUpdateProfileResp || renameAfterMatch.Code != ErrOK {
		t.Fatalf("rename after match = %+v, want ErrOK", renameAfterMatch)
	}

	// 重新登录校验 PvPStats 随 LOGIN_RESP 下发
	reloginEnv := wsSendAndRead(t, redConn, CmdLoginReq, 6, LoginReq{Nickname: "终局新名"})
	var relogin LoginResp
	_ = json.Unmarshal(reloginEnv.Payload, &relogin)
	if relogin.PvPStats.Wins != 1 || relogin.PvPStats.Losses != 0 {
		t.Fatalf("relogin PvPStats = %+v, want Wins=1 Losses=0", relogin.PvPStats)
	}
}

func TestGatewayGuestRestrictionsAndInPlaceUpgrade(t *testing.T) {
	_, _, wsURL, cleanup := dialTestGateway(t)
	defer cleanup()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial guest: %v", err)
	}
	defer conn.Close()

	// 1. 游客登录必须返回 is_guest=true。
	guestLoginEnv := wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{
		Nickname: "游客_3001",
		IsGuest:  true,
	})
	if guestLoginEnv.Cmd != CmdLoginResp || guestLoginEnv.Code != ErrOK {
		t.Fatalf("guest login = %+v, want ErrOK", guestLoginEnv)
	}
	var guestResp LoginResp
	_ = json.Unmarshal(guestLoginEnv.Payload, &guestResp)
	if !guestResp.IsGuest || guestResp.UID <= 0 {
		t.Fatalf("guest LoginResp = %+v, want IsGuest=true UID>0", guestResp)
	}

	// 2. 游客修改头像或昵称必须被拦截。
	updAvatar := wsSendAndRead(t, conn, CmdUpdateProfileReq, 2, UpdateProfileReq{AvatarID: "ink_jade"})
	if updAvatar.Cmd != CmdUpdateProfileResp || updAvatar.Code != ErrUnauthorized ||
		updAvatar.Message != "游客账号不支持修改昵称和头像，请先注册正式账号" {
		t.Fatalf("guest update avatar = %+v, want ErrUnauthorized with guest message", updAvatar)
	}
	updNick := wsSendAndRead(t, conn, CmdUpdateProfileReq, 3, UpdateProfileReq{Nickname: "尝试改名"})
	if updNick.Cmd != CmdUpdateProfileResp || updNick.Code != ErrUnauthorized {
		t.Fatalf("guest update nickname = %+v, want ErrUnauthorized", updNick)
	}

	// 3. 对局进行中必须拒绝游客升级，终局后才允许升级。
	_ = wsSendAndRead(t, conn, CmdMatchStartReq, 4, MatchStartReq{
		Mode:         rpc.GameModeJieqi,
		MatchType:    MatchTypePvEAI,
		AIDifficulty: rpc.AIDifficultyEasy,
	})
	foundEnv := wsReadEnv(t, conn)
	var mf MatchFoundNotify
	_ = json.Unmarshal(foundEnv.Payload, &mf)
	_ = wsReadEnv(t, conn) // initial snapshot

	blockedUpgrade := wsSendAndRead(t, conn, CmdLoginReq, 5, LoginReq{
		Nickname:     "对局中升级",
		UpgradeGuest: true,
	})
	if blockedUpgrade.Cmd != CmdLoginResp || blockedUpgrade.Code != ErrInvalidParam ||
		blockedUpgrade.Message != "对局进行中暂不支持升级正式账号" {
		t.Fatalf("upgrade guest during match = %+v, want ErrInvalidParam '对局进行中暂不支持升级正式账号'", blockedUpgrade)
	}

	resignEnv := wsSendAndRead(t, conn, CmdResignReq, 6, ResignReq{RoomID: mf.RoomID})
	if resignEnv.Cmd != CmdGameOverNotify || resignEnv.Code != ErrOK {
		t.Fatalf("guest resign = %+v, want CmdGameOverNotify ErrOK", resignEnv)
	}
	var over GameOverNotify
	_ = json.Unmarshal(resignEnv.Payload, &over)

	// 4. 就地升级为正式账号：保留完全相同的 UID 与积分，返回 is_guest=false 与新 JWT。
	upgradeEnv := wsSendAndRead(t, conn, CmdLoginReq, 7, LoginReq{
		Nickname:     "升级正式号",
		UpgradeGuest: true,
	})
	if upgradeEnv.Cmd != CmdLoginResp || upgradeEnv.Code != ErrOK {
		t.Fatalf("upgrade guest = %+v, want ErrOK", upgradeEnv)
	}
	var upgraded LoginResp
	_ = json.Unmarshal(upgradeEnv.Payload, &upgraded)
	if upgraded.UID != guestResp.UID || upgraded.IsGuest || upgraded.Nickname != "升级正式号" ||
		upgraded.Points != over.RedPoints || upgraded.Token == "" {
		t.Fatalf("upgraded LoginResp = %+v, want same UID=%d IsGuest=false Nickname=升级正式号 Points=%d",
			upgraded, guestResp.UID, over.RedPoints)
	}

	// 5. 升级完成后允许修改头像与昵称。
	afterUpd := wsSendAndRead(t, conn, CmdUpdateProfileReq, 8, UpdateProfileReq{AvatarID: "ink_jade"})
	if afterUpd.Cmd != CmdUpdateProfileResp || afterUpd.Code != ErrOK {
		t.Fatalf("upgraded user update profile = %+v, want ErrOK", afterUpd)
	}
}

func TestGatewayPvEUndoPolicyByDifficultyAndPointsPenalty(t *testing.T) {
	_, _, wsURL, cleanup := dialTestGateway(t,
		WithBotThinkDelay(5*time.Millisecond, 10*time.Millisecond),
	)
	defer cleanup()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial pve: %v", err)
	}
	defer conn.Close()

	_ = wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "悔棋策略测试员"})

	// 1. 进阶与大师难度必须拒绝悔棋。
	for idx, diff := range []rpc.AIDifficulty{rpc.AIDifficultyMedium, rpc.AIDifficultyMaster} {
		seqBase := uint64((idx + 1) * 10)
		_ = wsSendAndRead(t, conn, CmdMatchStartReq, seqBase, MatchStartReq{
			Mode:         rpc.GameModeJieqi,
			MatchType:    MatchTypePvEAI,
			AIDifficulty: diff,
		})
		foundEnv := wsReadEnv(t, conn)
		var mf MatchFoundNotify
		_ = json.Unmarshal(foundEnv.Payload, &mf)
		_ = wsReadEnv(t, conn) // initial snapshot

		mvEnv := wsSendAndRead(t, conn, CmdMoveReq, seqBase+1, MoveReq{
			RoomID: mf.RoomID,
			From:   rpc.Position{Row: 6, Col: 0},
			To:     rpc.Position{Row: 5, Col: 0},
		})
		if mvEnv.Code != ErrOK {
			t.Fatalf("move in diff %d failed: %+v", diff, mvEnv)
		}
		_ = wsReadEnv(t, conn) // AI move broadcast

		undoEnv := wsSendAndRead(t, conn, CmdUndoReq, seqBase+2, UndoReq{RoomID: mf.RoomID})
		if undoEnv.Code != ErrInvalidParam || undoEnv.Message != "进阶与大师难度不支持悔棋" {
			t.Fatalf("undo in diff %d = %+v, want ErrInvalidParam '进阶与大师难度不支持悔棋'", diff, undoEnv)
		}
	}

	// 2. 入门难度允许悔棋，且本局终局结算积分减半并携带 undo_penalty=true。
	_ = wsSendAndRead(t, conn, CmdMatchStartReq, 40, MatchStartReq{
		Mode:         rpc.GameModeJieqi,
		MatchType:    MatchTypePvEAI,
		AIDifficulty: rpc.AIDifficultyEasy,
	})
	foundEnv := wsReadEnv(t, conn)
	var easyMF MatchFoundNotify
	_ = json.Unmarshal(foundEnv.Payload, &easyMF)
	_ = wsReadEnv(t, conn) // initial snapshot

	mvEnv := wsSendAndRead(t, conn, CmdMoveReq, 41, MoveReq{
		RoomID: easyMF.RoomID,
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 5, Col: 0},
	})
	if mvEnv.Code != ErrOK {
		t.Fatalf("easy move failed: %+v", mvEnv)
	}
	_ = wsReadEnv(t, conn) // AI move broadcast

	undoEnv := wsSendAndRead(t, conn, CmdUndoReq, 42, UndoReq{RoomID: easyMF.RoomID})
	if undoEnv.Cmd != CmdRoomSnapshotNotify || undoEnv.Code != ErrOK {
		t.Fatalf("easy undo = %+v, want ErrOK", undoEnv)
	}

	resignEnv := wsSendAndRead(t, conn, CmdResignReq, 43, ResignReq{RoomID: easyMF.RoomID})
	if resignEnv.Cmd != CmdGameOverNotify || resignEnv.Code != ErrOK {
		t.Fatalf("easy resign = %+v, want CmdGameOverNotify ErrOK", resignEnv)
	}
	var over GameOverNotify
	_ = json.Unmarshal(resignEnv.Payload, &over)
	wantHalfLoss := shop.RewardEasyLossPoints / 2
	if !over.UndoPenalty || over.RedPointsReward != wantHalfLoss {
		t.Fatalf("easy game over after undo = %+v, want UndoPenalty=true RedPointsReward=%d", over, wantHalfLoss)
	}
}

func TestGatewayLeavePvERoomDoesNotAffectStats(t *testing.T) {
	mockAI := &mockAIBackend{}
	srv, _, wsURL, cleanup := dialTestGateway(t,
		WithAIBackend(mockAI),
		WithBotThinkDelay(15*time.Millisecond, 25*time.Millisecond),
	)
	defer cleanup()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial leave pve room test: %v", err)
	}
	defer conn.Close()

	loginEnv := wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "退房测试棋手"})
	if loginEnv.Code != ErrOK {
		t.Fatalf("login failed: %+v", loginEnv)
	}
	var loginResp LoginResp
	_ = json.Unmarshal(loginEnv.Payload, &loginResp)
	initialELO := loginResp.ELO
	initialWins := loginResp.Wins
	initialLosses := loginResp.Losses
	initialDraws := loginResp.Draws
	initialPvEStats := loginResp.PvEStats

	// Start an active PvE match and make one move so it is actively playing.
	startEnv := wsSendAndRead(t, conn, CmdMatchStartReq, 2, MatchStartReq{
		Mode:         rpc.GameModeJieqi,
		MatchType:    MatchTypePvEAI,
		AIDifficulty: rpc.AIDifficultyMedium,
	})
	if startEnv.Code != ErrOK {
		t.Fatalf("start PvE failed: %+v", startEnv)
	}
	mfEnv := wsReadEnv(t, conn)
	var mf MatchFoundNotify
	_ = json.Unmarshal(mfEnv.Payload, &mf)
	_ = wsReadEnv(t, conn) // initial snapshot

	mvEnv := wsSendAndRead(t, conn, CmdMoveReq, 3, MoveReq{
		RoomID: mf.RoomID,
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 5, Col: 0},
	})
	if mvEnv.Code != ErrOK {
		t.Fatalf("move failed: %+v", mvEnv)
	}
	_ = wsReadEnv(t, conn) // AI reply move

	// Leave the active PvE room via CmdLeaveRoomReq.
	leaveEnv := wsSendAndRead(t, conn, CmdLeaveRoomReq, 4, LeaveRoomReq{RoomID: mf.RoomID})
	if leaveEnv.Cmd != CmdLeaveRoomResp || leaveEnv.Code != ErrOK {
		t.Fatalf("leave room failed: %+v", leaveEnv)
	}
	var leaveResp LeaveRoomResp
	_ = json.Unmarshal(leaveEnv.Payload, &leaveResp)
	if !leaveResp.Left || leaveResp.RoomID != mf.RoomID {
		t.Fatalf("leave resp = %+v, want Left=true RoomID=%q", leaveResp, mf.RoomID)
	}

	// Verify room binding, uidRoom, and bot are cleanly removed.
	if srv.getRoomBinding(mf.RoomID) != nil {
		t.Fatalf("room binding %q should be removed after leave", mf.RoomID)
	}
	if curRoom := srv.roomOfUID(loginResp.UID); curRoom != "" {
		t.Fatalf("uidRoom(%d) = %q, want empty", loginResp.UID, curRoom)
	}
	srv.botMu.Lock()
	_, botExists := srv.bots[mf.RoomID]
	srv.botMu.Unlock()
	if botExists {
		t.Fatalf("bot for room %q should be stopped and removed", mf.RoomID)
	}

	// Verify user stats and ELO are completely untouched.
	u, ok := srv.users.GetByUID(loginResp.UID)
	if !ok {
		t.Fatalf("user %d not found", loginResp.UID)
	}
	if u.ELO != initialELO || u.Wins != initialWins || u.Losses != initialLosses || u.Draws != initialDraws || u.PvEStats != initialPvEStats {
		t.Fatalf("leaving PvE room altered user stats: got (elo=%d,w=%d,l=%d,d=%d,pve=%+v), want (%d,%d,%d,%d,%+v)",
			u.ELO, u.Wins, u.Losses, u.Draws, u.PvEStats,
			initialELO, initialWins, initialLosses, initialDraws, initialPvEStats)
	}
}

func TestGatewayUseRenameCardItem(t *testing.T) {
	_, _, wsURL, cleanup := dialTestGateway(t)
	defer cleanup()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial gateway: %v", err)
	}
	defer conn.Close()

	// 1. 正式账号登录（默认 1000 积分，每周 1 次免费改名）。
	loginEnv := wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "改名卡测试员"})
	if loginEnv.Code != ErrOK {
		t.Fatalf("login failed: %+v", loginEnv)
	}
	var loginResp LoginResp
	_ = json.Unmarshal(loginEnv.Payload, &loginResp)
	if loginResp.RemainingRenames != lobby.WeeklyFreeRenames {
		t.Fatalf("initial remaining_renames = %d, want %d", loginResp.RemainingRenames, lobby.WeeklyFreeRenames)
	}

	// 2. 连续兑换 2 张改名卡（每张 500 积分 -> 剩余 0 积分）。
	buy1 := wsSendAndRead(t, conn, CmdShopBuyReq, 2, ShopBuyReq{
		SkinID:        shop.RenameCardSkinID,
		ClientOrderNo: "gw-rc-1",
	})
	if buy1.Cmd != CmdShopBuyResp || buy1.Code != ErrOK {
		t.Fatalf("buy rename card #1 failed: %+v", buy1)
	}
	buy2 := wsSendAndRead(t, conn, CmdShopBuyReq, 3, ShopBuyReq{
		SkinID:        shop.RenameCardSkinID,
		ClientOrderNo: "gw-rc-2",
	})
	if buy2.Cmd != CmdShopBuyResp || buy2.Code != ErrOK {
		t.Fatalf("buy rename card #2 failed: %+v", buy2)
	}

	// 3. 仍有可用改名次数（1 > 0）时使用改名卡必须被拒绝，且不消耗卡片。
	useEarly := wsSendAndRead(t, conn, CmdUseItemReq, 4, UseItemReq{ItemID: shop.RenameCardSkinID})
	if useEarly.Cmd != CmdUseItemResp || useEarly.Code != ErrInvalidParam {
		t.Fatalf("use rename card with remaining>0 = %+v, want ErrInvalidParam", useEarly)
	}
	if !strings.Contains(useEarly.Message, "仍有可用改名次数") {
		t.Fatalf("useEarly message = %q, want mention 仍有可用改名次数", useEarly.Message)
	}

	// 4. 消耗本周免费改名机会（剩余 0），再改名失败。
	ren1 := wsSendAndRead(t, conn, CmdUpdateProfileReq, 5, UpdateProfileReq{Nickname: "改名一次"})
	if ren1.Cmd != CmdUpdateProfileResp || ren1.Code != ErrOK {
		t.Fatalf("first rename failed: %+v", ren1)
	}
	var ren1Resp UpdateProfileResp
	_ = json.Unmarshal(ren1.Payload, &ren1Resp)
	if ren1Resp.RemainingRenames != 0 {
		t.Fatalf("remaining after 1st rename = %d, want 0", ren1Resp.RemainingRenames)
	}
	renBlocked := wsSendAndRead(t, conn, CmdUpdateProfileReq, 6, UpdateProfileReq{Nickname: "改名被拒"})
	if renBlocked.Cmd != CmdUpdateProfileResp || renBlocked.Code != ErrInvalidParam {
		t.Fatalf("2nd rename without card = %+v, want ErrInvalidParam", renBlocked)
	}

	// 5. 剩余 0 次时使用改名卡成功：卡片数量 2 -> 1，可用改名次数 0 -> 1。
	useOK := wsSendAndRead(t, conn, CmdUseItemReq, 7, UseItemReq{ItemID: shop.RenameCardSkinID})
	if useOK.Cmd != CmdUseItemResp || useOK.Code != ErrOK {
		t.Fatalf("use rename card when remaining==0 failed: %+v", useOK)
	}
	var useResp UseItemResp
	_ = json.Unmarshal(useOK.Payload, &useResp)
	if useResp.ItemID != shop.RenameCardSkinID || useResp.RemainingCount != 1 || useResp.RemainingRenames != 1 {
		t.Fatalf("useResp = %+v, want item=%d count=1 renames=1", useResp, shop.RenameCardSkinID)
	}

	// 6. 使用改名卡获得额度后，再次改名成功。
	ren2 := wsSendAndRead(t, conn, CmdUpdateProfileReq, 8, UpdateProfileReq{Nickname: "改名卡生效"})
	if ren2.Cmd != CmdUpdateProfileResp || ren2.Code != ErrOK {
		t.Fatalf("rename after card failed: %+v", ren2)
	}
	var ren2Resp UpdateProfileResp
	_ = json.Unmarshal(ren2.Payload, &ren2Resp)
	if ren2Resp.Nickname != "改名卡生效" || ren2Resp.RemainingRenames != 0 {
		t.Fatalf("ren2Resp = %+v, want nickname=改名卡生效 remaining=0", ren2Resp)
	}

	// 7. 游客账号尝试使用道具必须返回 ErrUnauthorized。
	guestConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial guest: %v", err)
	}
	defer guestConn.Close()
	if gLogin := wsSendAndRead(t, guestConn, CmdLoginReq, 1, LoginReq{Nickname: "游客_9901", IsGuest: true}); gLogin.Code != ErrOK {
		t.Fatalf("guest login failed: %+v", gLogin)
	}
	gUse := wsSendAndRead(t, guestConn, CmdUseItemReq, 2, UseItemReq{ItemID: shop.RenameCardSkinID})
	if gUse.Cmd != CmdUseItemResp || gUse.Code != ErrUnauthorized {
		t.Fatalf("guest use item = %+v, want ErrUnauthorized", gUse)
	}
}

func TestGatewayRoomChatHistoryPersistsAcrossReconnect(t *testing.T) {
	_, _, wsURL, cleanup := dialTestGateway(t)
	defer cleanup()

	redConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial red: %v", err)
	}
	blackConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		redConn.Close()
		t.Fatalf("dial black: %v", err)
	}
	defer blackConn.Close()

	redLoginEnv := wsSendAndRead(t, redConn, CmdLoginReq, 1, LoginReq{Nickname: "红方聊天测试"})
	if redLoginEnv.Code != ErrOK {
		t.Fatalf("red login failed: %+v", redLoginEnv)
	}
	var redLogin LoginResp
	_ = json.Unmarshal(redLoginEnv.Payload, &redLogin)

	blackLoginEnv := wsSendAndRead(t, blackConn, CmdLoginReq, 1, LoginReq{Nickname: "黑方聊天测试"})
	if blackLoginEnv.Code != ErrOK {
		t.Fatalf("black login failed: %+v", blackLoginEnv)
	}

	// 1. 创建并加入房间 CHAT-HIST-1。
	if env := wsSendAndRead(t, redConn, CmdRoomCreateReq, 2, RoomCreateReq{RoomID: "CHAT-HIST-1"}); env.Code != ErrOK {
		t.Fatalf("create room failed: %+v", env)
	}
	if env := wsSendAndRead(t, blackConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: "CHAT-HIST-1"}); env.Code != ErrOK {
		t.Fatalf("join room failed: %+v", env)
	}
	_ = wsReadEnv(t, redConn) // red receives updated room snapshot after black joins

	// 2. 双方各发一条房间聊天消息。
	sendChat := func(conn *websocket.Conn, seq uint64, content string) {
		frame, _ := MarshalEnvelope(CmdChatSendReq, seq, ErrOK, "", ChatSendReq{
			Channel: lobby.ChatChannelRoom,
			RoomID:  "CHAT-HIST-1",
			Content: content,
		})
		if err := conn.WriteMessage(websocket.TextMessage, frame); err != nil {
			t.Fatalf("send chat %q: %v", content, err)
		}
		evRed := wsReadEnv(t, redConn)
		evBlack := wsReadEnv(t, blackConn)
		if evRed.Cmd != CmdChatBroadcast || evBlack.Cmd != CmdChatBroadcast {
			t.Fatalf("expected ChatBroadcast on both clients, got red=%d black=%d", evRed.Cmd, evBlack.Cmd)
		}
	}
	sendChat(redConn, 3, "请多指教")
	sendChat(blackConn, 3, "好的，开局！")

	// 3. 红方断开后携原 Token 重连登录，应依次收到 LoginResp、RoomSnapshotNotify 和 ChatHistoryNotify。
	_ = redConn.Close()
	time.Sleep(30 * time.Millisecond)

	redReconn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("red reconnect dial: %v", err)
	}
	defer redReconn.Close()

	reloginEnv := wsSendAndRead(t, redReconn, CmdLoginReq, 1, LoginReq{Token: redLogin.Token})
	if reloginEnv.Cmd != CmdLoginResp || reloginEnv.Code != ErrOK {
		t.Fatalf("red relogin = %+v, want ErrOK", reloginEnv)
	}
	snapEnv := wsReadEnv(t, redReconn)
	if snapEnv.Cmd != CmdRoomSnapshotNotify || snapEnv.Code != ErrOK {
		t.Fatalf("expected RoomSnapshotNotify on reconnect, got %+v", snapEnv)
	}
	histEnv := wsReadEnv(t, redReconn)
	if histEnv.Cmd != CmdChatHistoryNotify || histEnv.Code != ErrOK {
		t.Fatalf("expected ChatHistoryNotify on reconnect, got %+v", histEnv)
	}
	var hist ChatHistoryNotify
	if err := json.Unmarshal(histEnv.Payload, &hist); err != nil {
		t.Fatalf("unmarshal ChatHistoryNotify: %v", err)
	}
	if hist.RoomID != "CHAT-HIST-1" || len(hist.Messages) != 2 {
		t.Fatalf("unexpected chat history: %+v", hist)
	}
	if hist.Messages[0].Content != "请多指教" || hist.Messages[1].Content != "好的，开局！" {
		t.Fatalf("chat history order/content mismatch: %+v", hist.Messages)
	}

	// 4. 通过 CmdRoomJoinReq 主动重进房间也应同步聊天记录。
	rejoinSnap := wsSendAndRead(t, redReconn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: "CHAT-HIST-1"})
	if rejoinSnap.Cmd != CmdRoomSnapshotNotify || rejoinSnap.Code != ErrOK {
		t.Fatalf("rejoin snap = %+v, want RoomSnapshotNotify", rejoinSnap)
	}
	rejoinHistEnv := wsReadEnv(t, redReconn)
	if rejoinHistEnv.Cmd != CmdChatHistoryNotify {
		t.Fatalf("expected ChatHistoryNotify on rejoin, got cmd=%d", rejoinHistEnv.Cmd)
	}
}

type blockingCancelAI struct {
	started   chan struct{}
	cancelled chan struct{}
	blockNext atomic.Bool
}

func (b *blockingCancelAI) Target() string {
	return "blocking-cancel-ai-mock"
}

func (b *blockingCancelAI) Close() error {
	return nil
}

func (b *blockingCancelAI) ComputeAIMove(ctx context.Context, _ rpc.AIMoveRequest) (*rpc.AIMoveResult, error) {
	if b.blockNext.Swap(false) {
		close(b.started)
		<-ctx.Done()
		close(b.cancelled)
		return nil, ctx.Err()
	}
	return &rpc.AIMoveResult{
		BestMove:        rpc.Move{From: rpc.Position{Row: 9, Col: 4}, To: rpc.Position{Row: 8, Col: 4}},
		WinrateEstimate: 0.62,
	}, nil
}

func TestGatewayAnalyzeCancelAbortsInflightAI(t *testing.T) {
	aiMock := &blockingCancelAI{
		started:   make(chan struct{}),
		cancelled: make(chan struct{}),
	}
	aiMock.blockNext.Store(true)

	_, _, wsURL, cleanup := dialTestGateway(t, WithAIBackend(aiMock))
	defer cleanup()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	if env := wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "复盘取消测试"}); env.Code != ErrOK {
		t.Fatalf("login failed: %+v", env)
	}

	samplePieces := []rpc.VisiblePiece{
		{PieceID: 1, Side: rpc.SideRed, Type: rpc.PieceGeneral, Row: 9, Col: 4, IsHidden: false},
		{PieceID: 2, Side: rpc.SideBlack, Type: rpc.PieceGeneral, Row: 0, Col: 4, IsHidden: false},
	}

	// 1. 发起耗时分析请求，等待 AI 引擎进入计算。
	reqFrame, _ := MarshalEnvelope(CmdAnalyzeReq, 2, ErrOK, "", AnalyzeReq{
		RequestID:   "cancel-step-0",
		Mode:        rpc.GameModeJieqi,
		CurrentTurn: rpc.SideRed,
		Pieces:      samplePieces,
	})
	if err := conn.WriteMessage(websocket.TextMessage, reqFrame); err != nil {
		t.Fatalf("send analyze req: %v", err)
	}
	select {
	case <-aiMock.started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for AI analysis to start")
	}

	// 2. 发送取消命令，后端必须立刻取消 AI 上下文。
	cancelFrame, _ := MarshalEnvelope(CmdAnalyzeCancelReq, 3, ErrOK, "", AnalyzeCancelReq{RequestID: "cancel-step-0"})
	if err := conn.WriteMessage(websocket.TextMessage, cancelFrame); err != nil {
		t.Fatalf("send analyze cancel: %v", err)
	}
	select {
	case <-aiMock.cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for AI analysis context cancellation")
	}

	// 3. 取消后再次发起新分析请求必须立即正常返回。
	nextEnv := wsSendAndRead(t, conn, CmdAnalyzeReq, 4, AnalyzeReq{
		RequestID:   "fresh-step-1",
		Mode:        rpc.GameModeJieqi,
		CurrentTurn: rpc.SideRed,
		Pieces:      samplePieces,
	})
	if nextEnv.Cmd != CmdAnalyzeResp || nextEnv.Code != ErrOK {
		t.Fatalf("next analyze resp = %+v, want ErrOK", nextEnv)
	}
	var resp AnalyzeResp
	_ = json.Unmarshal(nextEnv.Payload, &resp)
	if resp.RequestID != "fresh-step-1" || resp.WinrateEstimate < 0.60 {
		t.Fatalf("unexpected next analyze resp: %+v", resp)
	}
}

func isSixDigitWithPrefix(roomID string, prefix byte) bool {
	if len(roomID) != 6 || roomID[0] != prefix {
		return false
	}
	for i := 0; i < len(roomID); i++ {
		if roomID[i] < '0' || roomID[i] > '9' {
			return false
		}
	}
	return true
}

func TestGatewaySixDigitRoomIDAllocation(t *testing.T) {
	_, _, wsURL, cleanup := dialTestGateway(t)
	defer cleanup()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	if env := wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "六位房号测试"}); env.Code != ErrOK {
		t.Fatalf("login failed: %+v", env)
	}

	// 1. 好友建房 PVP 必须分配 1xxxxx 6位纯数字房号。
	createEnv := wsSendAndRead(t, conn, CmdRoomCreateReq, 2, RoomCreateReq{RequireReady: true})
	if createEnv.Cmd != CmdRoomSnapshotNotify || createEnv.Code != ErrOK {
		t.Fatalf("create pvp room failed: %+v", createEnv)
	}
	var pvpSnap rpc.RoomSnapshot
	_ = json.Unmarshal(createEnv.Payload, &pvpSnap)
	if !isSixDigitWithPrefix(pvpSnap.RoomID, '1') {
		t.Fatalf("pvp room_id = %q, want 6-digit starting with '1'", pvpSnap.RoomID)
	}
	_ = wsReadEnv(t, conn) // CmdRoomLobbyNotify

	// 退出好友房，再开启人机房。
	leaveEnv := wsSendAndRead(t, conn, CmdLeaveRoomReq, 3, LeaveRoomReq{RoomID: pvpSnap.RoomID})
	if leaveEnv.Cmd != CmdLeaveRoomResp || leaveEnv.Code != ErrOK {
		t.Fatalf("leave pvp room failed: %+v", leaveEnv)
	}

	// 2. 人机对弈必须分配 8xxxxx 6位纯数字房号。
	_ = wsSendAndRead(t, conn, CmdMatchStartReq, 4, MatchStartReq{
		Mode:         rpc.GameModeJieqi,
		MatchType:    MatchTypePvEAI,
		AIDifficulty: rpc.AIDifficultyEasy,
	})
	foundEnv := wsReadEnv(t, conn)
	if foundEnv.Cmd != CmdMatchFoundNotify {
		t.Fatalf("expected MatchFoundNotify, got %+v", foundEnv)
	}
	var mf MatchFoundNotify
	_ = json.Unmarshal(foundEnv.Payload, &mf)
	if !isSixDigitWithPrefix(mf.RoomID, '8') {
		t.Fatalf("pve room_id = %q, want 6-digit starting with '8'", mf.RoomID)
	}
}

func TestGatewayPVPLobbyReadyConfigAndRematchFlow(t *testing.T) {
	_, _, wsURL, cleanup := dialTestGateway(t)
	defer cleanup()

	hostConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial host: %v", err)
	}
	defer hostConn.Close()

	guestConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial guest: %v", err)
	}
	defer guestConn.Close()

	hostLoginEnv := wsSendAndRead(t, hostConn, CmdLoginReq, 1, LoginReq{Nickname: "房主甲"})
	var hostLogin LoginResp
	_ = json.Unmarshal(hostLoginEnv.Payload, &hostLogin)

	guestLoginEnv := wsSendAndRead(t, guestConn, CmdLoginReq, 1, LoginReq{Nickname: "好友乙"})
	var guestLogin LoginResp
	_ = json.Unmarshal(guestLoginEnv.Payload, &guestLogin)

	// 1. 房主建房（RequireReady=true），收到 6 位房号与 pregame 准备态通知。
	createSnapEnv := wsSendAndRead(t, hostConn, CmdRoomCreateReq, 2, RoomCreateReq{
		RequireReady:   true,
		TotalTimeoutMs: 10 * 60 * 1000,
		StepTimeoutMs:  60 * 1000,
	})
	if createSnapEnv.Cmd != CmdRoomSnapshotNotify || createSnapEnv.Code != ErrOK {
		t.Fatalf("host create failed: %+v", createSnapEnv)
	}
	var initSnap rpc.RoomSnapshot
	_ = json.Unmarshal(createSnapEnv.Payload, &initSnap)
	roomID := initSnap.RoomID
	if !isSixDigitWithPrefix(roomID, '1') {
		t.Fatalf("roomID = %q, want 1xxxxx", roomID)
	}
	lobbyEnv1 := wsReadEnv(t, hostConn)
	if lobbyEnv1.Cmd != CmdRoomLobbyNotify {
		t.Fatalf("expected RoomLobbyNotify after create, got %+v", lobbyEnv1)
	}
	var lobby1 RoomLobbyNotify
	_ = json.Unmarshal(lobbyEnv1.Payload, &lobby1)
	if lobby1.Phase != "pregame" || lobby1.HostUID != hostLogin.UID {
		t.Fatalf("unexpected lobby1: %+v", lobby1)
	}

	// 2. 好友输入 6 位房号加入，此时仍在 pregame，不会直接开局计时。
	joinSnapEnv := wsSendAndRead(t, guestConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: roomID})
	if joinSnapEnv.Cmd != CmdRoomSnapshotNotify || joinSnapEnv.Code != ErrOK {
		t.Fatalf("guest join failed: %+v", joinSnapEnv)
	}
	var guestJoinSnap rpc.RoomSnapshot
	_ = json.Unmarshal(joinSnapEnv.Payload, &guestJoinSnap)
	if guestJoinSnap.State != rpc.RoomStateWaiting {
		t.Fatalf("guest join state = %d, want RoomStateWaiting", guestJoinSnap.State)
	}
	guestLobbyJoin := wsReadEnv(t, guestConn)
	if guestLobbyJoin.Cmd != CmdRoomLobbyNotify {
		t.Fatalf("expected guest RoomLobbyNotify, got %+v", guestLobbyJoin)
	}
	// 消费房主收到的更新快照和准备态通知。
	_ = wsReadEnv(t, hostConn) // RoomSnapshotNotify
	_ = wsReadEnv(t, hostConn) // RoomLobbyNotify

	// 3. 好友先点击准备 -> BlackReady=true。
	guestReadyEnv := wsSendAndRead(t, guestConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true})
	if guestReadyEnv.Cmd != CmdRoomLobbyNotify || guestReadyEnv.Code != ErrOK {
		t.Fatalf("guest ready failed: %+v", guestReadyEnv)
	}
	var afterGuestReady RoomLobbyNotify
	_ = json.Unmarshal(guestReadyEnv.Payload, &afterGuestReady)
	if !afterGuestReady.BlackReady || afterGuestReady.RedReady {
		t.Fatalf("unexpected ready state: %+v", afterGuestReady)
	}
	_ = wsReadEnv(t, hostConn) // host receives guest ready broadcast

	// 4. 非房主尝试修改局时/步时必须被拒绝。
	badCfg := wsSendAndRead(t, guestConn, CmdRoomConfigReq, 4, RoomConfigReq{
		RoomID:         roomID,
		TotalTimeoutMs: 15 * 60 * 1000,
		StepTimeoutMs:  60 * 1000,
	})
	if badCfg.Code != ErrUnauthorized {
		t.Fatalf("non-host config code = %d, want ErrUnauthorized", badCfg.Code)
	}

	// 5. 房主修改局时/步时为 15分/60秒 -> 双方收到同步通知且准备态重置。
	hostCfgEnv := wsSendAndRead(t, hostConn, CmdRoomConfigReq, 3, RoomConfigReq{
		RoomID:         roomID,
		TotalTimeoutMs: 15 * 60 * 1000,
		StepTimeoutMs:  60 * 1000,
	})
	if hostCfgEnv.Cmd != CmdRoomLobbyNotify || hostCfgEnv.Code != ErrOK {
		t.Fatalf("host config failed: %+v", hostCfgEnv)
	}
	var cfgLobby RoomLobbyNotify
	_ = json.Unmarshal(hostCfgEnv.Payload, &cfgLobby)
	if !cfgLobby.ConfigChanged || cfgLobby.TotalTimeoutMs != 15*60*1000 || cfgLobby.BlackReady {
		t.Fatalf("unexpected cfgLobby: %+v", cfgLobby)
	}
	_ = wsReadEnv(t, guestConn) // guest receives config change broadcast

	// 6. 双方均点击准备 -> 自动开局（RoundNum=1）。
	_ = wsSendAndRead(t, hostConn, CmdRoomReadyReq, 4, RoomReadyReq{RoomID: roomID, Ready: true})
	_ = wsReadEnv(t, guestConn) // guest receives host ready

	startSnapGuest := wsSendAndRead(t, guestConn, CmdRoomReadyReq, 5, RoomReadyReq{RoomID: roomID, Ready: true})
	if startSnapGuest.Cmd != CmdRoomSnapshotNotify || startSnapGuest.Code != ErrOK {
		t.Fatalf("expected RoomSnapshotNotify on both ready, got %+v", startSnapGuest)
	}
	var playingSnap1 rpc.RoomSnapshot
	_ = json.Unmarshal(startSnapGuest.Payload, &playingSnap1)
	if playingSnap1.State != rpc.RoomStatePlaying || playingSnap1.RedPlayer.UID != hostLogin.UID || playingSnap1.BlackPlayer.UID != guestLogin.UID {
		t.Fatalf("unexpected round 1 playing snap: %+v", playingSnap1)
	}
	_ = wsReadEnv(t, guestConn) // RoomLobbyNotify(playing)
	_ = wsReadEnv(t, hostConn)  // RoomSnapshotNotify
	_ = wsReadEnv(t, hostConn)  // RoomLobbyNotify(playing)

	// 7. 局内发送聊天消息，随后黑方认输 -> 房间保持 postgame 不销毁。
	chatFrame, _ := MarshalEnvelope(CmdChatSendReq, 5, ErrOK, "", ChatSendReq{
		Channel: lobby.ChatChannelRoom,
		RoomID:  roomID,
		Content: "第一局好棋",
	})
	_ = hostConn.WriteMessage(websocket.TextMessage, chatFrame)
	_ = wsReadEnv(t, hostConn)
	_ = wsReadEnv(t, guestConn)

	resignEnv := wsSendAndRead(t, guestConn, CmdResignReq, 6, ResignReq{RoomID: roomID})
	if resignEnv.Cmd != CmdGameOverNotify && resignEnv.Cmd != CmdRoomLobbyNotify {
		t.Fatalf("unexpected resign response: %+v", resignEnv)
	}
	// 读取另一条终局/postgame通知
	secondGuestEv := wsReadEnv(t, guestConn)
	var postLobby RoomLobbyNotify
	if resignEnv.Cmd == CmdRoomLobbyNotify {
		_ = json.Unmarshal(resignEnv.Payload, &postLobby)
	} else {
		_ = json.Unmarshal(secondGuestEv.Payload, &postLobby)
	}
	if postLobby.Phase != "postgame" {
		t.Fatalf("expected postgame phase after resign, got %+v", postLobby)
	}
	_ = wsReadEnv(t, hostConn) // GameOverNotify
	_ = wsReadEnv(t, hostConn) // RoomLobbyNotify(postgame)

	// 8. 双方点击「再来一局」（CmdRoomReadyReq）-> 同房号开第2局且红黑互换。
	_ = wsSendAndRead(t, hostConn, CmdRoomReadyReq, 6, RoomReadyReq{RoomID: roomID, Ready: true})
	_ = wsReadEnv(t, guestConn)

	rematchSnapEnv := wsSendAndRead(t, guestConn, CmdRoomReadyReq, 7, RoomReadyReq{RoomID: roomID, Ready: true})
	if rematchSnapEnv.Cmd != CmdRoomSnapshotNotify || rematchSnapEnv.Code != ErrOK {
		t.Fatalf("expected RoomSnapshotNotify on rematch, got %+v", rematchSnapEnv)
	}
	var playingSnap2 rpc.RoomSnapshot
	_ = json.Unmarshal(rematchSnapEnv.Payload, &playingSnap2)
	if playingSnap2.RoomID != roomID || playingSnap2.State != rpc.RoomStatePlaying {
		t.Fatalf("unexpected round 2 snap: %+v", playingSnap2)
	}
	if playingSnap2.RedPlayer.UID != guestLogin.UID || playingSnap2.BlackPlayer.UID != hostLogin.UID {
		t.Fatalf("expected swapped sides on rematch: red=%d black=%d, want red=%d black=%d",
			playingSnap2.RedPlayer.UID, playingSnap2.BlackPlayer.UID, guestLogin.UID, hostLogin.UID)
	}
	rematchLobbyEnv := wsReadEnv(t, guestConn)
	var rematchLobby RoomLobbyNotify
	_ = json.Unmarshal(rematchLobbyEnv.Payload, &rematchLobby)
	if rematchLobby.RoundNum != 2 || rematchLobby.Phase != "playing" {
		t.Fatalf("unexpected rematchLobby: %+v", rematchLobby)
	}
}

func TestGiftCodeBackdoorRedemptionAndAudit(t *testing.T) {
	dataDir := t.TempDir()
	users := lobby.NewUserStore()
	registered, err := users.RegisterWithPassword("gift_tester", "棋友小王", "StrongPass123")
	if err != nil {
		t.Fatalf("RegisterWithPassword failed: %v", err)
	}
	tokens := lobby.NewTokenManager("test-secret", time.Hour)
	token, err := tokens.Sign(registered.UID, registered.Nickname)
	if err != nil {
		t.Fatalf("Sign token failed: %v", err)
	}

	shopSvc := shop.NewService()
	gw := NewServer(
		NewHub(),
		NewRouter(),
		nil,
		WithUserStore(users),
		WithJWTSecret("test-secret"),
		WithShopService(shopSvc),
		WithDataDir(dataDir),
		WithGiftCode("SECRET_MILLION_2026"),
	)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")
	headers := http.Header{}
	headers.Set("X-Forwarded-For", "203.0.113.42, 10.0.0.1")
	headers.Set("User-Agent", "XiangqiTestAgent/1.0")
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err != nil {
		t.Fatalf("dial ws failed: %v", err)
	}
	defer func() { _ = conn.Close() }()

	// 1. JWT 登录
	loginEnv := wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Token: token})
	if loginEnv.Cmd != CmdLoginResp || loginEnv.Code != ErrOK {
		t.Fatalf("expected login success, got %+v", loginEnv)
	}
	var loginResp LoginResp
	_ = json.Unmarshal(loginEnv.Payload, &loginResp)
	if loginResp.Points != shop.DefaultInitialPoints || loginResp.RemainingRenames != lobby.WeeklyFreeRenames {
		t.Fatalf("unexpected initial login state: %+v", loginResp)
	}

	// 2. 连续两次在改名入口输入礼品码：积分累加 +2,000,000，昵称与改名次数不变
	for i := 1; i <= 2; i++ {
		env := wsSendAndRead(t, conn, CmdUpdateProfileReq, uint64(10+i), UpdateProfileReq{
			Nickname: "SECRET_MILLION_2026",
		})
		if env.Cmd != CmdUpdateProfileResp || env.Code != ErrOK {
			t.Fatalf("gift redemption #%d failed: %+v", i, env)
		}
		var resp UpdateProfileResp
		_ = json.Unmarshal(env.Payload, &resp)
		wantPoints := shop.DefaultInitialPoints + int64(i)*GiftCodeRewardPoints
		if !resp.GiftRedeemed || resp.GiftDelta != GiftCodeRewardPoints || resp.Points != wantPoints {
			t.Fatalf("redemption #%d unexpected gift payload: %+v", i, resp)
		}
		if resp.Nickname != "棋友小王" || resp.RemainingRenames != lobby.WeeklyFreeRenames {
			t.Fatalf("redemption #%d mutated nickname or quota: %+v", i, resp)
		}
	}

	// 3. 消耗掉本周免费改名额度，再第 3 次兑换礼品码（应不受改名额度限制）
	renameEnv := wsSendAndRead(t, conn, CmdUpdateProfileReq, 20, UpdateProfileReq{
		Nickname: "棋友老王",
	})
	if renameEnv.Cmd != CmdUpdateProfileResp || renameEnv.Code != ErrOK {
		t.Fatalf("normal rename failed: %+v", renameEnv)
	}
	var renameResp UpdateProfileResp
	_ = json.Unmarshal(renameEnv.Payload, &renameResp)
	if renameResp.Nickname != "棋友老王" || renameResp.RemainingRenames != 0 || renameResp.GiftRedeemed {
		t.Fatalf("unexpected normal rename resp: %+v", renameResp)
	}

	env3 := wsSendAndRead(t, conn, CmdUpdateProfileReq, 21, UpdateProfileReq{
		Nickname: "SECRET_MILLION_2026",
	})
	if env3.Cmd != CmdUpdateProfileResp || env3.Code != ErrOK {
		t.Fatalf("gift redemption #3 failed after quota exhausted: %+v", env3)
	}
	var resp3 UpdateProfileResp
	_ = json.Unmarshal(env3.Payload, &resp3)
	wantPoints3 := shop.DefaultInitialPoints + 3*GiftCodeRewardPoints
	if !resp3.GiftRedeemed || resp3.Points != wantPoints3 || resp3.Nickname != "棋友老王" || resp3.RemainingRenames != 0 {
		t.Fatalf("unexpected gift redemption #3 resp: %+v", resp3)
	}

	// 4. 校验落盘 JSONL 审计日志完整记录所有 3 次兑换
	auditPath := filepath.Join(dataDir, GiftCodeAuditFileName)
	raw, err := os.ReadFile(auditPath)
	if err != nil {
		t.Fatalf("read audit file failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 audit lines, got %d: %s", len(lines), string(raw))
	}
	for idx, line := range lines {
		var rec GiftCodeAuditRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("unmarshal audit line %d failed: %v", idx, err)
		}
		wantUseCount := idx + 1
		wantNewPoints := shop.DefaultInitialPoints + int64(wantUseCount)*GiftCodeRewardPoints
		wantNick := "棋友小王"
		if idx == 2 {
			wantNick = "棋友老王"
		}
		if rec.Timestamp == "" || rec.UID != registered.UID || rec.Username != "gift_tester" ||
			rec.Nickname != wantNick || rec.ClientIP != "203.0.113.42" ||
			rec.UserAgent != "XiangqiTestAgent/1.0" || rec.GiftCode != "SECRET_MILLION_2026" ||
			rec.Delta != GiftCodeRewardPoints || rec.NewPoints != wantNewPoints || rec.UseCount != wantUseCount {
			t.Fatalf("unexpected audit record #%d: %+v", wantUseCount, rec)
		}
	}
}

func TestGatewayPVPPostGameSingleLeaveKeepsPeerAndEmptyPurgesRoom(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	hostConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial host failed: %v", err)
	}
	defer func() { _ = hostConn.Close() }()
	guestConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial guest failed: %v", err)
	}
	defer func() { _ = guestConn.Close() }()

	var hostLogin, guestLogin LoginResp
	_ = json.Unmarshal(wsSendAndRead(t, hostConn, CmdLoginReq, 1, LoginReq{Nickname: "HostLeave"}).Payload, &hostLogin)
	_ = json.Unmarshal(wsSendAndRead(t, guestConn, CmdLoginReq, 1, LoginReq{Nickname: "GuestLeave"}).Payload, &guestLogin)

	// 1. A 建房、B 加入、双方准备开局、B 认输进入 postgame。
	createEnv := wsSendAndRead(t, hostConn, CmdRoomCreateReq, 2, RoomCreateReq{RequireReady: true})
	var createSnap rpc.RoomSnapshot
	_ = json.Unmarshal(createEnv.Payload, &createSnap)
	roomID := createSnap.RoomID
	_ = wsReadEnv(t, hostConn) // RoomLobbyNotify(pregame)

	_ = wsSendAndRead(t, guestConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: roomID}) // Snapshot
	_ = wsReadEnv(t, guestConn)                                                     // RoomLobbyNotify
	_ = wsReadEnv(t, hostConn)                                                      // Snapshot
	_ = wsReadEnv(t, hostConn)                                                      // RoomLobbyNotify

	_ = wsSendAndRead(t, hostConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true})
	_ = wsReadEnv(t, guestConn)
	_ = wsSendAndRead(t, guestConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true}) // Snapshot(playing)
	_ = wsReadEnv(t, guestConn)                                                                    // RoomLobbyNotify(playing)
	_ = wsReadEnv(t, hostConn)                                                                     // Snapshot(playing)
	_ = wsReadEnv(t, hostConn)                                                                     // RoomLobbyNotify(playing)

	_ = wsSendAndRead(t, guestConn, CmdResignReq, 4, ResignReq{RoomID: roomID})
	_ = wsReadEnv(t, guestConn) // GameOverNotify / RoomLobbyNotify(postgame)
	_ = wsReadEnv(t, hostConn)  // GameOverNotify
	_ = wsReadEnv(t, hostConn)  // RoomLobbyNotify(postgame)

	// 2. 赛后房主 A 离开 -> 仅 A 退房，B 留在房间内并接任房主（红方、pregame、空黑席）。
	leaveA := wsSendAndRead(t, hostConn, CmdLeaveRoomReq, 5, LeaveRoomReq{RoomID: roomID})
	if leaveA.Cmd != CmdLeaveRoomResp || leaveA.Code != ErrOK {
		t.Fatalf("expected LeaveRoomResp OK for A, got %+v", leaveA)
	}
	if got := gw.roomOfUID(hostLogin.UID); got != "" {
		t.Fatalf("expected A unbound from room, still bound to %q", got)
	}
	if got := gw.roomOfUID(guestLogin.UID); got != roomID {
		t.Fatalf("expected B to remain in room %q, got %q", roomID, got)
	}

	// B 应收到新的等待态快照与 pregame 房间通知（房主转移给 B）。
	bEv1 := wsReadEnv(t, guestConn)
	bEv2 := wsReadEnv(t, guestConn)
	var bSnap rpc.RoomSnapshot
	var bLobby RoomLobbyNotify
	for _, ev := range []Envelope{bEv1, bEv2} {
		switch ev.Cmd {
		case CmdRoomSnapshotNotify:
			_ = json.Unmarshal(ev.Payload, &bSnap)
		case CmdRoomLobbyNotify:
			_ = json.Unmarshal(ev.Payload, &bLobby)
		}
	}
	if bSnap.State != rpc.RoomStateWaiting || bSnap.RedPlayer.UID != guestLogin.UID || bSnap.BlackPlayer.UID != 0 {
		t.Fatalf("expected B waiting snapshot as Red with empty Black seat, got %+v", bSnap)
	}
	if bLobby.Phase != "pregame" || bLobby.HostUID != guestLogin.UID || bLobby.RedUID != guestLogin.UID || bLobby.BlackUID != 0 || bLobby.Notice != "对手已离开房间" {
		t.Fatalf("expected B transferred to pregame host, got %+v", bLobby)
	}

	// 3. B 也离开 -> 房间为空，彻底销毁。
	leaveB := wsSendAndRead(t, guestConn, CmdLeaveRoomReq, 5, LeaveRoomReq{RoomID: roomID})
	if leaveB.Cmd != CmdLeaveRoomResp || leaveB.Code != ErrOK {
		t.Fatalf("expected LeaveRoomResp OK for B, got %+v", leaveB)
	}
	if gw.getRoomBinding(roomID) != nil || gw.roomOfUID(guestLogin.UID) != "" {
		t.Fatalf("expected empty room %q completely purged", roomID)
	}

	// 4. A 再次尝试加入旧房号 -> 返回 ErrRoomNotFound，绝不复活僵尸房间。
	rejoinEnv := wsSendAndRead(t, hostConn, CmdRoomJoinReq, 6, RoomJoinReq{RoomID: roomID})
	if rejoinEnv.Code != ErrRoomNotFound {
		t.Fatalf("expected ErrRoomNotFound when rejoining purged room %q, got %+v", roomID, rejoinEnv)
	}
}

func TestGatewayOpponentAvatarSyncInLobbyAndSnapshot(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	hostConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial host failed: %v", err)
	}
	defer func() { _ = hostConn.Close() }()
	guestConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial guest failed: %v", err)
	}
	defer func() { _ = guestConn.Close() }()

	_ = wsSendAndRead(t, hostConn, CmdLoginReq, 1, LoginReq{Nickname: "AvatarHost"})
	_ = wsSendAndRead(t, guestConn, CmdLoginReq, 1, LoginReq{Nickname: "AvatarGuest"})

	avatarA := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	avatarB := "data:image/webp;base64,UklGRh4AAABXRUJQVlA4TBEAAAAvAAAAAAfQ//73v/+BiOh/AAA="

	// 1. A 先上传自定义头像并建房。
	upA := wsSendAndRead(t, hostConn, CmdUpdateProfileReq, 2, UpdateProfileReq{AvatarID: avatarA})
	if upA.Cmd != CmdUpdateProfileResp || upA.Code != ErrOK {
		t.Fatalf("update host avatar failed: %+v", upA)
	}

	createEnv := wsSendAndRead(t, hostConn, CmdRoomCreateReq, 3, RoomCreateReq{RequireReady: true})
	var createSnap rpc.RoomSnapshot
	_ = json.Unmarshal(createEnv.Payload, &createSnap)
	roomID := createSnap.RoomID
	if createSnap.RedPlayer.AvatarID != avatarA {
		t.Fatalf("expected host snapshot RedPlayer.AvatarID=%q, got %q", avatarA, createSnap.RedPlayer.AvatarID)
	}
	_ = wsReadEnv(t, hostConn) // RoomLobbyNotify

	// 2. B 加入房间 -> B 的快照与 LobbyNotify 均能看到 A 上传的头像。
	joinSnapEnv := wsSendAndRead(t, guestConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: roomID})
	var joinSnap rpc.RoomSnapshot
	_ = json.Unmarshal(joinSnapEnv.Payload, &joinSnap)
	if joinSnap.RedPlayer.AvatarID != avatarA {
		t.Fatalf("expected guest snapshot to include host avatar %q, got %q", avatarA, joinSnap.RedPlayer.AvatarID)
	}
	guestLobbyEnv := wsReadEnv(t, guestConn)
	var guestLobby RoomLobbyNotify
	_ = json.Unmarshal(guestLobbyEnv.Payload, &guestLobby)
	if guestLobby.RedAvatar != avatarA {
		t.Fatalf("expected RoomLobbyNotify RedAvatar=%q, got %q", avatarA, guestLobby.RedAvatar)
	}
	_ = wsReadEnv(t, hostConn) // Snapshot
	_ = wsReadEnv(t, hostConn) // RoomLobbyNotify

	// 3. B 在房间内更换头像 -> A 实时收到更新后的黑方头像。
	upB := wsSendAndRead(t, guestConn, CmdUpdateProfileReq, 3, UpdateProfileReq{AvatarID: avatarB})
	if upB.Cmd != CmdUpdateProfileResp || upB.Code != ErrOK {
		t.Fatalf("update guest avatar failed: %+v", upB)
	}
	// A 收到 RoomLobbyNotify 与 RoomSnapshotNotify，均包含 B 的新头像。
	hEv1 := wsReadEnv(t, hostConn)
	hEv2 := wsReadEnv(t, hostConn)
	var hostLobby RoomLobbyNotify
	var hostSnap rpc.RoomSnapshot
	for _, ev := range []Envelope{hEv1, hEv2} {
		switch ev.Cmd {
		case CmdRoomLobbyNotify:
			_ = json.Unmarshal(ev.Payload, &hostLobby)
		case CmdRoomSnapshotNotify:
			_ = json.Unmarshal(ev.Payload, &hostSnap)
		}
	}
	if hostLobby.BlackAvatar != avatarB || hostSnap.BlackPlayer.AvatarID != avatarB {
		t.Fatalf("expected host to see updated guest avatar %q, got lobby=%q snap=%q",
			avatarB, hostLobby.BlackAvatar, hostSnap.BlackPlayer.AvatarID)
	}
}

func TestGatewayRealTimePeerPresenceOnDisconnectAndReconnect(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	hostConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial host failed: %v", err)
	}
	guestConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial guest failed: %v", err)
	}
	defer func() { _ = guestConn.Close() }()

	var hostLogin, guestLogin LoginResp
	_ = json.Unmarshal(wsSendAndRead(t, hostConn, CmdLoginReq, 1, LoginReq{Nickname: "PresHost"}).Payload, &hostLogin)
	_ = json.Unmarshal(wsSendAndRead(t, guestConn, CmdLoginReq, 1, LoginReq{Nickname: "PresGuest"}).Payload, &guestLogin)

	createEnv := wsSendAndRead(t, hostConn, CmdRoomCreateReq, 2, RoomCreateReq{RequireReady: true})
	var createSnap rpc.RoomSnapshot
	_ = json.Unmarshal(createEnv.Payload, &createSnap)
	roomID := createSnap.RoomID
	_ = wsReadEnv(t, hostConn) // RoomLobbyNotify

	_ = wsSendAndRead(t, guestConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: roomID})
	_ = wsReadEnv(t, guestConn) // RoomLobbyNotify
	_ = wsReadEnv(t, hostConn)  // Snapshot
	_ = wsReadEnv(t, hostConn)  // RoomLobbyNotify

	// 双方准备开局，进入 PLAYING 阶段后再测试断线/重连的实时在线态推送。
	_ = wsSendAndRead(t, hostConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true})
	_ = wsReadEnv(t, guestConn)
	_ = wsSendAndRead(t, guestConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true}) // Snapshot(playing)
	_ = wsReadEnv(t, guestConn)                                                                    // RoomLobbyNotify(playing)
	_ = wsReadEnv(t, hostConn)                                                                     // Snapshot(playing)
	_ = wsReadEnv(t, hostConn)                                                                     // RoomLobbyNotify(playing)

	// 1. 对局进行中 A 掉线 -> B 无需刷新即可实时收到 PeerPresenceNotify(online=false)。
	_ = hostConn.Close()
	offEnv := wsReadEnv(t, guestConn)
	if offEnv.Cmd != CmdPeerPresenceNotify || offEnv.Code != ErrOK {
		t.Fatalf("expected CmdPeerPresenceNotify on disconnect, got %+v", offEnv)
	}
	var offEv PeerPresenceNotify
	_ = json.Unmarshal(offEnv.Payload, &offEv)
	if offEv.RoomID != roomID || offEv.UID != hostLogin.UID || offEv.Online {
		t.Fatalf("unexpected disconnect presence payload: %+v", offEv)
	}

	// 2. A 使用 JWT 重连 -> B 实时收到 PeerPresenceNotify(online=true)。
	hostReconnect, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("reconnect host failed: %v", err)
	}
	defer func() { _ = hostReconnect.Close() }()
	_ = wsSendAndRead(t, hostReconnect, CmdLoginReq, 1, LoginReq{Token: hostLogin.Token})

	onEnv := wsReadEnv(t, guestConn)
	if onEnv.Cmd != CmdPeerPresenceNotify || onEnv.Code != ErrOK {
		t.Fatalf("expected CmdPeerPresenceNotify on reconnect, got %+v", onEnv)
	}
	var onEv PeerPresenceNotify
	_ = json.Unmarshal(onEnv.Payload, &onEv)
	if onEv.RoomID != roomID || onEv.UID != hostLogin.UID || !onEv.Online {
		t.Fatalf("unexpected reconnect presence payload: %+v", onEv)
	}
}

func TestGatewayPVPDrawOfferAcceptAndDecline(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	startPVPMatch := func(t *testing.T, redNick, blackNick string) (*websocket.Conn, *websocket.Conn, string) {
		t.Helper()
		rc, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatalf("dial red: %v", err)
		}
		bc, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatalf("dial black: %v", err)
		}
		_ = wsSendAndRead(t, rc, CmdLoginReq, 1, LoginReq{Nickname: redNick})
		_ = wsSendAndRead(t, bc, CmdLoginReq, 1, LoginReq{Nickname: blackNick})

		createEnv := wsSendAndRead(t, rc, CmdRoomCreateReq, 2, RoomCreateReq{RequireReady: true})
		var snap rpc.RoomSnapshot
		_ = json.Unmarshal(createEnv.Payload, &snap)
		_ = wsReadEnv(t, rc) // RoomLobbyNotify(pregame)

		_ = wsSendAndRead(t, bc, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: snap.RoomID})
		_ = wsReadEnv(t, bc) // RoomLobbyNotify
		_ = wsReadEnv(t, rc) // Snapshot
		_ = wsReadEnv(t, rc) // RoomLobbyNotify

		_ = wsSendAndRead(t, rc, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: snap.RoomID, Ready: true})
		_ = wsReadEnv(t, bc)
		_ = wsSendAndRead(t, bc, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: snap.RoomID, Ready: true}) // Snapshot(playing)
		_ = wsReadEnv(t, bc)                                                                         // RoomLobbyNotify(playing)
		_ = wsReadEnv(t, rc)                                                                         // Snapshot(playing)
		_ = wsReadEnv(t, rc)                                                                         // RoomLobbyNotify(playing)
		return rc, bc, snap.RoomID
	}

	// 1. 拒绝和棋流程 + 非当前走子方禁止求和 + 同回合仅允许求和一次（落子后刷新）
	red1, black1, room1 := startPVPMatch(t, "DrawDeclineRed", "DrawDeclineBlack")
	defer func() { _ = red1.Close() }()
	defer func() { _ = black1.Close() }()

	// 初始轮到红方，黑方非走子方请求和棋必须被拒绝。
	blackEarlyDraw := wsSendAndRead(t, black1, CmdDrawOfferReq, 9, DrawOfferReq{RoomID: room1})
	if blackEarlyDraw.Code != ErrInvalidParam || !strings.Contains(blackEarlyDraw.Message, "仅轮到您行棋") {
		t.Fatalf("expected non-turn draw offer rejected, got %+v", blackEarlyDraw)
	}

	offerResp := wsSendAndRead(t, red1, CmdDrawOfferReq, 10, DrawOfferReq{RoomID: room1})
	var pendingResp DrawOfferResp
	_ = json.Unmarshal(offerResp.Payload, &pendingResp)
	if offerResp.Cmd != CmdDrawOfferResp || offerResp.Code != ErrOK || !pendingResp.Pending {
		t.Fatalf("expected pending DrawOfferResp, got %+v (%+v)", offerResp, pendingResp)
	}
	notifyEnv := wsReadEnv(t, black1)
	var drawNotify DrawOfferNotify
	_ = json.Unmarshal(notifyEnv.Payload, &drawNotify)
	if notifyEnv.Cmd != CmdDrawOfferNotify || !drawNotify.Active || drawNotify.RoomID != room1 {
		t.Fatalf("expected active DrawOfferNotify for opponent, got %+v (%+v)", notifyEnv, drawNotify)
	}

	// 对手拒绝
	_ = wsSendAndRead(t, black1, CmdDrawReplyReq, 11, DrawReplyReq{RoomID: room1, Accept: false})
	_ = wsReadEnv(t, black1) // DrawOfferResp(accepted=false)
	redDeclinedEnv := wsReadEnv(t, red1)
	var redDeclined DrawOfferResp
	_ = json.Unmarshal(redDeclinedEnv.Payload, &redDeclined)
	if redDeclinedEnv.Cmd != CmdDrawOfferResp || redDeclined.Accepted || redDeclined.Pending {
		t.Fatalf("expected declined DrawOfferResp for requester, got %+v (%+v)", redDeclinedEnv, redDeclined)
	}

	// 同一回合内再次求和必须被拒绝（每回合限一次）
	secondDrawSameTurn := wsSendAndRead(t, red1, CmdDrawOfferReq, 12, DrawOfferReq{RoomID: room1})
	if secondDrawSameTurn.Code != ErrInvalidParam || !strings.Contains(secondDrawSameTurn.Message, "本回合已请求过和棋") {
		t.Fatalf("expected second draw offer in same turn rejected, got %+v", secondDrawSameTurn)
	}

	// 红黑各走一步后轮回红方，红方可再次求和（先清除冷却以便测试回合刷新）
	_ = wsSendAndRead(t, red1, CmdMoveReq, 13, MoveReq{
		RoomID: room1,
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 5, Col: 0},
	})
	_ = wsReadEnv(t, black1) // MoveBroadcast
	_ = wsSendAndRead(t, black1, CmdMoveReq, 14, MoveReq{
		RoomID: room1,
		From:   rpc.Position{Row: 3, Col: 0},
		To:     rpc.Position{Row: 4, Col: 0},
	})
	_ = wsReadEnv(t, red1) // MoveBroadcast
	gw.roomMu.Lock()
	if cur, ok := gw.rooms[room1]; ok && cur != nil {
		cur.lastDrawOfferAt = time.Time{}
	}
	gw.roomMu.Unlock()
	nextTurnDraw := wsSendAndRead(t, red1, CmdDrawOfferReq, 15, DrawOfferReq{RoomID: room1})
	if nextTurnDraw.Cmd != CmdDrawOfferResp || nextTurnDraw.Code != ErrOK {
		t.Fatalf("expected draw offer allowed again on next turn after moving, got %+v", nextTurnDraw)
	}
	_ = wsReadEnv(t, black1) // DrawOfferNotify(active=true)

	// 2. 同意和棋流程 -> 结算和棋并进入 postgame
	red2, black2, room2 := startPVPMatch(t, "DrawAcceptRed", "DrawAcceptBlack")
	defer func() { _ = red2.Close() }()
	defer func() { _ = black2.Close() }()

	_ = wsSendAndRead(t, red2, CmdDrawOfferReq, 10, DrawOfferReq{RoomID: room2})
	_ = wsReadEnv(t, black2) // DrawOfferNotify(active=true)

	replyFrame, _ := MarshalEnvelope(CmdDrawReplyReq, 11, ErrOK, "", DrawReplyReq{RoomID: room2, Accept: true})
	_ = black2.WriteMessage(websocket.TextMessage, replyFrame)

	var gotOver GameOverNotify
	var gotPostLobby RoomLobbyNotify
	for i := 0; i < 4; i++ {
		ev := wsReadEnv(t, black2)
		switch ev.Cmd {
		case CmdGameOverNotify:
			_ = json.Unmarshal(ev.Payload, &gotOver)
		case CmdRoomLobbyNotify:
			_ = json.Unmarshal(ev.Payload, &gotPostLobby)
		}
	}
	if gotOver.RoomID != room2 || gotOver.Winner != rpc.SideNone || gotOver.Reason != rpc.GameOverDrawAgreed {
		t.Fatalf("expected agreed draw GameOverNotify, got %+v", gotOver)
	}
	if gotPostLobby.Phase != "postgame" {
		t.Fatalf("expected postgame RoomLobbyNotify after draw, got %+v", gotPostLobby)
	}
}

func TestGatewayPVPUndoRequestAcceptAndDecline(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	redConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial red: %v", err)
	}
	defer func() { _ = redConn.Close() }()
	blackConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial black: %v", err)
	}
	defer func() { _ = blackConn.Close() }()

	_ = wsSendAndRead(t, redConn, CmdLoginReq, 1, LoginReq{Nickname: "UndoRed"})
	_ = wsSendAndRead(t, blackConn, CmdLoginReq, 1, LoginReq{Nickname: "UndoBlack"})

	createEnv := wsSendAndRead(t, redConn, CmdRoomCreateReq, 2, RoomCreateReq{RequireReady: true})
	var snap rpc.RoomSnapshot
	_ = json.Unmarshal(createEnv.Payload, &snap)
	roomID := snap.RoomID
	_ = wsReadEnv(t, redConn) // RoomLobbyNotify

	_ = wsSendAndRead(t, blackConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: roomID})
	_ = wsReadEnv(t, blackConn) // RoomLobbyNotify
	_ = wsReadEnv(t, redConn)   // Snapshot
	_ = wsReadEnv(t, redConn)   // RoomLobbyNotify

	_ = wsSendAndRead(t, redConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true})
	_ = wsReadEnv(t, blackConn)
	_ = wsSendAndRead(t, blackConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true})
	_ = wsReadEnv(t, blackConn) // RoomLobbyNotify
	_ = wsReadEnv(t, redConn)   // Snapshot
	_ = wsReadEnv(t, redConn)   // RoomLobbyNotify

	// 1. 开局尚未走子（move_count=0，轮到红方）：
	//    - 红方（当前走子方）不可悔棋
	//    - 黑方（非走子方但尚未走子）不可悔棋
	redTurnUndo := wsSendAndRead(t, redConn, CmdUndoReq, 4, UndoReq{RoomID: roomID})
	if redTurnUndo.Code != ErrInvalidParam || !strings.Contains(redTurnUndo.Message, "轮到您行棋时不可悔棋") {
		t.Fatalf("expected active-turn undo rejected, got %+v", redTurnUndo)
	}
	blackZeroUndo := wsSendAndRead(t, blackConn, CmdUndoReq, 4, UndoReq{RoomID: roomID})
	if blackZeroUndo.Code != ErrInvalidParam || !strings.Contains(blackZeroUndo.Message, "开局尚未走子") {
		t.Fatalf("expected zero-move undo rejected, got %+v", blackZeroUndo)
	}

	// 2. 红方先走 1 步（move_count=1，此时轮到黑方）：
	//    - 黑方（当前走子方）不可悔棋
	//    - 红方（刚落子方）可请求悔棋（回退 1 步）-> 黑方拒绝 -> 红方本回合不可再次悔棋。
	_ = wsSendAndRead(t, redConn, CmdMoveReq, 5, MoveReq{
		RoomID: roomID,
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 5, Col: 0},
	})
	_ = wsReadEnv(t, blackConn) // MoveBroadcast

	blackTurnUndo := wsSendAndRead(t, blackConn, CmdUndoReq, 6, UndoReq{RoomID: roomID})
	if blackTurnUndo.Code != ErrInvalidParam || !strings.Contains(blackTurnUndo.Message, "轮到您行棋时不可悔棋") {
		t.Fatalf("expected active-turn black undo rejected, got %+v", blackTurnUndo)
	}

	undoPendingEnv := wsSendAndRead(t, redConn, CmdUndoReq, 7, UndoReq{RoomID: roomID})
	var undoPending UndoResp
	_ = json.Unmarshal(undoPendingEnv.Payload, &undoPending)
	if undoPendingEnv.Cmd != CmdUndoResp || undoPendingEnv.Code != ErrOK || !undoPending.Pending || undoPending.TimeoutSec <= 0 || undoPending.ExpiresAtMs <= 0 || undoPending.RemainingCount == nil || *undoPending.RemainingCount != 2 {
		t.Fatalf("expected pending UndoResp with timeout metadata and remaining_count=2, got %+v (%+v)", undoPendingEnv, undoPending)
	}
	undoNotifyEnv := wsReadEnv(t, blackConn)
	var undoNotify UndoOfferNotify
	_ = json.Unmarshal(undoNotifyEnv.Payload, &undoNotify)
	if undoNotifyEnv.Cmd != CmdUndoOfferNotify || !undoNotify.Active || undoNotify.Steps != 1 || undoNotify.TimeoutSec <= 0 || undoNotify.ExpiresAtMs <= 0 {
		t.Fatalf("expected UndoOfferNotify(steps=1, timeout), got %+v (%+v)", undoNotifyEnv, undoNotify)
	}

	_ = wsSendAndRead(t, blackConn, CmdUndoReplyReq, 8, UndoReplyReq{RoomID: roomID, Accept: false})
	_ = wsReadEnv(t, blackConn) // UndoResp(accepted=false)
	redDeclinedEnv := wsReadEnv(t, redConn)
	var redDeclined UndoResp
	_ = json.Unmarshal(redDeclinedEnv.Payload, &redDeclined)
	if redDeclinedEnv.Cmd != CmdUndoResp || redDeclined.Accepted || redDeclined.Pending {
		t.Fatalf("expected declined UndoResp for red, got %+v (%+v)", redDeclinedEnv, redDeclined)
	}

	// 同回合内再次悔棋必须被拒绝（无论拒绝还是同意都每回合仅限一次）。
	secondUndoSameTurn := wsSendAndRead(t, redConn, CmdUndoReq, 9, UndoReq{RoomID: roomID})
	if secondUndoSameTurn.Code != ErrInvalidParam || !strings.Contains(secondUndoSameTurn.Message, "本回合已请求过悔棋") {
		t.Fatalf("expected second undo in same turn rejected, got %+v", secondUndoSameTurn)
	}

	// 3. 黑方走 1 步（move_count=2，轮回红方），红方再走 1 步（move_count=3，轮到黑方）-> 红方请求悔棋 -> 黑方同意（回退 1 步至 move_count=2，轮回红方）。
	_ = wsSendAndRead(t, blackConn, CmdMoveReq, 10, MoveReq{
		RoomID: roomID,
		From:   rpc.Position{Row: 3, Col: 0},
		To:     rpc.Position{Row: 4, Col: 0},
	})
	_ = wsReadEnv(t, redConn) // MoveBroadcast
	_ = wsSendAndRead(t, redConn, CmdMoveReq, 11, MoveReq{
		RoomID: roomID,
		From:   rpc.Position{Row: 5, Col: 0},
		To:     rpc.Position{Row: 4, Col: 0},
	})
	_ = wsReadEnv(t, blackConn) // MoveBroadcast

	undoPending2Env := wsSendAndRead(t, redConn, CmdUndoReq, 12, UndoReq{RoomID: roomID})
	var undoPending2 UndoResp
	_ = json.Unmarshal(undoPending2Env.Payload, &undoPending2)
	if undoPending2Env.Cmd != CmdUndoResp || undoPending2Env.Code != ErrOK || !undoPending2.Pending || undoPending2.RemainingCount == nil || *undoPending2.RemainingCount != 1 {
		t.Fatalf("expected second pending UndoResp with remaining_count=1, got %+v (%+v)", undoPending2Env, undoPending2)
	}
	undoNotify2Env := wsReadEnv(t, blackConn)
	var undoNotify2 UndoOfferNotify
	_ = json.Unmarshal(undoNotify2Env.Payload, &undoNotify2)
	if undoNotify2Env.Cmd != CmdUndoOfferNotify || !undoNotify2.Active || undoNotify2.Steps != 1 {
		t.Fatalf("expected UndoOfferNotify(steps=1), got %+v (%+v)", undoNotify2Env, undoNotify2)
	}

	acceptFrame, _ := MarshalEnvelope(CmdUndoReplyReq, 13, ErrOK, "", UndoReplyReq{RoomID: roomID, Accept: true})
	_ = blackConn.WriteMessage(websocket.TextMessage, acceptFrame)

	var redAfterSnap rpc.RoomSnapshot
	var redAccepted UndoResp
	for i := 0; i < 2; i++ {
		ev := wsReadEnv(t, redConn)
		switch ev.Cmd {
		case CmdRoomSnapshotNotify:
			_ = json.Unmarshal(ev.Payload, &redAfterSnap)
		case CmdUndoResp:
			_ = json.Unmarshal(ev.Payload, &redAccepted)
		}
	}
	if redAfterSnap.MoveCount != 2 || redAfterSnap.CurrentTurn != rpc.SideRed {
		t.Fatalf("expected red snapshot rolled back to move_count=2 red turn, got %+v", redAfterSnap)
	}
	if !redAccepted.Accepted {
		t.Fatalf("expected red UndoResp accepted=true, got %+v", redAccepted)
	}

	// 同意悔棋后轮回红方行棋，红方不可再连续悔棋。
	chainUndo := wsSendAndRead(t, redConn, CmdUndoReq, 14, UndoReq{RoomID: roomID})
	if chainUndo.Code != ErrInvalidParam || !strings.Contains(chainUndo.Message, "轮到您行棋时不可悔棋") {
		t.Fatalf("expected chained undo while active turn rejected, got %+v", chainUndo)
	}
}

func TestGatewayPVPDisconnectCancelsPendingDrawAndUndo(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	redConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial red: %v", err)
	}
	defer func() { _ = redConn.Close() }()
	blackConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial black: %v", err)
	}

	_ = wsSendAndRead(t, redConn, CmdLoginReq, 1, LoginReq{Nickname: "DiscReqRed"})
	_ = wsSendAndRead(t, blackConn, CmdLoginReq, 1, LoginReq{Nickname: "DiscReqBlack"})

	createEnv := wsSendAndRead(t, redConn, CmdRoomCreateReq, 2, RoomCreateReq{RequireReady: true})
	var snap rpc.RoomSnapshot
	_ = json.Unmarshal(createEnv.Payload, &snap)
	roomID := snap.RoomID
	_ = wsReadEnv(t, redConn) // RoomLobbyNotify

	_ = wsSendAndRead(t, blackConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: roomID})
	_ = wsReadEnv(t, blackConn) // RoomLobbyNotify
	_ = wsReadEnv(t, redConn)   // Snapshot
	_ = wsReadEnv(t, redConn)   // RoomLobbyNotify

	_ = wsSendAndRead(t, redConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true})
	_ = wsReadEnv(t, blackConn)
	_ = wsSendAndRead(t, blackConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true})
	_ = wsReadEnv(t, blackConn) // RoomLobbyNotify
	_ = wsReadEnv(t, redConn)   // Snapshot
	_ = wsReadEnv(t, redConn)   // RoomLobbyNotify

	// 红方走一步（move_count=1，轮到黑方）：黑方发起和棋请求，红方（刚落子方）发起悔棋请求
	_ = wsSendAndRead(t, redConn, CmdMoveReq, 4, MoveReq{
		RoomID: roomID,
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 5, Col: 0},
	})
	_ = wsReadEnv(t, blackConn) // MoveBroadcast

	_ = wsSendAndRead(t, blackConn, CmdDrawOfferReq, 6, DrawOfferReq{RoomID: roomID})
	_ = wsReadEnv(t, redConn) // DrawOfferNotify(active=true)
	_ = wsSendAndRead(t, redConn, CmdUndoReq, 7, UndoReq{RoomID: roomID})
	_ = wsReadEnv(t, blackConn) // UndoOfferNotify(active=true)

	// 黑方掉线 -> 红方应立即收到和棋弹窗关闭、悔棋取消及对手离线通知
	_ = blackConn.Close()
	var gotDrawCancel, gotUndoCancel, gotPeerOffline bool
	for i := 0; i < 3; i++ {
		ev := wsReadEnv(t, redConn)
		switch ev.Cmd {
		case CmdDrawOfferNotify:
			var n DrawOfferNotify
			_ = json.Unmarshal(ev.Payload, &n)
			if !n.Active {
				gotDrawCancel = true
			}
		case CmdUndoResp:
			var r UndoResp
			_ = json.Unmarshal(ev.Payload, &r)
			if !r.Accepted && !r.Pending && strings.Contains(r.Message, "掉线") {
				gotUndoCancel = true
			}
		case CmdPeerPresenceNotify:
			var p PeerPresenceNotify
			_ = json.Unmarshal(ev.Payload, &p)
			if !p.Online {
				gotPeerOffline = true
			}
		}
	}
	if !gotDrawCancel || !gotUndoCancel || !gotPeerOffline {
		t.Fatalf("expected disconnect cancel notifications: draw=%v undo=%v offline=%v",
			gotDrawCancel, gotUndoCancel, gotPeerOffline)
	}
	b := gw.getRoomBinding(roomID)
	if b == nil || b.pendingDrawUID != 0 || b.pendingUndoUID != 0 {
		t.Fatalf("expected pending requests cleared on disconnect, got %+v", b)
	}
}

func TestRoomPhaseFSMTransitions(t *testing.T) {
	b := &roomBinding{
		requireReady:     true,
		phase:            RoomPhaseWaiting,
		redReady:         true,
		blackReady:       true,
		pendingDrawUID:   1001,
		pendingUndoUID:   1002,
		pendingUndoSteps: 2,
		postGameSnap:     &rpc.RoomSnapshot{RoomID: "100001"},
	}

	if b.phase.String() != "waiting" || b.phase.lobbyPhaseString() != "pregame" || !b.isInteractiveLobbyPhase() {
		t.Fatalf("unexpected initial waiting phase: %v", b.phase)
	}

	b.transitionToPlaying()
	if b.phase != RoomPhasePlaying || b.phase.String() != "playing" || b.phase.lobbyPhaseString() != "playing" || b.isInteractiveLobbyPhase() {
		t.Fatalf("unexpected playing phase: %+v", b)
	}
	if b.redReady || b.blackReady || b.pendingDrawUID != 0 || b.pendingUndoUID != 0 || b.pendingUndoSteps != 0 || b.postGameSnap != nil {
		t.Fatalf("expected transitionToPlaying to clear stale flags, got %+v", b)
	}

	b.pendingDrawUID = 1001
	b.postGameSnap = &rpc.RoomSnapshot{RoomID: "100001", State: rpc.RoomStateFinished}
	b.transitionToPostGame()
	if b.phase != RoomPhasePostGame || b.phase.String() != "postgame" || b.phase.lobbyPhaseString() != "postgame" || !b.isInteractiveLobbyPhase() {
		t.Fatalf("unexpected postgame phase: %+v", b)
	}
	if b.pendingDrawUID != 0 || b.postGameSnap == nil {
		t.Fatalf("expected transitionToPostGame to clear pending offers while keeping postGameSnap, got %+v", b)
	}

	b.redReady = true
	b.transitionToWaiting()
	if b.phase != RoomPhaseWaiting || !b.isInteractiveLobbyPhase() || b.redReady || b.postGameSnap != nil {
		t.Fatalf("expected transitionToWaiting to reset ready and postGameSnap, got %+v", b)
	}

	b.transitionToClosed()
	if b.phase != RoomPhaseClosed || b.phase.String() != "closed" || b.phase.lobbyPhaseString() != "closed" || b.isInteractiveLobbyPhase() {
		t.Fatalf("unexpected closed phase: %+v", b)
	}
}

func TestGatewayPVPPostGameDisconnectResetsToWaitingAndAllowsConfig(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	hostConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial host failed: %v", err)
	}
	defer func() { _ = hostConn.Close() }()
	guestConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial guest failed: %v", err)
	}

	var hostLogin, guestLogin LoginResp
	_ = json.Unmarshal(wsSendAndRead(t, hostConn, CmdLoginReq, 1, LoginReq{Nickname: "PostDiscHost"}).Payload, &hostLogin)
	_ = json.Unmarshal(wsSendAndRead(t, guestConn, CmdLoginReq, 1, LoginReq{Nickname: "PostDiscGuest"}).Payload, &guestLogin)

	// 1. A 建房、B 加入、双方准备开局、B 认输进入 POSTGAME。
	createEnv := wsSendAndRead(t, hostConn, CmdRoomCreateReq, 2, RoomCreateReq{RequireReady: true})
	var createSnap rpc.RoomSnapshot
	_ = json.Unmarshal(createEnv.Payload, &createSnap)
	roomID := createSnap.RoomID
	_ = wsReadEnv(t, hostConn) // RoomLobbyNotify(pregame)

	_ = wsSendAndRead(t, guestConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: roomID})
	_ = wsReadEnv(t, guestConn) // RoomLobbyNotify
	_ = wsReadEnv(t, hostConn)  // Snapshot
	_ = wsReadEnv(t, hostConn)  // RoomLobbyNotify

	_ = wsSendAndRead(t, hostConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true})
	_ = wsReadEnv(t, guestConn)
	_ = wsSendAndRead(t, guestConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true}) // Snapshot(playing)
	_ = wsReadEnv(t, guestConn)                                                                    // RoomLobbyNotify(playing)
	_ = wsReadEnv(t, hostConn)                                                                     // Snapshot(playing)
	_ = wsReadEnv(t, hostConn)                                                                     // RoomLobbyNotify(playing)

	_ = wsSendAndRead(t, guestConn, CmdResignReq, 4, ResignReq{RoomID: roomID})
	_ = wsReadEnv(t, guestConn) // RoomLobbyNotify(postgame)
	_ = wsReadEnv(t, hostConn)  // GameOverNotify
	_ = wsReadEnv(t, hostConn)  // RoomLobbyNotify(postgame)

	// 模拟重复的 GameOver 事件（幂等路径）：好友 PVP 房间必须保留在 POSTGAME，绝不被误删。
	postBinding := gw.getRoomBinding(roomID)
	if postBinding == nil || postBinding.phase != RoomPhasePostGame {
		t.Fatalf("expected room in RoomPhasePostGame, got %+v", postBinding)
	}
	gw.emitGameOver(rpc.GameOverInfo{
		RoomID:   roomID,
		MatchID:  postBinding.matchID,
		Winner:   rpc.SideRed,
		Reason:   rpc.GameOverResign,
		RedUID:   hostLogin.UID,
		BlackUID: guestLogin.UID,
	})
	if bAfterDup := gw.getRoomBinding(roomID); bAfterDup == nil || bAfterDup.phase != RoomPhasePostGame {
		t.Fatalf("duplicate emitGameOver must preserve POSTGAME room, got %+v", bAfterDup)
	}

	// 2. B 在 POSTGAME 直接关闭浏览器/断线 -> B 被移出房间，A 留在房内切回 WAITING（房主、空黑席）。
	_ = guestConn.Close()
	aEv1 := wsReadEnv(t, hostConn)
	aEv2 := wsReadEnv(t, hostConn)
	var aSnap rpc.RoomSnapshot
	var aLobby RoomLobbyNotify
	for _, ev := range []Envelope{aEv1, aEv2} {
		switch ev.Cmd {
		case CmdRoomSnapshotNotify:
			_ = json.Unmarshal(ev.Payload, &aSnap)
		case CmdRoomLobbyNotify:
			_ = json.Unmarshal(ev.Payload, &aLobby)
		}
	}
	if aSnap.State != rpc.RoomStateWaiting || aSnap.RedPlayer.UID != hostLogin.UID || aSnap.BlackPlayer.UID != 0 {
		t.Fatalf("expected A waiting snapshot with empty Black seat, got %+v", aSnap)
	}
	if aLobby.Phase != "pregame" || aLobby.HostUID != hostLogin.UID || aLobby.RedUID != hostLogin.UID || aLobby.BlackUID != 0 || aLobby.Notice != "对手已离开房间" {
		t.Fatalf("expected A reset to pregame host with empty opponent, got %+v", aLobby)
	}
	if got := gw.roomOfUID(guestLogin.UID); got != "" {
		t.Fatalf("expected disconnected B unbound from room, still bound to %q", got)
	}
	if got := gw.roomOfUID(hostLogin.UID); got != roomID {
		t.Fatalf("expected A to remain bound to room %q, got %q", roomID, got)
	}

	// 3. A 调整局时/步时 -> 必须成功，绝不返回 room not found！
	cfgEnv := wsSendAndRead(t, hostConn, CmdRoomConfigReq, 5, RoomConfigReq{
		RoomID:         roomID,
		TotalTimeoutMs: 5 * 60 * 1000,
		StepTimeoutMs:  30 * 1000,
	})
	if cfgEnv.Cmd != CmdRoomLobbyNotify || cfgEnv.Code != ErrOK {
		t.Fatalf("expected CmdRoomConfigReq OK after peer disconnect in postgame, got %+v", cfgEnv)
	}
	var cfgLobby RoomLobbyNotify
	_ = json.Unmarshal(cfgEnv.Payload, &cfgLobby)
	if !cfgLobby.ConfigChanged || cfgLobby.TotalTimeoutMs != 5*60*1000 || cfgLobby.StepTimeoutMs != 30*1000 || cfgLobby.Phase != "pregame" {
		t.Fatalf("unexpected room config lobby notify: %+v", cfgLobby)
	}

	// 4. A 也断线 -> 双方均离开/离线，房间彻底销毁。
	_ = hostConn.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if gw.getRoomBinding(roomID) == nil && gw.roomOfUID(hostLogin.UID) == "" {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("expected room %q destroyed after both players disconnected, binding=%+v", roomID, gw.getRoomBinding(roomID))
}

func TestGatewayPVPUndoOfferTimeoutAutoDeclines(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend, WithUndoOfferTimeout(120*time.Millisecond))
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	redConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial red: %v", err)
	}
	defer func() { _ = redConn.Close() }()
	blackConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial black: %v", err)
	}
	defer func() { _ = blackConn.Close() }()

	_ = wsSendAndRead(t, redConn, CmdLoginReq, 1, LoginReq{Nickname: "UndoTimeoutRed"})
	_ = wsSendAndRead(t, blackConn, CmdLoginReq, 1, LoginReq{Nickname: "UndoTimeoutBlack"})

	createEnv := wsSendAndRead(t, redConn, CmdRoomCreateReq, 2, RoomCreateReq{RequireReady: true})
	var snap rpc.RoomSnapshot
	_ = json.Unmarshal(createEnv.Payload, &snap)
	roomID := snap.RoomID
	_ = wsReadEnv(t, redConn) // RoomLobbyNotify

	_ = wsSendAndRead(t, blackConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: roomID})
	_ = wsReadEnv(t, blackConn) // RoomLobbyNotify
	_ = wsReadEnv(t, redConn)   // Snapshot
	_ = wsReadEnv(t, redConn)   // RoomLobbyNotify

	_ = wsSendAndRead(t, redConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true})
	_ = wsReadEnv(t, blackConn)
	_ = wsSendAndRead(t, blackConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true})
	_ = wsReadEnv(t, blackConn) // RoomLobbyNotify
	_ = wsReadEnv(t, redConn)   // Snapshot
	_ = wsReadEnv(t, redConn)   // RoomLobbyNotify

	// 红方走一步，轮到黑方（move_count=1）-> 刚落子的红方发起悔棋请求
	_ = wsSendAndRead(t, redConn, CmdMoveReq, 4, MoveReq{
		RoomID: roomID,
		From:   rpc.Position{Row: 6, Col: 0},
		To:     rpc.Position{Row: 5, Col: 0},
	})
	_ = wsReadEnv(t, blackConn) // MoveBroadcast

	// 红方发起悔棋请求 -> 黑方收到带超时字段的提示，但不回应。
	pendingEnv := wsSendAndRead(t, redConn, CmdUndoReq, 6, UndoReq{RoomID: roomID})
	if pendingEnv.Cmd != CmdUndoResp || pendingEnv.Code != ErrOK {
		t.Fatalf("expected pending UndoResp, got %+v", pendingEnv)
	}
	notifyEnv := wsReadEnv(t, blackConn)
	var offerNotify UndoOfferNotify
	_ = json.Unmarshal(notifyEnv.Payload, &offerNotify)
	if notifyEnv.Cmd != CmdUndoOfferNotify || !offerNotify.Active || offerNotify.Steps != 1 || offerNotify.TimeoutSec < 1 || offerNotify.ExpiresAtMs <= 0 {
		t.Fatalf("expected active UndoOfferNotify with timeout metadata, got %+v (%+v)", notifyEnv, offerNotify)
	}

	// 超时自动拒绝：黑方收到关闭弹窗通知，红方收到超时自动拒绝通知。
	dismissEnv := wsReadEnv(t, blackConn)
	var dismissNotify UndoOfferNotify
	_ = json.Unmarshal(dismissEnv.Payload, &dismissNotify)
	if dismissEnv.Cmd != CmdUndoOfferNotify || dismissNotify.Active {
		t.Fatalf("expected UndoOfferNotify(active=false) on timeout, got %+v (%+v)", dismissEnv, dismissNotify)
	}

	timeoutRespEnv := wsReadEnv(t, redConn)
	var timeoutResp UndoResp
	_ = json.Unmarshal(timeoutRespEnv.Payload, &timeoutResp)
	if timeoutRespEnv.Cmd != CmdUndoResp || timeoutResp.Accepted || timeoutResp.Pending || !strings.Contains(timeoutResp.Message, "超时") {
		t.Fatalf("expected auto-declined timeout UndoResp, got %+v (%+v)", timeoutRespEnv, timeoutResp)
	}

	// 超时拒绝后同回合内仍不可再次请求悔棋。
	retryEnv := wsSendAndRead(t, redConn, CmdUndoReq, 7, UndoReq{RoomID: roomID})
	if retryEnv.Code != ErrInvalidParam || !strings.Contains(retryEnv.Message, "本回合已请求过悔棋") {
		t.Fatalf("expected retry undo in same turn rejected after timeout, got %+v", retryEnv)
	}
}

func TestGatewayPVPUndoAndDrawThreeTimeCapAndMoveCancel(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	redConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial red: %v", err)
	}
	defer func() { _ = redConn.Close() }()
	blackConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial black: %v", err)
	}
	defer func() { _ = blackConn.Close() }()

	_ = wsSendAndRead(t, redConn, CmdLoginReq, 1, LoginReq{Nickname: "CapRed"})
	_ = wsSendAndRead(t, blackConn, CmdLoginReq, 1, LoginReq{Nickname: "CapBlack"})

	createEnv := wsSendAndRead(t, redConn, CmdRoomCreateReq, 2, RoomCreateReq{RequireReady: true})
	var snap rpc.RoomSnapshot
	_ = json.Unmarshal(createEnv.Payload, &snap)
	roomID := snap.RoomID
	_ = wsReadEnv(t, redConn) // RoomLobbyNotify

	_ = wsSendAndRead(t, blackConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: roomID})
	_ = wsReadEnv(t, blackConn) // RoomLobbyNotify
	_ = wsReadEnv(t, redConn)   // Snapshot
	_ = wsReadEnv(t, redConn)   // RoomLobbyNotify

	_ = wsSendAndRead(t, redConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true})
	_ = wsReadEnv(t, blackConn)
	_ = wsSendAndRead(t, blackConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true})
	_ = wsReadEnv(t, blackConn) // RoomLobbyNotify
	_ = wsReadEnv(t, redConn)   // Snapshot
	_ = wsReadEnv(t, redConn)   // RoomLobbyNotify

	clearDrawCooldown := func() {
		gw.roomMu.Lock()
		if cur, ok := gw.rooms[roomID]; ok && cur != nil {
			cur.lastDrawOfferAt = time.Time{}
		}
		gw.roomMu.Unlock()
	}

	redMoves := [][2]rpc.Position{
		{{Row: 6, Col: 0}, {Row: 5, Col: 0}},
		{{Row: 6, Col: 2}, {Row: 5, Col: 2}},
		{{Row: 6, Col: 4}, {Row: 5, Col: 4}},
		{{Row: 6, Col: 6}, {Row: 5, Col: 6}},
	}
	blackMoves := [][2]rpc.Position{
		{{Row: 3, Col: 0}, {Row: 4, Col: 0}},
		{{Row: 3, Col: 2}, {Row: 4, Col: 2}},
		{{Row: 3, Col: 4}, {Row: 4, Col: 4}},
		{{Row: 3, Col: 6}, {Row: 4, Col: 6}},
	}

	seq := uint64(10)
	for i := 0; i < 3; i++ {
		// 红方在自己的回合提和（第 i+1 次），黑方拒绝。
		clearDrawCooldown()
		seq++
		drawEnv := wsSendAndRead(t, redConn, CmdDrawOfferReq, seq, DrawOfferReq{RoomID: roomID})
		var drawResp DrawOfferResp
		_ = json.Unmarshal(drawEnv.Payload, &drawResp)
		wantRem := int32(2 - i)
		if drawEnv.Code != ErrOK || !drawResp.Pending || drawResp.RemainingCount == nil || *drawResp.RemainingCount != wantRem {
			t.Fatalf("draw #%d expected remaining=%d, got %+v (%+v)", i+1, wantRem, drawEnv, drawResp)
		}
		_ = wsReadEnv(t, blackConn) // DrawOfferNotify(active=true)
		seq++
		_ = wsSendAndRead(t, blackConn, CmdDrawReplyReq, seq, DrawReplyReq{RoomID: roomID, Accept: false})
		_ = wsReadEnv(t, blackConn) // DrawOfferResp
		_ = wsReadEnv(t, redConn)   // DrawOfferResp(declined)

		// 红方落子 -> 刚落子的红方发起悔棋（第 i+1 次）。
		seq++
		_ = wsSendAndRead(t, redConn, CmdMoveReq, seq, MoveReq{
			RoomID: roomID,
			From:   redMoves[i][0],
			To:     redMoves[i][1],
		})
		_ = wsReadEnv(t, blackConn) // MoveBroadcast

		seq++
		undoEnv := wsSendAndRead(t, redConn, CmdUndoReq, seq, UndoReq{RoomID: roomID})
		var undoResp UndoResp
		_ = json.Unmarshal(undoEnv.Payload, &undoResp)
		if undoEnv.Code != ErrOK || !undoResp.Pending || undoResp.RemainingCount == nil || *undoResp.RemainingCount != wantRem {
			t.Fatalf("undo #%d expected remaining=%d, got %+v (%+v)", i+1, wantRem, undoEnv, undoResp)
		}
		_ = wsReadEnv(t, blackConn) // UndoOfferNotify(active=true)

		if i == 0 {
			// 第 1 次验证：对手直接落子自动取消待处理悔棋并通知请求方。
			seq++
			moveFrame, _ := MarshalEnvelope(CmdMoveReq, seq, ErrOK, "", MoveReq{
				RoomID: roomID,
				From:   blackMoves[i][0],
				To:     blackMoves[i][1],
			})
			_ = blackConn.WriteMessage(websocket.TextMessage, moveFrame)

			// 黑方收到 UndoOfferNotify(active=false) 与 MoveBroadcast。
			var blackDismiss, blackMoved bool
			for k := 0; k < 2; k++ {
				ev := wsReadEnv(t, blackConn)
				if ev.Cmd == CmdUndoOfferNotify {
					var n UndoOfferNotify
					_ = json.Unmarshal(ev.Payload, &n)
					if !n.Active {
						blackDismiss = true
					}
				} else if ev.Cmd == CmdMoveBroadcast {
					blackMoved = true
				}
			}
			if !blackDismiss || !blackMoved {
				t.Fatalf("expected black to receive undo dismiss + move broadcast, got dismiss=%v moved=%v", blackDismiss, blackMoved)
			}

			// 红方收到 UndoResp("对手已落子，悔棋请求已取消") 与 MoveBroadcast。
			var redCancelled, redMoved bool
			for k := 0; k < 2; k++ {
				ev := wsReadEnv(t, redConn)
				if ev.Cmd == CmdUndoResp {
					var r UndoResp
					_ = json.Unmarshal(ev.Payload, &r)
					if !r.Accepted && strings.Contains(r.Message, "对手已落子") {
						redCancelled = true
					}
				} else if ev.Cmd == CmdMoveBroadcast {
					redMoved = true
				}
			}
			if !redCancelled || !redMoved {
				t.Fatalf("expected red to receive move-cancel UndoResp + MoveBroadcast, got cancelled=%v moved=%v", redCancelled, redMoved)
			}
		} else {
			// 第 2、3 次由黑方拒绝后再走子。
			seq++
			_ = wsSendAndRead(t, blackConn, CmdUndoReplyReq, seq, UndoReplyReq{RoomID: roomID, Accept: false})
			_ = wsReadEnv(t, blackConn) // UndoResp
			_ = wsReadEnv(t, redConn)   // UndoResp(declined)

			seq++
			_ = wsSendAndRead(t, blackConn, CmdMoveReq, seq, MoveReq{
				RoomID: roomID,
				From:   blackMoves[i][0],
				To:     blackMoves[i][1],
			})
			_ = wsReadEnv(t, redConn) // MoveBroadcast
		}
	}

	// 第 4 次提和必须被 3 次上限拒绝。
	clearDrawCooldown()
	seq++
	overDraw := wsSendAndRead(t, redConn, CmdDrawOfferReq, seq, DrawOfferReq{RoomID: roomID})
	if overDraw.Code != ErrInvalidParam || !strings.Contains(overDraw.Message, "本局提和次数已用完") {
		t.Fatalf("expected 4th draw offer rejected by cap, got %+v", overDraw)
	}

	// 红方再走一步后发起第 4 次悔棋，必须被 3 次上限拒绝。
	seq++
	_ = wsSendAndRead(t, redConn, CmdMoveReq, seq, MoveReq{
		RoomID: roomID,
		From:   redMoves[3][0],
		To:     redMoves[3][1],
	})
	_ = wsReadEnv(t, blackConn) // MoveBroadcast

	seq++
	overUndo := wsSendAndRead(t, redConn, CmdUndoReq, seq, UndoReq{RoomID: roomID})
	if overUndo.Code != ErrInvalidParam || !strings.Contains(overUndo.Message, "本局悔棋次数已用完") {
		t.Fatalf("expected 4th undo request rejected by cap, got %+v", overUndo)
	}
}
