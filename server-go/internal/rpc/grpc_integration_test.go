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

func TestGRPCAIClientLive(t *testing.T) {
	aiAddr := os.Getenv("AI_GRPC_TEST_ADDR")
	if aiAddr == "" {
		t.Skip("set AI_GRPC_TEST_ADDR (e.g. 127.0.0.1:50052) to run live AI gRPC integration test")
	}

	aiClient, err := DialGRPCAIClient(aiAddr)
	if err != nil {
		t.Fatalf("dial ai grpc: %v", err)
	}
	defer aiClient.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// If BATTLE_GRPC_TEST_ADDR is also set, fetch a real room snapshot from
	// battle_server, compute a move on ai_server, and submit it back to
	// battle_server to validate full dual-gRPC end-to-end consistency!
	var snap *RoomSnapshot
	battleAddr := os.Getenv("BATTLE_GRPC_TEST_ADDR")
	var battleClient *GRPCBattleClient
	if battleAddr != "" {
		battleClient, err = DialGRPCBattleClient(battleAddr)
		if err != nil {
			t.Fatalf("dial battle grpc: %v", err)
		}
		defer battleClient.Close()
		snap, err = battleClient.CreateRoom(ctx, CreateRoomParams{
			RoomID:        "grpc-ai-room-1",
			MatchID:       "grpc-ai-match-1",
			Mode:          GameModeJieqi,
			RedUID:        401,
			RedNickname:   "HumanRed",
			BlackUID:      -90401,
			BlackNickname: "AIBlack",
			StepTimeoutMs: 30000,
		})
		if err != nil {
			t.Fatalf("CreateRoom via battle gRPC failed: %v", err)
		}
	} else {
		snap = &RoomSnapshot{
			Mode:        GameModeJieqi,
			CurrentTurn: SideRed,
			Pieces: []VisiblePiece{
				{PieceID: 1, Side: SideRed, Type: PieceGeneral, IsHidden: false, Row: 9, Col: 4},
				{PieceID: 2, Side: SideBlack, Type: PieceGeneral, IsHidden: false, Row: 0, Col: 3},
				{PieceID: 3, Side: SideRed, Type: PieceHidden, IsHidden: true, Row: 6, Col: 0},
				{PieceID: 4, Side: SideBlack, Type: PieceHidden, IsHidden: true, Row: 3, Col: 0},
			},
		}
	}

	for _, diff := range []AIDifficulty{AIDifficultyEasy, AIDifficultyMedium, AIDifficultyMaster} {
		res, aiErr := aiClient.ComputeAIMove(ctx, AIMoveRequest{
			Snapshot:     snap,
			AISide:       SideRed,
			Difficulty:   diff,
			TimeBudgetMs: 300,
		})
		if aiErr != nil {
			t.Fatalf("ComputeAIMove(diff=%d) error = %v", diff, aiErr)
		}
		if res.NodesSearched <= 0 || res.SearchDepth < 1 {
			t.Fatalf("ComputeAIMove(diff=%d) invalid telemetry: %+v", diff, res)
		}
		if res.WinrateEstimate < 0 || res.WinrateEstimate > 1 {
			t.Fatalf("ComputeAIMove(diff=%d) winrate = %f, want [0,1]", diff, res.WinrateEstimate)
		}
	}

	// Submit Master AI's chosen move back to live battle_server to confirm 100% legality.
	if battleClient != nil {
		res, aiErr := aiClient.ComputeAIMove(ctx, AIMoveRequest{
			Snapshot:     snap,
			AISide:       SideRed,
			Difficulty:   AIDifficultyMaster,
			TimeBudgetMs: 300,
		})
		if aiErr != nil {
			t.Fatalf("ComputeAIMove(master) error = %v", aiErr)
		}
		outcome, mvErr := battleClient.SubmitMove(ctx, "grpc-ai-room-1", 401, res.BestMove)
		if mvErr != nil {
			t.Fatalf("battle_server rejected AI move %+v: %v", res.BestMove, mvErr)
		}
		if !outcome.Revealed {
			t.Fatalf("expected initial AI move to reveal a hidden piece, got %+v", outcome)
		}

		winrates, repErr := aiClient.EvaluateReplay(ctx, GameModeJieqi, []Move{res.BestMove}, []PieceType{outcome.RevealedPiece})
		if repErr != nil {
			t.Fatalf("EvaluateReplay error = %v", repErr)
		}
		if len(winrates) != 2 {
			t.Fatalf("len(EvaluateReplay) = %d, want 2", len(winrates))
		}
	}
}
