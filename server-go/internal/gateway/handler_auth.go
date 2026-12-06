package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.uber.org/zap"

	"xiangqi-arena/internal/lobby"
	"xiangqi-arena/internal/match"
	"xiangqi-arena/internal/rpc"
	"xiangqi-arena/internal/shop"
)

// GiftCodeAuditRecord 记录单次礼品码兑换的完整审计信息。
type GiftCodeAuditRecord struct {
	Timestamp string `json:"timestamp"`
	UID       int64  `json:"uid"`
	Username  string `json:"username,omitempty"`
	Nickname  string `json:"nickname"`
	ClientIP  string `json:"client_ip,omitempty"`
	UserAgent string `json:"user_agent,omitempty"`
	GiftCode  string `json:"gift_code"`
	Delta     int64  `json:"delta"`
	NewPoints int64  `json:"new_points"`
	UseCount  int    `json:"use_count"`
}

func (s *Server) handleLogin(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	var req LoginReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdLoginResp, seq, ErrInvalidParam, "invalid login payload")
			return nil
		}
	}

	var (
		user  lobby.User
		token string
		err   error
	)

	trimmedToken := strings.TrimSpace(req.Token)
	if req.UpgradeGuest {
		if sess.UID() == 0 {
			s.sendError(sess, CmdLoginResp, seq, ErrUnauthorized, "please login first")
			return nil
		}
		if s.isUserInPlayingMatch(ctx, sess.UID()) {
			s.sendError(sess, CmdLoginResp, seq, ErrInvalidParam, "对局进行中暂不支持升级正式账号")
			return nil
		}
		user, err = s.users.UpgradeGuest(sess.UID(), req.Nickname)
		if err != nil {
			s.sendError(sess, CmdLoginResp, seq, ErrInvalidParam, err.Error())
			return nil
		}
		token, err = s.tokens.Sign(user.UID, user.Nickname)
		if err != nil {
			s.sendError(sess, CmdLoginResp, seq, ErrInternal, "failed to sign jwt token")
			return nil
		}
	} else if trimmedToken != "" {
		claims, verifyErr := s.tokens.Verify(trimmedToken)
		if verifyErr != nil {
			s.sendError(sess, CmdLoginResp, seq, ErrUnauthorized, verifyErr.Error())
			return nil
		}
		user = s.users.EnsureUser(claims.UID, claims.Nickname)
		token = trimmedToken
	} else if req.UID > 0 {
		if s.users.HasPasswordByUID(req.UID) {
			s.sendError(sess, CmdLoginResp, seq, ErrUnauthorized, "该账号已设置密码，请使用账号密码登录")
			return nil
		}
		nickname := strings.TrimSpace(req.Nickname)
		user = s.users.EnsureUser(req.UID, nickname)
		token, err = s.tokens.Sign(user.UID, user.Nickname)
		if err != nil {
			s.sendError(sess, CmdLoginResp, seq, ErrInternal, "failed to sign jwt token")
			return nil
		}
	} else {
		nickname := strings.TrimSpace(req.Nickname)
		if nickname == "" {
			s.sendError(sess, CmdLoginResp, seq, ErrInvalidParam, "nickname or token is required")
			return nil
		}
		if s.users.HasPasswordByNickname(nickname) {
			s.sendError(sess, CmdLoginResp, seq, ErrUnauthorized, "该账号已设置密码，请使用账号密码登录")
			return nil
		}
		if req.IsGuest {
			user, err = s.users.LoginAsGuest(nickname)
		} else {
			user, err = s.users.LoginOrRegister(nickname)
		}
		if err != nil {
			s.sendError(sess, CmdLoginResp, seq, ErrInvalidParam, err.Error())
			return nil
		}
		token, err = s.tokens.Sign(user.UID, user.Nickname)
		if err != nil {
			s.sendError(sess, CmdLoginResp, seq, ErrInternal, "failed to sign jwt token")
			return nil
		}
	}

	// 同连接切换账号时，先清理旧 UID 的 Hub 注册、匹配排队与房间在线态，防止会话泄漏或幽灵匹配。
	prevUID := sess.UID()
	if prevUID != 0 && prevUID != user.UID {
		if s.hub.Unregister(sess) {
			s.matchPool.Cancel(prevUID)
			if prevRoom := s.roomOfUID(prevUID); prevRoom != "" {
				s.handleDisconnectFromRoom(ctx, prevRoom, prevUID)
			}
		}
	}

	if ws, ok := sess.(*wsSession); ok {
		ws.SetIdentity(user.UID, user.Nickname)
	}
	s.hub.Register(sess)
	s.syncOnlineMetric()
	s.syncUserToLeaderboard(ctx, user)

	if (s.isDevAccount(user.Nickname) || s.isDevAccount(user.Username)) && s.shop != nil {
		_, _ = s.shop.EnsureMinPoints(ctx, user.UID, shop.DevAccountMinPoints)
	}

	activeRoom := s.roomOfUID(user.UID)
	points := s.userPoints(ctx, user.UID)
	loadout := s.userSkinLoadout(ctx, user.UID)
	frame, err := MarshalEnvelope(CmdLoginResp, seq, ErrOK, "", LoginResp{
		UID:              user.UID,
		Username:         user.Username,
		Nickname:         user.Nickname,
		IsGuest:          user.IsGuest,
		AvatarID:         user.AvatarID,
		RemainingRenames: s.users.RemainingRenames(user.UID),
		Token:            token,
		ELO:              user.ELO,
		RankTitle:        match.RankTitle(user.ELO),
		Wins:             user.Wins,
		Losses:           user.Losses,
		Draws:            user.Draws,
		PvEStats:         user.PvEStats,
		PvPStats:         user.PvPStats,
		Points:           points,
		Skins:            loadout,
		RoomID:           activeRoom,
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)

	// 若玩家在活跃房间中断线重连，取消 60s 掉线倒计时并立刻推送最新脱敏快照。
	if activeRoom != "" && s.battle != nil {
		_ = s.battle.UpdatePresence(ctx, activeRoom, user.UID, true)
		s.notifyPeerPresence(activeRoom, user.UID, true)
		snap, snapErr := s.battle.GetSnapshot(ctx, activeRoom, user.UID)
		binding := s.getRoomBinding(activeRoom)
		if (snapErr != nil || snap == nil) && binding != nil && binding.phase == RoomPhasePostGame && binding.postGameSnap != nil {
			snap = binding.postGameSnap
			snapErr = nil
		}
		if snapErr == nil && snap != nil {
			s.ensureRoomRuntime(snap)
			binding = s.getRoomBinding(activeRoom)
			if binding != nil && binding.requireReady && binding.phase == RoomPhaseWaiting {
				s.applyLobbyGuestToSnapshot(snap, binding)
			}
			s.attachSnapshotSkins(ctx, snap)
			sanitized := sanitizeSnapshotForViewer(snap, user.UID)
			if snapFrame, mErr := MarshalEnvelope(CmdRoomSnapshotNotify, 0, ErrOK, "", sanitized); mErr == nil {
				_ = sess.Send(snapFrame)
			}
			s.sendRoomChatHistory(sess, activeRoom)
			if binding != nil && binding.requireReady {
				s.sendRoomLobbyNotify(sess, activeRoom, binding, false, "")
			}
		} else if binding == nil {
			s.roomMu.Lock()
			if s.uidRoom[user.UID] == activeRoom {
				delete(s.uidRoom, user.UID)
			}
			s.roomMu.Unlock()
		}
	}
	return nil
}

