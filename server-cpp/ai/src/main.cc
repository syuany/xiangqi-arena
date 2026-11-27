#include <atomic>
#include <chrono>
#include <csignal>
#include <cstdlib>
#include <iostream>
#include <memory>
#include <string>
#include <thread>

#include "xiangqi/ai/ai_service.h"
#include "xiangqi/ai/search_engine.h"

namespace {

volatile std::sig_atomic_t g_shutdown_requested = 0;

void HandleSignal(int) { g_shutdown_requested = 1; }

}  // namespace

int main() {
  std::signal(SIGINT, HandleSignal);
  std::signal(SIGTERM, HandleSignal);

  xiangqi::ai::SearchEngine engine;

#ifdef XIANGQI_HAS_GRPC
  const char* env_addr = std::getenv("AI_SERVER_ADDR");
  const std::string listen_addr =
      (env_addr != nullptr && env_addr[0] != '\0') ? env_addr : "0.0.0.0:50052";

  xiangqi::ai::ChessAIServiceImpl service(&engine);
  grpc::ServerBuilder builder;
  builder.AddListeningPort(listen_addr, grpc::InsecureServerCredentials());
  builder.RegisterService(&service);
  std::unique_ptr<grpc::Server> server(builder.BuildAndStart());
  if (!server) {
    std::cerr << "[ai_server] failed to start gRPC server on " << listen_addr
              << "\n";
    return 1;
  }

  std::atomic<bool> exiting{false};
  std::thread signal_watcher([&]() {
    while (!exiting.load(std::memory_order_relaxed)) {
      if (g_shutdown_requested != 0) {
        server->Shutdown();
        break;
      }
      std::this_thread::sleep_for(std::chrono::milliseconds(50));
    }
  });

  std::cout << "[ai_server] C++20 ChessAIService listening on " << listen_addr
            << "\n"
            << std::flush;
  server->Wait();
  exiting.store(true, std::memory_order_relaxed);
  if (signal_watcher.joinable()) {
    signal_watcher.join();
  }
  std::cout << "[ai_server] shutdown cleanly\n";
#else
  (void)engine;
  std::cout << "[ai_server] gRPC disabled; run `make proto` on Linux to "
               "enable ChessAIService on 0.0.0.0:50052\n";
#endif

  return 0;
}
