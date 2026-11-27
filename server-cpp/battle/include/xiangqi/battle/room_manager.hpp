#pragma once

#include <memory>
#include <shared_mutex>
#include <string>
#include <unordered_map>

#include "xiangqi/battle/room.hpp"
#include "xiangqi/common/timing_wheel.hpp"

namespace xiangqi {

// 管理所有活跃对局房间，关联 Linux epoll/timerfd 时间轮进行读秒与断线判负调度。
class RoomManager {
 public:
  explicit RoomManager(TimingWheel& wheel);

  std::shared_ptr<Room> CreateRoom(const std::string& room_id,
                                   const std::string& match_id,
                                   GameMode mode,
                                   const RoomPlayer& red,
                                   const RoomPlayer& black);

  std::shared_ptr<Room> FindRoom(const std::string& room_id) const;
  void RemoveRoom(const std::string& room_id);
  size_t ActiveRoomCount() const;

 private:
  static std::unique_ptr<IGameLogic> CreateLogic(GameMode mode);

  TimingWheel& wheel_;
  mutable std::shared_mutex mu_;
  std::unordered_map<std::string, std::shared_ptr<Room>> rooms_;
};

} // namespace xiangqi
