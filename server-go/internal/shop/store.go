package shop

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// SkinCategory identifies the cosmetic slot a skin belongs to.
type SkinCategory int32

const (
	// CategoryUnspecified matches all skin categories in list queries.
	CategoryUnspecified SkinCategory = 0
	// CategoryBoard identifies board visual themes.
	CategoryBoard SkinCategory = 1
	// CategoryPiece identifies chess piece visual themes.
	CategoryPiece SkinCategory = 2
	// CategoryAvatarFrame identifies avatar frame cosmetics.
	CategoryAvatarFrame SkinCategory = 3
	// CategoryItem identifies consumable utility items (e.g., rename card).
	CategoryItem SkinCategory = 4
)

const (
	// DefaultInitialPoints is the starting balance granted to new users.
	DefaultInitialPoints int64 = 1000
	// DevAccountMinPoints is the minimum balance guaranteed for configured dev accounts.
	DevAccountMinPoints int64 = 999999
	// DefaultBoardSkinID is the default owned and equipped board theme.
	DefaultBoardSkinID int64 = 1
	// DefaultPieceSkinID is the default owned and equipped piece theme.
	DefaultPieceSkinID int64 = 101
	// RenameCardSkinID is the catalog identifier for the consumable rename card item.
	RenameCardSkinID int64 = 3001

	// RewardWinPoints is the default (Master) match settlement points reward for a win.
	RewardWinPoints int64 = 100
	// RewardDrawPoints is the default (Master) match settlement points reward for a draw.
	RewardDrawPoints int64 = 40
	// RewardLossPoints is the default (Master) match settlement points reward for a loss.
	RewardLossPoints int64 = 20

	// PvE Easy tier rewards.
	RewardEasyWinPoints  int64 = 30
	RewardEasyDrawPoints int64 = 15
	RewardEasyLossPoints int64 = 10

	// PvE Medium tier rewards.
	RewardMediumWinPoints  int64 = 60
	RewardMediumDrawPoints int64 = 25
	RewardMediumLossPoints int64 = 15

	// PvE Master tier rewards.
	RewardMasterWinPoints  int64 = 100
	RewardMasterDrawPoints int64 = 40
	RewardMasterLossPoints int64 = 20
)

// MatchRewardRule defines per-match win/draw/loss points rewards.
type MatchRewardRule struct {
	WinPoints  int64
	DrawPoints int64
	LossPoints int64
}

// DefaultMatchRewardRule returns the standard Master-tier reward rule.
func DefaultMatchRewardRule() MatchRewardRule {
	return MatchRewardRule{
		WinPoints:  RewardWinPoints,
		DrawPoints: RewardDrawPoints,
		LossPoints: RewardLossPoints,
	}
}

var (
	// ErrInvalidParam indicates missing or malformed request fields.
	ErrInvalidParam = errors.New("invalid shop parameter")
	// ErrSkinNotFound indicates the requested skin does not exist or is inactive.
	ErrSkinNotFound = errors.New("skin not found")
	// ErrSkinAlreadyOwned indicates the user already owns the requested skin.
	ErrSkinAlreadyOwned = errors.New("skin already owned")
	// ErrSkinNotOwned indicates the user tried to equip an unowned skin.
	ErrSkinNotOwned = errors.New("skin not owned")
	// ErrInsufficientPoints indicates the user lacks enough points for purchase.
	ErrInsufficientPoints = errors.New("insufficient points")
	// ErrDuplicateOrder indicates a client_order_no was reused for a different purchase.
	ErrDuplicateOrder = errors.New("duplicate order number")
)

// SkinItem describes a shop catalog skin or item along with the viewer's ownership state.
type SkinItem struct {
	SkinID      int64        `json:"skin_id"`
	Name        string       `json:"name"`
	Category    SkinCategory `json:"category"`
	PricePoints int64        `json:"price_points"`
	AssetKey    string       `json:"asset_key"`
	Owned       bool         `json:"owned"`
	Equipped    bool         `json:"equipped"`
	Consumable  bool         `json:"consumable,omitempty"`
	OwnedCount  int          `json:"owned_count,omitempty"`
	Description string       `json:"description,omitempty"`
}

// Loadout represents a player's currently equipped cosmetic skin IDs.
type Loadout struct {
	BoardSkinID   int64 `json:"board_skin_id"`
	PieceSkinID   int64 `json:"piece_skin_id"`
	AvatarFrameID int64 `json:"avatar_frame_id,omitempty"`
}

// DefaultLoadout returns the starter skin loadout assigned to every player.
func DefaultLoadout() Loadout {
	return Loadout{
		BoardSkinID: DefaultBoardSkinID,
		PieceSkinID: DefaultPieceSkinID,
	}
}

// Order records a completed or idempotently replayed skin purchase.
type Order struct {
	OrderNo         string `json:"order_no"`
	UID             int64  `json:"uid"`
	SkinID          int64  `json:"skin_id"`
	CostPoints      int64  `json:"cost_points"`
	RemainingPoints int64  `json:"remaining_points"`
	IdempotentHit   bool   `json:"idempotent_hit,omitempty"`
}

// MatchReward summarizes the idempotent post-match points settlement.
type MatchReward struct {
	MatchID          string `json:"match_id"`
	RedUID           int64  `json:"red_uid"`
	BlackUID         int64  `json:"black_uid"`
	RedReward        int64  `json:"red_reward"`
	BlackReward      int64  `json:"black_reward"`
	RedTotalPoints   int64  `json:"red_total_points"`
	BlackTotalPoints int64  `json:"black_total_points"`
	Applied          bool   `json:"applied"`
}

