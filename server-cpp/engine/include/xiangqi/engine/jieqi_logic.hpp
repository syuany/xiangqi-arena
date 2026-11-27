#pragma once

#include <array>
#include <vector>

#include "xiangqi/engine/game_logic.hpp"

namespace xiangqi {

// 揭棋核心规则实现：
// - 开局除双帅(将)明置外，其余 30 枚棋子按红黑阵营各自暗置洗牌；
// - 暗子真实身份 `real_type` 仅存于服务端内存，BuildSnapshot() 一律脱敏为 PieceType::kHidden；
// - 暗子第一步按「初始所在格对应的象棋兵种 (initial_slot_type)」走子，走完即翻开显示 `real_type`；
// - 明子按 `real_type` 走子（揭棋中翻出的仕/相允许出九宫与过河）。
class JieqiLogic final : public IGameLogic {
 public:
  // 供确定性单元测试构造自定义局面使用
  struct PieceSpec {
    int32_t piece_id = 0; // 若为 0 则自动分配递增 ID
    Side side = Side::kNone;
    PieceType real_type = PieceType::kNone;
    PieceType initial_slot_type = PieceType::kNone; // 若为 kNone 则默认同 real_type
    bool is_hidden = false;
    Position pos;
  };

  JieqiLogic();

  GameMode Mode() const override { return GameMode::kJieqi; }
  void InitBoard() override;
  bool ValidateMove(Side actor, const Move& move, std::string* reason = nullptr) const override;
  MoveResult ApplyMove(Side actor, const Move& move) override;
  Side CurrentTurn() const override { return current_turn_; }
  bool IsGameOver(Side* winner = nullptr) const override;
  BoardSnapshot BuildSnapshot(Side viewer) const override;

  // 确定性自定义布子接口（用于单元测试覆盖边界场景，不向外部暴露服务端私有棋盘）
  void LoadCustomBoard(const std::vector<PieceSpec>& pieces,
                       Side current_turn = Side::kRed);

  // 查询指定方当前是否被将军（用于单测或扩展功能）
  bool IsSideInCheck(Side side) const;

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
  using BoardArray = std::array<InternalPiece, kRows * kCols>;

  static int Index(int row, int col) { return row * kCols + col; }
  static bool IsInPalace(Side side, const Position& pos);
  static bool HasCrossedRiver(Side side, int row);
  static PieceType EffectiveType(const InternalPiece& piece);
  static int CountBetweenOrthogonal(const BoardArray& board,
                                    const Position& from,
                                    const Position& to);
  static bool CanPieceMove(const BoardArray& board,
                           const Position& from,
                           const Position& to,
                           std::string* reason = nullptr);
  static Position FindGeneral(const BoardArray& board, Side side);
  static bool AreGeneralsFacing(const BoardArray& board);
  static bool IsGeneralUnderAttack(const BoardArray& board, Side defender);

  bool ValidateMoveOnBoard(const BoardArray& board,
                           Side actor,
                           const Move& move,
                           std::string* reason = nullptr) const;
  bool HasAnyLegalMove(Side side) const;

  // 服务端棋盘 90 格（空位 side == Side::kNone）
  BoardArray board_{};
  Side current_turn_ = Side::kRed;
  uint32_t seq_version_ = 0;
  int32_t move_count_ = 0;
  bool game_over_ = false;
  Side winner_ = Side::kNone;

  std::vector<PieceType> red_captured_;
  std::vector<PieceType> black_captured_;
};

} // namespace xiangqi
