package rpc

import (
	"container/heap"
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// AIWorkerPoolOption configures an AIWorkerPool.
type AIWorkerPoolOption func(*AIWorkerPool)

// WithPoolQueueSize overrides the maximum number of queued requests before load shedding.
func WithPoolQueueSize(n int) AIWorkerPoolOption {
	return func(p *AIWorkerPool) {
		if n > 0 {
			p.maxQueue = n
		}
	}
}

// WithPoolSingleThreadPerWorker forces WorkerThreads=1 on each worker when running
// multiple workers concurrently so UCI processes do not oversubscribe host CPU cores.
func WithPoolSingleThreadPerWorker(enabled bool) AIWorkerPoolOption {
	return func(p *AIWorkerPool) {
		p.pinSingleThread = enabled
	}
}

// AIWorkerPoolStats reports runtime queue & worker telemetry for observability.
type AIWorkerPoolStats struct {
	Workers       int
	ActiveWorkers int64
	QueueDepth    int
	MaxQueue      int
	Completed     int64
	Rejected      int64
	Canceled      int64
}

type aiJob struct {
	ctx       context.Context
	req       AIMoveRequest
	priority  AIPriority
	seq       uint64
	enqueued  time.Time
	index     int // heap index (-1 when not in heap)
	done      chan aiJobResult
	cancelled bool
}

type aiJobResult struct {
	res *AIMoveResult
	err error
}

// aiJobHeap orders jobs by Priority DESC, then seq ASC (FIFO within same tier).
type aiJobHeap []*aiJob

func (h aiJobHeap) Len() int { return len(h) }
func (h aiJobHeap) Less(i, j int) bool {
	if h[i].priority != h[j].priority {
		return h[i].priority > h[j].priority
	}
	return h[i].seq < h[j].seq
}
func (h aiJobHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index = i
	h[j].index = j
}
func (h *aiJobHeap) Push(x any) {
	j := x.(*aiJob)
	j.index = len(*h)
	*h = append(*h, j)
}
func (h *aiJobHeap) Pop() any {
	old := *h
	n := len(old)
	j := old[n-1]
	old[n-1] = nil
	j.index = -1
	*h = old[:n-1]
	return j
}

// AIWorkerPool implements a Lichess fishnet-inspired multi-worker priority
// scheduler over N independent AIBackend workers (e.g. PikaJieQi UCI processes).
//
// Key properties:
//   - N concurrent UCI workers eliminate single-process mutex serialization.
//   - Priority queue ensures live PvE moves (AIPriorityRealtime) preempt hints
//     and post-game replay analysis (AIPriorityAnalysis).
//   - Bounded queue with priority-aware eviction (load shedding) prevents
//     unbounded tail latency under burst load.
//   - Queued jobs honor ctx.Done() immediately without occupying a worker.
type AIWorkerPool struct {
	workers         []AIBackend
	target          string
	maxQueue        int
	pinSingleThread bool

	mu     sync.Mutex
	cond   *sync.Cond
	queue  aiJobHeap
	seq    uint64
	closed bool

	activeWorkers atomic.Int64
	completed     atomic.Int64
	rejected      atomic.Int64
	canceled      atomic.Int64

	wg sync.WaitGroup
}

// NewAIWorkerPool wraps a pre-built slice of AIBackend workers in a priority pool.
func NewAIWorkerPool(workers []AIBackend, opts ...AIWorkerPoolOption) (*AIWorkerPool, error) {
	if len(workers) == 0 {
		return nil, errors.New("ai worker pool requires at least 1 worker")
	}
	p := &AIWorkerPool{
		workers:         workers,
		target:          fmt.Sprintf("pool[%dx %s]", len(workers), workers[0].Target()),
		maxQueue:        len(workers) * 8,
		pinSingleThread: len(workers) > 1,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	p.cond = sync.NewCond(&p.mu)
	heap.Init(&p.queue)

	for _, w := range p.workers {
		p.wg.Add(1)
		go p.workerLoop(w)
	}
	return p, nil
}

// NewPikafishPool spawns workerCount independent PikaJieQi UCI processes
// managed by an AIWorkerPool. If workerCount <= 0, it defaults to runtime.NumCPU().
func NewPikafishPool(binPath string, workerCount int, pikaOpts []PikafishOption, poolOpts ...AIWorkerPoolOption) (*AIWorkerPool, error) {
	if workerCount <= 0 {
		workerCount = runtime.NumCPU()
		if workerCount < 1 {
			workerCount = 1
		}
	}
	workers := make([]AIBackend, 0, workerCount)
	for i := 0; i < workerCount; i++ {
		w, err := NewPikafishAIClient(binPath, pikaOpts...)
		if err != nil {
			for _, created := range workers {
				_ = created.Close()
			}
			return nil, fmt.Errorf("start pikafish worker %d/%d: %w", i+1, workerCount, err)
		}
		workers = append(workers, w)
	}
	return NewAIWorkerPool(workers, poolOpts...)
}

// Target returns a human-readable descriptor of the worker pool.
func (p *AIWorkerPool) Target() string {
	return p.target
}

// Stats returns a point-in-time snapshot of pool queue & worker telemetry.
func (p *AIWorkerPool) Stats() AIWorkerPoolStats {
	p.mu.Lock()
	qLen := len(p.queue)
	p.mu.Unlock()
	return AIWorkerPoolStats{
		Workers:       len(p.workers),
		ActiveWorkers: p.activeWorkers.Load(),
		QueueDepth:    qLen,
		MaxQueue:      p.maxQueue,
		Completed:     p.completed.Load(),
		Rejected:      p.rejected.Load(),
		Canceled:      p.canceled.Load(),
	}
}

// ComputeAIMove submits req into the priority queue and waits for a worker result.
func (p *AIWorkerPool) ComputeAIMove(ctx context.Context, req AIMoveRequest) (*AIMoveResult, error) {
	if err := ctx.Err(); err != nil {
		p.canceled.Add(1)
		return nil, err
	}
	prio := req.Priority
	if prio <= 0 {
		prio = AIPriorityHint
	}
	if p.pinSingleThread {
		req.WorkerThreads = 1
	}

	job := &aiJob{
		ctx:      ctx,
		req:      req,
		priority: prio,
		enqueued: time.Now(),
		index:    -1,
		done:     make(chan aiJobResult, 1),
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, errors.New("ai worker pool closed")
	}

	// Load shedding: when queue is full, allow higher-priority jobs (e.g. Realtime)
	// to evict the lowest-priority queued job (e.g. Analysis); otherwise fail fast.
	if len(p.queue) >= p.maxQueue {
		victimIdx := p.findEvictionVictimLocked(prio)
		if victimIdx < 0 {
			p.mu.Unlock()
			p.rejected.Add(1)
			return nil, ErrAIQueueFull
		}
		victim := heap.Remove(&p.queue, victimIdx).(*aiJob)
		victim.cancelled = true
		p.rejected.Add(1)
		select {
		case victim.done <- aiJobResult{err: ErrAIQueueFull}:
		default:
		}
	}

	p.seq++
	job.seq = p.seq
	heap.Push(&p.queue, job)
	p.cond.Signal()
	p.mu.Unlock()

	select {
	case res := <-job.done:
		return res.res, res.err
	case <-ctx.Done():
		p.mu.Lock()
		if job.index >= 0 && job.index < len(p.queue) && p.queue[job.index] == job {
			heap.Remove(&p.queue, job.index)
			job.cancelled = true
		}
		p.mu.Unlock()
		p.canceled.Add(1)
		return nil, ctx.Err()
	}
}

// findEvictionVictimLocked finds the oldest job with priority strictly lower than
// incomingPrio. Returns -1 if no evictable lower-priority job exists.
func (p *AIWorkerPool) findEvictionVictimLocked(incomingPrio AIPriority) int {
	victimIdx := -1
	for i, j := range p.queue {
		if j.priority >= incomingPrio {
			continue
		}
		if victimIdx < 0 ||
			j.priority < p.queue[victimIdx].priority ||
			(j.priority == p.queue[victimIdx].priority && j.seq < p.queue[victimIdx].seq) {
			victimIdx = i
		}
	}
	return victimIdx
}

func (p *AIWorkerPool) workerLoop(worker AIBackend) {
	defer p.wg.Done()
	for {
		p.mu.Lock()
		for !p.closed && len(p.queue) == 0 {
			p.cond.Wait()
		}
		if p.closed && len(p.queue) == 0 {
			p.mu.Unlock()
			return
		}
		job := heap.Pop(&p.queue).(*aiJob)
		p.mu.Unlock()

		if job.cancelled || job.ctx.Err() != nil {
			continue
		}

		p.activeWorkers.Add(1)
		res, err := worker.ComputeAIMove(job.ctx, job.req)
		p.activeWorkers.Add(-1)

		if err == nil {
			p.completed.Add(1)
		}
		select {
		case job.done <- aiJobResult{res: res, err: err}:
		default:
		}
	}
}

// Close drains/rejects queued jobs, stops all worker goroutines, and closes all
// underlying AIBackend instances.
func (p *AIWorkerPool) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	for len(p.queue) > 0 {
		job := heap.Pop(&p.queue).(*aiJob)
		job.cancelled = true
		select {
		case job.done <- aiJobResult{err: errors.New("ai worker pool closed")}:
		default:
		}
	}
	p.cond.Broadcast()
	p.mu.Unlock()

	p.wg.Wait()

	var firstErr error
	for _, w := range p.workers {
		if err := w.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
