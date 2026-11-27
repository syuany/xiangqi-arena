package lobby

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"
)

const (
	// ChatChannelWorld 表示大厅世界公共聊天频道。
	ChatChannelWorld int32 = 1

	// ChatChannelRoom 表示对局房间内部聊天频道。
	ChatChannelRoom int32 = 2

	// MaxChatContentRunes 是单条聊天消息允许的最大字符数。
	MaxChatContentRunes = 200

	// DefaultChatRateWindow 是单人发言限流的默认滑动时间窗口。
	DefaultChatRateWindow = 10 * time.Second

	// DefaultChatRateMax 是单人在单个限流窗口内允许的最大发言条数。
	DefaultChatRateMax = 5

	// WorldChatTopic 是世界频道在消息代理中的固定主题名。
	WorldChatTopic = "chat:world"
)

var (
	// ErrInvalidChatChannel 表示聊天频道非法或房间频道缺少 room_id。
	ErrInvalidChatChannel = errors.New("invalid chat channel")

	// ErrEmptyChatMessage 表示聊天内容为空白字符串。
	ErrEmptyChatMessage = errors.New("chat message must not be empty")

	// ErrChatMessageTooLong 表示聊天内容超过 200 字符上限。
	ErrChatMessageTooLong = errors.New("chat message exceeds maximum length")

	// ErrChatRateLimited 表示玩家触发单人发言频率限制。
	ErrChatRateLimited = errors.New("chat rate limit exceeded")
)

var defaultSensitiveWords = []string{
	"外挂",
	"透视",
	"作弊",
	"赌博",
	"代练",
	"垃圾",
	"傻逼",
}

// ChatMessage 表示大厅或房间内的一条即时聊天消息。
type ChatMessage struct {
	Channel        int32  `json:"channel"`
	RoomID         string `json:"room_id,omitempty"`
	SenderUID      int64  `json:"sender_uid"`
	SenderNickname string `json:"sender_nickname"`
	Content        string `json:"content"`
	SentAtMs       int64  `json:"sent_at_ms"`
}

// RoomChatTopic 返回指定房间对应的聊天主题名。
func RoomChatTopic(roomID string) string {
	return "chat:room:" + roomID
}

// ChatBroker 抽象聊天消息的发布与订阅传输层（内存单机或 Redis Pub/Sub）。
type ChatBroker interface {
	Publish(ctx context.Context, topic string, msg ChatMessage) error
	Subscribe(ctx context.Context, topic string, handler func(ChatMessage)) (cancel func(), err error)
}

// MemoryChatBroker 是零外部依赖的进程内发布/订阅聊天代理，适用于单机部署与单元测试。
type MemoryChatBroker struct {
	mu     sync.RWMutex
	nextID atomic.Uint64
	subs   map[string]map[uint64]func(ChatMessage)
}

// NewMemoryChatBroker 创建一个进程内内存聊天代理。
func NewMemoryChatBroker() *MemoryChatBroker {
	return &MemoryChatBroker{
		subs: make(map[string]map[uint64]func(ChatMessage)),
	}
}

// Publish 将聊天消息同步投递给指定主题的所有活跃订阅者。
func (b *MemoryChatBroker) Publish(ctx context.Context, topic string, msg ChatMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.RLock()
	bucket := b.subs[topic]
	handlers := make([]func(ChatMessage), 0, len(bucket))
	for _, h := range bucket {
		handlers = append(handlers, h)
	}
	b.mu.RUnlock()

	for _, h := range handlers {
		if h != nil {
			h(msg)
		}
	}
	return nil
}

// Subscribe 订阅指定聊天主题，返回的 cancel 函数可安全重复调用以取消订阅。
func (b *MemoryChatBroker) Subscribe(ctx context.Context, topic string, handler func(ChatMessage)) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	id := b.nextID.Add(1)
	b.mu.Lock()
	if b.subs[topic] == nil {
		b.subs[topic] = make(map[uint64]func(ChatMessage))
	}
	b.subs[topic][id] = handler
	b.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			b.mu.Lock()
			if bucket, ok := b.subs[topic]; ok {
				delete(bucket, id)
				if len(bucket) == 0 {
					delete(b.subs, topic)
				}
			}
			b.mu.Unlock()
		})
	}
	return cancel, nil
}

