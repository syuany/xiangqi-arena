package match

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestPoolDynamicExpansionRanges(t *testing.T) {
	base := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		eloA      int32
		eloB      int32
		wait      time.Duration
		wantMatch bool
	}{
		{name: "0_5s_within_50", eloA: 1200, eloB: 1250, wait: 2 * time.Second, wantMatch: true},
		{name: "0_5s_over_50", eloA: 1200, eloB: 1251, wait: 4 * time.Second, wantMatch: false},
		{name: "5_10s_within_150", eloA: 1200, eloB: 1350, wait: 6 * time.Second, wantMatch: true},
		{name: "5_10s_over_150", eloA: 1200, eloB: 1351, wait: 9 * time.Second, wantMatch: false},
		{name: "over_10s_within_300", eloA: 1200, eloB: 1500, wait: 11 * time.Second, wantMatch: true},
		{name: "over_10s_over_300", eloA: 1200, eloB: 1501, wait: 15 * time.Second, wantMatch: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			now := base
			pool := NewPool(
				WithNowFunc(func() time.Time { return now }),
				WithBotFallbackAfter(0),
			)
			if err := pool.Enqueue(&Ticket{UID: 1, Nickname: "A", Mode: 1, ELO: tc.eloA}); err != nil {
				t.Fatalf("Enqueue(1) unexpected error: %v", err)
			}
			if err := pool.Enqueue(&Ticket{UID: 2, Nickname: "B", Mode: 1, ELO: tc.eloB}); err != nil {
				t.Fatalf("Enqueue(2) unexpected error: %v", err)
			}

			results := pool.MatchOnce(base.Add(tc.wait))
			gotMatch := len(results) == 1
			if gotMatch != tc.wantMatch {
				t.Errorf("MatchOnce(wait=%v, diff=%d) matched=%v, want %v",
					tc.wait, tc.eloB-tc.eloA, gotMatch, tc.wantMatch)
			}
			if tc.wantMatch {
				if results[0].BlackIsBot {
					t.Errorf("expected PvP match, got bot match")
				}
				if pool.QueueSize() != 0 {
					t.Errorf("QueueSize() = %d, want 0 after match", pool.QueueSize())
				}
			} else if pool.QueueSize() != 2 {
				t.Errorf("QueueSize() = %d, want 2 when unmatched", pool.QueueSize())
			}
		})
	}
}

func TestPoolModeIsolation(t *testing.T) {
	base := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	pool := NewPool(
		WithNowFunc(func() time.Time { return base }),
		WithBotFallbackAfter(0),
	)

	_ = pool.Enqueue(&Ticket{UID: 10, Mode: 1, ELO: 1200})
	_ = pool.Enqueue(&Ticket{UID: 20, Mode: 2, ELO: 1200})

	results := pool.MatchOnce(base.Add(15 * time.Second))
	if len(results) != 0 {
		t.Errorf("MatchOnce across different modes returned %d results, want 0", len(results))
	}
	if pool.QueueSize() != 2 {
		t.Errorf("QueueSize() = %d, want 2", pool.QueueSize())
	}
}

func TestPoolDuplicateAndCancel(t *testing.T) {
	pool := NewPool(WithBotFallbackAfter(0))

	if err := pool.Enqueue(nil); !errors.Is(err, ErrInvalidTicket) {
		t.Errorf("Enqueue(nil) = %v, want %v", err, ErrInvalidTicket)
	}
	if err := pool.Enqueue(&Ticket{UID: 0}); !errors.Is(err, ErrInvalidTicket) {
		t.Errorf("Enqueue(UID=0) = %v, want %v", err, ErrInvalidTicket)
	}

	if err := pool.Enqueue(&Ticket{UID: 101, Mode: 1, ELO: 1200}); err != nil {
		t.Fatalf("Enqueue(101) unexpected error: %v", err)
	}
	if err := pool.Enqueue(&Ticket{UID: 101, Mode: 1, ELO: 1200}); !errors.Is(err, ErrAlreadyQueued) {
		t.Errorf("duplicate Enqueue(101) = %v, want %v", err, ErrAlreadyQueued)
	}
	if pool.QueueSize() != 1 {
		t.Errorf("QueueSize() = %d, want 1", pool.QueueSize())
	}

	if !pool.Cancel(101) {
		t.Errorf("Cancel(101) = false, want true")
	}
	if pool.Cancel(101) {
		t.Errorf("second Cancel(101) = true, want false")
	}
	if pool.QueueSize() != 0 {
		t.Errorf("QueueSize() = %d, want 0 after cancel", pool.QueueSize())
	}
}

