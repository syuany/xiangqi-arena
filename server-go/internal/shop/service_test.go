package shop

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

func TestListSkinsAndStarterLoadout(t *testing.T) {
	svc := NewService()
	ctx := context.Background()

	points, allSkins, err := svc.ListSkins(ctx, 1001, CategoryUnspecified)
	if err != nil {
		t.Fatalf("ListSkins() error = %v, want nil", err)
	}
	if points != DefaultInitialPoints {
		t.Fatalf("initial points = %d, want %d", points, DefaultInitialPoints)
	}
	if len(allSkins) != 6 {
		t.Fatalf("len(allSkins) = %d, want 6", len(allSkins))
	}

	loadout, err := svc.GetLoadout(ctx, 1001)
	if err != nil {
		t.Fatalf("GetLoadout() error = %v, want nil", err)
	}
	if loadout.BoardSkinID != DefaultBoardSkinID || loadout.PieceSkinID != DefaultPieceSkinID {
		t.Fatalf("starter loadout = %+v, want board=%d piece=%d", loadout, DefaultBoardSkinID, DefaultPieceSkinID)
	}

	_, boardSkins, err := svc.ListSkins(ctx, 1001, CategoryBoard)
	if err != nil {
		t.Fatalf("ListSkins(CategoryBoard) error = %v, want nil", err)
	}
	if len(boardSkins) != 3 {
		t.Fatalf("len(boardSkins) = %d, want 3", len(boardSkins))
	}
}

func TestBuySkinConcurrent50GoroutinesNoOversellOrNegativeBalance(t *testing.T) {
	svc := NewService()
	ctx := context.Background()
	const uid int64 = 2001

	// User starts with 1000 points. 50 concurrent goroutines try to buy
	// skin 2 (500 pts) and skin 102 (800 pts) with unique order numbers.
	// Total cost 500 + 800 = 1300 > 1000, so at most ONE purchase may succeed
	// and the remaining balance must stay non-negative (either 500 or 200).
	const workers = 50
	var (
		wg          sync.WaitGroup
		successCnt  atomic.Int32
		alreadyCnt  atomic.Int32
		insuffCnt   atomic.Int32
		otherErrCnt atomic.Int32
	)
	start := make(chan struct{})

	for i := 0; i < workers; i++ {
		wg.Add(1)
		skinID := int64(2)
		if i%2 == 1 {
			skinID = 102
		}
		orderNo := fmt.Sprintf("ord-race-%d", i)
		go func(sID int64, ord string) {
			defer wg.Done()
			<-start
			_, err := svc.BuySkin(ctx, BuyRequest{
				UID:           uid,
				SkinID:        sID,
				ClientOrderNo: ord,
			})
			switch {
			case err == nil:
				successCnt.Add(1)
			case errors.Is(err, ErrSkinAlreadyOwned):
				alreadyCnt.Add(1)
			case errors.Is(err, ErrInsufficientPoints):
				insuffCnt.Add(1)
			default:
				otherErrCnt.Add(1)
			}
		}(skinID, orderNo)
	}
	close(start)
	wg.Wait()

	if otherErrCnt.Load() != 0 {
		t.Fatalf("unexpected error count = %d, want 0", otherErrCnt.Load())
	}
	if successCnt.Load() != 1 {
		t.Fatalf("success count = %d, want 1 (already=%d, insuff=%d)",
			successCnt.Load(), alreadyCnt.Load(), insuffCnt.Load())
	}

	remaining, err := svc.GetPoints(ctx, uid)
	if err != nil {
		t.Fatalf("GetPoints() error = %v", err)
	}
	if remaining < 0 {
		t.Fatalf("remaining points = %d, must never be negative", remaining)
	}
	if remaining != 500 && remaining != 200 {
		t.Fatalf("remaining points = %d, want 500 or 200", remaining)
	}
}

