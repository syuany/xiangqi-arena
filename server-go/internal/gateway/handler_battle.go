package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"xiangqi-arena/internal/rpc"
)

// reconcileFinishedRoom triggers idempotent GameOver settlement when a battle
// RPC reports that roomID is already in a terminal state (e.g. a last-second
// move or resign racing against a step/total timeout).
func (s *Server) reconcileFinishedRoom(ctx context.Context, roomID string, viewerUID int64, info *rpc.GameOverInfo) bool {
	var resolved rpc.GameOverInfo
	hasInfo := false
	if info != nil && (info.Winner != rpc.SideNone || info.Reason != rpc.GameOverNone) {
		resolved = *info
		hasInfo = true
	} else if s.battle != nil {
		if snap, err := s.battle.GetSnapshot(ctx, roomID, viewerUID); err == nil && snap != nil && snap.State == rpc.RoomStateFinished {
			resolved = rpc.GameOverInfo{
				RoomID:   roomID,
				MatchID:  snap.MatchID,
				RedUID:   snap.RedPlayer.UID,
				BlackUID: snap.BlackPlayer.UID,
				Winner:   snap.Winner,
				Reason:   snap.GameOverReason,
			}
			hasInfo = true
		}
	}
	if !hasInfo {
		return false
	}
	if resolved.RoomID == "" {
		resolved.RoomID = roomID
	}
	if resolved.RedUID == 0 && resolved.BlackUID == 0 {
		resolved.RedUID, resolved.BlackUID = s.playersOfRoom(roomID)
	}
	s.emitGameOver(resolved)
	return true
}

func (s *Server) handleMove(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdMoveBroadcast, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdMoveBroadcast, seq, ErrInternal, "battle backend unavailable")
		return nil
	}

	var req MoveReq
	if err := json.Unmarshal(payload, &req); err != nil || strings.TrimSpace(req.RoomID) == "" {
		s.sendError(sess, CmdMoveBroadcast, seq, ErrInvalidParam, "invalid move payload")
		return nil
	}
	roomID := strings.TrimSpace(req.RoomID)
	preBinding := s.getRoomBinding(roomID)
	if preBinding != nil && preBinding.phase != RoomPhasePlaying {
		s.sendError(sess, CmdMoveBroadcast, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}
	hadBinding := preBinding != nil
	move := rpc.Move{From: req.From, To: req.To}

	moveStart := time.Now()
	outcome, err := s.battle.SubmitMove(ctx, roomID, sess.UID(), move)
	var moveMode rpc.GameMode
	if outcome != nil && outcome.Snapshot != nil {
		moveMode = outcome.Snapshot.Mode
	}
	s.observeMoveMetric(roomID, moveMode, time.Since(moveStart), err == nil)
	if err != nil {
		var overErr *rpc.GameAlreadyOverError
		if errors.As(err, &overErr) {
			s.reconcileFinishedRoom(ctx, roomID, sess.UID(), &overErr.Info)
			s.sendError(sess, CmdMoveBroadcast, seq, ErrGameAlreadyOver, "game already over")
			return nil
		}
		if errors.Is(err, rpc.ErrGameAlreadyOver) {
			s.reconcileFinishedRoom(ctx, roomID, sess.UID(), nil)
			s.sendError(sess, CmdMoveBroadcast, seq, ErrGameAlreadyOver, "game already over")
			return nil
		}
		s.sendError(sess, CmdMoveBroadcast, seq, ErrIllegalMove, err.Error())
		return nil
	}

	// Guard against a race where an async timeout finished/unbound the room
	// while SubmitMove was in flight: never resurrect or broadcast PLAYING state.
	if !outcome.GameOver {
		curBinding := s.getRoomBinding(roomID)
		if (hadBinding && curBinding == nil) || (curBinding != nil && curBinding.phase != RoomPhasePlaying) {
			return nil
		}
		if preBinding != nil && curBinding != nil && preBinding.matchID != "" && curBinding.matchID != "" && preBinding.matchID != curBinding.matchID {
			return nil
		}
	}

	s.roomMu.Lock()
	if cur, ok := s.rooms[roomID]; ok && cur != nil {
		if sess.UID() == cur.redUID {
			cur.redUndoUsedThisTurn = false
			cur.redDrawUsedThisTurn = false
		} else if sess.UID() == cur.blackUID {
			cur.blackUndoUsedThisTurn = false
			cur.blackDrawUsedThisTurn = false
		}
	}
	s.roomMu.Unlock()
	s.clearPendingPvPRequests(roomID, "对手已落子，悔棋请求已取消")

	if outcome.Snapshot != nil {
		s.ensureRoomRuntime(outcome.Snapshot)
		s.updateRoomPlayers(roomID, outcome.Snapshot.MatchID, outcome.Snapshot.RedPlayer.UID, outcome.Snapshot.BlackPlayer.UID)
		s.attachSnapshotSkins(ctx, outcome.Snapshot)
	}
	s.recordReplayMove(roomID, sess.UID(), s.sideOfPlayer(roomID, sess.UID(), outcome.Snapshot), move, outcome)
	s.broadcastMoveOutcome(ctx, roomID, sess.UID(), seq, move, outcome)

	if outcome.GameOver {
		redUID, blackUID := s.playersOfRoom(roomID)
		matchID := ""
		if outcome.Snapshot != nil {
			matchID = outcome.Snapshot.MatchID
			if redUID == 0 {
				redUID = outcome.Snapshot.RedPlayer.UID
			}
			if blackUID == 0 {
				blackUID = outcome.Snapshot.BlackPlayer.UID
			}
		}
		s.emitGameOver(rpc.GameOverInfo{
			RoomID:   roomID,
			MatchID:  matchID,
			RedUID:   redUID,
			BlackUID: blackUID,
			Winner:   outcome.Winner,
			Reason:   outcome.Reason,
		})
		return nil
	}

	// 若本房间挂载了兜底 Bot，唤醒其落子。
	s.notifyBotTurn(roomID)
	return nil
}

