#ifndef XIANGQI_AI_SEARCH_ENGINE_H_
#define XIANGQI_AI_SEARCH_ENGINE_H_

#include <cstdint>

#include "xiangqi/ai/zobrist.h"
#include "xiangqi/common/types.h"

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

// Imperfect-information Jieqi search engine interface.
// Accepts only AI-visible BoardSnapshot (respects Fog-of-War).
class SearchEngine {
 public:
  SearchOutput ComputeBestMove(const BoardSnapshot& visible_state, Side ai_side,
                               const SearchConfig& cfg) {
    // TODO: Implement expected-value Alpha-Beta + Zobrist TT / ISMCTS.
    (void)visible_state;
    (void)ai_side;
    (void)cfg;
    return SearchOutput{};
  }

 private:
  TranspositionTable tt_;
};

}  // namespace xiangqi::ai

#endif  // XIANGQI_AI_SEARCH_ENGINE_H_
