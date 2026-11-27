#pragma once

#include <array>
#include <vector>

#include "xiangqi/engine/game_logic.hpp"

namespace xiangqi {

// 揭棋核心规则实现：
// - 开局除双帅(将)明置外，其余 30 枚棋子按红黑阵营各自暗置洗牌；
// - 暗子真实身份 `real_type` 仅存于服务端内存，BuildSnapshot() 一律脱敏为 PieceType::kHidden；
// - 暗子第一步按「初始所在格对应的象棋兵种 (initial_slot_type)」走子，走完即翻开显示 `real_type`；
// - 明子按 `real_type` 走子（注：揭棋中翻出的仕/相通常允许过河，可按商业规则配置）。
class JieqiLogic final : public IGameLogic {
 public:
  JieqiLogic();

  GameMode Mode() const override { return GameMode::kJieqi; }
  void InitBoard() override;
  bool ValidateMove(Side actor, const Move& move, std::string* reason = nullptr) const override;
  MoveResult ApplyMove(Side actor, const Move& move) override;
  Side CurrentTurn() const override { return current_turn_; }
  bool IsGameOver(Side* winner = nullptr) const override;
  BoardSnapshot BuildSnapshot(Side viewer) const override;

 private:
  struct InternalPiece {
    int32_t piece_id = 0;
    Side side = Side::kNone;
    PieceType real_type = PieceType::kNone;         // 服务端权威真实身份，绝不提前下发
    PieceType initial_slot_type = PieceType::kNone; // 暗子未翻开时按此兵种走法校验
    bool is_hidden = false;
  };

  static constexpr int kRows = 10;
  static constexpr int kCols = 9;
  static int Index(int row, int col) { return row * kCols + col; }

  // 服务端棋盘 90 格（空位 side == Side::kNone）
  std::array<InternalPiece, kRows * kCols> board_{};
  Side current_turn_ = Side::kRed;
  uint32_t seq_version_ = 0;
  int32_t move_count_ = 0;
  bool game_over_ = false;
  Side winner_ = Side::kNone;

  std::vector<PieceType> red_captured_;
  std::vector<PieceType> black_captured_;
};

} // namespace xiangqi
