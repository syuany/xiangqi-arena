package rpc

import "context"

// AIDifficulty represents the search strength tier of the Jieqi AI engine.
type AIDifficulty int32

const (
	// AIDifficultyEasy uses shallow search with mild move randomization.
	AIDifficultyEasy AIDifficulty = 1
	// AIDifficultyMedium uses balanced search depth and time budget.
	AIDifficultyMedium AIDifficulty = 2
	// AIDifficultyMaster uses deep multi-threaded search.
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

// AIBackend abstracts Go Gateway calls to the Jieqi AI engine
// (primarily PikafishAIClient backed by PikaJieQi over UCI).
type AIBackend interface {
	Target() string
	ComputeAIMove(ctx context.Context, req AIMoveRequest) (*AIMoveResult, error)
	Close() error
}
