#include "xiangqi/battle/battle_service.h"

#ifdef XIANGQI_HAS_GRPC

#include <cassert>
#include <chrono>

namespace xiangqi {

namespace {

constexpr size_t kMaxPendingEvents = 4096;

bool IsTimeoutGameOver(GameOverReason reason) {
  return reason == GameOverReason::kStepTimeout ||
         reason == GameOverReason::kTotalTimeout ||
         reason == GameOverReason::kDisconnectTimeout;
}

xiangqi::common::Side ToProtoSide(Side s) {
  switch (s) {
    case Side::kRed:
      return xiangqi::common::SIDE_RED;
    case Side::kBlack:
      return xiangqi::common::SIDE_BLACK;
    case Side::kNone:
    default:
      return xiangqi::common::SIDE_NONE;
  }
}

xiangqi::common::PieceType ToProtoPieceType(PieceType t) {
  return static_cast<xiangqi::common::PieceType>(static_cast<int>(t));
}

xiangqi::common::GameMode ToProtoMode(GameMode m) {
  return static_cast<xiangqi::common::GameMode>(static_cast<int>(m));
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

xiangqi::client::GameOverReason ToProtoGameOverReason(GameOverReason r) {
  return static_cast<xiangqi::client::GameOverReason>(static_cast<int>(r));
}

void FillClock(const RoomPlayer& p, xiangqi::client::PlayerClock* out) {
  out->set_total_left_ms(p.total_left_ms);
  out->set_step_left_ms(p.step_left_ms);
  out->set_online(p.online);
}

void FillSnapshot(const RoomSnapshotView& view,
                  xiangqi::client::RoomSnapshotNotify* out) {
  out->set_room_id(view.room_id);
  out->set_match_id(view.match_id);
  out->set_mode(ToProtoMode(view.board.mode));
  out->set_seq_version(view.board.seq_version);
  out->mutable_red_player()->set_uid(view.red_player.uid);
  out->mutable_red_player()->set_nickname(view.red_player.nickname);
  out->mutable_red_player()->set_is_bot(view.red_player.is_bot);
  out->mutable_black_player()->set_uid(view.black_player.uid);
  out->mutable_black_player()->set_nickname(view.black_player.nickname);
  out->mutable_black_player()->set_is_bot(view.black_player.is_bot);
  out->set_current_turn(ToProtoSide(view.board.current_turn));
  out->set_move_count(view.board.move_count);
  FillClock(view.red_player, out->mutable_red_clock());
  FillClock(view.black_player, out->mutable_black_clock());

  for (const auto& piece : view.board.pieces) {
    auto* dst = out->add_pieces();
    dst->set_piece_id(piece.piece_id);
    dst->set_side(ToProtoSide(piece.side));
    // 防透视二次兜底：未翻暗子一律下发 PIECE_HIDDEN
    dst->set_type(piece.is_hidden ? xiangqi::common::PIECE_HIDDEN
                                  : ToProtoPieceType(piece.visible_type));
    dst->set_is_hidden(piece.is_hidden);
    dst->mutable_pos()->set_row(piece.pos.row);
    dst->mutable_pos()->set_col(piece.pos.col);
  }
  for (auto t : view.board.red_captured) {
    out->add_red_captured(ToProtoPieceType(t));
  }
  for (bool hidden : view.board.red_captured_hidden) {
    out->add_red_captured_hidden(hidden);
  }
  for (auto t : view.board.black_captured) {
    out->add_black_captured(ToProtoPieceType(t));
  }
  for (bool hidden : view.board.black_captured_hidden) {
    out->add_black_captured_hidden(hidden);
  }
}

}  // namespace

BattleServiceImpl::BattleServiceImpl(RoomManager* room_manager)
    : room_manager_(room_manager) {
  assert(room_manager_ != nullptr);
}

void BattleServiceImpl::EnqueueRoomEvent(const RoomEvent& event) {
  if (event.type != RoomEvent::Type::kGameOver) return;
  if (!IsTimeoutGameOver(event.reason)) {
    return;
  }
  {
    std::lock_guard<std::mutex> lock(event_mu_);
    for (const auto& existing : pending_events_) {
      if (existing.room_id == event.room_id &&
          existing.match_id == event.match_id) {
        return;
      }
    }
    if (pending_events_.size() >= kMaxPendingEvents) {
      pending_events_.pop_front();
    }
    pending_events_.push_back(event);
  }
  event_cv_.notify_one();
}

grpc::Status BattleServiceImpl::CreateRoom(
    grpc::ServerContext* /*context*/,
    const xiangqi::internal::CreateRoomReq* request,
    xiangqi::internal::CreateRoomResp* response) {
  if (request->room_id().empty()) {
    response->set_code(xiangqi::common::ERR_INVALID_PARAM);
    response->set_message("room_id is required");
    return grpc::Status::OK;
  }

  RoomPlayer red{};
  red.uid = request->red_player().uid();
  red.nickname = request->red_player().nickname();
  red.is_bot = request->red_player().is_bot();
  red.side = Side::kRed;

  RoomPlayer black{};
  black.uid = request->black_player().uid();
  black.nickname = request->black_player().nickname();
  black.is_bot = request->black_player().is_bot();
  black.side = Side::kBlack;

  RoomConfig cfg{};
  if (request->unlimited_time()) {
    cfg.step_timeout_ms = 0;
    cfg.total_timeout_ms = 0;
  } else {
    if (request->step_timeout_sec() > 0) {
      cfg.step_timeout_ms =
          static_cast<uint64_t>(request->step_timeout_sec()) * 1000;
    }
    if (request->total_timeout_sec() > 0) {
      cfg.total_timeout_ms =
          static_cast<uint64_t>(request->total_timeout_sec()) * 1000;
    }
  }

  room_manager_->CreateRoom(request->room_id(), request->match_id(),
                            FromProtoMode(request->mode()), red, black, cfg);

  response->set_code(xiangqi::common::ERR_OK);
  response->set_message("ok");
  return grpc::Status::OK;
}

grpc::Status BattleServiceImpl::JoinRoom(
    grpc::ServerContext* /*context*/,
    const xiangqi::internal::JoinRoomReq* request,
    xiangqi::internal::JoinRoomResp* response) {
  auto room = room_manager_->FindRoom(request->room_id());
  if (!room) {
    response->set_code(xiangqi::common::ERR_ROOM_NOT_FOUND);
    response->set_message("room not found");
    return grpc::Status::OK;
  }

  RoomPlayer player{};
  player.uid = request->player().uid();
  player.nickname = request->player().nickname();
  player.is_bot = request->player().is_bot();

  std::string reason;
  if (!room->JoinPlayer(player, &reason)) {
    response->set_code(xiangqi::common::ERR_INVALID_PARAM);
    response->set_message(reason);
    return grpc::Status::OK;
  }
  response->set_code(xiangqi::common::ERR_OK);
  response->set_message("ok");
  return grpc::Status::OK;
}

grpc::Status BattleServiceImpl::GetSnapshot(
    grpc::ServerContext* /*context*/,
    const xiangqi::internal::GetSnapshotReq* request,
    xiangqi::internal::GetSnapshotResp* response) {
  auto room = room_manager_->FindRoom(request->room_id());
  if (!room) {
    response->set_code(xiangqi::common::ERR_ROOM_NOT_FOUND);
    return grpc::Status::OK;
  }

  const auto view = room->FullSnapshotFor(request->viewer_uid());
  if (view.state == RoomState::kFinished &&
      IsTimeoutGameOver(view.game_over_reason)) {
    EnqueueRoomEvent(RoomEvent{
        .type = RoomEvent::Type::kGameOver,
        .room_id = view.room_id,
        .match_id = view.match_id,
        .red_uid = view.red_player.uid,
        .black_uid = view.black_player.uid,
        .winner = view.winner,
        .reason = view.game_over_reason,
    });
  }
  response->set_code(xiangqi::common::ERR_OK);
  FillSnapshot(view, response->mutable_snapshot());
  return grpc::Status::OK;
}

grpc::Status BattleServiceImpl::SubmitMove(
    grpc::ServerContext* /*context*/,
    const xiangqi::internal::SubmitMoveReq* request,
    xiangqi::internal::SubmitMoveResp* response) {
  auto room = room_manager_->FindRoom(request->room_id());
  if (!room) {
    response->set_code(xiangqi::common::ERR_ROOM_NOT_FOUND);
    response->set_message("room not found");
    return grpc::Status::OK;
  }

  const Move move{
      .from =
          Position{request->move().from().row(), request->move().from().col()},
      .to = Position{request->move().to().row(), request->move().to().col()},
  };
  const MoveResult res = room->SubmitMove(request->uid(), move);
  if (!res.ok) {
    if (room->State() == RoomState::kFinished) {
      const GameOverInfo info = room->GetGameOverInfo();
      response->set_code(xiangqi::common::ERR_GAME_ALREADY_OVER);
      response->set_message(res.error_message);
      auto* go = response->mutable_game_over();
      go->set_room_id(info.room_id);
      go->set_match_id(info.match_id);
      go->set_winner(ToProtoSide(info.winner));
      go->set_reason(ToProtoGameOverReason(info.reason));
      return grpc::Status::OK;
    }
    response->set_code(xiangqi::common::ERR_ILLEGAL_MOVE);
    response->set_message(res.error_message);
    return grpc::Status::OK;
  }

  const auto view = room->FullSnapshotFor(request->uid());
  response->set_code(xiangqi::common::ERR_OK);
  response->set_message("ok");

  auto* bc = response->mutable_broadcast();
  bc->set_room_id(view.room_id);
  bc->set_seq_version(view.board.seq_version);
  bc->set_actor_side(ToProtoSide(OpponentOf(view.board.current_turn)));
  bc->mutable_move()->mutable_from()->set_row(move.from.row);
  bc->mutable_move()->mutable_from()->set_col(move.from.col);
  bc->mutable_move()->mutable_to()->set_row(move.to.row);
  bc->mutable_move()->mutable_to()->set_col(move.to.col);
  bc->set_revealed(res.revealed);
  bc->set_revealed_piece(ToProtoPieceType(res.revealed_piece));
  bc->set_captured(res.captured);
  bc->set_captured_piece(ToProtoPieceType(res.captured_piece));
  bc->set_captured_was_hidden(res.captured_was_hidden);
  bc->set_is_check(res.is_check);
  bc->set_next_turn(ToProtoSide(view.board.current_turn));
  FillClock(view.red_player, bc->mutable_red_clock());
  FillClock(view.black_player, bc->mutable_black_clock());

  if (res.game_over) {
    auto* go = response->mutable_game_over();
    go->set_room_id(view.room_id);
    go->set_match_id(view.match_id);
    go->set_winner(ToProtoSide(res.winner));
    go->set_reason(ToProtoGameOverReason(res.game_over_reason));
  }
  return grpc::Status::OK;
}

grpc::Status BattleServiceImpl::UndoMove(
    grpc::ServerContext* /*context*/,
    const xiangqi::internal::UndoMoveReq* request,
    xiangqi::internal::UndoMoveResp* response) {
  auto room = room_manager_->FindRoom(request->room_id());
  if (!room) {
    response->set_code(xiangqi::common::ERR_ROOM_NOT_FOUND);
    response->set_message("room not found");
    return grpc::Status::OK;
  }

  if (request->uid() != 0) {
    const auto pre = room->FullSnapshotFor(request->uid());
    if (request->uid() != pre.red_player.uid &&
        request->uid() != pre.black_player.uid) {
      response->set_code(xiangqi::common::ERR_UNAUTHORIZED);
      response->set_message("player not in room");
      return grpc::Status::OK;
    }
  }

  const int steps = request->steps() > 0 ? request->steps() : 1;
  std::string reason;
  if (!room->UndoMoves(steps, &reason)) {
    response->set_code(xiangqi::common::ERR_INVALID_PARAM);
    response->set_message(reason);
    return grpc::Status::OK;
  }

  const auto view = room->FullSnapshotFor(request->uid());
  response->set_code(xiangqi::common::ERR_OK);
  response->set_message("ok");
  FillSnapshot(view, response->mutable_snapshot());
  return grpc::Status::OK;
}

grpc::Status BattleServiceImpl::Resign(
    grpc::ServerContext* /*context*/,
    const xiangqi::internal::InternalResignReq* request,
    xiangqi::internal::InternalResignResp* response) {
  auto room = room_manager_->FindRoom(request->room_id());
  if (!room) {
    response->set_code(xiangqi::common::ERR_ROOM_NOT_FOUND);
    return grpc::Status::OK;
  }

  GameOverInfo info{};
  std::string reason;
  if (!room->Resign(request->uid(), &info, &reason)) {
    if (room->State() == RoomState::kFinished) {
      const GameOverInfo over = room->GetGameOverInfo();
      response->set_code(xiangqi::common::ERR_GAME_ALREADY_OVER);
      auto* go = response->mutable_game_over();
      go->set_room_id(over.room_id);
      go->set_match_id(over.match_id);
      go->set_winner(ToProtoSide(over.winner));
      go->set_reason(ToProtoGameOverReason(over.reason));
      return grpc::Status::OK;
    }
    response->set_code(xiangqi::common::ERR_INVALID_PARAM);
    return grpc::Status::OK;
  }

  response->set_code(xiangqi::common::ERR_OK);
  auto* go = response->mutable_game_over();
  go->set_room_id(info.room_id);
  go->set_match_id(info.match_id);
  go->set_winner(ToProtoSide(info.winner));
  go->set_reason(ToProtoGameOverReason(info.reason));
  return grpc::Status::OK;
}

grpc::Status BattleServiceImpl::UpdatePresence(
    grpc::ServerContext* /*context*/,
    const xiangqi::internal::UpdatePresenceReq* request,
    xiangqi::internal::UpdatePresenceResp* response) {
  auto room = room_manager_->FindRoom(request->room_id());
  if (!room) {
    response->set_code(xiangqi::common::ERR_ROOM_NOT_FOUND);
    return grpc::Status::OK;
  }
  if (!room->UpdatePresence(request->uid(), request->online())) {
    response->set_code(xiangqi::common::ERR_INVALID_PARAM);
    return grpc::Status::OK;
  }
  response->set_code(xiangqi::common::ERR_OK);
  return grpc::Status::OK;
}

grpc::Status BattleServiceImpl::StreamRoomEvents(
    grpc::ServerContext* context,
    const xiangqi::internal::StreamRoomEventsReq* /*request*/,
    grpc::ServerWriter<xiangqi::internal::RoomEvent>* writer) {
  while (!context->IsCancelled()) {
    RoomEvent ev{};
    {
      std::unique_lock<std::mutex> lock(event_mu_);
      event_cv_.wait_for(lock, std::chrono::milliseconds(200),
                         [this]() { return !pending_events_.empty(); });
      if (pending_events_.empty()) continue;
      ev = pending_events_.front();
      pending_events_.pop_front();
    }

    xiangqi::internal::RoomEvent proto_ev;
    proto_ev.set_room_id(ev.room_id);
    if (ev.red_uid != 0) proto_ev.add_target_uids(ev.red_uid);
    if (ev.black_uid != 0) proto_ev.add_target_uids(ev.black_uid);
    auto* go = proto_ev.mutable_game_over();
    go->set_room_id(ev.room_id);
    go->set_match_id(ev.match_id);
    go->set_winner(ToProtoSide(ev.winner));
    go->set_reason(ToProtoGameOverReason(ev.reason));

    if (!writer->Write(proto_ev)) {
      std::lock_guard<std::mutex> lock(event_mu_);
      if (pending_events_.size() < kMaxPendingEvents) {
        pending_events_.push_front(ev);
      }
      break;
    }
  }
  return grpc::Status::OK;
}

}  // namespace xiangqi

#endif  // XIANGQI_HAS_GRPC
