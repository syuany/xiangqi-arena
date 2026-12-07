package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"xiangqi-arena/internal/rpc"
)

func setupPlayingFriendPVPRoom(
	t *testing.T,
	wsURL string,
	hostNick string,
	guestNick string,
) (
	hostConn *websocket.Conn,
	guestConn *websocket.Conn,
	hostLogin LoginResp,
	guestLogin LoginResp,
	roomID string,
	matchID string,
) {
	t.Helper()

	var err error
	hostConn, _, err = websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial host failed: %v", err)
	}
	guestConn, _, err = websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		_ = hostConn.Close()
		t.Fatalf("dial guest failed: %v", err)
	}

	_ = json.Unmarshal(wsSendAndRead(t, hostConn, CmdLoginReq, 1, LoginReq{Nickname: hostNick}).Payload, &hostLogin)
	_ = json.Unmarshal(wsSendAndRead(t, guestConn, CmdLoginReq, 1, LoginReq{Nickname: guestNick}).Payload, &guestLogin)

	createEnv := wsSendAndRead(t, hostConn, CmdRoomCreateReq, 2, RoomCreateReq{RequireReady: true})
	var createSnap rpc.RoomSnapshot
	_ = json.Unmarshal(createEnv.Payload, &createSnap)
	roomID = createSnap.RoomID
	_ = wsReadEnv(t, hostConn) // RoomLobbyNotify(pregame)

	_ = wsSendAndRead(t, guestConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: roomID}) // Snapshot
	_ = wsReadEnv(t, guestConn)                                                     // RoomLobbyNotify
	_ = wsReadEnv(t, hostConn)                                                      // Snapshot
	_ = wsReadEnv(t, hostConn)                                                      // RoomLobbyNotify

	_ = wsSendAndRead(t, hostConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true})
	_ = wsReadEnv(t, guestConn)
	playSnapEnv := wsSendAndRead(t, guestConn, CmdRoomReadyReq, 3, RoomReadyReq{RoomID: roomID, Ready: true})
	var playSnap rpc.RoomSnapshot
	_ = json.Unmarshal(playSnapEnv.Payload, &playSnap)
	matchID = playSnap.MatchID
	_ = wsReadEnv(t, guestConn) // RoomLobbyNotify(playing)
	_ = wsReadEnv(t, hostConn)  // Snapshot(playing)
	_ = wsReadEnv(t, hostConn)  // RoomLobbyNotify(playing)

	return hostConn, guestConn, hostLogin, guestLogin, roomID, matchID
}

func TestGatewayPlayingPVPLeaveRecordsEscapeAndBlocksRejoinUntilFinished(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	hostConn, guestConn, hostLogin, guestLogin, roomID, _ := setupPlayingFriendPVPRoom(t, wsURL, "EscapeA", "StayB")
	defer func() { _ = hostConn.Close() }()
	defer func() { _ = guestConn.Close() }()

	// 1. A 主动退出进行中的 PVP 房间 -> 返回 OK，记录逃跑，解除 uidRoom 绑定。
	leaveA := wsSendAndRead(t, hostConn, CmdLeaveRoomReq, 4, LeaveRoomReq{RoomID: roomID})
	if leaveA.Cmd != CmdLeaveRoomResp || leaveA.Code != ErrOK {
		t.Fatalf("expected LeaveRoomResp OK for A, got %+v", leaveA)
	}
	if got := gw.roomOfUID(hostLogin.UID); got != "" {
		t.Fatalf("expected A unbound from uidRoom, got %q", got)
	}
	uA, ok := gw.users.GetByUID(hostLogin.UID)
	if !ok || uA.EscapeCount != 1 {
		t.Fatalf("expected A EscapeCount=1, got (%+v, %v)", uA, ok)
	}

	// 2. B 视角收到对手掉线通知。
	presenceEnv := wsReadEnv(t, guestConn)
	if presenceEnv.Cmd != CmdPeerPresenceNotify {
		t.Fatalf("expected CmdPeerPresenceNotify for B, got cmd=%d", presenceEnv.Cmd)
	}
	var presence PeerPresenceNotify
	_ = json.Unmarshal(presenceEnv.Payload, &presence)
	if presence.RoomID != roomID || presence.UID != hostLogin.UID || presence.Online {
		t.Fatalf("unexpected peer presence for B: %+v", presence)
	}

	// 3. 对局尚未结束前，A 不能重连回该房间。
	rejoinDuringPlay := wsSendAndRead(t, hostConn, CmdRoomJoinReq, 5, RoomJoinReq{RoomID: roomID})
	if rejoinDuringPlay.Code != ErrInvalidParam {
		t.Fatalf("expected ErrInvalidParam when A tries to rejoin abandoned playing room, got %+v", rejoinDuringPlay)
	}

	// 4. A 解除绑定后可立即创建其他新房间。
	newRoomEnv := wsSendAndRead(t, hostConn, CmdRoomCreateReq, 6, RoomCreateReq{RequireReady: true})
	if newRoomEnv.Cmd != CmdRoomSnapshotNotify || newRoomEnv.Code != ErrOK {
		t.Fatalf("expected A to create another room freely, got %+v", newRoomEnv)
	}
	var newSnap rpc.RoomSnapshot
	_ = json.Unmarshal(newRoomEnv.Payload, &newSnap)
	if newSnap.RoomID == "" || newSnap.RoomID == roomID {
		t.Fatalf("expected distinct new room id for A, got %q", newSnap.RoomID)
	}
	if got := gw.roomOfUID(guestLogin.UID); got != roomID {
		t.Fatalf("expected B still bound to original room %q, got %q", roomID, got)
	}
}

