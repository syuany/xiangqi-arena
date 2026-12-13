package replay

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"xiangqi-arena/internal/rpc"
)

// SchemaVersion identifies the JSON schema revision of persisted GameRecord files.
const SchemaVersion = "1.0"

var (
	// ErrInvalidMatchID indicates a match ID that failed path-safety validation.
	ErrInvalidMatchID = errors.New("invalid match_id")
	validMatchIDRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

// PlayerInfo describes one seated player in a recorded game.
type PlayerInfo struct {
	UID      int64  `json:"uid"`
	Nickname string `json:"nickname"`
	ELO      int32  `json:"elo,omitempty"`
	AvatarID string `json:"avatar_id,omitempty"`
	IsBot    bool   `json:"is_bot,omitempty"`
}

// MoveEntry captures a single half-move (ply) in an AI- and Pikafish-friendly format.
type MoveEntry struct {
	Ply               int32        `json:"ply"`
	Side              string       `json:"side"`
	ActorUID          int64        `json:"actor_uid"`
	UCI               string       `json:"uci"`
	From              rpc.Position `json:"from"`
	To                rpc.Position `json:"to"`
	FENBefore         string       `json:"fen_before"`
	FENAfter          string       `json:"fen_after"`
	Revealed          bool         `json:"revealed"`
	RevealedPiece     string       `json:"revealed_piece,omitempty"`
	Captured          bool         `json:"captured"`
	CapturedPiece     string       `json:"captured_piece,omitempty"`
	CapturedWasHidden bool         `json:"captured_was_hidden,omitempty"`
	IsCheck           bool         `json:"is_check"`
	ElapsedMs         int64        `json:"elapsed_ms"`
	TimestampMs       int64        `json:"timestamp_ms"`
}

// GameRecord is the complete structured JSON record of one match, directly
// compatible with Pikafish replay evaluation and LLM post-game analysis.
type GameRecord struct {
	SchemaVersion string      `json:"schema_version"`
	MatchID       string      `json:"match_id"`
	RoomID        string      `json:"room_id"`
	Mode          string      `json:"mode"`
	IsPvE         bool        `json:"is_pve"`
	AIEngine      string      `json:"ai_engine,omitempty"`
	AIDifficulty  int32       `json:"ai_difficulty,omitempty"`
	UnlimitedTime bool        `json:"unlimited_time"`
	RedPlayer     PlayerInfo  `json:"red_player"`
	BlackPlayer   PlayerInfo  `json:"black_player"`
	InitialFEN    string      `json:"initial_fen"`
	StartedAt     int64       `json:"started_at"`
	FinishedAt    int64       `json:"finished_at,omitempty"`
	Winner        string      `json:"winner,omitempty"`
	EndReason     string      `json:"end_reason,omitempty"`
	RedELODelta   int32       `json:"red_elo_delta,omitempty"`
	BlackELODelta int32       `json:"black_elo_delta,omitempty"`
	Moves         []MoveEntry `json:"moves"`
}

// GameSummary provides compact metadata for listing recent games without
// returning full move histories.
type GameSummary struct {
	MatchID       string     `json:"match_id"`
	RoomID        string     `json:"room_id"`
	Mode          string     `json:"mode"`
	IsPvE         bool       `json:"is_pve"`
	AIEngine      string     `json:"ai_engine,omitempty"`
	AIDifficulty  int32      `json:"ai_difficulty,omitempty"`
	UnlimitedTime bool       `json:"unlimited_time"`
	RedPlayer     PlayerInfo `json:"red_player"`
	BlackPlayer   PlayerInfo `json:"black_player"`
	StartedAt     int64      `json:"started_at"`
	FinishedAt    int64      `json:"finished_at,omitempty"`
	Winner        string     `json:"winner,omitempty"`
	EndReason     string     `json:"end_reason,omitempty"`
	MoveCount     int        `json:"move_count"`
}

// StartGameParams supplies initial metadata when starting a game recording.
type StartGameParams struct {
	MatchID       string
	RoomID        string
	Mode          rpc.GameMode
	IsPvE         bool
	AIEngine      string
	AIDifficulty  rpc.AIDifficulty
	UnlimitedTime bool
	RedPlayer     PlayerInfo
	BlackPlayer   PlayerInfo
	InitialFEN    string
	StartedAtMs   int64
}

// MoveParams supplies per-ply details for RecordMove.
type MoveParams struct {
	Side              rpc.Side
	ActorUID          int64
	Move              rpc.Move
	FENBefore         string
	FENAfter          string
	Revealed          bool
	RevealedPiece     rpc.PieceType
	Captured          bool
	CapturedPiece     rpc.PieceType
	CapturedWasHidden bool
	IsCheck           bool
	ElapsedMs         int64
	TimestampMs       int64
}

// FinishGameParams supplies game-over outcome details for FinishGame.
type FinishGameParams struct {
	Winner        rpc.Side
	EndReason     rpc.GameOverReason
	RedELODelta   int32
	BlackELODelta int32
	FinishedAtMs  int64
}

// Recorder maintains an in-memory index of game records and optionally persists
// each game as `<match_id>.json` inside a configured directory.
type Recorder struct {
	dir string

	writeMu sync.Mutex
	mu      sync.RWMutex
	records map[string]*GameRecord

	async        bool
	asyncMu      sync.Mutex
	asyncPending map[string]*GameRecord
	asyncNotify  chan struct{}
	asyncStop    chan struct{}
	asyncDone    chan struct{}
	closeOnce    sync.Once
}

// EnableAsyncPersist offloads disk persistence to a coalescing background worker
// so StartGame/RecordMove/FinishGame never block hot game paths on disk I/O.
// Call Close() during graceful shutdown to flush all pending records.
func (r *Recorder) EnableAsyncPersist() {
	if r.dir == "" {
		return
	}
	r.asyncMu.Lock()
	if r.async {
		r.asyncMu.Unlock()
		return
	}
	r.async = true
	r.asyncPending = make(map[string]*GameRecord)
	r.asyncNotify = make(chan struct{}, 1)
	r.asyncStop = make(chan struct{})
	r.asyncDone = make(chan struct{})
	r.asyncMu.Unlock()

	go r.asyncPersistLoop()
}

// Close flushes all pending asynchronous replay writes and stops the background worker.
func (r *Recorder) Close() error {
	r.asyncMu.Lock()
	isAsync := r.async
	r.asyncMu.Unlock()
	if !isAsync {
		return nil
	}
	r.closeOnce.Do(func() {
		close(r.asyncStop)
	})
	<-r.asyncDone
	return nil
}

func (r *Recorder) asyncPersistLoop() {
	defer close(r.asyncDone)
	flush := func() {
		r.asyncMu.Lock()
		batch := r.asyncPending
		r.asyncPending = make(map[string]*GameRecord)
		r.asyncMu.Unlock()
		for _, snap := range batch {
			_ = r.persist(snap)
		}
	}
	for {
		select {
		case <-r.asyncNotify:
			flush()
		case <-r.asyncStop:
			flush()
			return
		}
	}
}

func (r *Recorder) enqueueOrPersist(snapshot *GameRecord) error {
	if r.dir == "" || snapshot == nil {
		return nil
	}
	r.asyncMu.Lock()
	if r.async {
		r.asyncPending[snapshot.MatchID] = snapshot
		select {
		case r.asyncNotify <- struct{}{}:
		default:
		}
		r.asyncMu.Unlock()
		return nil
	}
	r.asyncMu.Unlock()

	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	return r.persist(snapshot)
}

// NewRecorder creates a Recorder. When dir is non-empty, the directory is
// created if needed and existing valid JSON records in dir are loaded into memory.
func NewRecorder(dir string) (*Recorder, error) {
	cleanDir := strings.TrimSpace(dir)
	r := &Recorder{
		dir:     cleanDir,
		records: make(map[string]*GameRecord),
	}
	if cleanDir != "" {
		if err := os.MkdirAll(cleanDir, 0o755); err != nil {
			return nil, fmt.Errorf("create replay dir %q: %w", cleanDir, err)
		}
		if err := r.loadFromDisk(); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// ValidateMatchID checks whether matchID is safe to use as a filename component.
func ValidateMatchID(matchID string) error {
	if !validMatchIDRe.MatchString(matchID) || strings.Contains(matchID, "..") {
		return fmt.Errorf("%w: %q", ErrInvalidMatchID, matchID)
	}
	return nil
}

// StartGame initializes and registers a new GameRecord. Calling StartGame again
// for an existing matchID updates metadata without erasing recorded moves.
func (r *Recorder) StartGame(p StartGameParams) error {
	if err := ValidateMatchID(p.MatchID); err != nil {
		return err
	}
	startedAt := p.StartedAtMs
	if startedAt <= 0 {
		startedAt = time.Now().UnixMilli()
	}
	initialFEN := p.InitialFEN
	if initialFEN == "" {
		initialFEN = rpc.PikafishStartFEN
	}

	r.mu.Lock()
	rec, exists := r.records[p.MatchID]
	if !exists {
		rec = &GameRecord{
			SchemaVersion: SchemaVersion,
			MatchID:       p.MatchID,
			RoomID:        p.RoomID,
			Mode:          modeName(p.Mode),
			IsPvE:         p.IsPvE,
			AIEngine:      p.AIEngine,
			AIDifficulty:  int32(p.AIDifficulty),
			UnlimitedTime: p.UnlimitedTime,
			RedPlayer:     p.RedPlayer,
			BlackPlayer:   p.BlackPlayer,
			InitialFEN:    initialFEN,
			StartedAt:     startedAt,
			Moves:         make([]MoveEntry, 0, 64),
		}
		r.records[p.MatchID] = rec
	} else {
		if p.RoomID != "" {
			rec.RoomID = p.RoomID
		}
		if p.RedPlayer.UID != 0 {
			rec.RedPlayer = p.RedPlayer
		}
		if p.BlackPlayer.UID != 0 {
			rec.BlackPlayer = p.BlackPlayer
		}
	}
	snapshot := cloneRecord(rec)
	r.mu.Unlock()

	return r.enqueueOrPersist(snapshot)
}

// RecordMove appends a ply entry to the specified match and persists if enabled.
func (r *Recorder) RecordMove(matchID string, p MoveParams) error {
	if err := ValidateMatchID(matchID); err != nil {
		return err
	}
	ts := p.TimestampMs
	if ts <= 0 {
		ts = time.Now().UnixMilli()
	}
	elapsed := p.ElapsedMs
	if elapsed < 0 {
		elapsed = 0
	}

	r.mu.Lock()
	rec, ok := r.records[matchID]
	if !ok {
		r.mu.Unlock()
		return fmt.Errorf("match %q not started", matchID)
	}
	entry := MoveEntry{
		Ply:               int32(len(rec.Moves) + 1),
		Side:              sideName(p.Side),
		ActorUID:          p.ActorUID,
		UCI:               rpc.MoveToUCI(p.Move),
		From:              p.Move.From,
		To:                p.Move.To,
		FENBefore:         p.FENBefore,
		FENAfter:          p.FENAfter,
		Revealed:          p.Revealed,
		RevealedPiece:     pieceTypeName(p.RevealedPiece),
		Captured:          p.Captured,
		CapturedPiece:     pieceTypeName(p.CapturedPiece),
		CapturedWasHidden: p.CapturedWasHidden,
		IsCheck:           p.IsCheck,
		ElapsedMs:         elapsed,
		TimestampMs:       ts,
	}
	rec.Moves = append(rec.Moves, entry)
	snapshot := cloneRecord(rec)
	r.mu.Unlock()

	return r.enqueueOrPersist(snapshot)
}

// PopMoves removes up to count most recent ply entries from matchID (e.g. after
// PvE undo) and persists the updated record if disk persistence is enabled.
func (r *Recorder) PopMoves(matchID string, count int) error {
	if err := ValidateMatchID(matchID); err != nil {
		return err
	}
	if count <= 0 {
		return nil
	}

	r.mu.Lock()
	rec, ok := r.records[matchID]
	if !ok {
		r.mu.Unlock()
		return fmt.Errorf("match %q not started", matchID)
	}
	if count >= len(rec.Moves) {
		rec.Moves = rec.Moves[:0]
	} else {
		rec.Moves = rec.Moves[:len(rec.Moves)-count]
	}
	snapshot := cloneRecord(rec)
	r.mu.Unlock()

	return r.enqueueOrPersist(snapshot)
}

// FinishGame records the final game outcome and persists the completed record.
func (r *Recorder) FinishGame(matchID string, p FinishGameParams) error {
	if err := ValidateMatchID(matchID); err != nil {
		return err
	}
	finishedAt := p.FinishedAtMs
	if finishedAt <= 0 {
		finishedAt = time.Now().UnixMilli()
	}

	r.mu.Lock()
	rec, ok := r.records[matchID]
	if !ok {
		r.mu.Unlock()
		return fmt.Errorf("match %q not started", matchID)
	}
	rec.FinishedAt = finishedAt
	rec.Winner = sideName(p.Winner)
	rec.EndReason = reasonName(p.EndReason)
	rec.RedELODelta = p.RedELODelta
	rec.BlackELODelta = p.BlackELODelta
	snapshot := cloneRecord(rec)
	r.mu.Unlock()

	return r.enqueueOrPersist(snapshot)
}

// Get returns a defensive copy of the GameRecord for matchID, if present.
func (r *Recorder) Get(matchID string) (*GameRecord, bool) {
	if ValidateMatchID(matchID) != nil {
		return nil, false
	}

	r.mu.RLock()
	rec, ok := r.records[matchID]
	if ok {
		cp := cloneRecord(rec)
		r.mu.RUnlock()
		return cp, true
	}
	r.mu.RUnlock()

	if r.dir == "" {
		return nil, false
	}
	loaded, err := r.readOneFromDisk(matchID)
	if err != nil {
		return nil, false
	}
	r.mu.Lock()
	r.records[matchID] = loaded
	cp := cloneRecord(loaded)
	r.mu.Unlock()
	return cp, true
}

// List returns summaries of up to limit most recently started matches (newest first).
func (r *Recorder) List(limit int) []GameSummary {
	if limit <= 0 {
		limit = 50
	}
	r.mu.RLock()
	summaries := make([]GameSummary, 0, len(r.records))
	for _, rec := range r.records {
		summaries = append(summaries, GameSummary{
			MatchID:       rec.MatchID,
			RoomID:        rec.RoomID,
			Mode:          rec.Mode,
			IsPvE:         rec.IsPvE,
			AIEngine:      rec.AIEngine,
			AIDifficulty:  rec.AIDifficulty,
			UnlimitedTime: rec.UnlimitedTime,
			RedPlayer:     rec.RedPlayer,
			BlackPlayer:   rec.BlackPlayer,
			StartedAt:     rec.StartedAt,
			FinishedAt:    rec.FinishedAt,
			Winner:        rec.Winner,
			EndReason:     rec.EndReason,
			MoveCount:     len(rec.Moves),
		})
	}
	r.mu.RUnlock()

	sort.Slice(summaries, func(i, j int) bool {
		if summaries[i].StartedAt != summaries[j].StartedAt {
			return summaries[i].StartedAt > summaries[j].StartedAt
		}
		return summaries[i].MatchID > summaries[j].MatchID
	})
	if len(summaries) > limit {
		summaries = summaries[:limit]
	}
	return summaries
}

func (r *Recorder) loadFromDisk() error {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return fmt.Errorf("read replay dir %q: %w", r.dir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		matchID := strings.TrimSuffix(entry.Name(), ".json")
		if ValidateMatchID(matchID) != nil {
			continue
		}
		rec, readErr := r.readOneFromDisk(matchID)
		if readErr != nil || rec == nil {
			continue
		}
		if rec.MatchID == "" {
			rec.MatchID = matchID
		}
		r.records[rec.MatchID] = rec
	}
	return nil
}

func (r *Recorder) readOneFromDisk(matchID string) (*GameRecord, error) {
	if err := ValidateMatchID(matchID); err != nil {
		return nil, err
	}
	p := filepath.Join(r.dir, matchID+".json")
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var rec GameRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil, err
	}
	if rec.Moves == nil {
		rec.Moves = []MoveEntry{}
	}
	return &rec, nil
}

func (r *Recorder) persist(rec *GameRecord) error {
	if r.dir == "" || rec == nil {
		return nil
	}
	if err := ValidateMatchID(rec.MatchID); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal replay %q: %w", rec.MatchID, err)
	}
	finalPath := filepath.Join(r.dir, rec.MatchID+".json")
	tmpFile, err := os.CreateTemp(r.dir, rec.MatchID+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temp replay file: %w", err)
	}
	tmpPath := tmpFile.Name()
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp replay file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp replay file: %w", err)
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename replay file: %w", err)
	}
	return nil
}

