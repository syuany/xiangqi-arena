package gateway

import (
	"context"
	"strings"
	"time"

	"xiangqi-arena/internal/lobby"
	"xiangqi-arena/internal/match"
	"xiangqi-arena/internal/rpc"
)

func (s *Server) consumeBattleEvents() {
	defer s.wg.Done()
	ch := s.battle.Events()
	for {
		select {
		case <-s.ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if ev.Event == "game_over" {
				s.emitGameOver(rpc.GameOverInfo{
					RoomID:   ev.RoomID,
					MatchID:  ev.MatchID,
					RedUID:   ev.RedUID,
					BlackUID: ev.BlackUID,
					Winner:   ev.Winner,
					Reason:   ev.Reason,
				})
			}
		}
	}
}

func (s *Server) emitGameOver(info rpc.GameOverInfo) {
	s.clearPendingPvPRequests(info.RoomID, "")
	meta := s.getRoomBinding(info.RoomID)
	if info.MatchID == "" && meta != nil {
		info.MatchID = meta.matchID
	}
	if info.MatchID == "" {
		info.MatchID = info.RoomID
	}
	if info.RedUID == 0 && meta != nil {
		info.RedUID = meta.redUID
	}
	if info.BlackUID == 0 && meta != nil {
		info.BlackUID = meta.blackUID
	}

	redFallbackELO := match.DefaultELO
	blackFallbackELO := match.DefaultELO
	if meta != nil {
		if meta.redELO > 0 {
			redFallbackELO = meta.redELO
		}
		if meta.blackELO > 0 {
			blackFallbackELO = meta.blackELO
		}
	}

	var (
		redDelta      int32
		blackDelta    int32
		redELO        int32
		blackELO      int32
		redPvEStats   *lobby.PvEStats
		blackPvEStats *lobby.PvEStats
		redPvPStats   *lobby.DifficultyRecord
		blackPvPStats *lobby.DifficultyRecord
	)
	if info.MatchID != "" && info.RedUID != 0 && info.BlackUID != 0 && info.RedUID != info.BlackUID {
		settlement, applied, err := s.users.SettleMatch(
			info.MatchID,
			info.RedUID,
			info.BlackUID,
			redFallbackELO,
			blackFallbackELO,
			int32(info.Winner),
		)
		if err == nil {
			if !applied {
				// 该 match_id 已完成结算并推送终局通知，严格幂等跳过重复广播与加减分；
				// 好友 PVP 房（requireReady && !isPvE）终局后需保留赛后房间，绝不误删。
				s.stopBotForRoom(info.RoomID)
				if meta == nil || !meta.requireReady || meta.isPvE {
					s.unbindRoom(info.RoomID)
				}
				return
			}
			redDelta = settlement.RedDelta
			blackDelta = settlement.BlackDelta
			redELO = settlement.RedELO
			blackELO = settlement.BlackELO

			if meta != nil && meta.isPvE {
				diff := int32(meta.aiDifficulty)
				if info.RedUID > 0 {
					outcome := int32(0)
					if info.Winner == rpc.SideRed {
						outcome = 1
					} else if info.Winner == rpc.SideBlack {
						outcome = -1
					}
					if stats, ok := s.users.RecordPvEResult(info.RedUID, diff, outcome); ok {
						cp := stats
						redPvEStats = &cp
					}
				}
				if info.BlackUID > 0 {
					outcome := int32(0)
					if info.Winner == rpc.SideBlack {
						outcome = 1
					} else if info.Winner == rpc.SideRed {
						outcome = -1
					}
					if stats, ok := s.users.RecordPvEResult(info.BlackUID, diff, outcome); ok {
						cp := stats
						blackPvEStats = &cp
					}
				}
			} else if info.RedUID > 0 && info.BlackUID > 0 {
				redOutcome := int32(0)
				blackOutcome := int32(0)
				if info.Winner == rpc.SideRed {
					redOutcome = 1
					blackOutcome = -1
				} else if info.Winner == rpc.SideBlack {
					redOutcome = -1
					blackOutcome = 1
				}
				if stats, ok := s.users.RecordPvPResult(info.RedUID, redOutcome); ok {
					cp := stats
					redPvPStats = &cp
				}
				if stats, ok := s.users.RecordPvPResult(info.BlackUID, blackOutcome); ok {
					cp := stats
					blackPvPStats = &cp
				}
			}

			syncCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			if u, ok := s.users.GetByUID(info.RedUID); ok {
				s.syncUserToLeaderboard(syncCtx, u)
			}
			if u, ok := s.users.GetByUID(info.BlackUID); ok {
				s.syncUserToLeaderboard(syncCtx, u)
			}
			cancel()
		}
	}

	var (
		redPointsReward   int64
		blackPointsReward int64
		redPoints         int64
		blackPoints       int64
		undoPenalty       bool
	)
	// 仅人机对局按难度分级发放积分（PVP 暂不发放人机积分）；使用悔棋的对局积分减半。
	if s.shop != nil && info.MatchID != "" && meta != nil && meta.isPvE {
		rewardCtx, rewardCancel := context.WithTimeout(context.Background(), 2*time.Second)
		rule := pveRewardRule(meta.aiDifficulty)
		if meta.undoUsed {
			rule.WinPoints /= undoPenaltyPointsDivisor
			rule.DrawPoints /= undoPenaltyPointsDivisor
			rule.LossPoints /= undoPenaltyPointsDivisor
			undoPenalty = true
		}
		if reward, rErr := s.shop.RewardMatchWithRule(rewardCtx, info.MatchID, info.RedUID, info.BlackUID, int32(info.Winner), rule); rErr == nil {
			redPointsReward = reward.RedReward
			blackPointsReward = reward.BlackReward
			redPoints = reward.RedTotalPoints
			blackPoints = reward.BlackTotalPoints
		}
		rewardCancel()
	}

	notify := GameOverNotify{
		RoomID:            info.RoomID,
		MatchID:           info.MatchID,
		RedUID:            info.RedUID,
		BlackUID:          info.BlackUID,
		Winner:            info.Winner,
		Reason:            info.Reason,
		RedELODelta:       redDelta,
		BlackELODelta:     blackDelta,
		RedELO:            redELO,
		BlackELO:          blackELO,
		RedPointsReward:   redPointsReward,
		BlackPointsReward: blackPointsReward,
		RedPoints:         redPoints,
		BlackPoints:       blackPoints,
		RedPvEStats:       redPvEStats,
		BlackPvEStats:     blackPvEStats,
		RedPvPStats:       redPvPStats,
		BlackPvPStats:     blackPvPStats,
		UndoPenalty:       undoPenalty,
	}

	frame, err := MarshalEnvelope(CmdGameOverNotify, 0, ErrOK, "", notify)
	if err == nil {
		sent := make(map[int64]struct{}, 2)
		sendIfActive := func(uid int64) {
			if uid <= 0 {
				return
			}
			if meta != nil && meta.hasPlayerLeft(uid) {
				return
			}
			if _, dup := sent[uid]; dup {
				return
			}
			s.hub.SendTo(uid, frame)
			sent[uid] = struct{}{}
		}
		sendIfActive(info.RedUID)
		sendIfActive(info.BlackUID)
		redUID, blackUID := s.playersOfRoom(info.RoomID)
		sendIfActive(redUID)
		sendIfActive(blackUID)
	}

	s.finishReplayForRoom(info, redDelta, blackDelta)
	s.stopBotForRoom(info.RoomID)

	var (
		postGameBinding *roomBinding
		waitingBinding  *roomBinding
		shouldDestroy   bool
	)
	s.roomMu.Lock()
	if cur, ok := s.rooms[info.RoomID]; ok && cur != nil && cur.requireReady && !cur.isPvE {
		_, redOnline := s.hub.Get(cur.redUID)
		_, blackOnline := s.hub.Get(cur.blackUID)
		redPresent := cur.redUID > 0 && !cur.redLeft && redOnline
		blackPresent := cur.blackUID > 0 && !cur.blackLeft && blackOnline

		switch {
		case redPresent && blackPresent:
			cur.transitionToPostGame()
			cp := *cur
			postGameBinding = &cp
		case redPresent || blackPresent:
			var keepUID, evictUID int64
			var keepNick string
			var keepELO int32
			if redPresent {
				keepUID, keepNick, keepELO = cur.redUID, cur.redNickname, cur.redELO
				evictUID = cur.blackUID
			} else {
				keepUID, keepNick, keepELO = cur.blackUID, cur.blackNickname, cur.blackELO
				evictUID = cur.redUID
			}
			if evictUID > 0 && s.uidRoom[evictUID] == info.RoomID {
				delete(s.uidRoom, evictUID)
			}
			cur.hostUID = keepUID
			cur.redUID = keepUID
			cur.redNickname = keepNick
			cur.redELO = keepELO
			cur.blackUID = 0
			cur.blackNickname = ""
			cur.blackELO = 0
			cur.transitionToWaiting()
			s.uidRoom[keepUID] = info.RoomID
			cp := *cur
			waitingBinding = &cp
		default:
			shouldDestroy = true
		}
	}
	s.roomMu.Unlock()

	if postGameBinding != nil {
		// 好友 PVP 房间双方均在线：保留 6 位房间与聊天记录，进入赛后复盘/再来一局阶段。
		s.broadcastRoomLobbyNotify(info.RoomID, postGameBinding, false, "")
		return
	}
	if waitingBinding != nil {
		// 好友 PVP 房间终局时仅一方留房：自动踢出已掉线/已离开方，留房方接任房主并切回等待入座态。
		rebuildCtx, rebuildCancel := context.WithTimeout(context.Background(), 3*time.Second)
		s.rebuildWaitingRoomForHost(rebuildCtx, info.RoomID, waitingBinding, "对手已离开房间")
		rebuildCancel()
		return
	}
	if shouldDestroy {
		s.destroyRoom(info.RoomID)
		return
	}
	s.unbindRoom(info.RoomID)
}

