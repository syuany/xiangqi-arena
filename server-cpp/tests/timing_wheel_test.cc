#include "xiangqi/common/timing_wheel.h"

#include <atomic>
#include <chrono>
#include <condition_variable>
#include <cstdint>
#include <cstdlib>
#include <iostream>
#include <mutex>
#include <thread>
#include <vector>

#include "xiangqi/battle/room_manager.h"

namespace {

using Clock = std::chrono::steady_clock;
using xiangqi::GameMode;
using xiangqi::GameOverReason;
using xiangqi::RoomConfig;
using xiangqi::RoomEvent;
using xiangqi::RoomManager;
using xiangqi::RoomPlayer;
using xiangqi::RoomState;
using xiangqi::Side;
using xiangqi::TimerScheduler;
using xiangqi::TimingWheel;

void CheckOrAbort(bool condition, const char* expr, int line) {
  if (!condition) {
    std::cerr << "[FAIL] timing_wheel_test.cc:" << line
              << " check failed: " << expr << '\n';
    std::abort();
  }
}

#define XIANGQI_CHECK(expr) CheckOrAbort((expr), #expr, __LINE__)

int64_t ElapsedMs(Clock::time_point start, Clock::time_point end) {
  return std::chrono::duration_cast<std::chrono::milliseconds>(end - start)
      .count();
}

// Helper RAII guard that runs TimingWheel::RunEventLoop on a worker thread and
// cleanly stops and joins it before any caller state is destroyed.
class ScopedTimingWheelRunner {
 public:
  explicit ScopedTimingWheelRunner(TimingWheel* wheel) : wheel_(wheel) {
    const bool initialized = wheel_->InitLinuxFds();
    XIANGQI_CHECK(initialized);
    thread_ = std::thread([this]() { wheel_->RunEventLoop(); });
  }

  ~ScopedTimingWheelRunner() { Stop(); }

  ScopedTimingWheelRunner(const ScopedTimingWheelRunner&) = delete;
  ScopedTimingWheelRunner& operator=(const ScopedTimingWheelRunner&) = delete;

  void Stop() {
    if (stopped_) return;
    stopped_ = true;
    wheel_->Stop();
    if (thread_.joinable()) {
      thread_.join();
    }
  }

