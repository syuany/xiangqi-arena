#pragma once

#include <cstdint>
#include <functional>

namespace xiangqi {

// 轻量定时器调度抽象接口：
// - Linux 生产环境由 epoll + timerfd 驱动的 TimingWheel 实现；
// - 跨平台单元测试可使用确定性 Mock 调度器；
// - Windows / 跨平台桥接模式由 StdTimerScheduler 实现。
class ITimerScheduler {
 public:
  using TimerId = uint64_t;
  using Callback = std::function<void()>;

  virtual ~ITimerScheduler() = default;

  // 投递一次性延时任务，返回可用于取消的非 0 TimerId
  virtual TimerId ScheduleAfterMs(uint64_t delay_ms, Callback cb) = 0;

  // 取消已投递的定时任务；若任务不存在或已触发返回 false
  virtual bool Cancel(TimerId id) = 0;
};

} // namespace xiangqi
