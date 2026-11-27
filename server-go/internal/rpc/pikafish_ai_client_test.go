package rpc

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestPikafishFakeUCIHelper is a cross-platform helper subprocess invoked by
// PikafishAIClient unit tests via `os.Args[0] -test.run=TestPikafishFakeUCIHelper`.
func TestPikafishFakeUCIHelper(t *testing.T) {
	mode := os.Getenv("GO_WANT_FAKE_PIKAFISH_MODE")
	if mode == "" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	markerFile := os.Getenv("GO_FAKE_PIKAFISH_CRASH_MARKER")
	goCount := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case line == "uci":
			fmt.Println("id name FakePikaJieQi")
			fmt.Println("uciok")
		case line == "isready":
			fmt.Println("readyok")
		case strings.HasPrefix(line, "setoption "):
			// Acknowledge silently per UCI spec.
		case strings.HasPrefix(line, "position "):
			// Stored implicitly for next go.
		case strings.HasPrefix(line, "go "):
			goCount++
			switch mode {
			case "normal":
				fmt.Println("info depth 4 nodes 12345 score cp 200 pv a3a4")
				fmt.Println("bestmove a3a4")
			case "slow":
				if goCount == 1 {
					// First search blocks until client sends "stop" on timeout.
					for scanner.Scan() {
						if strings.TrimSpace(scanner.Text()) == "stop" {
							fmt.Println("info depth 1 nodes 42 score cp 10 pv a3a4")
							fmt.Println("bestmove a3a4")
							break
						}
					}
				} else {
					// Subsequent search on the same process must receive a clean new move.
					fmt.Println("info depth 3 nodes 777 score cp 120 pv e3e4")
					fmt.Println("bestmove e3e4")
				}
			case "flood":
				// Emit >256 lines to exercise full-channel shutdown without deadlock.
				for i := 0; i < 400; i++ {
					fmt.Printf("info depth 1 nodes %d score cp 0 pv a3a4\n", i)
				}
				for scanner.Scan() {
					if strings.TrimSpace(scanner.Text()) == "quit" {
						os.Exit(0)
					}
				}
			case "crash-once":
				if markerFile != "" {
					if _, err := os.Stat(markerFile); os.IsNotExist(err) {
						_ = os.WriteFile(markerFile, []byte("crashed"), 0o600)
						os.Exit(2)
					}
				}
				fmt.Println("info depth 3 nodes 888 score cp -150 pv c6c5")
				fmt.Println("bestmove c6c5")
			}
		case line == "quit":
			os.Exit(0)
		}
	}
	os.Exit(0)
}

func TestMoveUCIRoundTrip(t *testing.T) {
	cases := []struct {
		mv  Move
		uci string
	}{
		{Move{From: Position{Row: 6, Col: 0}, To: Position{Row: 5, Col: 0}}, "a3a4"},
		{Move{From: Position{Row: 9, Col: 4}, To: Position{Row: 8, Col: 4}}, "e0e1"},
		{Move{From: Position{Row: 0, Col: 8}, To: Position{Row: 9, Col: 8}}, "i9i0"},
		{Move{From: Position{Row: 7, Col: 1}, To: Position{Row: 7, Col: 4}}, "b2e2"},
	}
	for _, tc := range cases {
		if got := MoveToUCI(tc.mv); got != tc.uci {
			t.Errorf("MoveToUCI(%+v) = %q, want %q", tc.mv, got, tc.uci)
		}
		parsed, err := UCIToMove(tc.uci)
		if err != nil {
			t.Fatalf("UCIToMove(%q) unexpected error: %v", tc.uci, err)
		}
		if parsed != tc.mv {
			t.Errorf("UCIToMove(%q) = %+v, want %+v", tc.uci, parsed, tc.mv)
		}
	}

	for _, bad := range []string{"", "a3", "j3a4", "a3a3", "a3k4", "a3a:"} {
		if _, err := UCIToMove(bad); err == nil {
			t.Errorf("UCIToMove(%q) succeeded, want error", bad)
		}
	}
	if got := MoveToUCI(Move{From: Position{Row: -1, Col: 0}, To: Position{Row: 0, Col: 0}}); got != "" {
		t.Errorf("MoveToUCI(out-of-bounds) = %q, want empty", got)
	}
}

