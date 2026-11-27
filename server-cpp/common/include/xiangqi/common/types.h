#ifndef XIANGQI_COMMON_TYPES_H_
#define XIANGQI_COMMON_TYPES_H_

#include <cstdint>
#include <string>
#include <vector>

namespace xiangqi {

enum class GameMode : uint8_t {
  kJieqi = 1,
  kXiangqi = 2,
  kBanqi = 3,
};

enum class Side : uint8_t {
  kNone = 0,
  kRed = 1,
  kBlack = 2,
};

inline Side OpponentOf(Side side) {
  if (side == Side::kRed) return Side::kBlack;
  if (side == Side::kBlack) return Side::kRed;
  return Side::kNone;
}

enum class PieceType : uint8_t {
  kNone = 0,
  // Only used in sanitized client snapshots; server memory never stores this.
  kHidden = 1,
  kGeneral = 2,   // General (帅 / 将)
  kAdvisor = 3,   // Advisor (仕 / 士)
  kElephant = 4,  // Elephant (相 / 象)
  kHorse = 5,     // Horse (马)
  kChariot = 6,   // Chariot (车)
  kCannon = 7,    // Cannon (炮)
  kSoldier = 8,   // Soldier (兵 / 卒)
};

struct Position {
  int row = -1;  // 0..9
  int col = -1;  // 0..8

  bool IsValidXiangqi() const {
    return row >= 0 && row < 10 && col >= 0 && col < 9;
  }

  bool operator==(const Position& other) const = default;
};

struct Move {
  Position from;
  Position to;
};

// Sanitized piece view sent to clients; never leaks hidden piece identity.
struct VisiblePiece {
  int32_t piece_id = 0;
  Side side = Side::kNone;
  // Must be PieceType::kHidden whenever is_hidden is true.
  PieceType visible_type = PieceType::kNone;
  bool is_hidden = false;
  Position pos;
};

struct BoardSnapshot {
  GameMode mode = GameMode::kJieqi;
  uint32_t seq_version = 0;
  Side current_turn = Side::kRed;
  int32_t move_count = 0;
  std::vector<VisiblePiece> pieces;
  std::vector<PieceType> red_captured;
  std::vector<bool> red_captured_hidden;
  std::vector<PieceType> black_captured;
  std::vector<bool> black_captured_hidden;
};

enum class GameOverReason : uint8_t {
  kNone = 0,
  kCheckmate = 1,
  kResign = 2,
  kStepTimeout = 3,
  kTotalTimeout = 4,
  kDisconnectTimeout = 5,
  kDrawAgreed = 6,
  kStalemate = 7,
};

struct MoveResult {
  bool ok = false;
  std::string error_message;
  bool revealed = false;
  PieceType revealed_piece = PieceType::kNone;
  bool captured = false;
  PieceType captured_piece = PieceType::kNone;
  bool captured_was_hidden = false;
  bool is_check = false;
  bool game_over = false;
  Side winner = Side::kNone;
  GameOverReason game_over_reason = GameOverReason::kNone;
};

}  // namespace xiangqi

#endif  // XIANGQI_COMMON_TYPES_H_
