#include "xiangqi/common/timing_wheel.h"

#if !defined(__linux__)
#error \
    "timing_wheel.cc targets Linux epoll + timerfd. Build battle_server on Linux or WSL."
#endif

#include <sys/epoll.h>
#include <sys/timerfd.h>
#include <unistd.h>

#include <algorithm>
#include <cstring>

namespace xiangqi {

TimingWheel::TimingWheel(uint32_t tick_ms, size_t wheel_size)
    : tick_ms_(tick_ms), wheel_size_(wheel_size), slots_(wheel_size) {}

TimingWheel::~TimingWheel() {
  Stop();
  if (timer_fd_ >= 0) ::close(timer_fd_);
  if (epoll_fd_ >= 0) ::close(epoll_fd_);
}

bool TimingWheel::InitLinuxFds() {
  epoll_fd_ = ::epoll_create1(EPOLL_CLOEXEC);
  if (epoll_fd_ < 0) return false;

  timer_fd_ = ::timerfd_create(CLOCK_MONOTONIC, TFD_NONBLOCK | TFD_CLOEXEC);
  if (timer_fd_ < 0) return false;

  itimerspec spec{};
  spec.it_interval.tv_sec = static_cast<time_t>(tick_ms_ / 1000);
  spec.it_interval.tv_nsec = static_cast<long>((tick_ms_ % 1000) * 1'000'000L);
  spec.it_value = spec.it_interval;

  if (::timerfd_settime(timer_fd_, 0, &spec, nullptr) < 0) {
    return false;
  }

  epoll_event ev{};
  ev.events = EPOLLIN;
  ev.data.fd = timer_fd_;
  return ::epoll_ctl(epoll_fd_, EPOLL_CTL_ADD, timer_fd_, &ev) == 0;
}

void TimingWheel::RunEventLoop() {
  running_.store(true);
  constexpr int kMaxEvents = 16;
  epoll_event events[kMaxEvents];

  while (running_.load()) {
    int n = ::epoll_wait(epoll_fd_, events, kMaxEvents, 200);
    if (n <= 0) continue;

    for (int i = 0; i < n; ++i) {
      if (events[i].data.fd == timer_fd_) {
        uint64_t expirations = 0;
        while (::read(timer_fd_, &expirations, sizeof(expirations)) > 0) {
          for (uint64_t t = 0; t < expirations; ++t) {
            OnTick();
          }
        }
      }
    }
  }
}

void TimingWheel::Stop() { running_.store(false); }

TimingWheel::TimerId TimingWheel::ScheduleAfterMs(uint64_t delay_ms,
                                                  Callback cb) {
  std::lock_guard<std::mutex> lock(mu_);
  const uint64_t ticks =
      std::max<uint64_t>(1, (delay_ms + tick_ms_ - 1) / tick_ms_);
  const size_t rounds = static_cast<size_t>((ticks - 1) / wheel_size_);
  const size_t target_slot = (current_slot_ + ticks) % wheel_size_;

  const TimerId id = next_id_++;
  slots_[target_slot].push_back(Task{id, rounds, std::move(cb)});
  task_slot_index_[id] = target_slot;
  return id;
}

bool TimingWheel::Cancel(TimerId id) {
  if (id == 0) return false;
  std::lock_guard<std::mutex> lock(mu_);
  auto it = task_slot_index_.find(id);
  if (it == task_slot_index_.end()) return false;

  auto& bucket = slots_[it->second];
  for (auto bit = bucket.begin(); bit != bucket.end(); ++bit) {
    if (bit->id == id) {
      bucket.erase(bit);
      break;
    }
  }
  task_slot_index_.erase(it);
  return true;
}

void TimingWheel::OnTick() {
  std::vector<Callback> due;
  {
    std::lock_guard<std::mutex> lock(mu_);
    current_slot_ = (current_slot_ + 1) % wheel_size_;
    auto& bucket = slots_[current_slot_];

    std::vector<Task> remaining;
    remaining.reserve(bucket.size());
    for (auto& task : bucket) {
      if (task.rounds == 0) {
        task_slot_index_.erase(task.id);
        due.push_back(std::move(task.cb));
      } else {
        --task.rounds;
        remaining.push_back(std::move(task));
      }
    }
    bucket.swap(remaining);
  }

  for (auto& cb : due) {
    if (cb) cb();
  }
}

}  // namespace xiangqi
