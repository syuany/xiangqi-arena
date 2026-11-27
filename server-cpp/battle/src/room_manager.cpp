#include "xiangqi/battle/room_manager.hpp"

#include <utility>

#include "xiangqi/engine/banqi_logic.hpp"
#include "xiangqi/engine/jieqi_logic.hpp"
#include "xiangqi/engine/xiangqi_logic.hpp"

namespace xiangqi {

RoomManager::RoomManager(ITimerScheduler& scheduler, RoomEventCallback event_cb)
    : scheduler_(scheduler), event_cb_(std::move(event_cb)) {}

RoomManager::~RoomManager() {
  std::unordered_map<std::string, std::shared_ptr<Room>> to_clear;
  {
    std::unique_lock<std::shared_mutex> lock(mu_);
    to_clear.swap(rooms_);
  }
  for (auto& kv : to_clear) {
    if (kv.second) {
      kv.second->CancelAllTimers();
    }
  }
}

void RoomManager::SetEventCallback(RoomEventCallback event_cb) {
  std::unique_lock<std::shared_mutex> lock(mu_);
  event_cb_ = std::move(event_cb);
}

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
                                              const RoomPlayer& black,
                                              RoomConfig config) {
  auto logic = CreateLogic(mode);
  logic->InitBoard();

  RoomEventCallback cb_copy;
  std::shared_ptr<Room> replaced_room;
  std::shared_ptr<Room> room;
  {
    std::unique_lock<std::shared_mutex> lock(mu_);
    cb_copy = event_cb_;
    room = std::make_shared<Room>(room_id, match_id, std::move(logic), scheduler_, red, black,
                                  config, cb_copy);
    auto it = rooms_.find(room_id);
    if (it != rooms_.end()) {
      replaced_room = std::move(it->second);
      it->second = room;
    } else {
      rooms_.emplace(room_id, room);
    }
  }

  if (replaced_room) {
    replaced_room->CancelAllTimers();
  }

  // 在 shared_ptr 构造完成后启动对局，保证 weak_from_this() 有效
  room->StartIfReady();
  return room;
}

std::shared_ptr<Room> RoomManager::FindRoom(const std::string& room_id) const {
  std::shared_lock<std::shared_mutex> lock(mu_);
  auto it = rooms_.find(room_id);
  return it == rooms_.end() ? nullptr : it->second;
}

void RoomManager::RemoveRoom(const std::string& room_id) {
  std::shared_ptr<Room> removed;
  {
    std::unique_lock<std::shared_mutex> lock(mu_);
    auto it = rooms_.find(room_id);
    if (it != rooms_.end()) {
      removed = std::move(it->second);
      rooms_.erase(it);
    }
  }
  if (removed) {
    removed->CancelAllTimers();
  }
}

size_t RoomManager::ActiveRoomCount() const {
  std::shared_lock<std::shared_mutex> lock(mu_);
  return rooms_.size();
}

} // namespace xiangqi
