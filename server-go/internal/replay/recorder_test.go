package replay

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"xiangqi-arena/internal/rpc"
)

func TestRecorderLifecycleAndDiskPersistence(t *testing.T) {
	dir := t.TempDir()
	rec, err := NewRecorder(dir)
	if err != nil {
		t.Fatalf("NewRecorder(%q) error = %v", dir, err)
	}

	const matchID = "M-PVE-0001-1700000001"
	if err := rec.StartGame(StartGameParams{
		MatchID:       matchID,
		RoomID:        "PVE-0001",
		Mode:          rpc.GameModeJieqi,
		IsPvE:         true,
		AIEngine:      "pikafish-jieqi",
		AIDifficulty:  rpc.AIDifficultyMaster,
		UnlimitedTime: true,
		RedPlayer:     PlayerInfo{UID: 101, Nickname: "棋手甲", ELO: 1200},
		BlackPlayer:   PlayerInfo{UID: -900001, Nickname: "揭棋AI·大师", ELO: 1800, IsBot: true},
		InitialFEN:    rpc.PikafishStartFEN,
		StartedAtMs:   1700000000000,
	}); err != nil {
		t.Fatalf("StartGame error = %v", err)
	}

	if err := rec.RecordMove(matchID, MoveParams{
		Side:          rpc.SideRed,
		ActorUID:      101,
		Move:          rpc.Move{From: rpc.Position{Row: 6, Col: 0}, To: rpc.Position{Row: 5, Col: 0}},
		FENBefore:     rpc.PikafishStartFEN,
		FENAfter:      "xxxxkxxxx/9/1x5x1/x1x1x1x1x/9/R8/2X1X1X1X/1X5X1/9/XXXXKXXXX b R1A2C2P5N2B2r2a2c2p5n2b2 0 1",
		Revealed:      true,
		RevealedPiece: rpc.PieceChariot,
		Captured:      false,
		IsCheck:       false,
		ElapsedMs:     1450,
		TimestampMs:   1700000001450,
	}); err != nil {
		t.Fatalf("RecordMove ply 1 error = %v", err)
	}

	if err := rec.FinishGame(matchID, FinishGameParams{
		Winner:        rpc.SideRed,
		EndReason:     rpc.GameOverResign,
		RedELODelta:   16,
		BlackELODelta: -16,
		FinishedAtMs:  1700000010000,
	}); err != nil {
		t.Fatalf("FinishGame error = %v", err)
	}

	// Verify file exists on disk and reloads cleanly in a new Recorder instance.
	if _, err := os.Stat(filepath.Join(dir, matchID+".json")); err != nil {
		t.Fatalf("persisted replay json missing: %v", err)
	}

	reloaded, err := NewRecorder(dir)
	if err != nil {
		t.Fatalf("reload NewRecorder error = %v", err)
	}
	got, ok := reloaded.Get(matchID)
	if !ok || got == nil {
		t.Fatalf("Get(%q) not found after reload", matchID)
	}
	if got.SchemaVersion != SchemaVersion || !got.IsPvE || !got.UnlimitedTime || got.AIEngine != "pikafish-jieqi" {
		t.Fatalf("unexpected reloaded metadata: %+v", got)
	}
	if len(got.Moves) != 1 || got.Moves[0].UCI != "a3a4" || got.Moves[0].RevealedPiece != "chariot" {
		t.Fatalf("unexpected reloaded moves: %+v", got.Moves)
	}
	if got.Winner != "red" || got.EndReason != "resign" || got.RedELODelta != 16 {
		t.Fatalf("unexpected reloaded outcome: winner=%q reason=%q delta=%d", got.Winner, got.EndReason, got.RedELODelta)
	}

	list := reloaded.List(10)
	if len(list) != 1 || list[0].MatchID != matchID || list[0].MoveCount != 1 {
		t.Fatalf("unexpected List(10): %+v", list)
	}
}

func TestRecorderRejectsPathTraversalMatchIDs(t *testing.T) {
	rec, err := NewRecorder(t.TempDir())
	if err != nil {
		t.Fatalf("NewRecorder error = %v", err)
	}

	badIDs := []string{
		"",
		"../secret",
		"..\\secret",
		"a/b",
		"a\\b",
		".hidden",
		"foo..bar",
		"match id with spaces",
	}
	for _, id := range badIDs {
		if err := rec.StartGame(StartGameParams{MatchID: id}); err == nil {
			t.Errorf("StartGame(%q) succeeded, want error", id)
		}
		if _, ok := rec.Get(id); ok {
			t.Errorf("Get(%q) returned ok=true, want false", id)
		}
	}
}

