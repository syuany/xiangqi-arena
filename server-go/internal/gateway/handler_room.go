package gateway

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"xiangqi-arena/internal/rpc"
)

// allocateSixDigitRoomID 生成 6 位纯数字房间号（首位按模式分桶：1=好友房PVP, 2=匹配PVP, 8=人机PvE），
// 后 5 位使用加密随机数并在活跃房间表内去重，兼顾防猜号与日志/统计按首位快速分类。
func (s *Server) allocateSixDigitRoomID(prefix int, redUID int64) string {
	maxSuffix := big.NewInt(100000)
	for attempt := 0; attempt < 64; attempt++ {
		var suffix int64
		if n, err := rand.Int(rand.Reader, maxSuffix); err == nil {
			suffix = n.Int64()
		} else {
			suffix = s.nextRoomSeq.Add(1) % 100000
		}
		candidate := fmt.Sprintf("%d%05d", prefix, suffix)
		if s.reserveRoom(candidate, redUID) {
			return candidate
		}
	}
	for {
		suffix := s.nextRoomSeq.Add(1) % 100000
		candidate := fmt.Sprintf("%d%05d", prefix, suffix)
		if s.reserveRoom(candidate, redUID) {
			return candidate
		}
	}
}

func normalizeRoomTimeControl(totalMs, stepMs int64) (int64, int64, error) {
	if totalMs == 0 {
		totalMs = defaultPVPTotalTimeoutMs
	}
	if stepMs == 0 {
		stepMs = defaultPVPStepTimeoutMs
	}
	if totalMs < minPVPTotalTimeoutMs || totalMs > maxPVPTotalTimeoutMs {
		return 0, 0, errors.New("局时须在 1 分钟至 60 分钟之间")
	}
	if stepMs < minPVPStepTimeoutMs || stepMs > maxPVPStepTimeoutMs {
		return 0, 0, errors.New("步时须在 10 秒至 10 分钟之间")
	}
	if stepMs > totalMs {
		return 0, 0, errors.New("步时不能大于局时")
	}
	return totalMs, stepMs, nil
}

func (s *Server) applyLobbyGuestToSnapshot(snap *rpc.RoomSnapshot, b *roomBinding) {
	if snap == nil || b == nil {
		return
	}
	if b.blackUID > 0 && snap.BlackPlayer.UID == 0 {
		_, online := s.hub.Get(b.blackUID)
		snap.BlackPlayer = rpc.PlayerView{
			UID:         b.blackUID,
			Nickname:    b.blackNickname,
			Online:      online,
			TotalLeftMs: b.totalTimeoutMs,
			StepLeftMs:  b.stepTimeoutMs,
		}
	}
	if b.totalTimeoutMs > 0 {
		snap.RedPlayer.TotalLeftMs = b.totalTimeoutMs
		snap.RedPlayer.StepLeftMs = b.stepTimeoutMs
		if snap.BlackPlayer.UID > 0 {
			snap.BlackPlayer.TotalLeftMs = b.totalTimeoutMs
			snap.BlackPlayer.StepLeftMs = b.stepTimeoutMs
		}
	}
}

func (s *Server) buildRoomLobbyNotify(roomID string, b *roomBinding, configChanged bool, notice string) RoomLobbyNotify {
	phase := b.phase.lobbyPhaseString()
	return RoomLobbyNotify{
		RoomID:         roomID,
		HostUID:        b.hostUID,
		RedUID:         b.redUID,
		RedNickname:    b.redNickname,
		RedAvatar:      s.userAvatarID(b.redUID),
		RedReady:       b.redReady,
		BlackUID:       b.blackUID,
		BlackNickname:  b.blackNickname,
		BlackAvatar:    s.userAvatarID(b.blackUID),
		BlackReady:     b.blackReady,
		TotalTimeoutMs: b.totalTimeoutMs,
		StepTimeoutMs:  b.stepTimeoutMs,
		Phase:          phase,
		RoundNum:       b.roundNum,
		ConfigChanged:  configChanged,
		Notice:         notice,
	}
}