func TestGatewayPlayingPVPBothLeaveAwardsSecondLeaverWinWithoutEscape(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	hostConn, guestConn, hostLogin, guestLogin, roomID, _ := setupPlayingFriendPVPRoom(t, wsURL, "LeaveFirstA", "LeaveSecondB")
	defer func() { _ = hostConn.Close() }()
	defer func() { _ = guestConn.Close() }()

	// 1. A 先主动退房 -> A 逃跑次数 +1，B 收到对手离线通知。
	leaveA := wsSendAndRead(t, hostConn, CmdLeaveRoomReq, 4, LeaveRoomReq{RoomID: roomID})
	if leaveA.Cmd != CmdLeaveRoomResp || leaveA.Code != ErrOK {
		t.Fatalf("expected LeaveRoomResp OK for A, got %+v", leaveA)
	}
	_ = wsReadEnv(t, guestConn) // CmdPeerPresenceNotify(online=false)

	// 2. 在对局超时结束前，B 也主动退出房间 -> 判 B 胜、B 逃跑次数为 0、房间销毁。
	leaveB := wsSendAndRead(t, guestConn, CmdLeaveRoomReq, 4, LeaveRoomReq{RoomID: roomID})
	if leaveB.Cmd != CmdLeaveRoomResp || leaveB.Code != ErrOK {
		t.Fatalf("expected LeaveRoomResp OK for B, got %+v", leaveB)
	}

	uA, okA := gw.users.GetByUID(hostLogin.UID)
	uB, okB := gw.users.GetByUID(guestLogin.UID)
	if !okA || !okB {
		t.Fatalf("expected both users to exist, okA=%v okB=%v", okA, okB)
	}
	if uA.EscapeCount != 1 {
		t.Fatalf("expected A EscapeCount=1, got %d", uA.EscapeCount)
	}
	if uB.EscapeCount != 0 {
		t.Fatalf("expected B EscapeCount=0, got %d", uB.EscapeCount)
	}
	if uB.PvPStats.Wins != 1 || uA.PvPStats.Losses != 1 {
		t.Fatalf("expected B win and A loss, got uA=%+v uB=%+v", uA.PvPStats, uB.PvPStats)
	}
	if gw.getRoomBinding(roomID) != nil || gw.roomOfUID(hostLogin.UID) != "" || gw.roomOfUID(guestLogin.UID) != "" {
		t.Fatalf("expected room %q destroyed after both players left", roomID)
	}
}

