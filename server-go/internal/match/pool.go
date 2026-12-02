package match

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// DefaultBotFallbackAfter 是无人可配对时触发拟人化机器人兜底的默认等待时长。
	DefaultBotFallbackAfter = 8 * time.Second

	// DefaultScanInterval 是匹配循环的默认扫描周期。
	DefaultScanInterval = 1 * time.Second

	tierOneWait   = 5 * time.Second
	tierTwoWait   = 10 * time.Second
	tierOneRadius = int32(50)
	tierTwoRadius = int32(150)
	tierMaxRadius = int32(300)

	defaultGameMode    int32 = 1
	botELOJitterHalf   int32 = 25
	botDifficultyEasy  int32 = 1
	botDifficultyMed   int32 = 2
	botDifficultyHard  int32 = 3
	botMedThreshold    int32 = 1100
	botHardThreshold   int32 = 1500
	initialBotUIDValue int64 = 100000
)

var (
	// ErrInvalidTicket 表示传入的匹配票据无效（例如 nil 或非正 UID）。
	ErrInvalidTicket = errors.New("invalid match ticket")

	// ErrAlreadyQueued 表示同一 UID 已在匹配队列中，禁止重复入队。
	ErrAlreadyQueued = errors.New("player already in match queue")
)

var botNicknames = []string{
	"楚河棋痴",
	"汉界老炮",
	"江城棋侠",
	"清风车马",
	"落子无悔",
	"街角棋圣",
	"云端布阵",
	"夜雨对弈",
	"古道残局",
	"竹林听棋",
	"岭南暗棋王",
	"江南快马",
	"太行铁炮",
	"松间手谈",
	"墨香棋友",
	"星河布局",
}

// Ticket 表示进入匹配池的一名玩家。
type Ticket struct {
	UID        int64
	Nickname   string
	Mode       int32
	ELO        int32
	EnqueuedAt time.Time
}

// Result 表示一次撮合结果（真人对真人，或真人对拟人化 AI 机器人）。
type Result struct {
	RoomID        string
	MatchID       string
	Mode          int32
	RedUID        int64
	RedNickname   string
	RedELO        int32
	BlackUID      int64
	BlackNickname string
	BlackELO      int32
	BlackIsBot    bool
	AIDifficulty  int32
}

// Option 用于自定义 Pool 的运行时参数。
type Option func(*Pool)

// WithNowFunc 注入自定义时钟，便于单元测试进行确定性时间推进。
func WithNowFunc(fn func() time.Time) Option {
	return func(p *Pool) {
		if fn != nil {
			p.nowFunc = fn
		}
	}
}

// WithBotFallbackAfter 配置无人匹配时触发拟人化机器人兜底的等待阈值；<=0 表示关闭兜底。
func WithBotFallbackAfter(d time.Duration) Option {
	return func(p *Pool) {
		p.botFallbackAfter = d
	}
}

// WithScanInterval 配置 RunLoop 的扫描间隔。
func WithScanInterval(d time.Duration) Option {
	return func(p *Pool) {
		if d > 0 {
			p.scanInterval = d
		}
	}
}

// Pool 实现分模式 ELO 动态扩圈匹配 + 超时拟人化 AI 机器人兜底：
//   - 0~5s:   ±50 ELO
//   - 5~10s:  ±150 ELO
//   - >10s:   ±300 ELO
//   - 超过 BotFallbackAfter 无真人匹配时生成拟人化 AI 机器人对手。
type Pool struct {
	mu               sync.Mutex
	tickets          map[int64]*Ticket
	nowFunc          func() time.Time
	botFallbackAfter time.Duration
	scanInterval     time.Duration
	matchSeq         atomic.Int64
	botSeq           atomic.Int64
}

// NewPool 创建一个匹配池实例，默认 BotFallbackAfter 为 8 秒。
func NewPool(opts ...Option) *Pool {
	p := &Pool{
		tickets:          make(map[int64]*Ticket),
		nowFunc:          time.Now,
		botFallbackAfter: DefaultBotFallbackAfter,
		scanInterval:     DefaultScanInterval,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

// Enqueue 将玩家加入匹配池；同一 UID 重复入队将返回 ErrAlreadyQueued。
func (p *Pool) Enqueue(t *Ticket) error {
	if t == nil || t.UID <= 0 {
		return ErrInvalidTicket
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, exists := p.tickets[t.UID]; exists {
		return ErrAlreadyQueued
	}

	copied := *t
	if copied.Mode == 0 {
		copied.Mode = defaultGameMode
	}
	if copied.ELO <= 0 {
		copied.ELO = DefaultELO
	}
	if copied.EnqueuedAt.IsZero() {
		copied.EnqueuedAt = p.nowFunc()
	}
	p.tickets[copied.UID] = &copied
	return nil
}

// Cancel 将指定玩家从匹配池移除，返回该玩家原本是否在队列中。
func (p *Pool) Cancel(uid int64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.tickets[uid]; !ok {
		return false
	}
	delete(p.tickets, uid)
	return true
}

// QueueSize 返回当前匹配池中的等待人数。
func (p *Pool) QueueSize() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.tickets)
}

// IsQueued 返回指定 UID 当前是否处于匹配队列中。
func (p *Pool) IsQueued(uid int64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.tickets[uid]
	return ok
}

// ExpansionRadius 计算玩家在等待指定时长后允许的 ELO 扩圈半径。
func ExpansionRadius(waited time.Duration) int32 {
	switch {
	case waited < tierOneWait:
		return tierOneRadius
	case waited < tierTwoWait:
		return tierTwoRadius
	default:
		return tierMaxRadius
	}
}

// RunLoop 启动定时匹配扫描循环，直至 ctx 取消。
func (p *Pool) RunLoop(ctx context.Context, onMatched func(Result)) {
	ticker := time.NewTicker(p.scanInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			results := p.MatchOnce(p.nowFunc())
			if onMatched == nil {
				continue
			}
			for _, res := range results {
				onMatched(res)
			}
		}
	}
}

