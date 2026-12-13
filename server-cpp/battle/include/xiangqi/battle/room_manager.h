#ifndef XIANGQI_BATTLE_ROOM_MANAGER_H_
#define XIANGQI_BATTLE_ROOM_MANAGER_H_

#include <chrono>
#include <cstddef>
#include <memory>
#include <shared_mutex>
#include <string>
#include <unordered_map>

#include "xiangqi/battle/room.h"
#include "xiangqi/common/timer_scheduler.h"
#include "xiangqi/common/types.h"
#include "xiangqi/engine/game_logic.h"

namespace xiangqi {

// Thread-safe registry of active rooms backed by a shared TimerScheduler.
class RoomManager {
 public:
  // `scheduler` must be non-null and outlive this RoomManager.
  explicit RoomManager(TimerScheduler* scheduler,
                       RoomEventCallback event_cb = nullptr);
  ~RoomManager();

  RoomManager(const RoomManager&) = delete;
  RoomManager& operator=(const RoomManager&) = delete;

  void SetEventCallback(RoomEventCallback event_cb);

  std::shared_ptr<Room> CreateRoom(const std::string& room_id,
                                   const std::string& match_id, GameMode mode,
                                   const RoomPlayer& red,
                                   const RoomPlayer& black,
                                   RoomConfig config = RoomConfig{});

  std::shared_ptr<Room> FindRoom(const std::string& room_id) const;
  void RemoveRoom(const std::string& room_id);
  size_t SweepFinishedRooms(
      std::chrono::milliseconds max_age = std::chrono::minutes(5));
  size_t ActiveRoomCount() const;

 private:
  static std::unique_ptr<GameLogic> CreateLogic(GameMode mode);

  TimerScheduler* scheduler_;  // Non-owning.
  mutable std::shared_mutex mu_;
  RoomEventCallback event_cb_;
  std::unordered_map<std::string, std::shared_ptr<Room>> rooms_;
  std::chrono::steady_clock::time_point last_prune_at_{};
};

}  // namespace xiangqi

#endif  // XIANGQI_BATTLE_ROOM_MANAGER_H_
