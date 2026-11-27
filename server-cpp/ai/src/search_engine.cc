#include "xiangqi/ai/search_engine.h"

#include <algorithm>
#include <array>
#include <atomic>
#include <chrono>
#include <cmath>
#include <cstddef>
#include <cstdint>
#include <cstdlib>
#include <limits>
#include <random>
#include <thread>
#include <utility>
#include <vector>

namespace xiangqi::ai {

namespace {

using SteadyClock = std::chrono::steady_clock;

constexpr int kRows = 10;
constexpr int kCols = 9;
constexpr int kSquares = kRows * kCols;
constexpr int32_t kInfScore = 100000;
constexpr int32_t kMateScore = 30000;
constexpr int32_t kMateThreshold = 29000;
constexpr int kMaxPly = 64;
constexpr int kMaxQuiescePly = 6;
constexpr int kEasyTopKCandidates = 3;
constexpr int32_t kEasyNoiseWindowCp = 110;
constexpr int32_t kCheckBonusCp = 35;
constexpr int32_t kRevealUncertaintyBonusCp = 12;

int Index(int row, int col) { return row * kCols + col; }

bool IsInPalace(Side side, int row, int col) {
  if (col < 3 || col > 5) return false;
  if (side == Side::kRed) return row >= 7 && row <= 9;
  if (side == Side::kBlack) return row >= 0 && row <= 2;
  return false;
}

bool HasCrossedRiver(Side side, int row) {
  if (side == Side::kRed) return row <= 4;
  if (side == Side::kBlack) return row >= 5;
  return false;
}

// Infers the Jieqi initial-slot movement type of an unrevealed piece strictly
// from its side and board coordinate (hidden pieces have never moved).
PieceType InitialSlotTypeFor(Side side, int row, int col) {
  const int red_row = (side == Side::kRed) ? row : (9 - row);
  if (red_row == 9) {
    if (col == 0 || col == 8) return PieceType::kChariot;
    if (col == 1 || col == 7) return PieceType::kHorse;
    if (col == 2 || col == 6) return PieceType::kElephant;
    if (col == 3 || col == 5) return PieceType::kAdvisor;
    if (col == 4) return PieceType::kGeneral;
  } else if (red_row == 7) {
    if (col == 1 || col == 7) return PieceType::kCannon;
  } else if (red_row == 6) {
    if (col == 0 || col == 2 || col == 4 || col == 6 || col == 8) {
      return PieceType::kSoldier;
    }
  }
  return PieceType::kSoldier;
}

int32_t BasePieceValue(PieceType type) {
  switch (type) {
    case PieceType::kGeneral:
      return 10000;
    case PieceType::kChariot:
      return 900;
    case PieceType::kCannon:
      return 450;
    case PieceType::kHorse:
      return 400;
    case PieceType::kAdvisor:
      return 220;
    case PieceType::kElephant:
      return 210;
    case PieceType::kSoldier:
      return 100;
    case PieceType::kHidden:
      return 310;
    case PieceType::kNone:
    default:
      return 0;
  }
}

// Piece-square tables from Red's perspective (row 0 = Black home, row 9 = Red
// home). Black mirrors row -> (9 - row).
constexpr std::array<int16_t, kSquares> kChariotPst = {
    14, 14, 12, 18, 16, 18, 12, 14, 14, 16, 20, 18, 24, 26, 24, 18, 20, 16,
    12, 12, 12, 18, 18, 18, 12, 12, 12, 12, 18, 16, 22, 22, 22, 16, 18, 12,
    12, 14, 12, 18, 18, 18, 12, 14, 12, 12, 16, 14, 20, 20, 20, 14, 16, 12,
    6,  10, 8,  14, 14, 14, 8,  10, 6,  4,  8,  6,  14, 12, 14, 6,  8,  4,
    8,  4,  8,  16, 8,  16, 8,  4,  8,  -2, 10, 6,  14, 12, 14, 6,  10, -2,
};

constexpr std::array<int16_t, kSquares> kHorsePst = {
    4,  8,  16, 12, 4,  12, 16, 8,  4,  4, 10, 28, 16, 8,  16, 28, 10, 4,
    12, 14, 16, 20, 18, 20, 16, 14, 12, 8, 24, 18, 24, 20, 24, 18, 24, 8,
    6,  16, 14, 18, 16, 18, 14, 16, 6,  4, 12, 16, 14, 12, 14, 16, 12, 4,
    2,  6,  8,  6,  10, 6,  8,  6,  2,  4, 2,  8,  8,  4,  8,  8,  2,  4,
    0,  2,  4,  4,  -2, 4,  4,  2,  0,  0, -4, 0,  0,  0,  0,  0,  -4, 0,
};

constexpr std::array<int16_t, kSquares> kCannonPst = {
    6, 4, 0, -10, -12, -10, 0, 4, 6, 2,  2, 0,  -4, -14, -4, 0,  2, 2,
    2, 2, 0, -10, -8,  -10, 0, 2, 2, 0,  0, -2, 4,  10,  4,  -2, 0, 0,
    0, 0, 0, 2,   8,   2,   0, 0, 0, -2, 0, 4,  2,  6,   2,  4,  0, -2,
    0, 0, 0, 2,   4,   2,   0, 0, 0, 4,  0, 8,  6,  10,  6,  8,  0, 4,
    0, 2, 4, 6,   6,   6,   4, 2, 0, 0,  0, 2,  6,  6,   6,  2,  0, 0,
};

constexpr std::array<int16_t, kSquares> kSoldierPst = {
    0,  3,  6,  9,  12, 9,  6,  3,  0,  18, 36, 56, 80, 120, 80, 56, 36, 18,
    14, 26, 42, 60, 80, 60, 42, 26, 14, 10, 20, 30, 34, 40,  34, 30, 20, 10,
    6,  12, 18, 18, 20, 18, 18, 12, 6,  2,  0,  8,  0,  8,   0,  8,  0,  2,
    0,  0,  -2, 0,  4,  0,  -2, 0,  0,  0,  0,  0,  0,  0,   0,  0,  0,  0,
    0,  0,  0,  0,  0,  0,  0,  0,  0,  0,  0,  0,  0,  0,   0,  0,  0,  0,
};

constexpr std::array<int16_t, kSquares> kAdvisorPst = {
    0, 0, 0, 8,  10, 8,  0, 0, 0, 0, 0, 10, 16, 18, 16, 10, 0, 0,
    0, 8, 8, 14, 18, 14, 8, 8, 0, 0, 6, 10, 14, 16, 14, 10, 6, 0,
    0, 4, 8, 10, 12, 10, 8, 4, 0, 0, 2, 6,  8,  10, 8,  6,  2, 0,
    0, 0, 4, 6,  8,  6,  4, 0, 0, 0, 0, 0,  8,  0,  8,  0,  0, 0,
    0, 0, 0, 0,  14, 0,  0, 0, 0, 0, 0, 0,  10, 0,  10, 0,  0, 0,
};

constexpr std::array<int16_t, kSquares> kElephantPst = {
    0, 0, 6, 0, 8, 0, 6, 0,  0, 0,  4, 0, 10, 0, 10, 0, 4, 0,  4, 0, 8, 0, 12,
    0, 8, 0, 4, 0, 4, 0, 10, 0, 10, 0, 4, 0,  4, 0,  8, 0, 12, 0, 8, 0, 4, 0,
    0, 6, 0, 8, 0, 6, 0, 0,  0, 0,  0, 0, 0,  0, 0,  0, 0, 2,  0, 0, 0, 8, 0,
    0, 0, 2, 0, 0, 0, 0, 0,  0, 0,  0, 0, 0,  0, 4,  0, 0, 0,  4, 0, 0,
};

constexpr std::array<int16_t, kSquares> kGeneralPst = {
    0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,  0, 0, 0, 0, 0, 0,
    0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,  0, 0, 0, 0, 0, 0,
    0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,  0, 0, 0, 1, 1, 1,
    0, 0, 0, 0, 0, 0, 2, 2, 2, 0, 0, 0, 0, 0, 0, 8, 12, 8, 0, 0, 0,
};

int32_t PstBonus(PieceType type, Side side, int row, int col) {
  const int eff_row = (side == Side::kRed) ? row : (9 - row);
  const int sq = Index(eff_row, col);
  switch (type) {
    case PieceType::kChariot:
      return kChariotPst[sq];
    case PieceType::kHorse:
      return kHorsePst[sq];
    case PieceType::kCannon:
      return kCannonPst[sq];
    case PieceType::kSoldier:
      return kSoldierPst[sq];
    case PieceType::kAdvisor:
      return kAdvisorPst[sq];
    case PieceType::kElephant:
      return kElephantPst[sq];
    case PieceType::kGeneral:
      return kGeneralPst[sq];
    case PieceType::kHidden:
    case PieceType::kNone:
    default:
      return 0;
  }
}

float CentipawnsToWinrate(int32_t cp) {
  if (cp >= kMateThreshold) return 0.999f;
  if (cp <= -kMateThreshold) return 0.001f;
  const float prob = 1.0f / (1.0f + std::exp(-static_cast<float>(cp) / 400.0f));
  return std::clamp(prob, 0.0f, 1.0f);
}

// Reconstructs the multiset of still-unknown pieces for each side using ONLY
// publicly visible pieces and publicly known captured pieces.
struct HiddenPoolInfo {
  std::vector<PieceType> red_pool;
  std::vector<PieceType> black_pool;
  int32_t red_expected_value = 310;
  int32_t black_expected_value = 310;
};

int32_t AveragePoolValue(const std::vector<PieceType>& pool) {
  if (pool.empty()) return 310;
  int64_t sum = 0;
  for (PieceType t : pool) {
    sum += BasePieceValue(t);
  }
  return static_cast<int32_t>(sum / static_cast<int64_t>(pool.size()));
}

HiddenPoolInfo InferHiddenPools(const BoardSnapshot& snap) {
  auto make_full_counts = []() {
    std::array<int, 9> counts{};
    counts[static_cast<int>(PieceType::kChariot)] = 2;
    counts[static_cast<int>(PieceType::kHorse)] = 2;
    counts[static_cast<int>(PieceType::kElephant)] = 2;
    counts[static_cast<int>(PieceType::kAdvisor)] = 2;
    counts[static_cast<int>(PieceType::kCannon)] = 2;
    counts[static_cast<int>(PieceType::kSoldier)] = 5;
    return counts;
  };

  auto red_counts = make_full_counts();
  auto black_counts = make_full_counts();

  auto deduct = [](std::array<int, 9>* counts, PieceType t) {
    const int idx = static_cast<int>(t);
    if (idx >= static_cast<int>(PieceType::kAdvisor) &&
        idx <= static_cast<int>(PieceType::kSoldier) && (*counts)[idx] > 0) {
      --(*counts)[idx];
    }
  };

  // Deduct currently visible revealed non-general pieces on the board.
  for (const auto& p : snap.pieces) {
    if (p.is_hidden) continue;
    if (p.side == Side::kRed) {
      deduct(&red_counts, p.visible_type);
    } else if (p.side == Side::kBlack) {
      deduct(&black_counts, p.visible_type);
    }
  }

  // In JieqiLogic, `red_captured` records Black pieces captured by Red, and
  // `black_captured` records Red pieces captured by Black. Captured hidden
  // pieces reveal their true identity in the captured tray and are deducted
  // from the unknown pool (with non-negative clamping inside `deduct`).
  for (PieceType t : snap.red_captured) {
    deduct(&black_counts, t);
  }
  for (PieceType t : snap.black_captured) {
    deduct(&red_counts, t);
  }

  auto expand = [](const std::array<int, 9>& counts) {
    std::vector<PieceType> pool;
    pool.reserve(15);
    for (int t = static_cast<int>(PieceType::kAdvisor);
         t <= static_cast<int>(PieceType::kSoldier); ++t) {
      for (int k = 0; k < counts[t]; ++k) {
        pool.push_back(static_cast<PieceType>(t));
      }
    }
    return pool;
  };

  HiddenPoolInfo info;
  info.red_pool = expand(red_counts);
  info.black_pool = expand(black_counts);
  info.red_expected_value = AveragePoolValue(info.red_pool);
  info.black_expected_value = AveragePoolValue(info.black_pool);
  return info;
}

struct Cell {
  Side side = Side::kNone;
  PieceType real_type = PieceType::kNone;
  PieceType initial_slot_type = PieceType::kNone;
  bool is_hidden = false;
  // Set in expectation-mode search after an unrevealed piece moves so its
  // material value continues to reflect expected hidden value rather than the
  // arbitrary slot type.
  bool uncertain_identity = false;
};

struct UndoInfo {
  int from_sq = -1;
  int to_sq = -1;
  Cell old_from{};
  Cell old_to{};
  uint64_t old_hash = 0;
  int old_red_gen = -1;
  int old_black_gen = -1;
  Side old_turn = Side::kRed;
};

// Fast compact board supporting incremental Zobrist hashing and Make/Unmake.
class FastBoard {
 public:
  FastBoard(const BoardSnapshot& snap, const HiddenPoolInfo& pool_info,
            bool determinized)
      : red_expected_val_(pool_info.red_expected_value),
        black_expected_val_(pool_info.black_expected_value),
        determinized_(determinized) {
    turn_ = snap.current_turn;
    for (const auto& p : snap.pieces) {
      if (!p.pos.IsValidXiangqi() || p.side == Side::kNone) continue;
      const int sq = Index(p.pos.row, p.pos.col);
      Cell cell{};
      cell.side = p.side;
      cell.is_hidden = p.is_hidden;
      if (p.is_hidden) {
        cell.initial_slot_type =
            InitialSlotTypeFor(p.side, p.pos.row, p.pos.col);
        cell.real_type = PieceType::kHidden;
      } else {
        cell.real_type = p.visible_type;
        cell.initial_slot_type = p.visible_type;
      }
      cells_[sq] = cell;
      if (!cell.is_hidden && cell.real_type == PieceType::kGeneral) {
        if (cell.side == Side::kRed) {
          red_general_sq_ = sq;
        } else if (cell.side == Side::kBlack) {
          black_general_sq_ = sq;
        }
      }
    }
    RecomputeHash();
  }

