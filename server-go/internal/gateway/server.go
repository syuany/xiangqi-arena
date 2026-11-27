package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"xiangqi-arena/internal/rpc"

	"github.com/gorilla/websocket"
)

var (
	ErrSessionClosed = errors.New("session closed")
	ErrSendQueueFull = errors.New("session send queue full")
)

const (
	defaultReadTimeout  = 45 * time.Second
	defaultWriteTimeout = 10 * time.Second
	maxMessageBytes     = 64 * 1024
)

// wsSession 封装单个 gorilla/websocket 连接，采用单写协程 (writePump) 确保零并发写冲突。
type wsSession struct {
	conn     *websocket.Conn
	sendCh   chan []byte
	doneCh   chan struct{}
	closeOne sync.Once

	metaMu   sync.RWMutex
	uid      int64
	nickname string
}

func newWSSession(conn *websocket.Conn) *wsSession {
	return &wsSession{
		conn:   conn,
		sendCh: make(chan []byte, 64),
		doneCh: make(chan struct{}),
	}
}

func (s *wsSession) UID() int64 {
	s.metaMu.RLock()
	defer s.metaMu.RUnlock()
	return s.uid
}

func (s *wsSession) Nickname() string {
	s.metaMu.RLock()
	defer s.metaMu.RUnlock()
	return s.nickname
}

func (s *wsSession) SetIdentity(uid int64, nickname string) {
	s.metaMu.Lock()
	s.uid = uid
	s.nickname = nickname
	s.metaMu.Unlock()
}

func (s *wsSession) Send(frame []byte) error {
	select {
	case <-s.doneCh:
		return ErrSessionClosed
	default:
	}
	select {
	case s.sendCh <- frame:
		return nil
	case <-s.doneCh:
		return ErrSessionClosed
	default:
		return ErrSendQueueFull
	}
}

func (s *wsSession) KickOut(reason string) error {
	frame, err := MarshalEnvelope(CmdKickOutNotify, 0, ErrDuplicateLogin, reason, KickOutNotify{Reason: reason})
	if err != nil {
		return err
	}
	_ = s.Send(frame)
	// 给 writePump 短暂时间刷出 KickOut 帧
	time.Sleep(15 * time.Millisecond)
	return nil
}

func (s *wsSession) Close() error {
	var err error
	s.closeOne.Do(func() {
		close(s.doneCh)
		err = s.conn.Close()
	})
	return err
}

func (s *wsSession) writePump() {
	defer func() {
		_ = s.Close()
	}()
	for {
		select {
		case frame := <-s.sendCh:
			_ = s.conn.SetWriteDeadline(time.Now().Add(defaultWriteTimeout))
			if err := s.conn.WriteMessage(websocket.TextMessage, frame); err != nil {
				return
			}
		case <-s.doneCh:
			// 尽量排空已在队列中的最后一帧（如 KickOutNotify）
			for {
				select {
				case frame := <-s.sendCh:
					_ = s.conn.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
					_ = s.conn.WriteMessage(websocket.TextMessage, frame)
				default:
					return
				}
			}
		}
	}
}

// Server 承载 WebSocket 接入、Hub 会话管理、Router 指令分发与 C++ BattleBackend 对接。
type Server struct {
	hub      *Hub
	router   *Router
	battle   rpc.BattleBackend
	upgrader websocket.Upgrader

	readTimeout time.Duration
	nextUID     atomic.Int64
	nextRoomSeq atomic.Int64

	roomMu   sync.RWMutex
	uidRoom  map[int64]string
	roomUIDs map[string][2]int64 // [0]=red, [1]=black

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewServer(hub *Hub, router *Router, battle rpc.BattleBackend) *Server {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		hub:         hub,
		router:      router,
		battle:      battle,
		readTimeout: defaultReadTimeout,
		uidRoom:     make(map[int64]string),
		roomUIDs:    make(map[string][2]int64),
		ctx:         ctx,
		cancel:      cancel,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			CheckOrigin: func(r *http.Request) bool {
				return true // 开发期允许本地 H5 跨域连接；生产由 Nginx 校验 Origin
			},
		},
	}
	s.nextUID.Store(10000)
	s.registerHandlers()

	if battle != nil && battle.Events() != nil {
		s.wg.Add(1)
		go s.consumeBattleEvents()
	}
	return s
}

func (s *Server) Shutdown() {
	s.cancel()
	s.hub.CloseAll()
	s.wg.Wait()
}

func (s *Server) registerHandlers() {
	s.router.Handle(CmdLoginReq, s.handleLogin)
	s.router.Handle(CmdHeartbeatReq, s.handleHeartbeat)
	s.router.Handle(CmdRoomCreateReq, s.handleRoomCreate)
	s.router.Handle(CmdRoomJoinReq, s.handleRoomJoin)
	s.router.Handle(CmdRoomSnapshotReq, s.handleRoomSnapshot)
	s.router.Handle(CmdMoveReq, s.handleMove)
	s.router.Handle(CmdResignReq, s.handleResign)
}