func TestGatewayPlayingPVPDisconnectTimeoutEvictsAbsentPlayerAndAllowsNewJoin(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	hostConn, guestConn, hostLogin, guestLogin, roomID, matchID := setupPlayingFriendPVPRoom(t, wsURL, "DropA", "RemainB")
	defer func() { _ = guestConn.Close() }()

	// 1. A 断线（关闭连接）。
	_ = hostConn.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, online := gw.hub.Get(hostLogin.UID); !online {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if _, online := gw.hub.Get(hostLogin.UID); online {
		t.Fatalf("expected A disconnected from hub")
	}
	_ = wsReadEnv(t, guestConn) // CmdPeerPresenceNotify(online=false)

	// 2. 战斗服触发掉线超时结算（B 胜）。
	gw.emitGameOver(rpc.GameOverInfo{
		RoomID:   roomID,
		MatchID:  matchID,
		RedUID:   hostLogin.UID,
		BlackUID: guestLogin.UID,
		Winner:   rpc.SideBlack,
		Reason:   rpc.GameOverDisconnectTimeout,
	})

	// 3. B 应收到 GameOverNotify + 重建后的等待态 Snapshot + pregame RoomLobbyNotify。
	var (
		gotOver  bool
		gotSnap  rpc.RoomSnapshot
		gotLobby RoomLobbyNotify
	)
	for i := 0; i < 3; i++ {
		ev := wsReadEnv(t, guestConn)
		switch ev.Cmd {
		case CmdGameOverNotify:
			gotOver = true
		case CmdRoomSnapshotNotify:
			_ = json.Unmarshal(ev.Payload, &gotSnap)
		case CmdRoomLobbyNotify:
			_ = json.Unmarshal(ev.Payload, &gotLobby)
		}
	}
	if !gotOver {
		t.Fatalf("expected B to receive CmdGameOverNotify")
	}
	if gotSnap.State != rpc.RoomStateWaiting || gotSnap.RedPlayer.UID != guestLogin.UID || gotSnap.BlackPlayer.UID != 0 {
		t.Fatalf("expected B promoted to waiting Red seat with empty Black seat, got %+v", gotSnap)
	}
	if gotLobby.Phase != "pregame" || gotLobby.HostUID != guestLogin.UID || gotLobby.RedUID != guestLogin.UID || gotLobby.BlackUID != 0 || gotLobby.Notice != "对手已离开房间" {
		t.Fatalf("expected pregame lobby notify with B as host, got %+v", gotLobby)
	}
	if got := gw.roomOfUID(hostLogin.UID); got != "" {
		t.Fatalf("expected disconnected A evicted from uidRoom, got %q", got)
	}

	// 4. 新玩家 C 可以直接加入该房间（绝不报“房间已满”）。
	thirdConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial C failed: %v", err)
	}
	defer func() { _ = thirdConn.Close() }()
	var thirdLogin LoginResp
	_ = json.Unmarshal(wsSendAndRead(t, thirdConn, CmdLoginReq, 1, LoginReq{Nickname: "NewcomerC"}).Payload, &thirdLogin)

	joinC := wsSendAndRead(t, thirdConn, CmdRoomJoinReq, 2, RoomJoinReq{RoomID: roomID})
	if joinC.Cmd != CmdRoomSnapshotNotify || joinC.Code != ErrOK {
		t.Fatalf("expected C to join vacated room %q cleanly, got %+v", roomID, joinC)
	}
	var cSnap rpc.RoomSnapshot
	_ = json.Unmarshal(joinC.Payload, &cSnap)
	if cSnap.RedPlayer.UID != guestLogin.UID || cSnap.BlackPlayer.UID != thirdLogin.UID {
		t.Fatalf("unexpected seated players after C joined: red=%d black=%d", cSnap.RedPlayer.UID, cSnap.BlackPlayer.UID)
	}
}

func TestGatewayPlayingPVPBothOnlineGameOverEntersPostGame(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	hostConn, guestConn, hostLogin, guestLogin, roomID, _ := setupPlayingFriendPVPRoom(t, wsURL, "OnlineA", "OnlineB")
	defer func() { _ = hostConn.Close() }()
	defer func() { _ = guestConn.Close() }()

	_ = wsSendAndRead(t, guestConn, CmdResignReq, 4, ResignReq{RoomID: roomID})
	_ = wsReadEnv(t, guestConn) // GameOverNotify / RoomLobbyNotify(postgame)

	ev1 := wsReadEnv(t, hostConn)
	ev2 := wsReadEnv(t, hostConn)
	var lobby RoomLobbyNotify
	for _, ev := range []Envelope{ev1, ev2} {
		if ev.Cmd == CmdRoomLobbyNotify {
			_ = json.Unmarshal(ev.Payload, &lobby)
		}
	}
	if lobby.Phase != "postgame" || lobby.RedUID != hostLogin.UID || lobby.BlackUID != guestLogin.UID {
		t.Fatalf("expected normal postgame phase with both players seated, got %+v", lobby)
	}
	b := gw.getRoomBinding(roomID)
	if b == nil || b.phase != RoomPhasePostGame {
		t.Fatalf("expected room binding in RoomPhasePostGame, got %+v", b)
	}
}

