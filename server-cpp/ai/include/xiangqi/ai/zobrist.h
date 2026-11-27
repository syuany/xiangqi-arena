#ifndef XIANGQI_AI_ZOBRIST_H_
#define XIANGQI_AI_ZOBRIST_H_

#include <array>
#include <atomic>
#include <cstddef>
#include <cstdint>
#include <mutex>
#include <vector>

#include "xiangqi/common/types.h"

namespace xiangqi::ai {

// Transposition table bound type for Alpha-Beta search.
enum class TTFlag : uint8_t {
  kExact = 0,
  kLowerBound = 1,
  kUpperBound = 2,
};

struct TTEntry {
  uint64_t key = 0;
  int32_t score = 0;
  int16_t depth = 0;
  TTFlag flag = TTFlag::kExact;
  Move best_move{};
  bool valid = false;
};

struct TTStats {
  uint64_t probes = 0;
  uint64_t hits = 0;
  uint64_t stores = 0;
};

// Deterministic 64-bit Zobrist hash table generated via SplitMix64.
// Covers 90 board squares x 2 sides x 18 piece states (hidden/revealed x
// PieceType 0..8) plus side-to-move parity.
class ZobristHasher {
 public:
  static constexpr int kBoardSquares = 90;
  static constexpr int kSideCount = 2;
  static constexpr int kPieceTypeSlots = 9;
  static constexpr int kPieceStateCount = kPieceTypeSlots * 2;

  static const ZobristHasher& Instance();

  uint64_t PieceKey(int square, Side side, PieceType type,
                    bool is_hidden) const;
  uint64_t SideKey(Side side) const;
  uint64_t ComputeSnapshotHash(const BoardSnapshot& snapshot) const;

 private:
  ZobristHasher();

  std::array<std::array<std::array<uint64_t, kPieceStateCount>, kSideCount>,
             kBoardSquares>
      piece_keys_{};
  uint64_t side_to_move_key_ = 0;
};

// Thread-safe sharded-lock transposition table with depth-preferred
// replacement.
class TranspositionTable {
 public:
  static constexpr size_t kShardCount = 256;

  explicit TranspositionTable(size_t bucket_count = (1ULL << 18));

  bool Probe(uint64_t key, TTEntry* out_entry) const;
  void Store(uint64_t key, int32_t score, int16_t depth, TTFlag flag,
             const Move& best_move);
  void Clear();

  TTStats Stats() const;
  size_t BucketCount() const { return table_.size(); }

 private:
  size_t BucketIndex(uint64_t key) const { return key & index_mask_; }
  size_t ShardIndex(size_t bucket_idx) const {
    return bucket_idx & (kShardCount - 1);
  }

  std::vector<TTEntry> table_;
  size_t index_mask_ = 0;
  mutable std::array<std::mutex, kShardCount> shards_;
  mutable std::atomic<uint64_t> probes_{0};
  mutable std::atomic<uint64_t> hits_{0};
  std::atomic<uint64_t> stores_{0};
};

}  // namespace xiangqi::ai

#endif  // XIANGQI_AI_ZOBRIST_H_