// RedisChatBroker 基于 Redis Pub/Sub 实现跨 Gateway 节点的聊天消息广播。
type RedisChatBroker struct {
	client redis.UniversalClient
}

// NewRedisChatBroker 创建基于 go-redis 的分布式聊天代理。
func NewRedisChatBroker(client redis.UniversalClient) *RedisChatBroker {
	return &RedisChatBroker{client: client}
}

// Publish 将聊天消息编码为 JSON 并通过 Redis PUBLISH 广播至目标主题。
func (b *RedisChatBroker) Publish(ctx context.Context, topic string, msg ChatMessage) error {
	if b.client == nil {
		return errors.New("redis client is nil")
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal chat message: %w", err)
	}
	if err := b.client.Publish(ctx, topic, data).Err(); err != nil {
		return fmt.Errorf("redis publish %s: %w", topic, err)
	}
	return nil
}

// Subscribe 订阅 Redis Pub/Sub 主题并将解码后的消息回调给 handler。
func (b *RedisChatBroker) Subscribe(ctx context.Context, topic string, handler func(ChatMessage)) (func(), error) {
	if b.client == nil {
		return nil, errors.New("redis client is nil")
	}
	pubsub := b.client.Subscribe(ctx, topic)
	if _, err := pubsub.Receive(ctx); err != nil {
		_ = pubsub.Close()
		return nil, fmt.Errorf("redis subscribe %s: %w", topic, err)
	}

	subCtx, cancelCtx := context.WithCancel(ctx)
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			cancelCtx()
			_ = pubsub.Close()
		})
	}

	go func() {
		defer cancel()
		ch := pubsub.Channel()
		for {
			select {
			case <-subCtx.Done():
				return
			case raw, ok := <-ch:
				if !ok {
					return
				}
				var msg ChatMessage
				if err := json.Unmarshal([]byte(raw.Payload), &msg); err != nil {
					continue
				}
				if handler != nil {
					handler(msg)
				}
			}
		}
	}()

	return cancel, nil
}

// ChatOption 用于配置 ChatService 的可选参数。
type ChatOption func(*ChatService)

// WithChatBroker 为 ChatService 注入自定义消息代理（默认为 MemoryChatBroker）。
func WithChatBroker(broker ChatBroker) ChatOption {
	return func(s *ChatService) {
		if broker != nil {
			s.broker = broker
		}
	}
}

// WithChatRateLimit 配置单人滑动窗口限流参数。
func WithChatRateLimit(maxMsgs int, window time.Duration) ChatOption {
	return func(s *ChatService) {
		if maxMsgs > 0 {
			s.rateMax = maxMsgs
		}
		if window > 0 {
			s.rateWindow = window
		}
	}
}

// WithChatNowFunc 注入自定义时钟，便于限流逻辑单测。
func WithChatNowFunc(fn func() time.Time) ChatOption {
	return func(s *ChatService) {
		if fn != nil {
			s.nowFunc = fn
		}
	}
}

// WithSensitiveWords 自定义需要脱敏替换的敏感词表。
func WithSensitiveWords(words []string) ChatOption {
	return func(s *ChatService) {
		copied := make([]string, 0, len(words))
		for _, w := range words {
			if trimmed := strings.TrimSpace(w); trimmed != "" {
				copied = append(copied, trimmed)
			}
		}
		s.sensitiveWords = copied
	}
}

// ChatService 负责世界/房间聊天消息校验、单人发言限流、敏感词脱敏及跨频道广播。
type ChatService struct {
	broker         ChatBroker
	nowFunc        func() time.Time
	rateWindow     time.Duration
	rateMax        int
	sensitiveWords []string

	mu      sync.Mutex
	history map[int64][]time.Time
}

