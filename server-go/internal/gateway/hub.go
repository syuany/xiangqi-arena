package gateway

import (
	"sync"
)

// Session 抽象单个 WebSocket 玩家连接。
type Session interface {
	UID() int64
	Send(frame []byte) error
	KickOut(reason string) error
	Close() error
}

// Hub 维护 uid -> Session 映射，负责：
// 1. 顶号踢人：同一 uid 二次登录时优雅踢掉旧连接；
// 2. 在线广播与定向推送；
// 3. 掉线事件上报给 C++ Battle 服启动 60s 断线倒计时。
type Hub struct {
	mu       sync.RWMutex
	sessions map[int64]Session
}

func NewHub() *Hub {
	return &Hub{
		sessions: make(map[int64]Session),
	}
}

// Register 注册新连接；如存在旧连接则触发顶号踢人。
func (h *Hub) Register(sess Session) {
	h.mu.Lock()
	old, exists := h.sessions[sess.UID()]
	h.sessions[sess.UID()] = sess
	h.mu.Unlock()

	if exists && old != nil {
		// TODO: 下发 clientpb.KickOutNotify 后优雅关闭旧连接
		_ = old.KickOut("duplicate_login")
		_ = old.Close()
	}
}

// Unregister 仅当当前注册的连接就是 sess 时才移除，避免旧连接关闭误删新连接。
func (h *Hub) Unregister(sess Session) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if cur, ok := h.sessions[sess.UID()]; ok && cur == sess {
		delete(h.sessions, sess.UID())
	}
}

func (h *Hub) SendTo(uid int64, frame []byte) bool {
	h.mu.RLock()
	sess, ok := h.sessions[uid]
	h.mu.RUnlock()
	if !ok {
		return false
	}
	return sess.Send(frame) == nil
}

func (h *Hub) OnlineCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.sessions)
}
