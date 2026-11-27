#pragma once

#include <memory>
#include <shared_mutex>
#include <string>
#include <unordered_map>

#include "xiangqi/battle/room.hpp"
#include "xiangqi/common/timer_scheduler.hpp"

namespace xiangqi {

// 管理所有活跃对局房间，关联 ITimerScheduler（Linux 为 epoll/timerfd 时间轮）
// 进行步时读秒与断线判负调度。
class RoomManager {
 public:
  explicit RoomManager(ITimerScheduler& scheduler, RoomEventCallback event_cb = nullptr);
  ~RoomManager();

  RoomManager(const RoomManager&) = delete;
  RoomManager& operator=(const RoomManager&) = delete;

  void SetEventCallback(RoomEventCallback event_cb);

  std::shared_ptr<Room> CreateRoom(const std::string& room_id,
                                   const std::string& match_id,
                                   GameMode mode,
                                   const RoomPlayer& red,
                                   const RoomPlayer& black,
                                   RoomConfig config = RoomConfig{});

  std::shared_ptr<Room> FindRoom(const std::string& room_id) const;
  void RemoveRoom(const std::string& room_id);
  size_t ActiveRoomCount() const;

 private:
  static std::unique_ptr<IGameLogic> CreateLogic(GameMode mode);

  ITimerScheduler& scheduler_;
  mutable std::shared_mutex mu_;
  RoomEventCallback event_cb_;
  std::unordered_map<std::string, std::shared_ptr<Room>> rooms_;
};

} // namespace xiangqi
