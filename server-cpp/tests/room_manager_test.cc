#include "xiangqi/battle/room_manager.h"

#include <algorithm>
#include <atomic>
#include <cassert>
#include <chrono>
#include <cstdint>
#include <iostream>
#include <map>
#include <thread>
#include <vector>

#include "xiangqi/common/std_timer_scheduler.h"
#include "xiangqi/common/timer_scheduler.h"

namespace {

using xiangqi::GameMode;
using xiangqi::GameOverInfo;
using xiangqi::GameOverReason;
using xiangqi::Move;
using xiangqi::PieceType;
using xiangqi::RoomConfig;
using xiangqi::RoomEvent;
using xiangqi::RoomManager;
using xiangqi::RoomPlayer;
using xiangqi::RoomState;
using xiangqi::Side;
using xiangqi::TimerScheduler;

// Deterministic virtual clock scheduler for unit-testing 30s/60s timeouts.
class MockTimerScheduler final : public TimerScheduler {
 public:
  TimerId ScheduleAfterMs(uint64_t delay_ms, Callback cb) override {
    const TimerId id = next_id_++;
    tasks_[id] = Task{now_ms_ + delay_ms, std::move(cb)};
    return id;
  }

  bool Cancel(TimerId id) override { return tasks_.erase(id) > 0; }

  void AdvanceMs(uint64_t delta_ms) {
    now_ms_ += delta_ms;
    while (true) {
      std::vector<Callback> due;
      for (auto it = tasks_.begin(); it != tasks_.end();) {
        if (it->second.fire_at_ms <= now_ms_) {
          due.push_back(std::move(it->second.cb));
          it = tasks_.erase(it);
        } else {
          ++it;
        }
      }
      if (due.empty()) break;
      for (auto& cb : due) {
        if (cb) cb();
      }
    }
  }

  size_t PendingCount() const { return tasks_.size(); }

 private:
  struct Task {
    uint64_t fire_at_ms = 0;
    Callback cb;
  };