// Repository abstracts atomic wallet, catalog, inventory, and order persistence.
type Repository interface {
	ListSkins(ctx context.Context, uid int64, category SkinCategory) (int64, []SkinItem, error)
	BuySkinTx(ctx context.Context, req BuyRequest) (Order, error)
	EquipSkinTx(ctx context.Context, uid, skinID int64) (SkinCategory, Loadout, error)
	ConsumeItemTx(ctx context.Context, uid, itemID int64) (int, error)
	RestoreItemTx(ctx context.Context, uid, itemID int64) (int, error)
	GetLoadout(ctx context.Context, uid int64) (Loadout, error)
	GetPoints(ctx context.Context, uid int64) (int64, error)
	EnsureMinPoints(ctx context.Context, uid, minPoints int64) (int64, error)
	AddPoints(ctx context.Context, uid, delta int64) (int64, error)
	RewardMatchTx(ctx context.Context, matchID string, redUID, blackUID int64, winner int32) (MatchReward, error)
	RewardMatchWithRuleTx(ctx context.Context, matchID string, redUID, blackUID int64, winner int32, rule MatchRewardRule) (MatchReward, error)
}

type skinCatalogEntry struct {
	SkinID      int64
	Name        string
	Category    SkinCategory
	PricePoints int64
	AssetKey    string
	Consumable  bool
	Description string
	Active      bool
}

// defaultCatalogSkins mirrors deploy/sql/001_init.sql seed data plus consumable items.
func defaultCatalogSkins() []skinCatalogEntry {
	return []skinCatalogEntry{
		{SkinID: 1, Name: "经典红木棋盘", Category: CategoryBoard, PricePoints: 0, AssetKey: "board_classic_wood", Active: true},
		{SkinID: 3, Name: "墨玉鎏金棋盘", Category: CategoryBoard, PricePoints: 13500, AssetKey: "board_jade_gold", Active: true},
		{SkinID: 4, Name: "游园惊梦棋盘", Category: CategoryBoard, PricePoints: 12000, AssetKey: "board_peony_garden", Active: true},
		{SkinID: 5, Name: "鎏金岁月棋盘", Category: CategoryBoard, PricePoints: 15000, AssetKey: "board_gilded_years", Active: true},
		{SkinID: 6, Name: "龙腾天坛棋盘", Category: CategoryBoard, PricePoints: 16500, AssetKey: "board_dragon_tiantan", Active: true},
		{SkinID: 7, Name: "皮影戏棋盘", Category: CategoryBoard, PricePoints: 19500, AssetKey: "board_shadow_puppet", Active: true},
		{SkinID: 8, Name: "朱漆雕龙棋盘", Category: CategoryBoard, PricePoints: 18000, AssetKey: "board_cinnabar_dragon", Active: true},
		{SkinID: 9, Name: "问道武当棋盘", Category: CategoryBoard, PricePoints: 20000, AssetKey: "board_wudang_ink", Active: true},
		{SkinID: 10, Name: "盘古开天棋盘", Category: CategoryBoard, PricePoints: 22000, AssetKey: "board_pangu_stone", Active: true},
		{SkinID: 101, Name: "传统檀木棋子", Category: CategoryPiece, PricePoints: 0, AssetKey: "piece_classic_wood", Active: true},
		{SkinID: 104, Name: "宋韵通宝棋子", Category: CategoryPiece, PricePoints: 13500, AssetKey: "piece_song_coin", Active: true},
		{SkinID: 105, Name: "林间石径棋子", Category: CategoryPiece, PricePoints: 12000, AssetKey: "piece_forest_stone", Active: true},
		{SkinID: 106, Name: "烽火棋驹棋子", Category: CategoryPiece, PricePoints: 16500, AssetKey: "piece_beacon_gold", Active: true},
		{SkinID: 107, Name: "墨染武当棋子", Category: CategoryPiece, PricePoints: 20000, AssetKey: "piece_wudang_ink", Active: true},
		{
			SkinID:      RenameCardSkinID,
			Name:        "改名卡",
			Category:    CategoryItem,
			PricePoints: 500,
			AssetKey:    "item_rename_card",
			Consumable:  true,
			Description: "",
			Active:      true,
		},
	}
}

type memoryUserAccount struct {
	points     int64
	owned      map[int64]bool
	itemCounts map[int64]int
	equipped   map[SkinCategory]int64
}

type persistedShopAccount struct {
	Points     int64                  `json:"points"`
	Owned      []int64                `json:"owned"`
	ItemCounts map[int64]int          `json:"item_counts,omitempty"`
	Equipped   map[SkinCategory]int64 `json:"equipped"`
}

type persistedShopState struct {
	Accounts       map[int64]persistedShopAccount `json:"accounts"`
	Orders         map[string]Order               `json:"orders"`
	SettledMatches map[string]MatchReward         `json:"settled_matches"`
}

// MemoryRepository is a zero-dependency thread-safe Repository preloaded with
// the 14 skins from deploy/sql/001_init.sql and optional atomic JSON file
// persistence across restarts.
type MemoryRepository struct {
	mu             sync.Mutex
	stateFile      string
	catalog        map[int64]skinCatalogEntry
	catalogOrder   []int64
	accounts       map[int64]*memoryUserAccount
	orders         map[string]Order
	settledMatches map[string]MatchReward
}

// NewMemoryRepository creates an in-memory MemoryRepository seeded with default skins.
func NewMemoryRepository() *MemoryRepository {
	seeds := defaultCatalogSkins()
	catalog := make(map[int64]skinCatalogEntry, len(seeds))
	order := make([]int64, 0, len(seeds))
	for _, s := range seeds {
		catalog[s.SkinID] = s
		order = append(order, s.SkinID)
	}
	return &MemoryRepository{
		catalog:        catalog,
		catalogOrder:   order,
		accounts:       make(map[int64]*memoryUserAccount),
		orders:         make(map[string]Order),
		settledMatches: make(map[string]MatchReward),
	}
}

