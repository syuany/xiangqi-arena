#pragma once

#include <cstdint>
#include <memory>
#include <mutex>
#include <string>

#include "xiangqi/common/timing_wheel.hpp"
#include "xiangqi/common/types.hpp"
#include "xiangqi/engine/game_logic.hpp"

namespace xiangqi {

enum class RoomState : uint8_t {
  kWaiting = 0,
  kPlaying = 1,
  kFinished = 2,
};

struct RoomPlayer {
  int64_t uid = 0;
  Side side = Side::kNone;
  bool is_bot = false;
  bool online = true;
  int64_t total_left_ms = 600'000;
  int64_t step_left_ms = 30'000;
  TimingWheel::TimerId disconnect_timer_id = 0;
};

// 单个对局房间状态机：持有 IGameLogic 实例、双方时钟与时间轮 TimerId。
class Room {
 public:
  Room(std::string room_id,
       std::string match_id,
       std::unique_ptr<IGameLogic> logic,
       RoomPlayer red,
       RoomPlayer black)
      : room_id_(std::move(room_id)),
        match_id_(std::move(match_id)),
        logic_(std::move(logic)),
        red_(red),
        black_(black),
        state_(RoomState::kPlaying) {}

  const std::string& RoomId() const { return room_id_; }
  const std::string& MatchId() const { return match_id_; }
  RoomState State() const { return state_; }

  MoveResult SubmitMove(int64_t uid, const Move& move) {
    std::lock_guard<std::mutex> lock(mu_);
    Side side = SideOf(uid);
    if (side == Side::kNone) {
      return MoveResult{.ok = false, .error_message = "player not in room"};
    }
    auto res = logic_->ApplyMove(side, move);
    if (res.ok && res.game_over) {
      state_ = RoomState::kFinished;
    }
    return res;
  }

  BoardSnapshot SnapshotFor(int64_t viewer_uid) const {
    std::lock_guard<std::mutex> lock(mu_);
    return logic_->BuildSnapshot(SideOf(viewer_uid));
  }

 private:
  Side SideOf(int64_t uid) const {
    if (uid == red_.uid) return Side::kRed;
    if (uid == black_.uid) return Side::kBlack;
    return Side::kNone;
  }

  mutable std::mutex mu_;
  std::string room_id_;
  std::string match_id_;
  std::unique_ptr<IGameLogic> logic_;
  RoomPlayer red_;
  RoomPlayer black_;
  RoomState state_;
  TimingWheel::TimerId step_timer_id_ = 0;
};

} // namespace xiangqi