func (s *Server) handleResign(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdGameOverNotify, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdGameOverNotify, seq, ErrInternal, "battle backend unavailable")
		return nil
	}

	var req ResignReq
	if len(payload) > 0 {
		_ = json.Unmarshal(payload, &req)
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdGameOverNotify, seq, ErrRoomNotFound, "room_id is required")
		return nil
	}

	info, err := s.battle.Resign(ctx, roomID, sess.UID())
	if err != nil {
		var overErr *rpc.GameAlreadyOverError
		if errors.As(err, &overErr) {
			s.reconcileFinishedRoom(ctx, roomID, sess.UID(), &overErr.Info)
			return nil
		}
		if errors.Is(err, rpc.ErrGameAlreadyOver) {
			if !s.reconcileFinishedRoom(ctx, roomID, sess.UID(), nil) {
				s.sendError(sess, CmdGameOverNotify, seq, ErrGameAlreadyOver, "game already over")
			}
			return nil
		}
		s.sendError(sess, CmdGameOverNotify, seq, ErrInvalidParam, err.Error())
		return nil
	}
	if info.RedUID == 0 && info.BlackUID == 0 {
		info.RedUID, info.BlackUID = s.playersOfRoom(roomID)
	}
	s.emitGameOver(*info)
	return nil
}

func (s *Server) handleUndo(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInternal, "battle backend unavailable")
		return nil
	}

	var req UndoReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "invalid undo payload")
			return nil
		}
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "room_id is required")
		return nil
	}

	binding := s.getRoomBinding(roomID)
	if binding == nil {
		if snap, snapErr := s.battle.GetSnapshot(ctx, roomID, sess.UID()); snapErr == nil && snap != nil {
			s.ensureRoomRuntime(snap)
			binding = s.getRoomBinding(roomID)
		}
	}
	if binding == nil {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	if sess.UID() != binding.redUID && sess.UID() != binding.blackUID {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrUnauthorized, "player not in room")
		return nil
	}
	if !binding.isPvE {
		return s.handlePvPUndoRequest(ctx, sess, seq, roomID, binding)
	}
	if binding.aiDifficulty != rpc.AIDifficultyEasy {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "进阶与大师难度不支持悔棋")
		return nil
	}

	unlockBot := s.beginBotUndo(roomID)
	defer unlockBot()

	beforeSnap, err := s.battle.GetSnapshot(ctx, roomID, sess.UID())
	if err != nil || beforeSnap == nil {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	if beforeSnap.State != rpc.RoomStatePlaying {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}
	if beforeSnap.MoveCount <= 0 {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "no moves to undo")
		return nil
	}

	humanSide := s.sideOfPlayer(roomID, sess.UID(), beforeSnap)
	var steps int32
	if beforeSnap.CurrentTurn != humanSide {
		steps = 1
	} else if beforeSnap.MoveCount == 1 {
		steps = 1
	} else {
		steps = 2
	}

	afterSnap, err := s.battle.UndoMove(ctx, roomID, sess.UID(), steps)
	if err != nil {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, err.Error())
		return nil
	}

	s.roomMu.Lock()
	if cur, ok := s.rooms[roomID]; ok && cur != nil {
		cur.undoUsed = true
	}
	s.roomMu.Unlock()

	undone := int(beforeSnap.MoveCount - afterSnap.MoveCount)
	if undone < 0 {
		undone = int(steps)
	}
	s.undoReplayMoves(roomID, undone, afterSnap)
	s.attachSnapshotSkins(ctx, afterSnap)
	s.broadcastRoomSnapshotForRoom(ctx, roomID, sess.UID(), seq, afterSnap)
	if afterSnap != nil && afterSnap.State == rpc.RoomStatePlaying && afterSnap.CurrentTurn != humanSide {
		s.notifyBotTurn(roomID)
	}
	return nil
}

