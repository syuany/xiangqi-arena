package rpc

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeAIWorker struct {
	delay time.Duration
	onRun func(req AIMoveRequest)
}

func (f *fakeAIWorker) Target() string { return "fake-ai" }
func (f *fakeAIWorker) Close() error   { return nil }
func (f *fakeAIWorker) ComputeAIMove(ctx context.Context, req AIMoveRequest) (*AIMoveResult, error) {
	if f.onRun != nil {
		f.onRun(req)
	}
	select {
	case <-time.After(f.delay):
		return &AIMoveResult{
			BestMove:  Move{From: Position{Row: 6, Col: 0}, To: Position{Row: 5, Col: 0}},
			ElapsedMs: int32(f.delay.Milliseconds()),
		}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestAIWorkerPoolParallelScaling(t *testing.T) {
	pool, err := NewAIWorkerPool([]AIBackend{
		&fakeAIWorker{delay: 80 * time.Millisecond},
		&fakeAIWorker{delay: 80 * time.Millisecond},
	})
	if err != nil {
		t.Fatalf("NewAIWorkerPool: %v", err)
	}
	defer pool.Close()

	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := pool.ComputeAIMove(context.Background(), AIMoveRequest{Priority: AIPriorityRealtime})
			if err != nil || res == nil {
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)
	if elapsed >= 150*time.Millisecond {
		t.Fatalf("expected 2 workers to run in parallel (~80ms), took %v", elapsed)
	}
}

func TestAIWorkerPoolPriorityAndEviction(t *testing.T) {
	gate := make(chan struct{})
	var (
		mu    sync.Mutex
		order []string
	)
	worker := &fakeAIWorker{
		delay: 5 * time.Millisecond,
		onRun: func(req AIMoveRequest) {
			if req.RoomID == "blocker" {
				<-gate
			}
			mu.Lock()
			order = append(order, req.RoomID)
			mu.Unlock()
		},
	}

	pool, err := NewAIWorkerPool([]AIBackend{worker}, WithPoolQueueSize(2))
	if err != nil {
		t.Fatalf("NewAIWorkerPool: %v", err)
	}
	defer pool.Close()

	// 1. Occupy the single worker with a blocking job.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = pool.ComputeAIMove(context.Background(), AIMoveRequest{RoomID: "blocker", Priority: AIPriorityRealtime})
	}()
	time.Sleep(15 * time.Millisecond)

	// 2. Fill queue (size=2) with two Analysis jobs.
	evictedErrCh := make(chan error, 2)
	for _, id := range []string{"analysis-1", "analysis-2"} {
		wg.Add(1)
		go func(rid string) {
			defer wg.Done()
			_, err := pool.ComputeAIMove(context.Background(), AIMoveRequest{RoomID: rid, Priority: AIPriorityAnalysis})
			evictedErrCh <- err
		}(id)
	}
	time.Sleep(15 * time.Millisecond)

	// 3. Another Analysis job should be rejected immediately (queue full, same priority).
	if _, err := pool.ComputeAIMove(context.Background(), AIMoveRequest{RoomID: "analysis-3", Priority: AIPriorityAnalysis}); !errors.Is(err, ErrAIQueueFull) {
		t.Fatalf("expected ErrAIQueueFull for analysis-3, got %v", err)
	}

	// 4. A Realtime job should evict the oldest Analysis job and run next!
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := pool.ComputeAIMove(context.Background(), AIMoveRequest{RoomID: "realtime-1", Priority: AIPriorityRealtime}); err != nil {
			t.Errorf("realtime-1 should succeed, got %v", err)
		}
	}()
	time.Sleep(15 * time.Millisecond)

	close(gate)
	wg.Wait()

	var sawEvicted bool
	for i := 0; i < 2; i++ {
		if errors.Is(<-evictedErrCh, ErrAIQueueFull) {
			sawEvicted = true
		}
	}
	if !sawEvicted {
		t.Fatalf("expected one queued analysis job to be evicted by realtime job")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(order) < 3 || order[1] != "realtime-1" {
		t.Fatalf("expected realtime-1 to run immediately after blocker, got order=%v", order)
	}
}

func TestAIWorkerPoolContextCancelWhileQueued(t *testing.T) {
	gate := make(chan struct{})
	worker := &fakeAIWorker{
		delay: 5 * time.Millisecond,
		onRun: func(req AIMoveRequest) {
			if req.RoomID == "blocker" {
				<-gate
			}
		},
	}
	pool, err := NewAIWorkerPool([]AIBackend{worker}, WithPoolQueueSize(4))
	if err != nil {
		t.Fatalf("NewAIWorkerPool: %v", err)
	}
	defer pool.Close()

	go func() {
		_, _ = pool.ComputeAIMove(context.Background(), AIMoveRequest{RoomID: "blocker"})
	}()
	time.Sleep(15 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err = pool.ComputeAIMove(ctx, AIMoveRequest{RoomID: "cancel-me", Priority: AIPriorityAnalysis})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	close(gate)
}
