#ifndef XIANGQI_COMMON_STD_TIMER_SCHEDULER_H_
#define XIANGQI_COMMON_STD_TIMER_SCHEDULER_H_

#include <chrono>
#include <condition_variable>
#include <cstdint>
#include <functional>
#include <mutex>
#include <queue>
#include <thread>
#include <unordered_set>
#include <vector>

#include "xiangqi/common/timer_scheduler.h"

namespace xiangqi {

// Cross-platform standard library timer scheduler (used by battle_bridge).
// Callbacks are always invoked outside internal locks to prevent lock-order
// inversion with Room::mu_.
class StdTimerScheduler final : public TimerScheduler {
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

}  // namespace xiangqi

#endif  // XIANGQI_COMMON_STD_TIMER_SCHEDULER_H_