func (s *Server) sendRoomLobbyNotify(sess Session, roomID string, b *roomBinding, configChanged bool, notice string) {
	if sess == nil || b == nil || !b.requireReady {
		return
	}
	frame, err := MarshalEnvelope(CmdRoomLobbyNotify, 0, ErrOK, "", s.buildRoomLobbyNotify(roomID, b, configChanged, notice))
	if err != nil {
		return
	}
	_ = sess.Send(frame)
}

func (s *Server) broadcastRoomLobbyNotify(roomID string, b *roomBinding, configChanged bool, notice string) {
	if b == nil || !b.requireReady {
		return
	}
	frame, err := MarshalEnvelope(CmdRoomLobbyNotify, 0, ErrOK, "", s.buildRoomLobbyNotify(roomID, b, configChanged, notice))
	if err != nil {
		return
	}
	if b.redUID > 0 {
		s.hub.SendTo(b.redUID, frame)
	}
	if b.blackUID > 0 && b.blackUID != b.redUID {
		s.hub.SendTo(b.blackUID, frame)
	}
}

func (s *Server) handleRoomCreate(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInternal, "battle backend unavailable")
		return nil
	}

	var req RoomCreateReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "invalid create room payload")
			return nil
		}
	}

	totalTimeoutMs := req.TotalTimeoutMs
	stepTimeoutMs := req.StepTimeoutMs
	if req.RequireReady || totalTimeoutMs > 0 || stepTimeoutMs > 0 {
		var tErr error
		totalTimeoutMs, stepTimeoutMs, tErr = normalizeRoomTimeControl(totalTimeoutMs, stepTimeoutMs)
		if tErr != nil {
			s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, tErr.Error())
			return nil
		}
	}

	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.allocateSixDigitRoomID(roomPrefixPVPCustom, sess.UID())
	} else {
		if !s.reserveRoom(roomID, sess.UID()) {
			s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "room already exists")
			return nil
		}
	}

	s.matchPool.Cancel(sess.UID())

	matchID := fmt.Sprintf("M-%s-%d", roomID, time.Now().UnixNano())
	mode := req.Mode
	if mode == 0 {
		mode = rpc.GameModeJieqi
	}

	snap, err := s.battle.CreateRoom(ctx, rpc.CreateRoomParams{
		RoomID:         roomID,
		MatchID:        matchID,
		Mode:           mode,
		RedUID:         sess.UID(),
		RedNickname:    sess.Nickname(),
		BlackUID:       0,
		StepTimeoutMs:  stepTimeoutMs,
		TotalTimeoutMs: totalTimeoutMs,
	})
	if err != nil {
		s.releaseRoomReservation(roomID)
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInternal, err.Error())
		return nil
	}

	redUser := s.users.EnsureUser(sess.UID(), sess.Nickname())
	initialPhase := RoomPhasePlaying
	if req.RequireReady {
		initialPhase = RoomPhaseWaiting
	}
	binding := &roomBinding{
		matchID:        snap.MatchID,
		mode:           mode,
		hostUID:        sess.UID(),
		redUID:         snap.RedPlayer.UID,
		blackUID:       snap.BlackPlayer.UID,
		redNickname:    sess.Nickname(),
		redELO:         redUser.ELO,
		requireReady:   req.RequireReady,
		phase:          initialPhase,
		totalTimeoutMs: totalTimeoutMs,
		stepTimeoutMs:  stepTimeoutMs,
		roundNum:       1,
	}
	s.bindRoom(roomID, binding)
	s.attachSnapshotSkins(ctx, snap)
	frame, err := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", sanitizeSnapshotForViewer(snap, sess.UID()))
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	if req.RequireReady {
		s.sendRoomLobbyNotify(sess, roomID, binding, false, "")
	}
	return nil
}

