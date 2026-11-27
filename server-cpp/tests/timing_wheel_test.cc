#include "xiangqi/common/timing_wheel.h"

#include <gtest/gtest.h>

#include <atomic>
#include <chrono>
#include <condition_variable>
#include <cstdint>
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

int64_t ElapsedMs(Clock::time_point start, Clock::time_point end) {
  return std::chrono::duration_cast<std::chrono::milliseconds>(end - start)
      .count();
}

// Helper RAII guard that runs TimingWheel::RunEventLoop on a worker thread and
// cleanly stops and joins it before any caller state is destroyed.
class ScopedTimingWheelRunner {
 public:
  explicit ScopedTimingWheelRunner(TimingWheel* wheel) : wheel_(wheel) {}

  ~ScopedTimingWheelRunner() { Stop(); }

  ScopedTimingWheelRunner(const ScopedTimingWheelRunner&) = delete;
  ScopedTimingWheelRunner& operator=(const ScopedTimingWheelRunner&) = delete;

  bool Start() {
    if (!wheel_->InitLinuxFds()) {
      return false;
    }
    started_ = true;
    stopped_ = false;
    thread_ = std::thread([this]() { wheel_->RunEventLoop(); });
    return true;
  }

  void Stop() {
    if (!started_ || stopped_) return;
    stopped_ = true;
    wheel_->Stop();
    if (thread_.joinable()) {
      thread_.join();
    }
  }

 private:
  TimingWheel* wheel_;
  std::thread thread_;
  bool started_ = false;
  bool stopped_ = false;
};

TEST(TimingWheelTest, SingleAndMultiRoundBoundary) {
  constexpr uint32_t kTickMs = 10;
  constexpr size_t kWheelSize = 8;  // One full revolution = 80ms.

  std::mutex mu;
  std::condition_variable cv;
  std::vector<int> fired_order;
  std::vector<int64_t> fired_ms(4, -1);

  TimingWheel wheel(kTickMs, kWheelSize);
  ScopedTimingWheelRunner runner(&wheel);
  ASSERT_TRUE(runner.Start());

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
    ASSERT_TRUE(ok);
  }
  runner.Stop();

  ASSERT_EQ(fired_order.size(), 4U);
  EXPECT_EQ(fired_order[0], 0);
  EXPECT_EQ(fired_order[1], 1);
  EXPECT_EQ(fired_order[2], 2);
  EXPECT_EQ(fired_order[3], 3);

  // Verify timing bounds with tolerance for timerfd scheduling jitter.
  EXPECT_GE(fired_ms[0], 15);
  EXPECT_GE(fired_ms[1], 60);
  EXPECT_GE(fired_ms[2], 105);
  EXPECT_GE(fired_ms[3], 135);
}

TEST(TimingWheelTest, CancelPreventsExecution) {
  constexpr uint32_t kTickMs = 10;
  constexpr size_t kWheelSize = 8;

  std::atomic<int> cancelled_fired{0};
  std::atomic<bool> control_fired{false};

  TimingWheel wheel(kTickMs, kWheelSize);
  ScopedTimingWheelRunner runner(&wheel);
  ASSERT_TRUE(runner.Start());

  EXPECT_FALSE(wheel.Cancel(0));
  EXPECT_FALSE(wheel.Cancel(999999));

  // Cancel a single-round timer immediately.
  const TimerScheduler::TimerId single_id =
      wheel.ScheduleAfterMs(40, [&]() { cancelled_fired.fetch_add(1); });
  ASSERT_NE(single_id, 0U);
  EXPECT_TRUE(wheel.Cancel(single_id));
  EXPECT_FALSE(wheel.Cancel(single_id));

  // Cancel a multi-round timer after a short wait.
  const TimerScheduler::TimerId multi_id =
      wheel.ScheduleAfterMs(120, [&]() { cancelled_fired.fetch_add(1); });
  ASSERT_NE(multi_id, 0U);
  std::this_thread::sleep_for(std::chrono::milliseconds(20));
  EXPECT_TRUE(wheel.Cancel(multi_id));

  // Control timer ensures the wheel ran past both cancelled deadlines.
  wheel.ScheduleAfterMs(160, [&]() { control_fired.store(true); });

  for (int i = 0; i < 200 && !control_fired.load(); ++i) {
    std::this_thread::sleep_for(std::chrono::milliseconds(10));
  }
  ASSERT_TRUE(control_fired.load());
  std::this_thread::sleep_for(std::chrono::milliseconds(30));
  runner.Stop();

  EXPECT_EQ(cancelled_fired.load(), 0);
}

