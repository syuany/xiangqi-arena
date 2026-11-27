package gateway

import "context"

// HandlerFunc 处理一条已解包的客户端指令。
type HandlerFunc func(ctx context.Context, sess Session, payload []byte) error

// Router 按 clientpb.CmdId 分发 WebSocket 二进制帧。
type Router struct {
	handlers map[uint32]HandlerFunc
}

func NewRouter() *Router {
	return &Router{
		handlers: make(map[uint32]HandlerFunc),
	}
}

func (r *Router) Handle(cmdID uint32, fn HandlerFunc) {
	r.handlers[cmdID] = fn
}

func (r *Router) Dispatch(ctx context.Context, sess Session, cmdID uint32, payload []byte) error {
	if fn, ok := r.handlers[cmdID]; ok {
		return fn(ctx, sess, payload)
	}
	// TODO: 返回 ERR_INVALID_PARAM Envelope
	return nil
}