// MatchOnce 以给定时间点执行一轮分模式 ELO 扩圈撮合与超时机器人兜底，并返回本轮所有匹配结果。
func (p *Pool) MatchOnce(now time.Time) []Result {
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(p.tickets) == 0 {
		return nil
	}

	buckets := make(map[int32][]*Ticket)
	for _, t := range p.tickets {
		buckets[t.Mode] = append(buckets[t.Mode], t)
	}

	modes := make([]int32, 0, len(buckets))
	for mode := range buckets {
		modes = append(modes, mode)
	}
	sort.Slice(modes, func(i, j int) bool { return modes[i] < modes[j] })

	var results []Result
	for _, mode := range modes {
		list := buckets[mode]
		sort.Slice(list, func(i, j int) bool {
			if list[i].ELO != list[j].ELO {
				return list[i].ELO < list[j].ELO
			}
			if !list[i].EnqueuedAt.Equal(list[j].EnqueuedAt) {
				return list[i].EnqueuedAt.Before(list[j].EnqueuedAt)
			}
			return list[i].UID < list[j].UID
		})

		matched := make([]bool, len(list))
		for i := 0; i < len(list); i++ {
			if matched[i] {
				continue
			}
			a := list[i]
			radiusA := ExpansionRadius(nonNegativeDuration(now.Sub(a.EnqueuedAt)))

			bestIdx := -1
			bestDiff := int32(0)
			for j := i + 1; j < len(list); j++ {
				if matched[j] {
					continue
				}
				b := list[j]
				diff := b.ELO - a.ELO
				if diff > tierMaxRadius {
					// 列表按 ELO 升序排列，后续元素差值只会更大。
					break
				}
				radiusB := ExpansionRadius(nonNegativeDuration(now.Sub(b.EnqueuedAt)))
				allowed := maxInt32(radiusA, radiusB)
				if diff <= allowed && (bestIdx == -1 || diff < bestDiff) {
					bestIdx = j
					bestDiff = diff
				}
			}

			if bestIdx != -1 {
				b := list[bestIdx]
				matched[i] = true
				matched[bestIdx] = true
				delete(p.tickets, a.UID)
				delete(p.tickets, b.UID)
				results = append(results, p.buildPvPResult(now, a, b))
			}
		}

		// 未能配对真人的等待者，若达到 BotFallbackAfter 则生成拟人化 AI 机器人兜底。
		if p.botFallbackAfter > 0 {
			for i, t := range list {
				if matched[i] {
					continue
				}
				if nonNegativeDuration(now.Sub(t.EnqueuedAt)) >= p.botFallbackAfter {
					delete(p.tickets, t.UID)
					results = append(results, p.buildBotResult(now, t))
				}
			}
		}
	}

	return results
}

func (p *Pool) nextIDs(now time.Time) (roomID, matchID string) {
	seq := p.matchSeq.Add(1)
	ts := now.UnixMilli()
	// 6-digit analytics-friendly room code: leading digit '2' denotes matched PVP room.
	suffix := rand.IntN(100000)
	return fmt.Sprintf("2%05d", suffix), fmt.Sprintf("match-%d-%d", ts, seq)
}

func (p *Pool) buildPvPResult(now time.Time, a, b *Ticket) Result {
	roomID, matchID := p.nextIDs(now)
	red, black := a, b
	if b.EnqueuedAt.Before(a.EnqueuedAt) {
		red, black = b, a
	}
	return Result{
		RoomID:        roomID,
		MatchID:       matchID,
		Mode:          red.Mode,
		RedUID:        red.UID,
		RedNickname:   red.Nickname,
		RedELO:        red.ELO,
		BlackUID:      black.UID,
		BlackNickname: black.Nickname,
		BlackELO:      black.ELO,
		BlackIsBot:    false,
	}
}

func (p *Pool) buildBotResult(now time.Time, player *Ticket) Result {
	roomID, matchID := p.nextIDs(now)
	botUID := -(initialBotUIDValue + p.botSeq.Add(1))
	botNick := botNicknames[rand.IntN(len(botNicknames))]
	jitter := int32(rand.IntN(int(botELOJitterHalf*2+1))) - botELOJitterHalf
	botELO := clampELO(player.ELO + jitter)

	return Result{
		RoomID:        roomID,
		MatchID:       matchID,
		Mode:          player.Mode,
		RedUID:        player.UID,
		RedNickname:   player.Nickname,
		RedELO:        player.ELO,
		BlackUID:      botUID,
		BlackNickname: botNick,
		BlackELO:      botELO,
		BlackIsBot:    true,
		AIDifficulty:  botDifficultyForELO(player.ELO),
	}
}

func botDifficultyForELO(elo int32) int32 {
	switch {
	case elo < botMedThreshold:
		return botDifficultyEasy
	case elo < botHardThreshold:
		return botDifficultyMed
	default:
		return botDifficultyHard
	}
}

func nonNegativeDuration(d time.Duration) time.Duration {
	if d < 0 {
		return 0
	}
	return d
}

func maxInt32(a, b int32) int32 {
	if a >= b {
		return a
	}
	return b
}
