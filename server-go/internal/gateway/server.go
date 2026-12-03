package gateway

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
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
	defaultReadTimeout       = 45 * time.Second
	defaultWriteTimeout      = 10 * time.Second
	defaultUndoOfferTimeout  = 10 * time.Second
	maxMessageBytes          = 128 * 1024
	defaultJWTSecret         = "dev-change-me-in-prod"
	defaultTopN              = 20
	maxTopN                  = 100
	maxRoomChatHistory       = 100
	undoPenaltyPointsDivisor = 2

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

// GiftCodeAuditRecord 记录单次礼品码兑换的完整审计信息。
type GiftCodeAuditRecord struct {
	Timestamp string `json:"timestamp"`
	UID       int64  `json:"uid"`
	Username  string `json:"username,omitempty"`
	Nickname  string `json:"nickname"`
	ClientIP  string `json:"client_ip,omitempty"`
	UserAgent string `json:"user_agent,omitempty"`
	GiftCode  string `json:"gift_code"`
	Delta     int64  `json:"delta"`
	NewPoints int64  `json:"new_points"`
	UseCount  int    `json:"use_count"`
}

// wsSession 封装单个 gorilla/websocket 连接，采用单写协程 (writePump) 确保零并发写冲突。
type wsSession struct {
	conn      *websocket.Conn
	sendCh    chan []byte
	doneCh    chan struct{}
	closeOne  sync.Once
	clientIP  string
	userAgent string

	metaMu   sync.RWMutex
	uid      int64
	nickname string
}

func newWSSession(conn *websocket.Conn, clientIP, userAgent string) *wsSession {
	return &wsSession{
		conn:      conn,
		sendCh:    make(chan []byte, 64),
		doneCh:    make(chan struct{}),
		clientIP:  clientIP,
		userAgent: userAgent,
	}
}

func (s *wsSession) ClientIP() string {
	return s.clientIP
}

func (s *wsSession) UserAgent() string {
	return s.userAgent
}

func extractClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if idx := strings.IndexByte(xff, ','); idx >= 0 {
			xff = xff[:idx]
		}
		if ip := strings.TrimSpace(xff); ip != "" {
			return ip
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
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
	// 给 writePump 短暂时间刷出 KickOut 帧。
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
			// 尽量排空已在队列中的最后一帧（如 KickOutNotify）。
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

// RoomPhase 明确刻画房间生命周期的互斥有限状态机，避免多布尔标志组合出非法状态。
type RoomPhase uint8

const (
	// RoomPhaseWaiting 表示赛前等待/准备阶段（含好友房等待入座与双方点击准备）。
	RoomPhaseWaiting RoomPhase = iota
	// RoomPhasePlaying 表示对局进行中（C++ 战斗服正常计时与走子）。
	RoomPhasePlaying
	// RoomPhasePostGame 表示好友 PVP 赛后复盘/再来一局阶段。
	RoomPhasePostGame
	// RoomPhaseClosed 表示房间已彻底关闭销毁。
	RoomPhaseClosed
)

func (p RoomPhase) String() string {
	switch p {
	case RoomPhaseWaiting:
		return "waiting"
	case RoomPhasePlaying:
		return "playing"
	case RoomPhasePostGame:
		return "postgame"
	case RoomPhaseClosed:
		return "closed"
	default:
		return "unknown"
	}
}

// lobbyPhaseString 返回下发给前端 RoomLobbyNotify.Phase 的协议字符串，保持前后端 wire 兼容。
func (p RoomPhase) lobbyPhaseString() string {
	switch p {
	case RoomPhaseWaiting:
		return "pregame"
	case RoomPhasePlaying:
		return "playing"
	case RoomPhasePostGame:
		return "postgame"
	case RoomPhaseClosed:
		return "closed"
	default:
		return "playing"
	}
}

type roomBinding struct {
	matchID               string
	mode                  rpc.GameMode
	hostUID               int64
	redUID                int64
	blackUID              int64
	redNickname           string
	blackNickname         string
	redELO                int32
	blackELO              int32
	blackIsBot            bool
	isPvE                 bool
	aiDifficulty          rpc.AIDifficulty
	unlimitedTime         bool
	requireReady          bool
	phase                 RoomPhase
	redReady              bool
	blackReady            bool
	totalTimeoutMs        int64
	stepTimeoutMs         int64
	roundNum              int32
	lastFEN               string
	lastMoveAtMs          int64
	replayStarted         bool
	lastDrawOfferAt       time.Time
	drawOfferPending      bool
	undoUsed              bool
	pendingDrawUID        int64
	pendingUndoUID        int64
	pendingUndoSteps      int32
	pendingUndoReqID      uint64
	pendingUndoTimer      *time.Timer
	redUndoUsedThisTurn   bool
	blackUndoUsedThisTurn bool
	redDrawUsedThisTurn   bool
	blackDrawUsedThisTurn bool
	postGameSnap          *rpc.RoomSnapshot
}

func (b *roomBinding) stopPendingUndoTimerLocked() {
	if b != nil && b.pendingUndoTimer != nil {
		b.pendingUndoTimer.Stop()
		b.pendingUndoTimer = nil
	}
}

func (b *roomBinding) resetTurnOfferUsageLocked() {
	if b == nil {
		return
	}
	b.stopPendingUndoTimerLocked()
	b.pendingDrawUID = 0
	b.pendingUndoUID = 0
	b.pendingUndoSteps = 0
	b.pendingUndoReqID = 0
	b.redUndoUsedThisTurn = false
	b.blackUndoUsedThisTurn = false
	b.redDrawUsedThisTurn = false
	b.blackDrawUsedThisTurn = false
}

func (b *roomBinding) isInteractiveLobbyPhase() bool {
	return b != nil && (b.phase == RoomPhaseWaiting || b.phase == RoomPhasePostGame)
}

func (b *roomBinding) transitionToWaiting() {
	if b == nil {
		return
	}
	b.phase = RoomPhaseWaiting
	b.redReady = false
	b.blackReady = false
	b.replayStarted = false
	b.postGameSnap = nil
	b.resetTurnOfferUsageLocked()
}

func (b *roomBinding) transitionToPlaying() {
	if b == nil {
		return
	}
	b.phase = RoomPhasePlaying
	b.redReady = false
	b.blackReady = false
	b.replayStarted = false
	b.postGameSnap = nil
	b.resetTurnOfferUsageLocked()
}

func (b *roomBinding) transitionToPostGame() {
	if b == nil {
		return
	}
	b.phase = RoomPhasePostGame
	b.redReady = false
	b.blackReady = false
	b.replayStarted = false
	b.resetTurnOfferUsageLocked()
}

func (b *roomBinding) transitionToClosed() {
	if b == nil {
		return
	}
	b.phase = RoomPhaseClosed
	b.redReady = false
	b.blackReady = false
	b.replayStarted = false
	b.postGameSnap = nil
	b.resetTurnOfferUsageLocked()
}

type analyzeTask struct {
	token  uint64
	cancel context.CancelFunc
}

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

func (s *Server) handleLogin(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	var req LoginReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdLoginResp, seq, ErrInvalidParam, "invalid login payload")
			return nil
		}
	}

	var (
		user  lobby.User
		token string
		err   error
	)

	trimmedToken := strings.TrimSpace(req.Token)
	if req.UpgradeGuest {
		if sess.UID() == 0 {
			s.sendError(sess, CmdLoginResp, seq, ErrUnauthorized, "please login first")
			return nil
		}
		if s.isUserInPlayingMatch(ctx, sess.UID()) {
			s.sendError(sess, CmdLoginResp, seq, ErrInvalidParam, "对局进行中暂不支持升级正式账号")
			return nil
		}
		user, err = s.users.UpgradeGuest(sess.UID(), req.Nickname)
		if err != nil {
			s.sendError(sess, CmdLoginResp, seq, ErrInvalidParam, err.Error())
			return nil
		}
		token, err = s.tokens.Sign(user.UID, user.Nickname)
		if err != nil {
			s.sendError(sess, CmdLoginResp, seq, ErrInternal, "failed to sign jwt token")
			return nil
		}
	} else if trimmedToken != "" {
		claims, verifyErr := s.tokens.Verify(trimmedToken)
		if verifyErr != nil {
			s.sendError(sess, CmdLoginResp, seq, ErrUnauthorized, verifyErr.Error())
			return nil
		}
		user = s.users.EnsureUser(claims.UID, claims.Nickname)
		token = trimmedToken
	} else if req.UID > 0 {
		if s.users.HasPasswordByUID(req.UID) {
			s.sendError(sess, CmdLoginResp, seq, ErrUnauthorized, "该账号已设置密码，请使用账号密码登录")
			return nil
		}
		nickname := strings.TrimSpace(req.Nickname)
		user = s.users.EnsureUser(req.UID, nickname)
		token, err = s.tokens.Sign(user.UID, user.Nickname)
		if err != nil {
			s.sendError(sess, CmdLoginResp, seq, ErrInternal, "failed to sign jwt token")
			return nil
		}
	} else {
		nickname := strings.TrimSpace(req.Nickname)
		if nickname == "" {
			s.sendError(sess, CmdLoginResp, seq, ErrInvalidParam, "nickname or token is required")
			return nil
		}
		if s.users.HasPasswordByNickname(nickname) {
			s.sendError(sess, CmdLoginResp, seq, ErrUnauthorized, "该账号已设置密码，请使用账号密码登录")
			return nil
		}
		if req.IsGuest {
			user, err = s.users.LoginAsGuest(nickname)
		} else {
			user, err = s.users.LoginOrRegister(nickname)
		}
		if err != nil {
			s.sendError(sess, CmdLoginResp, seq, ErrInvalidParam, err.Error())
			return nil
		}
		token, err = s.tokens.Sign(user.UID, user.Nickname)
		if err != nil {
			s.sendError(sess, CmdLoginResp, seq, ErrInternal, "failed to sign jwt token")
			return nil
		}
	}

	// 同连接切换账号时，先清理旧 UID 的 Hub 注册、匹配排队与房间在线态，防止会话泄漏或幽灵匹配。
	prevUID := sess.UID()
	if prevUID != 0 && prevUID != user.UID {
		if s.hub.Unregister(sess) {
			s.matchPool.Cancel(prevUID)
			if prevRoom := s.roomOfUID(prevUID); prevRoom != "" {
				s.handleDisconnectFromRoom(ctx, prevRoom, prevUID)
			}
		}
	}

	if ws, ok := sess.(*wsSession); ok {
		ws.SetIdentity(user.UID, user.Nickname)
	}
	s.hub.Register(sess)
	s.syncOnlineMetric()
	s.syncUserToLeaderboard(ctx, user)

	if (s.isDevAccount(user.Nickname) || s.isDevAccount(user.Username)) && s.shop != nil {
		_, _ = s.shop.EnsureMinPoints(ctx, user.UID, shop.DevAccountMinPoints)
	}

	activeRoom := s.roomOfUID(user.UID)
	points := s.userPoints(ctx, user.UID)
	loadout := s.userSkinLoadout(ctx, user.UID)
	frame, err := MarshalEnvelope(CmdLoginResp, seq, ErrOK, "", LoginResp{
		UID:              user.UID,
		Username:         user.Username,
		Nickname:         user.Nickname,
		IsGuest:          user.IsGuest,
		AvatarID:         user.AvatarID,
		RemainingRenames: s.users.RemainingRenames(user.UID),
		Token:            token,
		ELO:              user.ELO,
		RankTitle:        match.RankTitle(user.ELO),
		Wins:             user.Wins,
		Losses:           user.Losses,
		Draws:            user.Draws,
		PvEStats:         user.PvEStats,
		PvPStats:         user.PvPStats,
		Points:           points,
		Skins:            loadout,
		RoomID:           activeRoom,
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)

	// 若玩家在活跃房间中断线重连，取消 60s 掉线倒计时并立刻推送最新脱敏快照。
	if activeRoom != "" && s.battle != nil {
		_ = s.battle.UpdatePresence(ctx, activeRoom, user.UID, true)
		s.notifyPeerPresence(activeRoom, user.UID, true)
		snap, snapErr := s.battle.GetSnapshot(ctx, activeRoom, user.UID)
		binding := s.getRoomBinding(activeRoom)
		if (snapErr != nil || snap == nil) && binding != nil && binding.phase == RoomPhasePostGame && binding.postGameSnap != nil {
			snap = binding.postGameSnap
			snapErr = nil
		}
		if snapErr == nil && snap != nil {
			s.ensureRoomRuntime(snap)
			binding = s.getRoomBinding(activeRoom)
			if binding != nil && binding.requireReady && binding.phase == RoomPhaseWaiting {
				s.applyLobbyGuestToSnapshot(snap, binding)
			}
			s.attachSnapshotSkins(ctx, snap)
			sanitized := sanitizeSnapshotForViewer(snap, user.UID)
			if snapFrame, mErr := MarshalEnvelope(CmdRoomSnapshotNotify, 0, ErrOK, "", sanitized); mErr == nil {
				_ = sess.Send(snapFrame)
			}
			s.sendRoomChatHistory(sess, activeRoom)
			if binding != nil && binding.requireReady {
				s.sendRoomLobbyNotify(sess, activeRoom, binding, false, "")
			}
		} else if binding == nil {
			s.roomMu.Lock()
			if s.uidRoom[user.UID] == activeRoom {
				delete(s.uidRoom, user.UID)
			}
			s.roomMu.Unlock()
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

// requireRegisteredUser 校验当前会话已登录且为正式账号（非游客）；
// 未登录或游客调用受限接口时自动下发 ErrUnauthorized 错误帧并返回 false。
func (s *Server) requireRegisteredUser(sess Session, respCmd uint32, seq uint64) (lobby.User, bool) {
	if sess.UID() == 0 {
		s.sendError(sess, respCmd, seq, ErrUnauthorized, "please login first")
		return lobby.User{}, false
	}
	user, ok := s.users.GetByUID(sess.UID())
	if !ok {
		s.sendError(sess, respCmd, seq, ErrUnauthorized, "please login first")
		return lobby.User{}, false
	}
	if user.IsGuest {
		msg := "游客账号暂不支持此功能，请先注册正式账号"
		if respCmd == CmdUpdateProfileResp {
			msg = "游客账号不支持修改昵称和头像，请先注册正式账号"
		}
		s.sendError(sess, respCmd, seq, ErrUnauthorized, msg)
		return lobby.User{}, false
	}
	return user, true
}

// isUserInPlayingMatch 判断指定玩家当前是否处于进行中的对局房间。
func (s *Server) isUserInPlayingMatch(ctx context.Context, uid int64) bool {
	roomID := s.roomOfUID(uid)
	if roomID == "" {
		return false
	}
	if s.battle != nil {
		if snap, err := s.battle.GetSnapshot(ctx, roomID, uid); err == nil && snap != nil {
			return snap.State == rpc.RoomStatePlaying
		}
	}
	return false
}

func (s *Server) handleUpdateProfile(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if _, ok := s.requireRegisteredUser(sess, CmdUpdateProfileResp, seq); !ok {
		return nil
	}
	var req UpdateProfileReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdUpdateProfileResp, seq, ErrInvalidParam, "invalid update profile payload")
			return nil
		}
	}

	// 隐藏礼品码后门：精确匹配时发放 +1,000,000 积分，不修改昵称、不消耗每周改名额度或改名卡，且可重复使用。
	trimmedNick := strings.TrimSpace(req.Nickname)
	if s.giftCode != "" && trimmedNick == s.giftCode {
		return s.handleRedeemGiftCode(ctx, sess, seq)
	}

	// 对局进行中禁止修改昵称（仅更换头像不受限制）。
	if trimmedNick != "" && trimmedNick != sess.Nickname() {
		if s.isUserInPlayingMatch(ctx, sess.UID()) {
			s.sendError(sess, CmdUpdateProfileResp, seq, ErrInvalidParam, "对局进行中暂不支持修改昵称")
			return nil
		}
	}

	user, remaining, err := s.users.UpdateProfile(sess.UID(), req.Nickname, req.AvatarID)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, lobby.ErrInvalidNickname) {
			msg = "昵称长度需在 2~16 个字符之间"
		}
		s.sendError(sess, CmdUpdateProfileResp, seq, ErrInvalidParam, msg)
		return nil
	}
	if ws, ok := sess.(*wsSession); ok {
		ws.SetIdentity(user.UID, user.Nickname)
	}
	s.syncUserToLeaderboard(ctx, user)

	frame, err := MarshalEnvelope(CmdUpdateProfileResp, seq, ErrOK, "", UpdateProfileResp{
		UID:              user.UID,
		Nickname:         user.Nickname,
		AvatarID:         user.AvatarID,
		RemainingRenames: remaining,
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)

	// 若玩家当前在房间中，实时将更新后的头像/昵称同步给同房间对手。
	if roomID := s.roomOfUID(user.UID); roomID != "" {
		var updatedBinding *roomBinding
		s.roomMu.Lock()
		if cur, ok := s.rooms[roomID]; ok && cur != nil {
			if cur.redUID == user.UID {
				cur.redNickname = user.Nickname
			} else if cur.blackUID == user.UID {
				cur.blackNickname = user.Nickname
			}
			cp := *cur
			updatedBinding = &cp
		}
		s.roomMu.Unlock()
		if updatedBinding != nil {
			if updatedBinding.requireReady {
				s.broadcastRoomLobbyNotify(roomID, updatedBinding, false, "")
			}
			var peerUID int64
			if updatedBinding.redUID == user.UID {
				peerUID = updatedBinding.blackUID
			} else if updatedBinding.blackUID == user.UID {
				peerUID = updatedBinding.redUID
			}
			if peerUID > 0 && peerUID != user.UID && s.battle != nil {
				if peerSnap := s.snapshotForViewer(ctx, roomID, peerUID, nil); peerSnap != nil {
					if snapFrame, mErr := MarshalEnvelope(CmdRoomSnapshotNotify, 0, ErrOK, "", peerSnap); mErr == nil {
						s.hub.SendTo(peerUID, snapFrame)
					}
				}
			}
		}
	}
	return nil
}