func cloneRecord(rec *GameRecord) *GameRecord {
	if rec == nil {
		return nil
	}
	cp := *rec
	cp.Moves = append([]MoveEntry(nil), rec.Moves...)
	return &cp
}

func modeName(m rpc.GameMode) string {
	switch m {
	case rpc.GameModeXiangqi:
		return "xiangqi"
	case rpc.GameModeBanqi:
		return "banqi"
	default:
		return "jieqi"
	}
}

func sideName(s rpc.Side) string {
	switch s {
	case rpc.SideRed:
		return "red"
	case rpc.SideBlack:
		return "black"
	default:
		return "none"
	}
}

func pieceTypeName(pt rpc.PieceType) string {
	switch pt {
	case rpc.PieceHidden:
		return "hidden"
	case rpc.PieceGeneral:
		return "general"
	case rpc.PieceAdvisor:
		return "advisor"
	case rpc.PieceElephant:
		return "elephant"
	case rpc.PieceHorse:
		return "horse"
	case rpc.PieceChariot:
		return "chariot"
	case rpc.PieceCannon:
		return "cannon"
	case rpc.PieceSoldier:
		return "soldier"
	default:
		return ""
	}
}

func reasonName(r rpc.GameOverReason) string {
	switch r {
	case rpc.GameOverCheckmate:
		return "checkmate"
	case rpc.GameOverResign:
		return "resign"
	case rpc.GameOverStepTimeout:
		return "step_timeout"
	case rpc.GameOverTotalTimeout:
		return "total_timeout"
	case rpc.GameOverDisconnectTimeout:
		return "disconnect_timeout"
	case rpc.GameOverDrawAgreed:
		return "draw_agreed"
	case rpc.GameOverStalemate:
		return "stalemate"
	default:
		return "none"
	}
}