func TestPoolBotFallbackAfterTimeout(t *testing.T) {
	base := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	pool := NewPool(
		WithNowFunc(func() time.Time { return base }),
		WithBotFallbackAfter(8*time.Second),
	)

	if err := pool.Enqueue(&Ticket{UID: 501, Nickname: "棋友甲", Mode: 1, ELO: 1350}); err != nil {
		t.Fatalf("Enqueue unexpected error: %v", err)
	}

	// 7 秒时尚未触发机器人兜底。
	if got := pool.MatchOnce(base.Add(7 * time.Second)); len(got) != 0 {
		t.Fatalf("MatchOnce at 7s = %d matches, want 0", len(got))
	}
	if pool.QueueSize() != 1 {
		t.Fatalf("QueueSize() at 7s = %d, want 1", pool.QueueSize())
	}

	// 达到 8 秒后触发拟人化机器人兜底。
	results := pool.MatchOnce(base.Add(8 * time.Second))
	if len(results) != 1 {
		t.Fatalf("MatchOnce at 8s = %d matches, want 1", len(results))
	}
	res := results[0]
	if !res.BlackIsBot {
		t.Errorf("BlackIsBot = false, want true")
	}
	if res.RedUID != 501 {
		t.Errorf("RedUID = %d, want 501", res.RedUID)
	}
	if res.BlackUID >= 0 {
		t.Errorf("BlackUID = %d, want negative bot UID", res.BlackUID)
	}
	if res.BlackNickname == "" {
		t.Errorf("BlackNickname is empty, want realistic Chinese nickname")
	}
	if diff := res.BlackELO - res.RedELO; diff < -botELOJitterHalf || diff > botELOJitterHalf {
		t.Errorf("bot ELO %d out of range [%d, %d]", res.BlackELO, res.RedELO-botELOJitterHalf, res.RedELO+botELOJitterHalf)
	}
	if res.RoomID == "" || res.MatchID == "" {
		t.Errorf("expected non-empty RoomID and MatchID, got room=%q match=%q", res.RoomID, res.MatchID)
	}
	if pool.QueueSize() != 0 {
		t.Errorf("QueueSize() after bot match = %d, want 0", pool.QueueSize())
	}
}

func TestPoolConcurrentSafety(t *testing.T) {
	base := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	pool := NewPool(
		WithNowFunc(func() time.Time { return base }),
		WithBotFallbackAfter(8*time.Second),
	)

	const workers = 8
	const perWorker = 50
	var wg sync.WaitGroup
	var matchedMu sync.Mutex
	seenUIDs := make(map[int64]int)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				uid := int64(workerID*1000 + i + 1)
				_ = pool.Enqueue(&Ticket{
					UID:      uid,
					Nickname: fmt.Sprintf("U%d", uid),
					Mode:     1,
					ELO:      1200 + int32((i%5)*10),
				})
				if i%7 == 0 {
					pool.Cancel(uid)
				}
				if i%4 == 0 {
					res := pool.MatchOnce(base.Add(2 * time.Second))
					matchedMu.Lock()
					for _, r := range res {
						seenUIDs[r.RedUID]++
						if !r.BlackIsBot {
							seenUIDs[r.BlackUID]++
						}
					}
					matchedMu.Unlock()
				}
			}
		}(w)
	}
	wg.Wait()

	// 推进到 10 秒清理全部剩余玩家。
	for _, r := range pool.MatchOnce(base.Add(10 * time.Second)) {
		seenUIDs[r.RedUID]++
		if !r.BlackIsBot {
			seenUIDs[r.BlackUID]++
		}
	}

	if pool.QueueSize() != 0 {
		t.Errorf("QueueSize() after drain = %d, want 0", pool.QueueSize())
	}
	for uid, count := range seenUIDs {
		if count != 1 {
			t.Errorf("UID %d matched %d times, want 1", uid, count)
		}
	}
}