func (s *Server) syncUserToLeaderboard(ctx context.Context, u lobby.User) {
	if s.leaderboard == nil || u.UID <= 0 {
		return
	}
	_ = s.leaderboard.Upsert(ctx, lobby.LeaderboardEntry{
		UID:       u.UID,
		Nickname:  u.Nickname,
		ELO:       u.ELO,
		RankTitle: match.RankTitle(u.ELO),
		Wins:      u.Wins,
		Losses:    u.Losses,
	})
}

func (s *Server) isDevAccount(nickname string) bool {
	if len(s.devAccounts) == 0 {
		return false
	}
	_, ok := s.devAccounts[strings.ToLower(strings.TrimSpace(nickname))]
	return ok
}

func (s *Server) humanRecipientsOfRoom(roomID string, snap *rpc.RoomSnapshot) []int64 {
	meta := s.getRoomBinding(roomID)
	redUID, blackUID := s.playersOfRoom(roomID)
	if snap != nil {
		if redUID == 0 {
			redUID = snap.RedPlayer.UID
		}
		if blackUID == 0 {
			blackUID = snap.BlackPlayer.UID
		}
	}
	recipients := make([]int64, 0, 2)
	if redUID > 0 && (meta == nil || !meta.hasPlayerLeft(redUID)) {
		recipients = append(recipients, redUID)
	}
	if blackUID > 0 && blackUID != redUID && (meta == nil || !meta.hasPlayerLeft(blackUID)) {
		recipients = append(recipients, blackUID)
	}
	return recipients
}

