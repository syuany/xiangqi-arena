#ifndef XIANGQI_ENGINE_JIEQI_LOGIC_H_
#define XIANGQI_ENGINE_JIEQI_LOGIC_H_

#include <array>
#include <cstdint>
#include <string>
#include <vector>

#include "xiangqi/common/types.h"
#include "xiangqi/engine/game_logic.h"

namespace xiangqi {

// Authoritative Jieqi (揭棋) game rules:
//   - Both Generals start face-up; the other 30 pieces are shuffled face-down
//     per side in server memory using CSPRNG.
//   - Hidden piece real identities stay strictly server-side; BuildSnapshot()
//     always projects hidden pieces as PieceType::kHidden.
//   - A hidden piece's first move is validated by its initial_slot_type and
//     flips it face-up; subsequent moves follow real_type (revealed Advisors
//     and Elephants may leave the palace / cross the river).
class JieqiLogic final : public GameLogic {
 public:
  // Deterministic board placement entry for unit tests.
  struct PieceSpec {
    int32_t piece_id = 0;  // Auto-assigned if 0.
    Side side = Side::kNone;
    PieceType real_type = PieceType::kNone;
    // Defaults to real_type when set to PieceType::kNone.
    PieceType initial_slot_type = PieceType::kNone;
    bool is_hidden = false;
    Position pos;
  };

  JieqiLogic();

  using GameLogic::IsGameOver;
  using GameLogic::UndoLastMove;
  using GameLogic::ValidateMove;

  GameMode Mode() const override { return GameMode::kJieqi; }
  void InitBoard() override;
  bool ValidateMove(Side actor, const Move& move,
                    std::string* reason) const override;
  MoveResult ApplyMove(Side actor, const Move& move) override;
  bool UndoLastMove(std::string* reason) override;
  Side CurrentTurn() const override { return current_turn_; }
  bool IsGameOver(Side* winner) const override;
  BoardSnapshot BuildSnapshot(Side viewer) const override;

  // Loads a deterministic custom board for unit tests.
  void LoadCustomBoard(const std::vector<PieceSpec>& pieces,
                       Side current_turn = Side::kRed);

  // Reports whether `side` is currently in check (or generals face each other).
  bool IsSideInCheck(Side side) const;

 private:
  struct InternalPiece {
    int32_t piece_id = 0;
    Side side = Side::kNone;
    // Server-authoritative real piece type; never leaked before reveal.
    PieceType real_type = PieceType::kNone;
    // Movement rule applied while is_hidden is true.
    PieceType initial_slot_type = PieceType::kNone;
    bool is_hidden = false;
  };

  struct MoveHistoryEntry {
    Position from;
    Position to;
    InternalPiece prev_src{};
    InternalPiece prev_dst{};
    Side actor = Side::kNone;
    bool captured = false;
    Side prev_turn = Side::kRed;
    uint32_t prev_seq_version = 0;
    int32_t prev_move_count = 0;
    bool prev_game_over = false;
    Side prev_winner = Side::kNone;
  };

  static constexpr int kRows = 10;
  static constexpr int kCols = 9;
  using BoardArray = std::array<InternalPiece, kRows * kCols>;

  static int Index(int row, int col) { return row * kCols + col; }
  static bool IsInPalace(Side side, const Position& pos);
  static bool HasCrossedRiver(Side side, int row);
  static PieceType EffectiveType(const InternalPiece& piece);
  static int CountBetweenOrthogonal(const BoardArray& board,
                                    const Position& from, const Position& to);
  static bool CanPieceMove(const BoardArray& board, const Position& from,
                           const Position& to, std::string* reason);
  static Position FindGeneral(const BoardArray& board, Side side);
  static bool AreGeneralsFacing(const BoardArray& board);
  static bool IsGeneralUnderAttack(const BoardArray& board, Side defender);

  bool ValidateMoveOnBoard(const BoardArray& board, Side actor,
                           const Move& move, std::string* reason) const;
  bool HasAnyLegalMove(Side side) const;

  BoardArray board_{};
  Side current_turn_ = Side::kRed;
  uint32_t seq_version_ = 0;
  int32_t move_count_ = 0;
  bool game_over_ = false;
  Side winner_ = Side::kNone;

  std::vector<PieceType> red_captured_;
  std::vector<bool> red_captured_hidden_;
  std::vector<PieceType> black_captured_;
  std::vector<bool> black_captured_hidden_;
  std::vector<MoveHistoryEntry> history_;
};

}  // namespace xiangqi

#endif  // XIANGQI_ENGINE_JIEQI_LOGIC_H_
