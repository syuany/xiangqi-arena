package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"xiangqi-arena/internal/rpc"
)

type stubBattleBackend struct {
	submitMoveFn  func(ctx context.Context, roomID string, uid int64, move rpc.Move) (*rpc.MoveOutcome, error)
	resignFn      func(ctx context.Context, roomID string, uid int64) (*rpc.GameOverInfo, error)
	getSnapshotFn func(ctx context.Context, roomID string, viewerUID int64) (*rpc.RoomSnapshot, error)
	eventsCh      chan rpc.RoomEvent
}

func newStubBattleBackend() *stubBattleBackend {
	return &stubBattleBackend{eventsCh: make(chan rpc.RoomEvent)}
}

func (b *stubBattleBackend) Target() string                    { return "stub://battle" }
func (b *stubBattleBackend) HealthCheck(context.Context) error { return nil }
func (b *stubBattleBackend) CreateRoom(context.Context, rpc.CreateRoomParams) (*rpc.RoomSnapshot, error) {
	return nil, errors.New("not implemented")
}
func (b *stubBattleBackend) JoinRoom(context.Context, string, int64, string) (*rpc.RoomSnapshot, error) {
	return nil, errors.New("not implemented")
}
func (b *stubBattleBackend) GetSnapshot(ctx context.Context, roomID string, viewerUID int64) (*rpc.RoomSnapshot, error) {
	if b.getSnapshotFn != nil {
		return b.getSnapshotFn(ctx, roomID, viewerUID)
	}
	return nil, errors.New("room not found")
}
func (b *stubBattleBackend) SubmitMove(ctx context.Context, roomID string, uid int64, move rpc.Move) (*rpc.MoveOutcome, error) {
	if b.submitMoveFn != nil {
		return b.submitMoveFn(ctx, roomID, uid, move)
	}
	return nil, errors.New("not implemented")
}
func (b *stubBattleBackend) UndoMove(context.Context, string, int64, int32) (*rpc.RoomSnapshot, error) {
	return nil, errors.New("not implemented")
}
func (b *stubBattleBackend) Resign(ctx context.Context, roomID string, uid int64) (*rpc.GameOverInfo, error) {
	if b.resignFn != nil {
		return b.resignFn(ctx, roomID, uid)
	}
	return nil, errors.New("not implemented")
}
func (b *stubBattleBackend) UpdatePresence(context.Context, string, int64, bool) error { return nil }
func (b *stubBattleBackend) RemoveRoom(context.Context, string) error                  { return nil }
func (b *stubBattleBackend) Events() <-chan rpc.RoomEvent                              { return b.eventsCh }
func (b *stubBattleBackend) Close() error {
	close(b.eventsCh)
	return nil
}

func decodeEnvelopes(t *testing.T, frames [][]byte) []Envelope {
	t.Helper()
	out := make([]Envelope, 0, len(frames))
	for _, raw := range frames {
		var env Envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("unmarshal envelope: %v", err)
		}
		out = append(out, env)
	}
	return out
}

func TestLastSecondMoveReconcilesAlreadyFinishedRoom(t *testing.T) {
	stub := newStubBattleBackend()
	srv := NewServer(NewHub(), NewRouter(), stub)
	defer srv.Shutdown()

	redSess := &mockSession{uid: 101, nickname: "Red"}
	blackSess := &mockSession{uid: 202, nickname: "Black"}
	srv.hub.Register(redSess)
	srv.hub.Register(blackSess)
	srv.users.EnsureUser(101, "Red")
	srv.users.EnsureUser(202, "Black")

	const roomID = "100001"
	const matchID = "M-100001-1"
	srv.bindRoom(roomID, &roomBinding{
		matchID:       matchID,
		mode:          rpc.GameModeJieqi,
		hostUID:       101,
		redUID:        101,
		blackUID:      202,
		redNickname:   "Red",
		blackNickname: "Black",
		requireReady:  true,
		phase:         RoomPhasePlaying,
	})

	stub.submitMoveFn = func(_ context.Context, rID string, _ int64, _ rpc.Move) (*rpc.MoveOutcome, error) {
		return nil, &rpc.GameAlreadyOverError{
			Info: rpc.GameOverInfo{
				RoomID:   rID,
				MatchID:  matchID,
				RedUID:   101,
				BlackUID: 202,
				Winner:   rpc.SideBlack,
				Reason:   rpc.GameOverStepTimeout,
			},
		}
	}

	payload, _ := json.Marshal(MoveReq{
		RoomID: roomID,
		From:   rpc.Position{Row: 9, Col: 0},
		To:     rpc.Position{Row: 8, Col: 0},
	})
	if err := srv.handleMove(context.Background(), redSess, 7, payload); err != nil {
		t.Fatalf("handleMove returned error: %v", err)
	}

	redEnvs := decodeEnvelopes(t, redSess.sent)
	blackEnvs := decodeEnvelopes(t, blackSess.sent)

	var redSawGameOver, redSawAlreadyOver, redSawIllegalMove bool
	for _, env := range redEnvs {
		if env.Cmd == CmdGameOverNotify && env.Code == ErrOK {
			redSawGameOver = true
		}
		if env.Cmd == CmdMoveBroadcast && env.Code == ErrGameAlreadyOver {
			redSawAlreadyOver = true
		}
		if env.Code == ErrIllegalMove {
			redSawIllegalMove = true
		}
	}
	if !redSawGameOver {
		t.Fatalf("expected red to receive CmdGameOverNotify reconciliation, got %+v", redEnvs)
	}
	if !redSawAlreadyOver {
		t.Fatalf("expected red to receive ErrGameAlreadyOver on CmdMoveBroadcast, got %+v", redEnvs)
	}
	if redSawIllegalMove {
		t.Fatalf("unexpected ErrIllegalMove sent for already-finished room: %+v", redEnvs)
	}

	var blackSawGameOver bool
	for _, env := range blackEnvs {
		if env.Cmd == CmdGameOverNotify && env.Code == ErrOK {
			blackSawGameOver = true
		}
	}
	if !blackSawGameOver {
		t.Fatalf("expected black to receive CmdGameOverNotify reconciliation, got %+v", blackEnvs)
	}

	binding := srv.getRoomBinding(roomID)
	if binding == nil || binding.phase != RoomPhasePostGame {
		t.Fatalf("expected friend PvP room to transition to RoomPhasePostGame, got %+v", binding)
	}
}