  // Randomly assigns consistent identities from the remaining unknown pools to
  // all unrevealed pieces on the board (used by kMaster determinized search).
  void ApplyDeterminization(const HiddenPoolInfo& pool_info,
                            std::mt19937_64* rng) {
    determinized_ = true;
    std::vector<PieceType> red_sample = pool_info.red_pool;
    std::vector<PieceType> black_sample = pool_info.black_pool;
    std::shuffle(red_sample.begin(), red_sample.end(), *rng);
    std::shuffle(black_sample.begin(), black_sample.end(), *rng);

    size_t red_idx = 0;
    size_t black_idx = 0;
    for (int sq = 0; sq < kSquares; ++sq) {
      Cell& cell = cells_[sq];
      if (cell.side == Side::kNone || !cell.is_hidden) continue;
      if (cell.side == Side::kRed) {
        cell.real_type = (red_idx < red_sample.size()) ? red_sample[red_idx++]
                                                       : cell.initial_slot_type;
      } else {
        cell.real_type = (black_idx < black_sample.size())
                             ? black_sample[black_idx++]
                             : cell.initial_slot_type;
      }
    }
    RecomputeHash();
  }

  bool HasHiddenPieces() const {
    for (const auto& cell : cells_) {
      if (cell.side != Side::kNone && cell.is_hidden) return true;
    }
    return false;
  }

