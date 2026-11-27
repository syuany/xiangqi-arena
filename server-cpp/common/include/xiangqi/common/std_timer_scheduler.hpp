#pragma once

#include <chrono>
#include <condition_variable>
#include <mutex>
#include <queue>
#include <thread>
#include <unordered_set>
#include <vector>

#include "xiangqi/common/timer_scheduler.hpp"

namespace xiangqi {

// 跨平台标准库定时器调度器（供 Windows 本地 battle_bridge 或非 Linux 环境使用）。
// 回调执行时绝不持有内部锁，避免与 Room::mu_ 产生锁序死锁。
class StdTimerScheduler final : public ITimerScheduler {
 public:
  StdTimerScheduler();
  ~StdTimerScheduler() override;

  StdTimerScheduler(const StdTimerScheduler&) = delete;
  StdTimerScheduler& operator=(const StdTimerScheduler&) = delete;

  TimerId ScheduleAfterMs(uint64_t delay_ms, Callback cb) override;
  bool Cancel(TimerId id) override;

  void Stop();

 private:
  using Clock = std::chrono::steady_clock;

  struct Entry {
    Clock::time_point deadline;
    TimerId id = 0;
    Callback cb;

    bool operator>(const Entry& other) const {
      if (deadline != other.deadline) return deadline > other.deadline;
      return id > other.id;
    }
  };

  void RunLoop();

  std::mutex mu_;
  std::condition_variable cv_;
  bool stopped_ = false;
  TimerId next_id_ = 1;
  std::priority_queue<Entry, std::vector<Entry>, std::greater<Entry>> heap_;
  std::unordered_set<TimerId> active_ids_;
  std::thread worker_;
};

} // namespace xiangqi
