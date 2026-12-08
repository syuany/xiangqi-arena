package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"go.uber.org/zap"

	"xiangqi-arena/internal/lobby"
	"xiangqi-arena/internal/match"
	"xiangqi-arena/internal/metrics"
	"xiangqi-arena/internal/replay"
	"xiangqi-arena/internal/rpc"
	"xiangqi-arena/internal/shop"
)

var (
	// ErrSessionClosed 表示连接已关闭，无法继续发送帧。
	ErrSessionClosed = errors.New("session closed")

	// ErrSendQueueFull 表示单个连接的异步发送缓冲区已满。
	ErrSendQueueFull = errors.New("session send queue full")
)

const (
	defaultReadTimeout       = 90 * time.Second
	defaultWriteTimeout      = 10 * time.Second
	defaultUndoOfferTimeout  = 10 * time.Second
	maxMessageBytes          = 128 * 1024
	defaultJWTSecret         = "dev-change-me-in-prod"
	defaultTopN              = 20
	maxTopN                  = 100
	maxRoomChatHistory       = 100
	undoPenaltyPointsDivisor = 2
	roomJoinFailLimit        = 10
	roomJoinFailWindow       = time.Minute

	// 6位数字房间号首位按模式分桶，便于日志/数据库/监控直接统计：
	// 1xxxxx: 好友建房 PVP; 2xxxxx: 排位匹配 PVP; 8xxxxx: 人机对弈 PvE。
	roomPrefixPVPCustom = 1
	roomPrefixPvEAI     = 8

	defaultPVPTotalTimeoutMs int64 = 10 * 60 * 1000 // 默认局时 10 分钟
	defaultPVPStepTimeoutMs  int64 = 60 * 1000      // 默认步时 60 秒
	minPVPTotalTimeoutMs     int64 = 60 * 1000      // 最小局时 1 分钟
	maxPVPTotalTimeoutMs     int64 = 60 * 60 * 1000 // 最大局时 60 分钟
	minPVPStepTimeoutMs      int64 = 10 * 1000      // 最小步时 10 秒
	maxPVPStepTimeoutMs      int64 = 10 * 60 * 1000 // 最大步时 10 分钟

	// DefaultGiftCode 是改名入口隐藏礼品码的默认口令（可通过 GIFT_CODE 环境变量覆盖）。
	DefaultGiftCode = "XIANGQI2026MILLION"
	// GiftCodeRewardPoints 是每次兑换礼品码发放的积分数量（+1,000,000）。
	GiftCodeRewardPoints int64 = 1_000_000
	// GiftCodeAuditFileName 是落盘于 DATA_DIR 下的礼品码追加式 JSONL 审计日志文件名。
	GiftCodeAuditFileName = "gift_code_audit.jsonl"
)

// ServerOption 用于自定义 Gateway Server 的鉴权、匹配、聊天、排行榜与 Bot 参数。
type ServerOption func(*Server)

// WithTokenManager 注入自定义 JWT 令牌管理器。
func WithTokenManager(tm *lobby.TokenManager) ServerOption {
	return func(s *Server) {
		if tm != nil {
			s.tokens = tm
		}
	}
}

// WithJWTSecret 使用指定密钥初始化默认 HS256 JWT 令牌管理器。
func WithJWTSecret(secret string) ServerOption {
	return func(s *Server) {
		if strings.TrimSpace(secret) != "" {
			s.tokens = lobby.NewTokenManager(secret, lobby.DefaultTokenTTL)
		}
	}
}

// WithUserStore 注入自定义用户档案与幂等结算存储。
func WithUserStore(store *lobby.UserStore) ServerOption {
	return func(s *Server) {
		if store != nil {
			s.users = store
		}
	}
}

// WithMatchPool 注入自定义 ELO 匹配池。
func WithMatchPool(pool *match.Pool) ServerOption {
	return func(s *Server) {
		if pool != nil {
			s.matchPool = pool
		}
	}
}

// WithChatService 注入自定义聊天服务（可挂载 MemoryChatBroker 或 RedisChatBroker）。
func WithChatService(chatSvc *lobby.ChatService) ServerOption {
	return func(s *Server) {
		if chatSvc != nil {
			s.chat = chatSvc
		}
	}
}

// WithLeaderboard 注入自定义排行榜存储（MemoryLeaderboard 或 RedisLeaderboard）。
func WithLeaderboard(lb lobby.LeaderboardStore) ServerOption {
	return func(s *Server) {
		if lb != nil {
			s.leaderboard = lb
		}
	}
}

// WithBotThinkDelay 配置拟人化兜底 Bot 的思考延迟区间（生产默认 1~2.5s，单测可缩短）。
func WithBotThinkDelay(minDelay, maxDelay time.Duration) ServerOption {
	return func(s *Server) {
		if minDelay > 0 {
			s.botThinkMin = minDelay
		}
		if maxDelay >= minDelay && maxDelay > 0 {
			s.botThinkMax = maxDelay
		}
	}
}