func (s *Server) loadGiftUseCounts() {
	if s.giftAuditFile == "" {
		return
	}
	f, err := os.Open(s.giftAuditFile)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()

	s.giftAuditMu.Lock()
	defer s.giftAuditMu.Unlock()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec GiftCodeAuditRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil || rec.UID <= 0 {
			continue
		}
		if rec.UseCount > s.giftUseCounts[rec.UID] {
			s.giftUseCounts[rec.UID] = rec.UseCount
		} else {
			s.giftUseCounts[rec.UID]++
		}
	}
}

func (s *Server) handleRedeemGiftCode(ctx context.Context, sess Session, seq uint64) error {
	user, ok := s.users.GetByUID(sess.UID())
	if !ok {
		s.sendError(sess, CmdUpdateProfileResp, seq, ErrUnauthorized, "账号不存在")
		return nil
	}
	if s.shop == nil {
		s.sendError(sess, CmdUpdateProfileResp, seq, ErrInternal, "积分服务暂不可用")
		return nil
	}
	newPoints, err := s.shop.AddPoints(ctx, user.UID, GiftCodeRewardPoints)
	if err != nil {
		s.sendError(sess, CmdUpdateProfileResp, seq, ErrInternal, "积分发放失败，请稍后重试")
		return nil
	}
	remaining := s.users.RemainingRenames(user.UID)

	var clientIP, userAgent string
	if metaSess, ok := sess.(interface {
		ClientIP() string
		UserAgent() string
	}); ok {
		clientIP = metaSess.ClientIP()
		userAgent = metaSess.UserAgent()
	}

	s.giftAuditMu.Lock()
	s.giftUseCounts[user.UID]++
	useCount := s.giftUseCounts[user.UID]
	record := GiftCodeAuditRecord{
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		UID:       user.UID,
		Username:  user.Username,
		Nickname:  user.Nickname,
		ClientIP:  clientIP,
		UserAgent: userAgent,
		GiftCode:  s.giftCode,
		Delta:     GiftCodeRewardPoints,
		NewPoints: newPoints,
		UseCount:  useCount,
	}
	if s.giftAuditFile != "" {
		if dir := filepath.Dir(s.giftAuditFile); dir != "" && dir != "." {
			_ = os.MkdirAll(dir, 0o755)
		}
		if encoded, mErr := json.Marshal(record); mErr == nil {
			f, openErr := os.OpenFile(s.giftAuditFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if openErr != nil {
				s.logger.Warn("failed to open gift code audit file",
					zap.String("file", s.giftAuditFile),
					zap.Error(openErr),
				)
			} else {
				_, writeErr := f.Write(append(encoded, '\n'))
				closeErr := f.Close()
				if writeErr != nil || closeErr != nil {
					s.logger.Warn("failed to write gift code audit record",
						zap.String("file", s.giftAuditFile),
						zap.Error(writeErr),
						zap.NamedError("close_error", closeErr),
					)
				}
			}
		}
	}
	s.giftAuditMu.Unlock()

	s.logger.Info("gift code redeemed",
		zap.String("timestamp", record.Timestamp),
		zap.Int64("uid", record.UID),
		zap.String("username", record.Username),
		zap.String("nickname", record.Nickname),
		zap.String("client_ip", record.ClientIP),
		zap.String("user_agent", record.UserAgent),
		zap.String("gift_code", record.GiftCode),
		zap.Int64("delta", record.Delta),
		zap.Int64("new_points", record.NewPoints),
		zap.Int("use_count", record.UseCount),
	)

	frame, err := MarshalEnvelope(CmdUpdateProfileResp, seq, ErrOK, "", UpdateProfileResp{
		UID:              user.UID,
		Nickname:         user.Nickname,
		AvatarID:         user.AvatarID,
		RemainingRenames: remaining,
		GiftRedeemed:     true,
		GiftDelta:        GiftCodeRewardPoints,
		Points:           newPoints,
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	return nil
}

func (s *Server) handleMatchStart(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdMatchStartResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdMatchStartResp, seq, ErrInternal, "battle backend unavailable")
		return nil
	}
	var req MatchStartReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdMatchStartResp, seq, ErrInvalidParam, "invalid match start payload")
			return nil
		}
	}
	mode := req.Mode
	if mode == 0 {
		mode = rpc.GameModeJieqi
	}

	if roomID := s.roomOfUID(sess.UID()); roomID != "" {
		if req.MatchType == MatchTypePvEAI {
			if binding := s.getRoomBinding(roomID); binding != nil && binding.isPvE &&
				(sess.UID() == binding.redUID || sess.UID() == binding.blackUID) {
				s.abandonPvERoom(roomID)
			} else {
				s.sendError(sess, CmdMatchStartResp, seq, ErrAlreadyInRoom, "already in an active room")
				return nil
			}
		} else {
			s.sendError(sess, CmdMatchStartResp, seq, ErrAlreadyInRoom, "already in an active room")
			return nil
		}
	}

	user := s.users.EnsureUser(sess.UID(), sess.Nickname())

	// PvE 人机模式：跳过排位队列，直接开局对接 C++ 多线程揭棋 AI 引擎。
	if req.MatchType == MatchTypePvEAI {
		return s.startPvERoom(ctx, sess, seq, user, mode, req.AIDifficulty, req.PreferredSide)
	}

	err := s.matchPool.Enqueue(&match.Ticket{
		UID:      user.UID,
		Nickname: user.Nickname,
		Mode:     int32(mode),
		ELO:      user.ELO,
	})
	if err != nil {
		code := ErrInvalidParam
		if errors.Is(err, match.ErrAlreadyQueued) {
			code = ErrAlreadyInMatch
		}
		s.sendError(sess, CmdMatchStartResp, seq, code, err.Error())
		return nil
	}

	frame, err := MarshalEnvelope(CmdMatchStartResp, seq, ErrOK, "", MatchStartResp{
		EstimatedWaitSec: s.estimatedWaitSec,
		QueueSize:        s.matchPool.QueueSize(),
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	return nil
}

// ensureRoomRuntime 在 gateway 重启或内存房间绑定丢失后，依据 battle 权威快照自动恢复
// roomBinding（含 isPvE、aiDifficulty）并重新拉起缺失的 Bot 协程。
func (s *Server) ensureRoomRuntime(snap *rpc.RoomSnapshot) {
	if snap == nil || snap.RoomID == "" || snap.State != rpc.RoomStatePlaying {
		return
	}
	roomID := snap.RoomID
	redUID := snap.RedPlayer.UID
	blackUID := snap.BlackPlayer.UID
	redIsBot := redUID < 0
	blackIsBot := blackUID < 0
	isPvE := redIsBot || blackIsBot || strings.HasPrefix(roomID, "PVE-")

	var (
		botUID  int64
		botSide rpc.Side
		botNick string
	)
	if redIsBot {
		botUID = redUID
		botSide = rpc.SideRed
		botNick = snap.RedPlayer.Nickname
	} else if blackIsBot {
		botUID = blackUID
		botSide = rpc.SideBlack
		botNick = snap.BlackPlayer.Nickname
	}

	inferredDiff := inferAIDifficultyFromNickname(botNick)

	binding := s.getRoomBinding(roomID)
	if binding == nil {
		// 防止迟到的旧房间请求在玩家已切入新房间后复活已放弃的旧人机局或覆盖 uidRoom。
		if redUID > 0 {
			if curRoom := s.roomOfUID(redUID); curRoom != "" && curRoom != roomID {
				return
			}
		}
		if blackUID > 0 {
			if curRoom := s.roomOfUID(blackUID); curRoom != "" && curRoom != roomID {
				return
			}
		}
		var redELO, blackELO int32
		if redUID > 0 {
			if u, ok := s.users.GetByUID(redUID); ok {
				redELO = u.ELO
			}
		} else if redIsBot {
			_, redELO = aiOpponentProfile(inferredDiff)
		}
		if blackUID > 0 {
			if u, ok := s.users.GetByUID(blackUID); ok {
				blackELO = u.ELO
			}
		} else if blackIsBot {
			_, blackELO = aiOpponentProfile(inferredDiff)
		}
		mode := snap.Mode
		if mode == 0 {
			mode = rpc.GameModeJieqi
		}
		unlimited := snap.RedPlayer.StepLeftMs == 0 && snap.RedPlayer.TotalLeftMs == 0 &&
			snap.BlackPlayer.StepLeftMs == 0 && snap.BlackPlayer.TotalLeftMs == 0
		inferredPhase := RoomPhasePlaying
		if snap.State == rpc.RoomStateWaiting {
			inferredPhase = RoomPhaseWaiting
		} else if snap.State == rpc.RoomStateFinished {
			inferredPhase = RoomPhasePostGame
		}
		binding = &roomBinding{
			matchID:       snap.MatchID,
			mode:          mode,
			redUID:        redUID,
			blackUID:      blackUID,
			redELO:        redELO,
			blackELO:      blackELO,
			blackIsBot:    blackIsBot,
			isPvE:         isPvE,
			aiDifficulty:  inferredDiff,
			unlimitedTime: unlimited,
			phase:         inferredPhase,
		}
		s.bindRoom(roomID, binding)
	}

	if isPvE && botUID != 0 {
		diff := binding.aiDifficulty
		if diff < rpc.AIDifficultyEasy || diff > rpc.AIDifficultyMaster {
			diff = inferredDiff
		}
		s.ensureBotForRoom(roomID, botUID, botSide, diff, snap.CurrentTurn == botSide)
	}
}

func inferAIDifficultyFromNickname(nick string) rpc.AIDifficulty {
	trimmed := strings.TrimSpace(nick)
	switch {
	case strings.Contains(trimmed, "入门"):
		return rpc.AIDifficultyEasy
	case strings.Contains(trimmed, "大师"):
		return rpc.AIDifficultyMaster
	default:
		return rpc.AIDifficultyMedium
	}
}

func (s *Server) removeBattleRoom(roomID string) {
	if roomID == "" || s.battle == nil {
		return
	}
	rmCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = s.battle.RemoveRoom(rmCtx, roomID)
}

// destroyRoom 彻底销毁房间：停止 Bot、清理 Gateway 内存绑定与聊天记录，并移除 C++ 战斗服房间实例。
func (s *Server) destroyRoom(roomID string) {
	if roomID == "" {
		return
	}
	s.stopBotForRoom(roomID)
	s.unbindRoom(roomID)
	s.removeBattleRoom(roomID)
}

// abandonPvERoom 直接中止当前人机对局并释放房间与 Bot 协程，不触发认输、不计胜负、不扣棋力也不下发结算。
func (s *Server) abandonPvERoom(roomID string) {
	s.destroyRoom(roomID)
}

// handleDisconnectFromRoom 处理玩家断线/切号离开当前房间：
// - 若处于好友房 WAITING / POSTGAME 阶段，直接将其移出座位（留房对手接任房主并切回 WAITING；若双方均离线则销毁房间）；
// - 若处于对局进行中（PLAYING）或其他模式，仅通知 C++ 战斗服触发掉线倒计时并实时推送对手离线状态。
func (s *Server) handleDisconnectFromRoom(ctx context.Context, roomID string, uid int64) {
	if roomID == "" || uid == 0 {
		return
	}
	if s.leaveInteractiveRoom(ctx, roomID, uid, true) {
		return
	}
	if s.battle != nil {
		_ = s.battle.UpdatePresence(ctx, roomID, uid, false)
	}
	s.clearPendingPvPRequestsOnDisconnect(roomID, uid)
	s.notifyPeerPresence(roomID, uid, false)
}

// leaveInteractiveRoom 在好友房赛前（WAITING）或赛后（POSTGAME）原子校验并移除指定玩家，返回是否已处理：
//   - 若在持锁校验时房间不存在、非 requireReady 或已切入 PLAYING，则不做任何修改并返回 false（消除 TOCTOU 竞态）；
//   - 若房内仍有另一位在线玩家（显式退房时只要仍有另一位玩家，断线时要求该对手仍在线），
//     将其保留在房间内并转移房主至红方空席，重置准备态并重建干净的等待态 C++ 房间；
//   - 若双方均已离开或均已断线，则彻底销毁房间，避免旧房号被重新拉起僵尸局。
func (s *Server) leaveInteractiveRoom(ctx context.Context, roomID string, uid int64, isDisconnect bool) bool {
	var (
		updated  *roomBinding
		otherUID int64
	)
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	if !ok || cur == nil || !cur.requireReady || !cur.isInteractiveLobbyPhase() {
		s.roomMu.Unlock()
		return false
	}
	if s.uidRoom[uid] == roomID {
		delete(s.uidRoom, uid)
	}
	var otherNick string
	var otherELO int32
	if uid == cur.redUID {
		otherUID = cur.blackUID
		otherNick = cur.blackNickname
		otherELO = cur.blackELO
	} else if uid == cur.blackUID {
		otherUID = cur.redUID
		otherNick = cur.redNickname
		otherELO = cur.redELO
	}
	keepPeer := otherUID > 0
	if keepPeer && isDisconnect {
		_, keepPeer = s.hub.Get(otherUID)
	}
	if keepPeer {
		cur.hostUID = otherUID
		cur.redUID = otherUID
		cur.redNickname = otherNick
		cur.redELO = otherELO
		cur.blackUID = 0
		cur.blackNickname = ""
		cur.blackELO = 0
		cur.transitionToWaiting()
		s.uidRoom[otherUID] = roomID
		cp := *cur
		updated = &cp
	} else {
		otherUID = 0
	}
	s.roomMu.Unlock()

	if otherUID > 0 && updated != nil {
		// 为留房玩家重建干净的 C++ 等待态房间（执红、空黑席），避免残留终局快照或旧红黑映射。
		var hostSnap *rpc.RoomSnapshot
		if s.battle != nil {
			s.removeBattleRoom(roomID)
			newMatchID := fmt.Sprintf("M-%s-%d", roomID, time.Now().UnixNano())
			createdSnap, createErr := s.battle.CreateRoom(ctx, rpc.CreateRoomParams{
				RoomID:         roomID,
				MatchID:        newMatchID,
				Mode:           updated.mode,
				RedUID:         updated.redUID,
				RedNickname:    updated.redNickname,
				BlackUID:       0,
				StepTimeoutMs:  updated.stepTimeoutMs,
				TotalTimeoutMs: updated.totalTimeoutMs,
			})
			if createErr == nil && createdSnap != nil {
				var roomGone bool
				s.roomMu.Lock()
				if cur, exists := s.rooms[roomID]; exists && cur != nil {
					cur.matchID = createdSnap.MatchID
					cp := *cur
					updated = &cp
					hostSnap = createdSnap
				} else {
					roomGone = true
				}
				s.roomMu.Unlock()
				if roomGone {
					s.removeBattleRoom(roomID)
					return true
				}
			}
		}
		if hostSnap != nil {
			s.attachSnapshotSkins(ctx, hostSnap)
			if snapFrame, mErr := MarshalEnvelope(CmdRoomSnapshotNotify, 0, ErrOK, "", sanitizeSnapshotForViewer(hostSnap, updated.redUID)); mErr == nil {
				s.hub.SendTo(updated.redUID, snapFrame)
			}
		}
		s.broadcastRoomLobbyNotify(roomID, updated, false, "对手已离开房间")
		return true
	}
	// 双方均已离开或均已断线，彻底销毁房间及 C++ 实例，防止旧房号被重新拉起僵尸局。
	s.destroyRoom(roomID)
	return true
}

func (s *Server) handleLeaveRoom(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdLeaveRoomResp, seq, ErrUnauthorized, "please login first")
		return nil
	}

	var req LeaveRoomReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdLeaveRoomResp, seq, ErrInvalidParam, "invalid leave room payload")
			return nil
		}
	}

	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		frame, err := MarshalEnvelope(CmdLeaveRoomResp, seq, ErrOK, "", LeaveRoomResp{
			Left: false,
		})
		if err != nil {
			return err
		}
		_ = sess.Send(frame)
		return nil
	}

	binding := s.getRoomBinding(roomID)
	if binding == nil {
		// 若房间绑定已不存在，顺手清理残留的 uidRoom 映射以保持幂等。
		s.roomMu.Lock()
		if s.uidRoom[sess.UID()] == roomID {
			delete(s.uidRoom, sess.UID())
		}
		s.roomMu.Unlock()
		frame, err := MarshalEnvelope(CmdLeaveRoomResp, seq, ErrOK, "", LeaveRoomResp{
			RoomID: roomID,
			Left:   true,
		})
		if err != nil {
			return err
		}
		_ = sess.Send(frame)
		return nil
	}

	if sess.UID() != binding.redUID && sess.UID() != binding.blackUID {
		// 清理可能残留的陈旧 uidRoom 映射，避免玩家被卡死。
		s.roomMu.Lock()
		if s.uidRoom[sess.UID()] == roomID {
			delete(s.uidRoom, sess.UID())
		}
		s.roomMu.Unlock()
		s.sendError(sess, CmdLeaveRoomResp, seq, ErrUnauthorized, "not a member of the room")
		return nil
	}

	if binding.isPvE {
		// 人机对局允许随时放弃并退出房间，不结算胜负、不计入战绩、不扣棋力或积分。
		s.abandonPvERoom(roomID)
	} else if binding.requireReady {
		if !s.leaveInteractiveRoom(ctx, roomID, sess.UID(), false) {
			if s.isUserInPlayingMatch(ctx, sess.UID()) {
				s.sendError(sess, CmdLeaveRoomResp, seq, ErrInvalidParam, "在线对战进行中暂不支持直接退出房间")
				return nil
			}
			s.roomMu.Lock()
			if s.uidRoom[sess.UID()] == roomID {
				delete(s.uidRoom, sess.UID())
			}
			s.roomMu.Unlock()
		}
	} else {
		if s.isUserInPlayingMatch(ctx, sess.UID()) {
			s.sendError(sess, CmdLeaveRoomResp, seq, ErrInvalidParam, "在线对战进行中暂不支持直接退出房间")
			return nil
		}
		s.roomMu.Lock()
		if s.uidRoom[sess.UID()] == roomID {
			delete(s.uidRoom, sess.UID())
		}
		s.roomMu.Unlock()
		s.destroyRoom(roomID)
	}

	frame, err := MarshalEnvelope(CmdLeaveRoomResp, seq, ErrOK, "", LeaveRoomResp{
		RoomID: roomID,
		Left:   true,
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	return nil
}

func (s *Server) startPvERoom(ctx context.Context, sess Session, seq uint64, user lobby.User, mode rpc.GameMode, diff rpc.AIDifficulty, preferredSide rpc.Side) error {
	if diff < rpc.AIDifficultyEasy || diff > rpc.AIDifficultyMaster {
		diff = rpc.AIDifficultyMedium
	}
	s.matchPool.Cancel(user.UID)

	roomID := s.allocateSixDigitRoomID(roomPrefixPvEAI, user.UID)
	matchID := fmt.Sprintf("M-%s-%d", roomID, time.Now().UnixNano())
	botUID := -(900000 + s.nextRoomSeq.Add(1))
	botNick, botELO := aiOpponentProfile(diff)

	humanSide := rpc.SideRed
	botSide := rpc.SideBlack
	redUID, redNick, redELO := user.UID, user.Nickname, user.ELO
	blackUID, blackNick, blackELO := botUID, botNick, botELO
	blackIsBot := true
	if preferredSide == rpc.SideBlack {
		humanSide = rpc.SideBlack
		botSide = rpc.SideRed
		redUID, redNick, redELO = botUID, botNick, botELO
		blackUID, blackNick, blackELO = user.UID, user.Nickname, user.ELO
		blackIsBot = false
	}

	snap, err := s.battle.CreateRoom(ctx, rpc.CreateRoomParams{
		RoomID:         roomID,
		MatchID:        matchID,
		Mode:           mode,
		RedUID:         redUID,
		RedNickname:    redNick,
		BlackUID:       blackUID,
		BlackNickname:  blackNick,
		StepTimeoutMs:  0,
		TotalTimeoutMs: 0,
		UnlimitedTime:  true,
	})
	if err != nil {
		s.releaseRoomReservation(roomID)
		s.sendError(sess, CmdMatchStartResp, seq, ErrInternal, err.Error())
		return nil
	}

	s.bindRoom(roomID, &roomBinding{
		matchID:       matchID,
		mode:          mode,
		redUID:        redUID,
		blackUID:      blackUID,
		redELO:        redELO,
		blackELO:      blackELO,
		blackIsBot:    blackIsBot,
		isPvE:         true,
		aiDifficulty:  diff,
		unlimitedTime: true,
		phase:         RoomPhasePlaying,
	})
	s.startReplayForRoom(roomID, snap)
	s.attachSnapshotSkins(ctx, snap)

	if frame, mErr := MarshalEnvelope(CmdMatchStartResp, seq, ErrOK, "", MatchStartResp{
		EstimatedWaitSec: 0,
		QueueSize:        0,
	}); mErr == nil {
		_ = sess.Send(frame)
	}

	foundNotify := MatchFoundNotify{
		RoomID:   roomID,
		MatchID:  matchID,
		Mode:     mode,
		YourSide: humanSide,
		Opponent: MatchOpponent{
			UID:       botUID,
			Nickname:  botNick,
			ELO:       botELO,
			RankTitle: match.RankTitle(botELO),
			IsBot:     true,
		},
	}
	if frame, mErr := MarshalEnvelope(CmdMatchFoundNotify, 0, ErrOK, "", foundNotify); mErr == nil {
		_ = sess.Send(frame)
	}

	s.broadcastRoomSnapshotForRoom(ctx, roomID, user.UID, 0, snap)
	s.startBotForRoom(roomID, botUID, botSide, diff)
	return nil
}

func aiOpponentProfile(diff rpc.AIDifficulty) (nickname string, elo int32) {
	switch diff {
	case rpc.AIDifficultyEasy:
		return "入门", 1100
	case rpc.AIDifficultyMaster:
		return "大师", 1800
	default:
		return "进阶", 1400
	}
}

func pveRewardRule(diff rpc.AIDifficulty) shop.MatchRewardRule {
	switch diff {
	case rpc.AIDifficultyEasy:
		return shop.MatchRewardRule{
			WinPoints:  shop.RewardEasyWinPoints,
			DrawPoints: shop.RewardEasyDrawPoints,
			LossPoints: shop.RewardEasyLossPoints,
		}
	case rpc.AIDifficultyMaster:
		return shop.MatchRewardRule{
			WinPoints:  shop.RewardMasterWinPoints,
			DrawPoints: shop.RewardMasterDrawPoints,
			LossPoints: shop.RewardMasterLossPoints,
		}
	default:
		return shop.MatchRewardRule{
			WinPoints:  shop.RewardMediumWinPoints,
			DrawPoints: shop.RewardMediumDrawPoints,
			LossPoints: shop.RewardMediumLossPoints,
		}
	}
}

func (s *Server) handleMatchCancel(_ context.Context, sess Session, seq uint64, _ []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdMatchCancelResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	cancelled := s.matchPool.Cancel(sess.UID())
	frame, err := MarshalEnvelope(CmdMatchCancelResp, seq, ErrOK, "", MatchCancelResp{
		Cancelled: cancelled,
	})
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	return nil
}

func (s *Server) onMatchFound(res match.Result) {
	if s.battle == nil || s.ctx.Err() != nil {
		return
	}

	_, redOnline := s.hub.Get(res.RedUID)
	redAvailable := redOnline && s.roomOfUID(res.RedUID) == ""
	blackAvailable := res.BlackIsBot
	if !res.BlackIsBot {
		_, blackOnline := s.hub.Get(res.BlackUID)
		blackAvailable = blackOnline && s.roomOfUID(res.BlackUID) == ""
	}
	// 若有真人刚掉线或已手动进入其他房间，避免拉入第二房间，并将仍空闲在线的一方放回队列。
	if !redAvailable || !blackAvailable {
		if redAvailable {
			_ = s.matchPool.Enqueue(&match.Ticket{
				UID:      res.RedUID,
				Nickname: res.RedNickname,
				Mode:     res.Mode,
				ELO:      res.RedELO,
			})
		}
		if !res.BlackIsBot && blackAvailable {
			_ = s.matchPool.Enqueue(&match.Ticket{
				UID:      res.BlackUID,
				Nickname: res.BlackNickname,
				Mode:     res.Mode,
				ELO:      res.BlackELO,
			})
		}
		return
	}

	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()

	snap, err := s.battle.CreateRoom(ctx, rpc.CreateRoomParams{
		RoomID:        res.RoomID,
		MatchID:       res.MatchID,
		Mode:          rpc.GameMode(res.Mode),
		RedUID:        res.RedUID,
		RedNickname:   res.RedNickname,
		BlackUID:      res.BlackUID,
		BlackNickname: res.BlackNickname,
	})
	if err != nil {
		s.logger.Warn("create matched room failed",
			zap.String("room_id", res.RoomID),
			zap.String("match_id", res.MatchID),
			zap.Error(err),
		)
		return
	}

	s.bindRoom(res.RoomID, &roomBinding{
		matchID:      res.MatchID,
		mode:         rpc.GameMode(res.Mode),
		redUID:       res.RedUID,
		blackUID:     res.BlackUID,
		redELO:       res.RedELO,
		blackELO:     res.BlackELO,
		blackIsBot:   res.BlackIsBot,
		isPvE:        res.BlackIsBot,
		aiDifficulty: rpc.AIDifficultyMedium,
		phase:        RoomPhasePlaying,
	})
	s.startReplayForRoom(res.RoomID, snap)

	redNotify := MatchFoundNotify{
		RoomID:   res.RoomID,
		MatchID:  res.MatchID,
		Mode:     rpc.GameMode(res.Mode),
		YourSide: rpc.SideRed,
		Opponent: MatchOpponent{
			UID:       res.BlackUID,
			Nickname:  res.BlackNickname,
			ELO:       res.BlackELO,
			RankTitle: match.RankTitle(res.BlackELO),
			IsBot:     res.BlackIsBot,
		},
	}
	if frame, mErr := MarshalEnvelope(CmdMatchFoundNotify, 0, ErrOK, "", redNotify); mErr == nil {
		s.hub.SendTo(res.RedUID, frame)
	}

	if !res.BlackIsBot {
		blackNotify := MatchFoundNotify{
			RoomID:   res.RoomID,
			MatchID:  res.MatchID,
			Mode:     rpc.GameMode(res.Mode),
			YourSide: rpc.SideBlack,
			Opponent: MatchOpponent{
				UID:       res.RedUID,
				Nickname:  res.RedNickname,
				ELO:       res.RedELO,
				RankTitle: match.RankTitle(res.RedELO),
				IsBot:     false,
			},
		}
		if frame, mErr := MarshalEnvelope(CmdMatchFoundNotify, 0, ErrOK, "", blackNotify); mErr == nil {
			s.hub.SendTo(res.BlackUID, frame)
		}
	}

	s.attachSnapshotSkins(ctx, snap)
	s.broadcastRoomSnapshotForRoom(ctx, res.RoomID, res.RedUID, 0, snap)

	if res.BlackIsBot {
		s.startBotForRoom(res.RoomID, res.BlackUID, rpc.SideBlack, rpc.AIDifficultyMedium)
	}
}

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

// allocateSixDigitRoomID 生成 6 位纯数字房间号（首位按模式分桶：1=好友房PVP, 2=匹配PVP, 8=人机PvE），
// 后 5 位使用加密随机数并在活跃房间表内去重，兼顾防猜号与日志/统计按首位快速分类。
func (s *Server) allocateSixDigitRoomID(prefix int, redUID int64) string {
	maxSuffix := big.NewInt(100000)
	for attempt := 0; attempt < 64; attempt++ {
		var suffix int64
		if n, err := rand.Int(rand.Reader, maxSuffix); err == nil {
			suffix = n.Int64()
		} else {
			suffix = s.nextRoomSeq.Add(1) % 100000
		}
		candidate := fmt.Sprintf("%d%05d", prefix, suffix)
		if s.reserveRoom(candidate, redUID) {
			return candidate
		}
	}
	for {
		suffix := s.nextRoomSeq.Add(1) % 100000
		candidate := fmt.Sprintf("%d%05d", prefix, suffix)
		if s.reserveRoom(candidate, redUID) {
			return candidate
		}
	}
}

func normalizeRoomTimeControl(totalMs, stepMs int64) (int64, int64, error) {
	if totalMs == 0 {
		totalMs = defaultPVPTotalTimeoutMs
	}
	if stepMs == 0 {
		stepMs = defaultPVPStepTimeoutMs
	}
	if totalMs < minPVPTotalTimeoutMs || totalMs > maxPVPTotalTimeoutMs {
		return 0, 0, errors.New("局时须在 1 分钟至 60 分钟之间")
	}
	if stepMs < minPVPStepTimeoutMs || stepMs > maxPVPStepTimeoutMs {
		return 0, 0, errors.New("步时须在 10 秒至 10 分钟之间")
	}
	if stepMs > totalMs {
		return 0, 0, errors.New("步时不能大于局时")
	}
	return totalMs, stepMs, nil
}

func (s *Server) applyLobbyGuestToSnapshot(snap *rpc.RoomSnapshot, b *roomBinding) {
	if snap == nil || b == nil {
		return
	}
	if b.blackUID > 0 && snap.BlackPlayer.UID == 0 {
		_, online := s.hub.Get(b.blackUID)
		snap.BlackPlayer = rpc.PlayerView{
			UID:         b.blackUID,
			Nickname:    b.blackNickname,
			Online:      online,
			TotalLeftMs: b.totalTimeoutMs,
			StepLeftMs:  b.stepTimeoutMs,
		}
	}
	if b.totalTimeoutMs > 0 {
		snap.RedPlayer.TotalLeftMs = b.totalTimeoutMs
		snap.RedPlayer.StepLeftMs = b.stepTimeoutMs
		if snap.BlackPlayer.UID > 0 {
			snap.BlackPlayer.TotalLeftMs = b.totalTimeoutMs
			snap.BlackPlayer.StepLeftMs = b.stepTimeoutMs
		}
	}
}

func (s *Server) buildRoomLobbyNotify(roomID string, b *roomBinding, configChanged bool, notice string) RoomLobbyNotify {
	phase := b.phase.lobbyPhaseString()
	return RoomLobbyNotify{
		RoomID:         roomID,
		HostUID:        b.hostUID,
		RedUID:         b.redUID,
		RedNickname:    b.redNickname,
		RedAvatar:      s.userAvatarID(b.redUID),
		RedReady:       b.redReady,
		BlackUID:       b.blackUID,
		BlackNickname:  b.blackNickname,
		BlackAvatar:    s.userAvatarID(b.blackUID),
		BlackReady:     b.blackReady,
		TotalTimeoutMs: b.totalTimeoutMs,
		StepTimeoutMs:  b.stepTimeoutMs,
		Phase:          phase,
		RoundNum:       b.roundNum,
		ConfigChanged:  configChanged,
		Notice:         notice,
	}
}

func (s *Server) sendRoomLobbyNotify(sess Session, roomID string, b *roomBinding, configChanged bool, notice string) {
	if sess == nil || b == nil || !b.requireReady {
		return
	}
	frame, err := MarshalEnvelope(CmdRoomLobbyNotify, 0, ErrOK, "", s.buildRoomLobbyNotify(roomID, b, configChanged, notice))
	if err != nil {
		return
	}
	_ = sess.Send(frame)
}

func (s *Server) broadcastRoomLobbyNotify(roomID string, b *roomBinding, configChanged bool, notice string) {
	if b == nil || !b.requireReady {
		return
	}
	frame, err := MarshalEnvelope(CmdRoomLobbyNotify, 0, ErrOK, "", s.buildRoomLobbyNotify(roomID, b, configChanged, notice))
	if err != nil {
		return
	}
	if b.redUID > 0 {
		s.hub.SendTo(b.redUID, frame)
	}
	if b.blackUID > 0 && b.blackUID != b.redUID {
		s.hub.SendTo(b.blackUID, frame)
	}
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

	totalTimeoutMs := req.TotalTimeoutMs
	stepTimeoutMs := req.StepTimeoutMs
	if req.RequireReady || totalTimeoutMs > 0 || stepTimeoutMs > 0 {
		var tErr error
		totalTimeoutMs, stepTimeoutMs, tErr = normalizeRoomTimeControl(totalTimeoutMs, stepTimeoutMs)
		if tErr != nil {
			s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, tErr.Error())
			return nil
		}
	}

	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.allocateSixDigitRoomID(roomPrefixPVPCustom, sess.UID())
	} else {
		if !s.reserveRoom(roomID, sess.UID()) {
			s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "room already exists")
			return nil
		}
	}

	s.matchPool.Cancel(sess.UID())

	matchID := fmt.Sprintf("M-%s-%d", roomID, time.Now().UnixNano())
	mode := req.Mode
	if mode == 0 {
		mode = rpc.GameModeJieqi
	}

	snap, err := s.battle.CreateRoom(ctx, rpc.CreateRoomParams{
		RoomID:         roomID,
		MatchID:        matchID,
		Mode:           mode,
		RedUID:         sess.UID(),
		RedNickname:    sess.Nickname(),
		BlackUID:       0,
		StepTimeoutMs:  stepTimeoutMs,
		TotalTimeoutMs: totalTimeoutMs,
	})
	if err != nil {
		s.releaseRoomReservation(roomID)
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInternal, err.Error())
		return nil
	}

	redUser := s.users.EnsureUser(sess.UID(), sess.Nickname())
	initialPhase := RoomPhasePlaying
	if req.RequireReady {
		initialPhase = RoomPhaseWaiting
	}
	binding := &roomBinding{
		matchID:        snap.MatchID,
		mode:           mode,
		hostUID:        sess.UID(),
		redUID:         snap.RedPlayer.UID,
		blackUID:       snap.BlackPlayer.UID,
		redNickname:    sess.Nickname(),
		redELO:         redUser.ELO,
		requireReady:   req.RequireReady,
		phase:          initialPhase,
		totalTimeoutMs: totalTimeoutMs,
		stepTimeoutMs:  stepTimeoutMs,
		roundNum:       1,
	}
	s.bindRoom(roomID, binding)
	s.attachSnapshotSkins(ctx, snap)
	frame, err := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", sanitizeSnapshotForViewer(snap, sess.UID()))
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	if req.RequireReady {
		s.sendRoomLobbyNotify(sess, roomID, binding, false, "")
	}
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

	// 若该房间启用了赛前/赛后准备流程（好友建房 PVP），入座逻辑在 Gateway 准备态管理，
	// 直到双方均点击「准备」后才向 C++ 战斗服开局计时。
	if existingBinding := s.getRoomBinding(roomID); existingBinding != nil && existingBinding.requireReady {
		if existingBinding.phase == RoomPhaseWaiting {
			if sess.UID() == existingBinding.redUID || sess.UID() == existingBinding.blackUID {
				snap, snapErr := s.battle.GetSnapshot(ctx, roomID, sess.UID())
				if snapErr != nil || snap == nil {
					s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "room not found")
					return nil
				}
				s.applyLobbyGuestToSnapshot(snap, existingBinding)
				s.attachSnapshotSkins(ctx, snap)
				frame, mErr := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", sanitizeSnapshotForViewer(snap, sess.UID()))
				if mErr != nil {
					return mErr
				}
				_ = sess.Send(frame)
				s.sendRoomChatHistory(sess, roomID)
				s.sendRoomLobbyNotify(sess, roomID, existingBinding, false, "")
				return nil
			}
			if existingBinding.blackUID != 0 {
				s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "房间已满")
				return nil
			}
			guestUser := s.users.EnsureUser(sess.UID(), sess.Nickname())
			var updated *roomBinding
			s.roomMu.Lock()
			cur, ok := s.rooms[roomID]
			if !ok || cur == nil || cur.phase != RoomPhaseWaiting {
				s.roomMu.Unlock()
				s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "room not found")
				return nil
			}
			if cur.blackUID != 0 && cur.blackUID != sess.UID() {
				s.roomMu.Unlock()
				s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "房间已满")
				return nil
			}
			cur.blackUID = sess.UID()
			cur.blackNickname = sess.Nickname()
			cur.blackELO = guestUser.ELO
			cur.blackReady = false
			s.uidRoom[sess.UID()] = roomID
			cp := *cur
			updated = &cp
			s.roomMu.Unlock()

			s.matchPool.Cancel(sess.UID())
			snap, snapErr := s.battle.GetSnapshot(ctx, roomID, sess.UID())
			if snapErr != nil || snap == nil {
				s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "room not found")
				return nil
			}
			s.applyLobbyGuestToSnapshot(snap, updated)
			s.attachSnapshotSkins(ctx, snap)
			s.broadcastRoomSnapshotForRoom(ctx, roomID, sess.UID(), seq, snap)
			s.sendRoomChatHistory(sess, roomID)
			s.broadcastRoomLobbyNotify(roomID, updated, false, "")
			return nil
		}
		if existingBinding.phase == RoomPhasePostGame {
			if sess.UID() != existingBinding.redUID && sess.UID() != existingBinding.blackUID {
				s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "房间已满")
				return nil
			}
			snap, snapErr := s.battle.GetSnapshot(ctx, roomID, sess.UID())
			if (snapErr != nil || snap == nil) && existingBinding.postGameSnap != nil {
				snap = existingBinding.postGameSnap
				snapErr = nil
			}
			if snapErr != nil || snap == nil {
				s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "room not found")
				return nil
			}
			s.attachSnapshotSkins(ctx, snap)
			frame, mErr := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", sanitizeSnapshotForViewer(snap, sess.UID()))
			if mErr != nil {
				return mErr
			}
			_ = sess.Send(frame)
			s.sendRoomChatHistory(sess, roomID)
			s.sendRoomLobbyNotify(sess, roomID, existingBinding, false, "")
			return nil
		}
	}

	snap, err := s.battle.JoinRoom(ctx, roomID, sess.UID(), sess.Nickname())
	if err != nil {
		// 若该玩家本就在进行中/等待中的房间内，允许以重连方式拉取最新快照；
		// 但绝不复活已结束（RoomStateFinished）的僵尸房间。
		if existing, snapErr := s.battle.GetSnapshot(ctx, roomID, sess.UID()); snapErr == nil && existing != nil &&
			existing.State != rpc.RoomStateFinished &&
			(existing.RedPlayer.UID == sess.UID() || existing.BlackPlayer.UID == sess.UID()) {
			_ = s.battle.UpdatePresence(ctx, roomID, sess.UID(), true)
			s.ensureRoomRuntime(existing)
			s.updateRoomPlayers(roomID, existing.MatchID, existing.RedPlayer.UID, existing.BlackPlayer.UID)
			s.notifyPeerPresence(roomID, sess.UID(), true)
			s.attachSnapshotSkins(ctx, existing)
			frame, mErr := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", sanitizeSnapshotForViewer(existing, sess.UID()))
			if mErr != nil {
				return mErr
			}
			_ = sess.Send(frame)
			s.sendRoomChatHistory(sess, roomID)
			if b := s.getRoomBinding(roomID); b != nil && b.requireReady {
				s.sendRoomLobbyNotify(sess, roomID, b, false, "")
			}
			return nil
		}
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "房间不存在或已关闭")
		return nil
	}

	s.matchPool.Cancel(sess.UID())
	s.updateRoomPlayers(roomID, snap.MatchID, snap.RedPlayer.UID, snap.BlackPlayer.UID)
	if snap.State == rpc.RoomStatePlaying {
		s.startReplayForRoom(roomID, snap)
	}
	s.attachSnapshotSkins(ctx, snap)
	s.broadcastRoomSnapshotForRoom(ctx, roomID, sess.UID(), seq, snap)
	s.sendRoomChatHistory(sess, roomID)
	return nil
}