// ensureWaitingBattleSnapshot fetches the battle snapshot for a WAITING interactive room,
// recreating a clean waiting room in the battle backend if the underlying C++ room is missing.
func (s *Server) ensureWaitingBattleSnapshot(ctx context.Context, roomID string, binding *roomBinding, viewerUID int64) (*rpc.RoomSnapshot, error) {
	if s.battle == nil || binding == nil {
		return nil, errors.New("battle backend unavailable")
	}
	snap, err := s.battle.GetSnapshot(ctx, roomID, viewerUID)
	if err == nil && snap != nil {
		return snap, nil
	}
	newMatchID := fmt.Sprintf("M-%s-%d", roomID, time.Now().UnixNano())
	created, createErr := s.battle.CreateRoom(ctx, rpc.CreateRoomParams{
		RoomID:         roomID,
		MatchID:        newMatchID,
		Mode:           binding.mode,
		RedUID:         binding.redUID,
		RedNickname:    binding.redNickname,
		BlackUID:       0,
		StepTimeoutMs:  binding.stepTimeoutMs,
		TotalTimeoutMs: binding.totalTimeoutMs,
	})
	if createErr != nil || created == nil {
		if createErr != nil {
			return nil, fmt.Errorf("recreate waiting battle room: %w", createErr)
		}
		return nil, errors.New("recreate waiting battle room returned nil snapshot")
	}
	s.roomMu.Lock()
	if cur, ok := s.rooms[roomID]; ok && cur != nil && cur.phase == RoomPhaseWaiting {
		cur.matchID = created.MatchID
	}
	s.roomMu.Unlock()
	return created, nil
}

// isRoomJoinRateLimited reports whether uid has reached the failed room-join
// sliding-window threshold and should be temporarily throttled.
func (s *Server) isRoomJoinRateLimited(uid int64, now time.Time) bool {
	if uid == 0 {
		return false
	}
	cutoff := now.Add(-roomJoinFailWindow)
	s.joinFailMu.Lock()
	defer s.joinFailMu.Unlock()
	prev := s.joinFailTimes[uid]
	if len(prev) == 0 {
		return false
	}
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(s.joinFailTimes, uid)
		return false
	}
	s.joinFailTimes[uid] = kept
	return len(kept) >= roomJoinFailLimit
}

// recordRoomJoinFailure appends a failed room-join timestamp for uid within the
// sliding rate-limit window to prevent 6-digit room ID enumeration.
func (s *Server) recordRoomJoinFailure(uid int64, now time.Time) {
	if uid == 0 {
		return
	}
	cutoff := now.Add(-roomJoinFailWindow)
	s.joinFailMu.Lock()
	defer s.joinFailMu.Unlock()
	prev := s.joinFailTimes[uid]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, now)
	s.joinFailTimes[uid] = kept
}

