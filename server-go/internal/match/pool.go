package match

import (
	"context"
	"sync"
	"time"
)

// Ticket 表示进入匹配池的一名玩家。
type Ticket struct {
	UID       int64
	Mode      int32
	ELO       int32
	EnqueuedAt time.Time
}

// MatchResult 撮合结果（真人对真人，或真人对拟人化 AI 机器人）。
type MatchResult struct {
	RoomID       string
	MatchID      string
	Mode         int32
	RedUID       int64
	BlackUID     int64
	BlackIsBot   bool
	AIDifficulty int32
}

// Pool 实现 ELO 动态扩圈匹配 + 超时拟人化 AI 兜底：
//   - 0~5s:   ±50 ELO
//   - 5~10s:  ±150 ELO
//   - >10s:   ±300 ELO
//   - >=8s 无真人匹配时可触发拟人化 AI 机器人兜底。
type Pool struct {
	mu      sync.Mutex
	tickets map[int64]*Ticket
}

func NewPool() *Pool {
	return &Pool{
		tickets: make(map[int64]*Ticket),
	}
}

func (p *Pool) Enqueue(t *Ticket) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if t.EnqueuedAt.IsZero() {
		t.EnqueuedAt = time.Now()
	}
	p.tickets[t.UID] = t
}

func (p *Pool) Cancel(uid int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.tickets, uid)
}

// RunLoop 启动 1Hz 匹配扫描循环。
func (p *Pool) RunLoop(ctx context.Context, onMatched func(MatchResult)) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			p.matchOnce(now, onMatched)
		}
	}
}

func (p *Pool) matchOnce(now time.Time, onMatched func(MatchResult)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// TODO:
	// 1. 按 GameMode 分桶并按 ELO 排序；
	// 2. 根据 now.Sub(t.EnqueuedAt) 计算允许的 ELO 扩圈半径；
	// 3. 配对成功后调用 C++ BattleService.CreateRoom，再回调 onMatched 通知 Gateway；
	// 4. 超过 BotFallbackMs 仍未配对则生成拟人化 AI 机器人兜底。
	_ = now
	_ = onMatched
}
