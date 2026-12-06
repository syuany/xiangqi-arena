package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"xiangqi-arena/internal/replay"
	"xiangqi-arena/internal/rpc"
)

// ServeReplays handles REST API requests for listing and downloading structured
// AI-friendly game records:
//   - GET /api/replays?limit=N
//   - GET /api/replays/{match_id}?download=1
func (s *Server) ServeReplays(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.replays == nil {
		http.Error(w, "replay recorder unavailable", http.StatusServiceUnavailable)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	path := strings.TrimPrefix(r.URL.Path, "/api/replays")
	path = strings.TrimPrefix(path, "/")
	if path == "" {
		limit := 50
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				if n > 200 {
					n = 200
				}
				limit = n
			}
		}
		summaries := s.replays.List(limit)
		if summaries == nil {
			summaries = []replay.GameSummary{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"replays": summaries,
		})
		return
	}

	matchID := path
	if err := replay.ValidateMatchID(matchID); err != nil {
		http.Error(w, "invalid match_id", http.StatusBadRequest)
		return
	}
	rec, ok := s.replays.Get(matchID)
	if !ok || rec == nil {
		http.Error(w, "replay not found", http.StatusNotFound)
		return
	}
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="xiangqi-%s.json"`, matchID))
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(rec)
}

func (s *Server) aiEngineLabel() string {
	if s.ai == nil {
		return "builtin-fallback"
	}
	target := strings.ToLower(s.ai.Target())
	switch {
	case strings.HasPrefix(target, "pikafish://"):
		return "pikafish-jieqi"
	case strings.HasPrefix(target, "bridge://"):
		return "cpp-bridge-ai"
	case strings.HasPrefix(target, "mock://"):
		return "mock-ai"
	default:
		return "cpp-grpc-ai"
	}
}

func (s *Server) sideOfPlayer(roomID string, uid int64, snap *rpc.RoomSnapshot) rpc.Side {
	if snap != nil {
		if snap.RedPlayer.UID == uid {
			return rpc.SideRed
		}
		if snap.BlackPlayer.UID == uid {
			return rpc.SideBlack
		}
	}
	redUID, blackUID := s.playersOfRoom(roomID)
	if uid == redUID {
		return rpc.SideRed
	}
	if uid == blackUID {
		return rpc.SideBlack
	}
	return rpc.SideNone
}

func (s *Server) startReplayForRoom(roomID string, snap *rpc.RoomSnapshot) {
	if s.replays == nil || snap == nil {
		return
	}
	nowMs := time.Now().UnixMilli()
	initialFEN := rpc.RoomSnapshotToPikafishFEN(snap, snap.CurrentTurn)
	redAvatar := snap.RedPlayer.AvatarID
	if redAvatar == "" && snap.RedPlayer.UID > 0 {
		redAvatar = s.userAvatarID(snap.RedPlayer.UID)
	}
	blackAvatar := snap.BlackPlayer.AvatarID
	if blackAvatar == "" && snap.BlackPlayer.UID > 0 {
		blackAvatar = s.userAvatarID(snap.BlackPlayer.UID)
	}

	var params replay.StartGameParams
	s.roomMu.Lock()
	b, ok := s.rooms[roomID]
	if !ok || b == nil {
		s.roomMu.Unlock()
		return
	}
	if b.replayStarted {
		s.roomMu.Unlock()
		return
	}
	matchID := b.matchID
	if matchID == "" {
		matchID = snap.MatchID
		b.matchID = matchID
	}
	if matchID == "" {
		s.roomMu.Unlock()
		return
	}
	b.replayStarted = true
	b.lastFEN = initialFEN
	b.lastMoveAtMs = nowMs

	mode := b.mode
	if mode == 0 {
		mode = snap.Mode
	}
	aiEngine := ""
	if b.isPvE || b.blackIsBot {
		aiEngine = s.aiEngineLabel()
	}
	params = replay.StartGameParams{
		MatchID:       matchID,
		RoomID:        roomID,
		Mode:          mode,
		IsPvE:         b.isPvE,
		AIEngine:      aiEngine,
		AIDifficulty:  b.aiDifficulty,
		UnlimitedTime: b.unlimitedTime,
		RedPlayer: replay.PlayerInfo{
			UID:      snap.RedPlayer.UID,
			Nickname: snap.RedPlayer.Nickname,
			ELO:      b.redELO,
			AvatarID: redAvatar,
		},
		BlackPlayer: replay.PlayerInfo{
			UID:      snap.BlackPlayer.UID,
			Nickname: snap.BlackPlayer.Nickname,
			ELO:      b.blackELO,
			AvatarID: blackAvatar,
			IsBot:    b.blackIsBot,
		},
		InitialFEN:  initialFEN,
		StartedAtMs: nowMs,
	}
	s.roomMu.Unlock()

	if err := s.replays.StartGame(params); err != nil {
		s.logger.Warn("replay StartGame failed",
			zap.String("match_id", params.MatchID),
			zap.Error(err),
		)
	}
}

func (s *Server) recordReplayMove(roomID string, actorUID int64, side rpc.Side, move rpc.Move, outcome *rpc.MoveOutcome) {
	if s.replays == nil || outcome == nil {
		return
	}
	nowMs := time.Now().UnixMilli()
	fenAfter := ""
	if outcome.Snapshot != nil {
		fenAfter = rpc.RoomSnapshotToPikafishFEN(outcome.Snapshot, outcome.Snapshot.CurrentTurn)
	}

	var (
		matchID   string
		fenBefore string
		elapsedMs int64
	)
	s.roomMu.Lock()
	if b, ok := s.rooms[roomID]; ok && b != nil {
		matchID = b.matchID
		if matchID == "" && outcome.Snapshot != nil {
			matchID = outcome.Snapshot.MatchID
			b.matchID = matchID
		}
		fenBefore = b.lastFEN
		if b.lastMoveAtMs > 0 {
			elapsedMs = nowMs - b.lastMoveAtMs
			if elapsedMs < 0 {
				elapsedMs = 0
			}
		}
		if fenAfter != "" {
			b.lastFEN = fenAfter
		}
		b.lastMoveAtMs = nowMs
	}
	s.roomMu.Unlock()

	if matchID == "" {
		return
	}
	if err := s.replays.RecordMove(matchID, replay.MoveParams{
		Side:              side,
		ActorUID:          actorUID,
		Move:              move,
		FENBefore:         fenBefore,
		FENAfter:          fenAfter,
		Revealed:          outcome.Revealed,
		RevealedPiece:     outcome.RevealedPiece,
		Captured:          outcome.Captured,
		CapturedPiece:     outcome.CapturedPiece,
		CapturedWasHidden: outcome.CapturedWasHidden,
		IsCheck:           outcome.IsCheck,
		ElapsedMs:         elapsedMs,
		TimestampMs:       nowMs,
	}); err != nil {
		s.logger.Warn("replay RecordMove failed",
			zap.String("match_id", matchID),
			zap.Error(err),
		)
	}
}

func (s *Server) undoReplayMoves(roomID string, count int, afterSnap *rpc.RoomSnapshot) {
	if s.replays == nil || count <= 0 {
		return
	}
	fenAfter := ""
	if afterSnap != nil {
		fenAfter = rpc.RoomSnapshotToPikafishFEN(afterSnap, afterSnap.CurrentTurn)
	}
	nowMs := time.Now().UnixMilli()

	var matchID string
	s.roomMu.Lock()
	if b, ok := s.rooms[roomID]; ok && b != nil {
		matchID = b.matchID
		if fenAfter != "" {
			b.lastFEN = fenAfter
		}
		b.lastMoveAtMs = nowMs
	}
	s.roomMu.Unlock()

	if matchID == "" {
		return
	}
	if err := s.replays.PopMoves(matchID, count); err != nil {
		s.logger.Warn("replay PopMoves failed",
			zap.String("match_id", matchID),
			zap.Int("count", count),
			zap.Error(err),
		)
	}
}

func (s *Server) finishReplayForRoom(info rpc.GameOverInfo, redDelta, blackDelta int32) {
	if s.replays == nil || info.MatchID == "" {
		return
	}
	_ = s.replays.FinishGame(info.MatchID, replay.FinishGameParams{
		Winner:        info.Winner,
		EndReason:     info.Reason,
		RedELODelta:   redDelta,
		BlackELODelta: blackDelta,
		FinishedAtMs:  time.Now().UnixMilli(),
	})
}
