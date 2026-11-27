#include "xiangqi/engine/jieqi_logic.hpp"

#include <algorithm>
#include <random>

namespace xiangqi {

namespace {

struct SlotSpec {
  int row;
  int col;
  PieceType slot_type;
};

// 标准象棋红方 15 枚非帅棋子初始站位（黑方镜像对称）
constexpr SlotSpec kRedHiddenSlots[15] = {
    {9, 0, PieceType::kChariot}, {9, 1, PieceType::kHorse},
    {9, 2, PieceType::kElephant}, {9, 3, PieceType::kAdvisor},
    {9, 5, PieceType::kAdvisor}, {9, 6, PieceType::kElephant},
    {9, 7, PieceType::kHorse}, {9, 8, PieceType::kChariot},
    {7, 1, PieceType::kCannon}, {7, 7, PieceType::kCannon},
    {6, 0, PieceType::kSoldier}, {6, 2, PieceType::kSoldier},
    {6, 4, PieceType::kSoldier}, {6, 6, PieceType::kSoldier},
    {6, 8, PieceType::kSoldier},
};

} // namespace

JieqiLogic::JieqiLogic() {
  InitBoard();
}

void JieqiLogic::InitBoard() {
  board_.fill(InternalPiece{});
  current_turn_ = Side::kRed;
  seq_version_ = 1;
  move_count_ = 0;
  game_over_ = false;
  winner_ = Side::kNone;
  red_captured_.clear();
  black_captured_.clear();

  // TODO(security): 在 Linux 生产环境替换为 getrandom(2) / /dev/urandom 驱动的 CSPRNG
  std::random_device rd;
  std::mt19937_64 rng(rd());

  auto make_pool = []() {
    return std::vector<PieceType>{
        PieceType::kChariot, PieceType::kChariot,
        PieceType::kHorse, PieceType::kHorse,
        PieceType::kElephant, PieceType::kElephant,
        PieceType::kAdvisor, PieceType::kAdvisor,
        PieceType::kCannon, PieceType::kCannon,
        PieceType::kSoldier, PieceType::kSoldier, PieceType::kSoldier,
        PieceType::kSoldier, PieceType::kSoldier,
    };
  };

  int32_t next_id = 1;

  // 1. 放置双方明帅 / 明将
  board_[Index(9, 4)] = InternalPiece{next_id++, Side::kRed, PieceType::kGeneral, PieceType::kGeneral, false};
  board_[Index(0, 4)] = InternalPiece{next_id++, Side::kBlack, PieceType::kGeneral, PieceType::kGeneral, false};

  // 2. 分别打乱红方与黑方的 15 枚暗子（真实身份只存于服务端内存）
  auto red_pool = make_pool();
  auto black_pool = make_pool();
  std::shuffle(red_pool.begin(), red_pool.end(), rng);
  std::shuffle(black_pool.begin(), black_pool.end(), rng);

  for (size_t i = 0; i < 15; ++i) {
    const auto& rslot = kRedHiddenSlots[i];
    board_[Index(rslot.row, rslot.col)] =
        InternalPiece{next_id++, Side::kRed, red_pool[i], rslot.slot_type, true};

    const int brow = 9 - rslot.row;
    const int bcol = rslot.col;
    board_[Index(brow, bcol)] =
        InternalPiece{next_id++, Side::kBlack, black_pool[i], rslot.slot_type, true};
  }
}

bool JieqiLogic::ValidateMove(Side actor, const Move& move, std::string* reason) const {
  if (game_over_) {
    if (reason) *reason = "game already over";
    return false;
  }
  if (actor != current_turn_) {
    if (reason) *reason = "not your turn";
    return false;
  }
  if (!move.from.IsValidXiangqi() || !move.to.IsValidXiangqi() || move.from == move.to) {
    if (reason) *reason = "invalid coordinates";
    return false;
  }

  const auto& src = board_[Index(move.from.row, move.from.col)];
  const auto& dst = board_[Index(move.to.row, move.to.col)];
  if (src.side != actor) {
    if (reason) *reason = "no own piece at source";
    return false;
  }
  if (dst.side == actor) {
    if (reason) *reason = "cannot capture own piece";
    return false;
  }

  // TODO(week1):
  // 1. 若 src.is_hidden == true，按 src.initial_slot_type 校验走法；否则按 src.real_type 校验；
  // 2. 实现车/马(撇马腿)/炮(隔山打牛)/相(塞象眼)/仕/帅(将帅不见面)/兵走法校验；
  // 3. 校验走完后本方帅(将)不被将军（送将非法）。
  return true;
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

  if (dst.side != Side::kNone) {
    res.captured = true;
    res.captured_piece = dst.is_hidden ? PieceType::kHidden : dst.real_type;
    if (actor == Side::kRed) {
      red_captured_.push_back(res.captured_piece);
    } else {
      black_captured_.push_back(res.captured_piece);
    }
    if (dst.real_type == PieceType::kGeneral) {
      game_over_ = true;
      winner_ = actor;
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

  res.ok = true;
  res.game_over = game_over_;
  res.winner = winner_;
  // TODO(week1): 补充将军 (res.is_check) 与无合法着法困毙/将死判定
  return res;
}

bool JieqiLogic::IsGameOver(Side* winner) const {
  if (winner) *winner = winner_;
  return game_over_;
}

BoardSnapshot JieqiLogic::BuildSnapshot(Side /*viewer*/) const {
  BoardSnapshot snap{};
  snap.mode = GameMode::kJieqi;
  snap.seq_version = seq_version_;
  snap.current_turn = current_turn_;
  snap.move_count = move_count_;
  snap.red_captured = red_captured_;
  snap.black_captured = black_captured_;
  snap.pieces.reserve(32);

  for (int r = 0; r < kRows; ++r) {
    for (int c = 0; c < kCols; ++c) {
      const auto& p = board_[Index(r, c)];
      if (p.side == Side::kNone) continue;

      // 安全核心：所有未翻暗子一律脱敏为 PieceType::kHidden，防止客户端抓包/改内存透视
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

} // namespace xiangqi