func TestRecorderConcurrentWritesAndReads(t *testing.T) {
	rec, err := NewRecorder(t.TempDir())
	if err != nil {
		t.Fatalf("NewRecorder error = %v", err)
	}

	const numGames = 8
	var wg sync.WaitGroup
	for g := 0; g < numGames; g++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			id := fmt.Sprintf("M-CONC-%02d", idx)
			if err := rec.StartGame(StartGameParams{
				MatchID:     id,
				RoomID:      fmt.Sprintf("R-%02d", idx),
				StartedAtMs: int64(1700000000000 + idx*1000),
			}); err != nil {
				t.Errorf("StartGame(%s): %v", id, err)
				return
			}
			for ply := 0; ply < 5; ply++ {
				if err := rec.RecordMove(id, MoveParams{
					Side:     rpc.SideRed,
					ActorUID: int64(100 + idx),
					Move:     rpc.Move{From: rpc.Position{Row: 6, Col: 0}, To: rpc.Position{Row: 5, Col: 0}},
				}); err != nil {
					t.Errorf("RecordMove(%s): %v", id, err)
					return
				}
				_ = rec.List(4)
				_, _ = rec.Get(id)
			}
			if err := rec.FinishGame(id, FinishGameParams{
				Winner:    rpc.SideRed,
				EndReason: rpc.GameOverCheckmate,
			}); err != nil {
				t.Errorf("FinishGame(%s): %v", id, err)
			}
		}(g)
	}
	wg.Wait()

	summaries := rec.List(20)
	if len(summaries) != numGames {
		t.Fatalf("len(List) = %d, want %d", len(summaries), numGames)
	}
	// Newest StartedAt must come first.
	if summaries[0].MatchID != "M-CONC-07" {
		t.Fatalf("List[0].MatchID = %q, want M-CONC-07", summaries[0].MatchID)
	}
	for _, s := range summaries {
		if s.MoveCount != 5 {
			t.Errorf("match %s MoveCount = %d, want 5", s.MatchID, s.MoveCount)
		}
	}
}

func TestRecorderPopMovesAndPersistence(t *testing.T) {
	dir := t.TempDir()
	rec, err := NewRecorder(dir)
	if err != nil {
		t.Fatalf("NewRecorder error = %v", err)
	}

	const matchID = "M-UNDO-001"
	if err := rec.StartGame(StartGameParams{
		MatchID:     matchID,
		RoomID:      "PVE-0001",
		IsPvE:       true,
		StartedAtMs: 1700000000000,
	}); err != nil {
		t.Fatalf("StartGame error = %v", err)
	}

	for i := 0; i < 3; i++ {
		if err := rec.RecordMove(matchID, MoveParams{
			Side:              rpc.SideRed,
			ActorUID:          101,
			Move:              rpc.Move{From: rpc.Position{Row: 6, Col: int32(i * 2)}, To: rpc.Position{Row: 5, Col: int32(i * 2)}},
			Captured:          i == 2,
			CapturedPiece:     rpc.PieceHorse,
			CapturedWasHidden: i == 2,
		}); err != nil {
			t.Fatalf("RecordMove %d error = %v", i, err)
		}
	}

	if err := rec.PopMoves(matchID, 2); err != nil {
		t.Fatalf("PopMoves(2) error = %v", err)
	}

	reloaded, err := NewRecorder(dir)
	if err != nil {
		t.Fatalf("reload NewRecorder error = %v", err)
	}
	got, ok := reloaded.Get(matchID)
	if !ok || len(got.Moves) != 1 || got.Moves[0].Ply != 1 {
		t.Fatalf("after PopMoves(2) moves = %+v, want 1 move", got)
	}

	if err := rec.PopMoves(matchID, 5); err != nil {
		t.Fatalf("PopMoves(5) error = %v", err)
	}
	got, _ = rec.Get(matchID)
	if len(got.Moves) != 0 {
		t.Fatalf("after PopMoves(5) len(Moves) = %d, want 0", len(got.Moves))
	}
}
