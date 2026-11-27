#ifndef XIANGQI_ENGINE_XIANGQI_LOGIC_H_
#define XIANGQI_ENGINE_XIANGQI_LOGIC_H_

#include <string>

#include "xiangqi/common/types.h"
#include "xiangqi/engine/game_logic.h"

namespace xiangqi {

// Standard Xiangqi placeholder implementation (planned for Week 5; reuses
// revealed piece movement rules from JieqiLogic).
class XiangqiLogic final : public GameLogic {
 public:
  using GameLogic::IsGameOver;
  using GameLogic::UndoLastMove;
  using GameLogic::ValidateMove;

  GameMode Mode() const override { return GameMode::kXiangqi; }
  void InitBoard() override {
    // TODO: Initialize standard 32 face-up Xiangqi pieces.
  }
  bool ValidateMove(Side /*actor*/, const Move& /*move*/,
                    std::string* reason) const override {
    if (reason != nullptr) *reason = "XiangqiLogic not implemented yet";
    return false;
  }
  MoveResult ApplyMove(Side /*actor*/, const Move& /*move*/) override {
    MoveResult result{};
    result.ok = false;
    result.error_message = "not implemented";
    return result;
  }
  bool UndoLastMove(std::string* reason) override {
    if (reason != nullptr) *reason = "XiangqiLogic undo not supported";
    return false;
  }
  Side CurrentTurn() const override { return Side::kRed; }
  bool IsGameOver(Side* /*winner*/) const override { return false; }
  BoardSnapshot BuildSnapshot(Side /*viewer*/) const override {
    BoardSnapshot snap{};
    snap.mode = GameMode::kXiangqi;
    return snap;
  }
};

}  // namespace xiangqi

#endif  // XIANGQI_ENGINE_XIANGQI_LOGIC_H_
