package shop

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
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
	if len(allSkins) != 15 {
		t.Fatalf("len(allSkins) = %d, want 15", len(allSkins))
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
	if len(boardSkins) != 9 {
		t.Fatalf("len(boardSkins) = %d, want 9", len(boardSkins))
	}

	_, pieceSkins, err := svc.ListSkins(ctx, 1001, CategoryPiece)
	if err != nil {
		t.Fatalf("ListSkins(CategoryPiece) error = %v, want nil", err)
	}
	if len(pieceSkins) != 5 {
		t.Fatalf("len(pieceSkins) = %d, want 5", len(pieceSkins))
	}

	_, utilityItems, err := svc.ListSkins(ctx, 1001, CategoryItem)
	if err != nil {
		t.Fatalf("ListSkins(CategoryItem) error = %v, want nil", err)
	}
	if len(utilityItems) != 1 || utilityItems[0].SkinID != RenameCardSkinID || !utilityItems[0].Consumable || utilityItems[0].PricePoints != 500 {
		t.Fatalf("utilityItems = %+v, want single consumable RenameCardSkinID (500 pts)", utilityItems)
	}
}

func TestConsumableRenameCardRepeatableBuyConsumeAndPersistence(t *testing.T) {
	ctx := context.Background()
	statePath := filepath.Join(t.TempDir(), "state", "shop_consumable.json")
	repo, err := NewFileBackedRepository(statePath)
	if err != nil {
		t.Fatalf("NewFileBackedRepository() error = %v", err)
	}
	svc := NewService(WithRepository(repo))
	const uid int64 = 7701

	// Initial balance is 1000 points -> can buy 2 rename cards (500 pts each).
	ord1, err := svc.BuySkin(ctx, BuyRequest{UID: uid, SkinID: RenameCardSkinID, ClientOrderNo: "rc-ord-1"})
	if err != nil || ord1.RemainingPoints != 500 || ord1.IdempotentHit {
		t.Fatalf("buy rename card #1 = (%+v, %v), want remaining=500", ord1, err)
	}
	// Idempotent replay does not double-charge or double-grant.
	ord1Replay, err := svc.BuySkin(ctx, BuyRequest{UID: uid, SkinID: RenameCardSkinID, ClientOrderNo: "rc-ord-1"})
	if err != nil || !ord1Replay.IdempotentHit || ord1Replay.RemainingPoints != 500 {
		t.Fatalf("buy rename card #1 replay = (%+v, %v), want idempotent hit", ord1Replay, err)
	}
	// Second distinct purchase succeeds and stacks OwnedCount to 2.
	ord2, err := svc.BuySkin(ctx, BuyRequest{UID: uid, SkinID: RenameCardSkinID, ClientOrderNo: "rc-ord-2"})
	if err != nil || ord2.RemainingPoints != 0 {
		t.Fatalf("buy rename card #2 = (%+v, %v), want remaining=0", ord2, err)
	}
	// Third purchase fails with insufficient points.
	if _, err := svc.BuySkin(ctx, BuyRequest{UID: uid, SkinID: RenameCardSkinID, ClientOrderNo: "rc-ord-3"}); !errors.Is(err, ErrInsufficientPoints) {
		t.Fatalf("buy rename card #3 error = %v, want %v", err, ErrInsufficientPoints)
	}
	// Equipping a consumable item is rejected.
	if _, _, err := svc.EquipSkin(ctx, uid, RenameCardSkinID); !errors.Is(err, ErrInvalidParam) {
		t.Fatalf("EquipSkin(RenameCardSkinID) error = %v, want %v", err, ErrInvalidParam)
	}

	// Reload from disk and verify count == 2 persists.
	repo2, err := NewFileBackedRepository(statePath)
	if err != nil {
		t.Fatalf("reload NewFileBackedRepository() error = %v", err)
	}
	svc2 := NewService(WithRepository(repo2))
	_, items, err := svc2.ListSkins(ctx, uid, CategoryItem)
	if err != nil || len(items) != 1 || !items[0].Owned || items[0].OwnedCount != 2 {
		t.Fatalf("reloaded items = (%+v, %v), want Owned=true OwnedCount=2", items, err)
	}

	// Consume twice, then 3rd consume fails with ErrSkinNotOwned.
	rem1, err := svc2.ConsumeItem(ctx, uid, RenameCardSkinID)
	if err != nil || rem1 != 1 {
		t.Fatalf("ConsumeItem #1 = (%d, %v), want (1, nil)", rem1, err)
	}
	rem2, err := svc2.ConsumeItem(ctx, uid, RenameCardSkinID)
	if err != nil || rem2 != 0 {
		t.Fatalf("ConsumeItem #2 = (%d, %v), want (0, nil)", rem2, err)
	}
	if _, err := svc2.ConsumeItem(ctx, uid, RenameCardSkinID); !errors.Is(err, ErrSkinNotOwned) {
		t.Fatalf("ConsumeItem #3 error = %v, want %v", err, ErrSkinNotOwned)
	}
	// RestoreItem restores count to 1 and persists.
	restored, err := svc2.RestoreItem(ctx, uid, RenameCardSkinID)
	if err != nil || restored != 1 {
		t.Fatalf("RestoreItem = (%d, %v), want (1, nil)", restored, err)
	}
	if _, err := svc2.RestoreItem(ctx, uid, DefaultBoardSkinID); !errors.Is(err, ErrInvalidParam) {
		t.Fatalf("RestoreItem(non-consumable) error = %v, want %v", err, ErrInvalidParam)
	}
}

