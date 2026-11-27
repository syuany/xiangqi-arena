#include "xiangqi/ai/zobrist.h"

#include <algorithm>
#include <cstddef>
#include <cstdint>
#include <mutex>

namespace xiangqi::ai {

namespace {

// Deterministic SplitMix64 PRNG for repeatable Zobrist keys across runs.
uint64_t SplitMix64(uint64_t* state) {
  *state += 0x9E3779B97F4A7C15ULL;
  uint64_t z = *state;
  z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9ULL;
  z = (z ^ (z >> 27)) * 0x94D049BB133111EBULL;
  return z ^ (z >> 31);
}

size_t NormalizePowerOfTwo(size_t requested) {
  constexpr size_t kMinBuckets = 64;
  if (requested <= kMinBuckets) return kMinBuckets;
  size_t power = kMinBuckets;
  while (power < requested && (power << 1) > power) {
    power <<= 1;
  }
  return power;
}

int SideIndex(Side side) {
  if (side == Side::kRed) return 0;
  if (side == Side::kBlack) return 1;
  return -1;
}

int PieceStateIndex(PieceType type, bool is_hidden) {
  const int raw = static_cast<int>(type);
  if (raw < 0 || raw >= ZobristHasher::kPieceTypeSlots) return -1;
  return (is_hidden ? ZobristHasher::kPieceTypeSlots : 0) + raw;
}

}  // namespace

const ZobristHasher& ZobristHasher::Instance() {
  static const ZobristHasher kInstance;
  return kInstance;
}

ZobristHasher::ZobristHasher() {
  uint64_t seed = 0x243F6A8885A308D3ULL;
  for (int sq = 0; sq < kBoardSquares; ++sq) {
    for (int side = 0; side < kSideCount; ++side) {
      for (int st = 0; st < kPieceStateCount; ++st) {
        piece_keys_[sq][side][st] = SplitMix64(&seed);
      }
    }
  }
  side_to_move_key_ = SplitMix64(&seed);
}

uint64_t ZobristHasher::PieceKey(int square, Side side, PieceType type,
                                 bool is_hidden) const {
  if (square < 0 || square >= kBoardSquares) return 0;
  const int side_idx = SideIndex(side);
  const int state_idx = PieceStateIndex(type, is_hidden);
  if (side_idx < 0 || state_idx < 0) return 0;
  return piece_keys_[square][side_idx][state_idx];
}

uint64_t ZobristHasher::SideKey(Side side) const {
  return side == Side::kBlack ? side_to_move_key_ : 0ULL;
}

uint64_t ZobristHasher::ComputeSnapshotHash(
    const BoardSnapshot& snapshot) const {
  uint64_t h = SideKey(snapshot.current_turn);
  for (const auto& piece : snapshot.pieces) {
    if (!piece.pos.IsValidXiangqi() || piece.side == Side::kNone) continue;
    const int sq = piece.pos.row * 9 + piece.pos.col;
    const PieceType effective_type =
        piece.is_hidden ? PieceType::kHidden : piece.visible_type;
    h ^= PieceKey(sq, piece.side, effective_type, piece.is_hidden);
  }
  return h;
}

TranspositionTable::TranspositionTable(size_t bucket_count)
    : table_(NormalizePowerOfTwo(bucket_count)),
      index_mask_(table_.size() - 1) {}

bool TranspositionTable::Probe(uint64_t key, TTEntry* out_entry) const {
  probes_.fetch_add(1, std::memory_order_relaxed);
  const size_t idx = BucketIndex(key);
  std::lock_guard<std::mutex> lock(shards_[ShardIndex(idx)]);
  const TTEntry& slot = table_[idx];
  if (!slot.valid || slot.key != key) {
    return false;
  }
  if (out_entry != nullptr) {
    *out_entry = slot;
  }
  hits_.fetch_add(1, std::memory_order_relaxed);
  return true;
}

void TranspositionTable::Store(uint64_t key, int32_t score, int16_t depth,
                               TTFlag flag, const Move& best_move) {
  const size_t idx = BucketIndex(key);
  std::lock_guard<std::mutex> lock(shards_[ShardIndex(idx)]);
  TTEntry& slot = table_[idx];
  const bool should_replace =
      !slot.valid ||
      (slot.key == key &&
       (depth > slot.depth ||
        (depth == slot.depth &&
         (flag == TTFlag::kExact || slot.flag != TTFlag::kExact)))) ||
      (slot.key != key && depth >= slot.depth);
  if (should_replace) {
    slot.key = key;
    slot.score = score;
    slot.depth = depth;
    slot.flag = flag;
    slot.best_move = best_move;
    slot.valid = true;
    stores_.fetch_add(1, std::memory_order_relaxed);
  }
}

void TranspositionTable::Clear() {
  for (size_t shard = 0; shard < kShardCount; ++shard) {
    std::lock_guard<std::mutex> lock(shards_[shard]);
    for (size_t idx = shard; idx < table_.size(); idx += kShardCount) {
      table_[idx] = TTEntry{};
    }
  }
  probes_.store(0, std::memory_order_relaxed);
  hits_.store(0, std::memory_order_relaxed);
  stores_.store(0, std::memory_order_relaxed);
}

TTStats TranspositionTable::Stats() const {
  return TTStats{
      .probes = probes_.load(std::memory_order_relaxed),
      .hits = hits_.load(std::memory_order_relaxed),
      .stores = stores_.load(std::memory_order_relaxed),
  };
}

}  // namespace xiangqi::ai
