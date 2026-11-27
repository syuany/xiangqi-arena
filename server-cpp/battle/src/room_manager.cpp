#include "xiangqi/battle/room_manager.hpp"

#include "xiangqi/engine/banqi_logic.hpp"
#include "xiangqi/engine/jieqi_logic.hpp"
#include "xiangqi/engine/xiangqi_logic.hpp"

namespace xiangqi {

RoomManager::RoomManager(TimingWheel& wheel) : wheel_(wheel) {}

std::unique_ptr<IGameLogic> RoomManager::CreateLogic(GameMode mode) {
  switch (mode) {
    case GameMode::kJieqi:
      return std::make_unique<JieqiLogic>();
    case GameMode::kXiangqi:
      return std::make_unique<XiangqiLogic>();
    case GameMode::kBanqi:
      return std::make_unique<BanqiLogic>();
  }
  return std::make_unique<JieqiLogic>();
}

std::shared_ptr<Room> RoomManager::CreateRoom(const std::string& room_id,
                                              const std::string& match_id,
                                              GameMode mode,
                                              const RoomPlayer& red,
                                              const RoomPlayer& black) {
  auto logic = CreateLogic(mode);
  logic->InitBoard();

  auto room = std::make_shared<Room>(room_id, match_id, std::move(logic), red, black);
  {
    std::unique_lock<std::shared_mutex> lock(mu_);
    rooms_[room_id] = room;
  }

  // TODO(week3): 使用 wheel_.ScheduleAfterMs() 注册首步 30s 读秒超时回调
  (void)wheel_;
  return room;
}

std::shared_ptr<Room> RoomManager::FindRoom(const std::string& room_id) const {
  std::shared_lock<std::shared_mutex> lock(mu_);
  auto it = rooms_.find(room_id);
  return it == rooms_.end() ? nullptr : it->second;
}

void RoomManager::RemoveRoom(const std::string& room_id) {
  std::unique_lock<std::shared_mutex> lock(mu_);
  rooms_.erase(room_id);
}

size_t RoomManager::ActiveRoomCount() const {
  std::shared_lock<std::shared_mutex> lock(mu_);
  return rooms_.size();
}

} // namespace xiangqi
