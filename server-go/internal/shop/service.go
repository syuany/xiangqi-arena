package shop

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	skinCacheTTL     = 30 * time.Minute
	userLockPrefix   = "lock:shop:"
	rewardLockPrefix = "lock:match_reward:"
	skinCachePrefix  = "user:skin:"
)

// BuyRequest holds the idempotent parameters for purchasing a cosmetic skin.
type BuyRequest struct {
	UID           int64
	SkinID        int64
	ClientOrderNo string
}

// Option configures a Service instance.
type Option func(*Service)

// WithRepository injects a custom persistence backend (MemoryRepository or MySQLRepository).
func WithRepository(repo Repository) Option {
	return func(s *Service) {
		if repo != nil {
			s.repo = repo
		}
	}
}

// WithLocker injects a custom per-key Locker (MemoryLocker or RedisLocker).
func WithLocker(locker Locker) Option {
	return func(s *Service) {
		if locker != nil {
			s.locker = locker
		}
	}
}

// WithRedisCache enables Redis read-through and write-through caching of user
// skin loadouts under key `user:skin:{uid}`.
func WithRedisCache(client *redis.Client) Option {
	return func(s *Service) {
		s.cache = client
	}
}

// WithLockTTL sets the distributed lock lease duration for shop mutations.
func WithLockTTL(ttl time.Duration) Option {
	return func(s *Service) {
		if ttl > 0 {
			s.lockTTL = ttl
		}
	}
}

// Service implements concurrency-safe points wallet operations, idempotent skin
// purchases, exclusive per-category skin equipping, and match points rewards.
type Service struct {
	repo    Repository
	locker  Locker
	cache   *redis.Client
	lockTTL time.Duration
}

