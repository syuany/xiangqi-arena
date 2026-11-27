#pragma once

#include <cstdint>

#include "xiangqi/ai/zobrist.hpp"
#include "xiangqi/common/types.hpp"

namespace xiangqi::ai {

enum class Difficulty : uint8_t {
  kEasy = 1,
  kMedium = 2,
  kMaster = 3,
};

struct SearchConfig {
  Difficulty difficulty = Difficulty::kMedium;
  int32_t time_budget_ms = 1500;
  int32_t worker_threads = 4;
};

struct SearchOutput {
  Move best_move{};
  float winrate_estimate = 0.5f;
  int32_t search_depth = 0;
  int64_t nodes_searched = 0;
  int32_t elapsed_ms = 0;
};

// 揭棋不完全信息博弈搜索引擎接口：
// - 入参仅接收 AI 视角可见的 BoardSnapshot（同样遵循暗子未知原则）；
// - 可按难度切换：Alpha-Beta + 暗子期望估值 / ISMCTS（信息集蒙特卡洛树搜索）。
class SearchEngine {
 public:
  SearchOutput ComputeBestMove(const BoardSnapshot& visible_state,
                               Side ai_side,
                               const SearchConfig& cfg) {
    // TODO(week4):
    // 1. 统计场上剩余未翻暗子池 -> 计算暗子期望子力价值；
    // 2. 迭代加深 Alpha-Beta + Zobrist 置换表 / 并行 ISMCTS 采样搜索；
    // 3. 在 time_budget_ms 内返回最优着法与胜率估计。
    (void)visible_state;
    (void)ai_side;
    (void)cfg;
    return SearchOutput{};
  }

 private:
  TranspositionTable tt_;
};

} // namespace xiangqi::ai
