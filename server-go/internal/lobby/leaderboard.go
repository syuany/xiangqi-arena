package lobby

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"sync"

	"github.com/redis/go-redis/v9"

	"xiangqi-arena/internal/match"
)

const (
	// DefaultLeaderboardKey 是 Redis ZSET 排行榜的默认键名。
	DefaultLeaderboardKey = "leaderboard:elo:jieqi"

	// DefaultLeaderboardTopN 是排行榜默认返回的最大人数。
	DefaultLeaderboardTopN = 50
)

// LeaderboardEntry 表示排行榜中的一条玩家排名记录。
type LeaderboardEntry struct {
	Rank      int32  `json:"rank"`
	UID       int64  `json:"uid"`
	Nickname  string `json:"nickname"`
	ELO       int32  `json:"elo"`
	RankTitle string `json:"rank_title"`
	Wins      int32  `json:"wins"`
	Losses    int32  `json:"losses"`
}

// LeaderboardStore 抽象 ELO 排行榜的写入、TopN 查询与单人排名查询能力。
type LeaderboardStore interface {
	Upsert(ctx context.Context, entry LeaderboardEntry) error
	TopN(ctx context.Context, n int) ([]LeaderboardEntry, error)
	RankOf(ctx context.Context, uid int64) (rank int32, found bool, err error)
}

// MemoryLeaderboard 是线程安全的内存排行榜实现，适用于本地运行与单元测试。
type MemoryLeaderboard struct {
	mu      sync.RWMutex
	entries map[int64]LeaderboardEntry
}

// NewMemoryLeaderboard 创建一个空的内存排行榜实例。
func NewMemoryLeaderboard() *MemoryLeaderboard {
	return &MemoryLeaderboard{
		entries: make(map[int64]LeaderboardEntry),
	}
}

// Upsert 新增或更新指定玩家的排行榜积分与战绩。
func (m *MemoryLeaderboard) Upsert(ctx context.Context, entry LeaderboardEntry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if entry.UID <= 0 {
		return errors.New("invalid leaderboard uid")
	}
	if entry.RankTitle == "" {
		entry.RankTitle = match.RankTitle(entry.ELO)
	}
	m.mu.Lock()
	m.entries[entry.UID] = entry
	m.mu.Unlock()
	return nil
}

// TopN 返回按 ELO 降序排列的前 n 名玩家（同分按胜场降序、UID 升序）。
func (m *MemoryLeaderboard) TopN(ctx context.Context, n int) ([]LeaderboardEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if n <= 0 {
		n = DefaultLeaderboardTopN
	}
	ordered := m.sortedEntries()
	if len(ordered) > n {
		ordered = ordered[:n]
	}
	return ordered, nil
}

// RankOf 查询指定 UID 的 1-based 排名；未上榜时 found 返回 false。
func (m *MemoryLeaderboard) RankOf(ctx context.Context, uid int64) (int32, bool, error) {
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	ordered := m.sortedEntries()
	for _, e := range ordered {
		if e.UID == uid {
			return e.Rank, true, nil
		}
	}
	return 0, false, nil
}

func (m *MemoryLeaderboard) sortedEntries() []LeaderboardEntry {
	m.mu.RLock()
	list := make([]LeaderboardEntry, 0, len(m.entries))
	for _, e := range m.entries {
		list = append(list, e)
	}
	m.mu.RUnlock()

	sort.Slice(list, func(i, j int) bool {
		if list[i].ELO != list[j].ELO {
			return list[i].ELO > list[j].ELO
		}
		if list[i].Wins != list[j].Wins {
			return list[i].Wins > list[j].Wins
		}
		return list[i].UID < list[j].UID
	})
	for i := range list {
		list[i].Rank = int32(i + 1)
		if list[i].RankTitle == "" {
			list[i].RankTitle = match.RankTitle(list[i].ELO)
		}
	}
	return list
}

type leaderboardMeta struct {
	Nickname string `json:"nickname"`
	Wins     int32  `json:"wins"`
	Losses   int32  `json:"losses"`
}