func TestRoomSnapshotToPikafishFEN(t *testing.T) {
	// 1. Opening position must match Pikafish jieqi_old StartFEN verbatim.
	startSnap := buildInitialSanitizedJieqiSnapshot()
	gotStart := RoomSnapshotToPikafishFEN(startSnap, SideRed)
	if gotStart != PikafishStartFEN {
		t.Fatalf("opening FEN =\n%q\nwant:\n%q", gotStart, PikafishStartFEN)
	}

	// 2. Fog-of-War test: a revealed Red Chariot on (5,0), a revealed Black
	//    Cannon captured by Red, and a hidden Red piece captured by Black.
	//    Hidden piece with corrupted Type must STILL emit 'X' and NOT leak.
	midSnap := &RoomSnapshot{
		Mode:        GameModeJieqi,
		CurrentTurn: SideBlack,
		MoveCount:   3,
		Pieces: []VisiblePiece{
			{PieceID: 1, Side: SideRed, Type: PieceGeneral, IsHidden: false, Row: 9, Col: 4},
			{PieceID: 2, Side: SideBlack, Type: PieceGeneral, IsHidden: false, Row: 0, Col: 4},
			{PieceID: 3, Side: SideRed, Type: PieceChariot, IsHidden: false, Row: 5, Col: 0},
			{PieceID: 4, Side: SideRed, Type: PieceChariot, IsHidden: true, Row: 9, Col: 0}, // IsHidden=true MUST mask Type!
			{PieceID: 5, Side: SideBlack, Type: PieceHidden, IsHidden: true, Row: 0, Col: 0},
		},
		RedCaptured:   []PieceType{PieceCannon, PieceHidden}, // Red captured 1 revealed Black Cannon + 1 hidden Black piece.
		BlackCaptured: []PieceType{PieceSoldier, PieceHidden},
	}
	gotMid := RoomSnapshotToPikafishFEN(midSnap, SideBlack)
	wantMid := "x3k4/9/9/9/9/R8/9/9/9/X3K4 b R1A2C2P4N2B2r2a2c1p5n2b2 0 2"
	if gotMid != wantMid {
		t.Fatalf("midgame FEN =\n%q\nwant:\n%q", gotMid, wantMid)
	}

	// 3. Endgame with zero hidden pieces remaining must emit "-" for the rest pool.
	endSnap := &RoomSnapshot{
		Mode:        GameModeJieqi,
		CurrentTurn: SideRed,
		MoveCount:   40,
		Pieces: []VisiblePiece{
			{PieceID: 1, Side: SideRed, Type: PieceGeneral, IsHidden: false, Row: 9, Col: 4},
			{PieceID: 2, Side: SideBlack, Type: PieceGeneral, IsHidden: false, Row: 0, Col: 4},
			{PieceID: 3, Side: SideRed, Type: PieceChariot, IsHidden: false, Row: 8, Col: 4},
		},
	}
	gotEnd := RoomSnapshotToPikafishFEN(endSnap, SideRed)
	wantEnd := "4k4/9/9/9/9/9/9/9/4R4/4K4 w - 0 21"
	if gotEnd != wantEnd {
		t.Fatalf("endgame FEN =\n%q\nwant:\n%q", gotEnd, wantEnd)
	}

	// 4. Captured hidden pieces now expose their real piece type in captured trays
	//    and are accurately deducted from the unknown pool without underflowing.
	capHiddenSnap := &RoomSnapshot{
		Mode:        GameModeJieqi,
		CurrentTurn: SideRed,
		MoveCount:   6,
		Pieces: []VisiblePiece{
			{PieceID: 1, Side: SideRed, Type: PieceGeneral, IsHidden: false, Row: 9, Col: 4},
			{PieceID: 2, Side: SideBlack, Type: PieceGeneral, IsHidden: false, Row: 0, Col: 4},
			{PieceID: 3, Side: SideRed, Type: PieceHidden, IsHidden: true, Row: 9, Col: 0},
			{PieceID: 4, Side: SideBlack, Type: PieceHidden, IsHidden: true, Row: 0, Col: 0},
		},
		// 3 Black Chariots exceeds standard count (2); must clamp at 0 without negative digits.
		RedCaptured:         []PieceType{PieceChariot, PieceChariot, PieceChariot, PieceHorse},
		RedCapturedHidden:   []bool{true, true, false, true},
		BlackCaptured:       []PieceType{PieceAdvisor},
		BlackCapturedHidden: []bool{true},
	}
	gotCapHidden := RoomSnapshotToPikafishFEN(capHiddenSnap, SideRed)
	wantCapHidden := "x3k4/9/9/9/9/9/9/9/9/X3K4 w R2A1C2P5N2B2a2c2p5n1b2 0 4"
	if gotCapHidden != wantCapHidden {
		t.Fatalf("captured-hidden FEN =\n%q\nwant:\n%q", gotCapHidden, wantCapHidden)
	}
}

