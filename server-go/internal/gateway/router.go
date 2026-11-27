package gateway

import (
	"context"
	"errors"
	"sync"
)

// ErrUnknownCommand 表示收到未注册的业务指令号。
var ErrUnknownCommand = errors.New("unknown command")

// HandlerFunc 处理一条已解包的客户端指令。
type HandlerFunc func(ctx context.Context, sess Session, seq uint64, payload []byte) error

// Router 按 CmdId 分发 WebSocket 业务帧。
type Router struct {
	mu       sync.RWMutex
	handlers map[uint32]HandlerFunc
}

// NewRouter 创建一个空的指令路由器。
func NewRouter() *Router {
	return &Router{
		handlers: make(map[uint32]HandlerFunc),
	}
}

// Handle 注册指定指令号的处理函数。
func (r *Router) Handle(cmdID uint32, fn HandlerFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.handlers[cmdID] = fn
}

// Dispatch 将收到的指令分发给对应处理函数；未注册时返回 ErrUnknownCommand。
func (r *Router) Dispatch(ctx context.Context, sess Session, cmdID uint32, seq uint64, payload []byte) error {
	r.mu.RLock()
	fn, ok := r.handlers[cmdID]
	r.mu.RUnlock()
	if !ok {
		return ErrUnknownCommand
	}
	return fn(ctx, sess, seq, payload)
}
