#pragma once

#include <chrono>
#include <cstdint>
#include <functional>
#include <memory>
#include <mutex>
#include <string>

#include "xiangqi/common/timer_scheduler.hpp"
#include "xiangqi/common/types.hpp"
#include "xiangqi/engine/game_logic.hpp"

namespace xiangqi {

enum class RoomState : uint8_t {
  kWaiting = 0,
  kPlaying = 1,
  kFinished = 2,
};

struct RoomConfig {
  uint64_t step_timeout_ms = 30'000;
  uint64_t total_timeout_ms = 600'000;
  uint64_t disconnect_timeout_ms = 60'000;
};

struct RoomPlayer {
  int64_t uid = 0;
  std::string nickname;
  Side side = Side::kNone;
  bool is_bot = false;
  bool online = true;
  int64_t total_left_ms = 600'000;
  int64_t step_left_ms = 30'000;
  ITimerScheduler::TimerId disconnect_timer_id = 0;
  uint64_t disconnect_timer_gen = 0;
};

struct GameOverInfo {
  std::string room_id;
  std::string match_id;
  Side winner = Side::kNone;
  GameOverReason reason = GameOverReason::kNone;
  int64_t red_uid = 0;
  int64_t black_uid = 0;
};

struct RoomEvent {
  enum class Type : uint8_t {
    kGameStarted = 1,
    kGameOver = 2,
  };

  Type type = Type::kGameOver;
  std::string room_id;
  std::string match_id;
  int64_t red_uid = 0;
  int64_t black_uid = 0;
  Side winner = Side::kNone;
  GameOverReason reason = GameOverReason::kNone;
};

using RoomEventCallback = std::function<void(const RoomEvent&)>;

struct RoomSnapshotView {
  std::string room_id;
  std::string match_id;
  RoomState state = RoomState::kWaiting;
  RoomPlayer red_player;
  RoomPlayer black_player;
  Side winner = Side::kNone;
  GameOverReason game_over_reason = GameOverReason::kNone;
  BoardSnapshot board;
};

// 单个对局房间状态机：持有 IGameLogic 实例、双方时钟与定时器句柄。
// 继承 enable_shared_from_this，所有定时器回调均捕获 weak_ptr 防止房间销毁后 UAF。
class Room : public std::enable_shared_from_this<Room> {
 public:
  Room(std::string room_id,
       std::string match_id,
       std::unique_ptr<IGameLogic> logic,
       ITimerScheduler& scheduler,
       RoomPlayer red,
       RoomPlayer black,
       RoomConfig config = RoomConfig{},
       RoomEventCallback event_cb = nullptr);
  ~Room();

  Room(const Room&) = delete;
  Room& operator=(const Room&) = delete;

  // 若双方均已就位则启动对局并挂接首步读秒定时器（必须在 make_shared 完成后调用）
  void StartIfReady();

  // 等待中房间加入对手，就位后切入 PLAYING 并启动步时定时器
  bool JoinPlayer(const RoomPlayer& player, std::string* reason = nullptr);

  const std::string& RoomId() const { return room_id_; }
  const std::string& MatchId() const { return match_id_; }
  RoomState State() const;
  GameOverInfo GetGameOverInfo() const;

  MoveResult SubmitMove(int64_t uid, const Move& move);
  bool Resign(int64_t uid, GameOverInfo* out = nullptr, std::string* reason = nullptr);
  bool UpdatePresence(int64_t uid, bool online);

  BoardSnapshot SnapshotFor(int64_t viewer_uid) const;
  RoomSnapshotView FullSnapshotFor(int64_t viewer_uid) const;

  void CancelAllTimers();

 private:
  using Clock = std::chrono::steady_clock;

  Side SideOfLocked(int64_t uid) const;
  RoomPlayer* PlayerByUidLocked(int64_t uid);
  RoomPlayer& PlayerBySideLocked(Side side);
  const RoomPlayer& PlayerBySideLocked(Side side) const;
  int64_t ElapsedTurnMsLocked() const;
  void ArmStepTimerLocked();
  void CancelStepTimerLocked();
  void ArmDisconnectTimerLocked(RoomPlayer& player);
  void CancelDisconnectTimerLocked(RoomPlayer& player);
  void CancelAllTimersLocked();

  void OnStepTimeout(uint64_t expected_gen, bool is_total_timeout);
  void OnDisconnectTimeout(int64_t uid, uint64_t expected_gen);

  mutable std::mutex mu_;
  std::string room_id_;
  std::string match_id_;
  std::unique_ptr<IGameLogic> logic_;
  ITimerScheduler& scheduler_;
  RoomConfig config_;
  RoomEventCallback event_cb_;

  RoomPlayer red_;
  RoomPlayer black_;
  RoomState state_ = RoomState::kWaiting;
  Side winner_ = Side::kNone;
  GameOverReason game_over_reason_ = GameOverReason::kNone;

  Clock::time_point turn_started_at_{};
  ITimerScheduler::TimerId step_timer_id_ = 0;
  uint64_t step_timer_gen_ = 0;
};

} // namespace xiangqi