func TestScoreToRedWinrate(t *testing.T) {
	if wr := ScoreToRedWinrate("cp", 0, SideRed); wr < 0.49 || wr > 0.51 {
		t.Errorf("cp 0 winrate = %f, want ~0.5", wr)
	}
	if wr := ScoreToRedWinrate("cp", 400, SideRed); wr <= 0.70 || wr >= 0.76 {
		t.Errorf("red +400cp winrate = %f, want ~0.73", wr)
	}
	if wr := ScoreToRedWinrate("cp", 400, SideBlack); wr <= 0.24 || wr >= 0.30 {
		t.Errorf("black +400cp winrate = %f, want ~0.27", wr)
	}
	if wr := ScoreToRedWinrate("mate", 3, SideRed); wr < 0.99 {
		t.Errorf("red mate +3 winrate = %f, want >0.99", wr)
	}
	if wr := ScoreToRedWinrate("mate", 3, SideBlack); wr > 0.01 {
		t.Errorf("black mate +3 winrate = %f, want <0.01", wr)
	}
}

func newFakePikafishClient(t *testing.T, mode string) *PikafishAIClient {
	t.Helper()
	t.Setenv("GO_WANT_FAKE_PIKAFISH_MODE", mode)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	client, err := NewPikafishAIClient(exe, WithPikafishArgs("-test.run=TestPikafishFakeUCIHelper"))
	if err != nil {
		t.Fatalf("NewPikafishAIClient(%s): %v", mode, err)
	}
	return client
}

func TestPikafishAIClientFakeNormalTimeoutAndCrashRecovery(t *testing.T) {
	snap := buildInitialSanitizedJieqiSnapshot()

	t.Run("normal", func(t *testing.T) {
		client := newFakePikafishClient(t, "normal")
		defer client.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		res, err := client.ComputeAIMove(ctx, AIMoveRequest{
			Snapshot:   snap,
			AISide:     SideRed,
			Difficulty: AIDifficultyMedium,
		})
		if err != nil {
			t.Fatalf("ComputeAIMove error = %v", err)
		}
		if gotUCI := MoveToUCI(res.BestMove); gotUCI != "a3a4" {
			t.Errorf("BestMove = %q, want a3a4", gotUCI)
		}
		if res.SearchDepth != 4 || res.NodesSearched != 12345 {
			t.Errorf("telemetry = (depth=%d, nodes=%d), want (4, 12345)", res.SearchDepth, res.NodesSearched)
		}
		if res.WinrateEstimate <= 0.55 {
			t.Errorf("WinrateEstimate = %f, want > 0.55 for +200cp Red", res.WinrateEstimate)
		}
	})

	t.Run("timeout_sends_stop_and_reuses_cleanly", func(t *testing.T) {
		client := newFakePikafishClient(t, "slow")
		defer client.Close()

		ctx1, cancel1 := context.WithTimeout(context.Background(), 80*time.Millisecond)
		defer cancel1()

		_, err := client.ComputeAIMove(ctx1, AIMoveRequest{
			Snapshot:   snap,
			AISide:     SideRed,
			Difficulty: AIDifficultyMaster,
		})
		if err == nil {
			t.Fatalf("expected deadline error from slow fake UCI engine")
		}

		// Reusing the same client immediately after stop must yield the new move
		// with no stale bestmove/info lines leaking from the aborted search.
		ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel2()
		res2, err2 := client.ComputeAIMove(ctx2, AIMoveRequest{
			Snapshot:   snap,
			AISide:     SideRed,
			Difficulty: AIDifficultyMaster,
		})
		if err2 != nil {
			t.Fatalf("second ComputeAIMove after stop error = %v", err2)
		}
		if gotUCI := MoveToUCI(res2.BestMove); gotUCI != "e3e4" {
			t.Errorf("second BestMove after stop = %q, want e3e4 (no stale output)", gotUCI)
		}
	})

	t.Run("flood_shutdown_no_deadlock", func(t *testing.T) {
		client := newFakePikafishClient(t, "flood")
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
		defer cancel()
		_, _ = client.ComputeAIMove(ctx, AIMoveRequest{
			Snapshot:   snap,
			AISide:     SideRed,
			Difficulty: AIDifficultyEasy,
		})
		done := make(chan struct{})
		go func() {
			_ = client.Close()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatalf("Close() deadlocked when engine flooded >256 output lines")
		}
	})

	t.Run("crash_auto_restart", func(t *testing.T) {
		marker := t.TempDir() + "/crashed.flag"
		t.Setenv("GO_FAKE_PIKAFISH_CRASH_MARKER", marker)
		client := newFakePikafishClient(t, "crash-once")
		defer client.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		res, err := client.ComputeAIMove(ctx, AIMoveRequest{
			Snapshot:   snap,
			AISide:     SideBlack,
			Difficulty: AIDifficultyEasy,
		})
		if err != nil {
			t.Fatalf("expected automatic restart after crash, got error = %v", err)
		}
		if gotUCI := MoveToUCI(res.BestMove); gotUCI != "c6c5" {
			t.Errorf("BestMove after restart = %q, want c6c5", gotUCI)
		}
		// Black -150cp means Red advantage -> winrate > 0.5.
		if res.WinrateEstimate <= 0.55 {
			t.Errorf("WinrateEstimate = %f, want > 0.55", res.WinrateEstimate)
		}
	})
}

