#pragma once

#include "xiangqi/engine/game_logic.hpp"

namespace xiangqi {

// 标准象棋规则占位子类（第 5 周实现，可直接复用 JieqiLogic 80% 的明子走法校验逻辑）。
class XiangqiLogic final : public IGameLogic {
 public:
  GameMode Mode() const override { return GameMode::kXiangqi; }
  void InitBoard() override { /* TODO: 标准象棋 32 明子初始化 */ }
  bool ValidateMove(Side, const Move&, std::string* reason = nullptr) const override {
    if (reason) *reason = "XiangqiLogic not implemented yet";
    return false;
  }
  MoveResult ApplyMove(Side, const Move&) override { return MoveResult{.ok = false, .error_message = "not implemented"}; }
  Side CurrentTurn() const override { return Side::kRed; }
  bool IsGameOver(Side*) const override { return false; }
  BoardSnapshot BuildSnapshot(Side) const override {
    BoardSnapshot snap{};
    snap.mode = GameMode::kXiangqi;
    return snap;
  }
};

} // namespace xiangqi
