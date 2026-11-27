package lobby

import "context"

// ChatMessage 表示大厅或房间内的一条即时聊天消息。
type ChatMessage struct {
	Channel        int32
	RoomID         string
	SenderUID      int64
	SenderNickname string
	Content        string
	SentAtMs       int64
}

// ChatService 负责世界/房间聊天转发（基于 Redis Pub/Sub 跨 Gateway 节点广播）及敏感词过滤。
type ChatService struct {
	// TODO: 注入 *redis.Client
}

// NewChatService 创建聊天室服务实例。
func NewChatService() *ChatService {
	return &ChatService{}
}

// Publish 校验并向对应频道广播聊天消息。
func (s *ChatService) Publish(ctx context.Context, msg ChatMessage) error {
	// TODO:
	// 1. 校验发言频率限流与长度；
	// 2. 通过 Redis PUBLISH 推送到 chat:world 或 chat:room:{room_id}。
	_ = ctx
	_ = msg
	return nil
}