// WithEstimatedWaitSec 配置返回给客户端的预估等待秒数提示。
func WithEstimatedWaitSec(sec int32) ServerOption {
	return func(s *Server) {
		if sec > 0 {
			s.estimatedWaitSec = sec
		}
	}
}

// WithUndoOfferTimeout 配置 PVP 悔棋请求独立超时时间（生产默认 10s，单测可缩短）。
func WithUndoOfferTimeout(d time.Duration) ServerOption {
	return func(s *Server) {
		if d > 0 {
			s.undoOfferTimeout = d
		}
	}
}

// WithAIBackend 注入揭棋 AI 后端（如 PikaJieQi / PikafishAIClient）。
func WithAIBackend(ai rpc.AIBackend) ServerOption {
	return func(s *Server) {
		if ai != nil {
			s.ai = ai
		}
	}
}

// WithShopService 注入积分商城与换肤服务实例。
func WithShopService(svc *shop.Service) ServerOption {
	return func(s *Server) {
		if svc != nil {
			s.shop = svc
		}
	}
}

// WithDevAccounts 配置开发者测试账号昵称集合（不区分大小写），登录时自动确保积分不低于 999,999。
func WithDevAccounts(accounts ...string) ServerOption {
	return func(s *Server) {
		set := make(map[string]struct{}, len(accounts))
		for _, name := range accounts {
			if trimmed := strings.ToLower(strings.TrimSpace(name)); trimmed != "" {
				set[trimmed] = struct{}{}
			}
		}
		s.devAccounts = set
	}
}

// WithAITimeBudgetMs 限制单步 AI 搜索最大时间预算（毫秒），便于测试环境加速。
func WithAITimeBudgetMs(ms int32) ServerOption {
	return func(s *Server) {
		if ms > 0 {
			s.aiTimeBudgetMs = ms
		}
	}
}

// WithReplayRecorder 注入后台结构化对局记录器（支持落盘与 REST 复盘导出）。
func WithReplayRecorder(rec *replay.Recorder) ServerOption {
	return func(s *Server) {
		if rec != nil {
			s.replays = rec
		}
	}
}

// WithLogger 注入结构化 zap.Logger；未提供时使用无副作用的 zap.NewNop。
func WithLogger(logger *zap.Logger) ServerOption {
	return func(s *Server) {
		if logger != nil {
			s.logger = logger
		}
	}
}

// WithMetrics 注入 Prometheus 指标集合；未提供时使用全局默认 metrics.Default。
func WithMetrics(m *metrics.Metrics) ServerOption {
	return func(s *Server) {
		if m != nil {
			s.metrics = m
		}
	}
}

// WithCaptchaStore 注入自定义图形验证码存储（便于确定性测试 TTL 过期与单次消费）。
func WithCaptchaStore(store *CaptchaStore) ServerOption {
	return func(s *Server) {
		if store != nil {
			s.captcha = store
		}
	}
}

// WithGiftCode 配置改名入口隐藏礼品码口令；传入空字符串则保持当前默认值。
func WithGiftCode(code string) ServerOption {
	return func(s *Server) {
		if trimmed := strings.TrimSpace(code); trimmed != "" {
			s.giftCode = trimmed
		}
	}
}

// WithDataDir 配置服务端数据目录，用于在目录内落盘礼品码审计日志等状态文件。
func WithDataDir(dir string) ServerOption {
	return func(s *Server) {
		if trimmed := strings.TrimSpace(dir); trimmed != "" {
			s.dataDir = trimmed
			s.giftAuditFile = filepath.Join(trimmed, GiftCodeAuditFileName)
		}
	}
}

// WithGiftAuditFile 直接指定礼品码 JSONL 审计日志文件路径。
func WithGiftAuditFile(path string) ServerOption {
	return func(s *Server) {
		if trimmed := strings.TrimSpace(path); trimmed != "" {
			s.giftAuditFile = trimmed
		}
	}
}