  Side turn() const { return turn_; }
  void set_turn(Side side) {
    if (turn_ != side) {
      const auto& hasher = ZobristHasher::Instance();
      hash_ ^= hasher.SideKey(turn_);
      turn_ = side;
      hash_ ^= hasher.SideKey(turn_);
    }
  }
  uint64_t hash() const { return hash_; }
  const Cell& cell_at(int sq) const { return cells_[sq]; }

  static PieceType EffectiveType(const Cell& c) {
    return c.is_hidden ? c.initial_slot_type : c.real_type;
  }

  UndoInfo MakeMove(const Move& move) {
    const int from_sq = Index(move.from.row, move.from.col);
    const int to_sq = Index(move.to.row, move.to.col);

    UndoInfo undo{};
    undo.from_sq = from_sq;
    undo.to_sq = to_sq;
    undo.old_from = cells_[from_sq];
    undo.old_to = cells_[to_sq];
    undo.old_hash = hash_;
    undo.old_red_gen = red_general_sq_;
    undo.old_black_gen = black_general_sq_;
    undo.old_turn = turn_;

    const auto& hasher = ZobristHasher::Instance();
    hash_ ^= hasher.SideKey(turn_);
    hash_ ^= PieceHash(from_sq, undo.old_from);
    if (undo.old_to.side != Side::kNone) {
      hash_ ^= PieceHash(to_sq, undo.old_to);
      if (!undo.old_to.is_hidden &&
          undo.old_to.real_type == PieceType::kGeneral) {
        if (undo.old_to.side == Side::kRed) red_general_sq_ = -1;
        if (undo.old_to.side == Side::kBlack) black_general_sq_ = -1;
      }
    }

    Cell moved = undo.old_from;
    if (moved.is_hidden) {
      moved.is_hidden = false;
      if (!determinized_) {
        moved.real_type = moved.initial_slot_type;
        moved.uncertain_identity = true;
      }
    }
    cells_[to_sq] = moved;
    cells_[from_sq] = Cell{};

    if (!moved.is_hidden && moved.real_type == PieceType::kGeneral) {
      if (moved.side == Side::kRed) red_general_sq_ = to_sq;
      if (moved.side == Side::kBlack) black_general_sq_ = to_sq;
    }

    hash_ ^= PieceHash(to_sq, moved);
    turn_ = OpponentOf(turn_);
    hash_ ^= hasher.SideKey(turn_);
    return undo;
  }

  void UnmakeMove(const UndoInfo& undo) {
    cells_[undo.from_sq] = undo.old_from;
    cells_[undo.to_sq] = undo.old_to;
    hash_ = undo.old_hash;
    red_general_sq_ = undo.old_red_gen;
    black_general_sq_ = undo.old_black_gen;
    turn_ = undo.old_turn;
  }

  bool AreGeneralsFacing() const {
    if (red_general_sq_ < 0 || black_general_sq_ < 0) return false;
    const int r_row = red_general_sq_ / kCols;
    const int r_col = red_general_sq_ % kCols;
    const int b_row = black_general_sq_ / kCols;
    const int b_col = black_general_sq_ % kCols;
    if (r_col != b_col) return false;
    for (int r = b_row + 1; r < r_row; ++r) {
      if (cells_[Index(r, r_col)].side != Side::kNone) return false;
    }
    return true;
  }

  bool IsGeneralUnderAttack(Side defender) const {
    const int gen_sq =
        (defender == Side::kRed) ? red_general_sq_ : black_general_sq_;
    if (gen_sq < 0) return true;
    const int gr = gen_sq / kCols;
    const int gc = gen_sq % kCols;
    const Side attacker = OpponentOf(defender);

    // 1. Orthogonal rays: Chariot, Cannon, and General facing check.
    static constexpr int kOrtho[4][2] = {{-1, 0}, {1, 0}, {0, -1}, {0, 1}};
    for (const auto& d : kOrtho) {
      int screens = 0;
      for (int r = gr + d[0], c = gc + d[1];
           r >= 0 && r < kRows && c >= 0 && c < kCols; r += d[0], c += d[1]) {
        const Cell& p = cells_[Index(r, c)];
        if (p.side == Side::kNone) continue;
        if (screens == 0) {
          if (p.side == attacker) {
            const PieceType eff = EffectiveType(p);
            if (eff == PieceType::kChariot) return true;
          }
          screens = 1;
        } else {
          if (p.side == attacker && EffectiveType(p) == PieceType::kCannon) {
            return true;
          }
          break;
        }
      }
    }

    // 2. Horse attacks (reverse L-shape check: leg is adjacent to attacker).
    static constexpr int kHorseOffsets[8][4] = {
        {-2, -1, -1, -1}, {-2, 1, -1, 1}, {2, -1, 1, -1}, {2, 1, 1, 1},
        {-1, -2, -1, -1}, {-1, 2, -1, 1}, {1, -2, 1, -1}, {1, 2, 1, 1},
    };
    for (const auto& ho : kHorseOffsets) {
      const int hr = gr + ho[0];
      const int hc = gc + ho[1];
      if (hr < 0 || hr >= kRows || hc < 0 || hc >= kCols) continue;
      const Cell& p = cells_[Index(hr, hc)];
      if (p.side == attacker && EffectiveType(p) == PieceType::kHorse) {
        const int leg_r = gr + ho[2];
        const int leg_c = gc + ho[3];
        if (cells_[Index(leg_r, leg_c)].side == Side::kNone) {
          return true;
        }
      }
    }

    // 3. Soldier attacks.
    // Red soldiers move dr = -1 (up), so a Red soldier attacks (gr, gc) from
    // (gr + 1, gc), or sideways (gr, gc +- 1) if it has crossed river.
    const int soldier_from_row = (attacker == Side::kRed) ? (gr + 1) : (gr - 1);
    if (soldier_from_row >= 0 && soldier_from_row < kRows) {
      const Cell& p = cells_[Index(soldier_from_row, gc)];
      if (p.side == attacker && EffectiveType(p) == PieceType::kSoldier) {
        return true;
      }
    }
    if (HasCrossedRiver(attacker, gr)) {
      for (int dc : {-1, 1}) {
        const int sc = gc + dc;
        if (sc < 0 || sc >= kCols) continue;
        const Cell& p = cells_[Index(gr, sc)];
        if (p.side == attacker && EffectiveType(p) == PieceType::kSoldier) {
          return true;
        }
      }
    }

    // 4. Revealed Advisor attacks (diagonal 1 step; Jieqi allows revealed
    // advisors to enter enemy palace and attack the general!).
    static constexpr int kDiag1[4][2] = {{-1, -1}, {-1, 1}, {1, -1}, {1, 1}};
    for (const auto& d : kDiag1) {
      const int ar = gr + d[0];
      const int ac = gc + d[1];
      if (ar < 0 || ar >= kRows || ac < 0 || ac >= kCols) continue;
      const Cell& p = cells_[Index(ar, ac)];
      if (p.side == attacker && EffectiveType(p) == PieceType::kAdvisor) {
        if (!p.is_hidden || IsInPalace(attacker, gr, gc)) {
          return true;
        }
      }
    }

    // 5. Revealed Elephant attacks (diagonal 2 steps with clear eye; Jieqi
    // allows revealed elephants to cross river and attack the general!).
    static constexpr int kDiag2[4][2] = {{-2, -2}, {-2, 2}, {2, -2}, {2, 2}};
    for (const auto& d : kDiag2) {
      const int er = gr + d[0];
      const int ec = gc + d[1];
      if (er < 0 || er >= kRows || ec < 0 || ec >= kCols) continue;
      const Cell& p = cells_[Index(er, ec)];
      if (p.side == attacker && EffectiveType(p) == PieceType::kElephant) {
        if (!p.is_hidden || !HasCrossedRiver(attacker, gr)) {
          const int eye_r = gr + d[0] / 2;
          const int eye_c = gc + d[1] / 2;
          if (cells_[Index(eye_r, eye_c)].side == Side::kNone) {
            return true;
          }
        }
      }
    }

    return false;
  }

