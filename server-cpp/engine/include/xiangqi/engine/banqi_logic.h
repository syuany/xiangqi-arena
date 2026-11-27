#ifndef XIANGQI_ENGINE_BANQI_LOGIC_H_
#define XIANGQI_ENGINE_BANQI_LOGIC_H_

#include <string>

#include "xiangqi/common/types.h"
#include "xiangqi/engine/game_logic.h"

namespace xiangqi {

// Banqi (4x8 hidden chess) placeholder implementation for multi-game support.
class BanqiLogic final : public GameLogic {
 public:
  using GameLogic::IsGameOver;
  using GameLogic::UndoLastMove;
  using GameLogic::ValidateMove;

  GameMode Mode() const override { return GameMode::kBanqi; }
  void InitBoard() override {
    // TODO: CSPRNG shuffle all 32 pieces on the 4x8 board.
  }
  bool ValidateMove(Side /*actor*/, const Move& /*move*/,
                    std::string* reason) const override {
    if (reason != nullptr) *reason = "BanqiLogic not implemented yet";
    return false;
  }
  MoveResult ApplyMove(Side /*actor*/, const Move& /*move*/) override {
    MoveResult result{};
    result.ok = false;
    result.error_message = "not implemented";
    return result;
  }
  bool UndoLastMove(std::string* reason) override {
    if (reason != nullptr) *reason = "BanqiLogic undo not supported";
    return false;
  }
  Side CurrentTurn() const override { return Side::kRed; }
  bool IsGameOver(Side* /*winner*/) const override { return false; }
  BoardSnapshot BuildSnapshot(Side /*viewer*/) const override {
    BoardSnapshot snap{};
    snap.mode = GameMode::kBanqi;
    return snap;
  }
};

}  // namespace xiangqi

#endif  // XIANGQI_ENGINE_BANQI_LOGIC_H_