func TestResignReconcilesAlreadyFinishedRoomAndNeverReturnsIllegalMove(t *testing.T) {
	stub := newStubBattleBackend()
	srv := NewServer(NewHub(), NewRouter(), stub)
	defer srv.Shutdown()

	redSess := &mockSession{uid: 101, nickname: "Red"}
	blackSess := &mockSession{uid: 202, nickname: "Black"}
	srv.hub.Register(redSess)
	srv.hub.Register(blackSess)
	srv.users.EnsureUser(101, "Red")
	srv.users.EnsureUser(202, "Black")

	const roomID = "100002"
	const matchID = "M-100002-1"
	srv.bindRoom(roomID, &roomBinding{
		matchID:       matchID,
		mode:          rpc.GameModeJieqi,
		hostUID:       101,
		redUID:        101,
		blackUID:      202,
		redNickname:   "Red",
		blackNickname: "Black",
		requireReady:  true,
		phase:         RoomPhasePlaying,
	})

	stub.resignFn = func(_ context.Context, rID string, _ int64) (*rpc.GameOverInfo, error) {
		return nil, &rpc.GameAlreadyOverError{
			Info: rpc.GameOverInfo{
				RoomID:   rID,
				MatchID:  matchID,
				RedUID:   101,
				BlackUID: 202,
				Winner:   rpc.SideBlack,
				Reason:   rpc.GameOverStepTimeout,
			},
		}
	}

	payload, _ := json.Marshal(ResignReq{RoomID: roomID})
	if err := srv.handleResign(context.Background(), redSess, 9, payload); err != nil {
		t.Fatalf("handleResign returned error: %v", err)
	}

	redEnvs := decodeEnvelopes(t, redSess.sent)
	var sawGameOver bool
	for _, env := range redEnvs {
		if env.Cmd == CmdGameOverNotify && env.Code == ErrOK {
			sawGameOver = true
		}
		if env.Code == ErrIllegalMove {
			t.Fatalf("handleResign must never send ErrIllegalMove, got %+v", env)
		}
	}
	if !sawGameOver {
		t.Fatalf("expected CmdGameOverNotify reconciliation on resign, got %+v", redEnvs)
	}

	// Verify generic resign error returns ErrInvalidParam (never ErrIllegalMove).
	redSess.sent = nil
	stub.resignFn = func(_ context.Context, _ string, _ int64) (*rpc.GameOverInfo, error) {
		return nil, errors.New("player not in room")
	}
	if err := srv.handleResign(context.Background(), redSess, 10, payload); err != nil {
		t.Fatalf("handleResign returned error: %v", err)
	}
	redEnvs = decodeEnvelopes(t, redSess.sent)
	if len(redEnvs) != 1 || redEnvs[0].Code != ErrInvalidParam {
		t.Fatalf("expected ErrInvalidParam on generic resign error, got %+v", redEnvs)
	}
}

