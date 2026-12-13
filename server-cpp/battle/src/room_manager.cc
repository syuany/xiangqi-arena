#include "xiangqi/battle/room_manager.h"

#include <cassert>
#include <chrono>
#include <utility>
#include <vector>

#include "xiangqi/engine/banqi_logic.h"
#include "xiangqi/engine/jieqi_logic.h"
#include "xiangqi/engine/xiangqi_logic.h"

namespace xiangqi {

namespace {

constexpr std::chrono::milliseconds kFinishedRoomTtl = std::chrono::minutes(5);
constexpr std::chrono::seconds kPruneInterval = std::chrono::seconds(30);

}  // namespace

RoomManager::RoomManager(TimerScheduler* scheduler, RoomEventCallback event_cb)
    : scheduler_(scheduler), event_cb_(std::move(event_cb)) {
  assert(scheduler_ != nullptr);
}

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

std::unique_ptr<GameLogic> RoomManager::CreateLogic(GameMode mode) {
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

std::shared_ptr<Room> RoomManager::CreateRoom(
    const std::string& room_id, const std::string& match_id, GameMode mode,
    const RoomPlayer& red, const RoomPlayer& black, RoomConfig config) {
  auto logic = CreateLogic(mode);
  logic->InitBoard();

  RoomEventCallback cb_copy;
  std::shared_ptr<Room> replaced_room;
  std::vector<std::shared_ptr<Room>> expired_rooms;
  std::shared_ptr<Room> room;
  {
    std::unique_lock<std::shared_mutex> lock(mu_);
    const auto now = std::chrono::steady_clock::now();
    if (last_prune_at_ == std::chrono::steady_clock::time_point{} ||
        now - last_prune_at_ >= kPruneInterval) {
      last_prune_at_ = now;
      for (auto it = rooms_.begin(); it != rooms_.end();) {
        if (it->first != room_id && it->second &&
            it->second->IsFinishedOlderThan(kFinishedRoomTtl)) {
          expired_rooms.push_back(std::move(it->second));
          it = rooms_.erase(it);
        } else {
          ++it;
        }
      }
    }
    cb_copy = event_cb_;
    room = std::make_shared<Room>(room_id, match_id, std::move(logic),
                                  scheduler_, red, black, config, cb_copy);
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
  for (auto& expired : expired_rooms) {
    if (expired) {
      expired->CancelAllTimers();
    }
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

size_t RoomManager::SweepFinishedRooms(std::chrono::milliseconds max_age) {
  std::vector<std::shared_ptr<Room>> expired_rooms;
  {
    std::unique_lock<std::shared_mutex> lock(mu_);
    for (auto it = rooms_.begin(); it != rooms_.end();) {
      if (it->second && it->second->IsFinishedOlderThan(max_age)) {
        expired_rooms.push_back(std::move(it->second));
        it = rooms_.erase(it);
      } else {
        ++it;
      }
    }
  }
  for (auto& expired : expired_rooms) {
    if (expired) {
      expired->CancelAllTimers();
    }
  }
  return expired_rooms.size();
}

size_t RoomManager::ActiveRoomCount() const {
  std::shared_lock<std::shared_mutex> lock(mu_);
  return rooms_.size();
}

}  // namespace xiangqi
