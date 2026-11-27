#pragma once

#include <cstdint>
#include <vector>

namespace xiangqi::ai {

// 置换表条目类型（用于 Alpha-Beta 剪枝）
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

// Zobrist 哈希置换表骨架（第 4 周配合多线程搜索使用）
class TranspositionTable {
 public:
  explicit TranspositionTable(size_t bucket_count = (1ULL << 20))
      : table_(bucket_count) {}

  void Clear() {
    std::fill(table_.begin(), table_.end(), TTEntry{});
  }

  // TODO: 实现 Zobrist 随机表初始化、并发安全 Probe / Store 与年龄替换策略

 private:
  std::vector<TTEntry> table_;
};

} // namespace xiangqi::ai