func (s *Server) handleHeartbeat(_ context.Context, sess Session, seq uint64, _ []byte) error {
	frame, err := MarshalEnvelope(CmdHeartbeatResp, seq, ErrOK, "", HeartbeatResp{
		ServerTimeMs: time.Now().UnixMilli(),
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	return nil
}

// requireRegisteredUser 校验当前会话已登录且为正式账号（非游客）；
// 未登录或游客调用受限接口时自动下发 ErrUnauthorized 错误帧并返回 false。
func (s *Server) requireRegisteredUser(sess Session, respCmd uint32, seq uint64) (lobby.User, bool) {
	if sess.UID() == 0 {
		s.sendError(sess, respCmd, seq, ErrUnauthorized, "please login first")
		return lobby.User{}, false
	}
	user, ok := s.users.GetByUID(sess.UID())
	if !ok {
		s.sendError(sess, respCmd, seq, ErrUnauthorized, "please login first")
		return lobby.User{}, false
	}
	if user.IsGuest {
		msg := "游客账号暂不支持此功能，请先注册正式账号"
		if respCmd == CmdUpdateProfileResp {
			msg = "游客账号不支持修改昵称和头像，请先注册正式账号"
		}
		s.sendError(sess, respCmd, seq, ErrUnauthorized, msg)
		return lobby.User{}, false
	}
	return user, true
}

// isUserInPlayingMatch 判断指定玩家当前是否处于进行中的对局房间。
func (s *Server) isUserInPlayingMatch(ctx context.Context, uid int64) bool {
	roomID := s.roomOfUID(uid)
	if roomID == "" {
		return false
	}
	if s.battle != nil {
		if snap, err := s.battle.GetSnapshot(ctx, roomID, uid); err == nil && snap != nil {
			return snap.State == rpc.RoomStatePlaying
		}
	}
	return false
}

func (s *Server) handleUpdateProfile(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if _, ok := s.requireRegisteredUser(sess, CmdUpdateProfileResp, seq); !ok {
		return nil
	}
	var req UpdateProfileReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdUpdateProfileResp, seq, ErrInvalidParam, "invalid update profile payload")
			return nil
		}
	}

	// 隐藏礼品码后门：精确匹配时发放 +1,000,000 积分，不修改昵称、不消耗每周改名额度或改名卡，且可重复使用。
	trimmedNick := strings.TrimSpace(req.Nickname)
	if s.giftCode != "" && trimmedNick == s.giftCode {
		return s.handleRedeemGiftCode(ctx, sess, seq)
	}

	// 对局进行中禁止修改昵称（仅更换头像不受限制）。
	if trimmedNick != "" && trimmedNick != sess.Nickname() {
		if s.isUserInPlayingMatch(ctx, sess.UID()) {
			s.sendError(sess, CmdUpdateProfileResp, seq, ErrInvalidParam, "对局进行中暂不支持修改昵称")
			return nil
		}
	}

	user, remaining, err := s.users.UpdateProfile(sess.UID(), req.Nickname, req.AvatarID)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, lobby.ErrInvalidNickname) {
			msg = "昵称长度需在 2~16 个字符之间"
		}
		s.sendError(sess, CmdUpdateProfileResp, seq, ErrInvalidParam, msg)
		return nil
	}
	if ws, ok := sess.(*wsSession); ok {
		ws.SetIdentity(user.UID, user.Nickname)
	}
	s.syncUserToLeaderboard(ctx, user)

	frame, err := MarshalEnvelope(CmdUpdateProfileResp, seq, ErrOK, "", UpdateProfileResp{
		UID:              user.UID,
		Nickname:         user.Nickname,
		AvatarID:         user.AvatarID,
		RemainingRenames: remaining,
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)

	// 若玩家当前在房间中，实时将更新后的头像/昵称同步给同房间对手。
	if roomID := s.roomOfUID(user.UID); roomID != "" {
		var updatedBinding *roomBinding
		s.roomMu.Lock()
		if cur, ok := s.rooms[roomID]; ok && cur != nil {
			if cur.redUID == user.UID {
				cur.redNickname = user.Nickname
			} else if cur.blackUID == user.UID {
				cur.blackNickname = user.Nickname
			}
			cp := *cur
			updatedBinding = &cp
		}
		s.roomMu.Unlock()
		if updatedBinding != nil {
			if updatedBinding.requireReady {
				s.broadcastRoomLobbyNotify(roomID, updatedBinding, false, "")
			}
			var peerUID int64
			if updatedBinding.redUID == user.UID {
				peerUID = updatedBinding.blackUID
			} else if updatedBinding.blackUID == user.UID {
				peerUID = updatedBinding.redUID
			}
			if peerUID > 0 && peerUID != user.UID && s.battle != nil {
				if peerSnap := s.snapshotForViewer(ctx, roomID, peerUID, nil); peerSnap != nil {
					if snapFrame, mErr := MarshalEnvelope(CmdRoomSnapshotNotify, 0, ErrOK, "", peerSnap); mErr == nil {
						s.hub.SendTo(peerUID, snapFrame)
					}
				}
			}
		}
	}
	return nil
}