  bool IsInCheck(Side side) const {
    return IsGeneralUnderAttack(side) || AreGeneralsFacing();
  }

  // Generates all legal moves for `actor` (or captures only if
  // `captures_only` is true). Guaranteed 100% consistent with
  // JieqiLogic::ValidateMove.
  void GenerateMoves(Side actor, bool captures_only, std::vector<Move>* out) {
    out->clear();

    auto try_add = [&](int fr, int fc, int tr, int tc) {
      if (tr < 0 || tr >= kRows || tc < 0 || tc >= kCols) return;
      const Cell& dst = cells_[Index(tr, tc)];
      if (dst.side == actor) return;
      if (captures_only && dst.side == Side::kNone) return;

      const Move mv{Position{fr, fc}, Position{tr, tc}};
      const UndoInfo undo = MakeMove(mv);
      const bool legal = !AreGeneralsFacing() && !IsGeneralUnderAttack(actor);
      UnmakeMove(undo);
      if (legal) {
        out->push_back(mv);
      }
    };

    for (int r = 0; r < kRows; ++r) {
      for (int c = 0; c < kCols; ++c) {
        const Cell& p = cells_[Index(r, c)];
        if (p.side != actor) continue;
        const PieceType type = EffectiveType(p);

        switch (type) {
          case PieceType::kGeneral: {
            static constexpr int kDirs[4][2] = {
                {-1, 0}, {1, 0}, {0, -1}, {0, 1}};
            for (const auto& d : kDirs) {
              const int nr = r + d[0];
              const int nc = c + d[1];
              if (IsInPalace(actor, nr, nc)) {
                try_add(r, c, nr, nc);
              }
            }
            break;
          }

          case PieceType::kAdvisor: {
            static constexpr int kDirs[4][2] = {
                {-1, -1}, {-1, 1}, {1, -1}, {1, 1}};
            for (const auto& d : kDirs) {
              const int nr = r + d[0];
              const int nc = c + d[1];
              if (p.is_hidden && !IsInPalace(actor, nr, nc)) continue;
              try_add(r, c, nr, nc);
            }
            break;
          }

          case PieceType::kElephant: {
            static constexpr int kDirs[4][2] = {
                {-2, -2}, {-2, 2}, {2, -2}, {2, 2}};
            for (const auto& d : kDirs) {
              const int nr = r + d[0];
              const int nc = c + d[1];
              if (nr < 0 || nr >= kRows || nc < 0 || nc >= kCols) continue;
              if (p.is_hidden && HasCrossedRiver(actor, nr)) continue;
              const int eye_r = r + d[0] / 2;
              const int eye_c = c + d[1] / 2;
              if (cells_[Index(eye_r, eye_c)].side != Side::kNone) continue;
              try_add(r, c, nr, nc);
            }
            break;
          }

          case PieceType::kHorse: {
            static constexpr int kDirs[8][4] = {
                {-2, -1, -1, 0}, {-2, 1, -1, 0}, {2, -1, 1, 0},  {2, 1, 1, 0},
                {-1, -2, 0, -1}, {-1, 2, 0, 1},  {1, -2, 0, -1}, {1, 2, 0, 1},
            };
            for (const auto& d : kDirs) {
              const int nr = r + d[0];
              const int nc = c + d[1];
              if (nr < 0 || nr >= kRows || nc < 0 || nc >= kCols) continue;
              if (cells_[Index(r + d[2], c + d[3])].side != Side::kNone) {
                continue;
              }
              try_add(r, c, nr, nc);
            }
            break;
          }

          case PieceType::kChariot: {
            static constexpr int kDirs[4][2] = {
                {-1, 0}, {1, 0}, {0, -1}, {0, 1}};
            for (const auto& d : kDirs) {
              for (int nr = r + d[0], nc = c + d[1];
                   nr >= 0 && nr < kRows && nc >= 0 && nc < kCols;
                   nr += d[0], nc += d[1]) {
                const Cell& target = cells_[Index(nr, nc)];
                if (target.side == Side::kNone) {
                  if (!captures_only) try_add(r, c, nr, nc);
                } else {
                  if (target.side != actor) try_add(r, c, nr, nc);
                  break;
                }
              }
            }
            break;
          }

          case PieceType::kCannon: {
            static constexpr int kDirs[4][2] = {
                {-1, 0}, {1, 0}, {0, -1}, {0, 1}};
            for (const auto& d : kDirs) {
              bool jumped = false;
              for (int nr = r + d[0], nc = c + d[1];
                   nr >= 0 && nr < kRows && nc >= 0 && nc < kCols;
                   nr += d[0], nc += d[1]) {
                const Cell& target = cells_[Index(nr, nc)];
                if (!jumped) {
                  if (target.side == Side::kNone) {
                    if (!captures_only) try_add(r, c, nr, nc);
                  } else {
                    jumped = true;
                  }
                } else if (target.side != Side::kNone) {
                  if (target.side != actor) try_add(r, c, nr, nc);
                  break;
                }
              }
            }
            break;
          }

          case PieceType::kSoldier: {
            const int forward = (actor == Side::kRed) ? -1 : 1;
            try_add(r, c, r + forward, c);
            if (HasCrossedRiver(actor, r)) {
              try_add(r, c, r, c - 1);
              try_add(r, c, r, c + 1);
            }
            break;
          }

          case PieceType::kNone:
          case PieceType::kHidden:
            break;
        }
      }
    }
  }

  int32_t PieceMaterialValue(const Cell& cell) const {
    if (cell.side == Side::kNone) return 0;
    if (!determinized_ && (cell.is_hidden || cell.uncertain_identity)) {
      const int32_t expected =
          (cell.side == Side::kRed) ? red_expected_val_ : black_expected_val_;
      return cell.uncertain_identity ? (expected + kRevealUncertaintyBonusCp)
                                     : expected;
    }
    return BasePieceValue(cell.real_type);
  }

  // Static evaluation from Red's perspective (positive = Red advantage).
  int32_t EvaluateRed() const {
    if (red_general_sq_ < 0) return -kMateScore;
    if (black_general_sq_ < 0) return kMateScore;

    int32_t score = 0;
    for (int r = 0; r < kRows; ++r) {
      for (int c = 0; c < kCols; ++c) {
        const Cell& cell = cells_[Index(r, c)];
        if (cell.side == Side::kNone) continue;

        int32_t val = PieceMaterialValue(cell);
        if (!cell.is_hidden && !cell.uncertain_identity) {
          val += PstBonus(cell.real_type, cell.side, r, c);
          // Lightweight mobility bonus for major revealed pieces.
          if (cell.real_type == PieceType::kChariot) {
            val += CountChariotReach(r, c) * 3;
          } else if (cell.real_type == PieceType::kHorse) {
            val += CountHorseReach(r, c) * 4;
          }
        } else {
          // Small positional preference for hidden pieces on active slots.
          val += PstBonus(cell.initial_slot_type, cell.side, r, c) / 3;
        }

        if (cell.side == Side::kRed) {
          score += val;
        } else {
          score -= val;
        }
      }
    }

    if (IsGeneralUnderAttack(Side::kBlack)) {
      score += kCheckBonusCp;
    }
    if (IsGeneralUnderAttack(Side::kRed)) {
      score -= kCheckBonusCp;
    }
    return score;
  }

