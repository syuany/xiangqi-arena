#include <csignal>
#include <iostream>
#include <thread>

#include "xiangqi/battle/room_manager.hpp"
#include "xiangqi/common/timing_wheel.hpp"

namespace {
xiangqi::TimingWheel* g_wheel = nullptr;

void HandleSignal(int) {
  if (g_wheel) {
    g_wheel->Stop();
  }
}
} // namespace

int main() {
  xiangqi::TimingWheel wheel(/*tick_ms=*/100, /*wheel_size=*/600);
  if (!wheel.InitLinuxFds()) {
    std::cerr << "[battle_server] failed to initialize Linux epoll/timerfd\n";
    return 1;
  }
  g_wheel = &wheel;
  std::signal(SIGINT, HandleSignal);
  std::signal(SIGTERM, HandleSignal);

  xiangqi::RoomManager room_manager(wheel);

  std::cout << "[battle_server] Linux epoll+timerfd timing wheel started (active_rooms="
            << room_manager.ActiveRoomCount() << ")\n";
  std::cout << "[battle_server] TODO: mount gRPC BattleService on 0.0.0.0:50051 after `make proto`\n";

  // 运行 Linux epoll + timerfd 事件循环直到收到 SIGINT/SIGTERM
  wheel.RunEventLoop();

  std::cout << "[battle_server] shutdown cleanly\n";
  return 0;
}