func (s *Server) ServeWS(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[gateway] websocket upgrade failed: %v", err)
		return
	}

	sess := newWSSession(conn)
	go sess.writePump()

	defer func() {
		uid := sess.UID()
		removed := s.hub.Unregister(sess)
		_ = sess.Close()
		// 只有当前活跃会话真正断开时才通知 C++ 启动 60s 掉线计时器；
		// 若是因为顶号被踢导致旧连接退出，removed==false，绝不误标玩家离线。
		if removed && uid != 0 {
			if roomID := s.roomOfUID(uid); roomID != "" && s.battle != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = s.battle.UpdatePresence(ctx, roomID, uid, false)
				cancel()
			}
		}
	}()

	conn.SetReadLimit(maxMessageBytes)
	_ = conn.SetReadDeadline(time.Now().Add(s.readTimeout))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(s.readTimeout))
	})

	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(s.readTimeout))

		var env Envelope
		if err := json.Unmarshal(data, &env); err != nil {
			s.sendError(sess, 0, 0, ErrInvalidParam, "invalid json envelope")
			continue
		}

		reqCtx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
		dispatchErr := s.router.Dispatch(reqCtx, sess, env.Cmd, env.Seq, env.Payload)
		cancel()
		if dispatchErr != nil {
			code := ErrInternal
			if errors.Is(dispatchErr, ErrUnknownCommand) {
				code = ErrInvalidParam
			}
			s.sendError(sess, env.Cmd, env.Seq, code, dispatchErr.Error())
		}
	}
}

func (s *Server) handleLogin(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	var req LoginReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdLoginResp, seq, ErrInvalidParam, "invalid login payload")
			return nil
		}
	}

	uid := req.UID
	if uid <= 0 {
		uid = s.nextUID.Add(1)
	}
	nickname := strings.TrimSpace(req.Nickname)
	if nickname == "" {
		nickname = fmt.Sprintf("棋友%d", uid)
	}

	if ws, ok := sess.(*wsSession); ok {
		ws.SetIdentity(uid, nickname)
	}
	s.hub.Register(sess)

	activeRoom := s.roomOfUID(uid)
	frame, err := MarshalEnvelope(CmdLoginResp, seq, ErrOK, "", LoginResp{
		UID:      uid,
		Nickname: nickname,
		RoomID:   activeRoom,
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)

	// 若玩家在活跃房间中断线重连，取消 60s 掉线倒计时并立刻推送最新脱敏快照
	if activeRoom != "" && s.battle != nil {
		_ = s.battle.UpdatePresence(ctx, activeRoom, uid, true)
		if snap, snapErr := s.battle.GetSnapshot(ctx, activeRoom, uid); snapErr == nil && snap != nil {
			if snapFrame, mErr := MarshalEnvelope(CmdRoomSnapshotNotify, 0, ErrOK, "", snap); mErr == nil {
				_ = sess.Send(snapFrame)
			}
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

	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		for {
			candidate := fmt.Sprintf("R%04d", s.nextRoomSeq.Add(1))
			if s.reserveRoom(candidate, sess.UID()) {
				roomID = candidate
				break
			}
		}
	} else {
		if !s.reserveRoom(roomID, sess.UID()) {
			s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "room already exists")
			return nil
		}
	}

	matchID := fmt.Sprintf("M-%s-%d", roomID, time.Now().UnixNano())
	mode := req.Mode
	if mode == 0 {
		mode = rpc.GameModeJieqi
	}

	snap, err := s.battle.CreateRoom(ctx, rpc.CreateRoomParams{
		RoomID:        roomID,
		MatchID:       matchID,
		Mode:          mode,
		RedUID:        sess.UID(),
		RedNickname:   sess.Nickname(),
		BlackUID:      0,
		StepTimeoutMs: req.StepTimeoutMs,
	})
	if err != nil {
		s.releaseRoomReservation(roomID)
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInternal, err.Error())
		return nil
	}

	s.bindRoomPlayers(roomID, snap.RedPlayer.UID, snap.BlackPlayer.UID)
	frame, err := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", snap)
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	return nil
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

	snap, err := s.battle.JoinRoom(ctx, roomID, sess.UID(), sess.Nickname())
	if err != nil {
		// 若该玩家本就在该房间内，允许以重连方式直接拉取最新快照
		if existing, snapErr := s.battle.GetSnapshot(ctx, roomID, sess.UID()); snapErr == nil && existing != nil &&
			(existing.RedPlayer.UID == sess.UID() || existing.BlackPlayer.UID == sess.UID()) {
			_ = s.battle.UpdatePresence(ctx, roomID, sess.UID(), true)
			s.bindRoomPlayers(roomID, existing.RedPlayer.UID, existing.BlackPlayer.UID)
			frame, mErr := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", existing)
			if mErr != nil {
				return mErr
			}
			_ = sess.Send(frame)
			return nil
		}
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, err.Error())
		return nil
	}

	s.bindRoomPlayers(roomID, snap.RedPlayer.UID, snap.BlackPlayer.UID)
	s.broadcastRoomSnapshot(roomID, seq, snap)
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
	if err != nil {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, err.Error())
		return nil
	}
	frame, err := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", snap)
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	return nil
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
	move := rpc.Move{From: req.From, To: req.To}

	outcome, err := s.battle.SubmitMove(ctx, roomID, sess.UID(), move)
	if err != nil {
		s.sendError(sess, CmdMoveBroadcast, seq, ErrIllegalMove, err.Error())
		return nil
	}

	bc := MoveBroadcast{
		RoomID:        roomID,
		ActorUID:      sess.UID(),
		Move:          move,
		Revealed:      outcome.Revealed,
		RevealedPiece: outcome.RevealedPiece,
		Captured:      outcome.Captured,
		CapturedPiece: outcome.CapturedPiece,
		IsCheck:       outcome.IsCheck,
		Snapshot:      outcome.Snapshot,
	}
	if outcome.Snapshot != nil {
		s.bindRoomPlayers(roomID, outcome.Snapshot.RedPlayer.UID, outcome.Snapshot.BlackPlayer.UID)
	}
	if frame, mErr := MarshalEnvelope(CmdMoveBroadcast, seq, ErrOK, "", bc); mErr == nil {
		s.broadcastToRoom(roomID, frame)
	}

	if outcome.GameOver {
		redUID, blackUID := s.playersOfRoom(roomID)
		matchID := ""
		if outcome.Snapshot != nil {
			matchID = outcome.Snapshot.MatchID
		}
		s.emitGameOver(rpc.GameOverInfo{
			RoomID:   roomID,
			MatchID:  matchID,
			RedUID:   redUID,
			BlackUID: blackUID,
			Winner:   outcome.Winner,
			Reason:   outcome.Reason,
		})
	}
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
		s.sendError(sess, CmdGameOverNotify, seq, ErrIllegalMove, err.Error())
		return nil
	}
	if info.RedUID == 0 && info.BlackUID == 0 {
		info.RedUID, info.BlackUID = s.playersOfRoom(roomID)
	}
	s.emitGameOver(*info)
	return nil
}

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
	frame, err := MarshalEnvelope(CmdGameOverNotify, 0, ErrOK, "", info)
	if err != nil {
		return
	}
	sent := make(map[int64]struct{}, 2)
	if info.RedUID != 0 {
		s.hub.SendTo(info.RedUID, frame)
		sent[info.RedUID] = struct{}{}
	}
	if info.BlackUID != 0 {
		if _, dup := sent[info.BlackUID]; !dup {
			s.hub.SendTo(info.BlackUID, frame)
			sent[info.BlackUID] = struct{}{}
		}
	}
	redUID, blackUID := s.playersOfRoom(info.RoomID)
	if redUID != 0 {
		if _, dup := sent[redUID]; !dup {
			s.hub.SendTo(redUID, frame)
		}
	}
	if blackUID != 0 {
		if _, dup := sent[blackUID]; !dup {
			s.hub.SendTo(blackUID, frame)
		}
	}
	s.unbindRoom(info.RoomID)
}