  int32_t EvaluateForSide(Side side) const {
    const int32_t red_score = EvaluateRed();
    return (side == Side::kRed) ? red_score : -red_score;
  }

 private:
  uint64_t PieceHash(int sq, const Cell& c) const {
    if (c.side == Side::kNone) return 0ULL;
    const auto& hasher = ZobristHasher::Instance();
    if (c.is_hidden) {
      const PieceType key_type =
          determinized_ ? c.real_type : PieceType::kHidden;
      return hasher.PieceKey(sq, c.side, key_type, /*is_hidden=*/true);
    }
    uint64_t key =
        hasher.PieceKey(sq, c.side, c.real_type, /*is_hidden=*/false);
    if (c.uncertain_identity) {
      // Disjoint orthogonal key slot so expectation-mode uncertain moves never
      // collide with true revealed pieces in the shared transposition table.
      key ^=
          hasher.PieceKey(sq, c.side, PieceType::kHidden, /*is_hidden=*/false);
    }
    return key;
  }

  void RecomputeHash() {
    const auto& hasher = ZobristHasher::Instance();
    hash_ = hasher.SideKey(turn_);
    if (!determinized_) {
      // Mix mode salt and dynamic expected hidden values so expectation-mode
      // TT entries are isolated from determinized worlds and different pools.
      constexpr uint64_t kExpectationModeSalt = 0xD1B54A32D192ED03ULL;
      const uint64_t pool_bits =
          (static_cast<uint64_t>(static_cast<uint32_t>(red_expected_val_))
           << 32) ^
          static_cast<uint64_t>(static_cast<uint32_t>(black_expected_val_));
      uint64_t mixed = pool_bits ^ kExpectationModeSalt;
      mixed = (mixed ^ (mixed >> 30)) * 0xBF58476D1CE4E5B9ULL;
      mixed = (mixed ^ (mixed >> 27)) * 0x94D049BB133111EBULL;
      hash_ ^= (mixed ^ (mixed >> 31));
    }
    for (int sq = 0; sq < kSquares; ++sq) {
      if (cells_[sq].side != Side::kNone) {
        hash_ ^= PieceHash(sq, cells_[sq]);
      }
    }
  }

  int CountChariotReach(int r, int c) const {
    int reach = 0;
    static constexpr int kDirs[4][2] = {{-1, 0}, {1, 0}, {0, -1}, {0, 1}};
    for (const auto& d : kDirs) {
      for (int nr = r + d[0], nc = c + d[1];
           nr >= 0 && nr < kRows && nc >= 0 && nc < kCols;
           nr += d[0], nc += d[1]) {
        ++reach;
        if (cells_[Index(nr, nc)].side != Side::kNone) break;
      }
    }
    return reach;
  }

  int CountHorseReach(int r, int c) const {
    int reach = 0;
    static constexpr int kDirs[8][4] = {
        {-2, -1, -1, 0}, {-2, 1, -1, 0}, {2, -1, 1, 0},  {2, 1, 1, 0},
        {-1, -2, 0, -1}, {-1, 2, 0, 1},  {1, -2, 0, -1}, {1, 2, 0, 1},
    };
    for (const auto& d : kDirs) {
      const int nr = r + d[0];
      const int nc = c + d[1];
      if (nr < 0 || nr >= kRows || nc < 0 || nc >= kCols) continue;
      if (cells_[Index(r + d[2], c + d[3])].side == Side::kNone) {
        ++reach;
      }
    }
    return reach;
  }

  std::array<Cell, kSquares> cells_{};
  Side turn_ = Side::kRed;
  uint64_t hash_ = 0;
  int red_general_sq_ = -1;
  int black_general_sq_ = -1;
  int32_t red_expected_val_ = 310;
  int32_t black_expected_val_ = 310;
  bool determinized_ = false;
};

bool SameMove(const Move& a, const Move& b) {
  return a.from == b.from && a.to == b.to;
}

// Per-thread Alpha-Beta + Quiescence search worker sharing a
// TranspositionTable.
class SearchWorker {
 public:
  SearchWorker(TranspositionTable* tt, SteadyClock::time_point deadline,
               std::atomic<bool>* stop_flag, bool enable_quiescence)
      : tt_(tt),
        deadline_(deadline),
        stop_flag_(stop_flag),
        enable_quiescence_(enable_quiescence) {}

  int64_t nodes() const { return nodes_; }
  bool timed_out() const { return timed_out_; }

  int32_t SearchRootDepth(FastBoard* board, int depth,
                          const std::vector<Move>& root_moves,
                          const Move& preferred_first,
                          std::vector<int32_t>* out_scores,
                          Move* out_best_move) {
    std::vector<size_t> order(root_moves.size());
    for (size_t i = 0; i < root_moves.size(); ++i) order[i] = i;

    std::stable_sort(order.begin(), order.end(), [&](size_t lhs, size_t rhs) {
      return ScoreMove(*board, root_moves[lhs], preferred_first, 0) >
             ScoreMove(*board, root_moves[rhs], preferred_first, 0);
    });

    int32_t alpha = -kInfScore;
    const int32_t beta = kInfScore;
    int32_t best_score = -kInfScore;
    Move best_move = root_moves[order[0]];

    for (size_t ord_idx = 0; ord_idx < order.size(); ++ord_idx) {
      const size_t move_idx = order[ord_idx];
      const Move& mv = root_moves[move_idx];
      const UndoInfo undo = board->MakeMove(mv);
      int32_t score = 0;
      bool exact_score = false;
      if (ord_idx == 0) {
        score = -AlphaBeta(board, depth - 1, -beta, -alpha, 1);
        exact_score = true;
      } else {
        // Principal Variation Search (zero-window scout followed by re-search).
        score = -AlphaBeta(board, depth - 1, -alpha - 1, -alpha, 1);
        if (!ShouldStop() && score > alpha && score < beta) {
          score = -AlphaBeta(board, depth - 1, -beta, -alpha, 1);
          exact_score = true;
        }
      }
      board->UnmakeMove(undo);

      if (ShouldStop()) {
        break;
      }

      if (out_scores != nullptr && move_idx < out_scores->size()) {
        if (exact_score) {
          (*out_scores)[move_idx] = score;
        } else {
          // Zero-window fail-low yields an upper bound; never inflate a lower
          // baseline score up to `alpha`.
          (*out_scores)[move_idx] = std::min((*out_scores)[move_idx], score);
        }
      }
      if (score > best_score) {
        best_score = score;
        best_move = mv;
      }
      if (score > alpha) {
        alpha = score;
      }
    }

    if (!timed_out_ && out_best_move != nullptr) {
      *out_best_move = best_move;
    }
    return best_score;
  }

