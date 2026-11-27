#include "xiangqi/common/std_timer_scheduler.h"

#include <utility>

namespace xiangqi {

StdTimerScheduler::StdTimerScheduler()
    : worker_(&StdTimerScheduler::RunLoop, this) {}

StdTimerScheduler::~StdTimerScheduler() { Stop(); }

TimerScheduler::TimerId StdTimerScheduler::ScheduleAfterMs(uint64_t delay_ms,
                                                           Callback cb) {
  std::lock_guard<std::mutex> lock(mu_);
  if (stopped_) return 0;

  const TimerId id = next_id_++;
  const auto deadline = Clock::now() + std::chrono::milliseconds(delay_ms);
  heap_.push(Entry{deadline, id, std::move(cb)});
  active_ids_.insert(id);
  cv_.notify_one();
  return id;
}

bool StdTimerScheduler::Cancel(TimerId id) {
  if (id == 0) return false;
  std::lock_guard<std::mutex> lock(mu_);
  return active_ids_.erase(id) > 0;
}

void StdTimerScheduler::Stop() {
  {
    std::lock_guard<std::mutex> lock(mu_);
    if (stopped_) return;
    stopped_ = true;
    active_ids_.clear();
    cv_.notify_all();
  }
  if (worker_.joinable()) {
    worker_.join();
  }
}

void StdTimerScheduler::RunLoop() {
  while (true) {
    std::vector<Callback> due;
    {
      std::unique_lock<std::mutex> lock(mu_);
      while (!stopped_) {
        // 清理堆顶已被取消的任务
        while (!heap_.empty() &&
               active_ids_.find(heap_.top().id) == active_ids_.end()) {
          heap_.pop();
        }
        if (heap_.empty()) {
          cv_.wait(lock, [this]() { return stopped_ || !heap_.empty(); });
          continue;
        }
        const auto now = Clock::now();
        const auto next_deadline = heap_.top().deadline;
        if (next_deadline <= now) {
          break;
        }
        cv_.wait_until(lock, next_deadline);
      }

      if (stopped_) break;

      const auto now = Clock::now();
      while (!heap_.empty() && heap_.top().deadline <= now) {
        Entry entry = std::move(const_cast<Entry&>(heap_.top()));
        heap_.pop();
        if (active_ids_.erase(entry.id) > 0 && entry.cb) {
          due.push_back(std::move(entry.cb));
        }
      }
    }

    for (auto& cb : due) {
      cb();
    }
  }
}

}  // namespace xiangqi