TEST(TimingWheelTest, ConcurrentScheduleAndCancelStress) {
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
  ASSERT_TRUE(runner.Start());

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
        EXPECT_TRUE(wheel.Cancel(id));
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

  EXPECT_EQ(keep_fired.load(), kExpectedKeep);
  EXPECT_EQ(cancelled_fired.load(), 0);
  EXPECT_EQ(race_fired.load() + race_cancelled.load(), kTotalRace);
}

TEST(TimingWheelTest, RoomManagerStepTimeoutWithTimingWheel) {
  constexpr uint32_t kTickMs = 10;
  constexpr size_t kWheelSize = 32;

  std::atomic<bool> game_over{false};
  std::atomic<int> winner_side{0};
  std::atomic<int> reason_code{0};

  TimingWheel wheel(kTickMs, kWheelSize);
  ScopedTimingWheelRunner runner(&wheel);
  ASSERT_TRUE(runner.Start());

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
  ASSERT_NE(room, nullptr);
  EXPECT_EQ(room->State(), RoomState::kPlaying);

  for (int i = 0; i < 200 && !game_over.load(); ++i) {
    std::this_thread::sleep_for(std::chrono::milliseconds(10));
  }

  runner.Stop();

  EXPECT_TRUE(game_over.load());
  EXPECT_EQ(room->State(), RoomState::kFinished);
  EXPECT_EQ(winner_side.load(), static_cast<int>(Side::kBlack));
  EXPECT_EQ(reason_code.load(), static_cast<int>(GameOverReason::kStepTimeout));
}

TEST(TimingWheelTest, RoomManagerDisconnectTimeoutWithTimingWheel) {
  constexpr uint32_t kTickMs = 10;
  constexpr size_t kWheelSize = 32;

  std::atomic<bool> game_over{false};
  std::atomic<int> winner_side{0};
  std::atomic<int> reason_code{0};

  TimingWheel wheel(kTickMs, kWheelSize);
  ScopedTimingWheelRunner runner(&wheel);
  ASSERT_TRUE(runner.Start());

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
  ASSERT_NE(room, nullptr);

  // Red disconnects briefly and reconnects before timeout; must remain playing.
  ASSERT_TRUE(room->UpdatePresence(801, false));
  std::this_thread::sleep_for(std::chrono::milliseconds(25));
  ASSERT_TRUE(room->UpdatePresence(801, true));
  std::this_thread::sleep_for(std::chrono::milliseconds(90));
  EXPECT_FALSE(game_over.load());
  EXPECT_EQ(room->State(), RoomState::kPlaying);

  // Black disconnects and stays offline past disconnect_timeout_ms -> Red wins.
  ASSERT_TRUE(room->UpdatePresence(802, false));
  for (int i = 0; i < 200 && !game_over.load(); ++i) {
    std::this_thread::sleep_for(std::chrono::milliseconds(10));
  }

  runner.Stop();

  EXPECT_TRUE(game_over.load());
  EXPECT_EQ(room->State(), RoomState::kFinished);
  EXPECT_EQ(winner_side.load(), static_cast<int>(Side::kRed));
  EXPECT_EQ(reason_code.load(),
            static_cast<int>(GameOverReason::kDisconnectTimeout));
}

}  // namespace