func (s *Server) snapshotForViewer(ctx context.Context, roomID string, viewerUID int64, fallback *rpc.RoomSnapshot) *rpc.RoomSnapshot {
	var snap *rpc.RoomSnapshot
	if s.battle != nil {
		reqCtx := ctx
		if reqCtx == nil || reqCtx.Err() != nil {
			reqCtx = s.ctx
		}
		fetchCtx, cancel := context.WithTimeout(reqCtx, 3*time.Second)
		fetched, err := s.battle.GetSnapshot(fetchCtx, roomID, viewerUID)
		cancel()
		if err == nil && fetched != nil {
			if b := s.getRoomBinding(roomID); b != nil && b.requireReady && b.phase == RoomPhaseWaiting {
				s.applyLobbyGuestToSnapshot(fetched, b)
			}
			s.attachSnapshotSkins(reqCtx, fetched)
			snap = fetched
		}
	}
	if snap == nil {
		snap = fallback
	}
	return sanitizeSnapshotForViewer(snap, viewerUID)
}

// sanitizeSnapshotForViewer enforces asymmetric Jieqi Fog-of-War as a
// defense-in-depth layer:
//   - Unrevealed board pieces are always PieceHidden.
//   - RedCaptured hidden entries are visible only to Red; Black and spectators see PieceHidden.
//   - BlackCaptured hidden entries are visible only to Black; Red and spectators see PieceHidden.
func sanitizeSnapshotForViewer(snap *rpc.RoomSnapshot, viewerUID int64) *rpc.RoomSnapshot {
	if snap == nil {
		return nil
	}
	cp := *snap
	if snap.RedPlayer.Skins != nil {
		skinsCopy := *snap.RedPlayer.Skins
		cp.RedPlayer.Skins = &skinsCopy
	}
	if snap.BlackPlayer.Skins != nil {
		skinsCopy := *snap.BlackPlayer.Skins
		cp.BlackPlayer.Skins = &skinsCopy
	}
	cp.Pieces = make([]rpc.VisiblePiece, len(snap.Pieces))
	for i, p := range snap.Pieces {
		if p.IsHidden {
			p.Type = rpc.PieceHidden
		}
		cp.Pieces[i] = p
	}
	cp.RedCaptured = append([]rpc.PieceType(nil), snap.RedCaptured...)
	cp.RedCapturedHidden = append([]bool(nil), snap.RedCapturedHidden...)
	cp.BlackCaptured = append([]rpc.PieceType(nil), snap.BlackCaptured...)
	cp.BlackCapturedHidden = append([]bool(nil), snap.BlackCapturedHidden...)

	viewerSide := rpc.SideNone
	if viewerUID != 0 && viewerUID == cp.RedPlayer.UID {
		viewerSide = rpc.SideRed
	} else if viewerUID != 0 && viewerUID == cp.BlackPlayer.UID {
		viewerSide = rpc.SideBlack
	}

	if viewerSide != rpc.SideRed {
		for i := range cp.RedCaptured {
			if i < len(cp.RedCapturedHidden) && cp.RedCapturedHidden[i] {
				cp.RedCaptured[i] = rpc.PieceHidden
			}
		}
	}
	if viewerSide != rpc.SideBlack {
		for i := range cp.BlackCaptured {
			if i < len(cp.BlackCapturedHidden) && cp.BlackCapturedHidden[i] {
				cp.BlackCaptured[i] = rpc.PieceHidden
			}
		}
	}
	return &cp
}