// RedisLeaderboard 基于 Redis ZSET + Hash 元数据实现分布式实时 ELO 排行榜。
type RedisLeaderboard struct {
	client  redis.UniversalClient
	zsetKey string
	metaKey string
}

// NewRedisLeaderboard 创建基于 Redis ZSET 的排行榜存储实例。
func NewRedisLeaderboard(client redis.UniversalClient, key string) *RedisLeaderboard {
	if key == "" {
		key = DefaultLeaderboardKey
	}
	return &RedisLeaderboard{
		client:  client,
		zsetKey: key,
		metaKey: key + ":meta",
	}
}

// Upsert 将玩家 ELO 写入 Redis ZSET，并同步更新昵称与胜负元数据 Hash。
func (r *RedisLeaderboard) Upsert(ctx context.Context, entry LeaderboardEntry) error {
	if r.client == nil {
		return errors.New("redis client is nil")
	}
	if entry.UID <= 0 {
		return errors.New("invalid leaderboard uid")
	}
	uidStr := strconv.FormatInt(entry.UID, 10)
	metaBytes, err := json.Marshal(leaderboardMeta{
		Nickname: entry.Nickname,
		Wins:     entry.Wins,
		Losses:   entry.Losses,
	})
	if err != nil {
		return fmt.Errorf("marshal leaderboard meta: %w", err)
	}

	pipe := r.client.TxPipeline()
	pipe.ZAdd(ctx, r.zsetKey, redis.Z{
		Score:  float64(entry.ELO),
		Member: uidStr,
	})
	pipe.HSet(ctx, r.metaKey, uidStr, metaBytes)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("redis upsert leaderboard: %w", err)
	}
	return nil
}

// TopN 从 Redis ZSET 查询 ELO 最高的 n 名玩家并回填元数据。
func (r *RedisLeaderboard) TopN(ctx context.Context, n int) ([]LeaderboardEntry, error) {
	if r.client == nil {
		return nil, errors.New("redis client is nil")
	}
	if n <= 0 {
		n = DefaultLeaderboardTopN
	}
	zs, err := r.client.ZRevRangeWithScores(ctx, r.zsetKey, 0, int64(n-1)).Result()
	if err != nil {
		return nil, fmt.Errorf("redis zrevrange %s: %w", r.zsetKey, err)
	}
	if len(zs) == 0 {
		return nil, nil
	}

	fields := make([]string, len(zs))
	for i, z := range zs {
		fields[i] = fmt.Sprint(z.Member)
	}
	metaVals, err := r.client.HMGet(ctx, r.metaKey, fields...).Result()
	if err != nil {
		return nil, fmt.Errorf("redis hmget %s: %w", r.metaKey, err)
	}

	out := make([]LeaderboardEntry, 0, len(zs))
	for i, z := range zs {
		uid, parseErr := strconv.ParseInt(fields[i], 10, 64)
		if parseErr != nil {
			continue
		}
		var meta leaderboardMeta
		if i < len(metaVals) {
			if raw, ok := metaVals[i].(string); ok {
				_ = json.Unmarshal([]byte(raw), &meta)
			}
		}
		elo := int32(z.Score)
		out = append(out, LeaderboardEntry{
			Rank:      int32(i + 1),
			UID:       uid,
			Nickname:  meta.Nickname,
			ELO:       elo,
			RankTitle: match.RankTitle(elo),
			Wins:      meta.Wins,
			Losses:    meta.Losses,
		})
	}
	return out, nil
}

// RankOf 查询指定 UID 在 Redis ZSET 中的 1-based 排名。
func (r *RedisLeaderboard) RankOf(ctx context.Context, uid int64) (int32, bool, error) {
	if r.client == nil {
		return 0, false, errors.New("redis client is nil")
	}
	uidStr := strconv.FormatInt(uid, 10)
	rank, err := r.client.ZRevRank(ctx, r.zsetKey, uidStr).Result()
	if errors.Is(err, redis.Nil) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("redis zrevrank %s: %w", r.zsetKey, err)
	}
	return int32(rank) + 1, true, nil
}