func (s *Server) handleRoomJoin(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInternal, "battle backend unavailable")
		return nil
	}

	var req RoomJoinReq
	if err := json.Unmarshal(payload, &req); err != nil || strings.TrimSpace(req.RoomID) == "" {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "room_id is required")
		return nil
	}
	roomID := strings.TrimSpace(req.RoomID)

	now := time.Now()
	if s.isRoomJoinRateLimited(sess.UID(), now) {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRateLimited, "尝试过于频繁，请稍后再试")
		return nil
	}

	// Gateway 房间表是权威注册表：已销毁或不存在的房间绝不穿透到 C++ 战斗服，
	// 防止因 gRPC 侧残留旧房间导致复活僵尸局或错建 requireReady=false 绑定。
	existingBinding := s.getRoomBinding(roomID)
	if existingBinding == nil {
		s.recordRoomJoinFailure(sess.UID(), now)
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "房间不存在或已关闭")
		return nil
	}

	// 若玩家在当前进行中对局内已主动退出房间，禁止在对局结束前重连回该局；
	// 待对局结算并腾空席位后，方可重新加入。
	if existingBinding.phase == RoomPhasePlaying && existingBinding.hasPlayerLeft(sess.UID()) {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "已离开当前对局，对局结束后方可重新进入")
		return nil
	}

	// 若该房间启用了赛前/赛后准备流程（好友建房 PVP），入座逻辑在 Gateway 准备态管理，
	// 直到双方均点击「准备」后才向 C++ 战斗服开局计时。
	if existingBinding.requireReady {
		if existingBinding.phase == RoomPhaseWaiting {
			if sess.UID() == existingBinding.redUID || sess.UID() == existingBinding.blackUID {
				snap, snapErr := s.ensureWaitingBattleSnapshot(ctx, roomID, existingBinding, sess.UID())
				if snapErr != nil || snap == nil {
					s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "房间不存在或已关闭")
					return nil
				}
				s.applyLobbyGuestToSnapshot(snap, existingBinding)
				s.attachSnapshotSkins(ctx, snap)
				frame, mErr := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", sanitizeSnapshotForViewer(snap, sess.UID()))
				if mErr != nil {
					return mErr
				}
				_ = sess.Send(frame)
				s.sendRoomChatHistory(sess, roomID)
				s.sendRoomLobbyNotify(sess, roomID, existingBinding, false, "")
				return nil
			}
			if existingBinding.blackUID != 0 {
				s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "房间已满")
				return nil
			}
			guestUser := s.users.EnsureUser(sess.UID(), sess.Nickname())
			var updated *roomBinding
			s.roomMu.Lock()
			cur, ok := s.rooms[roomID]
			if !ok || cur == nil || cur.phase != RoomPhaseWaiting {
				s.roomMu.Unlock()
				s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "房间不存在或已关闭")
				return nil
			}
			if cur.blackUID != 0 && cur.blackUID != sess.UID() {
				s.roomMu.Unlock()
				s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "房间已满")
				return nil
			}
			cur.blackUID = sess.UID()
			cur.blackNickname = sess.Nickname()
			cur.blackELO = guestUser.ELO
			cur.blackReady = false
			s.uidRoom[sess.UID()] = roomID
			cp := *cur
			updated = &cp
			s.roomMu.Unlock()

			s.matchPool.Cancel(sess.UID())
			snap, snapErr := s.ensureWaitingBattleSnapshot(ctx, roomID, updated, sess.UID())
			if snapErr != nil || snap == nil {
				s.roomMu.Lock()
				if cur, ok := s.rooms[roomID]; ok && cur != nil && cur.blackUID == sess.UID() {
					cur.blackUID = 0
					cur.blackNickname = ""
					cur.blackELO = 0
					cur.blackReady = false
				}
				if s.uidRoom[sess.UID()] == roomID {
					delete(s.uidRoom, sess.UID())
				}
				s.roomMu.Unlock()
				s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "房间不存在或已关闭")
				return nil
			}
			s.applyLobbyGuestToSnapshot(snap, updated)
			s.attachSnapshotSkins(ctx, snap)
			s.broadcastRoomSnapshotForRoom(ctx, roomID, sess.UID(), seq, snap)
			s.sendRoomChatHistory(sess, roomID)
			s.broadcastRoomLobbyNotify(roomID, updated, false, "")
			return nil
		}
		if existingBinding.phase == RoomPhasePostGame {
			if sess.UID() != existingBinding.redUID && sess.UID() != existingBinding.blackUID {
				s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "房间已满")
				return nil
			}
			snap, snapErr := s.battle.GetSnapshot(ctx, roomID, sess.UID())
			if (snapErr != nil || snap == nil) && existingBinding.postGameSnap != nil {
				snap = existingBinding.postGameSnap
				snapErr = nil
			}
			if snapErr != nil || snap == nil {
				s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "房间不存在或已关闭")
				return nil
			}
			s.attachSnapshotSkins(ctx, snap)
			frame, mErr := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", sanitizeSnapshotForViewer(snap, sess.UID()))
			if mErr != nil {
				return mErr
			}
			_ = sess.Send(frame)
			s.sendRoomChatHistory(sess, roomID)
			s.sendRoomLobbyNotify(sess, roomID, existingBinding, false, "")
			return nil
		}
	}

	snap, err := s.battle.JoinRoom(ctx, roomID, sess.UID(), sess.Nickname())
	if err != nil {
		// 若该玩家本就在进行中/等待中的房间内，允许以重连方式拉取最新快照；
		// 但绝不复活已结束（RoomStateFinished）的僵尸房间。
		if existing, snapErr := s.battle.GetSnapshot(ctx, roomID, sess.UID()); snapErr == nil && existing != nil &&
			existing.State != rpc.RoomStateFinished &&
			(existing.RedPlayer.UID == sess.UID() || existing.BlackPlayer.UID == sess.UID()) {
			_ = s.battle.UpdatePresence(ctx, roomID, sess.UID(), true)
			s.ensureRoomRuntime(existing)
			s.updateRoomPlayers(roomID, existing.MatchID, existing.RedPlayer.UID, existing.BlackPlayer.UID)
			s.notifyPeerPresence(roomID, sess.UID(), true)
			s.attachSnapshotSkins(ctx, existing)
			frame, mErr := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", sanitizeSnapshotForViewer(existing, sess.UID()))
			if mErr != nil {
				return mErr
			}
			_ = sess.Send(frame)
			s.sendRoomChatHistory(sess, roomID)
			if b := s.getRoomBinding(roomID); b != nil && b.requireReady {
				s.sendRoomLobbyNotify(sess, roomID, b, false, "")
			}
			return nil
		}
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "房间不存在或已关闭")
		return nil
	}

	s.matchPool.Cancel(sess.UID())
	s.updateRoomPlayers(roomID, snap.MatchID, snap.RedPlayer.UID, snap.BlackPlayer.UID)
	if snap.State == rpc.RoomStatePlaying {
		s.startReplayForRoom(roomID, snap)
	}
	s.attachSnapshotSkins(ctx, snap)
	s.broadcastRoomSnapshotForRoom(ctx, roomID, sess.UID(), seq, snap)
	s.sendRoomChatHistory(sess, roomID)
	return nil
}