func (s *Server) handleHint(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdHintResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdHintResp, seq, ErrInternal, "battle backend unavailable")
		return nil
	}

	var req HintReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdHintResp, seq, ErrInvalidParam, "invalid hint payload")
			return nil
		}
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdHintResp, seq, ErrRoomNotFound, "room_id is required")
		return nil
	}

	snap, err := s.battle.GetSnapshot(ctx, roomID, sess.UID())
	if err != nil || snap == nil {
		s.sendError(sess, CmdHintResp, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	// Defense-in-depth: strictly pass viewer-sanitized Fog-of-War snapshot to AI.
	sanitized := sanitizeSnapshotForViewer(snap, sess.UID())
	if sanitized.State != rpc.RoomStatePlaying {
		s.sendError(sess, CmdHintResp, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}

	playerSide := s.sideOfPlayer(roomID, sess.UID(), sanitized)
	if playerSide == rpc.SideNone {
		s.sendError(sess, CmdHintResp, seq, ErrUnauthorized, "player not in room")
		return nil
	}
	if sanitized.CurrentTurn != playerSide {
		s.sendError(sess, CmdHintResp, seq, ErrNotYourTurn, "not your turn")
		return nil
	}

	uid := sess.UID()
	moveCount := sanitized.MoveCount
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()

		var (
			bestMove rpc.Move
			winrate  = 0.5
			found    bool
		)
		if s.ai != nil {
			budgetMs := int32(1000)
			if s.aiTimeBudgetMs > 0 && s.aiTimeBudgetMs < budgetMs {
				budgetMs = s.aiTimeBudgetMs
			}
			aiTimeout := time.Duration(budgetMs)*time.Millisecond + 3*time.Second
			aiCtx, aiCancel := context.WithTimeout(s.ctx, aiTimeout)
			aiRes, aiErr := s.ai.ComputeAIMove(aiCtx, rpc.AIMoveRequest{
				RoomID:        roomID,
				Snapshot:      sanitized,
				AISide:        playerSide,
				Difficulty:    rpc.AIDifficultyMedium,
				TimeBudgetMs:  budgetMs,
				WorkerThreads: 2,
				Priority:      rpc.AIPriorityHint,
			})
			aiCancel()
			if aiErr == nil && aiRes != nil {
				bestMove = aiRes.BestMove
				if aiRes.WinrateEstimate >= 0 && aiRes.WinrateEstimate <= 1 {
					winrate = float64(aiRes.WinrateEstimate)
				}
				found = true
			}
		}

		if s.ctx.Err() != nil || s.roomOfUID(uid) != roomID {
			return
		}

		if !found {
			candidates := generateBotCandidateMoves(sanitized, playerSide)
			if len(candidates) == 0 {
				s.sendError(sess, CmdHintResp, seq, ErrIllegalMove, "no legal hint move available")
				return
			}
			bestMove = candidates[0]
		}

		if s.ctx.Err() != nil || s.roomOfUID(uid) != roomID {
			return
		}

		frame, mErr := MarshalEnvelope(CmdHintResp, seq, ErrOK, "", HintResp{
			RoomID:          roomID,
			MoveCount:       moveCount,
			From:            bestMove.From,
			To:              bestMove.To,
			WinrateEstimate: winrate,
		})
		if mErr != nil {
			return
		}
		_ = sess.Send(frame)
	}()
	return nil
}

const (
	drawOfferCooldown       = 5 * time.Second
	aiAcceptDrawMaxWinrate  = 0.52
	drawEvalDefaultBudgetMs = int32(800)
)

func (s *Server) handleDrawOffer(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrInternal, "battle backend unavailable")
		return nil
	}

	var req DrawOfferReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdDrawOfferResp, seq, ErrInvalidParam, "invalid draw offer payload")
			return nil
		}
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrRoomNotFound, "room_id is required")
		return nil
	}

	uid := sess.UID()
	if s.getRoomBinding(roomID) == nil {
		if snap, snapErr := s.battle.GetSnapshot(ctx, roomID, uid); snapErr == nil && snap != nil {
			s.ensureRoomRuntime(snap)
		}
	}
	var (
		binding     roomBinding
		cooldownHit bool
	)
	s.roomMu.Lock()
	b, ok := s.rooms[roomID]
	if !ok || b == nil {
		s.roomMu.Unlock()
		s.sendError(sess, CmdDrawOfferResp, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	if uid != b.redUID && uid != b.blackUID {
		s.roomMu.Unlock()
		s.sendError(sess, CmdDrawOfferResp, seq, ErrUnauthorized, "player not in room")
		return nil
	}
	if !b.isPvE {
		s.roomMu.Unlock()
		return s.handlePvPDrawOffer(ctx, sess, seq, roomID)
	}
	if b.drawOfferPending || (!b.lastDrawOfferAt.IsZero() && time.Since(b.lastDrawOfferAt) < drawOfferCooldown) {
		cooldownHit = true
	} else {
		b.drawOfferPending = true
		b.lastDrawOfferAt = time.Now()
		binding = *b
	}
	s.roomMu.Unlock()

	if cooldownHit {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrInvalidParam, "求和过于频繁，请稍后再试")
		return nil
	}

	clearPending := func() {
		s.roomMu.Lock()
		if cur, exists := s.rooms[roomID]; exists && cur != nil {
			cur.drawOfferPending = false
		}
		s.roomMu.Unlock()
	}

	aiUID := binding.blackUID
	aiSide := rpc.SideBlack
	if binding.redUID < 0 {
		aiUID = binding.redUID
		aiSide = rpc.SideRed
	}

	snap, err := s.battle.GetSnapshot(ctx, roomID, aiUID)
	if err != nil || snap == nil {
		clearPending()
		s.sendError(sess, CmdDrawOfferResp, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	// Strictly pass AI-perspective Fog-of-War sanitized snapshot.
	sanitized := sanitizeSnapshotForViewer(snap, aiUID)
	if sanitized.State != rpc.RoomStatePlaying {
		clearPending()
		s.sendError(sess, CmdDrawOfferResp, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer clearPending()

		aiWinrate := 0.5
		if s.ai != nil {
			budgetMs := drawEvalDefaultBudgetMs
			if s.aiTimeBudgetMs > 0 && s.aiTimeBudgetMs < budgetMs {
				budgetMs = s.aiTimeBudgetMs
			}
			aiTimeout := time.Duration(budgetMs)*time.Millisecond + 3*time.Second
			aiCtx, aiCancel := context.WithTimeout(s.ctx, aiTimeout)
			aiRes, aiErr := s.ai.ComputeAIMove(aiCtx, rpc.AIMoveRequest{
				RoomID:        roomID,
				Snapshot:      sanitized,
				AISide:        aiSide,
				Difficulty:    binding.aiDifficulty,
				TimeBudgetMs:  budgetMs,
				WorkerThreads: 2,
				Priority:      rpc.AIPriorityHint,
			})
			aiCancel()
			if aiErr == nil && aiRes != nil && aiRes.WinrateEstimate >= 0 && aiRes.WinrateEstimate <= 1 {
				aiWinrate = float64(aiRes.WinrateEstimate)
			}
		}

		if s.ctx.Err() != nil || s.roomOfUID(uid) != roomID || s.getRoomBinding(roomID) == nil {
			return
		}

		if aiWinrate <= aiAcceptDrawMaxWinrate {
			s.stopBotForRoom(roomID)
			cur := s.getRoomBinding(roomID)
			if s.ctx.Err() != nil || s.roomOfUID(uid) != roomID || cur == nil || cur.matchID != binding.matchID {
				return
			}
			if frame, mErr := MarshalEnvelope(CmdDrawOfferResp, seq, ErrOK, "", DrawOfferResp{
				RoomID:   roomID,
				Accepted: true,
				Message:  "AI 同意和棋",
			}); mErr == nil {
				_ = sess.Send(frame)
			}
			s.emitGameOver(rpc.GameOverInfo{
				RoomID:   roomID,
				MatchID:  binding.matchID,
				RedUID:   binding.redUID,
				BlackUID: binding.blackUID,
				Winner:   rpc.SideNone,
				Reason:   rpc.GameOverDrawAgreed,
			})
			return
		}

		if frame, mErr := MarshalEnvelope(CmdDrawOfferResp, seq, ErrOK, "", DrawOfferResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "AI 评估当前占优，婉拒了你的和棋请求",
		}); mErr == nil {
			_ = sess.Send(frame)
		}
	}()
	return nil
}

func (s *Server) clearPendingPvPRequests(roomID, undoCancelReason string) {
	if roomID == "" {
		return
	}
	var drawPeer, undoPeer, undoRequester int64
	s.roomMu.Lock()
	if cur, ok := s.rooms[roomID]; ok && cur != nil {
		if cur.pendingDrawUID > 0 {
			if cur.pendingDrawUID == cur.redUID {
				drawPeer = cur.blackUID
			} else if cur.pendingDrawUID == cur.blackUID {
				drawPeer = cur.redUID
			}
			cur.pendingDrawUID = 0
		}
		if cur.pendingUndoUID > 0 {
			undoRequester = cur.pendingUndoUID
			if cur.pendingUndoUID == cur.redUID {
				undoPeer = cur.blackUID
			} else if cur.pendingUndoUID == cur.blackUID {
				undoPeer = cur.redUID
			}
			cur.stopPendingUndoTimerLocked()
			cur.pendingUndoUID = 0
			cur.pendingUndoSteps = 0
		}
	}
	s.roomMu.Unlock()

	if drawPeer > 0 {
		if frame, err := MarshalEnvelope(CmdDrawOfferNotify, 0, ErrOK, "", DrawOfferNotify{
			RoomID: roomID,
			Active: false,
		}); err == nil {
			s.hub.SendTo(drawPeer, frame)
		}
	}
	if undoPeer > 0 {
		if frame, err := MarshalEnvelope(CmdUndoOfferNotify, 0, ErrOK, "", UndoOfferNotify{
			RoomID: roomID,
			Active: false,
		}); err == nil {
			s.hub.SendTo(undoPeer, frame)
		}
	}
	if undoRequester > 0 && undoCancelReason != "" {
		if frame, err := MarshalEnvelope(CmdUndoResp, 0, ErrOK, "", UndoResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  undoCancelReason,
		}); err == nil {
			s.hub.SendTo(undoRequester, frame)
		}
	}
}

func (s *Server) clearPendingPvPRequestsOnDisconnect(roomID string, disconnectedUID int64) {
	if roomID == "" || disconnectedUID <= 0 {
		return
	}
	var (
		drawRequester int64
		drawPeer      int64
		undoRequester int64
		undoPeer      int64
	)
	s.roomMu.Lock()
	if cur, ok := s.rooms[roomID]; ok && cur != nil {
		if cur.pendingDrawUID > 0 {
			drawRequester = cur.pendingDrawUID
			if cur.pendingDrawUID == cur.redUID {
				drawPeer = cur.blackUID
			} else if cur.pendingDrawUID == cur.blackUID {
				drawPeer = cur.redUID
			}
			cur.pendingDrawUID = 0
		}
		if cur.pendingUndoUID > 0 {
			undoRequester = cur.pendingUndoUID
			if cur.pendingUndoUID == cur.redUID {
				undoPeer = cur.blackUID
			} else if cur.pendingUndoUID == cur.blackUID {
				undoPeer = cur.redUID
			}
			cur.stopPendingUndoTimerLocked()
			cur.pendingUndoUID = 0
			cur.pendingUndoSteps = 0
		}
	}
	s.roomMu.Unlock()

	if drawPeer > 0 && drawPeer != disconnectedUID {
		if frame, err := MarshalEnvelope(CmdDrawOfferNotify, 0, ErrOK, "", DrawOfferNotify{
			RoomID: roomID,
			Active: false,
		}); err == nil {
			s.hub.SendTo(drawPeer, frame)
		}
	}
	if drawRequester > 0 && drawRequester != disconnectedUID {
		if frame, err := MarshalEnvelope(CmdDrawOfferResp, 0, ErrOK, "", DrawOfferResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "对手已掉线，和棋请求已取消",
		}); err == nil {
			s.hub.SendTo(drawRequester, frame)
		}
	}
	if undoPeer > 0 && undoPeer != disconnectedUID {
		if frame, err := MarshalEnvelope(CmdUndoOfferNotify, 0, ErrOK, "", UndoOfferNotify{
			RoomID: roomID,
			Active: false,
		}); err == nil {
			s.hub.SendTo(undoPeer, frame)
		}
	}
	if undoRequester > 0 && undoRequester != disconnectedUID {
		if frame, err := MarshalEnvelope(CmdUndoResp, 0, ErrOK, "", UndoResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "对手已掉线，悔棋请求已取消",
		}); err == nil {
			s.hub.SendTo(undoRequester, frame)
		}
	}
}