func TestJoinDestroyedOrOrphanedBattleRoomReturnsNotFound(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	hostConn, guestConn, hostLogin, guestLogin, roomID, matchID := setupPlayingFriendPVPRoom(t, wsURL, "ZombieA", "ZombieB")
	defer func() { _ = hostConn.Close() }()
	defer func() { _ = guestConn.Close() }()

	// Destroy room in Gateway, then re-seed a stale room directly in the battle backend
	// to simulate gRPC where RemoveRoom is a no-op and C++ still holds the old room.
	gw.destroyRoom(roomID)
	_, err := backend.CreateRoom(context.Background(), rpc.CreateRoomParams{
		RoomID:        roomID,
		MatchID:       matchID,
		Mode:          rpc.GameModeJieqi,
		RedUID:        hostLogin.UID,
		RedNickname:   hostLogin.Nickname,
		BlackUID:      guestLogin.UID,
		BlackNickname: guestLogin.Nickname,
	})
	if err != nil {
		t.Fatalf("seed orphaned battle room failed: %v", err)
	}

	joinEnv := wsSendAndRead(t, hostConn, CmdRoomJoinReq, 10, RoomJoinReq{RoomID: roomID})
	if joinEnv.Code != ErrRoomNotFound {
		t.Fatalf("expected ErrRoomNotFound for orphaned battle room, got %+v", joinEnv)
	}
	if b := gw.getRoomBinding(roomID); b != nil {
		t.Fatalf("expected no resurrected room binding, got %+v", b)
	}
	if got := gw.roomOfUID(hostLogin.UID); got != "" {
		t.Fatalf("expected host unbound from uidRoom, got %q", got)
	}
}

func TestLeaveBrokenOrFinishedRoomDoesNotRecordEscape(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	hostConn, guestConn, hostLogin, guestLogin, roomID, _ := setupPlayingFriendPVPRoom(t, wsURL, "NoEscA", "NoEscB")
	defer func() { _ = hostConn.Close() }()
	defer func() { _ = guestConn.Close() }()

	// Simulate battle backend losing the room (e.g. C++ restart or already removed)
	// while Gateway still thinks the room is in RoomPhasePlaying.
	if err := backend.RemoveRoom(context.Background(), roomID); err != nil {
		t.Fatalf("remove battle room failed: %v", err)
	}

	leaveEnv := wsSendAndRead(t, hostConn, CmdLeaveRoomReq, 10, LeaveRoomReq{RoomID: roomID})
	if leaveEnv.Cmd != CmdLeaveRoomResp || leaveEnv.Code != ErrOK {
		t.Fatalf("expected LeaveRoomResp OK, got %+v", leaveEnv)
	}

	uA, ok := gw.users.GetByUID(hostLogin.UID)
	if !ok {
		t.Fatalf("expected user A to exist")
	}
	if uA.EscapeCount != 0 {
		t.Fatalf("expected A EscapeCount=0 on broken/missing battle room, got %d", uA.EscapeCount)
	}
	if gw.getRoomBinding(roomID) != nil {
		t.Fatalf("expected broken room %q cleaned up", roomID)
	}
	if gw.roomOfUID(hostLogin.UID) != "" || gw.roomOfUID(guestLogin.UID) != "" {
		t.Fatalf("expected both players unbound from broken room %q", roomID)
	}
}

