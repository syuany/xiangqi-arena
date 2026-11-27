#pragma once

#include <atomic>
#include <cstdint>
#include <functional>
#include <mutex>
#include <unordered_map>
#include <vector>

#include "xiangqi/common/timer_scheduler.hpp"

namespace xiangqi {

// Linux epoll + timerfd 驱动的轻量级时间轮，用于高效管理海量房间的：
//   - 每步 30s 读秒超时
//   - 10min 总局时耗尽
//   - 掉线 60s 判负
class TimingWheel final : public ITimerScheduler {
 public:
  explicit TimingWheel(uint32_t tick_ms = 100, size_t wheel_size = 600);
  ~TimingWheel() override;

  TimingWheel(const TimingWheel&) = delete;
  TimingWheel& operator=(const TimingWheel&) = delete;

  // 创建 Linux epoll_create1 + timerfd_create 并进入事件循环（通常运行在独立线程）
  bool InitLinuxFds();
  void RunEventLoop();
  void Stop();

  // 投递一次性延时任务，返回可用于取消的 TimerId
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

} // namespace xiangqi
