package rpc

import (
	"context"
	"errors"
)

// AIDifficulty represents the search strength tier of the C++ Jieqi AI engine.
type AIDifficulty int32

const (
	// AIDifficultyEasy uses shallow search with mild top-K move randomization.
	AIDifficultyEasy AIDifficulty = 1
	// AIDifficultyMedium uses iterative-deepening Alpha-Beta with quiescence and TT.
	AIDifficultyMedium AIDifficulty = 2
	// AIDifficultyMaster uses multi-threaded determinized information-set search.
	AIDifficultyMaster AIDifficulty = 3
)

// AIMoveRequest specifies the sanitized inputs for computing an AI move.
type AIMoveRequest struct {
	RoomID        string
	Snapshot      *RoomSnapshot
	AISide        Side
	Difficulty    AIDifficulty
	TimeBudgetMs  int32
	WorkerThreads int32
}

// AIMoveResult holds the best legal move and search telemetry returned by the AI.
type AIMoveResult struct {
	BestMove        Move    `json:"best_move"`
	WinrateEstimate float32 `json:"winrate_estimate"`
	SearchDepth     int32   `json:"search_depth"`
	NodesSearched   int64   `json:"nodes_searched"`
	ElapsedMs       int32   `json:"elapsed_ms"`
}

// AIBackend abstracts Go Gateway calls to the C++ Jieqi AI engine:
// - SubprocessBattleClient routes via the local C++ battle_bridge process;
// - GRPCAIClient routes via gRPC to the Linux C++ ai_server (:50052).
type AIBackend interface {
	Target() string
	ComputeAIMove(ctx context.Context, req AIMoveRequest) (*AIMoveResult, error)
	Close() error
}

// ComputeAIMove invokes the C++ SearchEngine inside battle_bridge using the
// room's sanitized FullSnapshotFor(0) view (never exposes hidden identities).
func (c *SubprocessBattleClient) ComputeAIMove(ctx context.Context, req AIMoveRequest) (*AIMoveResult, error) {
	if req.RoomID == "" {
		return nil, errors.New("room_id is required for bridge ComputeAIMove")
	}
	diff := req.Difficulty
	if diff < AIDifficultyEasy || diff > AIDifficultyMaster {
		diff = AIDifficultyMedium
	}
	budget := req.TimeBudgetMs
	if budget <= 0 {
		budget = 800
	}
	payload := map[string]any{
		"op":             "compute_ai_move",
		"room_id":        req.RoomID,
		"ai_side":        int32(req.AISide),
		"difficulty":     int32(diff),
		"time_budget_ms": budget,
	}
	if req.WorkerThreads > 0 {
		payload["worker_threads"] = req.WorkerThreads
	}

	resp, err := c.call(ctx, payload)
	if err != nil {
		return nil, err
	}
	return &AIMoveResult{
		BestMove: Move{
			From: Position{Row: resp.FromRow, Col: resp.FromCol},
			To:   Position{Row: resp.ToRow, Col: resp.ToCol},
		},
		WinrateEstimate: resp.WinrateEstimate,
		SearchDepth:     resp.SearchDepth,
		NodesSearched:   resp.NodesSearched,
		ElapsedMs:       resp.ElapsedMs,
	}, nil
}