 private:
  TimingWheel* wheel_;
  std::thread thread_;
  bool stopped_ = false;
};

void TestSingleAndMultiRoundBoundary() {
  constexpr uint32_t kTickMs = 10;
  constexpr size_t kWheelSize = 8;  // One full revolution = 80ms.

  std::mutex mu;
  std::condition_variable cv;
  std::vector<int> fired_order;
  std::vector<int64_t> fired_ms(4, -1);

  TimingWheel wheel(kTickMs, kWheelSize);
  ScopedTimingWheelRunner runner(&wheel);

  const auto start = Clock::now();
  auto record = [&](int index) {
    const int64_t elapsed = ElapsedMs(start, Clock::now());
    std::lock_guard<std::mutex> lock(mu);
    fired_order.push_back(index);
    fired_ms[static_cast<size_t>(index)] = elapsed;
    cv.notify_all();
  };

  // 0: single round (3 ticks < wheel_size)
  wheel.ScheduleAfterMs(30, [&]() { record(0); });
  // 1: exact single-revolution boundary (ticks == wheel_size == 8)
  wheel.ScheduleAfterMs(80, [&]() { record(1); });
  // 2: multi-round (13 ticks, rounds = 1)
  wheel.ScheduleAfterMs(130, [&]() { record(2); });
  // 3: exact 2-revolution boundary (ticks == 2 * wheel_size == 16)
  wheel.ScheduleAfterMs(160, [&]() { record(3); });

  {
    std::unique_lock<std::mutex> lock(mu);
    const bool ok = cv.wait_for(lock, std::chrono::seconds(3),
                                [&]() { return fired_order.size() == 4; });
    XIANGQI_CHECK(ok);
  }
  runner.Stop();

  XIANGQI_CHECK(fired_order.size() == 4);
  XIANGQI_CHECK(fired_order[0] == 0);
  XIANGQI_CHECK(fired_order[1] == 1);
  XIANGQI_CHECK(fired_order[2] == 2);
  XIANGQI_CHECK(fired_order[3] == 3);

  // Verify timing bounds with tolerance for timerfd scheduling jitter.
  XIANGQI_CHECK(fired_ms[0] >= 15);
  XIANGQI_CHECK(fired_ms[1] >= 60);
  XIANGQI_CHECK(fired_ms[2] >= 105);
  XIANGQI_CHECK(fired_ms[3] >= 135);
}

void TestCancelPreventsExecution() {
  constexpr uint32_t kTickMs = 10;
  constexpr size_t kWheelSize = 8;

  std::atomic<int> cancelled_fired{0};
  std::atomic<bool> control_fired{false};

  TimingWheel wheel(kTickMs, kWheelSize);
  ScopedTimingWheelRunner runner(&wheel);

  const bool cancel_zero = wheel.Cancel(0);
  XIANGQI_CHECK(!cancel_zero);
  const bool cancel_missing = wheel.Cancel(999999);
  XIANGQI_CHECK(!cancel_missing);

  // Cancel a single-round timer immediately.
  const TimerScheduler::TimerId single_id =
      wheel.ScheduleAfterMs(40, [&]() { cancelled_fired.fetch_add(1); });
  XIANGQI_CHECK(single_id != 0);
  const bool cancel_single_first = wheel.Cancel(single_id);
  XIANGQI_CHECK(cancel_single_first);
  const bool cancel_single_second = wheel.Cancel(single_id);
  XIANGQI_CHECK(!cancel_single_second);

  // Cancel a multi-round timer after a short wait.
  const TimerScheduler::TimerId multi_id =
      wheel.ScheduleAfterMs(120, [&]() { cancelled_fired.fetch_add(1); });
  XIANGQI_CHECK(multi_id != 0);
  std::this_thread::sleep_for(std::chrono::milliseconds(20));
  const bool cancel_multi = wheel.Cancel(multi_id);
  XIANGQI_CHECK(cancel_multi);

  // Control timer ensures the wheel ran past both cancelled deadlines.
  wheel.ScheduleAfterMs(160, [&]() { control_fired.store(true); });

  for (int i = 0; i < 200 && !control_fired.load(); ++i) {
    std::this_thread::sleep_for(std::chrono::milliseconds(10));
  }
  XIANGQI_CHECK(control_fired.load());
  std::this_thread::sleep_for(std::chrono::milliseconds(30));
  runner.Stop();

  XIANGQI_CHECK(cancelled_fired.load() == 0);
}

void TestConcurrentScheduleAndCancelStress() {
  constexpr uint32_t kTickMs = 5;
  constexpr size_t kWheelSize = 16;
  constexpr int kThreads = 6;
  constexpr int kKeepPerThread = 60;
  constexpr int kCancelPerThread = 40;
  constexpr int kRacePerThread = 20;
  // Total = 6 * (60 + 40 + 20) = 720 concurrent timers.
  constexpr int kExpectedKeep = kThreads * kKeepPerThread;
  constexpr int kTotalRace = kThreads * kRacePerThread;

  std::atomic<int> keep_fired{0};
  std::atomic<int> cancelled_fired{0};
  std::atomic<int> race_fired{0};
  std::atomic<int> race_cancelled{0};

  TimingWheel wheel(kTickMs, kWheelSize);
  ScopedTimingWheelRunner runner(&wheel);

  std::vector<std::thread> producers;
  producers.reserve(kThreads);
  for (int t = 0; t < kThreads; ++t) {
    producers.emplace_back([&, t]() {
      std::vector<TimerScheduler::TimerId> cancel_ids;
      cancel_ids.reserve(kCancelPerThread);
      std::vector<TimerScheduler::TimerId> race_ids;
      race_ids.reserve(kRacePerThread);

      for (int i = 0; i < kKeepPerThread; ++i) {
        const uint64_t delay_ms = 10 + static_cast<uint64_t>((t * 7 + i) % 90);
        wheel.ScheduleAfterMs(delay_ms, [&]() { keep_fired.fetch_add(1); });
      }
      for (int i = 0; i < kCancelPerThread; ++i) {
        const uint64_t delay_ms = 400 + static_cast<uint64_t>((t + i) % 200);
        cancel_ids.push_back(wheel.ScheduleAfterMs(
            delay_ms, [&]() { cancelled_fired.fetch_add(1); }));
      }
      for (int i = 0; i < kRacePerThread; ++i) {
        const uint64_t delay_ms = 10 + static_cast<uint64_t>((i * 5) % 45);
        race_ids.push_back(wheel.ScheduleAfterMs(
            delay_ms, [&]() { race_fired.fetch_add(1); }));
      }

      for (const auto id : cancel_ids) {
        const bool cancelled = wheel.Cancel(id);
        XIANGQI_CHECK(cancelled);
      }
      std::this_thread::sleep_for(std::chrono::milliseconds(15));
      for (const auto id : race_ids) {
        if (wheel.Cancel(id)) {
          race_cancelled.fetch_add(1);
        }
      }
    });
  }

  for (auto& th : producers) {
    th.join();
  }

  for (int i = 0; i < 300; ++i) {
    if (keep_fired.load() == kExpectedKeep &&
        race_fired.load() + race_cancelled.load() == kTotalRace) {
      break;
    }
    std::this_thread::sleep_for(std::chrono::milliseconds(10));
  }
  runner.Stop();

  XIANGQI_CHECK(keep_fired.load() == kExpectedKeep);
  XIANGQI_CHECK(cancelled_fired.load() == 0);
  XIANGQI_CHECK(race_fired.load() + race_cancelled.load() == kTotalRace);
}

void TestRoomManagerStepTimeoutWithTimingWheel() {
  constexpr uint32_t kTickMs = 10;
  constexpr size_t kWheelSize = 32;

  std::atomic<bool> game_over{false};
  std::atomic<int> winner_side{0};
  std::atomic<int> reason_code{0};

  TimingWheel wheel(kTickMs, kWheelSize);
  ScopedTimingWheelRunner runner(&wheel);

  RoomManager mgr(&wheel, [&](const RoomEvent& ev) {
    if (ev.type == RoomEvent::Type::kGameOver) {
      winner_side.store(static_cast<int>(ev.winner));
      reason_code.store(static_cast<int>(ev.reason));
      game_over.store(true);
    }
  });

  RoomPlayer red{.uid = 701, .nickname = "Red", .side = Side::kRed};
  RoomPlayer black{.uid = 702, .nickname = "Black", .side = Side::kBlack};
  RoomConfig cfg{.step_timeout_ms = 60,
                 .total_timeout_ms = 600'000,
                 .disconnect_timeout_ms = 5'000};
  auto room = mgr.CreateRoom("room-tw-step", "match-tw-step", GameMode::kJieqi,
                             red, black, cfg);
  XIANGQI_CHECK(room != nullptr);
  XIANGQI_CHECK(room->State() == RoomState::kPlaying);

  for (int i = 0; i < 200 && !game_over.load(); ++i) {
    std::this_thread::sleep_for(std::chrono::milliseconds(10));
  }

  runner.Stop();

  XIANGQI_CHECK(game_over.load());
  XIANGQI_CHECK(room->State() == RoomState::kFinished);
  XIANGQI_CHECK(winner_side.load() == static_cast<int>(Side::kBlack));
  XIANGQI_CHECK(reason_code.load() ==
                static_cast<int>(GameOverReason::kStepTimeout));
}

void TestRoomManagerDisconnectTimeoutWithTimingWheel() {
  constexpr uint32_t kTickMs = 10;
  constexpr size_t kWheelSize = 32;

  std::atomic<bool> game_over{false};
  std::atomic<int> winner_side{0};
  std::atomic<int> reason_code{0};

  TimingWheel wheel(kTickMs, kWheelSize);
  ScopedTimingWheelRunner runner(&wheel);

  RoomManager mgr(&wheel, [&](const RoomEvent& ev) {
    if (ev.type == RoomEvent::Type::kGameOver) {
      winner_side.store(static_cast<int>(ev.winner));
      reason_code.store(static_cast<int>(ev.reason));
      game_over.store(true);
    }
  });

  RoomPlayer red{.uid = 801, .nickname = "Red", .side = Side::kRed};
  RoomPlayer black{.uid = 802, .nickname = "Black", .side = Side::kBlack};
  RoomConfig cfg{.step_timeout_ms = 5'000,
                 .total_timeout_ms = 600'000,
                 .disconnect_timeout_ms = 80};
  auto room = mgr.CreateRoom("room-tw-dc", "match-tw-dc", GameMode::kJieqi, red,
                             black, cfg);
  XIANGQI_CHECK(room != nullptr);

  // Red disconnects briefly and reconnects before timeout; must remain playing.
  const bool red_offline = room->UpdatePresence(801, false);
  XIANGQI_CHECK(red_offline);
  std::this_thread::sleep_for(std::chrono::milliseconds(25));
  const bool red_online = room->UpdatePresence(801, true);
  XIANGQI_CHECK(red_online);
  std::this_thread::sleep_for(std::chrono::milliseconds(90));
  XIANGQI_CHECK(!game_over.load());
  XIANGQI_CHECK(room->State() == RoomState::kPlaying);

  // Black disconnects and stays offline past disconnect_timeout_ms -> Red wins.
  const bool black_offline = room->UpdatePresence(802, false);
  XIANGQI_CHECK(black_offline);
  for (int i = 0; i < 200 && !game_over.load(); ++i) {
    std::this_thread::sleep_for(std::chrono::milliseconds(10));
  }

  runner.Stop();

  XIANGQI_CHECK(game_over.load());
  XIANGQI_CHECK(room->State() == RoomState::kFinished);
  XIANGQI_CHECK(winner_side.load() == static_cast<int>(Side::kRed));
  XIANGQI_CHECK(reason_code.load() ==
                static_cast<int>(GameOverReason::kDisconnectTimeout));
}

}  // namespace

int main() {
  TestSingleAndMultiRoundBoundary();
  TestCancelPreventsExecution();
  TestConcurrentScheduleAndCancelStress();
  TestRoomManagerStepTimeoutWithTimingWheel();
  TestRoomManagerDisconnectTimeoutWithTimingWheel();

  std::cout << "[PASS] timing_wheel_test: all 5 Linux TimingWheel unit & "
               "RoomManager integration tests passed!\n";
  return 0;
}