func TestPikafishAIClientRealBinaryLive(t *testing.T) {
	binPath := strings.TrimSpace(os.Getenv("PIKAFISH_TEST_BIN"))
	if binPath == "" {
		t.Skip("set PIKAFISH_TEST_BIN to run live Pikafish jieqi_old UCI integration test")
	}

	client, err := NewPikafishAIClient(binPath)
	if err != nil {
		t.Fatalf("NewPikafishAIClient(%q): %v", binPath, err)
	}
	defer client.Close()

	snap := buildInitialSanitizedJieqiSnapshot()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	for _, diff := range []AIDifficulty{AIDifficultyEasy, AIDifficultyMedium, AIDifficultyMaster} {
		res, err := client.ComputeAIMove(ctx, AIMoveRequest{
			Snapshot:     snap,
			AISide:       SideRed,
			Difficulty:   diff,
			TimeBudgetMs: 150,
		})
		if err != nil {
			t.Fatalf("real Pikafish ComputeAIMove(diff=%d) error = %v", diff, err)
		}
		uci := MoveToUCI(res.BestMove)
		if len(uci) != 4 {
			t.Fatalf("real Pikafish returned invalid move %+v", res.BestMove)
		}
		if res.WinrateEstimate < 0 || res.WinrateEstimate > 1 {
			t.Fatalf("real Pikafish winrate = %f, want [0,1]", res.WinrateEstimate)
		}
	}

	// Verify endgame FEN with empty hidden pool ("-") also returns a legal move.
	endSnap := &RoomSnapshot{
		Mode:        GameModeJieqi,
		CurrentTurn: SideRed,
		MoveCount:   30,
		Pieces: []VisiblePiece{
			{PieceID: 1, Side: SideRed, Type: PieceGeneral, IsHidden: false, Row: 9, Col: 4},
			{PieceID: 2, Side: SideBlack, Type: PieceGeneral, IsHidden: false, Row: 0, Col: 4},
			{PieceID: 3, Side: SideRed, Type: PieceChariot, IsHidden: false, Row: 8, Col: 4},
		},
	}
	endRes, err := client.ComputeAIMove(ctx, AIMoveRequest{
		Snapshot:   endSnap,
		AISide:     SideRed,
		Difficulty: AIDifficultyEasy,
	})
	if err != nil {
		t.Fatalf("real Pikafish endgame ComputeAIMove error = %v", err)
	}
	if len(MoveToUCI(endRes.BestMove)) != 4 {
		t.Fatalf("real Pikafish endgame move invalid: %+v", endRes.BestMove)
	}

	// Verify EvaluateReplay works end-to-end against the real binary.
	curve, err := client.EvaluateReplay(ctx, GameModeJieqi, []Move{
		{From: Position{Row: 6, Col: 0}, To: Position{Row: 5, Col: 0}},
	}, []PieceType{PieceChariot})
	if err != nil {
		t.Fatalf("real Pikafish EvaluateReplay error = %v", err)
	}
	if len(curve) != 2 {
		t.Fatalf("len(EvaluateReplay) = %d, want 2", len(curve))
	}
}