func (s *Server) handleRoomConfig(_ context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrUnauthorized, "please login first")
		return nil
	}
	var req RoomConfigReq
	if err := json.Unmarshal(payload, &req); err != nil {
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrInvalidParam, "invalid room config payload")
		return nil
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrRoomNotFound, "not in any active room")
		return nil
	}

	totalMs, stepMs, err := normalizeRoomTimeControl(req.TotalTimeoutMs, req.StepTimeoutMs)
	if err != nil {
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrInvalidParam, err.Error())
		return nil
	}

	var updated *roomBinding
	var errCode int32
	var errMsg string
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	switch {
	case !ok || cur == nil || !cur.requireReady:
		errCode, errMsg = ErrRoomNotFound, "room not found"
	case cur.hostUID != sess.UID():
		errCode, errMsg = ErrUnauthorized, "仅房主可修改局时和步时"
	case !cur.isInteractiveLobbyPhase():
		errCode, errMsg = ErrInvalidParam, "对局进行中无法修改时间设置"
	default:
		cur.totalTimeoutMs = totalMs
		cur.stepTimeoutMs = stepMs
		cur.redReady = false
		cur.blackReady = false
		cp := *cur
		updated = &cp
	}
	s.roomMu.Unlock()

	if errCode != 0 {
		s.sendError(sess, CmdRoomLobbyNotify, seq, errCode, errMsg)
		return nil
	}
	s.broadcastRoomLobbyNotify(roomID, updated, true, "房主已调整局时/步时，请重新准备")
	return nil
}

