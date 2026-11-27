#include "xiangqi/engine/jieqi_logic.h"

#if defined(__linux__)
#include <sys/random.h>
#endif

#include <algorithm>
#include <array>
#include <cerrno>
#include <cstddef>
#include <cstdint>
#include <cstdlib>
#include <random>
#include <utility>
#include <vector>

namespace xiangqi {

namespace {

struct SlotSpec {
  int row;
  int col;
  PieceType slot_type;
};

// 标准象棋红方 15 枚非帅棋子初始站位（黑方镜像对称）
constexpr SlotSpec kRedHiddenSlots[15] = {
    {9, 0, PieceType::kChariot},  {9, 1, PieceType::kHorse},
    {9, 2, PieceType::kElephant}, {9, 3, PieceType::kAdvisor},
    {9, 5, PieceType::kAdvisor},  {9, 6, PieceType::kElephant},
    {9, 7, PieceType::kHorse},    {9, 8, PieceType::kChariot},
    {7, 1, PieceType::kCannon},   {7, 7, PieceType::kCannon},
    {6, 0, PieceType::kSoldier},  {6, 2, PieceType::kSoldier},
    {6, 4, PieceType::kSoldier},  {6, 6, PieceType::kSoldier},
    {6, 8, PieceType::kSoldier},
};

// 密码学安全随机种子初始化：Linux 使用 getrandom(2)，非 Linux 使用
// std::random_device
std::mt19937_64 CreateSecureRng() {
  std::array<uint32_t, 8> seed_words{};
  bool seeded = false;

#if defined(__linux__)
  uint8_t* bytes = reinterpret_cast<uint8_t*>(seed_words.data());
  size_t remaining = seed_words.size() * sizeof(uint32_t);
  size_t offset = 0;
  seeded = true;
  while (remaining > 0) {
    const ssize_t n = ::getrandom(bytes + offset, remaining, 0);
    if (n > 0) {
      offset += static_cast<size_t>(n);
      remaining -= static_cast<size_t>(n);
    } else if (n < 0 && errno == EINTR) {
      continue;
    } else {
      seeded = false;
      break;
    }
  }
#endif

  if (!seeded) {
    std::random_device rd;
    for (auto& w : seed_words) {
      w = rd();
    }
  }

  std::seed_seq seq(seed_words.begin(), seed_words.end());
  return std::mt19937_64(seq);
}

void SetReason(std::string* reason, const char* msg) {
  if (reason) *reason = msg;
}

}  // namespace

JieqiLogic::JieqiLogic() { InitBoard(); }

void JieqiLogic::InitBoard() {
  board_.fill(InternalPiece{});
  current_turn_ = Side::kRed;
  seq_version_ = 1;
  move_count_ = 0;
  game_over_ = false;
  winner_ = Side::kNone;
  red_captured_.clear();
  red_captured_hidden_.clear();
  black_captured_.clear();
  black_captured_hidden_.clear();
  history_.clear();

  std::mt19937_64 rng = CreateSecureRng();

  auto make_pool = []() {
    return std::vector<PieceType>{
        PieceType::kChariot, PieceType::kChariot,  PieceType::kHorse,
        PieceType::kHorse,   PieceType::kElephant, PieceType::kElephant,
        PieceType::kAdvisor, PieceType::kAdvisor,  PieceType::kCannon,
        PieceType::kCannon,  PieceType::kSoldier,  PieceType::kSoldier,
        PieceType::kSoldier, PieceType::kSoldier,  PieceType::kSoldier,
    };
  };

  int32_t next_id = 1;

  // 1. 放置双方明帅 / 明将
  board_[Index(9, 4)] = InternalPiece{
      next_id++, Side::kRed, PieceType::kGeneral, PieceType::kGeneral, false};
  board_[Index(0, 4)] = InternalPiece{
      next_id++, Side::kBlack, PieceType::kGeneral, PieceType::kGeneral, false};

  // 2. 分别打乱红方与黑方的 15 枚暗子（真实身份只存于服务端内存）
  auto red_pool = make_pool();
  auto black_pool = make_pool();
  std::shuffle(red_pool.begin(), red_pool.end(), rng);
  std::shuffle(black_pool.begin(), black_pool.end(), rng);

  for (size_t i = 0; i < 15; ++i) {
    const auto& rslot = kRedHiddenSlots[i];
    board_[Index(rslot.row, rslot.col)] = InternalPiece{
        next_id++, Side::kRed, red_pool[i], rslot.slot_type, true};

    const int brow = 9 - rslot.row;
    const int bcol = rslot.col;
    board_[Index(brow, bcol)] = InternalPiece{
        next_id++, Side::kBlack, black_pool[i], rslot.slot_type, true};
  }
}

void JieqiLogic::LoadCustomBoard(const std::vector<PieceSpec>& pieces,
                                 Side current_turn) {
  board_.fill(InternalPiece{});
  current_turn_ = current_turn;
  seq_version_ = 1;
  move_count_ = 0;
  game_over_ = false;
  winner_ = Side::kNone;
  red_captured_.clear();
  red_captured_hidden_.clear();
  black_captured_.clear();
  black_captured_hidden_.clear();
  history_.clear();

  int32_t auto_id = 1;
  for (const auto& spec : pieces) {
    if (!spec.pos.IsValidXiangqi() || spec.side == Side::kNone ||
        spec.real_type == PieceType::kNone ||
        spec.real_type == PieceType::kHidden) {
      continue;
    }
    const int32_t id = spec.piece_id > 0 ? spec.piece_id : auto_id++;
    if (id >= auto_id) {
      auto_id = id + 1;
    }
    const PieceType slot_type = spec.initial_slot_type == PieceType::kNone
                                    ? spec.real_type
                                    : spec.initial_slot_type;
    board_[Index(spec.pos.row, spec.pos.col)] =
        InternalPiece{id, spec.side, spec.real_type, slot_type, spec.is_hidden};
  }
}

bool JieqiLogic::IsInPalace(Side side, const Position& pos) {
  if (pos.col < 3 || pos.col > 5) return false;
  if (side == Side::kRed) {
    return pos.row >= 7 && pos.row <= 9;
  }
  if (side == Side::kBlack) {
    return pos.row >= 0 && pos.row <= 2;
  }
  return false;
}

bool JieqiLogic::HasCrossedRiver(Side side, int row) {
  if (side == Side::kRed) {
    return row <= 4;
  }
  if (side == Side::kBlack) {
    return row >= 5;
  }
  return false;
}

PieceType JieqiLogic::EffectiveType(const InternalPiece& piece) {
  return piece.is_hidden ? piece.initial_slot_type : piece.real_type;
}

int JieqiLogic::CountBetweenOrthogonal(const BoardArray& board,
                                       const Position& from,
                                       const Position& to) {
  int count = 0;
  if (from.row == to.row) {
    const int step = (to.col > from.col) ? 1 : -1;
    for (int c = from.col + step; c != to.col; c += step) {
      if (board[Index(from.row, c)].side != Side::kNone) {
        ++count;
      }
    }
  } else if (from.col == to.col) {
    const int step = (to.row > from.row) ? 1 : -1;
    for (int r = from.row + step; r != to.row; r += step) {
      if (board[Index(r, from.col)].side != Side::kNone) {
        ++count;
      }
    }
  }
  return count;
}

bool JieqiLogic::CanPieceMove(const BoardArray& board, const Position& from,
                              const Position& to, std::string* reason) {
  const auto& src = board[Index(from.row, from.col)];
  const auto& dst = board[Index(to.row, to.col)];
  const int dr = to.row - from.row;
  const int dc = to.col - from.col;
  const int adr = std::abs(dr);
  const int adc = std::abs(dc);
  const PieceType type = EffectiveType(src);

  switch (type) {
    case PieceType::kGeneral: {
      if (!IsInPalace(src.side, to)) {
        SetReason(reason, "general must stay inside palace");
        return false;
      }
      if (adr + adc != 1) {
        SetReason(reason, "general moves 1 step orthogonally");
        return false;
      }
      return true;
    }

    case PieceType::kAdvisor: {
      if (adr != 1 || adc != 1) {
        SetReason(reason, "advisor moves 1 step diagonally");
        return false;
      }
      // 揭棋规则：暗子按原位九宫斜走；翻明后允许出九宫与过河
      if (src.is_hidden && !IsInPalace(src.side, to)) {
        SetReason(reason, "hidden advisor must stay inside palace");
        return false;
      }
      return true;
    }

    case PieceType::kElephant: {
      if (adr != 2 || adc != 2) {
        SetReason(reason, "elephant moves 2 steps diagonally");
        return false;
      }
      // 揭棋规则：暗子按原位不过河；翻明后允许过河
      if (src.is_hidden && HasCrossedRiver(src.side, to.row)) {
        SetReason(reason, "hidden elephant cannot cross river");
        return false;
      }
      const int eye_row = from.row + dr / 2;
      const int eye_col = from.col + dc / 2;
      if (board[Index(eye_row, eye_col)].side != Side::kNone) {
        SetReason(reason, "elephant eye is blocked");
        return false;
      }
      return true;
    }

    case PieceType::kHorse: {
      if (!((adr == 2 && adc == 1) || (adr == 1 && adc == 2))) {
        SetReason(reason, "horse moves in L-shape");
        return false;
      }
      const int leg_row = (adr == 2) ? (from.row + dr / 2) : from.row;
      const int leg_col = (adc == 2) ? (from.col + dc / 2) : from.col;
      if (board[Index(leg_row, leg_col)].side != Side::kNone) {
        SetReason(reason, "horse leg is blocked");
        return false;
      }
      return true;
    }

    case PieceType::kChariot: {
      if (dr != 0 && dc != 0) {
        SetReason(reason, "chariot moves orthogonally");
        return false;
      }
      if (CountBetweenOrthogonal(board, from, to) != 0) {
        SetReason(reason, "chariot path is blocked");
        return false;
      }
      return true;
    }

    case PieceType::kCannon: {
      if (dr != 0 && dc != 0) {
        SetReason(reason, "cannon moves orthogonally");
        return false;
      }
      const int between = CountBetweenOrthogonal(board, from, to);
      if (dst.side == Side::kNone) {
        if (between != 0) {
          SetReason(reason, "cannon non-capture path must be clear");
          return false;
        }
      } else {
        if (between != 1) {
          SetReason(reason, "cannon capture requires exactly one screen piece");
          return false;
        }
      }
      return true;
    }

    case PieceType::kSoldier: {
      if (adr + adc != 1) {
        SetReason(reason, "soldier moves 1 step orthogonally");
        return false;
      }
      const int forward_dr = (src.side == Side::kRed) ? -1 : 1;
      if (dr == -forward_dr) {
        SetReason(reason, "soldier cannot move backward");
        return false;
      }
      if (!HasCrossedRiver(src.side, from.row) && dc != 0) {
        SetReason(reason, "soldier cannot move sideways before crossing river");
        return false;
      }
      return true;
    }

    case PieceType::kNone:
    case PieceType::kHidden:
      SetReason(reason, "invalid piece type");
      return false;
  }
  SetReason(reason, "unknown piece type");
  return false;
}

Position JieqiLogic::FindGeneral(const BoardArray& board, Side side) {
  for (int r = 0; r < kRows; ++r) {
    for (int c = 0; c < kCols; ++c) {
      const auto& p = board[Index(r, c)];
      if (p.side == side && !p.is_hidden &&
          p.real_type == PieceType::kGeneral) {
        return Position{r, c};
      }
    }
  }
  return Position{-1, -1};
}

bool JieqiLogic::AreGeneralsFacing(const BoardArray& board) {
  const Position red_gen = FindGeneral(board, Side::kRed);
  const Position black_gen = FindGeneral(board, Side::kBlack);
  if (!red_gen.IsValidXiangqi() || !black_gen.IsValidXiangqi()) {
    return false;
  }
  if (red_gen.col != black_gen.col) {
    return false;
  }
  return CountBetweenOrthogonal(board, red_gen, black_gen) == 0;
}

bool JieqiLogic::IsGeneralUnderAttack(const BoardArray& board, Side defender) {
  const Position gen_pos = FindGeneral(board, defender);
  if (!gen_pos.IsValidXiangqi()) {
    return false;
  }
  const Side attacker = OpponentOf(defender);
  for (int r = 0; r < kRows; ++r) {
    for (int c = 0; c < kCols; ++c) {
      const auto& p = board[Index(r, c)];
      if (p.side != attacker) continue;
      if (CanPieceMove(board, Position{r, c}, gen_pos, nullptr)) {
        return true;
      }
    }
  }
  return false;
}

bool JieqiLogic::IsSideInCheck(Side side) const {
  return IsGeneralUnderAttack(board_, side) || AreGeneralsFacing(board_);
}

bool JieqiLogic::ValidateMoveOnBoard(const BoardArray& board, Side actor,
                                     const Move& move,
                                     std::string* reason) const {
  if (!move.from.IsValidXiangqi() || !move.to.IsValidXiangqi() ||
      move.from == move.to) {
    SetReason(reason, "invalid coordinates");
    return false;
  }

  const auto& src = board[Index(move.from.row, move.from.col)];
  const auto& dst = board[Index(move.to.row, move.to.col)];
  if (src.side != actor) {
    SetReason(reason, "no own piece at source");
    return false;
  }
  if (dst.side == actor) {
    SetReason(reason, "cannot capture own piece");
    return false;
  }

  if (!CanPieceMove(board, move.from, move.to, reason)) {
    return false;
  }

  // 模拟落子：严禁送将（含将帅对面）
  BoardArray sim = board;
  auto& sim_src = sim[Index(move.from.row, move.from.col)];
  auto& sim_dst = sim[Index(move.to.row, move.to.col)];
  if (sim_src.is_hidden) {
    sim_src.is_hidden = false;
  }
  sim_dst = sim_src;
  sim_src = InternalPiece{};

  if (AreGeneralsFacing(sim)) {
    SetReason(reason, "generals cannot face each other");
    return false;
  }
  if (IsGeneralUnderAttack(sim, actor)) {
    SetReason(reason, "move leaves own general in check");
    return false;
  }
  return true;
}

bool JieqiLogic::ValidateMove(Side actor, const Move& move,
                              std::string* reason) const {
  if (game_over_) {
    SetReason(reason, "game already over");
    return false;
  }
  if (actor != current_turn_) {
    SetReason(reason, "not your turn");
    return false;
  }
  return ValidateMoveOnBoard(board_, actor, move, reason);
}

bool JieqiLogic::HasAnyLegalMove(Side side) const {
  auto try_move = [&](const Position& from, const Position& to) -> bool {
    if (!to.IsValidXiangqi() || from == to) return false;
    if (board_[Index(to.row, to.col)].side == side) return false;
    return ValidateMoveOnBoard(board_, side, Move{from, to}, nullptr);
  };

  for (int r = 0; r < kRows; ++r) {
    for (int c = 0; c < kCols; ++c) {
      const auto& p = board_[Index(r, c)];
      if (p.side != side) continue;
      const Position from{r, c};
      const PieceType type = EffectiveType(p);

      switch (type) {
        case PieceType::kGeneral:
        case PieceType::kSoldier: {
          static constexpr int kDirs[4][2] = {{-1, 0}, {1, 0}, {0, -1}, {0, 1}};
          for (const auto& d : kDirs) {
            if (try_move(from, Position{r + d[0], c + d[1]})) return true;
          }
          break;
        }
        case PieceType::kAdvisor: {
          static constexpr int kDirs[4][2] = {
              {-1, -1}, {-1, 1}, {1, -1}, {1, 1}};
          for (const auto& d : kDirs) {
            if (try_move(from, Position{r + d[0], c + d[1]})) return true;
          }
          break;
        }
        case PieceType::kElephant: {
          static constexpr int kDirs[4][2] = {
              {-2, -2}, {-2, 2}, {2, -2}, {2, 2}};
          for (const auto& d : kDirs) {
            if (try_move(from, Position{r + d[0], c + d[1]})) return true;
          }
          break;
        }
        case PieceType::kHorse: {
          static constexpr int kDirs[8][2] = {
              {-2, -1}, {-2, 1}, {2, -1}, {2, 1},
              {-1, -2}, {-1, 2}, {1, -2}, {1, 2},
          };
          for (const auto& d : kDirs) {
            if (try_move(from, Position{r + d[0], c + d[1]})) return true;
          }
          break;
        }
        case PieceType::kChariot:
        case PieceType::kCannon: {
          for (int nr = 0; nr < kRows; ++nr) {
            if (nr != r && try_move(from, Position{nr, c})) return true;
          }
          for (int nc = 0; nc < kCols; ++nc) {
            if (nc != c && try_move(from, Position{r, nc})) return true;
          }
          break;
        }
        case PieceType::kNone:
        case PieceType::kHidden:
          break;
      }
    }
  }
  return false;
}

MoveResult JieqiLogic::ApplyMove(Side actor, const Move& move) {
  MoveResult res{};
  std::string reason;
  if (!ValidateMove(actor, move, &reason)) {
    res.ok = false;
    res.error_message = std::move(reason);
    return res;
  }

  auto& src = board_[Index(move.from.row, move.from.col)];
  auto& dst = board_[Index(move.to.row, move.to.col)];

  const MoveHistoryEntry history_entry{
      .from = move.from,
      .to = move.to,
      .prev_src = src,
      .prev_dst = dst,
      .actor = actor,
      .captured = (dst.side != Side::kNone),
      .prev_turn = current_turn_,
      .prev_seq_version = seq_version_,
      .prev_move_count = move_count_,
      .prev_game_over = game_over_,
      .prev_winner = winner_,
  };

  if (dst.side != Side::kNone) {
    res.captured = true;
    // 按真实揭棋非对称规则：服务端记录真实子力与暗吃标志，由
    // BuildSnapshot(viewer) 按观看视角隔离脱敏（仅吃子方可见对方被吃暗子）。
    res.captured_piece = dst.real_type;
    res.captured_was_hidden = dst.is_hidden;
    if (actor == Side::kRed) {
      red_captured_.push_back(dst.real_type);
      red_captured_hidden_.push_back(dst.is_hidden);
    } else {
      black_captured_.push_back(dst.real_type);
      black_captured_hidden_.push_back(dst.is_hidden);
    }
    if (!dst.is_hidden && dst.real_type == PieceType::kGeneral) {
      game_over_ = true;
      winner_ = actor;
      res.game_over_reason = GameOverReason::kCheckmate;
    }
  }

  if (src.is_hidden) {
    src.is_hidden = false;
    res.revealed = true;
    res.revealed_piece = src.real_type;
  }

  dst = src;
  src = InternalPiece{};

  ++seq_version_;
  ++move_count_;
  current_turn_ = OpponentOf(current_turn_);

  if (!game_over_) {
    const Side opponent = current_turn_;
    res.is_check = IsGeneralUnderAttack(board_, opponent);
    if (!HasAnyLegalMove(opponent)) {
      game_over_ = true;
      winner_ = actor;
      res.game_over_reason = res.is_check ? GameOverReason::kCheckmate
                                          : GameOverReason::kStalemate;
    }
  }

  history_.push_back(history_entry);

  res.ok = true;
  res.game_over = game_over_;
  res.winner = winner_;
  return res;
}

bool JieqiLogic::UndoLastMove(std::string* reason) {
  if (history_.empty()) {
    SetReason(reason, "no moves to undo");
    return false;
  }

  const MoveHistoryEntry entry = history_.back();
  history_.pop_back();

  board_[Index(entry.from.row, entry.from.col)] = entry.prev_src;
  board_[Index(entry.to.row, entry.to.col)] = entry.prev_dst;
  if (entry.captured) {
    if (entry.actor == Side::kRed) {
      if (!red_captured_.empty()) red_captured_.pop_back();
      if (!red_captured_hidden_.empty()) red_captured_hidden_.pop_back();
    } else if (entry.actor == Side::kBlack) {
      if (!black_captured_.empty()) black_captured_.pop_back();
      if (!black_captured_hidden_.empty()) black_captured_hidden_.pop_back();
    }
  }

  seq_version_ = entry.prev_seq_version;
  move_count_ = entry.prev_move_count;
  current_turn_ = entry.prev_turn;
  game_over_ = entry.prev_game_over;
  winner_ = entry.prev_winner;
  return true;
}

bool JieqiLogic::IsGameOver(Side* winner) const {
  if (winner) *winner = winner_;
  return game_over_;
}

BoardSnapshot JieqiLogic::BuildSnapshot(Side viewer) const {
  BoardSnapshot snap{};
  snap.mode = GameMode::kJieqi;
  snap.seq_version = seq_version_;
  snap.current_turn = current_turn_;
  snap.move_count = move_count_;

  // 非对称揭棋防透视：
  // - red_captured（红方吃掉的黑子）仅红方视角可见真实暗子身份，
  //   黑方及观战者视角一律将暗吃条目脱敏为 PieceType::kHidden。
  // - black_captured（黑方吃掉的红子）仅黑方视角可见真实暗子身份，
  //   红方及观战者视角一律将暗吃条目脱敏为 PieceType::kHidden。
  snap.red_captured.reserve(red_captured_.size());
  for (size_t i = 0; i < red_captured_.size(); ++i) {
    const bool was_hidden =
        i < red_captured_hidden_.size() && red_captured_hidden_[i];
    if (was_hidden && viewer != Side::kRed) {
      snap.red_captured.push_back(PieceType::kHidden);
    } else {
      snap.red_captured.push_back(red_captured_[i]);
    }
  }
  snap.red_captured_hidden = red_captured_hidden_;

  snap.black_captured.reserve(black_captured_.size());
  for (size_t i = 0; i < black_captured_.size(); ++i) {
    const bool was_hidden =
        i < black_captured_hidden_.size() && black_captured_hidden_[i];
    if (was_hidden && viewer != Side::kBlack) {
      snap.black_captured.push_back(PieceType::kHidden);
    } else {
      snap.black_captured.push_back(black_captured_[i]);
    }
  }
  snap.black_captured_hidden = black_captured_hidden_;
  snap.pieces.reserve(32);

  for (int r = 0; r < kRows; ++r) {
    for (int c = 0; c < kCols; ++c) {
      const auto& p = board_[Index(r, c)];
      if (p.side == Side::kNone) continue;

      // 安全核心：所有未翻暗子一律脱敏为
      // PieceType::kHidden，防止客户端抓包/改内存透视
      snap.pieces.push_back(VisiblePiece{
          .piece_id = p.piece_id,
          .side = p.side,
          .visible_type = p.is_hidden ? PieceType::kHidden : p.real_type,
          .is_hidden = p.is_hidden,
          .pos = Position{r, c},
      });
    }
  }
  return snap;
}

}  // namespace xiangqi
