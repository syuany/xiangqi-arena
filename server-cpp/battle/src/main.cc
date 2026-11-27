#include <spdlog/spdlog.h>

#include <atomic>
#include <chrono>
#include <csignal>
#include <cstdlib>
#include <memory>
#include <string>
#include <thread>

#include "xiangqi/battle/battle_service.h"
#include "xiangqi/battle/room_manager.h"
#include "xiangqi/common/timing_wheel.h"

namespace {
volatile std::sig_atomic_t g_shutdown_requested = 0;

void HandleSignal(int) { g_shutdown_requested = 1; }
}  // namespace

int main() {
  spdlog::flush_on(spdlog::level::info);

  xiangqi::TimingWheel wheel(/*tick_ms=*/100, /*wheel_size=*/600);
  if (!wheel.InitLinuxFds()) {
    spdlog::error("[battle_server] failed to initialize Linux epoll/timerfd");
    return 1;
  }
  std::signal(SIGINT, HandleSignal);
  std::signal(SIGTERM, HandleSignal);

  xiangqi::RoomManager room_manager(&wheel);
  std::atomic<bool> exiting{false};

#ifdef XIANGQI_HAS_GRPC
  xiangqi::BattleServiceImpl service(&room_manager);
  room_manager.SetEventCallback([&service](const xiangqi::RoomEvent& ev) {
    service.EnqueueRoomEvent(ev);
  });

  const char* env_addr = std::getenv("BATTLE_SERVER_ADDR");
  const std::string listen_addr =
      (env_addr != nullptr && env_addr[0] != '\0') ? env_addr : "0.0.0.0:50051";
  grpc::ServerBuilder builder;
  builder.AddListeningPort(listen_addr, grpc::InsecureServerCredentials());
  builder.RegisterService(&service);
  std::unique_ptr<grpc::Server> server(builder.BuildAndStart());
  if (!server) {
    spdlog::error("[battle_server] failed to start gRPC server on {}",
                  listen_addr);
    return 1;
  }

  std::thread signal_watcher([&]() {
    while (!exiting.load()) {
      if (g_shutdown_requested != 0) {
        wheel.Stop();
        server->Shutdown();
        break;
      }
      std::this_thread::sleep_for(std::chrono::milliseconds(50));
    }
  });
  std::thread wheel_thread([&wheel]() { wheel.RunEventLoop(); });
  spdlog::info(
      "[battle_server] Linux epoll+timerfd timing wheel & gRPC BattleService "
      "listening on {}",
      listen_addr);
  server->Wait();
  exiting.store(true);
  wheel.Stop();
  if (signal_watcher.joinable()) {
    signal_watcher.join();
  }
  if (wheel_thread.joinable()) {
    wheel_thread.join();
  }
#else
  std::thread signal_watcher([&]() {
    while (!exiting.load()) {
      if (g_shutdown_requested != 0) {
        wheel.Stop();
        break;
      }
      std::this_thread::sleep_for(std::chrono::milliseconds(50));
    }
  });
  spdlog::info(
      "[battle_server] Linux epoll+timerfd timing wheel started "
      "(active_rooms={})",
      room_manager.ActiveRoomCount());
  spdlog::warn(
      "[battle_server] gRPC disabled; run `make proto` on Linux to enable "
      "BattleService on 0.0.0.0:50051");
  wheel.RunEventLoop();
  exiting.store(true);
  if (signal_watcher.joinable()) {
    signal_watcher.join();
  }
#endif

  spdlog::info("[battle_server] shutdown cleanly");
  return 0;
}