func (s *Server) handleRoomReady(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrInternal, "battle backend unavailable")
		return nil
	}
	var req RoomReadyReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdRoomLobbyNotify, seq, ErrInvalidParam, "invalid room ready payload")
			return nil
		}
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrRoomNotFound, "not in any active room")
		return nil
	}

	var (
		updated     *roomBinding
		shouldStart bool
		wasPostGame bool
		errCode     int32
		errMsg      string
	)
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	switch {
	case !ok || cur == nil || !cur.requireReady:
		errCode, errMsg = ErrRoomNotFound, "room not found"
	case !cur.isInteractiveLobbyPhase():
		errCode, errMsg = ErrInvalidParam, "对局已开始"
	case sess.UID() != cur.redUID && sess.UID() != cur.blackUID:
		errCode, errMsg = ErrUnauthorized, "not a member of the room"
	default:
		if sess.UID() == cur.redUID {
			cur.redReady = req.Ready
		} else {
			cur.blackReady = req.Ready
		}
		if cur.redUID > 0 && cur.blackUID > 0 && cur.redReady && cur.blackReady {
			shouldStart = true
			wasPostGame = cur.phase == RoomPhasePostGame
			if wasPostGame {
				// 再来一局交换先后手，保证双方公平轮流执红。
				cur.redUID, cur.blackUID = cur.blackUID, cur.redUID
				cur.redNickname, cur.blackNickname = cur.blackNickname, cur.redNickname
				cur.redELO, cur.blackELO = cur.blackELO, cur.redELO
			}
			cur.transitionToPlaying()
			if wasPostGame {
				cur.roundNum++
			}
		}
		cp := *cur
		updated = &cp
	}
	s.roomMu.Unlock()

	if errCode != 0 {
		s.sendError(sess, CmdRoomLobbyNotify, seq, errCode, errMsg)
		return nil
	}

	if !shouldStart {
		s.broadcastRoomLobbyNotify(roomID, updated, false, "")
		return nil
	}

	// 双方均已准备：按房间最新局时/步时向 C++ 战斗服开局。
	matchID := fmt.Sprintf("M-%s-%d", roomID, time.Now().UnixNano())
	snap, err := s.battle.CreateRoom(ctx, rpc.CreateRoomParams{
		RoomID:         roomID,
		MatchID:        matchID,
		Mode:           updated.mode,
		RedUID:         updated.redUID,
		RedNickname:    updated.redNickname,
		BlackUID:       updated.blackUID,
		BlackNickname:  updated.blackNickname,
		StepTimeoutMs:  updated.stepTimeoutMs,
		TotalTimeoutMs: updated.totalTimeoutMs,
	})
	if err != nil {
		// 开局失败时回滚回等待态。
		s.roomMu.Lock()
		if cur, ok := s.rooms[roomID]; ok && cur != nil {
			if wasPostGame {
				cur.redUID, cur.blackUID = cur.blackUID, cur.redUID
				cur.redNickname, cur.blackNickname = cur.blackNickname, cur.redNickname
				cur.redELO, cur.blackELO = cur.blackELO, cur.redELO
				if cur.roundNum > 1 {
					cur.roundNum--
				}
				cur.transitionToPostGame()
			} else {
				cur.transitionToWaiting()
			}
		}
		s.roomMu.Unlock()
		s.sendError(sess, CmdRoomLobbyNotify, seq, ErrInternal, err.Error())
		return nil
	}

	s.roomMu.Lock()
	if cur, ok := s.rooms[roomID]; ok && cur != nil {
		cur.matchID = snap.MatchID
		cur.postGameSnap = nil
		cur.pendingDrawUID = 0
		cur.pendingUndoUID = 0
		cur.pendingUndoSteps = 0
		cp := *cur
		updated = &cp
	}
	s.roomMu.Unlock()

	if snap.State == rpc.RoomStatePlaying {
		s.startReplayForRoom(roomID, snap)
	}
	s.attachSnapshotSkins(ctx, snap)
	s.broadcastRoomSnapshotForRoom(ctx, roomID, sess.UID(), seq, snap)
	s.broadcastRoomLobbyNotify(roomID, updated, false, "")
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
	binding := s.getRoomBinding(roomID)
	if (err != nil || snap == nil) && binding != nil && binding.phase == RoomPhasePostGame && binding.postGameSnap != nil {
		snap = binding.postGameSnap
		err = nil
	}
	if err != nil {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, err.Error())
		return nil
	}
	s.ensureRoomRuntime(snap)
	binding = s.getRoomBinding(roomID)
	if binding != nil && binding.requireReady && binding.phase == RoomPhaseWaiting {
		s.applyLobbyGuestToSnapshot(snap, binding)
	}
	s.attachSnapshotSkins(ctx, snap)
	frame, err := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", sanitizeSnapshotForViewer(snap, sess.UID()))
	if err != nil {
		return err
	}
	_ = sess.Send(frame)
	s.sendRoomChatHistory(sess, roomID)
	if binding != nil && binding.requireReady {
		s.sendRoomLobbyNotify(sess, roomID, binding, false, "")
	}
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
	if binding := s.getRoomBinding(roomID); binding != nil && binding.phase != RoomPhasePlaying {
		s.sendError(sess, CmdMoveBroadcast, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}
	move := rpc.Move{From: req.From, To: req.To}

	moveStart := time.Now()
	outcome, err := s.battle.SubmitMove(ctx, roomID, sess.UID(), move)
	var moveMode rpc.GameMode
	if outcome != nil && outcome.Snapshot != nil {
		moveMode = outcome.Snapshot.Mode
	}
	s.observeMoveMetric(roomID, moveMode, time.Since(moveStart), err == nil)
	if err != nil {
		s.sendError(sess, CmdMoveBroadcast, seq, ErrIllegalMove, err.Error())
		return nil
	}

	s.roomMu.Lock()
	if cur, ok := s.rooms[roomID]; ok && cur != nil {
		if sess.UID() == cur.redUID {
			cur.redUndoUsedThisTurn = false
			cur.redDrawUsedThisTurn = false
		} else if sess.UID() == cur.blackUID {
			cur.blackUndoUsedThisTurn = false
			cur.blackDrawUsedThisTurn = false
		}
	}
	s.roomMu.Unlock()
	s.clearPendingPvPRequests(roomID)

	if outcome.Snapshot != nil {
		s.ensureRoomRuntime(outcome.Snapshot)
		s.updateRoomPlayers(roomID, outcome.Snapshot.MatchID, outcome.Snapshot.RedPlayer.UID, outcome.Snapshot.BlackPlayer.UID)
		s.attachSnapshotSkins(ctx, outcome.Snapshot)
	}
	s.recordReplayMove(roomID, sess.UID(), s.sideOfPlayer(roomID, sess.UID(), outcome.Snapshot), move, outcome)
	s.broadcastMoveOutcome(ctx, roomID, sess.UID(), seq, move, outcome)

	if outcome.GameOver {
		redUID, blackUID := s.playersOfRoom(roomID)
		matchID := ""
		if outcome.Snapshot != nil {
			matchID = outcome.Snapshot.MatchID
			if redUID == 0 {
				redUID = outcome.Snapshot.RedPlayer.UID
			}
			if blackUID == 0 {
				blackUID = outcome.Snapshot.BlackPlayer.UID
			}
		}
		s.emitGameOver(rpc.GameOverInfo{
			RoomID:   roomID,
			MatchID:  matchID,
			RedUID:   redUID,
			BlackUID: blackUID,
			Winner:   outcome.Winner,
			Reason:   outcome.Reason,
		})
		return nil
	}

	// 若本房间挂载了兜底 Bot，唤醒其落子。
	s.notifyBotTurn(roomID)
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

func (s *Server) handleUndo(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInternal, "battle backend unavailable")
		return nil
	}

	var req UndoReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "invalid undo payload")
			return nil
		}
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "room_id is required")
		return nil
	}

	binding := s.getRoomBinding(roomID)
	if binding == nil {
		if snap, snapErr := s.battle.GetSnapshot(ctx, roomID, sess.UID()); snapErr == nil && snap != nil {
			s.ensureRoomRuntime(snap)
			binding = s.getRoomBinding(roomID)
		}
	}
	if binding == nil {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	if sess.UID() != binding.redUID && sess.UID() != binding.blackUID {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrUnauthorized, "player not in room")
		return nil
	}
	if !binding.isPvE {
		return s.handlePvPUndoRequest(ctx, sess, seq, roomID, binding)
	}
	if binding.aiDifficulty != rpc.AIDifficultyEasy {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "进阶与大师难度不支持悔棋")
		return nil
	}

	unlockBot := s.beginBotUndo(roomID)
	defer unlockBot()

	beforeSnap, err := s.battle.GetSnapshot(ctx, roomID, sess.UID())
	if err != nil || beforeSnap == nil {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	if beforeSnap.State != rpc.RoomStatePlaying {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}
	if beforeSnap.MoveCount <= 0 {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, "no moves to undo")
		return nil
	}

	humanSide := s.sideOfPlayer(roomID, sess.UID(), beforeSnap)
	var steps int32
	if beforeSnap.CurrentTurn != humanSide {
		steps = 1
	} else if beforeSnap.MoveCount == 1 {
		steps = 1
	} else {
		steps = 2
	}

	afterSnap, err := s.battle.UndoMove(ctx, roomID, sess.UID(), steps)
	if err != nil {
		s.sendError(sess, CmdRoomSnapshotNotify, seq, ErrInvalidParam, err.Error())
		return nil
	}

	s.roomMu.Lock()
	if cur, ok := s.rooms[roomID]; ok && cur != nil {
		cur.undoUsed = true
	}
	s.roomMu.Unlock()

	undone := int(beforeSnap.MoveCount - afterSnap.MoveCount)
	if undone < 0 {
		undone = int(steps)
	}
	s.undoReplayMoves(roomID, undone, afterSnap)
	s.attachSnapshotSkins(ctx, afterSnap)
	s.broadcastRoomSnapshotForRoom(ctx, roomID, sess.UID(), seq, afterSnap)
	if afterSnap != nil && afterSnap.State == rpc.RoomStatePlaying && afterSnap.CurrentTurn != humanSide {
		s.notifyBotTurn(roomID)
	}
	return nil
}

