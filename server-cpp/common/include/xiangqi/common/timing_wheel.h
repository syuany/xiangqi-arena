#ifndef XIANGQI_COMMON_TIMING_WHEEL_H_
#define XIANGQI_COMMON_TIMING_WHEEL_H_

#include <atomic>
#include <cstddef>
#include <cstdint>
#include <mutex>
#include <unordered_map>
#include <vector>

#include "xiangqi/common/timer_scheduler.h"

namespace xiangqi {

// Linux epoll + timerfd timing wheel for managing room step/total/disconnect
// timeouts without per-room threads or O(N) polling.
class TimingWheel final : public TimerScheduler {
 public:
  explicit TimingWheel(uint32_t tick_ms = 100, size_t wheel_size = 600);
  ~TimingWheel() override;

  TimingWheel(const TimingWheel&) = delete;
  TimingWheel& operator=(const TimingWheel&) = delete;

  // Initializes Linux epoll_create1 and timerfd_create descriptors.
  bool InitLinuxFds();
  void RunEventLoop();
  void Stop();

  TimerId ScheduleAfterMs(uint64_t delay_ms, Callback cb) override;
  bool Cancel(TimerId id) override;

 private:
  struct Task {
    TimerId id = 0;
    size_t rounds = 0;
    Callback cb;
  };

  void OnTick();

  uint32_t tick_ms_;
  size_t wheel_size_;
  size_t current_slot_ = 0;

  int epoll_fd_ = -1;
  int timer_fd_ = -1;
  std::atomic<bool> running_{false};

  std::mutex mu_;
  TimerId next_id_ = 1;
  std::vector<std::vector<Task>> slots_;
  std::unordered_map<TimerId, size_t> task_slot_index_;
};

}  // namespace xiangqi

#endif  // XIANGQI_COMMON_TIMING_WHEEL_H_
