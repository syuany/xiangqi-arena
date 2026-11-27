#ifndef XIANGQI_COMMON_TIMER_SCHEDULER_H_
#define XIANGQI_COMMON_TIMER_SCHEDULER_H_

#include <cstdint>
#include <functional>

namespace xiangqi {

// Abstract one-shot timer scheduler interface:
//   - Linux production uses epoll + timerfd TimingWheel;
//   - Cross-platform bridge uses StdTimerScheduler;
//   - Unit tests use deterministic mock schedulers.
class TimerScheduler {
 public:
  using TimerId = uint64_t;
  using Callback = std::function<void()>;

  virtual ~TimerScheduler() = default;

  // Schedules a one-shot delayed callback and returns a non-zero TimerId.
  virtual TimerId ScheduleAfterMs(uint64_t delay_ms, Callback cb) = 0;

  // Cancels a pending timer; returns false if unknown or already fired.
  virtual bool Cancel(TimerId id) = 0;
};

}  // namespace xiangqi

#endif  // XIANGQI_COMMON_TIMER_SCHEDULER_H_