func (s *Server) handleHint(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdHintResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdHintResp, seq, ErrInternal, "battle backend unavailable")
		return nil
	}

	var req HintReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdHintResp, seq, ErrInvalidParam, "invalid hint payload")
			return nil
		}
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdHintResp, seq, ErrRoomNotFound, "room_id is required")
		return nil
	}

	snap, err := s.battle.GetSnapshot(ctx, roomID, sess.UID())
	if err != nil || snap == nil {
		s.sendError(sess, CmdHintResp, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	// Defense-in-depth: strictly pass viewer-sanitized Fog-of-War snapshot to AI.
	sanitized := sanitizeSnapshotForViewer(snap, sess.UID())
	if sanitized.State != rpc.RoomStatePlaying {
		s.sendError(sess, CmdHintResp, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}

	playerSide := s.sideOfPlayer(roomID, sess.UID(), sanitized)
	if playerSide == rpc.SideNone {
		s.sendError(sess, CmdHintResp, seq, ErrUnauthorized, "player not in room")
		return nil
	}
	if sanitized.CurrentTurn != playerSide {
		s.sendError(sess, CmdHintResp, seq, ErrNotYourTurn, "not your turn")
		return nil
	}

	uid := sess.UID()
	moveCount := sanitized.MoveCount
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()

		var (
			bestMove rpc.Move
			winrate  = 0.5
			found    bool
		)
		if s.ai != nil {
			budgetMs := int32(1000)
			if s.aiTimeBudgetMs > 0 && s.aiTimeBudgetMs < budgetMs {
				budgetMs = s.aiTimeBudgetMs
			}
			aiTimeout := time.Duration(budgetMs)*time.Millisecond + 3*time.Second
			aiCtx, aiCancel := context.WithTimeout(s.ctx, aiTimeout)
			aiRes, aiErr := s.ai.ComputeAIMove(aiCtx, rpc.AIMoveRequest{
				RoomID:        roomID,
				Snapshot:      sanitized,
				AISide:        playerSide,
				Difficulty:    rpc.AIDifficultyMedium,
				TimeBudgetMs:  budgetMs,
				WorkerThreads: 2,
			})
			aiCancel()
			if aiErr == nil && aiRes != nil {
				bestMove = aiRes.BestMove
				if aiRes.WinrateEstimate >= 0 && aiRes.WinrateEstimate <= 1 {
					winrate = float64(aiRes.WinrateEstimate)
				}
				found = true
			}
		}

		if s.ctx.Err() != nil || s.roomOfUID(uid) != roomID {
			return
		}

		if !found {
			candidates := generateBotCandidateMoves(sanitized, playerSide)
			if len(candidates) == 0 {
				s.sendError(sess, CmdHintResp, seq, ErrIllegalMove, "no legal hint move available")
				return
			}
			bestMove = candidates[0]
		}

		if s.ctx.Err() != nil || s.roomOfUID(uid) != roomID {
			return
		}

		frame, mErr := MarshalEnvelope(CmdHintResp, seq, ErrOK, "", HintResp{
			RoomID:          roomID,
			MoveCount:       moveCount,
			From:            bestMove.From,
			To:              bestMove.To,
			WinrateEstimate: winrate,
		})
		if mErr != nil {
			return
		}
		_ = sess.Send(frame)
	}()
	return nil
}

const (
	drawOfferCooldown       = 5 * time.Second
	aiAcceptDrawMaxWinrate  = 0.52
	drawEvalDefaultBudgetMs = int32(800)
)

func (s *Server) handleDrawOffer(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrInternal, "battle backend unavailable")
		return nil
	}

	var req DrawOfferReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdDrawOfferResp, seq, ErrInvalidParam, "invalid draw offer payload")
			return nil
		}
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrRoomNotFound, "room_id is required")
		return nil
	}

	uid := sess.UID()
	if s.getRoomBinding(roomID) == nil {
		if snap, snapErr := s.battle.GetSnapshot(ctx, roomID, uid); snapErr == nil && snap != nil {
			s.ensureRoomRuntime(snap)
		}
	}
	var (
		binding     roomBinding
		cooldownHit bool
	)
	s.roomMu.Lock()
	b, ok := s.rooms[roomID]
	if !ok || b == nil {
		s.roomMu.Unlock()
		s.sendError(sess, CmdDrawOfferResp, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	if uid != b.redUID && uid != b.blackUID {
		s.roomMu.Unlock()
		s.sendError(sess, CmdDrawOfferResp, seq, ErrUnauthorized, "player not in room")
		return nil
	}
	if !b.isPvE {
		s.roomMu.Unlock()
		return s.handlePvPDrawOffer(ctx, sess, seq, roomID)
	}
	if b.drawOfferPending || (!b.lastDrawOfferAt.IsZero() && time.Since(b.lastDrawOfferAt) < drawOfferCooldown) {
		cooldownHit = true
	} else {
		b.drawOfferPending = true
		b.lastDrawOfferAt = time.Now()
		binding = *b
	}
	s.roomMu.Unlock()

	if cooldownHit {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrInvalidParam, "求和过于频繁，请稍后再试")
		return nil
	}

	clearPending := func() {
		s.roomMu.Lock()
		if cur, exists := s.rooms[roomID]; exists && cur != nil {
			cur.drawOfferPending = false
		}
		s.roomMu.Unlock()
	}

	aiUID := binding.blackUID
	aiSide := rpc.SideBlack
	if binding.redUID < 0 {
		aiUID = binding.redUID
		aiSide = rpc.SideRed
	}

	snap, err := s.battle.GetSnapshot(ctx, roomID, aiUID)
	if err != nil || snap == nil {
		clearPending()
		s.sendError(sess, CmdDrawOfferResp, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	// Strictly pass AI-perspective Fog-of-War sanitized snapshot.
	sanitized := sanitizeSnapshotForViewer(snap, aiUID)
	if sanitized.State != rpc.RoomStatePlaying {
		clearPending()
		s.sendError(sess, CmdDrawOfferResp, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer clearPending()

		aiWinrate := 0.5
		if s.ai != nil {
			budgetMs := drawEvalDefaultBudgetMs
			if s.aiTimeBudgetMs > 0 && s.aiTimeBudgetMs < budgetMs {
				budgetMs = s.aiTimeBudgetMs
			}
			aiTimeout := time.Duration(budgetMs)*time.Millisecond + 3*time.Second
			aiCtx, aiCancel := context.WithTimeout(s.ctx, aiTimeout)
			aiRes, aiErr := s.ai.ComputeAIMove(aiCtx, rpc.AIMoveRequest{
				RoomID:        roomID,
				Snapshot:      sanitized,
				AISide:        aiSide,
				Difficulty:    binding.aiDifficulty,
				TimeBudgetMs:  budgetMs,
				WorkerThreads: 2,
			})
			aiCancel()
			if aiErr == nil && aiRes != nil && aiRes.WinrateEstimate >= 0 && aiRes.WinrateEstimate <= 1 {
				aiWinrate = float64(aiRes.WinrateEstimate)
			}
		}

		if s.ctx.Err() != nil || s.roomOfUID(uid) != roomID || s.getRoomBinding(roomID) == nil {
			return
		}

		if aiWinrate <= aiAcceptDrawMaxWinrate {
			s.stopBotForRoom(roomID)
			cur := s.getRoomBinding(roomID)
			if s.ctx.Err() != nil || s.roomOfUID(uid) != roomID || cur == nil || cur.matchID != binding.matchID {
				return
			}
			if frame, mErr := MarshalEnvelope(CmdDrawOfferResp, seq, ErrOK, "", DrawOfferResp{
				RoomID:   roomID,
				Accepted: true,
				Message:  "AI 同意和棋",
			}); mErr == nil {
				_ = sess.Send(frame)
			}
			s.emitGameOver(rpc.GameOverInfo{
				RoomID:   roomID,
				MatchID:  binding.matchID,
				RedUID:   binding.redUID,
				BlackUID: binding.blackUID,
				Winner:   rpc.SideNone,
				Reason:   rpc.GameOverDrawAgreed,
			})
			return
		}

		if frame, mErr := MarshalEnvelope(CmdDrawOfferResp, seq, ErrOK, "", DrawOfferResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "AI 评估当前占优，婉拒了你的和棋请求",
		}); mErr == nil {
			_ = sess.Send(frame)
		}
	}()
	return nil
}

func (s *Server) clearPendingPvPRequests(roomID string) {
	if roomID == "" {
		return
	}
	var drawPeer, undoPeer int64
	s.roomMu.Lock()
	if cur, ok := s.rooms[roomID]; ok && cur != nil {
		if cur.pendingDrawUID > 0 {
			if cur.pendingDrawUID == cur.redUID {
				drawPeer = cur.blackUID
			} else if cur.pendingDrawUID == cur.blackUID {
				drawPeer = cur.redUID
			}
			cur.pendingDrawUID = 0
		}
		if cur.pendingUndoUID > 0 {
			if cur.pendingUndoUID == cur.redUID {
				undoPeer = cur.blackUID
			} else if cur.pendingUndoUID == cur.blackUID {
				undoPeer = cur.redUID
			}
			cur.stopPendingUndoTimerLocked()
			cur.pendingUndoUID = 0
			cur.pendingUndoSteps = 0
		}
	}
	s.roomMu.Unlock()

	if drawPeer > 0 {
		if frame, err := MarshalEnvelope(CmdDrawOfferNotify, 0, ErrOK, "", DrawOfferNotify{
			RoomID: roomID,
			Active: false,
		}); err == nil {
			s.hub.SendTo(drawPeer, frame)
		}
	}
	if undoPeer > 0 {
		if frame, err := MarshalEnvelope(CmdUndoOfferNotify, 0, ErrOK, "", UndoOfferNotify{
			RoomID: roomID,
			Active: false,
		}); err == nil {
			s.hub.SendTo(undoPeer, frame)
		}
	}
}

func (s *Server) clearPendingPvPRequestsOnDisconnect(roomID string, disconnectedUID int64) {
	if roomID == "" || disconnectedUID <= 0 {
		return
	}
	var (
		drawRequester int64
		drawPeer      int64
		undoRequester int64
		undoPeer      int64
	)
	s.roomMu.Lock()
	if cur, ok := s.rooms[roomID]; ok && cur != nil {
		if cur.pendingDrawUID > 0 {
			drawRequester = cur.pendingDrawUID
			if cur.pendingDrawUID == cur.redUID {
				drawPeer = cur.blackUID
			} else if cur.pendingDrawUID == cur.blackUID {
				drawPeer = cur.redUID
			}
			cur.pendingDrawUID = 0
		}
		if cur.pendingUndoUID > 0 {
			undoRequester = cur.pendingUndoUID
			if cur.pendingUndoUID == cur.redUID {
				undoPeer = cur.blackUID
			} else if cur.pendingUndoUID == cur.blackUID {
				undoPeer = cur.redUID
			}
			cur.stopPendingUndoTimerLocked()
			cur.pendingUndoUID = 0
			cur.pendingUndoSteps = 0
		}
	}
	s.roomMu.Unlock()

	if drawPeer > 0 && drawPeer != disconnectedUID {
		if frame, err := MarshalEnvelope(CmdDrawOfferNotify, 0, ErrOK, "", DrawOfferNotify{
			RoomID: roomID,
			Active: false,
		}); err == nil {
			s.hub.SendTo(drawPeer, frame)
		}
	}
	if drawRequester > 0 && drawRequester != disconnectedUID {
		if frame, err := MarshalEnvelope(CmdDrawOfferResp, 0, ErrOK, "", DrawOfferResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "对手已掉线，和棋请求已取消",
		}); err == nil {
			s.hub.SendTo(drawRequester, frame)
		}
	}
	if undoPeer > 0 && undoPeer != disconnectedUID {
		if frame, err := MarshalEnvelope(CmdUndoOfferNotify, 0, ErrOK, "", UndoOfferNotify{
			RoomID: roomID,
			Active: false,
		}); err == nil {
			s.hub.SendTo(undoPeer, frame)
		}
	}
	if undoRequester > 0 && undoRequester != disconnectedUID {
		if frame, err := MarshalEnvelope(CmdUndoResp, 0, ErrOK, "", UndoResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "对手已掉线，悔棋请求已取消",
		}); err == nil {
			s.hub.SendTo(undoRequester, frame)
		}
	}
}

