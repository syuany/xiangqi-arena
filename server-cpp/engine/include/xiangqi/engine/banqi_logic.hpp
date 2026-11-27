#pragma once

#include "xiangqi/engine/game_logic.hpp"

namespace xiangqi {

// 翻翻棋（4x8 暗棋）规则占位子类，预留多棋类扩展位。
class BanqiLogic final : public IGameLogic {
 public:
  GameMode Mode() const override { return GameMode::kBanqi; }
  void InitBoard() override { /* TODO: 4x8 全部暗子密码学洗牌 */ }
  bool ValidateMove(Side, const Move&, std::string* reason = nullptr) const override {
    if (reason) *reason = "BanqiLogic not implemented yet";
    return false;
  }
  MoveResult ApplyMove(Side, const Move&) override { return MoveResult{.ok = false, .error_message = "not implemented"}; }
  Side CurrentTurn() const override { return Side::kRed; }
  bool IsGameOver(Side*) const override { return false; }
  BoardSnapshot BuildSnapshot(Side) const override {
    BoardSnapshot snap{};
    snap.mode = GameMode::kBanqi;
    return snap;
  }
};

} // namespace xiangqi
