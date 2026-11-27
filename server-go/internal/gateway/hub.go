package gateway

import (
	"sync"
)

// Session 抽象单个 WebSocket 玩家连接。
type Session interface {
	UID() int64
	Nickname() string
	Send(frame []byte) error
	KickOut(reason string) error
	Close() error
}

// Hub 维护 uid -> Session 映射，负责：
// 1. 顶号踢人：同一 uid 二次登录时优雅踢掉旧连接；
// 2. 在线广播与定向推送；
// 3. 安全注销：旧连接关闭时绝不误删新连接，避免误触发断线倒计时。
type Hub struct {
	mu       sync.RWMutex
	sessions map[int64]Session
}

// NewHub 创建一个空的在线连接管理中心。
func NewHub() *Hub {
	return &Hub{
		sessions: make(map[int64]Session),
	}
}

// Register 注册新连接；如存在旧连接则触发顶号踢人（锁外通知避免死锁）。
func (h *Hub) Register(sess Session) {
	if sess == nil || sess.UID() == 0 {
		return
	}
	h.mu.Lock()
	old, exists := h.sessions[sess.UID()]
	h.sessions[sess.UID()] = sess
	h.mu.Unlock()

	if exists && old != nil && old != sess {
		_ = old.KickOut("duplicate_login")
		_ = old.Close()
	}
}

// Unregister 仅当当前注册的连接就是 sess 时才移除并返回 true，
// 避免被顶号的旧连接退出时误删新连接或误触发掉线判负。
func (h *Hub) Unregister(sess Session) bool {
	if sess == nil || sess.UID() == 0 {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if cur, ok := h.sessions[sess.UID()]; ok && cur == sess {
		delete(h.sessions, sess.UID())
		return true
	}
	return false
}

// Get 查询指定 uid 当前在线的连接。
func (h *Hub) Get(uid int64) (Session, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	sess, ok := h.sessions[uid]
	return sess, ok
}

// SendTo 向指定 uid 的活跃连接发送原始帧，未在线或发送失败时返回 false。
func (h *Hub) SendTo(uid int64, frame []byte) bool {
	h.mu.RLock()
	sess, ok := h.sessions[uid]
	h.mu.RUnlock()
	if !ok || sess == nil {
		return false
	}
	return sess.Send(frame) == nil
}

// Broadcast 向当前所有在线连接广播同一帧数据（在锁外逐一投递以避免阻塞注册注销）。
func (h *Hub) Broadcast(frame []byte) {
	h.mu.RLock()
	list := make([]Session, 0, len(h.sessions))
	for _, sess := range h.sessions {
		list = append(list, sess)
	}
	h.mu.RUnlock()

	for _, sess := range list {
		if sess != nil {
			_ = sess.Send(frame)
		}
	}
}

// OnlineCount 返回当前在线连接数。
func (h *Hub) OnlineCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.sessions)
}

// CloseAll 优雅关闭当前所有活跃连接（用于服务停机清理）。
func (h *Hub) CloseAll() {
	h.mu.Lock()
	list := make([]Session, 0, len(h.sessions))
	for uid, sess := range h.sessions {
		list = append(list, sess)
		delete(h.sessions, uid)
	}
	h.mu.Unlock()

	for _, sess := range list {
		if sess != nil {
			_ = sess.Close()
		}
	}
}