func (s *Server) handlePvPUndoRequest(ctx context.Context, sess Session, seq uint64, roomID string, binding *roomBinding) error {
	if binding.phase != RoomPhasePlaying {
		s.sendError(sess, CmdUndoResp, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}
	beforeSnap, err := s.battle.GetSnapshot(ctx, roomID, sess.UID())
	if err != nil || beforeSnap == nil {
		s.sendError(sess, CmdUndoResp, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	if beforeSnap.State != rpc.RoomStatePlaying {
		s.sendError(sess, CmdUndoResp, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}

	mySide := s.sideOfPlayer(roomID, sess.UID(), beforeSnap)
	if beforeSnap.CurrentTurn != mySide {
		s.sendError(sess, CmdUndoResp, seq, ErrInvalidParam, "仅轮到您行棋时可请求悔棋")
		return nil
	}
	const steps int32 = 2
	if beforeSnap.MoveCount < steps {
		s.sendError(sess, CmdUndoResp, seq, ErrInvalidParam, "当前无可悔之棋")
		return nil
	}

	timeout := s.undoOfferTimeout
	if timeout <= 0 {
		timeout = defaultUndoOfferTimeout
	}
	timeoutSec := int32(math.Ceil(timeout.Seconds()))
	if timeoutSec < 1 {
		timeoutSec = 1
	}

	var (
		peerUID     int64
		fromNick    string
		expiresAtMs int64
		errMsg      string
	)
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	if !ok || cur == nil || cur.phase != RoomPhasePlaying {
		errMsg = "当前对局未在进行中"
	} else if cur.pendingUndoUID != 0 {
		if cur.pendingUndoUID == sess.UID() {
			errMsg = "已发送悔棋请求，请等待对手回应"
		} else {
			errMsg = "对手已发起悔棋请求，请直接回应"
		}
	} else if (sess.UID() == cur.redUID && cur.redUndoUsedThisTurn) || (sess.UID() == cur.blackUID && cur.blackUndoUsedThisTurn) {
		errMsg = "本回合已请求过悔棋，请先落子后再试"
	} else {
		cur.stopPendingUndoTimerLocked()
		cur.pendingUndoUID = sess.UID()
		cur.pendingUndoSteps = steps
		cur.pendingUndoReqID++
		reqID := cur.pendingUndoReqID
		if sess.UID() == cur.redUID {
			cur.redUndoUsedThisTurn = true
			peerUID = cur.blackUID
			fromNick = cur.redNickname
		} else {
			cur.blackUndoUsedThisTurn = true
			peerUID = cur.redUID
			fromNick = cur.blackNickname
		}
		expiresAtMs = time.Now().Add(timeout).UnixMilli()
		cur.pendingUndoTimer = time.AfterFunc(timeout, func() {
			s.onUndoOfferTimeout(roomID, reqID)
		})
	}
	s.roomMu.Unlock()

	if errMsg != "" {
		s.sendError(sess, CmdUndoResp, seq, ErrInvalidParam, errMsg)
		return nil
	}
	if fromNick == "" {
		fromNick = sess.Nickname()
	}

	if respFrame, mErr := MarshalEnvelope(CmdUndoResp, seq, ErrOK, "", UndoResp{
		RoomID:      roomID,
		Pending:     true,
		Message:     "已向对手发送悔棋请求，等待对方回应",
		TimeoutSec:  timeoutSec,
		ExpiresAtMs: expiresAtMs,
	}); mErr == nil {
		_ = sess.Send(respFrame)
	}
	if peerUID > 0 {
		if notifyFrame, mErr := MarshalEnvelope(CmdUndoOfferNotify, 0, ErrOK, "", UndoOfferNotify{
			RoomID:       roomID,
			FromUID:      sess.UID(),
			FromNickname: fromNick,
			Steps:        steps,
			Active:       true,
			TimeoutSec:   timeoutSec,
			ExpiresAtMs:  expiresAtMs,
		}); mErr == nil {
			s.hub.SendTo(peerUID, notifyFrame)
		}
	}
	return nil
}

func (s *Server) onUndoOfferTimeout(roomID string, reqID uint64) {
	if s.ctx.Err() != nil || roomID == "" || reqID == 0 {
		return
	}
	var (
		requesterUID int64
		peerUID      int64
	)
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	if !ok || cur == nil || cur.phase != RoomPhasePlaying || cur.pendingUndoUID == 0 || cur.pendingUndoReqID != reqID {
		s.roomMu.Unlock()
		return
	}
	requesterUID = cur.pendingUndoUID
	if requesterUID == cur.redUID {
		peerUID = cur.blackUID
	} else if requesterUID == cur.blackUID {
		peerUID = cur.redUID
	}
	cur.pendingUndoUID = 0
	cur.pendingUndoSteps = 0
	cur.pendingUndoTimer = nil
	s.roomMu.Unlock()

	if peerUID > 0 {
		if closeFrame, mErr := MarshalEnvelope(CmdUndoOfferNotify, 0, ErrOK, "", UndoOfferNotify{
			RoomID: roomID,
			Active: false,
		}); mErr == nil {
			s.hub.SendTo(peerUID, closeFrame)
		}
	}
	if requesterUID > 0 {
		if reqFrame, mErr := MarshalEnvelope(CmdUndoResp, 0, ErrOK, "", UndoResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "对手超时未回应，悔棋请求已自动拒绝",
		}); mErr == nil {
			s.hub.SendTo(requesterUID, reqFrame)
		}
	}
}

func (s *Server) handleUndoReply(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdUndoResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdUndoResp, seq, ErrInternal, "battle backend unavailable")
		return nil
	}
	var req UndoReplyReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdUndoResp, seq, ErrInvalidParam, "invalid undo reply payload")
			return nil
		}
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdUndoResp, seq, ErrRoomNotFound, "room_id is required")
		return nil
	}

	var (
		requesterUID int64
		steps        int32
		errCode      int32
		errMsg       string
	)
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	switch {
	case !ok || cur == nil:
		errCode, errMsg = ErrRoomNotFound, "room not found"
	case sess.UID() != cur.redUID && sess.UID() != cur.blackUID:
		errCode, errMsg = ErrUnauthorized, "player not in room"
	case cur.phase != RoomPhasePlaying:
		errCode, errMsg = ErrGameAlreadyOver, "game is not in playing state"
	case cur.pendingUndoUID == 0:
		errCode, errMsg = ErrInvalidParam, "当前没有待处理的悔棋请求"
	case cur.pendingUndoUID == sess.UID():
		errCode, errMsg = ErrInvalidParam, "不能回应自己发起的悔棋请求"
	default:
		requesterUID = cur.pendingUndoUID
		steps = cur.pendingUndoSteps
		cur.stopPendingUndoTimerLocked()
		cur.pendingUndoUID = 0
		cur.pendingUndoSteps = 0
	}
	s.roomMu.Unlock()

	if errCode != 0 {
		s.sendError(sess, CmdUndoResp, seq, errCode, errMsg)
		return nil
	}

	if closeFrame, mErr := MarshalEnvelope(CmdUndoOfferNotify, 0, ErrOK, "", UndoOfferNotify{
		RoomID: roomID,
		Active: false,
	}); mErr == nil {
		_ = sess.Send(closeFrame)
	}

	if !req.Accept {
		if reqFrame, mErr := MarshalEnvelope(CmdUndoResp, 0, ErrOK, "", UndoResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "对手拒绝了悔棋请求",
		}); mErr == nil {
			s.hub.SendTo(requesterUID, reqFrame)
		}
		if selfFrame, mErr := MarshalEnvelope(CmdUndoResp, seq, ErrOK, "", UndoResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "已拒绝悔棋请求",
		}); mErr == nil {
			_ = sess.Send(selfFrame)
		}
		return nil
	}

	notifyRequesterUndoFailed := func() {
		if reqFrame, mErr := MarshalEnvelope(CmdUndoResp, 0, ErrOK, "", UndoResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "悔棋失败",
		}); mErr == nil {
			s.hub.SendTo(requesterUID, reqFrame)
		}
	}

	beforeSnap, err := s.battle.GetSnapshot(ctx, roomID, requesterUID)
	if err != nil || beforeSnap == nil {
		notifyRequesterUndoFailed()
		s.sendError(sess, CmdUndoResp, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	if beforeSnap.State != rpc.RoomStatePlaying {
		notifyRequesterUndoFailed()
		s.sendError(sess, CmdUndoResp, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}

	afterSnap, err := s.battle.UndoMove(ctx, roomID, requesterUID, steps)
	if err != nil {
		notifyRequesterUndoFailed()
		s.sendError(sess, CmdUndoResp, seq, ErrInvalidParam, err.Error())
		return nil
	}

	undone := int(beforeSnap.MoveCount - afterSnap.MoveCount)
	if undone < 0 {
		undone = int(steps)
	}
	s.undoReplayMoves(roomID, undone, afterSnap)
	s.attachSnapshotSkins(ctx, afterSnap)
	s.broadcastRoomSnapshotForRoom(ctx, roomID, 0, 0, afterSnap)

	if reqFrame, mErr := MarshalEnvelope(CmdUndoResp, 0, ErrOK, "", UndoResp{
		RoomID:   roomID,
		Accepted: true,
		Message:  "对方已同意悔棋",
	}); mErr == nil {
		s.hub.SendTo(requesterUID, reqFrame)
	}
	if selfFrame, mErr := MarshalEnvelope(CmdUndoResp, seq, ErrOK, "", UndoResp{
		RoomID:   roomID,
		Accepted: true,
		Message:  "已同意对手悔棋",
	}); mErr == nil {
		_ = sess.Send(selfFrame)
	}
	return nil
}

func (s *Server) handlePvPDrawOffer(ctx context.Context, sess Session, seq uint64, roomID string) error {
	snap, err := s.battle.GetSnapshot(ctx, roomID, sess.UID())
	if err != nil || snap == nil {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrRoomNotFound, "room not found")
		return nil
	}
	if snap.State != rpc.RoomStatePlaying {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrGameAlreadyOver, "game is not in playing state")
		return nil
	}
	mySide := s.sideOfPlayer(roomID, sess.UID(), snap)
	if snap.CurrentTurn != mySide {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrInvalidParam, "仅轮到您行棋时可请求和棋")
		return nil
	}

	var (
		peerUID  int64
		fromNick string
		errMsg   string
	)
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	if !ok || cur == nil || cur.phase != RoomPhasePlaying {
		errMsg = "当前对局未在进行中"
	} else if cur.pendingDrawUID != 0 {
		if cur.pendingDrawUID == sess.UID() {
			errMsg = "已发送和棋请求，请等待对手回应"
		} else {
			errMsg = "对手已发起和棋请求，请直接回应"
		}
	} else if (sess.UID() == cur.redUID && cur.redDrawUsedThisTurn) || (sess.UID() == cur.blackUID && cur.blackDrawUsedThisTurn) {
		errMsg = "本回合已请求过和棋，请先落子后再试"
	} else if !cur.lastDrawOfferAt.IsZero() && time.Since(cur.lastDrawOfferAt) < drawOfferCooldown {
		errMsg = "求和过于频繁，请稍后再试"
	} else {
		cur.pendingDrawUID = sess.UID()
		cur.lastDrawOfferAt = time.Now()
		if sess.UID() == cur.redUID {
			cur.redDrawUsedThisTurn = true
			peerUID = cur.blackUID
			fromNick = cur.redNickname
		} else {
			cur.blackDrawUsedThisTurn = true
			peerUID = cur.redUID
			fromNick = cur.blackNickname
		}
	}
	s.roomMu.Unlock()

	if errMsg != "" {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrInvalidParam, errMsg)
		return nil
	}
	if fromNick == "" {
		fromNick = sess.Nickname()
	}

	if respFrame, mErr := MarshalEnvelope(CmdDrawOfferResp, seq, ErrOK, "", DrawOfferResp{
		RoomID:  roomID,
		Pending: true,
		Message: "已向对手发送和棋请求，等待对方回应",
	}); mErr == nil {
		_ = sess.Send(respFrame)
	}
	if peerUID > 0 {
		if notifyFrame, mErr := MarshalEnvelope(CmdDrawOfferNotify, 0, ErrOK, "", DrawOfferNotify{
			RoomID:       roomID,
			FromUID:      sess.UID(),
			FromNickname: fromNick,
			Active:       true,
		}); mErr == nil {
			s.hub.SendTo(peerUID, notifyFrame)
		}
	}
	return nil
}

func (s *Server) handleDrawReply(ctx context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	if s.battle == nil {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrInternal, "battle backend unavailable")
		return nil
	}
	var req DrawReplyReq
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &req); err != nil {
			s.sendError(sess, CmdDrawOfferResp, seq, ErrInvalidParam, "invalid draw reply payload")
			return nil
		}
	}
	roomID := strings.TrimSpace(req.RoomID)
	if roomID == "" {
		roomID = s.roomOfUID(sess.UID())
	}
	if roomID == "" {
		s.sendError(sess, CmdDrawOfferResp, seq, ErrRoomNotFound, "room_id is required")
		return nil
	}

	var (
		requesterUID int64
		matchID      string
		redUID       int64
		blackUID     int64
		errCode      int32
		errMsg       string
	)
	s.roomMu.Lock()
	cur, ok := s.rooms[roomID]
	switch {
	case !ok || cur == nil:
		errCode, errMsg = ErrRoomNotFound, "room not found"
	case sess.UID() != cur.redUID && sess.UID() != cur.blackUID:
		errCode, errMsg = ErrUnauthorized, "player not in room"
	case cur.phase != RoomPhasePlaying:
		errCode, errMsg = ErrGameAlreadyOver, "game is not in playing state"
	case cur.pendingDrawUID == 0:
		errCode, errMsg = ErrInvalidParam, "当前没有待处理的和棋请求"
	case cur.pendingDrawUID == sess.UID():
		errCode, errMsg = ErrInvalidParam, "不能回应自己发起的和棋请求"
	default:
		requesterUID = cur.pendingDrawUID
		matchID = cur.matchID
		redUID = cur.redUID
		blackUID = cur.blackUID
		cur.pendingDrawUID = 0
	}
	s.roomMu.Unlock()

	if errCode != 0 {
		s.sendError(sess, CmdDrawOfferResp, seq, errCode, errMsg)
		return nil
	}

	if closeFrame, mErr := MarshalEnvelope(CmdDrawOfferNotify, 0, ErrOK, "", DrawOfferNotify{
		RoomID: roomID,
		Active: false,
	}); mErr == nil {
		_ = sess.Send(closeFrame)
	}

	if !req.Accept {
		if reqFrame, mErr := MarshalEnvelope(CmdDrawOfferResp, 0, ErrOK, "", DrawOfferResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "对手拒绝了和棋请求",
		}); mErr == nil {
			s.hub.SendTo(requesterUID, reqFrame)
		}
		if selfFrame, mErr := MarshalEnvelope(CmdDrawOfferResp, seq, ErrOK, "", DrawOfferResp{
			RoomID:   roomID,
			Accepted: false,
			Message:  "已拒绝和棋请求",
		}); mErr == nil {
			_ = sess.Send(selfFrame)
		}
		return nil
	}

	// 保存终局棋盘快照供赛后刷新查看，并立即移除 C++ 房间以停止计时器。
	if finalSnap, snapErr := s.battle.GetSnapshot(ctx, roomID, sess.UID()); snapErr == nil && finalSnap != nil {
		finalSnap.State = rpc.RoomStateFinished
		finalSnap.Winner = rpc.SideNone
		finalSnap.GameOverReason = rpc.GameOverDrawAgreed
		s.roomMu.Lock()
		if cur, exists := s.rooms[roomID]; exists && cur != nil {
			cur.postGameSnap = finalSnap
		}
		s.roomMu.Unlock()
	}
	s.removeBattleRoom(roomID)

	if reqFrame, mErr := MarshalEnvelope(CmdDrawOfferResp, 0, ErrOK, "", DrawOfferResp{
		RoomID:   roomID,
		Accepted: true,
		Message:  "双方同意和棋",
	}); mErr == nil {
		s.hub.SendTo(requesterUID, reqFrame)
	}
	if selfFrame, mErr := MarshalEnvelope(CmdDrawOfferResp, seq, ErrOK, "", DrawOfferResp{
		RoomID:   roomID,
		Accepted: true,
		Message:  "双方同意和棋",
	}); mErr == nil {
		_ = sess.Send(selfFrame)
	}

	s.emitGameOver(rpc.GameOverInfo{
		RoomID:   roomID,
		MatchID:  matchID,
		RedUID:   redUID,
		BlackUID: blackUID,
		Winner:   rpc.SideNone,
		Reason:   rpc.GameOverDrawAgreed,
	})
	return nil
}