// NewFileBackedRepository creates a MemoryRepository backed by an atomic JSON
// state file at filePath. Existing wallet points, owned/equipped skins,
// idempotent orders, and settled match rewards are loaded automatically on startup.
func NewFileBackedRepository(filePath string) (*MemoryRepository, error) {
	repo := NewMemoryRepository()
	cleaned := strings.TrimSpace(filePath)
	if cleaned == "" {
		return repo, nil
	}
	repo.stateFile = cleaned
	if err := repo.loadFromDisk(); err != nil {
		return nil, err
	}
	return repo, nil
}

func (r *MemoryRepository) loadFromDisk() error {
	raw, err := os.ReadFile(r.stateFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read shop state file %q: %w", r.stateFile, err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var st persistedShopState
	if err := json.Unmarshal(raw, &st); err != nil {
		return fmt.Errorf("parse shop state file %q: %w", r.stateFile, err)
	}
	for uid, pa := range st.Accounts {
		if uid <= 0 {
			continue
		}
		owned := make(map[int64]bool, len(pa.Owned)+2)
		owned[DefaultBoardSkinID] = true
		owned[DefaultPieceSkinID] = true
		for _, sid := range pa.Owned {
			if sid > 0 {
				owned[sid] = true
			}
		}
		itemCounts := make(map[int64]int, len(pa.ItemCounts))
		for itemID, count := range pa.ItemCounts {
			if itemID > 0 && count > 0 {
				itemCounts[itemID] = count
			}
		}
		equipped := make(map[SkinCategory]int64, len(pa.Equipped)+2)
		equipped[CategoryBoard] = DefaultBoardSkinID
		equipped[CategoryPiece] = DefaultPieceSkinID
		for cat, sid := range pa.Equipped {
			if sid > 0 && owned[sid] {
				if entry, exists := r.catalog[sid]; exists && entry.Active && !entry.Consumable && entry.Category == cat {
					equipped[cat] = sid
				}
			}
		}
		r.accounts[uid] = &memoryUserAccount{
			points:     pa.Points,
			owned:      owned,
			itemCounts: itemCounts,
			equipped:   equipped,
		}
	}
	for ordNo, ord := range st.Orders {
		if ordNo != "" {
			r.orders[ordNo] = ord
		}
	}
	for matchID, reward := range st.SettledMatches {
		if matchID != "" {
			r.settledMatches[matchID] = reward
		}
	}
	return nil
}

func (r *MemoryRepository) persistLocked() error {
	if r.stateFile == "" {
		return nil
	}
	st := persistedShopState{
		Accounts:       make(map[int64]persistedShopAccount, len(r.accounts)),
		Orders:         make(map[string]Order, len(r.orders)),
		SettledMatches: make(map[string]MatchReward, len(r.settledMatches)),
	}
	for uid, acc := range r.accounts {
		owned := make([]int64, 0, len(acc.owned))
		for sid, ok := range acc.owned {
			if ok {
				owned = append(owned, sid)
			}
		}
		sort.Slice(owned, func(i, j int) bool { return owned[i] < owned[j] })
		var itemCounts map[int64]int
		if len(acc.itemCounts) > 0 {
			itemCounts = make(map[int64]int, len(acc.itemCounts))
			for itemID, count := range acc.itemCounts {
				if count > 0 {
					itemCounts[itemID] = count
				}
			}
		}
		equipped := make(map[SkinCategory]int64, len(acc.equipped))
		for cat, sid := range acc.equipped {
			equipped[cat] = sid
		}
		st.Accounts[uid] = persistedShopAccount{
			Points:     acc.points,
			Owned:      owned,
			ItemCounts: itemCounts,
			Equipped:   equipped,
		}
	}
	for k, v := range r.orders {
		st.Orders[k] = v
	}
	for k, v := range r.settledMatches {
		st.SettledMatches[k] = v
	}

	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal shop state: %w", err)
	}
	return atomicWriteFile(r.stateFile, raw)
}

func atomicWriteFile(targetPath string, data []byte) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create state dir %q: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".shop-state-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp state file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp state file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp state file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp state file: %w", err)
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		return fmt.Errorf("rename temp state file to %q: %w", targetPath, err)
	}
	cleanup = false
	return nil
}

func (r *MemoryRepository) ensureAccountLocked(uid int64) (*memoryUserAccount, bool) {
	acc, ok := r.accounts[uid]
	if !ok {
		acc = &memoryUserAccount{
			points: DefaultInitialPoints,
			owned: map[int64]bool{
				DefaultBoardSkinID: true,
				DefaultPieceSkinID: true,
			},
			itemCounts: make(map[int64]int),
			equipped: map[SkinCategory]int64{
				CategoryBoard: DefaultBoardSkinID,
				CategoryPiece: DefaultPieceSkinID,
			},
		}
		r.accounts[uid] = acc
		return acc, true
	}
	if acc.itemCounts == nil {
		acc.itemCounts = make(map[int64]int)
	}
	return acc, false
}

func (r *MemoryRepository) isValidActiveSkinLocked(skinID int64, cat SkinCategory) bool {
	if skinID <= 0 {
		return false
	}
	entry, ok := r.catalog[skinID]
	return ok && entry.Active && entry.Category == cat
}

func (r *MemoryRepository) loadoutLocked(acc *memoryUserAccount) Loadout {
	boardID := acc.equipped[CategoryBoard]
	if !r.isValidActiveSkinLocked(boardID, CategoryBoard) {
		boardID = DefaultBoardSkinID
	}
	pieceID := acc.equipped[CategoryPiece]
	if !r.isValidActiveSkinLocked(pieceID, CategoryPiece) {
		pieceID = DefaultPieceSkinID
	}
	avatarFrameID := acc.equipped[CategoryAvatarFrame]
	if avatarFrameID > 0 && !r.isValidActiveSkinLocked(avatarFrameID, CategoryAvatarFrame) {
		avatarFrameID = 0
	}
	return Loadout{
		BoardSkinID:   boardID,
		PieceSkinID:   pieceID,
		AvatarFrameID: avatarFrameID,
	}
}

