#ifndef XIANGQI_ENGINE_GAME_LOGIC_H_
#define XIANGQI_ENGINE_GAME_LOGIC_H_

#include <string>

#include "xiangqi/common/types.h"

namespace xiangqi {

// Abstract multi-game rule interface decoupling room lifecycle from specific
// board rules (Jieqi, standard Xiangqi, Banqi).
class GameLogic {
 public:
  virtual ~GameLogic() = default;

  virtual GameMode Mode() const = 0;

  // Initializes the board (CSPRNG shuffle for hidden-information games).
  virtual void InitBoard() = 0;

  // Validates whether a move is legal without mutating board state.
  // Per Google C++ Style, virtual methods avoid default arguments; non-virtual
  // overloads below provide convenience defaults.
  virtual bool ValidateMove(Side actor, const Move& move,
                            std::string* reason) const = 0;
  bool ValidateMove(Side actor, const Move& move) const {
    return ValidateMove(actor, move, nullptr);
  }

  // Authoritatively applies a move (reveal, capture, check/checkmate).
  virtual MoveResult ApplyMove(Side actor, const Move& move) = 0;

  // Reverts the most recently applied move, restoring board, hidden state,
  // captured trays, turn, and game-over state.
  virtual bool UndoLastMove(std::string* reason) = 0;
  bool UndoLastMove() { return UndoLastMove(nullptr); }

  // Returns the side whose turn it is to move.
  virtual Side CurrentTurn() const = 0;

  // Reports whether the match is finished and optionally writes the winner.
  virtual bool IsGameOver(Side* winner) const = 0;
  bool IsGameOver() const { return IsGameOver(nullptr); }

  // Builds a sanitized full snapshot for the given viewer (never leaks hidden
  // server-side state).
  virtual BoardSnapshot BuildSnapshot(Side viewer) const = 0;
};

}  // namespace xiangqi

#endif  // XIANGQI_ENGINE_GAME_LOGIC_H_