  uint64_t now_ms_ = 0;
  TimerId next_id_ = 1;
  std::map<TimerId, Task> tasks_;
};

void TestWaitingJoinAndTurnPlay() {
  MockTimerScheduler scheduler;
  std::vector<RoomEvent> events;
  RoomManager mgr(&scheduler,
                  [&events](const RoomEvent& ev) { events.push_back(ev); });

  RoomPlayer red{.uid = 101, .nickname = "RedPlayer", .side = Side::kRed};
  RoomPlayer empty_black{.uid = 0, .nickname = "", .side = Side::kBlack};

  auto room =
      mgr.CreateRoom("room-1", "match-1", GameMode::kJieqi, red, empty_black);
  assert(room != nullptr);
  assert(mgr.ActiveRoomCount() == 1);
  assert(room->State() == RoomState::kWaiting);
  assert(scheduler.PendingCount() == 0);

  // 等待对手期间不能走子
  auto early = room->SubmitMove(101, Move{{6, 0}, {5, 0}});
  assert(!early.ok);

  // 黑方加入后切入 PLAYING 并挂接首步读秒定时器
  RoomPlayer black{.uid = 102, .nickname = "BlackPlayer", .side = Side::kBlack};
  std::string reason;
  assert(room->JoinPlayer(black, &reason));
  assert(room->State() == RoomState::kPlaying);
  assert(scheduler.PendingCount() == 1);
  assert(events.size() == 1 && events[0].type == RoomEvent::Type::kGameStarted);

  // 双方轮流合法落子（暗兵前进翻明）
  auto r1 = room->SubmitMove(101, Move{{6, 0}, {5, 0}});
  assert(r1.ok && r1.revealed);

  // 红方不可连走两步
  auto r_again = room->SubmitMove(101, Move{{6, 2}, {5, 2}});
  assert(!r_again.ok);

  // 黑方走子
  auto b1 = room->SubmitMove(102, Move{{3, 0}, {4, 0}});
  assert(b1.ok && b1.revealed);

  // 快照严格脱敏（剩余 28 枚暗子全部为 kHidden）
  auto view = room->FullSnapshotFor(101);
  assert(view.state == RoomState::kPlaying);
  assert(view.board.move_count == 2);
  int hidden = 0;
  for (const auto& p : view.board.pieces) {
    if (p.is_hidden) {
      assert(p.visible_type == PieceType::kHidden);
      ++hidden;
    }
  }
  assert(hidden == 28);
}

void TestResignFlow() {
  MockTimerScheduler scheduler;
  std::vector<RoomEvent> events;
  RoomManager mgr(&scheduler,
                  [&events](const RoomEvent& ev) { events.push_back(ev); });

  RoomPlayer red{.uid = 201, .nickname = "A", .side = Side::kRed};
  RoomPlayer black{.uid = 202, .nickname = "B", .side = Side::kBlack};
  auto room = mgr.CreateRoom("room-resign", "match-resign", GameMode::kJieqi,
                             red, black);
  assert(room->State() == RoomState::kPlaying);

  GameOverInfo info{};
  assert(room->Resign(201, &info));
  assert(room->State() == RoomState::kFinished);
  assert(info.winner == Side::kBlack);
  assert(info.reason == GameOverReason::kResign);
  assert(scheduler.PendingCount() == 0);
  assert(!events.empty() && events.back().type == RoomEvent::Type::kGameOver);
  assert(events.back().winner == Side::kBlack);
  assert(events.back().reason == GameOverReason::kResign);

  // 终局后禁止再次认输或走子
  assert(!room->Resign(202));
  assert(!room->SubmitMove(202, Move{{3, 0}, {4, 0}}).ok);
}

void TestStepTimeoutAndReset() {
  MockTimerScheduler scheduler;
  std::vector<RoomEvent> events;
  RoomManager mgr(&scheduler,
                  [&events](const RoomEvent& ev) { events.push_back(ev); });

  RoomPlayer red{.uid = 301, .nickname = "Red", .side = Side::kRed};
  RoomPlayer black{.uid = 302, .nickname = "Black", .side = Side::kBlack};
  RoomConfig cfg{.step_timeout_ms = 30'000,
                 .total_timeout_ms = 600'000,
                 .disconnect_timeout_ms = 60'000};
  auto room = mgr.CreateRoom("room-step", "match-step", GameMode::kJieqi, red,
                             black, cfg);

  // 经过 20s 红方走子，步时重新计 30s
  scheduler.AdvanceMs(20'000);
  assert(room->State() == RoomState::kPlaying);
  assert(room->SubmitMove(301, Move{{6, 4}, {5, 4}}).ok);

  // 再经过 20s（距离开局已 40s，但黑方才用 20s）不应判负
  scheduler.AdvanceMs(20'000);
  assert(room->State() == RoomState::kPlaying);

  // 再经过 10s（黑方用满 30s）触发步时超时，红方获胜
  scheduler.AdvanceMs(10'000);
  assert(room->State() == RoomState::kFinished);
  auto over = room->GetGameOverInfo();
  assert(over.winner == Side::kRed);
  assert(over.reason == GameOverReason::kStepTimeout);
  assert(events.back().type == RoomEvent::Type::kGameOver);
  assert(events.back().winner == Side::kRed);
  assert(events.back().reason == GameOverReason::kStepTimeout);
}

void TestDisconnectTimeoutAndReconnectCancel() {
  MockTimerScheduler scheduler;
  std::vector<RoomEvent> events;
  RoomManager mgr(&scheduler,
                  [&events](const RoomEvent& ev) { events.push_back(ev); });

  RoomPlayer red{.uid = 401, .nickname = "Red", .side = Side::kRed};
  RoomPlayer black{.uid = 402, .nickname = "Black", .side = Side::kBlack};
  // 设较长步时避免步时先触发（本测试总推进 30s + 40s + 60s = 130s）
  RoomConfig cfg{.step_timeout_ms = 200'000,
                 .total_timeout_ms = 600'000,
                 .disconnect_timeout_ms = 60'000};
  auto room =
      mgr.CreateRoom("room-dc", "match-dc", GameMode::kJieqi, red, black, cfg);

  // 黑方掉线 -> 30s 后重连 -> 取消掉线计时器
  assert(room->UpdatePresence(402, false));
  scheduler.AdvanceMs(30'000);
  assert(room->State() == RoomState::kPlaying);
  assert(room->UpdatePresence(402, true));

  // 再经过 40s（超过原 60s 阈值）仍正常进行
  scheduler.AdvanceMs(40'000);
  assert(room->State() == RoomState::kPlaying);

  // 红方掉线超过 60s -> 断线判负，黑方胜
  assert(room->UpdatePresence(401, false));
  scheduler.AdvanceMs(60'000);
  assert(room->State() == RoomState::kFinished);
  auto over = room->GetGameOverInfo();
  assert(over.winner == Side::kBlack);
  assert(over.reason == GameOverReason::kDisconnectTimeout);
  assert(events.back().reason == GameOverReason::kDisconnectTimeout);
}

void TestWeakPtrSafetyAfterRoomDestruction() {
  // 模拟一个不执行 Cancel 的调度器，专门验证房间销毁后残留定时器触发不会 UAF
  class NonCancellingScheduler final : public TimerScheduler {
   public:
    TimerId ScheduleAfterMs(uint64_t, Callback cb) override {
      cbs.push_back(std::move(cb));
      return next_id++;
    }
    bool Cancel(TimerId) override { return false; }
    void FireAll() {
      auto copy = std::move(cbs);
      cbs.clear();
      for (auto& cb : copy) {
        if (cb) cb();
      }
    }
    TimerId next_id = 1;
    std::vector<Callback> cbs;
  };

  NonCancellingScheduler scheduler;
  std::atomic<int> event_count{0};
  {
    RoomManager mgr(&scheduler, [&event_count](const RoomEvent& ev) {
      if (ev.type == RoomEvent::Type::kGameOver) {
        event_count.fetch_add(1);
      }
    });
    RoomPlayer red{.uid = 501, .nickname = "R", .side = Side::kRed};
    RoomPlayer black{.uid = 502, .nickname = "B", .side = Side::kBlack};
    auto room =
        mgr.CreateRoom("room-uaf", "match-uaf", GameMode::kJieqi, red, black);
    assert(room->UpdatePresence(501, false));
    mgr.RemoveRoom("room-uaf");
    room.reset();
  }
  // 此时 Room 已完全析构，触发所有残留回调必须安全无副作用
  scheduler.FireAll();
  assert(event_count.load() == 0);
}

void TestOfflineDuringWaitingArmsDisconnectTimerOnJoin() {
  MockTimerScheduler scheduler;
  std::vector<RoomEvent> events;
  RoomManager mgr(&scheduler,
                  [&events](const RoomEvent& ev) { events.push_back(ev); });

  RoomPlayer red{.uid = 451, .nickname = "Red", .side = Side::kRed};
  RoomPlayer empty_black{.uid = 0, .nickname = "", .side = Side::kBlack};
  RoomConfig cfg{.step_timeout_ms = 200'000,
                 .total_timeout_ms = 600'000,
                 .disconnect_timeout_ms = 60'000};
  auto room = mgr.CreateRoom("room-wait-dc", "match-wait-dc", GameMode::kJieqi,
                             red, empty_black, cfg);

  // 红方在 WAITING 阶段掉线
  assert(room->UpdatePresence(451, false));
  assert(scheduler.PendingCount() == 0);

  // 黑方加入切入 PLAYING 后，必须为已离线的红方补挂 60s 掉线计时器
  RoomPlayer black{.uid = 452, .nickname = "Black", .side = Side::kBlack};
  assert(room->JoinPlayer(black));
  assert(room->State() == RoomState::kPlaying);
  assert(scheduler.PendingCount() == 2);  // 步时定时器 + 红方掉线定时器

  scheduler.AdvanceMs(60'000);
  assert(room->State() == RoomState::kFinished);
  auto over = room->GetGameOverInfo();
  assert(over.winner == Side::kBlack);
  assert(over.reason == GameOverReason::kDisconnectTimeout);
}

void TestRealStdTimerScheduler() {
  // timed_out 必须先于 scheduler 声明，保证析构时 scheduler 先 join 工作线程
  std::atomic<bool> timed_out{false};
  xiangqi::StdTimerScheduler scheduler;
  RoomManager mgr(&scheduler, [&timed_out](const RoomEvent& ev) {
    if (ev.type == RoomEvent::Type::kGameOver &&
        ev.reason == GameOverReason::kStepTimeout) {
      timed_out.store(true);
    }
  });

  RoomPlayer red{.uid = 601, .nickname = "R", .side = Side::kRed};
  RoomPlayer black{.uid = 602, .nickname = "B", .side = Side::kBlack};
  RoomConfig cfg{.step_timeout_ms = 40,
                 .total_timeout_ms = 600'000,
                 .disconnect_timeout_ms = 60'000};
  auto room = mgr.CreateRoom("room-real", "match-real", GameMode::kJieqi, red,
                             black, cfg);

  for (int i = 0; i < 40 && !timed_out.load(); ++i) {
    std::this_thread::sleep_for(std::chrono::milliseconds(15));
  }
  assert(timed_out.load());
  assert(room->State() == RoomState::kFinished);
  assert(room->GetGameOverInfo().winner == Side::kBlack);
}

void TestStdTimerSchedulerReallocSafety() {
  // 回归测试：工作线程处于 wait_until 时，主线程高频投递并取消大量定时任务，
  // 强制 priority_queue 底层 vector 多次扩容，验证 ASan 下零 Heap-UAF。
  std::atomic<int> fired{0};
  {
    xiangqi::StdTimerScheduler scheduler;
    std::vector<TimerScheduler::TimerId> ids;
    ids.reserve(128);
    // 先投递一个长延迟任务让工作线程进入 wait_until
    ids.push_back(
        scheduler.ScheduleAfterMs(5'000, [&fired]() { fired.fetch_add(1); }));
    std::this_thread::sleep_for(std::chrono::milliseconds(5));

    // 高频插入强制底层 vector 多次扩容，随后取消长任务并触发短任务
    for (int i = 0; i < 100; ++i) {
      ids.push_back(
          scheduler.ScheduleAfterMs(4'000 + static_cast<uint64_t>(i * 10),
                                    [&fired]() { fired.fetch_add(1); }));
    }
    for (auto id : ids) {
      scheduler.Cancel(id);
    }
    scheduler.ScheduleAfterMs(15, [&fired]() { fired.fetch_add(1); });

    for (int i = 0; i < 40 && fired.load() == 0; ++i) {
      std::this_thread::sleep_for(std::chrono::milliseconds(10));
    }
    assert(fired.load() == 1);
  }
}

void TestUnlimitedTimeRoomNeverTimesOut() {
  MockTimerScheduler scheduler;
  std::vector<RoomEvent> events;
  RoomManager mgr(&scheduler,
                  [&events](const RoomEvent& ev) { events.push_back(ev); });

  RoomPlayer red{.uid = 701, .nickname = "Human", .side = Side::kRed};
  RoomPlayer black{
      .uid = -900701, .nickname = "AI", .side = Side::kBlack, .is_bot = true};
  RoomConfig cfg{.step_timeout_ms = 0,
                 .total_timeout_ms = 0,
                 .disconnect_timeout_ms = 60'000};
  auto room = mgr.CreateRoom("room-unlimited", "match-unlimited",
                             GameMode::kJieqi, red, black, cfg);
  assert(room->IsUnlimitedTime());
  assert(room->State() == RoomState::kPlaying);
  assert(scheduler.PendingCount() == 0);

  auto snap_before = room->FullSnapshotFor(701);
  assert(snap_before.red_player.step_left_ms == 0);
  assert(snap_before.red_player.total_left_ms == 0);
  assert(snap_before.black_player.step_left_ms == 0);
  assert(snap_before.black_player.total_left_ms == 0);

  // 推进虚拟时钟 10 分钟仍保持进行中且无步时/总局时定时器触发
  scheduler.AdvanceMs(600'000);
  assert(room->State() == RoomState::kPlaying);
  assert(scheduler.PendingCount() == 0);

  // 落子后依然保持不限时（步时/局时均为 0 且不挂步时定时器）
  auto r1 = room->SubmitMove(701, Move{{6, 0}, {5, 0}});
  assert(r1.ok);
  assert(scheduler.PendingCount() == 0);
  scheduler.AdvanceMs(600'000);
  assert(room->State() == RoomState::kPlaying);

  auto snap_after = room->FullSnapshotFor(701);
  assert(snap_after.red_player.step_left_ms == 0);
  assert(snap_after.red_player.total_left_ms == 0);
  assert(snap_after.black_player.step_left_ms == 0);
  assert(snap_after.black_player.total_left_ms == 0);
  assert(events.size() == 1 && events[0].type == RoomEvent::Type::kGameStarted);
}

}  // namespace

int main() {
  TestWaitingJoinAndTurnPlay();
  TestResignFlow();
  TestStepTimeoutAndReset();
  TestDisconnectTimeoutAndReconnectCancel();
  TestOfflineDuringWaitingArmsDisconnectTimerOnJoin();
  TestWeakPtrSafetyAfterRoomDestruction();
  TestRealStdTimerScheduler();
  TestStdTimerSchedulerReallocSafety();
  TestUnlimitedTimeRoomNeverTimesOut();

  std::cout << "[PASS] room_manager_test: all 9 state-machine & timer tests "
               "passed!\n";
  return 0;
}
