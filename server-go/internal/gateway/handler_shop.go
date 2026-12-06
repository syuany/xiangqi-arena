package gateway

import (
	"context"
	"encoding/json"
	"errors"

	"go.uber.org/zap"

	"xiangqi-arena/internal/rpc"
	"xiangqi-arena/internal/shop"
)

func (s *Server) handleShopList(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdShopListResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	var req ShopListReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdShopListResp, seq, ErrInvalidParam, "invalid shop list payload")
			return nil
		}
	}

	points, items, err := s.shop.ListSkins(ctx, sess.UID(), req.Category)
	if err != nil {
		s.sendError(sess, CmdShopListResp, seq, mapShopError(err), err.Error())
		return nil
	}
	if items == nil {
		items = []shop.SkinItem{}
	}
	frame, err := MarshalEnvelope(CmdShopListResp, seq, ErrOK, "", ShopListResp{
		CurrentPoints: points,
		Items:         items,
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	return nil
}

func (s *Server) handleShopBuy(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdShopBuyResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	var req ShopBuyReq
	if err := json.Unmarshal(payload, &req); err != nil {
		s.sendError(sess, CmdShopBuyResp, seq, ErrInvalidParam, "invalid shop buy payload")
		return nil
	}
	order, err := s.shop.BuySkin(ctx, shop.BuyRequest{
		UID:           sess.UID(),
		SkinID:        req.SkinID,
		ClientOrderNo: req.ClientOrderNo,
	})
	if err != nil {
		if s.metrics != nil {
			s.metrics.ShopPurchasesTotal.WithLabelValues("error").Inc()
		}
		s.sendError(sess, CmdShopBuyResp, seq, mapShopError(err), err.Error())
		return nil
	}
	if s.metrics != nil {
		status := "ok"
		if order.IdempotentHit {
			status = "idempotent"
		}
		s.metrics.ShopPurchasesTotal.WithLabelValues(status).Inc()
	}

	frame, err := MarshalEnvelope(CmdShopBuyResp, seq, ErrOK, "", ShopBuyResp{
		OrderNo:         order.OrderNo,
		RemainingPoints: order.RemainingPoints,
		SkinID:          order.SkinID,
		IdempotentHit:   order.IdempotentHit,
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	return nil
}

func (s *Server) handleSkinEquip(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdSkinEquipResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	var req SkinEquipReq
	if err := json.Unmarshal(payload, &req); err != nil {
		s.sendError(sess, CmdSkinEquipResp, seq, ErrInvalidParam, "invalid skin equip payload")
		return nil
	}

	cat, loadout, err := s.shop.EquipSkin(ctx, sess.UID(), req.SkinID)
	if err != nil {
		s.sendError(sess, CmdSkinEquipResp, seq, mapShopError(err), err.Error())
		return nil
	}

	rpcSkins := toRPCSkinLoadout(loadout)
	frame, err := MarshalEnvelope(CmdSkinEquipResp, seq, ErrOK, "", SkinEquipResp{
		SkinID:   req.SkinID,
		Category: cat,
		Skins:    rpcSkins,
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)

	// 换肤后若玩家正在活跃对局房间内，立即按各自视角刷新并向双方推送带最新皮肤的快照。
	if roomID := s.roomOfUID(sess.UID()); roomID != "" && s.battle != nil {
		if snap, snapErr := s.battle.GetSnapshot(ctx, roomID, sess.UID()); snapErr == nil && snap != nil {
			s.attachSnapshotSkins(ctx, snap)
			s.broadcastRoomSnapshotForRoom(ctx, roomID, sess.UID(), 0, snap)
		}
	}
	return nil
}

func (s *Server) handleUseItem(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if s.shop == nil || s.users == nil {
		s.sendError(sess, CmdUseItemResp, seq, ErrInternal, "item service unavailable")
		return nil
	}
	if _, ok := s.requireRegisteredUser(sess, CmdUseItemResp, seq); !ok {
		return nil
	}
	var req UseItemReq
	if err := json.Unmarshal(payload, &req); err != nil {
		s.sendError(sess, CmdUseItemResp, seq, ErrInvalidParam, "invalid use item payload")
		return nil
	}
	if req.ItemID <= 0 {
		s.sendError(sess, CmdUseItemResp, seq, ErrInvalidParam, "invalid item_id")
		return nil
	}

	switch req.ItemID {
	case shop.RenameCardSkinID:
		uid := sess.UID()
		s.useItemMu.Lock()
		if s.users.RemainingRenames(uid) > 0 {
			s.useItemMu.Unlock()
			s.sendError(sess, CmdUseItemResp, seq, ErrInvalidParam, "当前仍有可用改名次数，无需使用改名卡")
			return nil
		}
		remainingCount, err := s.shop.ConsumeItem(ctx, uid, shop.RenameCardSkinID)
		if err != nil {
			s.useItemMu.Unlock()
			s.sendError(sess, CmdUseItemResp, seq, mapShopError(err), err.Error())
			return nil
		}
		remainingRenames, err := s.users.GrantRenameCredit(uid, 1)
		if err != nil {
			if _, restoreErr := s.shop.RestoreItem(ctx, uid, shop.RenameCardSkinID); restoreErr != nil {
				s.logger.Error("failed to restore rename card after grant credit failure",
					zap.Int64("uid", uid),
					zap.Int64("item_id", shop.RenameCardSkinID),
					zap.Error(restoreErr),
				)
			}
			s.useItemMu.Unlock()
			s.sendError(sess, CmdUseItemResp, seq, ErrInternal, err.Error())
			return nil
		}
		s.useItemMu.Unlock()
		frame, err := MarshalEnvelope(CmdUseItemResp, seq, ErrOK, "", UseItemResp{
			ItemID:           req.ItemID,
			RemainingCount:   remainingCount,
			RemainingRenames: remainingRenames,
		})
		if err != nil {
			return err
		}
		_ = sess.Send(frame)
		return nil
	default:
		s.sendError(sess, CmdUseItemResp, seq, ErrInvalidParam, "不支持使用该道具")
		return nil
	}
}

func (s *Server) userPoints(ctx context.Context, uid int64) int64 {
	if s.shop == nil || uid <= 0 {
		return 0
	}
	pts, err := s.shop.GetPoints(ctx, uid)
	if err != nil {
		return 0
	}
	return pts
}

func (s *Server) userSkinLoadout(ctx context.Context, uid int64) rpc.SkinLoadout {
	if s.shop == nil || uid <= 0 {
		return toRPCSkinLoadout(shop.DefaultLoadout())
	}
	loadout, err := s.shop.GetLoadout(ctx, uid)
	if err != nil {
		return toRPCSkinLoadout(shop.DefaultLoadout())
	}
	return toRPCSkinLoadout(loadout)
}

func (s *Server) userAvatarID(uid int64) string {
	if s.users == nil || uid <= 0 {
		return ""
	}
	if u, ok := s.users.GetByUID(uid); ok {
		return u.AvatarID
	}
	return ""
}

func (s *Server) notifyPeerPresence(roomID string, uid int64, online bool) {
	if roomID == "" || uid <= 0 {
		return
	}
	redUID, blackUID := s.playersOfRoom(roomID)
	var peerUID int64
	if uid == redUID {
		peerUID = blackUID
	} else if uid == blackUID {
		peerUID = redUID
	}
	if peerUID <= 0 || peerUID == uid {
		return
	}
	frame, err := MarshalEnvelope(CmdPeerPresenceNotify, 0, ErrOK, "", PeerPresenceNotify{
		RoomID: roomID,
		UID:    uid,
		Online: online,
	})
	if err == nil {
		s.hub.SendTo(peerUID, frame)
	}
}

func (s *Server) attachSnapshotSkins(ctx context.Context, snap *rpc.RoomSnapshot) {
	if snap == nil {
		return
	}
	if snap.RedPlayer.UID != 0 {
		redSkins := s.userSkinLoadout(ctx, snap.RedPlayer.UID)
		snap.RedPlayer.Skins = &redSkins
		snap.RedPlayer.AvatarID = s.userAvatarID(snap.RedPlayer.UID)
	}
	if snap.BlackPlayer.UID != 0 {
		blackSkins := s.userSkinLoadout(ctx, snap.BlackPlayer.UID)
		snap.BlackPlayer.Skins = &blackSkins
		snap.BlackPlayer.AvatarID = s.userAvatarID(snap.BlackPlayer.UID)
	}
}

func toRPCSkinLoadout(l shop.Loadout) rpc.SkinLoadout {
	return rpc.SkinLoadout{
		BoardSkinID:   l.BoardSkinID,
		PieceSkinID:   l.PieceSkinID,
		AvatarFrameID: l.AvatarFrameID,
	}
}

func mapShopError(err error) int32 {
	switch {
	case errors.Is(err, shop.ErrInsufficientPoints):
		return ErrInsufficientPoints
	case errors.Is(err, shop.ErrSkinNotFound):
		return ErrSkinNotFound
	case errors.Is(err, shop.ErrSkinAlreadyOwned):
		return ErrSkinAlreadyOwned
	case errors.Is(err, shop.ErrDuplicateOrder):
		return ErrDuplicateOrder
	case errors.Is(err, shop.ErrSkinNotOwned), errors.Is(err, shop.ErrInvalidParam):
		return ErrInvalidParam
	default:
		return ErrInternal
	}
}