const analyzeDefaultBudgetMs = int32(800)

func (s *Server) handleAnalyze(_ context.Context, sess Session, seq uint64, payload []byte) error {
	if sess.UID() == 0 {
		s.sendError(sess, CmdAnalyzeResp, seq, ErrUnauthorized, "please login first")
		return nil
	}
	var req AnalyzeReq
	if err := json.Unmarshal(payload, &req); err != nil {
		s.sendError(sess, CmdAnalyzeResp, seq, ErrInvalidParam, "invalid analyze payload")
		return nil
	}
	if req.CurrentTurn != rpc.SideRed && req.CurrentTurn != rpc.SideBlack {
		s.sendError(sess, CmdAnalyzeResp, seq, ErrInvalidParam, "invalid current_turn")
		return nil
	}
	if len(req.Pieces) == 0 || len(req.Pieces) > 32 {
		s.sendError(sess, CmdAnalyzeResp, seq, ErrInvalidParam, "invalid pieces count")
		return nil
	}

	mode := req.Mode
	if mode == 0 {
		mode = rpc.GameModeJieqi
	}
	// Strictly validate coordinates/side and sanitize pieces so unrevealed pieces are always PieceHidden.
	sanitizedPieces := make([]rpc.VisiblePiece, len(req.Pieces))
	for i, p := range req.Pieces {
		if p.Row < 0 || p.Row > 9 || p.Col < 0 || p.Col > 8 || (p.Side != rpc.SideRed && p.Side != rpc.SideBlack) {
			s.sendError(sess, CmdAnalyzeResp, seq, ErrInvalidParam, "invalid piece coordinate or side")
			return nil
		}
		if p.IsHidden {
			p.Type = rpc.PieceHidden
		}
		sanitizedPieces[i] = p
	}

	uid := sess.UID()
	taskCtx, taskCancel := context.WithCancel(s.ctx)
	s.analyzeMu.Lock()
	if prev, exists := s.analyzeTasks[uid]; exists && prev.cancel != nil {
		prev.cancel()
	}
	s.analyzeNextSeq++
	taskToken := s.analyzeNextSeq
	s.analyzeTasks[uid] = analyzeTask{token: taskToken, cancel: taskCancel}
	s.analyzeMu.Unlock()

	sanitizedSnap := &rpc.RoomSnapshot{
		RoomID:      "REPLAY-ANALYZE",
		State:       rpc.RoomStatePlaying,
		Mode:        mode,
		CurrentTurn: req.CurrentTurn,
		Pieces:      sanitizedPieces,
	}

	reqID := req.RequestID
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer taskCancel()
		defer func() {
			s.analyzeMu.Lock()
			if cur, ok := s.analyzeTasks[uid]; ok && cur.token == taskToken {
				delete(s.analyzeTasks, uid)
			}
			s.analyzeMu.Unlock()
		}()

		var (
			bestMove rpc.Move
			winrate  = 0.5
			found    bool
		)
		if s.ai != nil {
			budgetMs := analyzeDefaultBudgetMs
			if s.aiTimeBudgetMs > 0 && s.aiTimeBudgetMs < budgetMs {
				budgetMs = s.aiTimeBudgetMs
			}
			aiTimeout := time.Duration(budgetMs)*time.Millisecond + 3*time.Second
			aiCtx, aiCancel := context.WithTimeout(taskCtx, aiTimeout)
			aiRes, aiErr := s.ai.ComputeAIMove(aiCtx, rpc.AIMoveRequest{
				RoomID:        "REPLAY-ANALYZE",
				Snapshot:      sanitizedSnap,
				AISide:        req.CurrentTurn,
				Difficulty:    rpc.AIDifficultyMedium,
				TimeBudgetMs:  budgetMs,
				WorkerThreads: 2,
			})
			aiCancel()
			if aiErr == nil && aiRes != nil {
				bestMove = aiRes.BestMove
				if aiRes.WinrateEstimate >= 0 && aiRes.WinrateEstimate <= 1 {
					winrate = float64(aiRes.WinrateEstimate)
				}
				found = true
			}
		}

		if taskCtx.Err() != nil {
			return
		}

		if !found {
			candidates := generateBotCandidateMoves(sanitizedSnap, req.CurrentTurn)
			if len(candidates) == 0 {
				s.sendError(sess, CmdAnalyzeResp, seq, ErrIllegalMove, "no legal move to analyze")
				return
			}
			bestMove = candidates[0]
		}

		frame, mErr := MarshalEnvelope(CmdAnalyzeResp, seq, ErrOK, "", AnalyzeResp{
			RequestID:       reqID,
			From:            bestMove.From,
			To:              bestMove.To,
			WinrateEstimate: winrate,
		})
		if mErr != nil {
			return
		}
		_ = sess.Send(frame)
	}()
	return nil
}

func (s *Server) handleAnalyzeCancel(_ context.Context, sess Session, _ uint64, _ []byte) error {
	if sess.UID() == 0 {
		return nil
	}
	s.cancelAnalyzeForUID(sess.UID())
	return nil
}

func (s *Server) cancelAnalyzeForUID(uid int64) {
	if uid == 0 {
		return
	}
	s.analyzeMu.Lock()
	task, ok := s.analyzeTasks[uid]
	if ok {
		delete(s.analyzeTasks, uid)
	}
	s.analyzeMu.Unlock()
	if ok && task.cancel != nil {
		task.cancel()
	}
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
	s.clearPendingPvPRequests(info.RoomID)
	meta := s.getRoomBinding(info.RoomID)
	if info.MatchID == "" && meta != nil {
		info.MatchID = meta.matchID
	}
	if info.MatchID == "" {
		info.MatchID = info.RoomID
	}
	if info.RedUID == 0 && meta != nil {
		info.RedUID = meta.redUID
	}
	if info.BlackUID == 0 && meta != nil {
		info.BlackUID = meta.blackUID
	}

	redFallbackELO := match.DefaultELO
	blackFallbackELO := match.DefaultELO
	if meta != nil {
		if meta.redELO > 0 {
			redFallbackELO = meta.redELO
		}
		if meta.blackELO > 0 {
			blackFallbackELO = meta.blackELO
		}
	}

	var (
		redDelta      int32
		blackDelta    int32
		redELO        int32
		blackELO      int32
		redPvEStats   *lobby.PvEStats
		blackPvEStats *lobby.PvEStats
		redPvPStats   *lobby.DifficultyRecord
		blackPvPStats *lobby.DifficultyRecord
	)
	if info.MatchID != "" && info.RedUID != 0 && info.BlackUID != 0 && info.RedUID != info.BlackUID {
		settlement, applied, err := s.users.SettleMatch(
			info.MatchID,
			info.RedUID,
			info.BlackUID,
			redFallbackELO,
			blackFallbackELO,
			int32(info.Winner),
		)
		if err == nil {
			if !applied {
				// 该 match_id 已完成结算并推送终局通知，严格幂等跳过重复广播与加减分；
				// 好友 PVP 房（requireReady && !isPvE）终局后需保留赛后房间，绝不误删。
				s.stopBotForRoom(info.RoomID)
				if meta == nil || !meta.requireReady || meta.isPvE {
					s.unbindRoom(info.RoomID)
				}
				return
			}
			redDelta = settlement.RedDelta
			blackDelta = settlement.BlackDelta
			redELO = settlement.RedELO
			blackELO = settlement.BlackELO

			if meta != nil && meta.isPvE {
				diff := int32(meta.aiDifficulty)
				if info.RedUID > 0 {
					outcome := int32(0)
					if info.Winner == rpc.SideRed {
						outcome = 1
					} else if info.Winner == rpc.SideBlack {
						outcome = -1
					}
					if stats, ok := s.users.RecordPvEResult(info.RedUID, diff, outcome); ok {
						cp := stats
						redPvEStats = &cp
					}
				}
				if info.BlackUID > 0 {
					outcome := int32(0)
					if info.Winner == rpc.SideBlack {
						outcome = 1
					} else if info.Winner == rpc.SideRed {
						outcome = -1
					}
					if stats, ok := s.users.RecordPvEResult(info.BlackUID, diff, outcome); ok {
						cp := stats
						blackPvEStats = &cp
					}
				}
			} else if info.RedUID > 0 && info.BlackUID > 0 {
				redOutcome := int32(0)
				blackOutcome := int32(0)
				if info.Winner == rpc.SideRed {
					redOutcome = 1
					blackOutcome = -1
				} else if info.Winner == rpc.SideBlack {
					redOutcome = -1
					blackOutcome = 1
				}
				if stats, ok := s.users.RecordPvPResult(info.RedUID, redOutcome); ok {
					cp := stats
					redPvPStats = &cp
				}
				if stats, ok := s.users.RecordPvPResult(info.BlackUID, blackOutcome); ok {
					cp := stats
					blackPvPStats = &cp
				}
			}

			syncCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			if u, ok := s.users.GetByUID(info.RedUID); ok {
				s.syncUserToLeaderboard(syncCtx, u)
			}
			if u, ok := s.users.GetByUID(info.BlackUID); ok {
				s.syncUserToLeaderboard(syncCtx, u)
			}
			cancel()
		}
	}

	var (
		redPointsReward   int64
		blackPointsReward int64
		redPoints         int64
		blackPoints       int64
		undoPenalty       bool
	)
	// 仅人机对局按难度分级发放积分（PVP 暂不发放人机积分）；使用悔棋的对局积分减半。
	if s.shop != nil && info.MatchID != "" && meta != nil && meta.isPvE {
		rewardCtx, rewardCancel := context.WithTimeout(context.Background(), 2*time.Second)
		rule := pveRewardRule(meta.aiDifficulty)
		if meta.undoUsed {
			rule.WinPoints /= undoPenaltyPointsDivisor
			rule.DrawPoints /= undoPenaltyPointsDivisor
			rule.LossPoints /= undoPenaltyPointsDivisor
			undoPenalty = true
		}
		if reward, rErr := s.shop.RewardMatchWithRule(rewardCtx, info.MatchID, info.RedUID, info.BlackUID, int32(info.Winner), rule); rErr == nil {
			redPointsReward = reward.RedReward
			blackPointsReward = reward.BlackReward
			redPoints = reward.RedTotalPoints
			blackPoints = reward.BlackTotalPoints
		}
		rewardCancel()
	}

	notify := GameOverNotify{
		RoomID:            info.RoomID,
		MatchID:           info.MatchID,
		RedUID:            info.RedUID,
		BlackUID:          info.BlackUID,
		Winner:            info.Winner,
		Reason:            info.Reason,
		RedELODelta:       redDelta,
		BlackELODelta:     blackDelta,
		RedELO:            redELO,
		BlackELO:          blackELO,
		RedPointsReward:   redPointsReward,
		BlackPointsReward: blackPointsReward,
		RedPoints:         redPoints,
		BlackPoints:       blackPoints,
		RedPvEStats:       redPvEStats,
		BlackPvEStats:     blackPvEStats,
		RedPvPStats:       redPvPStats,
		BlackPvPStats:     blackPvPStats,
		UndoPenalty:       undoPenalty,
	}

	frame, err := MarshalEnvelope(CmdGameOverNotify, 0, ErrOK, "", notify)
	if err == nil {
		sent := make(map[int64]struct{}, 2)
		if info.RedUID > 0 {
			s.hub.SendTo(info.RedUID, frame)
			sent[info.RedUID] = struct{}{}
		}
		if info.BlackUID > 0 {
			if _, dup := sent[info.BlackUID]; !dup {
				s.hub.SendTo(info.BlackUID, frame)
				sent[info.BlackUID] = struct{}{}
			}
		}
		redUID, blackUID := s.playersOfRoom(info.RoomID)
		if redUID > 0 {
			if _, dup := sent[redUID]; !dup {
				s.hub.SendTo(redUID, frame)
			}
		}
		if blackUID > 0 {
			if _, dup := sent[blackUID]; !dup {
				s.hub.SendTo(blackUID, frame)
			}
		}
	}

	s.finishReplayForRoom(info, redDelta, blackDelta)
	s.stopBotForRoom(info.RoomID)
	var postGameBinding *roomBinding
	s.roomMu.Lock()
	if cur, ok := s.rooms[info.RoomID]; ok && cur != nil && cur.requireReady && !cur.isPvE {
		cur.transitionToPostGame()
		cp := *cur
		postGameBinding = &cp
	}
	s.roomMu.Unlock()
	if postGameBinding != nil {
		// 好友 PVP 房间终局后保留 6 位房间与聊天记录，进入赛后复盘/再来一局阶段。
		s.broadcastRoomLobbyNotify(info.RoomID, postGameBinding, false, "")
		return
	}
	s.unbindRoom(info.RoomID)
}

func (s *Server) syncUserToLeaderboard(ctx context.Context, u lobby.User) {
	if s.leaderboard == nil || u.UID <= 0 {
		return
	}
	_ = s.leaderboard.Upsert(ctx, lobby.LeaderboardEntry{
		UID:       u.UID,
		Nickname:  u.Nickname,
		ELO:       u.ELO,
		RankTitle: match.RankTitle(u.ELO),
		Wins:      u.Wins,
		Losses:    u.Losses,
	})
}

func (s *Server) isDevAccount(nickname string) bool {
	if len(s.devAccounts) == 0 {
		return false
	}
	_, ok := s.devAccounts[strings.ToLower(strings.TrimSpace(nickname))]
	return ok
}

func (s *Server) humanRecipientsOfRoom(roomID string, snap *rpc.RoomSnapshot) []int64 {
	redUID, blackUID := s.playersOfRoom(roomID)
	if snap != nil {
		if redUID == 0 {
			redUID = snap.RedPlayer.UID
		}
		if blackUID == 0 {
			blackUID = snap.BlackPlayer.UID
		}
	}
	recipients := make([]int64, 0, 2)
	if redUID > 0 {
		recipients = append(recipients, redUID)
	}
	if blackUID > 0 && blackUID != redUID {
		recipients = append(recipients, blackUID)
	}
	return recipients
}

func (s *Server) snapshotForViewer(ctx context.Context, roomID string, viewerUID int64, fallback *rpc.RoomSnapshot) *rpc.RoomSnapshot {
	var snap *rpc.RoomSnapshot
	if s.battle != nil {
		reqCtx := ctx
		if reqCtx == nil || reqCtx.Err() != nil {
			reqCtx = s.ctx
		}
		fetchCtx, cancel := context.WithTimeout(reqCtx, 3*time.Second)
		fetched, err := s.battle.GetSnapshot(fetchCtx, roomID, viewerUID)
		cancel()
		if err == nil && fetched != nil {
			if b := s.getRoomBinding(roomID); b != nil && b.requireReady && b.phase == RoomPhaseWaiting {
				s.applyLobbyGuestToSnapshot(fetched, b)
			}
			s.attachSnapshotSkins(reqCtx, fetched)
			snap = fetched
		}
	}
	if snap == nil {
		snap = fallback
	}
	return sanitizeSnapshotForViewer(snap, viewerUID)
}