// Server 承载 WebSocket 接入、Hub 会话管理、Router 指令分发、匹配撮合、聊天、排行榜、商城换肤与 C++ 引擎对接。
type Server struct {
	hub      *Hub
	router   *Router
	battle   rpc.BattleBackend
	ai       rpc.AIBackend
	upgrader websocket.Upgrader
	logger   *zap.Logger
	metrics  *metrics.Metrics

	tokens      *lobby.TokenManager
	users       *lobby.UserStore
	captcha     *CaptchaStore
	matchPool   *match.Pool
	chat        *lobby.ChatService
	leaderboard lobby.LeaderboardStore
	shop        *shop.Service
	replays     *replay.Recorder
	devAccounts map[string]struct{}
	giftCode    string

	dataDir       string
	giftAuditMu   sync.Mutex
	giftAuditFile string
	giftUseCounts map[int64]int

	readTimeout      time.Duration
	undoOfferTimeout time.Duration
	botThinkMin      time.Duration
	botThinkMax      time.Duration
	aiTimeBudgetMs   int32
	estimatedWaitSec int32
	nextRoomSeq      atomic.Int64

	roomMu          sync.RWMutex
	uidRoom         map[int64]string
	rooms           map[string]*roomBinding
	roomChatCancels map[string]func()
	roomChatHistory map[string][]lobby.ChatMessage

	joinFailMu    sync.Mutex
	joinFailTimes map[int64][]time.Time

	botMu sync.Mutex
	bots  map[string]*botRunner

	analyzeMu      sync.Mutex
	analyzeTasks   map[int64]analyzeTask
	analyzeNextSeq uint64

	useItemMu sync.Mutex

	worldChatCancel func()

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewServer 创建 Gateway 服务实例并启动匹配循环、世界聊天订阅与 C++ 战斗事件消费协程。
func NewServer(hub *Hub, router *Router, battle rpc.BattleBackend, opts ...ServerOption) *Server {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		hub:              hub,
		router:           router,
		battle:           battle,
		logger:           zap.NewNop(),
		metrics:          metrics.Default(),
		tokens:           lobby.NewTokenManager(defaultJWTSecret, lobby.DefaultTokenTTL),
		users:            lobby.NewUserStore(),
		captcha:          NewCaptchaStore(),
		matchPool:        match.NewPool(),
		chat:             lobby.NewChatService(),
		leaderboard:      lobby.NewMemoryLeaderboard(),
		shop:             shop.NewService(),
		devAccounts:      map[string]struct{}{"dev": {}},
		giftCode:         DefaultGiftCode,
		giftUseCounts:    make(map[int64]int),
		readTimeout:      defaultReadTimeout,
		undoOfferTimeout: defaultUndoOfferTimeout,
		botThinkMin:      defaultBotThinkMin,
		botThinkMax:      defaultBotThinkMax,
		estimatedWaitSec: int32(match.DefaultBotFallbackAfter / time.Second),
		uidRoom:          make(map[int64]string),
		rooms:            make(map[string]*roomBinding),
		roomChatCancels:  make(map[string]func()),
		roomChatHistory:  make(map[string][]lobby.ChatMessage),
		joinFailTimes:    make(map[int64][]time.Time),
		bots:             make(map[string]*botRunner),
		analyzeTasks:     make(map[int64]analyzeTask),
		ctx:              ctx,
		cancel:           cancel,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			CheckOrigin: func(r *http.Request) bool {
				return true // 开发期允许本地 H5 跨域连接；生产由 Nginx 校验 Origin
			},
		},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	if s.replays == nil {
		if rec, err := replay.NewRecorder(""); err == nil {
			s.replays = rec
		}
	}
	s.loadGiftUseCounts()

	// 启动时从持久化 UserStore 自动重建排行榜。
	if s.users != nil {
		for _, u := range s.users.AllUsers() {
			s.syncUserToLeaderboard(s.ctx, u)
		}
	}

	s.registerHandlers()

	if cancelWorld, err := s.chat.SubscribeWorld(s.ctx, s.onWorldChat); err == nil {
		s.worldChatCancel = cancelWorld
	}

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.matchPool.RunLoop(s.ctx, s.onMatchFound)
	}()

	if battle != nil && battle.Events() != nil {
		s.wg.Add(1)
		go s.consumeBattleEvents()
	}

	// 定期清理超过 7 天未活跃的匿名游客档。
	if s.users != nil {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			ticker := time.NewTicker(6 * time.Hour)
			defer ticker.Stop()
			for {
				select {
				case <-s.ctx.Done():
					return
				case <-ticker.C:
					s.users.CleanupInactiveGuestsExcluding(func(uid int64) bool {
						_, online := s.hub.Get(uid)
						return online
					})
				}
			}
		}()
	}
	return s
}

// Shutdown 优雅停止所有匹配/聊天/Bot/事件协程并关闭在线 WebSocket 连接。
func (s *Server) Shutdown() {
	s.cancel()

	if s.worldChatCancel != nil {
		s.worldChatCancel()
	}

	s.roomMu.Lock()
	roomCancels := make([]func(), 0, len(s.roomChatCancels))
	for id, fn := range s.roomChatCancels {
		roomCancels = append(roomCancels, fn)
		delete(s.roomChatCancels, id)
	}
	for _, b := range s.rooms {
		if b != nil {
			b.stopPendingUndoTimerLocked()
		}
	}
	s.roomMu.Unlock()
	for _, fn := range roomCancels {
		if fn != nil {
			fn()
		}
	}

	s.botMu.Lock()
	botCancels := make([]context.CancelFunc, 0, len(s.bots))
	for id, runner := range s.bots {
		botCancels = append(botCancels, runner.cancel)
		delete(s.bots, id)
	}
	s.botMu.Unlock()
	for _, cancel := range botCancels {
		cancel()
	}

	s.hub.CloseAll()
	s.syncOnlineMetric()
	s.wg.Wait()
}