func (s *Server) loadGiftUseCounts() {
	if s.giftAuditFile == "" {
		return
	}
	f, err := os.Open(s.giftAuditFile)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()

	s.giftAuditMu.Lock()
	defer s.giftAuditMu.Unlock()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec GiftCodeAuditRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil || rec.UID <= 0 {
			continue
		}
		if rec.UseCount > s.giftUseCounts[rec.UID] {
			s.giftUseCounts[rec.UID] = rec.UseCount
		} else {
			s.giftUseCounts[rec.UID]++
		}
	}
}

func (s *Server) handleRedeemGiftCode(ctx context.Context, sess Session, seq uint64) error {
	user, ok := s.users.GetByUID(sess.UID())
	if !ok {
		s.sendError(sess, CmdUpdateProfileResp, seq, ErrUnauthorized, "账号不存在")
		return nil
	}
	if s.shop == nil {
		s.sendError(sess, CmdUpdateProfileResp, seq, ErrInternal, "积分服务暂不可用")
		return nil
	}
	newPoints, err := s.shop.AddPoints(ctx, user.UID, GiftCodeRewardPoints)
	if err != nil {
		s.sendError(sess, CmdUpdateProfileResp, seq, ErrInternal, "积分发放失败，请稍后重试")
		return nil
	}
	remaining := s.users.RemainingRenames(user.UID)

	var clientIP, userAgent string
	if metaSess, ok := sess.(interface {
		ClientIP() string
		UserAgent() string
	}); ok {
		clientIP = metaSess.ClientIP()
		userAgent = metaSess.UserAgent()
	}

	s.giftAuditMu.Lock()
	s.giftUseCounts[user.UID]++
	useCount := s.giftUseCounts[user.UID]
	record := GiftCodeAuditRecord{
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		UID:       user.UID,
		Username:  user.Username,
		Nickname:  user.Nickname,
		ClientIP:  clientIP,
		UserAgent: userAgent,
		GiftCode:  s.giftCode,
		Delta:     GiftCodeRewardPoints,
		NewPoints: newPoints,
		UseCount:  useCount,
	}
	if s.giftAuditFile != "" {
		if dir := filepath.Dir(s.giftAuditFile); dir != "" && dir != "." {
			_ = os.MkdirAll(dir, 0o755)
		}
		if encoded, mErr := json.Marshal(record); mErr == nil {
			f, openErr := os.OpenFile(s.giftAuditFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if openErr != nil {
				s.logger.Warn("failed to open gift code audit file",
					zap.String("file", s.giftAuditFile),
					zap.Error(openErr),
				)
			} else {
				_, writeErr := f.Write(append(encoded, '\n'))
				closeErr := f.Close()
				if writeErr != nil || closeErr != nil {
					s.logger.Warn("failed to write gift code audit record",
						zap.String("file", s.giftAuditFile),
						zap.Error(writeErr),
						zap.NamedError("close_error", closeErr),
					)
				}
			}
		}
	}
	s.giftAuditMu.Unlock()

	s.logger.Info("gift code redeemed",
		zap.String("timestamp", record.Timestamp),
		zap.Int64("uid", record.UID),
		zap.String("username", record.Username),
		zap.String("nickname", record.Nickname),
		zap.String("client_ip", record.ClientIP),
		zap.String("user_agent", record.UserAgent),
		zap.String("gift_code", record.GiftCode),
		zap.Int64("delta", record.Delta),
		zap.Int64("new_points", record.NewPoints),
		zap.Int("use_count", record.UseCount),
	)

	frame, err := MarshalEnvelope(CmdUpdateProfileResp, seq, ErrOK, "", UpdateProfileResp{
		UID:              user.UID,
		Nickname:         user.Nickname,
		AvatarID:         user.AvatarID,
		RemainingRenames: remaining,
		GiftRedeemed:     true,
		GiftDelta:        GiftCodeRewardPoints,
		Points:           newPoints,
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	return nil
}