func (s *Server) handlePvPUndoRequest(ctx context.Context, sess Session, seq uint64, roomID string, binding *roomBinding) error {
	if binding.phase != RoomPhasePlaying {
		s.sendError(sess, CmdUndoResp, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}
	beforeSnap, err := s.battle.GetSnapshot(ctx, roomID, sess.UID())
	if err != nil || beforeSnap == nil {
		s.sendError(sess, CmdUndoResp, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	if beforeSnap.State != rpc.RoomStatePlaying {
		s.sendError(sess, CmdUndoResp, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}

	mySide := s.sideOfPlayer(roomID, sess.UID(), beforeSnap)
	if beforeSnap.CurrentTurn == mySide {
		s.sendError(sess, CmdUndoResp, seq, ErrInvalidParam, "轮到您行棋时不可悔棋，仅刚落子后可请求悔棋")
		return nil
	}
	const steps int32 = 1
	if beforeSnap.MoveCount < steps {
		s.sendError(sess, CmdUndoResp, seq, ErrInvalidParam, "开局尚未走子，暂不可悔棋")
		return nil
	}

	timeout := s.undoOfferTimeout
	if timeout <= 0 {
		timeout = defaultUndoOfferTimeout
	}
	timeoutSec := int32(math.Ceil(timeout.Seconds()))
	if timeoutSec < 1 {
		timeoutSec = 1
	}

	var (
		peerUID        int64
		fromNick       string
		expiresAtMs    int64
		remainingCount *int32
		errMsg         string
	)
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	if !ok || cur == nil || cur.phase != RoomPhasePlaying {
		errMsg = "当前对局未在进行中"
	} else if cur.pendingUndoUID != 0 {
		if cur.pendingUndoUID == sess.UID() {
			errMsg = "已发送悔棋请求，请等待对手回应"
		} else {
			errMsg = "对手已发起悔棋请求，请直接回应"
		}
	} else if (sess.UID() == cur.redUID && cur.redUndoCount >= maxPvPUndoPerPlayer) ||
		(sess.UID() == cur.blackUID && cur.blackUndoCount >= maxPvPUndoPerPlayer) {
		errMsg = "本局悔棋次数已用完（最多 3 次）"
	} else if (sess.UID() == cur.redUID && cur.redUndoUsedThisTurn) || (sess.UID() == cur.blackUID && cur.blackUndoUsedThisTurn) {
		errMsg = "本回合已请求过悔棋，请先落子后再试"
	} else {
		cur.stopPendingUndoTimerLocked()
		cur.pendingUndoUID = sess.UID()
		cur.pendingUndoSteps = steps
		cur.pendingUndoReqID++
		reqID := cur.pendingUndoReqID
		var rem int32
		if sess.UID() == cur.redUID {
			cur.redUndoUsedThisTurn = true
			cur.redUndoCount++
			rem = int32(maxPvPUndoPerPlayer - cur.redUndoCount)
			peerUID = cur.blackUID
			fromNick = cur.redNickname
		} else {
			cur.blackUndoUsedThisTurn = true
			cur.blackUndoCount++
			rem = int32(maxPvPUndoPerPlayer - cur.blackUndoCount)
			peerUID = cur.redUID
			fromNick = cur.blackNickname
		}
		if rem < 0 {
			rem = 0
		}
		remainingCount = &rem
		expiresAtMs = time.Now().Add(timeout).UnixMilli()
		cur.pendingUndoTimer = time.AfterFunc(timeout, func() {
			s.onUndoOfferTimeout(roomID, reqID)
		})
	}
	s.roomMu.Unlock()

	if errMsg != "" {
		s.sendError(sess, CmdUndoResp, seq, ErrInvalidParam, errMsg)
		return nil
	}
	if fromNick == "" {
		fromNick = sess.Nickname()
	}

	if respFrame, mErr := MarshalEnvelope(CmdUndoResp, seq, ErrOK, "", UndoResp{
		RoomID:         roomID,
		Pending:        true,
		Message:        "已向对手发送悔棋请求，等待对方回应",
		TimeoutSec:     timeoutSec,
		ExpiresAtMs:    expiresAtMs,
		RemainingCount: remainingCount,
	}); mErr == nil {
		_ = sess.Send(respFrame)
	}
	if peerUID > 0 {
		if notifyFrame, mErr := MarshalEnvelope(CmdUndoOfferNotify, 0, ErrOK, "", UndoOfferNotify{
			RoomID:       roomID,
			FromUID:      sess.UID(),
			FromNickname: fromNick,
			Steps:        steps,
			Active:       true,
			TimeoutSec:   timeoutSec,
			ExpiresAtMs:  expiresAtMs,
		}); mErr == nil {
			s.hub.SendTo(peerUID, notifyFrame)
		}
	}
	return nil
}

func (s *Server) onUndoOfferTimeout(roomID string, reqID uint64) {
	if s.ctx.Err() != nil || roomID == "" || reqID == 0 {
		return
	}
	var (
		requesterUID int64
		peerUID      int64
	)
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	if !ok || cur == nil || cur.phase != RoomPhasePlaying || cur.pendingUndoUID == 0 || cur.pendingUndoReqID != reqID {
		s.roomMu.Unlock()
		return
	}
	requesterUID = cur.pendingUndoUID
	if requesterUID == cur.redUID {
		peerUID = cur.blackUID
	} else if requesterUID == cur.blackUID {
		peerUID = cur.redUID
	}
	cur.pendingUndoUID = 0
	cur.pendingUndoSteps = 0
	cur.pendingUndoTimer = nil
	s.roomMu.Unlock()

	if peerUID > 0 {
		if closeFrame, mErr := MarshalEnvelope(CmdUndoOfferNotify, 0, ErrOK, "", UndoOfferNotify{
			RoomID: roomID,
			Active: false,
		}); mErr == nil {
			s.hub.SendTo(peerUID, closeFrame)
		}
	}
	if requesterUID > 0 {
		if reqFrame, mErr := MarshalEnvelope(CmdUndoResp, 0, ErrOK, "", UndoResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "对手超时未回应，悔棋请求已自动拒绝",
		}); mErr == nil {
			s.hub.SendTo(requesterUID, reqFrame)
		}
	}
}

func (s *Server) handleUndoReply(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdUndoResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdUndoResp, seq, ErrInternal, "battle backend unavailable")
		return nil
	}
	var req UndoReplyReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdUndoResp, seq, ErrInvalidParam, "invalid undo reply payload")
			return nil
		}
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdUndoResp, seq, ErrRoomNotFound, "room_id is required")
		return nil
	}

	var (
		requesterUID int64
		steps        int32
		errCode      int32
		errMsg       string
	)
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	switch {
	case !ok || cur == nil:
		errCode, errMsg = ErrRoomNotFound, "room not found"
	case sess.UID() != cur.redUID && sess.UID() != cur.blackUID:
		errCode, errMsg = ErrUnauthorized, "player not in room"
	case cur.phase != RoomPhasePlaying:
		errCode, errMsg = ErrGameAlreadyOver, "game is not in playing state"
	case cur.pendingUndoUID == 0:
		errCode, errMsg = ErrInvalidParam, "当前没有待处理的悔棋请求"
	case cur.pendingUndoUID == sess.UID():
		errCode, errMsg = ErrInvalidParam, "不能回应自己发起的悔棋请求"
	default:
		requesterUID = cur.pendingUndoUID
		steps = cur.pendingUndoSteps
		cur.stopPendingUndoTimerLocked()
		cur.pendingUndoUID = 0
		cur.pendingUndoSteps = 0
	}
	s.roomMu.Unlock()

	if errCode != 0 {
		s.sendError(sess, CmdUndoResp, seq, errCode, errMsg)
		return nil
	}

	if closeFrame, mErr := MarshalEnvelope(CmdUndoOfferNotify, 0, ErrOK, "", UndoOfferNotify{
		RoomID: roomID,
		Active: false,
	}); mErr == nil {
		_ = sess.Send(closeFrame)
	}

	if !req.Accept {
		if reqFrame, mErr := MarshalEnvelope(CmdUndoResp, 0, ErrOK, "", UndoResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "对手拒绝了悔棋请求",
		}); mErr == nil {
			s.hub.SendTo(requesterUID, reqFrame)
		}
		if selfFrame, mErr := MarshalEnvelope(CmdUndoResp, seq, ErrOK, "", UndoResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "已拒绝悔棋请求",
		}); mErr == nil {
			_ = sess.Send(selfFrame)
		}
		return nil
	}

	notifyRequesterUndoFailed := func() {
		if reqFrame, mErr := MarshalEnvelope(CmdUndoResp, 0, ErrOK, "", UndoResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "悔棋失败",
		}); mErr == nil {
			s.hub.SendTo(requesterUID, reqFrame)
		}
	}

	beforeSnap, err := s.battle.GetSnapshot(ctx, roomID, requesterUID)
	if err != nil || beforeSnap == nil {
		notifyRequesterUndoFailed()
		s.sendError(sess, CmdUndoResp, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	if beforeSnap.State != rpc.RoomStatePlaying {
		notifyRequesterUndoFailed()
		s.sendError(sess, CmdUndoResp, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}

	afterSnap, err := s.battle.UndoMove(ctx, roomID, requesterUID, steps)
	if err != nil {
		notifyRequesterUndoFailed()
		s.sendError(sess, CmdUndoResp, seq, ErrInvalidParam, err.Error())
		return nil
	}

	undone := int(beforeSnap.MoveCount - afterSnap.MoveCount)
	if undone < 0 {
		undone = int(steps)
	}
	s.undoReplayMoves(roomID, undone, afterSnap)
	s.attachSnapshotSkins(ctx, afterSnap)
	s.broadcastRoomSnapshotForRoom(ctx, roomID, 0, 0, afterSnap)

	if reqFrame, mErr := MarshalEnvelope(CmdUndoResp, 0, ErrOK, "", UndoResp{
		RoomID:   roomID,
		Accepted: true,
		Message:  "对方已同意悔棋",
	}); mErr == nil {
		s.hub.SendTo(requesterUID, reqFrame)
	}
	if selfFrame, mErr := MarshalEnvelope(CmdUndoResp, seq, ErrOK, "", UndoResp{
		RoomID:   roomID,
		Accepted: true,
		Message:  "已同意对手悔棋",
	}); mErr == nil {
		_ = sess.Send(selfFrame)
	}
	return nil
}

func (s *Server) handlePvPDrawOffer(ctx context.Context, sess Session, seq uint64, roomID string) error {
	snap, err := s.battle.GetSnapshot(ctx, roomID, sess.UID())
	if err != nil || snap == nil {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	if snap.State != rpc.RoomStatePlaying {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}
	mySide := s.sideOfPlayer(roomID, sess.UID(), snap)
	if snap.CurrentTurn != mySide {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrInvalidParam, "仅轮到您行棋时可请求和棋")
		return nil
	}

	var (
		peerUID        int64
		fromNick       string
		remainingCount *int32
		errMsg         string
	)
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	if !ok || cur == nil || cur.phase != RoomPhasePlaying {
		errMsg = "当前对局未在进行中"
	} else if cur.pendingDrawUID != 0 {
		if cur.pendingDrawUID == sess.UID() {
			errMsg = "已发送和棋请求，请等待对手回应"
		} else {
			errMsg = "对手已发起和棋请求，请直接回应"
		}
	} else if (sess.UID() == cur.redUID && cur.redDrawCount >= maxPvPDrawPerPlayer) ||
		(sess.UID() == cur.blackUID && cur.blackDrawCount >= maxPvPDrawPerPlayer) {
		errMsg = "本局提和次数已用完（最多 3 次）"
	} else if (sess.UID() == cur.redUID && cur.redDrawUsedThisTurn) || (sess.UID() == cur.blackUID && cur.blackDrawUsedThisTurn) {
		errMsg = "本回合已请求过和棋，请先落子后再试"
	} else if !cur.lastDrawOfferAt.IsZero() && time.Since(cur.lastDrawOfferAt) < drawOfferCooldown {
		errMsg = "求和过于频繁，请稍后再试"
	} else {
		cur.pendingDrawUID = sess.UID()
		cur.lastDrawOfferAt = time.Now()
		var rem int32
		if sess.UID() == cur.redUID {
			cur.redDrawUsedThisTurn = true
			cur.redDrawCount++
			rem = int32(maxPvPDrawPerPlayer - cur.redDrawCount)
			peerUID = cur.blackUID
			fromNick = cur.redNickname
		} else {
			cur.blackDrawUsedThisTurn = true
			cur.blackDrawCount++
			rem = int32(maxPvPDrawPerPlayer - cur.blackDrawCount)
			peerUID = cur.redUID
			fromNick = cur.blackNickname
		}
		if rem < 0 {
			rem = 0
		}
		remainingCount = &rem
	}
	s.roomMu.Unlock()

	if errMsg != "" {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrInvalidParam, errMsg)
		return nil
	}
	if fromNick == "" {
		fromNick = sess.Nickname()
	}

	if respFrame, mErr := MarshalEnvelope(CmdDrawOfferResp, seq, ErrOK, "", DrawOfferResp{
		RoomID:         roomID,
		Pending:        true,
		Message:        "已向对手发送和棋请求，等待对方回应",
		RemainingCount: remainingCount,
	}); mErr == nil {
		_ = sess.Send(respFrame)
	}
	if peerUID > 0 {
		if notifyFrame, mErr := MarshalEnvelope(CmdDrawOfferNotify, 0, ErrOK, "", DrawOfferNotify{
			RoomID:       roomID,
			FromUID:      sess.UID(),
			FromNickname: fromNick,
			Active:       true,
		}); mErr == nil {
			s.hub.SendTo(peerUID, notifyFrame)
		}
	}
	return nil
}

func (s *Server) handleDrawReply(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrInternal, "battle backend unavailable")
		return nil
	}
	var req DrawReplyReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdDrawOfferResp, seq, ErrInvalidParam, "invalid draw reply payload")
			return nil
		}
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrRoomNotFound, "room_id is required")
		return nil
	}

	var (
		requesterUID int64
		matchID      string
		redUID       int64
		blackUID     int64
		errCode      int32
		errMsg       string
	)
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	switch {
	case !ok || cur == nil:
		errCode, errMsg = ErrRoomNotFound, "room not found"
	case sess.UID() != cur.redUID && sess.UID() != cur.blackUID:
		errCode, errMsg = ErrUnauthorized, "player not in room"
	case cur.phase != RoomPhasePlaying:
		errCode, errMsg = ErrGameAlreadyOver, "game is not in playing state"
	case cur.pendingDrawUID == 0:
		errCode, errMsg = ErrInvalidParam, "当前没有待处理的和棋请求"
	case cur.pendingDrawUID == sess.UID():
		errCode, errMsg = ErrInvalidParam, "不能回应自己发起的和棋请求"
	default:
		requesterUID = cur.pendingDrawUID
		matchID = cur.matchID
		redUID = cur.redUID
		blackUID = cur.blackUID
		cur.pendingDrawUID = 0
	}
	s.roomMu.Unlock()

	if errCode != 0 {
		s.sendError(sess, CmdDrawOfferResp, seq, errCode, errMsg)
		return nil
	}

	if closeFrame, mErr := MarshalEnvelope(CmdDrawOfferNotify, 0, ErrOK, "", DrawOfferNotify{
		RoomID: roomID,
		Active: false,
	}); mErr == nil {
		_ = sess.Send(closeFrame)
	}

	if !req.Accept {
		if reqFrame, mErr := MarshalEnvelope(CmdDrawOfferResp, 0, ErrOK, "", DrawOfferResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "对手拒绝了和棋请求",
		}); mErr == nil {
			s.hub.SendTo(requesterUID, reqFrame)
		}
		if selfFrame, mErr := MarshalEnvelope(CmdDrawOfferResp, seq, ErrOK, "", DrawOfferResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "已拒绝和棋请求",
		}); mErr == nil {
			_ = sess.Send(selfFrame)
		}
		return nil
	}

	// 保存终局棋盘快照供赛后刷新查看，并立即移除 C++ 房间以停止计时器。
	if finalSnap, snapErr := s.battle.GetSnapshot(ctx, roomID, sess.UID()); snapErr == nil && finalSnap != nil {
		finalSnap.State = rpc.RoomStateFinished
		finalSnap.Winner = rpc.SideNone
		finalSnap.GameOverReason = rpc.GameOverDrawAgreed
		s.roomMu.Lock()
		if cur, exists := s.rooms[roomID]; exists && cur != nil {
			cur.postGameSnap = finalSnap
		}
		s.roomMu.Unlock()
	}
	s.removeBattleRoom(roomID)

	if reqFrame, mErr := MarshalEnvelope(CmdDrawOfferResp, 0, ErrOK, "", DrawOfferResp{
		RoomID:   roomID,
		Accepted: true,
		Message:  "双方同意和棋",
	}); mErr == nil {
		s.hub.SendTo(requesterUID, reqFrame)
	}
	if selfFrame, mErr := MarshalEnvelope(CmdDrawOfferResp, seq, ErrOK, "", DrawOfferResp{
		RoomID:   roomID,
		Accepted: true,
		Message:  "双方同意和棋",
	}); mErr == nil {
		_ = sess.Send(selfFrame)
	}

	s.emitGameOver(rpc.GameOverInfo{
		RoomID:   roomID,
		MatchID:  matchID,
		RedUID:   redUID,
		BlackUID: blackUID,
		Winner:   rpc.SideNone,
		Reason:   rpc.GameOverDrawAgreed,
	})
	return nil
}