func (s *Server) broadcastRoomSnapshot(roomID string, seq uint64, snap *rpc.RoomSnapshot) {
	frame, err := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", snap)
	if err != nil {
		return
	}
	s.broadcastToRoom(roomID, frame)
}

func (s *Server) broadcastToRoom(roomID string, frame []byte) {
	redUID, blackUID := s.playersOfRoom(roomID)
	if redUID != 0 {
		s.hub.SendTo(redUID, frame)
	}
	if blackUID != 0 && blackUID != redUID {
		s.hub.SendTo(blackUID, frame)
	}
}

func (s *Server) sendError(sess Session, cmd uint32, seq uint64, code int32, msg string) {
	frame, err := MarshalEnvelope(cmd, seq, code, msg, nil)
	if err == nil {
		_ = sess.Send(frame)
	}
}

func (s *Server) reserveRoom(roomID string, redUID int64) bool {
	s.roomMu.Lock()
	defer s.roomMu.Unlock()
	if _, exists := s.roomUIDs[roomID]; exists {
		return false
	}
	s.roomUIDs[roomID] = [2]int64{redUID, 0}
	return true
}

func (s *Server) releaseRoomReservation(roomID string) {
	s.roomMu.Lock()
	defer s.roomMu.Unlock()
	delete(s.roomUIDs, roomID)
}

func (s *Server) bindRoomPlayers(roomID string, redUID, blackUID int64) {
	s.roomMu.Lock()
	defer s.roomMu.Unlock()
	s.roomUIDs[roomID] = [2]int64{redUID, blackUID}
	if redUID != 0 {
		s.uidRoom[redUID] = roomID
	}
	if blackUID != 0 {
		s.uidRoom[blackUID] = roomID
	}
}

func (s *Server) unbindRoom(roomID string) {
	s.roomMu.Lock()
	defer s.roomMu.Unlock()
	if pair, ok := s.roomUIDs[roomID]; ok {
		if pair[0] != 0 && s.uidRoom[pair[0]] == roomID {
			delete(s.uidRoom, pair[0])
		}
		if pair[1] != 0 && s.uidRoom[pair[1]] == roomID {
			delete(s.uidRoom, pair[1])
		}
		delete(s.roomUIDs, roomID)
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
	pair := s.roomUIDs[roomID]
	return pair[0], pair[1]
}