// MetricsHandler 返回绑定到当前 Server 指标注册表的 Prometheus HTTP 处理器。
func (s *Server) MetricsHandler() http.Handler {
	return s.metrics.Handler()
}

func (s *Server) syncOnlineMetric() {
	if s.metrics != nil && s.hub != nil {
		s.metrics.WSOnlineConnections.Set(float64(s.hub.OnlineCount()))
	}
}

func (s *Server) setActiveRoomsMetric(count int) {
	if s.metrics != nil {
		s.metrics.ActiveRooms.Set(float64(count))
	}
}

func (s *Server) observeMoveMetric(roomID string, mode rpc.GameMode, elapsed time.Duration, ok bool) {
	if s.metrics == nil {
		return
	}
	if mode == 0 {
		if b := s.getRoomBinding(roomID); b != nil {
			mode = b.mode
		}
	}
	result := "rejected"
	if ok {
		result = "ok"
	}
	s.metrics.MovesTotal.WithLabelValues(gameModeLabel(mode), result).Inc()
	s.metrics.MoveLatencySeconds.Observe(elapsed.Seconds())
}

func gameModeLabel(mode rpc.GameMode) string {
	switch mode {
	case rpc.GameModeJieqi:
		return "jieqi"
	case rpc.GameModeXiangqi:
		return "xiangqi"
	case rpc.GameModeBanqi:
		return "banqi"
	default:
		return "unknown"
	}
}

func (s *Server) registerHandlers() {
	s.router.Handle(CmdLoginReq, s.handleLogin)
	s.router.Handle(CmdHeartbeatReq, s.handleHeartbeat)
	s.router.Handle(CmdUpdateProfileReq, s.handleUpdateProfile)
	s.router.Handle(CmdMatchStartReq, s.handleMatchStart)
	s.router.Handle(CmdMatchCancelReq, s.handleMatchCancel)
	s.router.Handle(CmdChatSendReq, s.handleChatSend)
	s.router.Handle(CmdLeaderboardReq, s.handleLeaderboard)
	s.router.Handle(CmdRoomCreateReq, s.handleRoomCreate)
	s.router.Handle(CmdRoomJoinReq, s.handleRoomJoin)
	s.router.Handle(CmdRoomSnapshotReq, s.handleRoomSnapshot)
	s.router.Handle(CmdRoomReadyReq, s.handleRoomReady)
	s.router.Handle(CmdRoomConfigReq, s.handleRoomConfig)
	s.router.Handle(CmdMoveReq, s.handleMove)
	s.router.Handle(CmdResignReq, s.handleResign)
	s.router.Handle(CmdUndoReq, s.handleUndo)
	s.router.Handle(CmdUndoReplyReq, s.handleUndoReply)
	s.router.Handle(CmdHintReq, s.handleHint)
	s.router.Handle(CmdDrawOfferReq, s.handleDrawOffer)
	s.router.Handle(CmdDrawReplyReq, s.handleDrawReply)
	s.router.Handle(CmdAnalyzeReq, s.handleAnalyze)
	s.router.Handle(CmdAnalyzeCancelReq, s.handleAnalyzeCancel)
	s.router.Handle(CmdLeaveRoomReq, s.handleLeaveRoom)
	s.router.Handle(CmdShopListReq, s.handleShopList)
	s.router.Handle(CmdShopBuyReq, s.handleShopBuy)
	s.router.Handle(CmdSkinEquipReq, s.handleSkinEquip)
	s.router.Handle(CmdUseItemReq, s.handleUseItem)
}

// ServeWS 处理单个客户端的 WebSocket 升级与读写主循环。
func (s *Server) ServeWS(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.logger.Warn("websocket upgrade failed", zap.Error(err))
		return
	}

	sess := newWSSession(conn, extractClientIP(r), r.UserAgent())
	go sess.writePump()

	defer func() {
		uid := sess.UID()
		removed := s.hub.Unregister(sess)
		s.syncOnlineMetric()
		_ = sess.Close()
		// 仅当当前活跃会话真正断开时移除匹配排队并通知 C++ 触发掉线倒计时；
		// 顶号被踢的旧连接退出时 removed==false，绝不误取消新连接匹配或误标离线。
		if removed && uid != 0 {
			s.matchPool.Cancel(uid)
			s.cancelAnalyzeForUID(uid)
			if roomID := s.roomOfUID(uid); roomID != "" {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				s.handleDisconnectFromRoom(ctx, roomID, uid)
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
