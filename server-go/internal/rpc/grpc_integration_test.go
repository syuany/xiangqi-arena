//go:build grpcproto

package rpc

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestGRPCBattleClientLive(t *testing.T) {
	addr := os.Getenv("BATTLE_GRPC_TEST_ADDR")
	if addr == "" {
		t.Skip("set BATTLE_GRPC_TEST_ADDR (e.g. 127.0.0.1:50051) to run live gRPC integration test")
	}

	client, err := DialGRPCBattleClient(addr)
	if err != nil {
		t.Fatalf("dial grpc: %v", err)
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	snap, err := client.CreateRoom(ctx, CreateRoomParams{
		RoomID:        "grpc-room-1",
		MatchID:       "grpc-match-1",
		Mode:          GameModeJieqi,
		RedUID:        301,
		RedNickname:   "RedGRPC",
		BlackUID:      302,
		BlackNickname: "BlackGRPC",
		StepTimeoutMs: 30000,
	})
	if err != nil {
		t.Fatalf("CreateRoom via gRPC failed: %v", err)
	}
	if len(snap.Pieces) != 32 {
		t.Fatalf("expected 32 pieces, got %d", len(snap.Pieces))
	}
	for _, p := range snap.Pieces {
		if p.IsHidden && p.Type != PieceHidden {
			t.Fatalf("SECURITY VIOLATION: hidden piece leaked type=%d over gRPC", p.Type)
		}
	}

	outcome, err := client.SubmitMove(ctx, "grpc-room-1", 301, Move{
		From: Position{Row: 6, Col: 0},
		To:   Position{Row: 5, Col: 0},
	})
	if err != nil {
		t.Fatalf("SubmitMove via gRPC failed: %v", err)
	}
	if !outcome.Revealed || outcome.RevealedPiece == PieceHidden || outcome.RevealedPiece == PieceNone {
		t.Fatalf("expected revealed real piece, got %+v", outcome)
	}

	undoneSnap, err := client.UndoMove(ctx, "grpc-room-1", 301, 1)
	if err != nil {
		t.Fatalf("UndoMove via gRPC failed: %v", err)
	}
	if undoneSnap.MoveCount != 0 || undoneSnap.CurrentTurn != SideRed {
		t.Fatalf("unexpected snapshot after gRPC UndoMove: move_count=%d turn=%d", undoneSnap.MoveCount, undoneSnap.CurrentTurn)
	}

	over, err := client.Resign(ctx, "grpc-room-1", 302)
	if err != nil {
		t.Fatalf("Resign via gRPC failed: %v", err)
	}
	if over.Winner != SideRed || over.Reason != GameOverResign {
		t.Fatalf("unexpected resign result: %+v", over)
	}
}