const analyzeDefaultBudgetMs = int32(800)

func (s *Server) handleAnalyze(_ context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdAnalyzeResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	var req AnalyzeReq
	if err := json.Unmarshal(payload, &req); err != nil {
		s.sendError(sess, CmdAnalyzeResp, seq, ErrInvalidParam, "invalid analyze payload")
		return nil
	}
	if req.CurrentTurn != rpc.SideRed && req.CurrentTurn != rpc.SideBlack {
		s.sendError(sess, CmdAnalyzeResp, seq, ErrInvalidParam, "invalid current_turn")
		return nil
	}
	if len(req.Pieces) == 0 || len(req.Pieces) > 32 {
		s.sendError(sess, CmdAnalyzeResp, seq, ErrInvalidParam, "invalid pieces count")
		return nil
	}

	mode := req.Mode
	if mode == 0 {
		mode = rpc.GameModeJieqi
	}
	// Strictly validate coordinates/side and sanitize pieces so unrevealed pieces are always PieceHidden.
	sanitizedPieces := make([]rpc.VisiblePiece, len(req.Pieces))
	for i, p := range req.Pieces {
		if p.Row < 0 || p.Row > 9 || p.Col < 0 || p.Col > 8 || (p.Side != rpc.SideRed && p.Side != rpc.SideBlack) {
			s.sendError(sess, CmdAnalyzeResp, seq, ErrInvalidParam, "invalid piece coordinate or side")
			return nil
		}
		if p.IsHidden {
			p.Type = rpc.PieceHidden
		}
		sanitizedPieces[i] = p
	}

	uid := sess.UID()
	taskCtx, taskCancel := context.WithCancel(s.ctx)
	s.analyzeMu.Lock()
	if prev, exists := s.analyzeTasks[uid]; exists && prev.cancel != nil {
		prev.cancel()
	}
	s.analyzeNextSeq++
	taskToken := s.analyzeNextSeq
	s.analyzeTasks[uid] = analyzeTask{token: taskToken, cancel: taskCancel}
	s.analyzeMu.Unlock()

	sanitizedSnap := &rpc.RoomSnapshot{
		RoomID:      "REPLAY-ANALYZE",
		State:       rpc.RoomStatePlaying,
		Mode:        mode,
		CurrentTurn: req.CurrentTurn,
		Pieces:      sanitizedPieces,
	}

	reqID := req.RequestID
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer taskCancel()
		defer func() {
			s.analyzeMu.Lock()
			if cur, ok := s.analyzeTasks[uid]; ok && cur.token == taskToken {
				delete(s.analyzeTasks, uid)
			}
			s.analyzeMu.Unlock()
		}()

		var (
			bestMove rpc.Move
			winrate  = 0.5
			found    bool
		)
		if s.ai != nil {
			budgetMs := analyzeDefaultBudgetMs
			if s.aiTimeBudgetMs > 0 && s.aiTimeBudgetMs < budgetMs {
				budgetMs = s.aiTimeBudgetMs
			}
			aiTimeout := time.Duration(budgetMs)*time.Millisecond + 3*time.Second
			aiCtx, aiCancel := context.WithTimeout(taskCtx, aiTimeout)
			aiRes, aiErr := s.ai.ComputeAIMove(aiCtx, rpc.AIMoveRequest{
				RoomID:        "REPLAY-ANALYZE",
				Snapshot:      sanitizedSnap,
				AISide:        req.CurrentTurn,
				Difficulty:    rpc.AIDifficultyMedium,
				TimeBudgetMs:  budgetMs,
				WorkerThreads: 2,
				Priority:      rpc.AIPriorityAnalysis,
			})
			aiCancel()
			if aiErr == nil && aiRes != nil {
				bestMove = aiRes.BestMove
				if aiRes.WinrateEstimate >= 0 && aiRes.WinrateEstimate <= 1 {
					winrate = float64(aiRes.WinrateEstimate)
				}
				found = true
			}
		}

		if taskCtx.Err() != nil {
			return
		}

		if !found {
			candidates := generateBotCandidateMoves(sanitizedSnap, req.CurrentTurn)
			if len(candidates) == 0 {
				s.sendError(sess, CmdAnalyzeResp, seq, ErrIllegalMove, "no legal move to analyze")
				return
			}
			bestMove = candidates[0]
		}

		frame, mErr := MarshalEnvelope(CmdAnalyzeResp, seq, ErrOK, "", AnalyzeResp{
			RequestID:       reqID,
			From:            bestMove.From,
			To:              bestMove.To,
			WinrateEstimate: winrate,
		})
		if mErr != nil {
			return
		}
		_ = sess.Send(frame)
	}()
	return nil
}

func (s *Server) handleAnalyzeCancel(_ context.Context, sess Session, _ uint64, _ []byte) error {
	if sess.UID() == 0 {
		return nil
	}
	s.cancelAnalyzeForUID(sess.UID())
	return nil
}

func (s *Server) cancelAnalyzeForUID(uid int64) {
	if uid == 0 {
		return
	}
	s.analyzeMu.Lock()
	task, ok := s.analyzeTasks[uid]
	if ok {
		delete(s.analyzeTasks, uid)
	}
	s.analyzeMu.Unlock()
	if ok && task.cancel != nil {
		task.cancel()
	}
}
