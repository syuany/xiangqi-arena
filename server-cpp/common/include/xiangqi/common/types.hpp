#pragma once

#include <cstdint>
#include <optional>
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
  kHidden = 1,   // 仅用于发往客户端的脱敏快照（服务端内存内部不存 kHidden）
  kGeneral = 2,  // 帅 / 将
  kAdvisor = 3,  // 仕 / 士
  kElephant = 4, // 相 / 象
  kHorse = 5,    // 马
  kChariot = 6,  // 车
  kCannon = 7,   // 炮
  kSoldier = 8,  // 兵 / 卒
};

struct Position {
  int row = -1; // 0..9
  int col = -1; // 0..8

  bool IsValidXiangqi() const {
    return row >= 0 && row < 10 && col >= 0 && col < 9;
  }

  bool operator==(const Position& other) const = default;
};

struct Move {
  Position from;
  Position to;
};

// 对外脱敏后的棋子视图（绝不泄露未翻暗子身份）
struct VisiblePiece {
  int32_t piece_id = 0;
  Side side = Side::kNone;
  PieceType visible_type = PieceType::kNone; // 若 is_hidden==true，必须为 PieceType::kHidden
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
  std::vector<PieceType> black_captured;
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
  bool is_check = false;
  bool game_over = false;
  Side winner = Side::kNone;
  GameOverReason game_over_reason = GameOverReason::kNone;
};

} // namespace xiangqi
