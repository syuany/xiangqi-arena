package gateway

import (
	"context"
	"encoding/json"
	"strings"

	"xiangqi-arena/internal/lobby"
)

func (s *Server) handleChatSend(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdChatBroadcast, seq, ErrUnauthorized, "please login first")
		return nil
	}

	var req ChatSendReq
	if err := json.Unmarshal(payload, &req); err != nil {
		s.sendError(sess, CmdChatBroadcast, seq, ErrInvalidParam, "invalid chat payload")
		return nil
	}

	roomID := strings.TrimSpace(req.RoomID)
	if req.Channel == lobby.ChatChannelRoom {
		if roomID == "" {
			roomID = s.roomOfUID(sess.UID())
		}
		if roomID == "" {
			s.sendError(sess, CmdChatBroadcast, seq, ErrRoomNotFound, "not in any active room")
			return nil
		}
		redUID, blackUID := s.playersOfRoom(roomID)
		if sess.UID() != redUID && sess.UID() != blackUID {
			s.sendError(sess, CmdChatBroadcast, seq, ErrUnauthorized, "sender is not a member of the room")
			return nil
		}
	}

	_, err := s.chat.Publish(ctx, lobby.ChatMessage{
		Channel:        req.Channel,
		RoomID:         roomID,
		SenderUID:      sess.UID(),
		SenderNickname: sess.Nickname(),
		Content:        req.Content,
	})
	if err != nil {
		s.sendError(sess, CmdChatBroadcast, seq, ErrInvalidParam, err.Error())
		return nil
	}
	return nil
}

func (s *Server) onWorldChat(msg lobby.ChatMessage) {
	frame, err := MarshalEnvelope(CmdChatBroadcast, 0, ErrOK, "", msg)
	if err != nil {
		return
	}
	s.hub.Broadcast(frame)
}

func (s *Server) onRoomChat(msg lobby.ChatMessage) {
	s.recordRoomChat(msg)
	frame, err := MarshalEnvelope(CmdChatBroadcast, 0, ErrOK, "", msg)
	if err != nil {
		return
	}
	s.broadcastToRoom(msg.RoomID, frame)
}

func (s *Server) recordRoomChat(msg lobby.ChatMessage) {
	if msg.RoomID == "" {
		return
	}
	s.roomMu.Lock()
	defer s.roomMu.Unlock()
	if _, active := s.rooms[msg.RoomID]; !active {
		return
	}
	hist := append(s.roomChatHistory[msg.RoomID], msg)
	if len(hist) > maxRoomChatHistory {
		hist = append([]lobby.ChatMessage(nil), hist[len(hist)-maxRoomChatHistory:]...)
	}
	s.roomChatHistory[msg.RoomID] = hist
}

func (s *Server) sendRoomChatHistory(sess Session, roomID string) {
	if sess == nil || roomID == "" {
		return
	}
	s.roomMu.RLock()
	src := s.roomChatHistory[roomID]
	if len(src) == 0 {
		s.roomMu.RUnlock()
		return
	}
	hist := make([]lobby.ChatMessage, len(src))
	copy(hist, src)
	s.roomMu.RUnlock()

	frame, err := MarshalEnvelope(CmdChatHistoryNotify, 0, ErrOK, "", ChatHistoryNotify{
		RoomID:   roomID,
		Messages: hist,
	})
	if err != nil {
		return
	}
	_ = sess.Send(frame)
}

func (s *Server) handleLeaderboard(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	var req LeaderboardReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdLeaderboardResp, seq, ErrInvalidParam, "invalid leaderboard payload")
			return nil
		}
	}
	topN := req.TopN
	if topN <= 0 {
		topN = defaultTopN
	}
	if topN > maxTopN {
		topN = maxTopN
	}

	entries, err := s.leaderboard.TopN(ctx, topN)
	if err != nil {
		s.sendError(sess, CmdLeaderboardResp, seq, ErrInternal, err.Error())
		return nil
	}
	if entries == nil {
		entries = []lobby.LeaderboardEntry{}
	}

	var selfRank int32
	if sess.UID() > 0 {
		if rank, found, rankErr := s.leaderboard.RankOf(ctx, sess.UID()); rankErr == nil && found {
			selfRank = rank
		}
	}

	frame, err := MarshalEnvelope(CmdLeaderboardResp, seq, ErrOK, "", LeaderboardResp{
		Entries:  entries,
		SelfRank: selfRank,
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	return nil
}