// NewService creates a shop Service defaulting to in-memory storage and locks.
func NewService(opts ...Option) *Service {
	s := &Service{
		repo:    NewMemoryRepository(),
		locker:  NewMemoryLocker(),
		lockTTL: defaultLockTTL,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// ListSkins returns the user's current points balance and shop catalog items.
func (s *Service) ListSkins(ctx context.Context, uid int64, category SkinCategory) (int64, []SkinItem, error) {
	if uid <= 0 {
		return 0, nil, ErrInvalidParam
	}
	return s.repo.ListSkins(ctx, uid, category)
}

// BuySkin acquires the per-user lock and atomically executes an idempotent
// points deduction and inventory grant.
func (s *Service) BuySkin(ctx context.Context, req BuyRequest) (Order, error) {
	req.ClientOrderNo = strings.TrimSpace(req.ClientOrderNo)
	if req.UID <= 0 || req.SkinID <= 0 || req.ClientOrderNo == "" {
		return Order{}, ErrInvalidParam
	}

	unlock, err := s.locker.Lock(ctx, fmt.Sprintf("%s%d", userLockPrefix, req.UID), s.lockTTL)
	if err != nil {
		return Order{}, err
	}
	defer unlock()

	return s.repo.BuySkinTx(ctx, req)
}

// EquipSkin acquires the per-user lock, verifies skin ownership, switches the
// equipped skin for its category, and refreshes the optional Redis cache.
func (s *Service) EquipSkin(ctx context.Context, uid, skinID int64) (SkinCategory, Loadout, error) {
	if uid <= 0 || skinID <= 0 {
		return CategoryUnspecified, Loadout{}, ErrInvalidParam
	}

	unlock, err := s.locker.Lock(ctx, fmt.Sprintf("%s%d", userLockPrefix, uid), s.lockTTL)
	if err != nil {
		return CategoryUnspecified, Loadout{}, err
	}
	defer unlock()

	cat, loadout, err := s.repo.EquipSkinTx(ctx, uid, skinID)
	if err != nil {
		return CategoryUnspecified, Loadout{}, err
	}
	s.writeLoadoutCache(ctx, uid, loadout)
	return cat, loadout, nil
}

// ConsumeItem acquires the per-user lock, verifies the player holds at least
// one instance of the consumable item, decrements its count, and returns the
// remaining count.
func (s *Service) ConsumeItem(ctx context.Context, uid, itemID int64) (int, error) {
	if uid <= 0 || itemID <= 0 {
		return 0, ErrInvalidParam
	}

	unlock, err := s.locker.Lock(ctx, fmt.Sprintf("%s%d", userLockPrefix, uid), s.lockTTL)
	if err != nil {
		return 0, err
	}
	defer unlock()

	return s.repo.ConsumeItemTx(ctx, uid, itemID)
}

// RestoreItem acquires the per-user lock and restores one instance of the
// specified consumable item (used for compensation when a post-consume step fails).
func (s *Service) RestoreItem(ctx context.Context, uid, itemID int64) (int, error) {
	if uid <= 0 || itemID <= 0 {
		return 0, ErrInvalidParam
	}

	unlock, err := s.locker.Lock(ctx, fmt.Sprintf("%s%d", userLockPrefix, uid), s.lockTTL)
	if err != nil {
		return 0, err
	}
	defer unlock()

	return s.repo.RestoreItemTx(ctx, uid, itemID)
}

// GetLoadout returns the player's currently equipped skin loadout, consulting
// the Redis cache when configured.
func (s *Service) GetLoadout(ctx context.Context, uid int64) (Loadout, error) {
	if uid <= 0 {
		return DefaultLoadout(), nil
	}
	if cached, ok := s.readLoadoutCache(ctx, uid); ok {
		return cached, nil
	}
	loadout, err := s.repo.GetLoadout(ctx, uid)
	if err != nil {
		return DefaultLoadout(), err
	}
	s.writeLoadoutCache(ctx, uid, loadout)
	return loadout, nil
}

// GetPoints returns the player's current points balance.
func (s *Service) GetPoints(ctx context.Context, uid int64) (int64, error) {
	if uid <= 0 {
		return 0, ErrInvalidParam
	}
	return s.repo.GetPoints(ctx, uid)
}

// EnsureMinPoints acquires the per-user lock and guarantees the player's wallet
// holds at least minPoints (used for developer test accounts).
func (s *Service) EnsureMinPoints(ctx context.Context, uid, minPoints int64) (int64, error) {
	if uid <= 0 || minPoints < 0 {
		return 0, ErrInvalidParam
	}
	unlock, err := s.locker.Lock(ctx, fmt.Sprintf("%s%d", userLockPrefix, uid), s.lockTTL)
	if err != nil {
		return 0, err
	}
	defer unlock()

	return s.repo.EnsureMinPoints(ctx, uid, minPoints)
}

// AddPoints acquires the per-user lock and atomically adds delta (> 0) to the
// player's points balance, returning the updated total.
func (s *Service) AddPoints(ctx context.Context, uid, delta int64) (int64, error) {
	if uid <= 0 || delta <= 0 {
		return 0, ErrInvalidParam
	}
	unlock, err := s.locker.Lock(ctx, fmt.Sprintf("%s%d", userLockPrefix, uid), s.lockTTL)
	if err != nil {
		return 0, err
	}
	defer unlock()

	return s.repo.AddPoints(ctx, uid, delta)
}

// RewardMatch idempotently distributes default post-match points (+100 win /
// +40 draw / +20 loss) keyed by matchID.
func (s *Service) RewardMatch(ctx context.Context, matchID string, redUID, blackUID int64, winner int32) (MatchReward, error) {
	return s.RewardMatchWithRule(ctx, matchID, redUID, blackUID, winner, DefaultMatchRewardRule())
}

// RewardMatchWithRule idempotently distributes post-match points keyed by
// matchID using the specified win/draw/loss reward rule.
func (s *Service) RewardMatchWithRule(ctx context.Context, matchID string, redUID, blackUID int64, winner int32, rule MatchRewardRule) (MatchReward, error) {
	matchID = strings.TrimSpace(matchID)
	if matchID == "" {
		return MatchReward{}, ErrInvalidParam
	}

	unlock, err := s.locker.Lock(ctx, rewardLockPrefix+matchID, s.lockTTL)
	if err != nil {
		return MatchReward{}, err
	}
	defer unlock()

	return s.repo.RewardMatchWithRuleTx(ctx, matchID, redUID, blackUID, winner, rule)
}

func (s *Service) readLoadoutCache(ctx context.Context, uid int64) (Loadout, bool) {
	if s.cache == nil {
		return Loadout{}, false
	}
	raw, err := s.cache.Get(ctx, fmt.Sprintf("%s%d", skinCachePrefix, uid)).Bytes()
	if err != nil {
		return Loadout{}, false
	}
	var out Loadout
	if err := json.Unmarshal(raw, &out); err != nil {
		return Loadout{}, false
	}
	return out, true
}

func (s *Service) writeLoadoutCache(ctx context.Context, uid int64, loadout Loadout) {
	if s.cache == nil {
		return
	}
	raw, err := json.Marshal(loadout)
	if err != nil {
		return
	}
	_ = s.cache.Set(ctx, fmt.Sprintf("%s%d", skinCachePrefix, uid), raw, skinCacheTTL).Err()
}
