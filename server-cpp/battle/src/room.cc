#include "xiangqi/battle/room.h"

#include <algorithm>
#include <cassert>
#include <utility>

namespace xiangqi {

Room::Room(std::string room_id, std::string match_id,
           std::unique_ptr<GameLogic> logic, TimerScheduler* scheduler,
           RoomPlayer red, RoomPlayer black, RoomConfig config,
           RoomEventCallback event_cb)
    : room_id_(std::move(room_id)),
      match_id_(std::move(match_id)),
      logic_(std::move(logic)),
      scheduler_(scheduler),
      config_(config),
      event_cb_(std::move(event_cb)),
      red_(std::move(red)),
      black_(std::move(black)),
      state_(RoomState::kWaiting) {
  assert(scheduler_ != nullptr);
  red_.side = Side::kRed;
  black_.side = Side::kBlack;
  red_.total_left_ms = static_cast<int64_t>(config_.total_timeout_ms);
  red_.step_left_ms = static_cast<int64_t>(config_.step_timeout_ms);
  black_.total_left_ms = static_cast<int64_t>(config_.total_timeout_ms);
  black_.step_left_ms = static_cast<int64_t>(config_.step_timeout_ms);
  red_.disconnect_timer_id = 0;
  red_.disconnect_timer_gen = 0;
  black_.disconnect_timer_id = 0;
  black_.disconnect_timer_gen = 0;
}

Room::~Room() { CancelAllTimers(); }

void Room::StartIfReady() {
  RoomEvent started_event{};
  bool emit = false;
  RoomEventCallback cb_copy;

  {
    std::lock_guard<std::mutex> lock(mu_);
    if (state_ != RoomState::kWaiting) return;
    if (red_.uid == 0 || black_.uid == 0) return;

    state_ = RoomState::kPlaying;
    turn_started_at_ = Clock::now();
    ArmStepTimerLocked();
    if (!red_.online) ArmDisconnectTimerLocked(&red_);
    if (!black_.online) ArmDisconnectTimerLocked(&black_);

    if (event_cb_) {
      cb_copy = event_cb_;
      started_event = RoomEvent{
          .type = RoomEvent::Type::kGameStarted,
          .room_id = room_id_,
          .match_id = match_id_,
          .red_uid = red_.uid,
          .black_uid = black_.uid,
          .winner = Side::kNone,
          .reason = GameOverReason::kNone,
      };
      emit = true;
    }
  }

  if (emit && cb_copy) {
    cb_copy(started_event);
  }
}

bool Room::JoinPlayer(const RoomPlayer& player, std::string* reason) {
  RoomEvent started_event{};
  bool emit = false;
  RoomEventCallback cb_copy;

  {
    std::lock_guard<std::mutex> lock(mu_);
    if (state_ != RoomState::kWaiting) {
      if (reason) *reason = "room is not waiting for players";
      return false;
    }
    if (player.uid == 0) {
      if (reason) *reason = "invalid player uid";
      return false;
    }
    if (player.uid == red_.uid || player.uid == black_.uid) {
      if (reason) *reason = "player already in room";
      return false;
    }

    if (red_.uid == 0) {
      red_ = player;
      red_.side = Side::kRed;
      red_.online = true;
      red_.total_left_ms = static_cast<int64_t>(config_.total_timeout_ms);
      red_.step_left_ms = static_cast<int64_t>(config_.step_timeout_ms);
      red_.disconnect_timer_id = 0;
      red_.disconnect_timer_gen = 0;
    } else if (black_.uid == 0) {
      black_ = player;
      black_.side = Side::kBlack;
      black_.online = true;
      black_.total_left_ms = static_cast<int64_t>(config_.total_timeout_ms);
      black_.step_left_ms = static_cast<int64_t>(config_.step_timeout_ms);
      black_.disconnect_timer_id = 0;
      black_.disconnect_timer_gen = 0;
    } else {
      if (reason) *reason = "room is already full";
      return false;
    }

    if (red_.uid != 0 && black_.uid != 0) {
      state_ = RoomState::kPlaying;
      turn_started_at_ = Clock::now();
      ArmStepTimerLocked();
      if (!red_.online) ArmDisconnectTimerLocked(&red_);
      if (!black_.online) ArmDisconnectTimerLocked(&black_);

      if (event_cb_) {
        cb_copy = event_cb_;
        started_event = RoomEvent{
            .type = RoomEvent::Type::kGameStarted,
            .room_id = room_id_,
            .match_id = match_id_,
            .red_uid = red_.uid,
            .black_uid = black_.uid,
            .winner = Side::kNone,
            .reason = GameOverReason::kNone,
        };
        emit = true;
      }
    }
  }

  if (emit && cb_copy) {
    cb_copy(started_event);
  }
  return true;
}

RoomState Room::State() const {
  std::lock_guard<std::mutex> lock(mu_);
  return state_;
}

bool Room::IsFinishedOlderThan(std::chrono::milliseconds max_age) const {
  std::lock_guard<std::mutex> lock(mu_);
  if (state_ != RoomState::kFinished || finished_at_ == Clock::time_point{}) {
    return false;
  }
  return (Clock::now() - finished_at_) >= max_age;
}

GameOverInfo Room::GetGameOverInfo() const {
  std::lock_guard<std::mutex> lock(mu_);
  return GameOverInfo{
      .room_id = room_id_,
      .match_id = match_id_,
      .winner = winner_,
      .reason = game_over_reason_,
      .red_uid = red_.uid,
      .black_uid = black_.uid,
  };
}

MoveResult Room::SubmitMove(int64_t uid, const Move& move) {
  MoveResult res{};
  RoomEvent over_event{};
  bool emit_over = false;
  RoomEventCallback cb_copy;

  {
    std::lock_guard<std::mutex> lock(mu_);
    if (state_ == RoomState::kWaiting) {
      res.ok = false;
      res.error_message = "room waiting for opponent";
      return res;
    }
    if (state_ == RoomState::kFinished) {
      res.ok = false;
      res.error_message = "game already over";
      return res;
    }

    const Side side = SideOfLocked(uid);
    if (side == Side::kNone) {
      res.ok = false;
      res.error_message = "player not in room";
      return res;
    }

    res = logic_->ApplyMove(side, move);
    if (!res.ok) {
      return res;
    }

    // 扣除本方本步消耗的总局时并重置步时（无限时模式保持 0 不扣减）
    if (!IsUnlimitedTime()) {
      const int64_t elapsed = ElapsedTurnMsLocked();
      RoomPlayer& actor = PlayerBySideLocked(side);
      actor.total_left_ms = std::max<int64_t>(0, actor.total_left_ms - elapsed);
      actor.step_left_ms = static_cast<int64_t>(config_.step_timeout_ms);
    }

    CancelStepTimerLocked();

    if (res.game_over) {
      state_ = RoomState::kFinished;
      finished_at_ = Clock::now();
      winner_ = res.winner;
      game_over_reason_ = res.game_over_reason;
      CancelAllTimersLocked();

      if (event_cb_) {
        cb_copy = event_cb_;
        over_event = RoomEvent{
            .type = RoomEvent::Type::kGameOver,
            .room_id = room_id_,
            .match_id = match_id_,
            .red_uid = red_.uid,
            .black_uid = black_.uid,
            .winner = winner_,
            .reason = game_over_reason_,
        };
        emit_over = true;
      }
    } else {
      turn_started_at_ = Clock::now();
      if (!IsUnlimitedTime()) {
        RoomPlayer& next_player = PlayerBySideLocked(logic_->CurrentTurn());
        next_player.step_left_ms =
            static_cast<int64_t>(config_.step_timeout_ms);
      }
      ArmStepTimerLocked();
    }
  }

  if (emit_over && cb_copy) {
    cb_copy(over_event);
  }
  return res;
}

bool Room::UndoMoves(int steps, std::string* reason) {
  std::lock_guard<std::mutex> lock(mu_);
  if (state_ != RoomState::kPlaying) {
    if (reason) *reason = "game is not in playing state";
    return false;
  }
  if (steps < 1) {
    if (reason) *reason = "steps must be >= 1";
    return false;
  }

  int undone = 0;
  std::string logic_reason;
  for (int i = 0; i < steps; ++i) {
    if (!logic_->UndoLastMove(&logic_reason)) {
      break;
    }
    ++undone;
  }
  if (undone == 0) {
    if (reason) {
      *reason = logic_reason.empty() ? "no moves to undo" : logic_reason;
    }
    return false;
  }

  CancelStepTimerLocked();
  turn_started_at_ = Clock::now();
  if (!IsUnlimitedTime()) {
    RoomPlayer& active = PlayerBySideLocked(logic_->CurrentTurn());
    active.step_left_ms = static_cast<int64_t>(config_.step_timeout_ms);
  }
  ArmStepTimerLocked();
  return true;
}

bool Room::Resign(int64_t uid, GameOverInfo* out, std::string* reason) {
  RoomEvent over_event{};
  bool emit_over = false;
  RoomEventCallback cb_copy;

  {
    std::lock_guard<std::mutex> lock(mu_);
    if (state_ != RoomState::kPlaying) {
      if (reason) *reason = "game is not in playing state";
      return false;
    }
    const Side side = SideOfLocked(uid);
    if (side == Side::kNone) {
      if (reason) *reason = "player not in room";
      return false;
    }

    state_ = RoomState::kFinished;
    finished_at_ = Clock::now();
    winner_ = OpponentOf(side);
    game_over_reason_ = GameOverReason::kResign;
    CancelAllTimersLocked();

    if (out) {
      *out = GameOverInfo{
          .room_id = room_id_,
          .match_id = match_id_,
          .winner = winner_,
          .reason = game_over_reason_,
          .red_uid = red_.uid,
          .black_uid = black_.uid,
      };
    }

    if (event_cb_) {
      cb_copy = event_cb_;
      over_event = RoomEvent{
          .type = RoomEvent::Type::kGameOver,
          .room_id = room_id_,
          .match_id = match_id_,
          .red_uid = red_.uid,
          .black_uid = black_.uid,
          .winner = winner_,
          .reason = game_over_reason_,
      };
      emit_over = true;
    }
  }

  if (emit_over && cb_copy) {
    cb_copy(over_event);
  }
  return true;
}

bool Room::UpdatePresence(int64_t uid, bool online) {
  std::lock_guard<std::mutex> lock(mu_);
  RoomPlayer* player = PlayerByUidLocked(uid);
  if (!player) return false;

  player->online = online;
  if (state_ != RoomState::kPlaying) {
    return true;
  }

  if (!online) {
    ArmDisconnectTimerLocked(player);
  } else {
    CancelDisconnectTimerLocked(player);
  }
  return true;
}

BoardSnapshot Room::SnapshotFor(int64_t viewer_uid) const {
  std::lock_guard<std::mutex> lock(mu_);
  return logic_->BuildSnapshot(SideOfLocked(viewer_uid));
}

RoomSnapshotView Room::FullSnapshotFor(int64_t viewer_uid) const {
  std::lock_guard<std::mutex> lock(mu_);
  RoomSnapshotView view{};
  view.room_id = room_id_;
  view.match_id = match_id_;
  view.state = state_;
  view.red_player = red_;
  view.black_player = black_;
  view.winner = winner_;
  view.game_over_reason = game_over_reason_;
  view.board = logic_->BuildSnapshot(SideOfLocked(viewer_uid));

  if (state_ == RoomState::kPlaying && !IsUnlimitedTime()) {
    const int64_t elapsed = ElapsedTurnMsLocked();
    RoomPlayer& active = (view.board.current_turn == Side::kRed)
                             ? view.red_player
                             : view.black_player;
    active.total_left_ms = std::max<int64_t>(0, active.total_left_ms - elapsed);
    active.step_left_ms = std::max<int64_t>(0, active.step_left_ms - elapsed);
  }
  return view;
}

void Room::CancelAllTimers() {
  std::lock_guard<std::mutex> lock(mu_);
  CancelAllTimersLocked();
}

Side Room::SideOfLocked(int64_t uid) const {
  if (uid != 0 && uid == red_.uid) return Side::kRed;
  if (uid != 0 && uid == black_.uid) return Side::kBlack;
  return Side::kNone;
}

RoomPlayer* Room::PlayerByUidLocked(int64_t uid) {
  if (uid != 0 && uid == red_.uid) return &red_;
  if (uid != 0 && uid == black_.uid) return &black_;
  return nullptr;
}

RoomPlayer& Room::PlayerBySideLocked(Side side) {
  return (side == Side::kRed) ? red_ : black_;
}

const RoomPlayer& Room::PlayerBySideLocked(Side side) const {
  return (side == Side::kRed) ? red_ : black_;
}

int64_t Room::ElapsedTurnMsLocked() const {
  if (turn_started_at_ == Clock::time_point{}) return 0;
  const auto diff = std::chrono::duration_cast<std::chrono::milliseconds>(
      Clock::now() - turn_started_at_);
  return std::max<int64_t>(0, diff.count());
}

void Room::ArmStepTimerLocked() {
  if (IsUnlimitedTime()) {
    return;
  }
  const RoomPlayer& active = PlayerBySideLocked(logic_->CurrentTurn());
  const uint64_t total_ms = active.total_left_ms > 0
                                ? static_cast<uint64_t>(active.total_left_ms)
                                : 1;
  const bool is_total = total_ms < config_.step_timeout_ms;
  const uint64_t delay_ms = is_total ? total_ms : config_.step_timeout_ms;

  const uint64_t gen = ++step_timer_gen_;
  std::weak_ptr<Room> weak_self = weak_from_this();
  step_timer_id_ =
      scheduler_->ScheduleAfterMs(delay_ms, [weak_self, gen, is_total]() {
        if (auto self = weak_self.lock()) {
          self->OnStepTimeout(gen, is_total);
        }
      });
}

void Room::CancelStepTimerLocked() {
  if (step_timer_id_ != 0) {
    scheduler_->Cancel(step_timer_id_);
    step_timer_id_ = 0;
  }
  ++step_timer_gen_;
}

void Room::ArmDisconnectTimerLocked(RoomPlayer* player) {
  if (config_.disconnect_timeout_ms == 0 || player == nullptr ||
      player->uid == 0 || player->disconnect_timer_id != 0) {
    return;
  }
  const int64_t uid = player->uid;
  const uint64_t gen = ++player->disconnect_timer_gen;
  std::weak_ptr<Room> weak_self = weak_from_this();
  player->disconnect_timer_id = scheduler_->ScheduleAfterMs(
      config_.disconnect_timeout_ms, [weak_self, uid, gen]() {
        if (auto self = weak_self.lock()) {
          self->OnDisconnectTimeout(uid, gen);
        }
      });
}

void Room::CancelDisconnectTimerLocked(RoomPlayer* player) {
  if (player == nullptr) return;
  if (player->disconnect_timer_id != 0) {
    scheduler_->Cancel(player->disconnect_timer_id);
    player->disconnect_timer_id = 0;
  }
  ++player->disconnect_timer_gen;
}

void Room::CancelAllTimersLocked() {
  CancelStepTimerLocked();
  CancelDisconnectTimerLocked(&red_);
  CancelDisconnectTimerLocked(&black_);
}

void Room::OnStepTimeout(uint64_t expected_gen, bool is_total_timeout) {
  RoomEvent over_event{};
  bool emit = false;
  RoomEventCallback cb_copy;

  {
    std::lock_guard<std::mutex> lock(mu_);
    if (state_ != RoomState::kPlaying || expected_gen != step_timer_gen_) {
      return;
    }

    const Side loser = logic_->CurrentTurn();
    RoomPlayer& active = PlayerBySideLocked(loser);
    active.step_left_ms = 0;
    if (is_total_timeout) {
      active.total_left_ms = 0;
    }

    state_ = RoomState::kFinished;
    finished_at_ = Clock::now();
    winner_ = OpponentOf(loser);
    game_over_reason_ = is_total_timeout ? GameOverReason::kTotalTimeout
                                         : GameOverReason::kStepTimeout;
    step_timer_id_ = 0;
    CancelAllTimersLocked();

    if (event_cb_) {
      cb_copy = event_cb_;
      over_event = RoomEvent{
          .type = RoomEvent::Type::kGameOver,
          .room_id = room_id_,
          .match_id = match_id_,
          .red_uid = red_.uid,
          .black_uid = black_.uid,
          .winner = winner_,
          .reason = game_over_reason_,
      };
      emit = true;
    }
  }

  if (emit && cb_copy) {
    cb_copy(over_event);
  }
}

void Room::OnDisconnectTimeout(int64_t uid, uint64_t expected_gen) {
  RoomEvent over_event{};
  bool emit = false;
  RoomEventCallback cb_copy;

  {
    std::lock_guard<std::mutex> lock(mu_);
    if (state_ != RoomState::kPlaying) {
      return;
    }

    RoomPlayer* player = PlayerByUidLocked(uid);
    if (!player || player->online ||
        player->disconnect_timer_gen != expected_gen) {
      return;
    }

    if (!IsUnlimitedTime()) {
      const int64_t elapsed = ElapsedTurnMsLocked();
      RoomPlayer& active = PlayerBySideLocked(logic_->CurrentTurn());
      active.total_left_ms =
          std::max<int64_t>(0, active.total_left_ms - elapsed);
      active.step_left_ms = std::max<int64_t>(0, active.step_left_ms - elapsed);
    }

    state_ = RoomState::kFinished;
    finished_at_ = Clock::now();
    winner_ = OpponentOf(player->side);
    game_over_reason_ = GameOverReason::kDisconnectTimeout;
    player->disconnect_timer_id = 0;
    CancelAllTimersLocked();

    if (event_cb_) {
      cb_copy = event_cb_;
      over_event = RoomEvent{
          .type = RoomEvent::Type::kGameOver,
          .room_id = room_id_,
          .match_id = match_id_,
          .red_uid = red_.uid,
          .black_uid = black_.uid,
          .winner = winner_,
          .reason = game_over_reason_,
      };
      emit = true;
    }
  }

  if (emit && cb_copy) {
    cb_copy(over_event);
  }
}

}  // namespace xiangqi