func TestBuySkinConcurrent50GoroutinesNoOversellOrNegativeBalance(t *testing.T) {
	svc := NewService()
	ctx := context.Background()
	const uid int64 = 2001

	// Grant 15,000 points. 50 concurrent goroutines try to buy
	// skin 4 (12,000 pts) and skin 105 (12,000 pts) with unique order numbers.
	// Total cost 12,000 + 12,000 = 24,000 > 15,000, so at most ONE purchase may succeed
	// and the remaining balance must stay non-negative (3,000).
	if _, err := svc.EnsureMinPoints(ctx, uid, 15000); err != nil {
		t.Fatalf("EnsureMinPoints() error = %v", err)
	}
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
		skinID := int64(4)
		if i%2 == 1 {
			skinID = 105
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
	if remaining != 3000 {
		t.Fatalf("remaining points = %d, want 3000", remaining)
	}
}

func TestBuySkinIdempotentReplayAndDuplicateOrderConflict(t *testing.T) {
	svc := NewService()
	ctx := context.Background()
	const uid int64 = 3001
	const orderNo = "idem-uuid-001"

	if _, err := svc.EnsureMinPoints(ctx, uid, 15000); err != nil {
		t.Fatalf("EnsureMinPoints() error = %v", err)
	}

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
				SkinID:        4,
				ClientOrderNo: orderNo,
			})
			if err != nil {
				t.Errorf("BuySkin idempotent replay error = %v", err)
				return
			}
			if ord.OrderNo != orderNo || ord.SkinID != 4 || ord.RemainingPoints != 3000 {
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
	if pts != 3000 {
		t.Fatalf("points after idempotent replay = %d, want 3000", pts)
	}

	// Reusing the same order_no for a different skin must fail with ErrDuplicateOrder.
	_, err := svc.BuySkin(ctx, BuyRequest{
		UID:           uid,
		SkinID:        105,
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

	if _, err := svc.EnsureMinPoints(ctx, uid, 15000); err != nil {
		t.Fatalf("EnsureMinPoints() error = %v", err)
	}

	// Equipping an unowned skin must fail.
	if _, _, err := svc.EquipSkin(ctx, uid, 4); !errors.Is(err, ErrSkinNotOwned) {
		t.Fatalf("EquipSkin(unowned) error = %v, want %v", err, ErrSkinNotOwned)
	}
	if _, _, err := svc.EquipSkin(ctx, uid, 9999); !errors.Is(err, ErrSkinNotFound) {
		t.Fatalf("EquipSkin(missing) error = %v, want %v", err, ErrSkinNotFound)
	}

	// Buy board skin 4 (12,000 pts) and equip it; piece skin must remain 101.
	if _, err := svc.BuySkin(ctx, BuyRequest{UID: uid, SkinID: 4, ClientOrderNo: "ord-equip-4"}); err != nil {
		t.Fatalf("BuySkin(4) error = %v", err)
	}
	cat, loadout, err := svc.EquipSkin(ctx, uid, 4)
	if err != nil {
		t.Fatalf("EquipSkin(4) error = %v", err)
	}
	if cat != CategoryBoard || loadout.BoardSkinID != 4 || loadout.PieceSkinID != DefaultPieceSkinID {
		t.Fatalf("EquipSkin(4) = (%d, %+v), want board=4 piece=%d", cat, loadout, DefaultPieceSkinID)
	}

	// Verify exclusivity in ListSkins: skin 1 must be unequipped, skin 4 equipped.
	_, boards, err := svc.ListSkins(ctx, uid, CategoryBoard)
	if err != nil {
		t.Fatalf("ListSkins(CategoryBoard) error = %v", err)
	}
	equippedCount := 0
	for _, b := range boards {
		if b.Equipped {
			equippedCount++
			if b.SkinID != 4 {
				t.Errorf("equipped board skin = %d, want 4", b.SkinID)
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

func TestFileBackedRepositoryPersistenceAcrossRestartAndDevPoints(t *testing.T) {
	ctx := context.Background()
	statePath := filepath.Join(t.TempDir(), "state", "shop.json")

	// 1. 首次启动：发奖、购买皮肤、装备皮肤、为 dev 账号保底 999,999 积分。
	repo1, err := NewFileBackedRepository(statePath)
	if err != nil {
		t.Fatalf("NewFileBackedRepository(init) error = %v", err)
	}
	svc1 := NewService(WithRepository(repo1))

	const playerUID int64 = 7001
	const devUID int64 = 7002

	if _, err := svc1.EnsureMinPoints(ctx, playerUID, 15000); err != nil {
		t.Fatalf("EnsureMinPoints(player) error = %v", err)
	}
	if _, err := svc1.RewardMatch(ctx, "persist-match-1", playerUID, -90001, 1); err != nil {
		t.Fatalf("RewardMatch error = %v", err)
	}
	// playerUID 15000 + 胜场 100 = 15100，购买皮肤 4（12000 积分）后剩余 3100。
	ord, err := svc1.BuySkin(ctx, BuyRequest{
		UID:           playerUID,
		SkinID:        4,
		ClientOrderNo: "ord-persist-4",
	})
	if err != nil {
		t.Fatalf("BuySkin(4) error = %v", err)
	}
	if ord.RemainingPoints != 3100 {
		t.Fatalf("remaining points = %d, want 3100", ord.RemainingPoints)
	}
	if _, _, err := svc1.EquipSkin(ctx, playerUID, 4); err != nil {
		t.Fatalf("EquipSkin(4) error = %v", err)
	}

	devPts, err := svc1.EnsureMinPoints(ctx, devUID, DevAccountMinPoints)
	if err != nil {
		t.Fatalf("EnsureMinPoints(dev) error = %v", err)
	}
	if devPts != DevAccountMinPoints {
		t.Fatalf("dev points = %d, want %d", devPts, DevAccountMinPoints)
	}

	// 2. 模拟进程重启：从同一 JSON 文件重建仓库。
	repo2, err := NewFileBackedRepository(statePath)
	if err != nil {
		t.Fatalf("NewFileBackedRepository(reload) error = %v", err)
	}
	svc2 := NewService(WithRepository(repo2))

	gotPts, err := svc2.GetPoints(ctx, playerUID)
	if err != nil || gotPts != 3100 {
		t.Fatalf("reloaded player points = (%d, %v), want (3100, nil)", gotPts, err)
	}
	gotLoadout, err := svc2.GetLoadout(ctx, playerUID)
	if err != nil || gotLoadout.BoardSkinID != 4 || gotLoadout.PieceSkinID != DefaultPieceSkinID {
		t.Fatalf("reloaded loadout = (%+v, %v), want board=4 piece=%d", gotLoadout, err, DefaultPieceSkinID)
	}
	_, skins, err := svc2.ListSkins(ctx, playerUID, CategoryBoard)
	if err != nil {
		t.Fatalf("reloaded ListSkins error = %v", err)
	}
	var skin4Owned, skin4Equipped bool
	for _, s := range skins {
		if s.SkinID == 4 {
			skin4Owned = s.Owned
			skin4Equipped = s.Equipped
		}
	}
	if !skin4Owned || !skin4Equipped {
		t.Fatalf("reloaded skin 4 state = (owned=%v, equipped=%v), want (true, true)", skin4Owned, skin4Equipped)
	}

	// 幂等订单与已发奖对局在重启后仍保持幂等，不二次扣款/发奖。
	replayOrd, err := svc2.BuySkin(ctx, BuyRequest{
		UID:           playerUID,
		SkinID:        4,
		ClientOrderNo: "ord-persist-4",
	})
	if err != nil || !replayOrd.IdempotentHit || replayOrd.RemainingPoints != 3100 {
		t.Fatalf("reloaded idempotent buy = (%+v, %v), want idempotent hit with 3100 pts", replayOrd, err)
	}
	dupReward, err := svc2.RewardMatch(ctx, "persist-match-1", playerUID, -90001, 1)
	if err != nil || dupReward.Applied {
		t.Fatalf("reloaded duplicate reward = (%+v, %v), want Applied=false", dupReward, err)
	}

	// dev 账号重启后积分仍保留 999,999。
	gotDevPts, err := svc2.GetPoints(ctx, devUID)
	if err != nil || gotDevPts != DevAccountMinPoints {
		t.Fatalf("reloaded dev points = (%d, %v), want (%d, nil)", gotDevPts, err, DevAccountMinPoints)
	}
}

func TestRemovedSkinLoadoutFallsBackToDefaults(t *testing.T) {
	ctx := context.Background()
	statePath := filepath.Join(t.TempDir(), "state", "legacy_shop.json")
	// Simulate persisted state where user equipped now-removed skins 2 (board) and 102 (piece).
	legacyJSON := `{
  "accounts": {
    "8888": {
      "points": 500,
      "owned": [1, 2, 101, 102],
      "equipped": {
        "1": 2,
        "2": 102
      }
    }
  }
}`
	if err := atomicWriteFile(statePath, []byte(legacyJSON)); err != nil {
		t.Fatalf("write legacy state: %v", err)
	}

	repo, err := NewFileBackedRepository(statePath)
	if err != nil {
		t.Fatalf("NewFileBackedRepository(legacy) error = %v", err)
	}
	svc := NewService(WithRepository(repo))

	loadout, err := svc.GetLoadout(ctx, 8888)
	if err != nil {
		t.Fatalf("GetLoadout(8888) error = %v", err)
	}
	if loadout.BoardSkinID != DefaultBoardSkinID || loadout.PieceSkinID != DefaultPieceSkinID {
		t.Fatalf("fallback loadout = %+v, want board=%d piece=%d", loadout, DefaultBoardSkinID, DefaultPieceSkinID)
	}

	_, items, err := svc.ListSkins(ctx, 8888, CategoryUnspecified)
	if err != nil {
		t.Fatalf("ListSkins(8888) error = %v", err)
	}
	var defaultBoardEquipped, defaultPieceEquipped bool
	for _, it := range items {
		if it.SkinID == DefaultBoardSkinID && it.Equipped {
			defaultBoardEquipped = true
		}
		if it.SkinID == DefaultPieceSkinID && it.Equipped {
			defaultPieceEquipped = true
		}
	}
	if !defaultBoardEquipped || !defaultPieceEquipped {
		t.Fatalf("expected default skins equipped in ListSkins, got board=%v piece=%v", defaultBoardEquipped, defaultPieceEquipped)
	}
}

func TestRewardMatchWithRuleDifficultyTiers(t *testing.T) {
	svc := NewService()
	ctx := context.Background()

	tests := []struct {
		name      string
		matchID   string
		uid       int64
		winner    int32
		rule      MatchRewardRule
		wantDelta int64
	}{
		{"easy win", "tier-e-w", 9101, 1, MatchRewardRule{RewardEasyWinPoints, RewardEasyDrawPoints, RewardEasyLossPoints}, 30},
		{"easy draw", "tier-e-d", 9102, 0, MatchRewardRule{RewardEasyWinPoints, RewardEasyDrawPoints, RewardEasyLossPoints}, 15},
		{"easy loss", "tier-e-l", 9103, 2, MatchRewardRule{RewardEasyWinPoints, RewardEasyDrawPoints, RewardEasyLossPoints}, 10},
		{"medium win", "tier-m-w", 9104, 1, MatchRewardRule{RewardMediumWinPoints, RewardMediumDrawPoints, RewardMediumLossPoints}, 60},
		{"medium draw", "tier-m-d", 9105, 0, MatchRewardRule{RewardMediumWinPoints, RewardMediumDrawPoints, RewardMediumLossPoints}, 25},
		{"medium loss", "tier-m-l", 9106, 2, MatchRewardRule{RewardMediumWinPoints, RewardMediumDrawPoints, RewardMediumLossPoints}, 15},
		{"master win", "tier-x-w", 9107, 1, MatchRewardRule{RewardMasterWinPoints, RewardMasterDrawPoints, RewardMasterLossPoints}, 100},
		{"master draw", "tier-x-d", 9108, 0, MatchRewardRule{RewardMasterWinPoints, RewardMasterDrawPoints, RewardMasterLossPoints}, 40},
		{"master loss", "tier-x-l", 9109, 2, MatchRewardRule{RewardMasterWinPoints, RewardMasterDrawPoints, RewardMasterLossPoints}, 20},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := svc.RewardMatchWithRule(ctx, tc.matchID, tc.uid, -90001, tc.winner, tc.rule)
			if err != nil {
				t.Fatalf("RewardMatchWithRule error = %v", err)
			}
			if !res.Applied || res.RedReward != tc.wantDelta {
				t.Fatalf("res = %+v, want Applied=true RedReward=%d", res, tc.wantDelta)
			}
			pts, _ := svc.GetPoints(ctx, tc.uid)
			if pts != DefaultInitialPoints+tc.wantDelta {
				t.Fatalf("points = %d, want %d", pts, DefaultInitialPoints+tc.wantDelta)
			}
		})
	}
}