  // Evaluates every root move with a full window at shallow depth (used by
  // kEasy top-K selection and kMaster initial score seeding).
  void EvaluateAllRootMoves(FastBoard* board, int depth,
                            const std::vector<Move>& root_moves,
                            std::vector<int32_t>* out_scores) {
    out_scores->assign(root_moves.size(), -kInfScore);
    for (size_t i = 0; i < root_moves.size(); ++i) {
      const UndoInfo undo = board->MakeMove(root_moves[i]);
      const int32_t score =
          -AlphaBeta(board, depth - 1, -kInfScore, kInfScore, 1);
      board->UnmakeMove(undo);
      if (ShouldStop()) break;
      (*out_scores)[i] = score;
    }
  }

 private:
  bool ShouldStop() {
    if (timed_out_) return true;
    if ((nodes_ & 1023) == 0) {
      if ((stop_flag_ != nullptr &&
           stop_flag_->load(std::memory_order_relaxed)) ||
          SteadyClock::now() >= deadline_) {
        timed_out_ = true;
        return true;
      }
    }
    return false;
  }

  int32_t ScoreMove(const FastBoard& board, const Move& mv, const Move& tt_move,
                    int ply) const {
    if (tt_move.from.IsValidXiangqi() && SameMove(mv, tt_move)) {
      return 1'000'000;
    }
    const Cell& src = board.cell_at(Index(mv.from.row, mv.from.col));
    const Cell& dst = board.cell_at(Index(mv.to.row, mv.to.col));
    int32_t s = 0;
    if (dst.side != Side::kNone) {
      // MVV-LVA: prioritize capturing high-value pieces with low-value pieces.
      s += 20'000 + 16 * board.PieceMaterialValue(dst) -
           board.PieceMaterialValue(src);
    } else if (ply < kMaxPly) {
      if (SameMove(mv, killers_[ply][0])) {
        s += 9'000;
      } else if (SameMove(mv, killers_[ply][1])) {
        s += 8'000;
      }
    }
    if (src.is_hidden) {
      s += 250;
    }
    return s;
  }

  void RecordKiller(int ply, const Move& mv) {
    if (ply >= kMaxPly) return;
    if (!SameMove(killers_[ply][0], mv)) {
      killers_[ply][1] = killers_[ply][0];
      killers_[ply][0] = mv;
    }
  }

  int32_t Quiesce(FastBoard* board, int32_t alpha, int32_t beta, int qply) {
    ++nodes_;
    if (ShouldStop()) return 0;

    // Fail-soft quiescence search so zero-window PVS scouts receive accurate
    // bounds rather than hard-clamped `beta`.
    int32_t best_score = board->EvaluateForSide(board->turn());
    if (best_score >= beta) return best_score;
    if (best_score > alpha) alpha = best_score;
    if (qply >= kMaxQuiescePly) return best_score;

    std::vector<Move> captures;
    board->GenerateMoves(board->turn(), /*captures_only=*/true, &captures);
    if (captures.empty()) return best_score;

    std::sort(captures.begin(), captures.end(),
              [&](const Move& a, const Move& b) {
                return ScoreMove(*board, a, Move{}, kMaxPly) >
                       ScoreMove(*board, b, Move{}, kMaxPly);
              });

    for (const Move& mv : captures) {
      const UndoInfo undo = board->MakeMove(mv);
      const int32_t score = -Quiesce(board, -beta, -alpha, qply + 1);
      board->UnmakeMove(undo);
      if (ShouldStop()) return 0;
      if (score > best_score) {
        best_score = score;
        if (score > alpha) {
          alpha = score;
          if (alpha >= beta) return best_score;
        }
      }
    }
    return best_score;
  }

  int32_t AlphaBeta(FastBoard* board, int depth, int32_t alpha, int32_t beta,
                    int ply) {
    ++nodes_;
    if (ShouldStop()) return 0;

    if (ply >= kMaxPly) {
      return board->EvaluateForSide(board->turn());
    }

    const int32_t orig_alpha = alpha;
    Move tt_move{};
    TTEntry tt_entry{};
    if (tt_ != nullptr && tt_->Probe(board->hash(), &tt_entry)) {
      tt_move = tt_entry.best_move;
      if (tt_entry.depth >= depth) {
        int32_t tt_score = tt_entry.score;
        if (tt_score > kMateThreshold) tt_score -= ply;
        if (tt_score < -kMateThreshold) tt_score += ply;
        if (tt_entry.flag == TTFlag::kExact) return tt_score;
        if (tt_entry.flag == TTFlag::kLowerBound && tt_score >= beta) {
          return tt_score;
        }
        if (tt_entry.flag == TTFlag::kUpperBound && tt_score <= alpha) {
          return tt_score;
        }
      }
    }

    if (depth <= 0) {
      return enable_quiescence_ ? Quiesce(board, alpha, beta, 0)
                                : board->EvaluateForSide(board->turn());
    }

    std::vector<Move> moves;
    board->GenerateMoves(board->turn(), /*captures_only=*/false, &moves);
    if (moves.empty()) {
      // In Xiangqi and Jieqi, both checkmate and stalemate are losses for the
      // side to move.
      return -kMateScore + ply;
    }

    std::sort(moves.begin(), moves.end(), [&](const Move& a, const Move& b) {
      return ScoreMove(*board, a, tt_move, ply) >
             ScoreMove(*board, b, tt_move, ply);
    });

    int32_t best_score = -kInfScore;
    Move best_move = moves[0];

    for (size_t i = 0; i < moves.size(); ++i) {
      const Move& mv = moves[i];
      const bool is_capture =
          board->cell_at(Index(mv.to.row, mv.to.col)).side != Side::kNone;
      const UndoInfo undo = board->MakeMove(mv);

      int32_t score = 0;
      if (i == 0) {
        score = -AlphaBeta(board, depth - 1, -beta, -alpha, ply + 1);
      } else {
        score = -AlphaBeta(board, depth - 1, -alpha - 1, -alpha, ply + 1);
        if (!ShouldStop() && score > alpha && score < beta) {
          score = -AlphaBeta(board, depth - 1, -beta, -alpha, ply + 1);
        }
      }
      board->UnmakeMove(undo);

      if (ShouldStop()) return 0;

      if (score > best_score) {
        best_score = score;
        best_move = mv;
      }
      if (score > alpha) {
        alpha = score;
        if (alpha >= beta) {
          if (!is_capture) RecordKiller(ply, mv);
          break;
        }
      }
    }

    if (tt_ != nullptr && !timed_out_) {
      TTFlag flag = TTFlag::kExact;
      if (best_score <= orig_alpha) {
        flag = TTFlag::kUpperBound;
      } else if (best_score >= beta) {
        flag = TTFlag::kLowerBound;
      }
      int32_t store_score = best_score;
      if (store_score > kMateThreshold) store_score += ply;
      if (store_score < -kMateThreshold) store_score -= ply;
      tt_->Store(board->hash(), store_score, static_cast<int16_t>(depth), flag,
                 best_move);
    }

    return best_score;
  }