func TestLateMoveCannotResurrectPostGameOrUnboundRoom(t *testing.T) {
	stub := newStubBattleBackend()
	srv := NewServer(NewHub(), NewRouter(), stub)
	defer srv.Shutdown()

	redSess := &mockSession{uid: 101, nickname: "Red"}
	blackSess := &mockSession{uid: 202, nickname: "Black"}
	srv.hub.Register(redSess)
	srv.hub.Register(blackSess)
	srv.users.EnsureUser(101, "Red")
	srv.users.EnsureUser(202, "Black")

	const roomID = "100003"
	const matchID = "M-100003-1"
	srv.bindRoom(roomID, &roomBinding{
		matchID:       matchID,
		mode:          rpc.GameModeJieqi,
		hostUID:       101,
		redUID:        101,
		blackUID:      202,
		redNickname:   "Red",
		blackNickname: "Black",
		requireReady:  true,
		phase:         RoomPhasePlaying,
	})

	// Simulate an async timeout settling the room while SubmitMove is in flight.
	stub.submitMoveFn = func(_ context.Context, rID string, _ int64, _ rpc.Move) (*rpc.MoveOutcome, error) {
		srv.emitGameOver(rpc.GameOverInfo{
			RoomID:   rID,
			MatchID:  matchID,
			RedUID:   101,
			BlackUID: 202,
			Winner:   rpc.SideBlack,
			Reason:   rpc.GameOverStepTimeout,
		})
		return &rpc.MoveOutcome{
			Snapshot: &rpc.RoomSnapshot{
				RoomID:      rID,
				MatchID:     matchID,
				State:       rpc.RoomStatePlaying,
				Mode:        rpc.GameModeJieqi,
				SeqVersion:  2,
				CurrentTurn: rpc.SideBlack,
				MoveCount:   1,
				RedPlayer:   rpc.PlayerView{UID: 101, Nickname: "Red"},
				BlackPlayer: rpc.PlayerView{UID: 202, Nickname: "Black"},
			},
		}, nil
	}

	payload, _ := json.Marshal(MoveReq{
		RoomID: roomID,
		From:   rpc.Position{Row: 9, Col: 0},
		To:     rpc.Position{Row: 8, Col: 0},
	})
	if err := srv.handleMove(context.Background(), redSess, 11, payload); err != nil {
		t.Fatalf("handleMove returned error: %v", err)
	}

	binding := srv.getRoomBinding(roomID)
	if binding == nil || binding.phase != RoomPhasePostGame {
		t.Fatalf("late move resurrected room phase; want RoomPhasePostGame, got %+v", binding)
	}

	for _, env := range decodeEnvelopes(t, redSess.sent) {
		if env.Cmd == CmdMoveBroadcast && env.Code == ErrOK {
			t.Fatalf("late move must not broadcast CmdMoveBroadcast after GameOver: %+v", env)
		}
	}
	for _, env := range decodeEnvelopes(t, blackSess.sent) {
		if env.Cmd == CmdMoveBroadcast && env.Code == ErrOK {
			t.Fatalf("late move must not broadcast CmdMoveBroadcast to opponent after GameOver: %+v", env)
		}
	}
}

func TestRoomSnapshotReconcilesFinishedRoom(t *testing.T) {
	stub := newStubBattleBackend()
	srv := NewServer(NewHub(), NewRouter(), stub)
	defer srv.Shutdown()

	redSess := &mockSession{uid: 101, nickname: "Red"}
	blackSess := &mockSession{uid: 202, nickname: "Black"}
	srv.hub.Register(redSess)
	srv.hub.Register(blackSess)
	srv.users.EnsureUser(101, "Red")
	srv.users.EnsureUser(202, "Black")

	const roomID = "100004"
	const matchID = "M-100004-1"
	srv.bindRoom(roomID, &roomBinding{
		matchID:       matchID,
		mode:          rpc.GameModeJieqi,
		hostUID:       101,
		redUID:        101,
		blackUID:      202,
		redNickname:   "Red",
		blackNickname: "Black",
		requireReady:  true,
		phase:         RoomPhasePlaying,
	})

	stub.getSnapshotFn = func(_ context.Context, rID string, _ int64) (*rpc.RoomSnapshot, error) {
		return &rpc.RoomSnapshot{
			RoomID:         rID,
			MatchID:        matchID,
			State:          rpc.RoomStateFinished,
			Mode:           rpc.GameModeJieqi,
			Winner:         rpc.SideBlack,
			GameOverReason: rpc.GameOverStepTimeout,
			RedPlayer:      rpc.PlayerView{UID: 101, Nickname: "Red"},
			BlackPlayer:    rpc.PlayerView{UID: 202, Nickname: "Black"},
		}, nil
	}

	payload, _ := json.Marshal(RoomSnapshotReq{RoomID: roomID})
	if err := srv.handleRoomSnapshot(context.Background(), redSess, 12, payload); err != nil {
		t.Fatalf("handleRoomSnapshot returned error: %v", err)
	}

	var sawGameOver bool
	for _, env := range decodeEnvelopes(t, redSess.sent) {
		if env.Cmd == CmdGameOverNotify && env.Code == ErrOK {
			sawGameOver = true
		}
	}
	if !sawGameOver {
		t.Fatalf("expected handleRoomSnapshot to trigger CmdGameOverNotify reconciliation")
	}

	binding := srv.getRoomBinding(roomID)
	if binding == nil || binding.phase != RoomPhasePostGame {
		t.Fatalf("expected RoomPhasePostGame after snapshot reconciliation, got %+v", binding)
	}
}
