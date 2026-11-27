#ifndef XIANGQI_AI_SEARCH_ENGINE_H_
#define XIANGQI_AI_SEARCH_ENGINE_H_

#include <cstddef>
#include <cstdint>
#include <vector>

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

// Imperfect-information Jieqi search engine.
// Accepts only sanitized AI-visible BoardSnapshot (strictly respects
// Fog-of-War; never inspects hidden server-side piece identities).
class SearchEngine {
 public:
  explicit SearchEngine(size_t tt_buckets = (1ULL << 18));

  // Computes the best legal move for `ai_side` from the sanitized snapshot.
  SearchOutput ComputeBestMove(const BoardSnapshot& visible_state, Side ai_side,
                               const SearchConfig& cfg);

  // Computes static centipawn evaluation from Red's perspective (positive means
  // Red advantage), incorporating dynamic expected hidden-piece values.
  int32_t EvaluateCentipawns(const BoardSnapshot& visible_state) const;

  // Converts static evaluation of `visible_state` into Red's win probability in
  // [0.0, 1.0] via a sigmoid curve (used by replay evaluation).
  float EvaluateWinrate(const BoardSnapshot& visible_state) const;

  // Generates all legal moves for `actor` strictly from the sanitized snapshot.
  static std::vector<Move> GenerateLegalMoves(
      const BoardSnapshot& visible_state, Side actor);

  const TranspositionTable& transposition_table() const { return tt_; }
  void ClearTranspositionTable() { tt_.Clear(); }

 private:
  TranspositionTable tt_;
};

}  // namespace xiangqi::ai

#endif  // XIANGQI_AI_SEARCH_ENGINE_H_
