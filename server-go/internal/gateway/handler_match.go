package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"

	"xiangqi-arena/internal/lobby"
	"xiangqi-arena/internal/match"
	"xiangqi-arena/internal/rpc"
	"xiangqi-arena/internal/shop"
)

func (s *Server) handleMatchStart(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdMatchStartResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdMatchStartResp, seq, ErrInternal, "battle backend unavailable")
		return nil
	}
	var req MatchStartReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdMatchStartResp, seq, ErrInvalidParam, "invalid match start payload")
			return nil
		}
	}
	mode := req.Mode
	if mode == 0 {
		mode = rpc.GameModeJieqi
	}

	if roomID := s.roomOfUID(sess.UID()); roomID != "" {
		if req.MatchType == MatchTypePvEAI {
			if binding := s.getRoomBinding(roomID); binding != nil && binding.isPvE &&
				(sess.UID() == binding.redUID || sess.UID() == binding.blackUID) {
				s.abandonPvERoom(roomID)
			} else {
				s.sendError(sess, CmdMatchStartResp, seq, ErrAlreadyInRoom, "already in an active room")
				return nil
			}
		} else {
			s.sendError(sess, CmdMatchStartResp, seq, ErrAlreadyInRoom, "already in an active room")
			return nil
		}
	}

	user := s.users.EnsureUser(sess.UID(), sess.Nickname())

	// PvE 人机模式：跳过排位队列，直接开局对接 C++ 多线程揭棋 AI 引擎。
	if req.MatchType == MatchTypePvEAI {
		return s.startPvERoom(ctx, sess, seq, user, mode, req.AIDifficulty, req.PreferredSide)
	}

	err := s.matchPool.Enqueue(&match.Ticket{
		UID:      user.UID,
		Nickname: user.Nickname,
		Mode:     int32(mode),
		ELO:      user.ELO,
	})
	if err != nil {
		code := ErrInvalidParam
		if errors.Is(err, match.ErrAlreadyQueued) {
			code = ErrAlreadyInMatch
		}
		s.sendError(sess, CmdMatchStartResp, seq, code, err.Error())
		return nil
	}

	frame, err := MarshalEnvelope(CmdMatchStartResp, seq, ErrOK, "", MatchStartResp{
		EstimatedWaitSec: s.estimatedWaitSec,
		QueueSize:        s.matchPool.QueueSize(),
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	return nil
}

// ensureRoomRuntime 在 gateway 重启或内存房间绑定丢失后，依据 battle 权威快照自动恢复
// roomBinding（含 isPvE、aiDifficulty）并重新拉起缺失的 Bot 协程。
func (s *Server) ensureRoomRuntime(snap *rpc.RoomSnapshot) {
	if snap == nil || snap.RoomID == "" || snap.State != rpc.RoomStatePlaying {
		return
	}
	roomID := snap.RoomID
	redUID := snap.RedPlayer.UID
	blackUID := snap.BlackPlayer.UID
	redIsBot := redUID < 0
	blackIsBot := blackUID < 0
	isPvE := redIsBot || blackIsBot || strings.HasPrefix(roomID, "PVE-")

	var (
		botUID  int64
		botSide rpc.Side
		botNick string
	)
	if redIsBot {
		botUID = redUID
		botSide = rpc.SideRed
		botNick = snap.RedPlayer.Nickname
	} else if blackIsBot {
		botUID = blackUID
		botSide = rpc.SideBlack
		botNick = snap.BlackPlayer.Nickname
	}

	inferredDiff := inferAIDifficultyFromNickname(botNick)

	binding := s.getRoomBinding(roomID)
	if binding == nil {
		// 防止迟到的旧房间请求在玩家已切入新房间后复活已放弃的旧人机局或覆盖 uidRoom。
		if redUID > 0 {
			if curRoom := s.roomOfUID(redUID); curRoom != "" && curRoom != roomID {
				return
			}
		}
		if blackUID > 0 {
			if curRoom := s.roomOfUID(blackUID); curRoom != "" && curRoom != roomID {
				return
			}
		}
		var redELO, blackELO int32
		if redUID > 0 {
			if u, ok := s.users.GetByUID(redUID); ok {
				redELO = u.ELO
			}
		} else if redIsBot {
			_, redELO = aiOpponentProfile(inferredDiff)
		}
		if blackUID > 0 {
			if u, ok := s.users.GetByUID(blackUID); ok {
				blackELO = u.ELO
			}
		} else if blackIsBot {
			_, blackELO = aiOpponentProfile(inferredDiff)
		}
		mode := snap.Mode
		if mode == 0 {
			mode = rpc.GameModeJieqi
		}
		unlimited := snap.RedPlayer.StepLeftMs == 0 && snap.RedPlayer.TotalLeftMs == 0 &&
			snap.BlackPlayer.StepLeftMs == 0 && snap.BlackPlayer.TotalLeftMs == 0
		inferredPhase := RoomPhasePlaying
		if snap.State == rpc.RoomStateWaiting {
			inferredPhase = RoomPhaseWaiting
		} else if snap.State == rpc.RoomStateFinished {
			inferredPhase = RoomPhasePostGame
		}
		binding = &roomBinding{
			matchID:       snap.MatchID,
			mode:          mode,
			redUID:        redUID,
			blackUID:      blackUID,
			redELO:        redELO,
			blackELO:      blackELO,
			blackIsBot:    blackIsBot,
			isPvE:         isPvE,
			aiDifficulty:  inferredDiff,
			unlimitedTime: unlimited,
			phase:         inferredPhase,
		}
		s.bindRoom(roomID, binding)
	}

	if isPvE && botUID != 0 {
		diff := binding.aiDifficulty
		if diff < rpc.AIDifficultyEasy || diff > rpc.AIDifficultyMaster {
			diff = inferredDiff
		}
		s.ensureBotForRoom(roomID, botUID, botSide, diff, snap.CurrentTurn == botSide)
	}
}

func inferAIDifficultyFromNickname(nick string) rpc.AIDifficulty {
	trimmed := strings.TrimSpace(nick)
	switch {
	case strings.Contains(trimmed, "入门"):
		return rpc.AIDifficultyEasy
	case strings.Contains(trimmed, "大师"):
		return rpc.AIDifficultyMaster
	default:
		return rpc.AIDifficultyMedium
	}
}

func (s *Server) removeBattleRoom(roomID string) {
	if roomID == "" || s.battle == nil {
		return
	}
	rmCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = s.battle.RemoveRoom(rmCtx, roomID)
}

// destroyRoom 彻底销毁房间：停止 Bot、清理 Gateway 内存绑定与聊天记录，并移除 C++ 战斗服房间实例。
func (s *Server) destroyRoom(roomID string) {
	if roomID == "" {
		return
	}
	s.stopBotForRoom(roomID)
	s.unbindRoom(roomID)
	s.removeBattleRoom(roomID)
}

// abandonPvERoom 直接中止当前人机对局并释放房间与 Bot 协程，不触发认输、不计胜负、不扣棋力也不下发结算。
func (s *Server) abandonPvERoom(roomID string) {
	s.destroyRoom(roomID)
}

// handleDisconnectFromRoom 处理玩家断线/切号离开当前房间：
// - 若处于好友房 WAITING / POSTGAME 阶段，直接将其移出座位（留房对手接任房主并切回 WAITING；若双方均离线则销毁房间）；
// - 若处于对局进行中（PLAYING）或其他模式，仅通知 C++ 战斗服触发掉线倒计时并实时推送对手离线状态。
func (s *Server) handleDisconnectFromRoom(ctx context.Context, roomID string, uid int64) {
	if roomID == "" || uid == 0 {
		return
	}
	if s.leaveInteractiveRoom(ctx, roomID, uid, true) {
		return
	}
	if s.battle != nil {
		_ = s.battle.UpdatePresence(ctx, roomID, uid, false)
	}
	s.clearPendingPvPRequestsOnDisconnect(roomID, uid)
	s.notifyPeerPresence(roomID, uid, false)
}

// leaveInteractiveRoom 在好友房赛前（WAITING）或赛后（POSTGAME）原子校验并移除指定玩家，返回是否已处理：
//   - 若在持锁校验时房间不存在、非 requireReady 或已切入 PLAYING，则不做任何修改并返回 false（消除 TOCTOU 竞态）；
//   - 若房内仍有另一位在线玩家（显式退房时只要仍有另一位玩家，断线时要求该对手仍在线），
//     将其保留在房间内并转移房主至红方空席，重置准备态并重建干净的等待态 C++ 房间；
//   - 若双方均已离开或均已断线，则彻底销毁房间，避免旧房号被重新拉起僵尸局。
func (s *Server) leaveInteractiveRoom(ctx context.Context, roomID string, uid int64, isDisconnect bool) bool {
	var (
		updated  *roomBinding
		otherUID int64
	)
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	if !ok || cur == nil || !cur.requireReady || !cur.isInteractiveLobbyPhase() {
		s.roomMu.Unlock()
		return false
	}
	if s.uidRoom[uid] == roomID {
		delete(s.uidRoom, uid)
	}
	var otherNick string
	var otherELO int32
	if uid == cur.redUID {
		otherUID = cur.blackUID
		otherNick = cur.blackNickname
		otherELO = cur.blackELO
	} else if uid == cur.blackUID {
		otherUID = cur.redUID
		otherNick = cur.redNickname
		otherELO = cur.redELO
	}
	keepPeer := otherUID > 0
	if keepPeer && isDisconnect {
		_, keepPeer = s.hub.Get(otherUID)
	}
	if keepPeer {
		cur.hostUID = otherUID
		cur.redUID = otherUID
		cur.redNickname = otherNick
		cur.redELO = otherELO
		cur.blackUID = 0
		cur.blackNickname = ""
		cur.blackELO = 0
		cur.transitionToWaiting()
		s.uidRoom[otherUID] = roomID
		cp := *cur
		updated = &cp
	} else {
		otherUID = 0
	}
	s.roomMu.Unlock()

	if otherUID > 0 && updated != nil {
		s.rebuildWaitingRoomForHost(ctx, roomID, updated, "对手已离开房间")
		return true
	}
	// 双方均已离开或均已断线，彻底销毁房间及 C++ 实例，防止旧房号被重新拉起僵尸局。
	s.destroyRoom(roomID)
	return true
}

// rebuildWaitingRoomForHost 为留房玩家重建干净的 C++ 等待态房间（执红、空黑席），
// 推送最新快照与 pregame 大厅通知，避免残留终局快照或旧红黑映射。
func (s *Server) rebuildWaitingRoomForHost(ctx context.Context, roomID string, updated *roomBinding, notice string) {
	if updated == nil || updated.redUID <= 0 {
		return
	}
	var hostSnap *rpc.RoomSnapshot
	if s.battle != nil {
		s.removeBattleRoom(roomID)
		newMatchID := fmt.Sprintf("M-%s-%d", roomID, time.Now().UnixNano())
		createdSnap, createErr := s.battle.CreateRoom(ctx, rpc.CreateRoomParams{
			RoomID:         roomID,
			MatchID:        newMatchID,
			Mode:           updated.mode,
			RedUID:         updated.redUID,
			RedNickname:    updated.redNickname,
			BlackUID:       0,
			StepTimeoutMs:  updated.stepTimeoutMs,
			TotalTimeoutMs: updated.totalTimeoutMs,
		})
		if createErr == nil && createdSnap != nil {
			var roomGone bool
			s.roomMu.Lock()
			if cur, exists := s.rooms[roomID]; exists && cur != nil {
				cur.matchID = createdSnap.MatchID
				cp := *cur
				updated = &cp
				hostSnap = createdSnap
			} else {
				roomGone = true
			}
			s.roomMu.Unlock()
			if roomGone {
				s.removeBattleRoom(roomID)
				return
			}
		}
	}
	if hostSnap != nil {
		s.attachSnapshotSkins(ctx, hostSnap)
		if snapFrame, mErr := MarshalEnvelope(CmdRoomSnapshotNotify, 0, ErrOK, "", sanitizeSnapshotForViewer(hostSnap, updated.redUID)); mErr == nil {
			s.hub.SendTo(updated.redUID, snapFrame)
		}
	}
	s.broadcastRoomLobbyNotify(roomID, updated, false, notice)
}

// leavePlayingPvPRoom 处理 PVP 对局进行中（RoomPhasePlaying）的主动退出房间：
//   - 若战斗服已无该房间、房间已结束/处于等待态或席位不完整，不计逃跑次数，直接清理房间绑定；
//   - Case A（对手尚未主动离开）：标记本方已离开、解除 uidRoom 绑定、累加逃跑次数，并复用断线通知逻辑（对手看到离线，超时判负）；
//   - Case B（对手先前已主动离开）：不计逃跑次数，立即判本方因对手掉线超时获胜并销毁房间。
func (s *Server) leavePlayingPvPRoom(ctx context.Context, roomID string, uid int64) bool {
	preBinding := s.getRoomBinding(roomID)
	if preBinding == nil || preBinding.isPvE || preBinding.phase != RoomPhasePlaying {
		return false
	}
	if uid != preBinding.redUID && uid != preBinding.blackUID {
		return false
	}
	if preBinding.redUID == 0 || preBinding.blackUID == 0 {
		s.destroyRoom(roomID)
		return true
	}
	if s.battle != nil {
		snap, snapErr := s.battle.GetSnapshot(ctx, roomID, uid)
		if snapErr != nil || snap == nil || snap.State != rpc.RoomStatePlaying {
			s.destroyRoom(roomID)
			return true
		}
	}

	var (
		alreadyLeft bool
		oppLeft     bool
		leaverSide  rpc.Side
		matchID     string
		redUID      int64
		blackUID    int64
	)
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	if !ok || cur == nil || cur.isPvE || cur.phase != RoomPhasePlaying {
		s.roomMu.Unlock()
		return false
	}
	if cur.redUID == 0 || cur.blackUID == 0 {
		s.roomMu.Unlock()
		s.destroyRoom(roomID)
		return true
	}
	switch uid {
	case cur.redUID:
		leaverSide = rpc.SideRed
	case cur.blackUID:
		leaverSide = rpc.SideBlack
	default:
		s.roomMu.Unlock()
		return false
	}
	if cur.hasPlayerLeft(uid) {
		alreadyLeft = true
	} else {
		oppLeft = cur.opponentHasLeft(uid)
		cur.markPlayerLeft(uid)
	}
	if s.uidRoom[uid] == roomID {
		delete(s.uidRoom, uid)
	}
	matchID = cur.matchID
	redUID = cur.redUID
	blackUID = cur.blackUID
	s.roomMu.Unlock()

	if alreadyLeft {
		return true
	}

	if oppLeft {
		// 对手已先逃跑离开，本方在对局结束前也退出：算本方胜利，不计逃跑，立即结算并销毁房间。
		s.removeBattleRoom(roomID)
		s.emitGameOver(rpc.GameOverInfo{
			RoomID:   roomID,
			MatchID:  matchID,
			RedUID:   redUID,
			BlackUID: blackUID,
			Winner:   leaverSide,
			Reason:   rpc.GameOverDisconnectTimeout,
		})
		s.destroyRoom(roomID)
		return true
	}

	// 本方率先主动离开进行中的 PVP 对局：记录逃跑并按掉线流处理（对手视角视为掉线）。
	s.users.IncrementEscapeCount(uid)
	if s.battle != nil {
		_ = s.battle.UpdatePresence(ctx, roomID, uid, false)
	}
	s.clearPendingPvPRequestsOnDisconnect(roomID, uid)
	s.notifyPeerPresence(roomID, uid, false)
	return true
}

func (s *Server) handleLeaveRoom(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdLeaveRoomResp, seq, ErrUnauthorized, "please login first")
		return nil
	}

	var req LeaveRoomReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdLeaveRoomResp, seq, ErrInvalidParam, "invalid leave room payload")
			return nil
		}
	}

	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		frame, err := MarshalEnvelope(CmdLeaveRoomResp, seq, ErrOK, "", LeaveRoomResp{
			Left: false,
		})
		if err != nil {
			return err
		}
		_ = sess.Send(frame)
		return nil
	}

	binding := s.getRoomBinding(roomID)
	if binding == nil {
		// 若房间绑定已不存在，顺手清理残留的 uidRoom 映射以保持幂等。
		s.roomMu.Lock()
		if s.uidRoom[sess.UID()] == roomID {
			delete(s.uidRoom, sess.UID())
		}
		s.roomMu.Unlock()
		frame, err := MarshalEnvelope(CmdLeaveRoomResp, seq, ErrOK, "", LeaveRoomResp{
			RoomID: roomID,
			Left:   true,
		})
		if err != nil {
			return err
		}
		_ = sess.Send(frame)
		return nil
	}

	if sess.UID() != binding.redUID && sess.UID() != binding.blackUID {
		// 清理可能残留的陈旧 uidRoom 映射，避免玩家被卡死。
		s.roomMu.Lock()
		if s.uidRoom[sess.UID()] == roomID {
			delete(s.uidRoom, sess.UID())
		}
		s.roomMu.Unlock()
		s.sendError(sess, CmdLeaveRoomResp, seq, ErrUnauthorized, "not a member of the room")
		return nil
	}

	if binding.isPvE {
		// 人机对局允许随时放弃并退出房间，不结算胜负、不计入战绩、不扣棋力或积分。
		s.abandonPvERoom(roomID)
	} else if binding.requireReady {
		if !s.leaveInteractiveRoom(ctx, roomID, sess.UID(), false) {
			if !s.leavePlayingPvPRoom(ctx, roomID, sess.UID()) {
				s.roomMu.Lock()
				if s.uidRoom[sess.UID()] == roomID {
					delete(s.uidRoom, sess.UID())
				}
				s.roomMu.Unlock()
			}
		}
	} else {
		if !s.leavePlayingPvPRoom(ctx, roomID, sess.UID()) {
			s.roomMu.Lock()
			if s.uidRoom[sess.UID()] == roomID {
				delete(s.uidRoom, sess.UID())
			}
			s.roomMu.Unlock()
			s.destroyRoom(roomID)
		}
	}

	frame, err := MarshalEnvelope(CmdLeaveRoomResp, seq, ErrOK, "", LeaveRoomResp{
		RoomID: roomID,
		Left:   true,
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	return nil
}

func (s *Server) startPvERoom(ctx context.Context, sess Session, seq uint64, user lobby.User, mode rpc.GameMode, diff rpc.AIDifficulty, preferredSide rpc.Side) error {
	if diff < rpc.AIDifficultyEasy || diff > rpc.AIDifficultyMaster {
		diff = rpc.AIDifficultyMedium
	}
	s.matchPool.Cancel(user.UID)

	roomID := s.allocateSixDigitRoomID(roomPrefixPvEAI, user.UID)
	matchID := fmt.Sprintf("M-%s-%d", roomID, time.Now().UnixNano())
	botUID := -(900000 + s.nextRoomSeq.Add(1))
	botNick, botELO := aiOpponentProfile(diff)

	humanSide := rpc.SideRed
	botSide := rpc.SideBlack
	redUID, redNick, redELO := user.UID, user.Nickname, user.ELO
	blackUID, blackNick, blackELO := botUID, botNick, botELO
	blackIsBot := true
	if preferredSide == rpc.SideBlack {
		humanSide = rpc.SideBlack
		botSide = rpc.SideRed
		redUID, redNick, redELO = botUID, botNick, botELO
		blackUID, blackNick, blackELO = user.UID, user.Nickname, user.ELO
		blackIsBot = false
	}

	snap, err := s.battle.CreateRoom(ctx, rpc.CreateRoomParams{
		RoomID:         roomID,
		MatchID:        matchID,
		Mode:           mode,
		RedUID:         redUID,
		RedNickname:    redNick,
		BlackUID:       blackUID,
		BlackNickname:  blackNick,
		StepTimeoutMs:  0,
		TotalTimeoutMs: 0,
		UnlimitedTime:  true,
	})
	if err != nil {
		s.releaseRoomReservation(roomID)
		s.sendError(sess, CmdMatchStartResp, seq, ErrInternal, err.Error())
		return nil
	}

	s.bindRoom(roomID, &roomBinding{
		matchID:       matchID,
		mode:          mode,
		redUID:        redUID,
		blackUID:      blackUID,
		redELO:        redELO,
		blackELO:      blackELO,
		blackIsBot:    blackIsBot,
		isPvE:         true,
		aiDifficulty:  diff,
		unlimitedTime: true,
		phase:         RoomPhasePlaying,
	})
	s.startReplayForRoom(roomID, snap)
	s.attachSnapshotSkins(ctx, snap)

	if frame, mErr := MarshalEnvelope(CmdMatchStartResp, seq, ErrOK, "", MatchStartResp{
		EstimatedWaitSec: 0,
		QueueSize:        0,
	}); mErr == nil {
		_ = sess.Send(frame)
	}

	foundNotify := MatchFoundNotify{
		RoomID:   roomID,
		MatchID:  matchID,
		Mode:     mode,
		YourSide: humanSide,
		Opponent: MatchOpponent{
			UID:       botUID,
			Nickname:  botNick,
			ELO:       botELO,
			RankTitle: match.RankTitle(botELO),
			IsBot:     true,
		},
	}
	if frame, mErr := MarshalEnvelope(CmdMatchFoundNotify, 0, ErrOK, "", foundNotify); mErr == nil {
		_ = sess.Send(frame)
	}

	s.broadcastRoomSnapshotForRoom(ctx, roomID, user.UID, 0, snap)
	s.startBotForRoom(roomID, botUID, botSide, diff)
	return nil
}

func aiOpponentProfile(diff rpc.AIDifficulty) (nickname string, elo int32) {
	switch diff {
	case rpc.AIDifficultyEasy:
		return "入门", 1100
	case rpc.AIDifficultyMaster:
		return "大师", 1800
	default:
		return "进阶", 1400
	}
}

func pveRewardRule(diff rpc.AIDifficulty) shop.MatchRewardRule {
	switch diff {
	case rpc.AIDifficultyEasy:
		return shop.MatchRewardRule{
			WinPoints:  shop.RewardEasyWinPoints,
			DrawPoints: shop.RewardEasyDrawPoints,
			LossPoints: shop.RewardEasyLossPoints,
		}
	case rpc.AIDifficultyMaster:
		return shop.MatchRewardRule{
			WinPoints:  shop.RewardMasterWinPoints,
			DrawPoints: shop.RewardMasterDrawPoints,
			LossPoints: shop.RewardMasterLossPoints,
		}
	default:
		return shop.MatchRewardRule{
			WinPoints:  shop.RewardMediumWinPoints,
			DrawPoints: shop.RewardMediumDrawPoints,
			LossPoints: shop.RewardMediumLossPoints,
		}
	}
}

func (s *Server) handleMatchCancel(_ context.Context, sess Session, seq uint64, _ []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdMatchCancelResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	cancelled := s.matchPool.Cancel(sess.UID())
	frame, err := MarshalEnvelope(CmdMatchCancelResp, seq, ErrOK, "", MatchCancelResp{
		Cancelled: cancelled,
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	return nil
}

func (s *Server) onMatchFound(res match.Result) {
	if s.battle == nil || s.ctx.Err() != nil {
		return
	}

	_, redOnline := s.hub.Get(res.RedUID)
	redAvailable := redOnline && s.roomOfUID(res.RedUID) == ""
	blackAvailable := res.BlackIsBot
	if !res.BlackIsBot {
		_, blackOnline := s.hub.Get(res.BlackUID)
		blackAvailable = blackOnline && s.roomOfUID(res.BlackUID) == ""
	}
	// 若有真人刚掉线或已手动进入其他房间，避免拉入第二房间，并将仍空闲在线的一方放回队列。
	if !redAvailable || !blackAvailable {
		if redAvailable {
			_ = s.matchPool.Enqueue(&match.Ticket{
				UID:      res.RedUID,
				Nickname: res.RedNickname,
				Mode:     res.Mode,
				ELO:      res.RedELO,
			})
		}
		if !res.BlackIsBot && blackAvailable {
			_ = s.matchPool.Enqueue(&match.Ticket{
				UID:      res.BlackUID,
				Nickname: res.BlackNickname,
				Mode:     res.Mode,
				ELO:      res.BlackELO,
			})
		}
		return
	}

	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()

	snap, err := s.battle.CreateRoom(ctx, rpc.CreateRoomParams{
		RoomID:        res.RoomID,
		MatchID:       res.MatchID,
		Mode:          rpc.GameMode(res.Mode),
		RedUID:        res.RedUID,
		RedNickname:   res.RedNickname,
		BlackUID:      res.BlackUID,
		BlackNickname: res.BlackNickname,
	})
	if err != nil {
		s.logger.Warn("create matched room failed",
			zap.String("room_id", res.RoomID),
			zap.String("match_id", res.MatchID),
			zap.Error(err),
		)
		return
	}

	s.bindRoom(res.RoomID, &roomBinding{
		matchID:      res.MatchID,
		mode:         rpc.GameMode(res.Mode),
		redUID:       res.RedUID,
		blackUID:     res.BlackUID,
		redELO:       res.RedELO,
		blackELO:     res.BlackELO,
		blackIsBot:   res.BlackIsBot,
		isPvE:        res.BlackIsBot,
		aiDifficulty: rpc.AIDifficultyMedium,
		phase:        RoomPhasePlaying,
	})
	s.startReplayForRoom(res.RoomID, snap)

	redNotify := MatchFoundNotify{
		RoomID:   res.RoomID,
		MatchID:  res.MatchID,
		Mode:     rpc.GameMode(res.Mode),
		YourSide: rpc.SideRed,
		Opponent: MatchOpponent{
			UID:       res.BlackUID,
			Nickname:  res.BlackNickname,
			ELO:       res.BlackELO,
			RankTitle: match.RankTitle(res.BlackELO),
			IsBot:     res.BlackIsBot,
		},
	}
	if frame, mErr := MarshalEnvelope(CmdMatchFoundNotify, 0, ErrOK, "", redNotify); mErr == nil {
		s.hub.SendTo(res.RedUID, frame)
	}

	if !res.BlackIsBot {
		blackNotify := MatchFoundNotify{
			RoomID:   res.RoomID,
			MatchID:  res.MatchID,
			Mode:     rpc.GameMode(res.Mode),
			YourSide: rpc.SideBlack,
			Opponent: MatchOpponent{
				UID:       res.RedUID,
				Nickname:  res.RedNickname,
				ELO:       res.RedELO,
				RankTitle: match.RankTitle(res.RedELO),
				IsBot:     false,
			},
		}
		if frame, mErr := MarshalEnvelope(CmdMatchFoundNotify, 0, ErrOK, "", blackNotify); mErr == nil {
			s.hub.SendTo(res.BlackUID, frame)
		}
	}

	s.attachSnapshotSkins(ctx, snap)
	s.broadcastRoomSnapshotForRoom(ctx, res.RoomID, res.RedUID, 0, snap)

	if res.BlackIsBot {
		s.startBotForRoom(res.RoomID, res.BlackUID, rpc.SideBlack, rpc.AIDifficultyMedium)
	}
}