  TranspositionTable* tt_;  // Non-owning.
  SteadyClock::time_point deadline_;
  std::atomic<bool>* stop_flag_;  // Non-owning.
  bool enable_quiescence_ = true;
  int64_t nodes_ = 0;
  bool timed_out_ = false;
  std::array<std::array<Move, 2>, kMaxPly> killers_{};
};

}  // namespace

SearchEngine::SearchEngine(size_t tt_buckets) : tt_(tt_buckets) {}

std::vector<Move> SearchEngine::GenerateLegalMoves(
    const BoardSnapshot& visible_state, Side actor) {
  const HiddenPoolInfo pools = InferHiddenPools(visible_state);
  FastBoard board(visible_state, pools, /*determinized=*/false);
  board.set_turn(actor);
  std::vector<Move> moves;
  board.GenerateMoves(actor, /*captures_only=*/false, &moves);
  return moves;
}

int32_t SearchEngine::EvaluateCentipawns(
    const BoardSnapshot& visible_state) const {
  const HiddenPoolInfo pools = InferHiddenPools(visible_state);
  const FastBoard board(visible_state, pools, /*determinized=*/false);
  return board.EvaluateRed();
}

float SearchEngine::EvaluateWinrate(const BoardSnapshot& visible_state) const {
  return CentipawnsToWinrate(EvaluateCentipawns(visible_state));
}

SearchOutput SearchEngine::ComputeBestMove(const BoardSnapshot& visible_state,
                                           Side ai_side,
                                           const SearchConfig& cfg) {
  const auto start_time = SteadyClock::now();
  SearchOutput out{};

  if (ai_side == Side::kNone) {
    return out;
  }

  const int32_t budget_ms = std::clamp(cfg.time_budget_ms, 20, 30'000);
  const auto deadline = start_time + std::chrono::milliseconds(budget_ms);

  const HiddenPoolInfo pools = InferHiddenPools(visible_state);
  FastBoard root_board(visible_state, pools, /*determinized=*/false);
  root_board.set_turn(ai_side);

  std::vector<Move> root_moves;
  root_board.GenerateMoves(ai_side, /*captures_only=*/false, &root_moves);
  if (root_moves.empty()) {
    out.winrate_estimate = 0.0f;
    out.elapsed_ms = static_cast<int32_t>(
        std::chrono::duration_cast<std::chrono::milliseconds>(
            SteadyClock::now() - start_time)
            .count());
    return out;
  }

  // Single forced legal move: return immediately without wasting budget.
  if (root_moves.size() == 1) {
    out.best_move = root_moves[0];
    out.search_depth = 1;
    out.nodes_searched = 1;
    out.winrate_estimate =
        CentipawnsToWinrate(root_board.EvaluateForSide(ai_side));
    out.elapsed_ms = static_cast<int32_t>(
        std::chrono::duration_cast<std::chrono::milliseconds>(
            SteadyClock::now() - start_time)
            .count());
    return out;
  }

  std::atomic<bool> stop_flag{false};

  // -------------------------------------------------------------------------
  // Tier 1: kEasy — depth 2 expectation search + mild top-K randomization.
  // -------------------------------------------------------------------------
  if (cfg.difficulty == Difficulty::kEasy) {
    SearchWorker worker(&tt_, deadline, &stop_flag,
                        /*enable_quiescence=*/false);
    std::vector<int32_t> scores;
    worker.EvaluateAllRootMoves(&root_board, /*depth=*/2, root_moves, &scores);

    std::vector<size_t> indices(root_moves.size());
    for (size_t i = 0; i < root_moves.size(); ++i) indices[i] = i;
    std::stable_sort(indices.begin(), indices.end(),
                     [&](size_t a, size_t b) { return scores[a] > scores[b]; });

    const int32_t top_score = scores[indices[0]];
    std::vector<size_t> candidates;
    candidates.push_back(indices[0]);
    // Never inject noise when a forced mate is available.
    if (top_score < kMateThreshold) {
      for (size_t k = 1;
           k < indices.size() &&
           static_cast<int>(candidates.size()) < kEasyTopKCandidates;
           ++k) {
        if (top_score - scores[indices[k]] <= kEasyNoiseWindowCp) {
          candidates.push_back(indices[k]);
        }
      }
    }

    std::mt19937_64 rng(
        root_board.hash() ^
        static_cast<uint64_t>(start_time.time_since_epoch().count()));
    const size_t picked_idx = candidates[rng() % candidates.size()];

    out.best_move = root_moves[picked_idx];
    out.search_depth = 2;
    out.nodes_searched = worker.nodes();
    out.winrate_estimate = CentipawnsToWinrate(scores[picked_idx]);
    out.elapsed_ms = static_cast<int32_t>(
        std::chrono::duration_cast<std::chrono::milliseconds>(
            SteadyClock::now() - start_time)
            .count());
    return out;
  }

  // -------------------------------------------------------------------------
  // Tier 2: kMedium — Iterative Deepening Alpha-Beta + MVV-LVA + Quiescence +
  // Zobrist TT (single thread).
  // -------------------------------------------------------------------------
  if (cfg.difficulty == Difficulty::kMedium) {
    constexpr int kMaxMediumDepth = 8;
    SearchWorker worker(&tt_, deadline, &stop_flag, /*enable_quiescence=*/true);
    Move best_move = root_moves[0];
    int32_t best_score = root_board.EvaluateForSide(ai_side);
    int completed_depth = 0;

    for (int depth = 1; depth <= kMaxMediumDepth; ++depth) {
      Move iter_best = best_move;
      const int32_t iter_score = worker.SearchRootDepth(
          &root_board, depth, root_moves, best_move, nullptr, &iter_best);
      if (worker.timed_out()) {
        break;
      }
      best_move = iter_best;
      best_score = iter_score;
      completed_depth = depth;
      if (best_score >= kMateThreshold) {
        break;
      }
      if (SteadyClock::now() >= deadline) {
        break;
      }
    }

    out.best_move = best_move;
    out.search_depth = std::max(completed_depth, 1);
    out.nodes_searched = worker.nodes();
    out.winrate_estimate = CentipawnsToWinrate(best_score);
    out.elapsed_ms = static_cast<int32_t>(
        std::chrono::duration_cast<std::chrono::milliseconds>(
            SteadyClock::now() - start_time)
            .count());
    return out;
  }

  // -------------------------------------------------------------------------
  // Tier 3: kMaster — Multi-threaded Determinized Root-Parallel Information
  // Set Search (falls back to Lazy SMP when all pieces are already revealed).
  // -------------------------------------------------------------------------
  const int num_threads = std::clamp(cfg.worker_threads, 1, 16);
  const bool has_hidden = root_board.HasHiddenPieces();

  if (!has_hidden) {
    // Full-information endgame/tactical board: Lazy SMP across worker threads
    // sharing the sharded-lock TranspositionTable.
    struct SmpResult {
      Move best_move{};
      int32_t best_score = -kInfScore;
      int completed_depth = 0;
      int64_t nodes = 0;
    };

    std::vector<SmpResult> results(static_cast<size_t>(num_threads));
    std::vector<std::thread> threads;
    threads.reserve(static_cast<size_t>(num_threads));

    for (int t = 0; t < num_threads; ++t) {
      threads.emplace_back([&, t]() {
        FastBoard local_board = root_board;
        SearchWorker worker(&tt_, deadline, &stop_flag,
                            /*enable_quiescence=*/true);
        std::vector<Move> local_moves = root_moves;
        if (t > 0 && local_moves.size() > 1) {
          std::rotate(local_moves.begin(),
                      local_moves.begin() +
                          static_cast<ptrdiff_t>(static_cast<size_t>(t) %
                                                 local_moves.size()),
                      local_moves.end());
        }

        Move best_move = local_moves[0];
        int32_t best_score = local_board.EvaluateForSide(ai_side);
        int completed_depth = 0;

        constexpr int kMaxSmpDepth = 10;
        for (int depth = 1; depth <= kMaxSmpDepth; ++depth) {
          if (stop_flag.load(std::memory_order_relaxed)) break;
          Move iter_best = best_move;
          const int32_t iter_score = worker.SearchRootDepth(
              &local_board, depth, local_moves, best_move, nullptr, &iter_best);
          if (worker.timed_out()) break;
          best_move = iter_best;
          best_score = iter_score;
          completed_depth = depth;
          if (best_score >= kMateThreshold) {
            stop_flag.store(true, std::memory_order_relaxed);
            break;
          }
          if (stop_flag.load(std::memory_order_relaxed) ||
              SteadyClock::now() >= deadline) {
            break;
          }
        }
        results[static_cast<size_t>(t)] = SmpResult{
            .best_move = best_move,
            .best_score = best_score,
            .completed_depth = completed_depth,
            .nodes = worker.nodes(),
        };
      });
    }

    for (auto& th : threads) {
      if (th.joinable()) th.join();
    }

    size_t best_worker = 0;
    int64_t total_nodes = 0;
    for (size_t t = 0; t < results.size(); ++t) {
      total_nodes += results[t].nodes;
      if (results[t].completed_depth > results[best_worker].completed_depth ||
          (results[t].completed_depth == results[best_worker].completed_depth &&
           results[t].best_score > results[best_worker].best_score)) {
        best_worker = t;
      }
    }

    out.best_move = results[best_worker].best_move;
    out.search_depth = std::max(results[best_worker].completed_depth, 1);
    out.nodes_searched = total_nodes;
    out.winrate_estimate = CentipawnsToWinrate(results[best_worker].best_score);
    out.elapsed_ms = static_cast<int32_t>(
        std::chrono::duration_cast<std::chrono::milliseconds>(
            SteadyClock::now() - start_time)
            .count());
    return out;
  }

  // Imperfect-information Jieqi position: spawn worker threads that sample
  // consistent determinizations from the remaining unknown piece pools, run
  // iterative-deepening Alpha-Beta on each determinization, and aggregate root
  // move expected scores.
  struct DeterminizationStats {
    std::vector<double> score_sums;
    std::vector<int32_t> best_votes;
    std::vector<int32_t> sample_counts;
    int64_t nodes = 0;
    int max_depth = 0;
    int completed_samples = 0;
  };

  std::vector<DeterminizationStats> thread_stats(
      static_cast<size_t>(num_threads));
  std::vector<std::thread> threads;
  threads.reserve(static_cast<size_t>(num_threads));

  constexpr int kMaxSamplesPerThread = 4;
  constexpr int kMaxDetDepth = 6;
  const int32_t per_sample_ms =
      std::max<int32_t>(30, budget_ms / kMaxSamplesPerThread);

  for (int t = 0; t < num_threads; ++t) {
    threads.emplace_back([&, t]() {
      auto& st = thread_stats[static_cast<size_t>(t)];
      st.score_sums.assign(root_moves.size(), 0.0);
      st.best_votes.assign(root_moves.size(), 0);
      st.sample_counts.assign(root_moves.size(), 0);

      std::mt19937_64 rng(
          root_board.hash() ^
          (0x9E3779B97F4A7C15ULL * static_cast<uint64_t>(t + 1)) ^
          static_cast<uint64_t>(start_time.time_since_epoch().count()));

      for (int sample = 0; sample < kMaxSamplesPerThread; ++sample) {
        const auto now = SteadyClock::now();
        if (sample > 0 && now >= deadline) break;

        const auto sample_deadline =
            std::min(deadline, now + std::chrono::milliseconds(per_sample_ms));

        FastBoard det_board = root_board;
        det_board.ApplyDeterminization(pools, &rng);

        SearchWorker worker(&tt_, sample_deadline, &stop_flag,
                            /*enable_quiescence=*/true);

        // Step 1: full-window depth-2 baseline across all root moves so every
        // candidate gets an unbiased expected score in this determinization.
        std::vector<int32_t> move_scores;
        worker.EvaluateAllRootMoves(&det_board, /*depth=*/2, root_moves,
                                    &move_scores);

        Move best_move = root_moves[0];
        int32_t best_score = -kInfScore;
        int sample_depth = 0;
        if (!worker.timed_out()) {
          sample_depth = 2;
          for (size_t i = 0; i < root_moves.size(); ++i) {
            if (move_scores[i] > best_score) {
              best_score = move_scores[i];
              best_move = root_moves[i];
            }
          }
          // Step 2: deeper iterative deepening PVS on this determinization.
          for (int d = 3; d <= kMaxDetDepth; ++d) {
            if (SteadyClock::now() >= sample_deadline) break;
            std::vector<int32_t> deeper_scores = move_scores;
            Move iter_best = best_move;
            const int32_t iter_score =
                worker.SearchRootDepth(&det_board, d, root_moves, best_move,
                                       &deeper_scores, &iter_best);
            if (worker.timed_out()) break;
            move_scores = std::move(deeper_scores);
            best_move = iter_best;
            best_score = iter_score;
            sample_depth = d;
            if (best_score >= kMateThreshold) break;
          }
        } else {
          // Ultra-tight budget fallback: depth-1 evaluation.
          sample_depth = 1;
          for (size_t i = 0; i < root_moves.size(); ++i) {
            if (move_scores[i] == -kInfScore) {
              const UndoInfo undo = det_board.MakeMove(root_moves[i]);
              move_scores[i] = -det_board.EvaluateForSide(det_board.turn());
              det_board.UnmakeMove(undo);
            }
            if (move_scores[i] > best_score) {
              best_score = move_scores[i];
              best_move = root_moves[i];
            }
          }
        }

        st.nodes += worker.nodes();
        st.max_depth = std::max(st.max_depth, sample_depth);
        ++st.completed_samples;
        for (size_t i = 0; i < root_moves.size(); ++i) {
          if (move_scores[i] > -kInfScore) {
            st.score_sums[i] += static_cast<double>(move_scores[i]);
            ++st.sample_counts[i];
          }
          if (SameMove(root_moves[i], best_move)) {
            ++st.best_votes[i];
          }
        }
      }
    });
  }

  for (auto& th : threads) {
    if (th.joinable()) th.join();
  }

  std::vector<double> agg_scores(root_moves.size(), 0.0);
  std::vector<int32_t> agg_counts(root_moves.size(), 0);
  std::vector<int32_t> agg_votes(root_moves.size(), 0);
  int64_t total_nodes = 0;
  int max_depth = 1;
  int total_samples = 0;

  for (const auto& st : thread_stats) {
    total_nodes += st.nodes;
    max_depth = std::max(max_depth, st.max_depth);
    total_samples += st.completed_samples;
    for (size_t i = 0; i < root_moves.size(); ++i) {
      agg_scores[i] += st.score_sums[i];
      agg_counts[i] += st.sample_counts[i];
      agg_votes[i] += st.best_votes[i];
    }
  }

  size_t best_idx = 0;
  double best_combined = -1e18;
  double best_avg_cp = 0.0;
  for (size_t i = 0; i < root_moves.size(); ++i) {
    const double avg_cp = (agg_counts[i] > 0) ? (agg_scores[i] / agg_counts[i])
                                              : static_cast<double>(-kInfScore);
    const double vote_bonus =
        (total_samples > 0)
            ? (35.0 * static_cast<double>(agg_votes[i]) / total_samples)
            : 0.0;
    const double combined = avg_cp + vote_bonus;
    if (combined > best_combined) {
      best_combined = combined;
      best_avg_cp = avg_cp;
      best_idx = i;
    }
  }

  out.best_move = root_moves[best_idx];
  out.search_depth = max_depth;
  out.nodes_searched = std::max<int64_t>(total_nodes, 1);
  out.winrate_estimate =
      CentipawnsToWinrate(static_cast<int32_t>(std::llround(best_avg_cp)));
  out.elapsed_ms = static_cast<int32_t>(
      std::chrono::duration_cast<std::chrono::milliseconds>(SteadyClock::now() -
                                                            start_time)
          .count());
  return out;
}

}  // namespace xiangqi::ai
