package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"xiangqi-arena/internal/rpc"

	"github.com/gorilla/websocket"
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
	snap := &rpc.RoomSnapshot{
		RoomID:      p.RoomID,
		MatchID:     p.MatchID,
		State:       rpc.RoomStateWaiting,
		Mode:        rpc.GameModeJieqi,
		SeqVersion:  1,
		CurrentTurn: rpc.SideRed,
		RedPlayer: rpc.PlayerView{
			UID: p.RedUID, Nickname: p.RedNickname, Online: true,
			TotalLeftMs: 600000, StepLeftMs: 30000,
		},
		Pieces: []rpc.VisiblePiece{
			{PieceID: 1, Side: rpc.SideRed, Type: rpc.PieceGeneral, IsHidden: false, Row: 9, Col: 4},
			{PieceID: 2, Side: rpc.SideBlack, Type: rpc.PieceGeneral, IsHidden: false, Row: 0, Col: 4},
			{PieceID: 3, Side: rpc.SideRed, Type: rpc.PieceHidden, IsHidden: true, Row: 6, Col: 0},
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
	snap.CurrentTurn = rpc.SideBlack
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