func TestPostGameReplayRejoinAndRematchFlow(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	hostConn, guestConn, hostLogin, guestLogin, roomID, _ := setupPlayingFriendPVPRoom(t, wsURL, "ReplayA", "StayInRoomB")
	defer func() { _ = hostConn.Close() }()
	defer func() { _ = guestConn.Close() }()

	// 1. Round 1 finishes via resign -> both enter postgame.
	_ = wsSendAndRead(t, guestConn, CmdResignReq, 4, ResignReq{RoomID: roomID})
	_ = wsReadEnv(t, guestConn) // GameOverNotify / RoomLobbyNotify(postgame)
	_ = wsReadEnv(t, hostConn)  // GameOverNotify
	_ = wsReadEnv(t, hostConn)  // RoomLobbyNotify(postgame)

	// 2. A leaves room to watch replay -> B stays as host in WAITING phase.
	leaveA := wsSendAndRead(t, hostConn, CmdLeaveRoomReq, 5, LeaveRoomReq{RoomID: roomID})
	if leaveA.Cmd != CmdLeaveRoomResp || leaveA.Code != ErrOK {
		t.Fatalf("expected A leave OK, got %+v", leaveA)
	}
	_ = wsReadEnv(t, guestConn) // rebuilt waiting Snapshot
	_ = wsReadEnv(t, guestConn) // pregame RoomLobbyNotify

	// Even if the underlying C++ waiting room was dropped transiently, A's rejoin should self-heal.
	_ = backend.RemoveRoom(context.Background(), roomID)

	// 3. A rejoins B's room cleanly -> no "room not found".
	rejoinA := wsSendAndRead(t, hostConn, CmdRoomJoinReq, 6, RoomJoinReq{RoomID: roomID})
	if rejoinA.Cmd != CmdRoomSnapshotNotify || rejoinA.Code != ErrOK {
		t.Fatalf("expected A rejoin OK, got %+v", rejoinA)
	}
	_ = wsReadEnv(t, hostConn)  // RoomLobbyNotify(pregame)
	_ = wsReadEnv(t, guestConn) // Snapshot
	_ = wsReadEnv(t, guestConn) // RoomLobbyNotify(pregame)

	// 4. Both players ready -> Round 2 starts cleanly.
	_ = wsSendAndRead(t, guestConn, CmdRoomReadyReq, 7, RoomReadyReq{RoomID: roomID, Ready: true})
	_ = wsReadEnv(t, hostConn) // RoomLobbyNotify
	startEnv := wsSendAndRead(t, hostConn, CmdRoomReadyReq, 7, RoomReadyReq{RoomID: roomID, Ready: true})
	if startEnv.Cmd != CmdRoomSnapshotNotify || startEnv.Code != ErrOK {
		t.Fatalf("expected Round 2 start snapshot OK, got %+v", startEnv)
	}
	var startSnap rpc.RoomSnapshot
	_ = json.Unmarshal(startEnv.Payload, &startSnap)
	if startSnap.State != rpc.RoomStatePlaying {
		t.Fatalf("expected Round 2 State=PLAYING, got %+v", startSnap.State)
	}
	if startSnap.RedPlayer.UID != guestLogin.UID || startSnap.BlackPlayer.UID != hostLogin.UID {
		t.Fatalf("unexpected players in Round 2: red=%d black=%d", startSnap.RedPlayer.UID, startSnap.BlackPlayer.UID)
	}
}

func TestRoomJoinFailedAttemptRateLimit(t *testing.T) {
	backend := newMockBattleBackend()
	defer func() { _ = backend.Close() }()

	gw := NewServer(NewHub(), NewRouter(), backend)
	defer gw.Shutdown()

	ts := httptest.NewServer(http.HandlerFunc(gw.ServeWS))
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	defer func() { _ = conn.Close() }()

	_ = wsSendAndRead(t, conn, CmdLoginReq, 1, LoginReq{Nickname: "ScannerA"})

	for i := 0; i < roomJoinFailLimit; i++ {
		env := wsSendAndRead(t, conn, CmdRoomJoinReq, uint64(i+2), RoomJoinReq{RoomID: "199999"})
		if env.Code != ErrRoomNotFound {
			t.Fatalf("attempt %d: expected ErrRoomNotFound, got %+v", i+1, env)
		}
	}

	limited := wsSendAndRead(t, conn, CmdRoomJoinReq, 99, RoomJoinReq{RoomID: "199999"})
	if limited.Code != ErrRateLimited {
		t.Fatalf("expected ErrRateLimited after %d failed joins, got %+v", roomJoinFailLimit, limited)
	}
}
