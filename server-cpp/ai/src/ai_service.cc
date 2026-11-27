#include "xiangqi/ai/ai_service.h"

#ifdef XIANGQI_HAS_GRPC

#include <algorithm>
#include <cassert>
#include <cstdint>
#include <vector>

namespace xiangqi::ai {

namespace {

Side FromProtoSide(xiangqi::common::Side s) {
  switch (s) {
    case xiangqi::common::SIDE_RED:
      return Side::kRed;
    case xiangqi::common::SIDE_BLACK:
      return Side::kBlack;
    case xiangqi::common::SIDE_NONE:
    default:
      return Side::kNone;
  }
}

GameMode FromProtoMode(xiangqi::common::GameMode m) {
  switch (m) {
    case xiangqi::common::GAME_MODE_XIANGQI:
      return GameMode::kXiangqi;
    case xiangqi::common::GAME_MODE_BANQI:
      return GameMode::kBanqi;
    case xiangqi::common::GAME_MODE_JIEQI:
    default:
      return GameMode::kJieqi;
  }
}

PieceType FromProtoPieceType(xiangqi::common::PieceType t) {
  switch (t) {
    case xiangqi::common::PIECE_HIDDEN:
      return PieceType::kHidden;
    case xiangqi::common::PIECE_GENERAL:
      return PieceType::kGeneral;
    case xiangqi::common::PIECE_ADVISOR:
      return PieceType::kAdvisor;
    case xiangqi::common::PIECE_ELEPHANT:
      return PieceType::kElephant;
    case xiangqi::common::PIECE_HORSE:
      return PieceType::kHorse;
    case xiangqi::common::PIECE_CHARIOT:
      return PieceType::kChariot;
    case xiangqi::common::PIECE_CANNON:
      return PieceType::kCannon;
    case xiangqi::common::PIECE_SOLDIER:
      return PieceType::kSoldier;
    case xiangqi::common::PIECE_NONE:
    default:
      return PieceType::kNone;
  }
}

Difficulty ParseDifficulty(int32_t raw) {
  if (raw <= 1) return Difficulty::kEasy;
  if (raw >= 3) return Difficulty::kMaster;
  return Difficulty::kMedium;
}

BoardSnapshot BuildInitialReplaySnapshot(GameMode mode) {
  BoardSnapshot snap{};
  snap.mode = mode;
  snap.current_turn = Side::kRed;
  snap.seq_version = 1;
  snap.move_count = 0;

  struct InitialSlot {
    int row;
    int col;
    PieceType type;
  };
  static constexpr InitialSlot kRedSlots[15] = {
      {9, 0, PieceType::kChariot},  {9, 1, PieceType::kHorse},
      {9, 2, PieceType::kElephant}, {9, 3, PieceType::kAdvisor},
      {9, 5, PieceType::kAdvisor},  {9, 6, PieceType::kElephant},
      {9, 7, PieceType::kHorse},    {9, 8, PieceType::kChariot},
      {7, 1, PieceType::kCannon},   {7, 7, PieceType::kCannon},
      {6, 0, PieceType::kSoldier},  {6, 2, PieceType::kSoldier},
      {6, 4, PieceType::kSoldier},  {6, 6, PieceType::kSoldier},
      {6, 8, PieceType::kSoldier},
  };

  const bool hidden_start = (mode == GameMode::kJieqi);
  int32_t next_id = 1;

  snap.pieces.push_back(VisiblePiece{
      .piece_id = next_id++,
      .side = Side::kRed,
      .visible_type = PieceType::kGeneral,
      .is_hidden = false,
      .pos = Position{9, 4},
  });
  snap.pieces.push_back(VisiblePiece{
      .piece_id = next_id++,
      .side = Side::kBlack,
      .visible_type = PieceType::kGeneral,
      .is_hidden = false,
      .pos = Position{0, 4},
  });

  for (const auto& s : kRedSlots) {
    snap.pieces.push_back(VisiblePiece{
        .piece_id = next_id++,
        .side = Side::kRed,
        .visible_type = hidden_start ? PieceType::kHidden : s.type,
        .is_hidden = hidden_start,
        .pos = Position{s.row, s.col},
    });
    snap.pieces.push_back(VisiblePiece{
        .piece_id = next_id++,
        .side = Side::kBlack,
        .visible_type = hidden_start ? PieceType::kHidden : s.type,
        .is_hidden = hidden_start,
        .pos = Position{9 - s.row, s.col},
    });
  }
  return snap;
}

}  // namespace

ChessAIServiceImpl::ChessAIServiceImpl(SearchEngine* engine) : engine_(engine) {
  assert(engine_ != nullptr);
}

grpc::Status ChessAIServiceImpl::ComputeBestMove(
    grpc::ServerContext* /*context*/,
    const xiangqi::internal::ComputeBestMoveReq* request,
    xiangqi::internal::ComputeBestMoveResp* response) {
  const Side ai_side = FromProtoSide(request->ai_side());
  if (ai_side == Side::kNone) {
    return grpc::Status(grpc::StatusCode::INVALID_ARGUMENT,
                        "ai_side must be SIDE_RED or SIDE_BLACK");
  }

  BoardSnapshot snap{};
  snap.mode = FromProtoMode(request->mode());
  snap.current_turn = ai_side;
  snap.pieces.reserve(static_cast<size_t>(request->visible_pieces_size()));
  for (const auto& p : request->visible_pieces()) {
    const bool hidden = p.is_hidden();
    snap.pieces.push_back(VisiblePiece{
        .piece_id = p.piece_id(),
        .side = FromProtoSide(p.side()),
        // Strict Fog-of-War sanitization even on the AI service boundary.
        .visible_type =
            hidden ? PieceType::kHidden : FromProtoPieceType(p.type()),
        .is_hidden = hidden,
        .pos = Position{p.pos().row(), p.pos().col()},
    });
  }
  for (int i = 0; i < request->red_captured_size(); ++i) {
    snap.red_captured.push_back(FromProtoPieceType(request->red_captured(i)));
  }
  for (int i = 0; i < request->black_captured_size(); ++i) {
    snap.black_captured.push_back(
        FromProtoPieceType(request->black_captured(i)));
  }

  SearchConfig cfg{};
  cfg.difficulty = ParseDifficulty(request->difficulty());
  if (request->time_budget_ms() > 0) {
    cfg.time_budget_ms = request->time_budget_ms();
  }
  cfg.worker_threads = (cfg.difficulty == Difficulty::kMaster) ? 4 : 1;

  const SearchOutput out = engine_->ComputeBestMove(snap, ai_side, cfg);
  if (!out.best_move.from.IsValidXiangqi() ||
      !out.best_move.to.IsValidXiangqi()) {
    return grpc::Status(grpc::StatusCode::FAILED_PRECONDITION,
                        "no legal move available");
  }

  auto* mv = response->mutable_best_move();
  mv->mutable_from()->set_row(out.best_move.from.row);
  mv->mutable_from()->set_col(out.best_move.from.col);
  mv->mutable_to()->set_row(out.best_move.to.row);
  mv->mutable_to()->set_col(out.best_move.to.col);
  response->set_winrate_estimate(out.winrate_estimate);
  response->set_search_depth(out.search_depth);
  response->set_nodes_searched(out.nodes_searched);
  response->set_elapsed_ms(out.elapsed_ms);
  return grpc::Status::OK;
}

grpc::Status ChessAIServiceImpl::EvaluateReplay(
    grpc::ServerContext* /*context*/,
    const xiangqi::internal::EvaluateReplayReq* request,
    xiangqi::internal::EvaluateReplayResp* response) {
  BoardSnapshot snap =
      BuildInitialReplaySnapshot(FromProtoMode(request->mode()));
  response->add_red_winrate_per_ply(engine_->EvaluateWinrate(snap));

  for (int i = 0; i < request->moves_size(); ++i) {
    const auto& proto_mv = request->moves(i);
    const Position from{proto_mv.from().row(), proto_mv.from().col()};
    const Position to{proto_mv.to().row(), proto_mv.to().col()};

    // Remove captured piece at destination if present.
    auto dst_it =
        std::find_if(snap.pieces.begin(), snap.pieces.end(),
                     [&to](const VisiblePiece& p) { return p.pos == to; });
    if (dst_it != snap.pieces.end()) {
      const PieceType cap_type =
          dst_it->is_hidden ? PieceType::kHidden : dst_it->visible_type;
      if (snap.current_turn == Side::kRed) {
        snap.red_captured.push_back(cap_type);
      } else {
        snap.black_captured.push_back(cap_type);
      }
      snap.pieces.erase(dst_it);
    }

    auto src_it =
        std::find_if(snap.pieces.begin(), snap.pieces.end(),
                     [&from](const VisiblePiece& p) { return p.pos == from; });
    if (src_it != snap.pieces.end()) {
      src_it->pos = to;
      if (src_it->is_hidden) {
        const PieceType revealed =
            (i < request->revealed_pieces_size())
                ? FromProtoPieceType(request->revealed_pieces(i))
                : PieceType::kNone;
        if (revealed != PieceType::kNone && revealed != PieceType::kHidden) {
          src_it->is_hidden = false;
          src_it->visible_type = revealed;
        }
      }
    }

    snap.current_turn = OpponentOf(snap.current_turn);
    ++snap.move_count;
    response->add_red_winrate_per_ply(engine_->EvaluateWinrate(snap));
  }

  return grpc::Status::OK;
}

}  // namespace xiangqi::ai

#endif  // XIANGQI_HAS_GRPC