func TestBuySkinIdempotentReplayAndDuplicateOrderConflict(t *testing.T) {
	svc := NewService()
	ctx := context.Background()
	const uid int64 = 3001
	const orderNo = "idem-uuid-001"

	// 50 concurrent retries with the EXACT SAME client_order_no must charge once.
	const workers = 50
	var (
		wg      sync.WaitGroup
		fresh   atomic.Int32
		idemHit atomic.Int32
	)
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			ord, err := svc.BuySkin(ctx, BuyRequest{
				UID:           uid,
				SkinID:        2,
				ClientOrderNo: orderNo,
			})
			if err != nil {
				t.Errorf("BuySkin idempotent replay error = %v", err)
				return
			}
			if ord.OrderNo != orderNo || ord.SkinID != 2 || ord.RemainingPoints != 500 {
				t.Errorf("unexpected order = %+v", ord)
			}
			if ord.IdempotentHit {
				idemHit.Add(1)
			} else {
				fresh.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if fresh.Load() != 1 || idemHit.Load() != workers-1 {
		t.Fatalf("fresh=%d idemHit=%d, want 1 and %d", fresh.Load(), idemHit.Load(), workers-1)
	}
	pts, _ := svc.GetPoints(ctx, uid)
	if pts != 500 {
		t.Fatalf("points after idempotent replay = %d, want 500", pts)
	}

	// Reusing the same order_no for a different skin must fail with ErrDuplicateOrder.
	_, err := svc.BuySkin(ctx, BuyRequest{
		UID:           uid,
		SkinID:        102,
		ClientOrderNo: orderNo,
	})
	if !errors.Is(err, ErrDuplicateOrder) {
		t.Fatalf("reused order_no error = %v, want %v", err, ErrDuplicateOrder)
	}
}

func TestEquipSkinValidationAndCategoryExclusivity(t *testing.T) {
	svc := NewService()
	ctx := context.Background()
	const uid int64 = 4001

	// Equipping an unowned skin must fail.
	if _, _, err := svc.EquipSkin(ctx, uid, 2); !errors.Is(err, ErrSkinNotOwned) {
		t.Fatalf("EquipSkin(unowned) error = %v, want %v", err, ErrSkinNotOwned)
	}
	if _, _, err := svc.EquipSkin(ctx, uid, 9999); !errors.Is(err, ErrSkinNotFound) {
		t.Fatalf("EquipSkin(missing) error = %v, want %v", err, ErrSkinNotFound)
	}

	// Buy board skin 2 (500 pts) and equip it; piece skin must remain 101.
	if _, err := svc.BuySkin(ctx, BuyRequest{UID: uid, SkinID: 2, ClientOrderNo: "ord-equip-2"}); err != nil {
		t.Fatalf("BuySkin(2) error = %v", err)
	}
	cat, loadout, err := svc.EquipSkin(ctx, uid, 2)
	if err != nil {
		t.Fatalf("EquipSkin(2) error = %v", err)
	}
	if cat != CategoryBoard || loadout.BoardSkinID != 2 || loadout.PieceSkinID != DefaultPieceSkinID {
		t.Fatalf("EquipSkin(2) = (%d, %+v), want board=2 piece=%d", cat, loadout, DefaultPieceSkinID)
	}

	// Verify exclusivity in ListSkins: skin 1 must be unequipped, skin 2 equipped.
	_, boards, err := svc.ListSkins(ctx, uid, CategoryBoard)
	if err != nil {
		t.Fatalf("ListSkins(CategoryBoard) error = %v", err)
	}
	equippedCount := 0
	for _, b := range boards {
		if b.Equipped {
			equippedCount++
			if b.SkinID != 2 {
				t.Errorf("equipped board skin = %d, want 2", b.SkinID)
			}
		}
	}
	if equippedCount != 1 {
		t.Fatalf("equipped board count = %d, want 1", equippedCount)
	}
}

func TestRewardMatchConcurrentIdempotency(t *testing.T) {
	svc := NewService()
	ctx := context.Background()

	tests := []struct {
		name           string
		matchID        string
		redUID         int64
		blackUID       int64
		winner         int32
		wantRedDelta   int64
		wantBlackDelta int64
	}{
		{
			name:           "red wins",
			matchID:        "match-reward-1",
			redUID:         5001,
			blackUID:       5002,
			winner:         1,
			wantRedDelta:   RewardWinPoints,
			wantBlackDelta: RewardLossPoints,
		},
		{
			name:           "draw",
			matchID:        "match-reward-2",
			redUID:         5003,
			blackUID:       5004,
			winner:         0,
			wantRedDelta:   RewardDrawPoints,
			wantBlackDelta: RewardDrawPoints,
		},
		{
			name:           "black wins against human red",
			matchID:        "match-reward-3",
			redUID:         5005,
			blackUID:       -90001, // Bot UID should not be credited as wallet user.
			winner:         2,
			wantRedDelta:   RewardLossPoints,
			wantBlackDelta: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			const workers = 20
			var (
				wg      sync.WaitGroup
				applied atomic.Int32
			)
			start := make(chan struct{})
			for i := 0; i < workers; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					res, err := svc.RewardMatch(ctx, tc.matchID, tc.redUID, tc.blackUID, tc.winner)
					if err != nil {
						t.Errorf("RewardMatch() error = %v", err)
						return
					}
					if res.Applied {
						applied.Add(1)
					}
				}()
			}
			close(start)
			wg.Wait()

			if applied.Load() != 1 {
				t.Fatalf("applied count = %d, want 1", applied.Load())
			}

			redPts, err := svc.GetPoints(ctx, tc.redUID)
			if err != nil {
				t.Fatalf("GetPoints(red) error = %v", err)
			}
			if got, want := redPts, DefaultInitialPoints+tc.wantRedDelta; got != want {
				t.Errorf("red points = %d, want %d", got, want)
			}
			if tc.blackUID > 0 {
				blackPts, err := svc.GetPoints(ctx, tc.blackUID)
				if err != nil {
					t.Fatalf("GetPoints(black) error = %v", err)
				}
				if got, want := blackPts, DefaultInitialPoints+tc.wantBlackDelta; got != want {
					t.Errorf("black points = %d, want %d", got, want)
				}
			}
		})
	}
}