// NewChatService 创建聊天室服务实例，默认使用 MemoryChatBroker 与内置限流/敏感词规则。
func NewChatService(opts ...ChatOption) *ChatService {
	words := make([]string, len(defaultSensitiveWords))
	copy(words, defaultSensitiveWords)

	s := &ChatService{
		broker:         NewMemoryChatBroker(),
		nowFunc:        time.Now,
		rateWindow:     DefaultChatRateWindow,
		rateMax:        DefaultChatRateMax,
		sensitiveWords: words,
		history:        make(map[int64][]time.Time),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Publish 校验频道、长度与单人限流，完成敏感词脱敏后向目标频道广播并返回脱敏后的消息。
func (s *ChatService) Publish(ctx context.Context, msg ChatMessage) (ChatMessage, error) {
	topic, err := topicForMessage(msg)
	if err != nil {
		return ChatMessage{}, err
	}

	content := strings.TrimSpace(msg.Content)
	if content == "" {
		return ChatMessage{}, ErrEmptyChatMessage
	}
	if utf8.RuneCountInString(content) > MaxChatContentRunes {
		return ChatMessage{}, ErrChatMessageTooLong
	}

	now := s.nowFunc()
	if !s.allowSend(msg.SenderUID, now) {
		return ChatMessage{}, ErrChatRateLimited
	}

	msg.Content = s.Sanitize(content)
	if msg.SentAtMs == 0 {
		msg.SentAtMs = now.UnixMilli()
	}

	if err := s.broker.Publish(ctx, topic, msg); err != nil {
		return ChatMessage{}, err
	}
	return msg, nil
}

// SubscribeWorld 订阅世界公共聊天频道。
func (s *ChatService) SubscribeWorld(ctx context.Context, handler func(ChatMessage)) (func(), error) {
	return s.broker.Subscribe(ctx, WorldChatTopic, handler)
}

// SubscribeRoom 订阅指定房间的聊天频道。
func (s *ChatService) SubscribeRoom(ctx context.Context, roomID string, handler func(ChatMessage)) (func(), error) {
	if strings.TrimSpace(roomID) == "" {
		return nil, ErrInvalidChatChannel
	}
	return s.broker.Subscribe(ctx, RoomChatTopic(roomID), handler)
}

// Sanitize 将文本中命中的敏感词按字符长度替换为等长星号。
func (s *ChatService) Sanitize(text string) string {
	result := text
	for _, word := range s.sensitiveWords {
		if word == "" {
			continue
		}
		mask := strings.Repeat("*", utf8.RuneCountInString(word))
		result = replaceCaseInsensitive(result, word, mask)
	}
	return result
}

func (s *ChatService) allowSend(uid int64, now time.Time) bool {
	if uid <= 0 {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	cutoff := now.Add(-s.rateWindow)
	prev := s.history[uid]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= s.rateMax {
		s.history[uid] = kept
		return false
	}
	s.history[uid] = append(kept, now)
	return true
}

func topicForMessage(msg ChatMessage) (string, error) {
	switch msg.Channel {
	case ChatChannelWorld:
		return WorldChatTopic, nil
	case ChatChannelRoom:
		if strings.TrimSpace(msg.RoomID) == "" {
			return "", ErrInvalidChatChannel
		}
		return RoomChatTopic(msg.RoomID), nil
	default:
		return "", ErrInvalidChatChannel
	}
}

func replaceCaseInsensitive(input, target, replacement string) string {
	targetRunes := []rune(target)
	if len(targetRunes) == 0 {
		return input
	}
	lowerTarget := make([]rune, len(targetRunes))
	for i, r := range targetRunes {
		lowerTarget[i] = unicode.ToLower(r)
	}

	inputRunes := []rune(input)
	if len(inputRunes) < len(lowerTarget) {
		return input
	}

	var b strings.Builder
	b.Grow(len(input))
	for i := 0; i < len(inputRunes); {
		if i+len(lowerTarget) <= len(inputRunes) && runesMatchFolded(inputRunes[i:i+len(lowerTarget)], lowerTarget) {
			b.WriteString(replacement)
			i += len(lowerTarget)
			continue
		}
		b.WriteRune(inputRunes[i])
		i++
	}
	return b.String()
}

func runesMatchFolded(segment, lowerTarget []rune) bool {
	for i, want := range lowerTarget {
		if unicode.ToLower(segment[i]) != want {
			return false
		}
	}
	return true
}