func (s *Server) broadcastRoomSnapshotForRoom(ctx context.Context, roomID string, actorUID int64, actorSeq uint64, actorSnap *rpc.RoomSnapshot) {
	recipients := s.humanRecipientsOfRoom(roomID, actorSnap)
	for _, uid := range recipients {
		seq := uint64(0)
		var viewerSnap *rpc.RoomSnapshot
		if uid == actorUID && actorSnap != nil {
			seq = actorSeq
			viewerSnap = sanitizeSnapshotForViewer(actorSnap, uid)
		} else {
			viewerSnap = s.snapshotForViewer(ctx, roomID, uid, actorSnap)
		}
		if viewerSnap == nil {
			continue
		}
		if frame, err := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", viewerSnap); err == nil {
			s.hub.SendTo(uid, frame)
		}
	}
}

func (s *Server) broadcastMoveOutcome(ctx context.Context, roomID string, actorUID int64, actorSeq uint64, move rpc.Move, outcome *rpc.MoveOutcome) {
	if outcome == nil {
		return
	}
	recipients := s.humanRecipientsOfRoom(roomID, outcome.Snapshot)
	for _, uid := range recipients {
		seq := uint64(0)
		capturedPiece := outcome.CapturedPiece
		var viewerSnap *rpc.RoomSnapshot
		if uid == actorUID {
			seq = actorSeq
			if outcome.Snapshot != nil {
				viewerSnap = sanitizeSnapshotForViewer(outcome.Snapshot, uid)
			} else {
				viewerSnap = s.snapshotForViewer(ctx, roomID, uid, nil)
			}
		} else {
			if outcome.Captured && outcome.CapturedWasHidden {
				capturedPiece = rpc.PieceHidden
			}
			viewerSnap = s.snapshotForViewer(ctx, roomID, uid, outcome.Snapshot)
		}
		bc := MoveBroadcast{
			RoomID:            roomID,
			ActorUID:          actorUID,
			Move:              move,
			Revealed:          outcome.Revealed,
			RevealedPiece:     outcome.RevealedPiece,
			Captured:          outcome.Captured,
			CapturedPiece:     capturedPiece,
			CapturedWasHidden: outcome.CapturedWasHidden,
			IsCheck:           outcome.IsCheck,
			Snapshot:          viewerSnap,
		}
		if frame, err := MarshalEnvelope(CmdMoveBroadcast, seq, ErrOK, "", bc); err == nil {
			s.hub.SendTo(uid, frame)
		}
	}
}

func (s *Server) broadcastToRoom(roomID string, frame []byte) {
	meta := s.getRoomBinding(roomID)
	redUID, blackUID := s.playersOfRoom(roomID)
	if redUID > 0 && (meta == nil || !meta.hasPlayerLeft(redUID)) {
		s.hub.SendTo(redUID, frame)
	}
	if blackUID > 0 && blackUID != redUID && (meta == nil || !meta.hasPlayerLeft(blackUID)) {
		s.hub.SendTo(blackUID, frame)
	}
}

func (s *Server) sendError(sess Session, cmd uint32, seq uint64, code int32, msg string) {
	frame, err := MarshalEnvelope(cmd, seq, code, msg, nil)
	if err == nil {
		_ = sess.Send(frame)
	}
}
