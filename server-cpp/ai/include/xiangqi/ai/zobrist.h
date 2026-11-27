#ifndef XIANGQI_AI_ZOBRIST_H_
#define XIANGQI_AI_ZOBRIST_H_

#include <algorithm>
#include <cstddef>
#include <cstdint>
#include <vector>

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
};

// Zobrist hash transposition table skeleton (planned for Week 4).
class TranspositionTable {
 public:
  explicit TranspositionTable(size_t bucket_count = (1ULL << 20))
      : table_(bucket_count) {}

  void Clear() { std::fill(table_.begin(), table_.end(), TTEntry{}); }

  // TODO: Implement Zobrist key table, concurrent Probe/Store, and aging.

 private:
  std::vector<TTEntry> table_;
};

}  // namespace xiangqi::ai

#endif  // XIANGQI_AI_ZOBRIST_H_
