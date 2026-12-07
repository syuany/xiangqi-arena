package gateway

import (
	"context"
	"time"

	"xiangqi-arena/internal/rpc"
)

// RoomPhase 明确刻画房间生命周期的互斥有限状态机，避免多布尔标志组合出非法状态。
type RoomPhase uint8

const (
	// RoomPhaseWaiting 表示赛前等待/准备阶段（含好友房等待入座与双方点击准备）。
	RoomPhaseWaiting RoomPhase = iota
	// RoomPhasePlaying 表示对局进行中（C++ 战斗服正常计时与走子）。
	RoomPhasePlaying
	// RoomPhasePostGame 表示好友 PVP 赛后复盘/再来一局阶段。
	RoomPhasePostGame
	// RoomPhaseClosed 表示房间已彻底关闭销毁。
	RoomPhaseClosed
)

const (
	maxPvPUndoPerPlayer = 3
	maxPvPDrawPerPlayer = 3
)

// String 返回房间生命周期阶段的可读日志名称。
func (p RoomPhase) String() string {
	switch p {
	case RoomPhaseWaiting:
		return "waiting"
	case RoomPhasePlaying:
		return "playing"
	case RoomPhasePostGame:
		return "postgame"
	case RoomPhaseClosed:
		return "closed"
	default:
		return "unknown"
	}
}

// lobbyPhaseString 返回下发给前端 RoomLobbyNotify.Phase 的协议字符串，保持前后端 wire 兼容。
func (p RoomPhase) lobbyPhaseString() string {
	switch p {
	case RoomPhaseWaiting:
		return "pregame"
	case RoomPhasePlaying:
		return "playing"
	case RoomPhasePostGame:
		return "postgame"
	case RoomPhaseClosed:
		return "closed"
	default:
		return "playing"
	}
}

type roomBinding struct {
	matchID               string
	mode                  rpc.GameMode
	hostUID               int64
	redUID                int64
	blackUID              int64
	redNickname           string
	blackNickname         string
	redELO                int32
	blackELO              int32
	blackIsBot            bool
	isPvE                 bool
	aiDifficulty          rpc.AIDifficulty
	unlimitedTime         bool
	requireReady          bool
	phase                 RoomPhase
	redReady              bool
	blackReady            bool
	redLeft               bool
	blackLeft             bool
	totalTimeoutMs        int64
	stepTimeoutMs         int64
	roundNum              int32
	lastFEN               string
	lastMoveAtMs          int64
	replayStarted         bool
	lastDrawOfferAt       time.Time
	drawOfferPending      bool
	undoUsed              bool
	pendingDrawUID        int64
	pendingUndoUID        int64
	pendingUndoSteps      int32
	pendingUndoReqID      uint64
	pendingUndoTimer      *time.Timer
	redUndoUsedThisTurn   bool
	blackUndoUsedThisTurn bool
	redDrawUsedThisTurn   bool
	blackDrawUsedThisTurn bool
	redUndoCount          int
	blackUndoCount        int
	redDrawCount          int
	blackDrawCount        int
	postGameSnap          *rpc.RoomSnapshot
}

func (b *roomBinding) stopPendingUndoTimerLocked() {
	if b != nil && b.pendingUndoTimer != nil {
		b.pendingUndoTimer.Stop()
		b.pendingUndoTimer = nil
	}
}

func (b *roomBinding) resetTurnOfferUsageLocked() {
	if b == nil {
		return
	}
	b.stopPendingUndoTimerLocked()
	b.pendingDrawUID = 0
	b.pendingUndoUID = 0
	b.pendingUndoSteps = 0
	b.pendingUndoReqID = 0
	b.redUndoUsedThisTurn = false
	b.blackUndoUsedThisTurn = false
	b.redDrawUsedThisTurn = false
	b.blackDrawUsedThisTurn = false
	b.redUndoCount = 0
	b.blackUndoCount = 0
	b.redDrawCount = 0
	b.blackDrawCount = 0
}

func (b *roomBinding) isInteractiveLobbyPhase() bool {
	return b != nil && (b.phase == RoomPhaseWaiting || b.phase == RoomPhasePostGame)
}

func (b *roomBinding) hasPlayerLeft(uid int64) bool {
	if b == nil || uid == 0 {
		return false
	}
	if uid == b.redUID {
		return b.redLeft
	}
	if uid == b.blackUID {
		return b.blackLeft
	}
	return false
}

func (b *roomBinding) markPlayerLeft(uid int64) {
	if b == nil || uid == 0 {
		return
	}
	if uid == b.redUID {
		b.redLeft = true
	} else if uid == b.blackUID {
		b.blackLeft = true
	}
}

func (b *roomBinding) opponentHasLeft(uid int64) bool {
	if b == nil || uid == 0 {
		return false
	}
	if uid == b.redUID {
		return b.blackLeft
	}
	if uid == b.blackUID {
		return b.redLeft
	}
	return false
}

func (b *roomBinding) transitionToWaiting() {
	if b == nil {
		return
	}
	b.phase = RoomPhaseWaiting
	b.redReady = false
	b.blackReady = false
	b.redLeft = false
	b.blackLeft = false
	b.replayStarted = false
	b.postGameSnap = nil
	b.resetTurnOfferUsageLocked()
}

func (b *roomBinding) transitionToPlaying() {
	if b == nil {
		return
	}
	b.phase = RoomPhasePlaying
	b.redReady = false
	b.blackReady = false
	b.redLeft = false
	b.blackLeft = false
	b.replayStarted = false
	b.postGameSnap = nil
	b.resetTurnOfferUsageLocked()
}