func (s *Server) handleRoomConfig(_ context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrUnauthorized, "please login first")
		return nil
	}
	var req RoomConfigReq
	if err := json.Unmarshal(payload, &req); err != nil {
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrInvalidParam, "invalid room config payload")
		return nil
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrRoomNotFound, "not in any active room")
		return nil
	}

	totalMs, stepMs, err := normalizeRoomTimeControl(req.TotalTimeoutMs, req.StepTimeoutMs)
	if err != nil {
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrInvalidParam, err.Error())
		return nil
	}

	var updated *roomBinding
	var errCode int32
	var errMsg string
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	switch {
	case !ok || cur == nil || !cur.requireReady:
		errCode, errMsg = ErrRoomNotFound, "room not found"
	case cur.hostUID != sess.UID():
		errCode, errMsg = ErrUnauthorized, "仅房主可修改局时和步时"
	case !cur.isInteractiveLobbyPhase():
		errCode, errMsg = ErrInvalidParam, "对局进行中无法修改时间设置"
	default:
		cur.totalTimeoutMs = totalMs
		cur.stepTimeoutMs = stepMs
		cur.redReady = false
		cur.blackReady = false
		cp := *cur
		updated = &cp
	}
	s.roomMu.Unlock()

	if errCode != 0 {
		s.sendError(sess, CmdRoomLobbyNotify, seq, errCode, errMsg)
		return nil
	}
	s.broadcastRoomLobbyNotify(roomID, updated, true, "房主已调整局时/步时，请重新准备")
	return nil
}