// sanitizeSnapshotForViewer enforces asymmetric Jieqi Fog-of-War as a
// defense-in-depth layer:
//   - Unrevealed board pieces are always PieceHidden.
//   - RedCaptured hidden entries are visible only to Red; Black and spectators see PieceHidden.
//   - BlackCaptured hidden entries are visible only to Black; Red and spectators see PieceHidden.
func sanitizeSnapshotForViewer(snap *rpc.RoomSnapshot, viewerUID int64) *rpc.RoomSnapshot {
	if snap == nil {
		return nil
	}
	cp := *snap
	if snap.RedPlayer.Skins != nil {
		skinsCopy := *snap.RedPlayer.Skins
		cp.RedPlayer.Skins = &skinsCopy
	}
	if snap.BlackPlayer.Skins != nil {
		skinsCopy := *snap.BlackPlayer.Skins
		cp.BlackPlayer.Skins = &skinsCopy
	}
	cp.Pieces = make([]rpc.VisiblePiece, len(snap.Pieces))
	for i, p := range snap.Pieces {
		if p.IsHidden {
			p.Type = rpc.PieceHidden
		}
		cp.Pieces[i] = p
	}
	cp.RedCaptured = append([]rpc.PieceType(nil), snap.RedCaptured...)
	cp.RedCapturedHidden = append([]bool(nil), snap.RedCapturedHidden...)
	cp.BlackCaptured = append([]rpc.PieceType(nil), snap.BlackCaptured...)
	cp.BlackCapturedHidden = append([]bool(nil), snap.BlackCapturedHidden...)

	viewerSide := rpc.SideNone
	if viewerUID != 0 && viewerUID == cp.RedPlayer.UID {
		viewerSide = rpc.SideRed
	} else if viewerUID != 0 && viewerUID == cp.BlackPlayer.UID {
		viewerSide = rpc.SideBlack
	}

	if viewerSide != rpc.SideRed {
		for i := range cp.RedCaptured {
			if i < len(cp.RedCapturedHidden) && cp.RedCapturedHidden[i] {
				cp.RedCaptured[i] = rpc.PieceHidden
			}
		}
	}
	if viewerSide != rpc.SideBlack {
		for i := range cp.BlackCaptured {
			if i < len(cp.BlackCapturedHidden) && cp.BlackCapturedHidden[i] {
				cp.BlackCaptured[i] = rpc.PieceHidden
			}
		}
	}
	return &cp
}

func (s *Server) broadcastRoomSnapshotForRoom(ctx context.Context, roomID string, actorUID int64, actorSeq uint64, actorSnap *rpc.RoomSnapshot) {
	recipients := s.humanRecipientsOfRoom(roomID, actorSnap)
	for _, uid := range recipients {
		seq := uint64(0)
		var viewerSnap *rpc.RoomSnapshot
		if uid == actorUID && actorSnap != nil {
			seq = actorSeq
			viewerSnap = sanitizeSnapshotForViewer(actorSnap, uid)
		} else {
			viewerSnap = s.snapshotForViewer(ctx, roomID, uid, actorSnap)
		}
		if viewerSnap == nil {
			continue
		}
		if frame, err := MarshalEnvelope(CmdRoomSnapshotNotify, seq, ErrOK, "", viewerSnap); err == nil {
			s.hub.SendTo(uid, frame)
		}
	}
}

func (s *Server) broadcastMoveOutcome(ctx context.Context, roomID string, actorUID int64, actorSeq uint64, move rpc.Move, outcome *rpc.MoveOutcome) {
	if outcome == nil {
		return
	}
	recipients := s.humanRecipientsOfRoom(roomID, outcome.Snapshot)
	for _, uid := range recipients {
		seq := uint64(0)
		capturedPiece := outcome.CapturedPiece
		var viewerSnap *rpc.RoomSnapshot
		if uid == actorUID {
			seq = actorSeq
			if outcome.Snapshot != nil {
				viewerSnap = sanitizeSnapshotForViewer(outcome.Snapshot, uid)
			} else {
				viewerSnap = s.snapshotForViewer(ctx, roomID, uid, nil)
			}
		} else {
			if outcome.Captured && outcome.CapturedWasHidden {
				capturedPiece = rpc.PieceHidden
			}
			viewerSnap = s.snapshotForViewer(ctx, roomID, uid, outcome.Snapshot)
		}
		bc := MoveBroadcast{
			RoomID:            roomID,
			ActorUID:          actorUID,
			Move:              move,
			Revealed:          outcome.Revealed,
			RevealedPiece:     outcome.RevealedPiece,
			Captured:          outcome.Captured,
			CapturedPiece:     capturedPiece,
			CapturedWasHidden: outcome.CapturedWasHidden,
			IsCheck:           outcome.IsCheck,
			Snapshot:          viewerSnap,
		}
		if frame, err := MarshalEnvelope(CmdMoveBroadcast, seq, ErrOK, "", bc); err == nil {
			s.hub.SendTo(uid, frame)
		}
	}
}

func (s *Server) broadcastToRoom(roomID string, frame []byte) {
	redUID, blackUID := s.playersOfRoom(roomID)
	if redUID > 0 {
		s.hub.SendTo(redUID, frame)
	}
	if blackUID > 0 && blackUID != redUID {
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
	if _, exists := s.rooms[roomID]; exists {
		s.roomMu.Unlock()
		return false
	}
	s.rooms[roomID] = &roomBinding{redUID: redUID, phase: RoomPhaseWaiting}
	roomCount := len(s.rooms)
	s.roomMu.Unlock()
	s.setActiveRoomsMetric(roomCount)
	return true
}

func (s *Server) releaseRoomReservation(roomID string) {
	s.roomMu.Lock()
	delete(s.rooms, roomID)
	delete(s.roomChatHistory, roomID)
	roomCount := len(s.rooms)
	s.roomMu.Unlock()
	s.setActiveRoomsMetric(roomCount)
}

func (s *Server) bindRoom(roomID string, binding *roomBinding) {
	var needSubscribe bool
	s.roomMu.Lock()
	s.rooms[roomID] = binding
	if binding.redUID > 0 {
		s.uidRoom[binding.redUID] = roomID
	}
	if binding.blackUID > 0 {
		s.uidRoom[binding.blackUID] = roomID
	}
	if _, subscribed := s.roomChatCancels[roomID]; !subscribed {
		needSubscribe = true
	}
	roomCount := len(s.rooms)
	s.roomMu.Unlock()
	s.setActiveRoomsMetric(roomCount)

	if needSubscribe {
		if cancelFn, err := s.chat.SubscribeRoom(s.ctx, roomID, s.onRoomChat); err == nil {
			s.roomMu.Lock()
			if _, stillActive := s.rooms[roomID]; stillActive {
				if prev, dup := s.roomChatCancels[roomID]; dup && prev != nil {
					prev()
				}
				s.roomChatCancels[roomID] = cancelFn
			} else {
				cancelFn()
			}
			s.roomMu.Unlock()
		}
	}
}

func (s *Server) updateRoomPlayers(roomID, matchID string, redUID, blackUID int64) {
	var redELO, blackELO int32
	if redUID > 0 {
		if u, ok := s.users.GetByUID(redUID); ok {
			redELO = u.ELO
		}
	}
	if blackUID > 0 {
		if u, ok := s.users.GetByUID(blackUID); ok {
			blackELO = u.ELO
		}
	}

	var existing *roomBinding
	s.roomMu.RLock()
	if cur, ok := s.rooms[roomID]; ok {
		cp := *cur
		existing = &cp
	}
	s.roomMu.RUnlock()

	if existing == nil {
		existing = &roomBinding{phase: RoomPhasePlaying}
	} else if !existing.requireReady {
		existing.phase = RoomPhasePlaying
	}
	if matchID != "" {
		existing.matchID = matchID
	}
	existing.redUID = redUID
	existing.blackUID = blackUID
	if redELO > 0 {
		existing.redELO = redELO
	}
	if blackELO > 0 {
		existing.blackELO = blackELO
	}
	s.bindRoom(roomID, existing)
}

func (s *Server) getRoomBinding(roomID string) *roomBinding {
	s.roomMu.RLock()
	defer s.roomMu.RUnlock()
	if b, ok := s.rooms[roomID]; ok {
		cp := *b
		return &cp
	}
	return nil
}

func (s *Server) unbindRoom(roomID string) {
	var cancelChat func()
	s.roomMu.Lock()
	if b, ok := s.rooms[roomID]; ok {
		b.transitionToClosed()
		if b.redUID > 0 && s.uidRoom[b.redUID] == roomID {
			delete(s.uidRoom, b.redUID)
		}
		if b.blackUID > 0 && s.uidRoom[b.blackUID] == roomID {
			delete(s.uidRoom, b.blackUID)
		}
		delete(s.rooms, roomID)
	}
	if fn, ok := s.roomChatCancels[roomID]; ok {
		cancelChat = fn
		delete(s.roomChatCancels, roomID)
	}
	delete(s.roomChatHistory, roomID)
	roomCount := len(s.rooms)
	s.roomMu.Unlock()
	s.setActiveRoomsMetric(roomCount)

	if cancelChat != nil {
		cancelChat()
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
	if b, ok := s.rooms[roomID]; ok {
		return b.redUID, b.blackUID
	}
	return 0, 0
}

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

// ServeReplays handles REST API requests for listing and downloading structured
// AI-friendly game records:
//   - GET /api/replays?limit=N
//   - GET /api/replays/{match_id}?download=1
func (s *Server) ServeReplays(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.replays == nil {
		http.Error(w, "replay recorder unavailable", http.StatusServiceUnavailable)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	path := strings.TrimPrefix(r.URL.Path, "/api/replays")
	path = strings.TrimPrefix(path, "/")
	if path == "" {
		limit := 50
		if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n > 0 {
				if n > 200 {
					n = 200
				}
				limit = n
			}
		}
		summaries := s.replays.List(limit)
		if summaries == nil {
			summaries = []replay.GameSummary{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"replays": summaries,
		})
		return
	}

	matchID := path
	if err := replay.ValidateMatchID(matchID); err != nil {
		http.Error(w, "invalid match_id", http.StatusBadRequest)
		return
	}
	rec, ok := s.replays.Get(matchID)
	if !ok || rec == nil {
		http.Error(w, "replay not found", http.StatusNotFound)
		return
	}
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="xiangqi-%s.json"`, matchID))
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(rec)
}

func (s *Server) aiEngineLabel() string {
	if s.ai == nil {
		return "builtin-fallback"
	}
	target := strings.ToLower(s.ai.Target())
	switch {
	case strings.HasPrefix(target, "pikafish://"):
		return "pikafish-jieqi"
	case strings.HasPrefix(target, "bridge://"):
		return "cpp-bridge-ai"
	case strings.HasPrefix(target, "mock://"):
		return "mock-ai"
	default:
		return "cpp-grpc-ai"
	}
}

func (s *Server) sideOfPlayer(roomID string, uid int64, snap *rpc.RoomSnapshot) rpc.Side {
	if snap != nil {
		if snap.RedPlayer.UID == uid {
			return rpc.SideRed
		}
		if snap.BlackPlayer.UID == uid {
			return rpc.SideBlack
		}
	}
	redUID, blackUID := s.playersOfRoom(roomID)
	if uid == redUID {
		return rpc.SideRed
	}
	if uid == blackUID {
		return rpc.SideBlack
	}
	return rpc.SideNone
}

func (s *Server) startReplayForRoom(roomID string, snap *rpc.RoomSnapshot) {
	if s.replays == nil || snap == nil {
		return
	}
	nowMs := time.Now().UnixMilli()
	initialFEN := rpc.RoomSnapshotToPikafishFEN(snap, snap.CurrentTurn)
	redAvatar := snap.RedPlayer.AvatarID
	if redAvatar == "" && snap.RedPlayer.UID > 0 {
		redAvatar = s.userAvatarID(snap.RedPlayer.UID)
	}
	blackAvatar := snap.BlackPlayer.AvatarID
	if blackAvatar == "" && snap.BlackPlayer.UID > 0 {
		blackAvatar = s.userAvatarID(snap.BlackPlayer.UID)
	}

	var params replay.StartGameParams
	s.roomMu.Lock()
	b, ok := s.rooms[roomID]
	if !ok || b == nil {
		s.roomMu.Unlock()
		return
	}
	if b.replayStarted {
		s.roomMu.Unlock()
		return
	}
	matchID := b.matchID
	if matchID == "" {
		matchID = snap.MatchID
		b.matchID = matchID
	}
	if matchID == "" {
		s.roomMu.Unlock()
		return
	}
	b.replayStarted = true
	b.lastFEN = initialFEN
	b.lastMoveAtMs = nowMs

	mode := b.mode
	if mode == 0 {
		mode = snap.Mode
	}
	aiEngine := ""
	if b.isPvE || b.blackIsBot {
		aiEngine = s.aiEngineLabel()
	}
	params = replay.StartGameParams{
		MatchID:       matchID,
		RoomID:        roomID,
		Mode:          mode,
		IsPvE:         b.isPvE,
		AIEngine:      aiEngine,
		AIDifficulty:  b.aiDifficulty,
		UnlimitedTime: b.unlimitedTime,
		RedPlayer: replay.PlayerInfo{
			UID:      snap.RedPlayer.UID,
			Nickname: snap.RedPlayer.Nickname,
			ELO:      b.redELO,
			AvatarID: redAvatar,
		},
		BlackPlayer: replay.PlayerInfo{
			UID:      snap.BlackPlayer.UID,
			Nickname: snap.BlackPlayer.Nickname,
			ELO:      b.blackELO,
			AvatarID: blackAvatar,
			IsBot:    b.blackIsBot,
		},
		InitialFEN:  initialFEN,
		StartedAtMs: nowMs,
	}
	s.roomMu.Unlock()

	if err := s.replays.StartGame(params); err != nil {
		s.logger.Warn("replay StartGame failed",
			zap.String("match_id", params.MatchID),
			zap.Error(err),
		)
	}
}

func (s *Server) recordReplayMove(roomID string, actorUID int64, side rpc.Side, move rpc.Move, outcome *rpc.MoveOutcome) {
	if s.replays == nil || outcome == nil {
		return
	}
	nowMs := time.Now().UnixMilli()
	fenAfter := ""
	if outcome.Snapshot != nil {
		fenAfter = rpc.RoomSnapshotToPikafishFEN(outcome.Snapshot, outcome.Snapshot.CurrentTurn)
	}

	var (
		matchID   string
		fenBefore string
		elapsedMs int64
	)
	s.roomMu.Lock()
	if b, ok := s.rooms[roomID]; ok && b != nil {
		matchID = b.matchID
		if matchID == "" && outcome.Snapshot != nil {
			matchID = outcome.Snapshot.MatchID
			b.matchID = matchID
		}
		fenBefore = b.lastFEN
		if b.lastMoveAtMs > 0 {
			elapsedMs = nowMs - b.lastMoveAtMs
			if elapsedMs < 0 {
				elapsedMs = 0
			}
		}
		if fenAfter != "" {
			b.lastFEN = fenAfter
		}
		b.lastMoveAtMs = nowMs
	}
	s.roomMu.Unlock()

	if matchID == "" {
		return
	}
	if err := s.replays.RecordMove(matchID, replay.MoveParams{
		Side:              side,
		ActorUID:          actorUID,
		Move:              move,
		FENBefore:         fenBefore,
		FENAfter:          fenAfter,
		Revealed:          outcome.Revealed,
		RevealedPiece:     outcome.RevealedPiece,
		Captured:          outcome.Captured,
		CapturedPiece:     outcome.CapturedPiece,
		CapturedWasHidden: outcome.CapturedWasHidden,
		IsCheck:           outcome.IsCheck,
		ElapsedMs:         elapsedMs,
		TimestampMs:       nowMs,
	}); err != nil {
		s.logger.Warn("replay RecordMove failed",
			zap.String("match_id", matchID),
			zap.Error(err),
		)
	}
}

func (s *Server) undoReplayMoves(roomID string, count int, afterSnap *rpc.RoomSnapshot) {
	if s.replays == nil || count <= 0 {
		return
	}
	fenAfter := ""
	if afterSnap != nil {
		fenAfter = rpc.RoomSnapshotToPikafishFEN(afterSnap, afterSnap.CurrentTurn)
	}
	nowMs := time.Now().UnixMilli()

	var matchID string
	s.roomMu.Lock()
	if b, ok := s.rooms[roomID]; ok && b != nil {
		matchID = b.matchID
		if fenAfter != "" {
			b.lastFEN = fenAfter
		}
		b.lastMoveAtMs = nowMs
	}
	s.roomMu.Unlock()

	if matchID == "" {
		return
	}
	if err := s.replays.PopMoves(matchID, count); err != nil {
		s.logger.Warn("replay PopMoves failed",
			zap.String("match_id", matchID),
			zap.Int("count", count),
			zap.Error(err),
		)
	}
}

func (s *Server) finishReplayForRoom(info rpc.GameOverInfo, redDelta, blackDelta int32) {
	if s.replays == nil || info.MatchID == "" {
		return
	}
	_ = s.replays.FinishGame(info.MatchID, replay.FinishGameParams{
		Winner:        info.Winner,
		EndReason:     info.Reason,
		RedELODelta:   redDelta,
		BlackELODelta: blackDelta,
		FinishedAtMs:  time.Now().UnixMilli(),
	})
}