// ListSkins returns the user's current points and matching catalog skins.
func (r *MemoryRepository) ListSkins(_ context.Context, uid int64, category SkinCategory) (int64, []SkinItem, error) {
	if uid <= 0 {
		return 0, nil, ErrInvalidParam
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	acc, created := r.ensureAccountLocked(uid)
	if created {
		if err := r.persistLocked(); err != nil {
			return 0, nil, err
		}
	}
	loadout := r.loadoutLocked(acc)
	items := make([]SkinItem, 0, len(r.catalogOrder))
	for _, id := range r.catalogOrder {
		entry := r.catalog[id]
		if !entry.Active {
			continue
		}
		if category != CategoryUnspecified && entry.Category != category {
			continue
		}
		equipped := false
		if !entry.Consumable {
			switch entry.Category {
			case CategoryBoard:
				equipped = loadout.BoardSkinID == entry.SkinID
			case CategoryPiece:
				equipped = loadout.PieceSkinID == entry.SkinID
			case CategoryAvatarFrame:
				equipped = loadout.AvatarFrameID == entry.SkinID
			default:
				equipped = acc.equipped[entry.Category] == entry.SkinID
			}
		}
		owned := acc.owned[entry.SkinID]
		ownedCount := 0
		if entry.Consumable {
			ownedCount = acc.itemCounts[entry.SkinID]
			owned = ownedCount > 0
		}
		items = append(items, SkinItem{
			SkinID:      entry.SkinID,
			Name:        entry.Name,
			Category:    entry.Category,
			PricePoints: entry.PricePoints,
			AssetKey:    entry.AssetKey,
			Owned:       owned,
			Equipped:    equipped,
			Consumable:  entry.Consumable,
			OwnedCount:  ownedCount,
			Description: entry.Description,
		})
	}
	return acc.points, items, nil
}

// BuySkinTx atomically validates idempotency, ownership, and balance before
// deducting points and granting the skin.
func (r *MemoryRepository) BuySkinTx(_ context.Context, req BuyRequest) (Order, error) {
	if req.UID <= 0 || req.SkinID <= 0 || req.ClientOrderNo == "" {
		return Order{}, ErrInvalidParam
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	acc, created := r.ensureAccountLocked(req.UID)
	if existing, dup := r.orders[req.ClientOrderNo]; dup {
		if existing.UID == req.UID && existing.SkinID == req.SkinID {
			if created {
				_ = r.persistLocked()
			}
			existing.RemainingPoints = acc.points
			existing.IdempotentHit = true
			return existing, nil
		}
		return Order{}, ErrDuplicateOrder
	}

	skin, ok := r.catalog[req.SkinID]
	if !ok || !skin.Active {
		return Order{}, ErrSkinNotFound
	}
	if !skin.Consumable && acc.owned[req.SkinID] {
		return Order{}, ErrSkinAlreadyOwned
	}
	if acc.points < skin.PricePoints {
		return Order{}, ErrInsufficientPoints
	}

	acc.points -= skin.PricePoints
	if skin.Consumable {
		acc.itemCounts[req.SkinID]++
	} else {
		acc.owned[req.SkinID] = true
	}

	order := Order{
		OrderNo:         req.ClientOrderNo,
		UID:             req.UID,
		SkinID:          req.SkinID,
		CostPoints:      skin.PricePoints,
		RemainingPoints: acc.points,
	}
	r.orders[req.ClientOrderNo] = order
	if err := r.persistLocked(); err != nil {
		return Order{}, err
	}
	return order, nil
}

// EquipSkinTx verifies ownership and switches the equipped skin for that
// skin's category exclusively.
func (r *MemoryRepository) EquipSkinTx(_ context.Context, uid, skinID int64) (SkinCategory, Loadout, error) {
	if uid <= 0 || skinID <= 0 {
		return CategoryUnspecified, Loadout{}, ErrInvalidParam
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	acc, _ := r.ensureAccountLocked(uid)
	skin, ok := r.catalog[skinID]
	if !ok || !skin.Active {
		return CategoryUnspecified, Loadout{}, ErrSkinNotFound
	}
	if skin.Consumable || skin.Category == CategoryItem {
		return CategoryUnspecified, Loadout{}, ErrInvalidParam
	}
	if !acc.owned[skinID] {
		return CategoryUnspecified, Loadout{}, ErrSkinNotOwned
	}
	acc.equipped[skin.Category] = skinID
	if err := r.persistLocked(); err != nil {
		return CategoryUnspecified, Loadout{}, err
	}
	return skin.Category, r.loadoutLocked(acc), nil
}

// ConsumeItemTx atomically verifies ownership of a consumable item, decrements
// its count by 1, persists state, and returns the remaining owned count.
func (r *MemoryRepository) ConsumeItemTx(_ context.Context, uid, itemID int64) (int, error) {
	if uid <= 0 || itemID <= 0 {
		return 0, ErrInvalidParam
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	skin, ok := r.catalog[itemID]
	if !ok || !skin.Active {
		return 0, ErrSkinNotFound
	}
	if !skin.Consumable {
		return 0, ErrInvalidParam
	}
	acc, _ := r.ensureAccountLocked(uid)
	if acc.itemCounts[itemID] <= 0 {
		return 0, ErrSkinNotOwned
	}
	acc.itemCounts[itemID]--
	remaining := acc.itemCounts[itemID]
	if remaining == 0 {
		delete(acc.itemCounts, itemID)
	}
	if err := r.persistLocked(); err != nil {
		acc.itemCounts[itemID] = remaining + 1
		return 0, err
	}
	return remaining, nil
}

// RestoreItemTx atomically increments a consumable item's count by 1 (used as
// compensation when a downstream side effect fails after consumption) and
// persists the updated inventory.
func (r *MemoryRepository) RestoreItemTx(_ context.Context, uid, itemID int64) (int, error) {
	if uid <= 0 || itemID <= 0 {
		return 0, ErrInvalidParam
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	skin, ok := r.catalog[itemID]
	if !ok || !skin.Active {
		return 0, ErrSkinNotFound
	}
	if !skin.Consumable {
		return 0, ErrInvalidParam
	}
	acc, _ := r.ensureAccountLocked(uid)
	acc.itemCounts[itemID]++
	updated := acc.itemCounts[itemID]
	if err := r.persistLocked(); err != nil {
		acc.itemCounts[itemID]--
		if acc.itemCounts[itemID] <= 0 {
			delete(acc.itemCounts, itemID)
		}
		return 0, err
	}
	return updated, nil
}

// GetLoadout returns the user's equipped board and piece skin IDs.
func (r *MemoryRepository) GetLoadout(_ context.Context, uid int64) (Loadout, error) {
	if uid <= 0 {
		return DefaultLoadout(), nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	acc, created := r.ensureAccountLocked(uid)
	if created {
		if err := r.persistLocked(); err != nil {
			return DefaultLoadout(), err
		}
	}
	return r.loadoutLocked(acc), nil
}

// GetPoints returns the user's current wallet balance.
func (r *MemoryRepository) GetPoints(_ context.Context, uid int64) (int64, error) {
	if uid <= 0 {
		return 0, ErrInvalidParam
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	acc, created := r.ensureAccountLocked(uid)
	if created {
		if err := r.persistLocked(); err != nil {
			return 0, err
		}
	}
	return acc.points, nil
}

// EnsureMinPoints raises the user's wallet balance to at least minPoints and
// persists the updated balance when changed.
func (r *MemoryRepository) EnsureMinPoints(_ context.Context, uid, minPoints int64) (int64, error) {
	if uid <= 0 || minPoints < 0 {
		return 0, ErrInvalidParam
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	acc, created := r.ensureAccountLocked(uid)
	changed := created
	if acc.points < minPoints {
		acc.points = minPoints
		changed = true
	}
	if changed {
		if err := r.persistLocked(); err != nil {
			return 0, err
		}
	}
	return acc.points, nil
}

// AddPoints adds a positive delta to the user's wallet balance and persists it.
func (r *MemoryRepository) AddPoints(_ context.Context, uid, delta int64) (int64, error) {
	if uid <= 0 || delta <= 0 {
		return 0, ErrInvalidParam
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	acc, _ := r.ensureAccountLocked(uid)
	acc.points += delta
	if err := r.persistLocked(); err != nil {
		return 0, err
	}
	return acc.points, nil
}

// RewardMatchTx idempotently grants default post-match points for matchID.
func (r *MemoryRepository) RewardMatchTx(ctx context.Context, matchID string, redUID, blackUID int64, winner int32) (MatchReward, error) {
	return r.RewardMatchWithRuleTx(ctx, matchID, redUID, blackUID, winner, DefaultMatchRewardRule())
}

// RewardMatchWithRuleTx idempotently grants post-match points for matchID using rule.
func (r *MemoryRepository) RewardMatchWithRuleTx(_ context.Context, matchID string, redUID, blackUID int64, winner int32, rule MatchRewardRule) (MatchReward, error) {
	if matchID == "" {
		return MatchReward{}, ErrInvalidParam
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if prev, exists := r.settledMatches[matchID]; exists {
		prev.Applied = false
		return prev, nil
	}

	redDelta, blackDelta := matchPointsDeltaWithRule(winner, rule)
	res := MatchReward{
		MatchID:  matchID,
		RedUID:   redUID,
		BlackUID: blackUID,
		Applied:  true,
	}
	if redUID > 0 {
		acc, _ := r.ensureAccountLocked(redUID)
		acc.points += redDelta
		res.RedReward = redDelta
		res.RedTotalPoints = acc.points
	}
	if blackUID > 0 && blackUID != redUID {
		acc, _ := r.ensureAccountLocked(blackUID)
		acc.points += blackDelta
		res.BlackReward = blackDelta
		res.BlackTotalPoints = acc.points
	}

	r.settledMatches[matchID] = res
	if err := r.persistLocked(); err != nil {
		return MatchReward{}, err
	}
	return res, nil
}

func matchPointsDeltaWithRule(winner int32, rule MatchRewardRule) (redDelta, blackDelta int64) {
	switch winner {
	case 1:
		return rule.WinPoints, rule.LossPoints
	case 2:
		return rule.LossPoints, rule.WinPoints
	default:
		return rule.DrawPoints, rule.DrawPoints
	}
}

// MySQLRepository implements production transactional shop persistence against
// the MySQL 8.0 schema in deploy/sql/001_init.sql.
type MySQLRepository struct {
	db *sql.DB
}

// NewMySQLRepository creates a MySQLRepository backed by the given *sql.DB.
func NewMySQLRepository(db *sql.DB) *MySQLRepository {
	return &MySQLRepository{db: db}
}

func (r *MySQLRepository) ensureWalletTx(ctx context.Context, tx *sql.Tx, uid int64) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT IGNORE INTO user_wallets (uid, points) VALUES (?, ?)`,
		uid, DefaultInitialPoints,
	); err != nil {
		return fmt.Errorf("init user wallet: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT IGNORE INTO user_inventory (uid, skin_id, equipped) VALUES (?, ?, 1), (?, ?, 1)`,
		uid, DefaultBoardSkinID, uid, DefaultPieceSkinID,
	); err != nil {
		return fmt.Errorf("init starter inventory: %w", err)
	}
	return nil
}

// ListSkins queries the user's wallet balance and catalog skins from MySQL.
func (r *MySQLRepository) ListSkins(ctx context.Context, uid int64, category SkinCategory) (int64, []SkinItem, error) {
	if r.db == nil || uid <= 0 {
		return 0, nil, ErrInvalidParam
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := r.ensureWalletTx(ctx, tx, uid); err != nil {
		return 0, nil, err
	}

	var points int64
	if err := tx.QueryRowContext(ctx, `SELECT points FROM user_wallets WHERE uid = ?`, uid).Scan(&points); err != nil {
		return 0, nil, err
	}
	loadout, err := r.queryLoadoutTx(ctx, tx, uid)
	if err != nil {
		return 0, nil, err
	}

	query := `
		SELECT s.skin_id, s.name, s.category, s.price_points, s.asset_key,
		       COALESCE(ui.quantity, 0) AS qty
		FROM skins s
		LEFT JOIN user_inventory ui ON ui.skin_id = s.skin_id AND ui.uid = ?
		WHERE s.is_active = 1`
	args := []any{uid}
	if category != CategoryUnspecified {
		query += ` AND s.category = ?`
		args = append(args, int32(category))
	}
	query += ` ORDER BY s.skin_id ASC`

	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()

	var items []SkinItem
	for rows.Next() {
		var (
			it  SkinItem
			cat int32
			qty int
		)
		if scanErr := rows.Scan(&it.SkinID, &it.Name, &cat, &it.PricePoints, &it.AssetKey, &qty); scanErr != nil {
			return 0, nil, scanErr
		}
		it.Category = SkinCategory(cat)
		it.Consumable = it.Category == CategoryItem
		it.OwnedCount = qty
		it.Owned = qty > 0
		switch it.Category {
		case CategoryBoard:
			it.Equipped = loadout.BoardSkinID == it.SkinID
		case CategoryPiece:
			it.Equipped = loadout.PieceSkinID == it.SkinID
		case CategoryAvatarFrame:
			it.Equipped = loadout.AvatarFrameID == it.SkinID
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return 0, nil, err
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].SkinID < items[j].SkinID })
	return points, items, nil
}

// BuySkinTx executes the idempotent purchase transaction using conditional
// balance updates (WHERE uid = ? AND points >= ?) and unique shop_orders.order_no.
func (r *MySQLRepository) BuySkinTx(ctx context.Context, req BuyRequest) (Order, error) {
	if r.db == nil || req.UID <= 0 || req.SkinID <= 0 || req.ClientOrderNo == "" {
		return Order{}, ErrInvalidParam
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := r.ensureWalletTx(ctx, tx, req.UID); err != nil {
		return Order{}, err
	}

	var existing Order
	err = tx.QueryRowContext(ctx,
		`SELECT order_no, uid, skin_id, cost_points FROM shop_orders WHERE order_no = ?`,
		req.ClientOrderNo,
	).Scan(&existing.OrderNo, &existing.UID, &existing.SkinID, &existing.CostPoints)
	if err == nil {
		if existing.UID != req.UID || existing.SkinID != req.SkinID {
			return Order{}, ErrDuplicateOrder
		}
		if scanErr := tx.QueryRowContext(ctx, `SELECT points FROM user_wallets WHERE uid = ?`, req.UID).Scan(&existing.RemainingPoints); scanErr != nil {
			return Order{}, scanErr
		}
		existing.IdempotentHit = true
		if commitErr := tx.Commit(); commitErr != nil {
			return Order{}, commitErr
		}
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Order{}, err
	}

	var (
		price  int64
		cat    int32
		active int
	)
	err = tx.QueryRowContext(ctx,
		`SELECT price_points, category, is_active FROM skins WHERE skin_id = ?`,
		req.SkinID,
	).Scan(&price, &cat, &active)
	if errors.Is(err, sql.ErrNoRows) || active == 0 {
		return Order{}, ErrSkinNotFound
	}
	if err != nil {
		return Order{}, err
	}

	isConsumable := SkinCategory(cat) == CategoryItem
	if !isConsumable {
		var ownedCount int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(1) FROM user_inventory WHERE uid = ? AND skin_id = ? AND quantity > 0`,
			req.UID, req.SkinID,
		).Scan(&ownedCount); err != nil {
			return Order{}, err
		}
		if ownedCount > 0 {
			return Order{}, ErrSkinAlreadyOwned
		}
	}

	// Optimistic conditional deduction guarantees balance never goes negative.
	res, err := tx.ExecContext(ctx,
		`UPDATE user_wallets SET points = points - ?, version = version + 1 WHERE uid = ? AND points >= ?`,
		price, req.UID, price,
	)
	if err != nil {
		return Order{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return Order{}, err
	}
	if affected == 0 {
		return Order{}, ErrInsufficientPoints
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO shop_orders (order_no, uid, skin_id, cost_points, status) VALUES (?, ?, ?, ?, 1)`,
		req.ClientOrderNo, req.UID, req.SkinID, price,
	); err != nil {
		return Order{}, err
	}
	if isConsumable {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO user_inventory (uid, skin_id, equipped, quantity) VALUES (?, ?, 0, 1)
			 ON DUPLICATE KEY UPDATE quantity = quantity + 1`,
			req.UID, req.SkinID,
		); err != nil {
			return Order{}, err
		}
	} else {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO user_inventory (uid, skin_id, equipped, quantity) VALUES (?, ?, 0, 1)`,
			req.UID, req.SkinID,
		); err != nil {
			return Order{}, err
		}
	}

	var remaining int64
	if err := tx.QueryRowContext(ctx, `SELECT points FROM user_wallets WHERE uid = ?`, req.UID).Scan(&remaining); err != nil {
		return Order{}, err
	}
	if err := tx.Commit(); err != nil {
		return Order{}, err
	}
	return Order{
		OrderNo:         req.ClientOrderNo,
		UID:             req.UID,
		SkinID:          req.SkinID,
		CostPoints:      price,
		RemainingPoints: remaining,
	}, nil
}

// EquipSkinTx verifies ownership and equips skinID exclusively within its category.
func (r *MySQLRepository) EquipSkinTx(ctx context.Context, uid, skinID int64) (SkinCategory, Loadout, error) {
	if r.db == nil || uid <= 0 || skinID <= 0 {
		return CategoryUnspecified, Loadout{}, ErrInvalidParam
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return CategoryUnspecified, Loadout{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := r.ensureWalletTx(ctx, tx, uid); err != nil {
		return CategoryUnspecified, Loadout{}, err
	}

	var cat int32
	var active int
	err = tx.QueryRowContext(ctx, `SELECT category, is_active FROM skins WHERE skin_id = ?`, skinID).Scan(&cat, &active)
	if errors.Is(err, sql.ErrNoRows) || active == 0 {
		return CategoryUnspecified, Loadout{}, ErrSkinNotFound
	}
	if err != nil {
		return CategoryUnspecified, Loadout{}, err
	}
	if SkinCategory(cat) == CategoryItem {
		return CategoryUnspecified, Loadout{}, ErrInvalidParam
	}

	var owned int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM user_inventory WHERE uid = ? AND skin_id = ? AND quantity > 0`,
		uid, skinID,
	).Scan(&owned); err != nil {
		return CategoryUnspecified, Loadout{}, err
	}
	if owned == 0 {
		return CategoryUnspecified, Loadout{}, ErrSkinNotOwned
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE user_inventory ui
		INNER JOIN skins s ON ui.skin_id = s.skin_id
		SET ui.equipped = CASE WHEN ui.skin_id = ? THEN 1 ELSE 0 END
		WHERE ui.uid = ? AND s.category = ?`,
		skinID, uid, cat,
	); err != nil {
		return CategoryUnspecified, Loadout{}, err
	}

	loadout, err := r.queryLoadoutTx(ctx, tx, uid)
	if err != nil {
		return CategoryUnspecified, Loadout{}, err
	}
	if err := tx.Commit(); err != nil {
		return CategoryUnspecified, Loadout{}, err
	}
	return SkinCategory(cat), loadout, nil
}

// ConsumeItemTx atomically decrements a consumable item in MySQL and returns remaining count.
func (r *MySQLRepository) ConsumeItemTx(ctx context.Context, uid, itemID int64) (int, error) {
	if r.db == nil || uid <= 0 || itemID <= 0 {
		return 0, ErrInvalidParam
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var (
		cat    int32
		active int
	)
	err = tx.QueryRowContext(ctx,
		`SELECT category, is_active FROM skins WHERE skin_id = ?`,
		itemID,
	).Scan(&cat, &active)
	if errors.Is(err, sql.ErrNoRows) || active == 0 {
		return 0, ErrSkinNotFound
	}
	if err != nil {
		return 0, err
	}
	if SkinCategory(cat) != CategoryItem {
		return 0, ErrInvalidParam
	}

	res, err := tx.ExecContext(ctx,
		`UPDATE user_inventory SET quantity = quantity - 1
		 WHERE uid = ? AND skin_id = ? AND quantity >= 1`,
		uid, itemID,
	)
	if err != nil {
		return 0, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if affected == 0 {
		return 0, ErrSkinNotOwned
	}

	var remaining int
	if err := tx.QueryRowContext(ctx,
		`SELECT quantity FROM user_inventory WHERE uid = ? AND skin_id = ?`,
		uid, itemID,
	).Scan(&remaining); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return remaining, nil
}

// RestoreItemTx atomically increments a consumable item back by 1 in MySQL (compensation path).
func (r *MySQLRepository) RestoreItemTx(ctx context.Context, uid, itemID int64) (int, error) {
	if r.db == nil || uid <= 0 || itemID <= 0 {
		return 0, ErrInvalidParam
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var (
		cat    int32
		active int
	)
	err = tx.QueryRowContext(ctx,
		`SELECT category, is_active FROM skins WHERE skin_id = ?`,
		itemID,
	).Scan(&cat, &active)
	if errors.Is(err, sql.ErrNoRows) || active == 0 {
		return 0, ErrSkinNotFound
	}
	if err != nil {
		return 0, err
	}
	if SkinCategory(cat) != CategoryItem {
		return 0, ErrInvalidParam
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO user_inventory (uid, skin_id, equipped, quantity) VALUES (?, ?, 0, 1)
		 ON DUPLICATE KEY UPDATE quantity = quantity + 1`,
		uid, itemID,
	); err != nil {
		return 0, err
	}

	var remaining int
	if err := tx.QueryRowContext(ctx,
		`SELECT quantity FROM user_inventory WHERE uid = ? AND skin_id = ?`,
		uid, itemID,
	).Scan(&remaining); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return remaining, nil
}

// GetLoadout queries the user's equipped board and piece skin IDs from MySQL.
func (r *MySQLRepository) GetLoadout(ctx context.Context, uid int64) (Loadout, error) {
	if r.db == nil || uid <= 0 {
		return DefaultLoadout(), nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return DefaultLoadout(), err
	}
	defer func() { _ = tx.Rollback() }()

	if err := r.ensureWalletTx(ctx, tx, uid); err != nil {
		return DefaultLoadout(), err
	}
	loadout, err := r.queryLoadoutTx(ctx, tx, uid)
	if err != nil {
		return DefaultLoadout(), err
	}
	if err := tx.Commit(); err != nil {
		return DefaultLoadout(), err
	}
	return loadout, nil
}

func (r *MySQLRepository) queryLoadoutTx(ctx context.Context, tx *sql.Tx, uid int64) (Loadout, error) {
	loadout := DefaultLoadout()
	rows, err := tx.QueryContext(ctx, `
		SELECT s.category, ui.skin_id
		FROM user_inventory ui
		INNER JOIN skins s ON ui.skin_id = s.skin_id
		WHERE ui.uid = ? AND ui.equipped = 1 AND ui.quantity > 0 AND s.is_active = 1`, uid)
	if err != nil {
		return loadout, err
	}
	defer rows.Close()

	for rows.Next() {
		var cat int32
		var skinID int64
		if scanErr := rows.Scan(&cat, &skinID); scanErr != nil {
			return loadout, scanErr
		}
		switch SkinCategory(cat) {
		case CategoryBoard:
			loadout.BoardSkinID = skinID
		case CategoryPiece:
			loadout.PieceSkinID = skinID
		case CategoryAvatarFrame:
			loadout.AvatarFrameID = skinID
		}
	}
	return loadout, rows.Err()
}

// GetPoints queries the user's current points balance from MySQL.
func (r *MySQLRepository) GetPoints(ctx context.Context, uid int64) (int64, error) {
	if r.db == nil || uid <= 0 {
		return 0, ErrInvalidParam
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := r.ensureWalletTx(ctx, tx, uid); err != nil {
		return 0, err
	}
	var points int64
	if err := tx.QueryRowContext(ctx, `SELECT points FROM user_wallets WHERE uid = ?`, uid).Scan(&points); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return points, nil
}

// EnsureMinPoints raises the user's MySQL wallet balance to at least minPoints.
func (r *MySQLRepository) EnsureMinPoints(ctx context.Context, uid, minPoints int64) (int64, error) {
	if r.db == nil || uid <= 0 || minPoints < 0 {
		return 0, ErrInvalidParam
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := r.ensureWalletTx(ctx, tx, uid); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE user_wallets SET points = ?, version = version + 1 WHERE uid = ? AND points < ?`,
		minPoints, uid, minPoints,
	); err != nil {
		return 0, err
	}
	var points int64
	if err := tx.QueryRowContext(ctx, `SELECT points FROM user_wallets WHERE uid = ?`, uid).Scan(&points); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return points, nil
}

// AddPoints adds a positive delta to the user's MySQL wallet balance.
func (r *MySQLRepository) AddPoints(ctx context.Context, uid, delta int64) (int64, error) {
	if r.db == nil || uid <= 0 || delta <= 0 {
		return 0, ErrInvalidParam
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := r.ensureWalletTx(ctx, tx, uid); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE user_wallets SET points = points + ?, version = version + 1 WHERE uid = ?`,
		delta, uid,
	); err != nil {
		return 0, err
	}
	var points int64
	if err := tx.QueryRowContext(ctx, `SELECT points FROM user_wallets WHERE uid = ?`, uid).Scan(&points); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return points, nil
}

// RewardMatchTx idempotently settles default match points for matchID.
func (r *MySQLRepository) RewardMatchTx(ctx context.Context, matchID string, redUID, blackUID int64, winner int32) (MatchReward, error) {
	return r.RewardMatchWithRuleTx(ctx, matchID, redUID, blackUID, winner, DefaultMatchRewardRule())
}

// RewardMatchWithRuleTx idempotently settles match points using a unique sentinel order
// row keyed by matchID inside a single MySQL transaction.
func (r *MySQLRepository) RewardMatchWithRuleTx(ctx context.Context, matchID string, redUID, blackUID int64, winner int32, rule MatchRewardRule) (MatchReward, error) {
	if r.db == nil || matchID == "" {
		return MatchReward{}, ErrInvalidParam
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return MatchReward{}, err
	}
	defer func() { _ = tx.Rollback() }()

	markerOrder := "match_reward:" + matchID
	res, err := tx.ExecContext(ctx,
		`INSERT IGNORE INTO shop_orders (order_no, uid, skin_id, cost_points, status) VALUES (?, ?, 0, 0, 1)`,
		markerOrder, maxInt64(redUID, 0),
	)
	if err != nil {
		return MatchReward{}, err
	}
	inserted, err := res.RowsAffected()
	if err != nil {
		return MatchReward{}, err
	}
	if inserted == 0 {
		return MatchReward{
			MatchID:  matchID,
			RedUID:   redUID,
			BlackUID: blackUID,
			Applied:  false,
		}, nil
	}

	redDelta, blackDelta := matchPointsDeltaWithRule(winner, rule)
	out := MatchReward{
		MatchID:  matchID,
		RedUID:   redUID,
		BlackUID: blackUID,
		Applied:  true,
	}
	if redUID > 0 {
		if err := r.ensureWalletTx(ctx, tx, redUID); err != nil {
			return MatchReward{}, err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE user_wallets SET points = points + ?, version = version + 1 WHERE uid = ?`,
			redDelta, redUID,
		); err != nil {
			return MatchReward{}, err
		}
		if err := tx.QueryRowContext(ctx, `SELECT points FROM user_wallets WHERE uid = ?`, redUID).Scan(&out.RedTotalPoints); err != nil {
			return MatchReward{}, err
		}
		out.RedReward = redDelta
	}
	if blackUID > 0 && blackUID != redUID {
		if err := r.ensureWalletTx(ctx, tx, blackUID); err != nil {
			return MatchReward{}, err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE user_wallets SET points = points + ?, version = version + 1 WHERE uid = ?`,
			blackDelta, blackUID,
		); err != nil {
			return MatchReward{}, err
		}
		if err := tx.QueryRowContext(ctx, `SELECT points FROM user_wallets WHERE uid = ?`, blackUID).Scan(&out.BlackTotalPoints); err != nil {
			return MatchReward{}, err
		}
		out.BlackReward = blackDelta
	}

	if err := tx.Commit(); err != nil {
		return MatchReward{}, err
	}
	return out, nil
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