func (b *roomBinding) transitionToPostGame() {
	if b == nil {
		return
	}
	b.phase = RoomPhasePostGame
	b.redReady = false
	b.blackReady = false
	b.replayStarted = false
	b.resetTurnOfferUsageLocked()
}

func (b *roomBinding) transitionToClosed() {
	if b == nil {
		return
	}
	b.phase = RoomPhaseClosed
	b.redReady = false
	b.blackReady = false
	b.redLeft = false
	b.blackLeft = false
	b.replayStarted = false
	b.postGameSnap = nil
	b.resetTurnOfferUsageLocked()
}

type analyzeTask struct {
	token  uint64
	cancel context.CancelFunc
}

func (s *Server) reserveRoom(roomID string, redUID int64) bool {
	s.roomMu.Lock()
	if _, exists := s.rooms[roomID]; exists {
		s.roomMu.Unlock()
		return false
	}
	s.rooms[roomID] = &roomBinding{redUID: redUID, phase: RoomPhaseWaiting}
	roomCount := len(s.rooms)
	s.roomMu.Unlock()
	s.setActiveRoomsMetric(roomCount)
	return true
}

func (s *Server) releaseRoomReservation(roomID string) {
	s.roomMu.Lock()
	delete(s.rooms, roomID)
	delete(s.roomChatHistory, roomID)
	roomCount := len(s.rooms)
	s.roomMu.Unlock()
	s.setActiveRoomsMetric(roomCount)
}

func (s *Server) bindRoom(roomID string, binding *roomBinding) {
	var needSubscribe bool
	s.roomMu.Lock()
	s.rooms[roomID] = binding
	if binding.redUID > 0 && !binding.redLeft {
		s.uidRoom[binding.redUID] = roomID
	}
	if binding.blackUID > 0 && !binding.blackLeft {
		s.uidRoom[binding.blackUID] = roomID
	}
	if _, subscribed := s.roomChatCancels[roomID]; !subscribed {
		needSubscribe = true
	}
	roomCount := len(s.rooms)
	s.roomMu.Unlock()
	s.setActiveRoomsMetric(roomCount)

	if needSubscribe {
		if cancelFn, err := s.chat.SubscribeRoom(s.ctx, roomID, s.onRoomChat); err == nil {
			s.roomMu.Lock()
			if _, stillActive := s.rooms[roomID]; stillActive {
				if prev, dup := s.roomChatCancels[roomID]; dup && prev != nil {
					prev()
				}
				s.roomChatCancels[roomID] = cancelFn
			} else {
				cancelFn()
			}
			s.roomMu.Unlock()
		}
	}
}

func (s *Server) updateRoomPlayers(roomID, matchID string, redUID, blackUID int64) {
	var redELO, blackELO int32
	if redUID > 0 {
		if u, ok := s.users.GetByUID(redUID); ok {
			redELO = u.ELO
		}
	}
	if blackUID > 0 {
		if u, ok := s.users.GetByUID(blackUID); ok {
			blackELO = u.ELO
		}
	}

	var existing *roomBinding
	s.roomMu.RLock()
	if cur, ok := s.rooms[roomID]; ok {
		cp := *cur
		existing = &cp
	}
	s.roomMu.RUnlock()

	if existing == nil {
		existing = &roomBinding{phase: RoomPhasePlaying}
	} else if existing.phase == RoomPhasePostGame || existing.phase == RoomPhaseClosed {
		// Never resurrect a finished/postgame/closed room back into playing phase.
		return
	} else if !existing.requireReady {
		existing.phase = RoomPhasePlaying
	}
	if matchID != "" {
		existing.matchID = matchID
	}
	existing.redUID = redUID
	existing.blackUID = blackUID
	if redELO > 0 {
		existing.redELO = redELO
	}
	if blackELO > 0 {
		existing.blackELO = blackELO
	}
	s.bindRoom(roomID, existing)
}

func (s *Server) getRoomBinding(roomID string) *roomBinding {
	s.roomMu.RLock()
	defer s.roomMu.RUnlock()
	if b, ok := s.rooms[roomID]; ok {
		cp := *b
		return &cp
	}
	return nil
}

func (s *Server) unbindRoom(roomID string) {
	var cancelChat func()
	s.roomMu.Lock()
	if b, ok := s.rooms[roomID]; ok {
		b.transitionToClosed()
		if b.redUID > 0 && s.uidRoom[b.redUID] == roomID {
			delete(s.uidRoom, b.redUID)
		}
		if b.blackUID > 0 && s.uidRoom[b.blackUID] == roomID {
			delete(s.uidRoom, b.blackUID)
		}
		delete(s.rooms, roomID)
	}
	if fn, ok := s.roomChatCancels[roomID]; ok {
		cancelChat = fn
		delete(s.roomChatCancels, roomID)
	}
	delete(s.roomChatHistory, roomID)
	roomCount := len(s.rooms)
	s.roomMu.Unlock()
	s.setActiveRoomsMetric(roomCount)

	if cancelChat != nil {
		cancelChat()
	}
}

func (s *Server) roomOfUID(uid int64) string {
	s.roomMu.RLock()
	defer s.roomMu.RUnlock()
	return s.uidRoom[uid]
}

func (s *Server) playersOfRoom(roomID string) (int64, int64) {
	s.roomMu.RLock()
	defer s.roomMu.RUnlock()
	if b, ok := s.rooms[roomID]; ok {
		return b.redUID, b.blackUID
	}
	return 0, 0
}