func (s *Server) handleRoomReady(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrInternal, "battle backend unavailable")
		return nil
	}
	var req RoomReadyReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdRoomLobbyNotify, seq, ErrInvalidParam, "invalid room ready payload")
			return nil
		}
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrRoomNotFound, "not in any active room")
		return nil
	}

	var (
		updated     *roomBinding
		shouldStart bool
		wasPostGame bool
		errCode     int32
		errMsg      string
	)
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	switch {
	case !ok || cur == nil || !cur.requireReady:
		errCode, errMsg = ErrRoomNotFound, "room not found"
	case !cur.isInteractiveLobbyPhase():
		errCode, errMsg = ErrInvalidParam, "对局已开始"
	case sess.UID() != cur.redUID && sess.UID() != cur.blackUID:
		errCode, errMsg = ErrUnauthorized, "not a member of the room"
	default:
		if sess.UID() == cur.redUID {
			cur.redReady = req.Ready
		} else {
			cur.blackReady = req.Ready
		}
		if cur.redUID > 0 && cur.blackUID > 0 && cur.redReady && cur.blackReady {
			shouldStart = true
			wasPostGame = cur.phase == RoomPhasePostGame
			if wasPostGame {
				// 再来一局交换先后手，保证双方公平轮流执红。
				cur.redUID, cur.blackUID = cur.blackUID, cur.redUID
				cur.redNickname, cur.blackNickname = cur.blackNickname, cur.redNickname
				cur.redELO, cur.blackELO = cur.blackELO, cur.redELO
			}
			cur.transitionToPlaying()
			if wasPostGame {
				cur.roundNum++
			}
		}
		cp := *cur
		updated = &cp
	}
	s.roomMu.Unlock()

	if errCode != 0 {
		s.sendError(sess, CmdRoomLobbyNotify, seq, errCode, errMsg)
		return nil
	}

	if !shouldStart {
		s.broadcastRoomLobbyNotify(roomID, updated, false, "")
		return nil
	}

	// 双方均已准备：按房间最新局时/步时向 C++ 战斗服开局。
	matchID := fmt.Sprintf("M-%s-%d", roomID, time.Now().UnixNano())
	snap, err := s.battle.CreateRoom(ctx, rpc.CreateRoomParams{
		RoomID:         roomID,
		MatchID:        matchID,
		Mode:           updated.mode,
		RedUID:         updated.redUID,
		RedNickname:    updated.redNickname,
		BlackUID:       updated.blackUID,
		BlackNickname:  updated.blackNickname,
		StepTimeoutMs:  updated.stepTimeoutMs,
		TotalTimeoutMs: updated.totalTimeoutMs,
	})
	if err != nil {
		// 开局失败时回滚回等待态。
		s.roomMu.Lock()
		if cur, ok := s.rooms[roomID]; ok && cur != nil {
			if wasPostGame {
				cur.redUID, cur.blackUID = cur.blackUID, cur.redUID
				cur.redNickname, cur.blackNickname = cur.blackNickname, cur.redNickname
				cur.redELO, cur.blackELO = cur.blackELO, cur.redELO
				if cur.roundNum > 1 {
					cur.roundNum--
				}
				cur.transitionToPostGame()
			} else {
				cur.transitionToWaiting()
			}
		}
		s.roomMu.Unlock()
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrInternal, err.Error())
		return nil
	}

	s.roomMu.Lock()
	if cur, ok := s.rooms[roomID]; ok && cur != nil {
		cur.matchID = snap.MatchID
		cur.postGameSnap = nil
		cur.pendingDrawUID = 0
		cur.pendingUndoUID = 0
		cur.pendingUndoSteps = 0
		cp := *cur
		updated = &cp
	}
	s.roomMu.Unlock()

	if snap.State == rpc.RoomStatePlaying {
		s.startReplayForRoom(roomID, snap)
	}
	s.attachSnapshotSkins(ctx, snap)
	s.broadcastRoomSnapshotForRoom(ctx, roomID, sess.UID(), seq, snap)
	s.broadcastRoomLobbyNotify(roomID, updated, false, "")
	return nil
}

func (s *Server) handleRoomSnapshot(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInternal, "battle backend unavailable")
		return nil
	}

	var req RoomSnapshotReq
	if len(payload) > 0 {
		_ = json.Unmarshal(payload, &req)
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "room_id is required")
		return nil
	}

	snap, err := s.battle.GetSnapshot(ctx, roomID, sess.UID())
	binding := s.getRoomBinding(roomID)
	if (err != nil || snap == nil) && binding != nil && binding.phase == RoomPhasePostGame && binding.postGameSnap != nil {
		snap = binding.postGameSnap
		err = nil
	}
	if err != nil {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, err.Error())
		return nil
	}
	if snap != nil && snap.State == rpc.RoomStateFinished && (binding == nil || binding.phase == RoomPhasePlaying) {
		s.emitGameOver(rpc.GameOverInfo{
			RoomID:   roomID,
			MatchID:  snap.MatchID,
			RedUID:   snap.RedPlayer.UID,
			BlackUID: snap.BlackPlayer.UID,
			Winner:   snap.Winner,
			Reason:   snap.GameOverReason,
		})
	}
	s.ensureRoomRuntime(snap)
	binding = s.getRoomBinding(roomID)
	if binding != nil && binding.requireReady && binding.phase == RoomPhaseWaiting {
		s.applyLobbyGuestToSnapshot(snap, binding)
	}
	s.attachSnapshotSkins(ctx, snap)
	frame, err := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", sanitizeSnapshotForViewer(snap, sess.UID()))
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	s.sendRoomChatHistory(sess, roomID)
	if binding != nil && binding.requireReady {
		s.sendRoomLobbyNotify(sess, roomID, binding, false, "")
	}
	return nil
}
