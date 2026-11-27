#include "xiangqi/battle/room_manager.h"

#include <gtest/gtest.h>

#include <atomic>
#include <chrono>
#include <cstdint>
#include <map>
#include <string>
#include <thread>
#include <utility>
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

TEST(RoomManagerTest, WaitingJoinAndTurnPlay) {
  MockTimerScheduler scheduler;
  std::vector<RoomEvent> events;
  RoomManager mgr(&scheduler,
                  [&events](const RoomEvent& ev) { events.push_back(ev); });

  RoomPlayer red{.uid = 101, .nickname = "RedPlayer", .side = Side::kRed};
  RoomPlayer empty_black{.uid = 0, .nickname = "", .side = Side::kBlack};

  auto room =
      mgr.CreateRoom("room-1", "match-1", GameMode::kJieqi, red, empty_black);
  ASSERT_NE(room, nullptr);
  EXPECT_EQ(mgr.ActiveRoomCount(), 1U);
  EXPECT_EQ(room->State(), RoomState::kWaiting);
  EXPECT_EQ(scheduler.PendingCount(), 0U);

  // 等待对手期间不能走子
  auto early = room->SubmitMove(101, Move{{6, 0}, {5, 0}});
  EXPECT_FALSE(early.ok);

  // 黑方加入后切入 PLAYING 并挂接首步读秒定时器
  RoomPlayer black{.uid = 102, .nickname = "BlackPlayer", .side = Side::kBlack};
  std::string reason;
  ASSERT_TRUE(room->JoinPlayer(black, &reason));
  EXPECT_EQ(room->State(), RoomState::kPlaying);
  EXPECT_EQ(scheduler.PendingCount(), 1U);
  ASSERT_EQ(events.size(), 1U);
  EXPECT_EQ(events[0].type, RoomEvent::Type::kGameStarted);

  // 双方轮流合法落子（暗兵前进翻明）
  auto r1 = room->SubmitMove(101, Move{{6, 0}, {5, 0}});
  ASSERT_TRUE(r1.ok);
  EXPECT_TRUE(r1.revealed);

  // 红方不可连走两步
  auto r_again = room->SubmitMove(101, Move{{6, 2}, {5, 2}});
  EXPECT_FALSE(r_again.ok);

  // 黑方走子
  auto b1 = room->SubmitMove(102, Move{{3, 0}, {4, 0}});
  ASSERT_TRUE(b1.ok);
  EXPECT_TRUE(b1.revealed);

  // 快照严格脱敏（剩余 28 枚暗子全部为 kHidden）
  auto view = room->FullSnapshotFor(101);
  EXPECT_EQ(view.state, RoomState::kPlaying);
  EXPECT_EQ(view.board.move_count, 2);
  int hidden = 0;
  for (const auto& p : view.board.pieces) {
    if (p.is_hidden) {
      EXPECT_EQ(p.visible_type, PieceType::kHidden);
      ++hidden;
    }
  }
  EXPECT_EQ(hidden, 28);
}

TEST(RoomManagerTest, ResignFlow) {
  MockTimerScheduler scheduler;
  std::vector<RoomEvent> events;
  RoomManager mgr(&scheduler,
                  [&events](const RoomEvent& ev) { events.push_back(ev); });

  RoomPlayer red{.uid = 201, .nickname = "A", .side = Side::kRed};
  RoomPlayer black{.uid = 202, .nickname = "B", .side = Side::kBlack};
  auto room = mgr.CreateRoom("room-resign", "match-resign", GameMode::kJieqi,
                             red, black);
  ASSERT_NE(room, nullptr);
  EXPECT_EQ(room->State(), RoomState::kPlaying);

  GameOverInfo info{};
  ASSERT_TRUE(room->Resign(201, &info));
  EXPECT_EQ(room->State(), RoomState::kFinished);
  EXPECT_EQ(info.winner, Side::kBlack);
  EXPECT_EQ(info.reason, GameOverReason::kResign);
  EXPECT_EQ(scheduler.PendingCount(), 0U);
  ASSERT_FALSE(events.empty());
  EXPECT_EQ(events.back().type, RoomEvent::Type::kGameOver);
  EXPECT_EQ(events.back().winner, Side::kBlack);
  EXPECT_EQ(events.back().reason, GameOverReason::kResign);

  // 终局后禁止再次认输或走子
  EXPECT_FALSE(room->Resign(202));
  EXPECT_FALSE(room->SubmitMove(202, Move{{3, 0}, {4, 0}}).ok);
}

TEST(RoomManagerTest, StepTimeoutAndReset) {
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
  ASSERT_NE(room, nullptr);

  // 经过 20s 红方走子，步时重新计 30s
  scheduler.AdvanceMs(20'000);
  EXPECT_EQ(room->State(), RoomState::kPlaying);
  ASSERT_TRUE(room->SubmitMove(301, Move{{6, 4}, {5, 4}}).ok);

  // 再经过 20s（距离开局已 40s，但黑方才用 20s）不应判负
  scheduler.AdvanceMs(20'000);
  EXPECT_EQ(room->State(), RoomState::kPlaying);

  // 再经过 10s（黑方用满 30s）触发步时超时，红方获胜
  scheduler.AdvanceMs(10'000);
  EXPECT_EQ(room->State(), RoomState::kFinished);
  auto over = room->GetGameOverInfo();
  EXPECT_EQ(over.winner, Side::kRed);
  EXPECT_EQ(over.reason, GameOverReason::kStepTimeout);
  ASSERT_FALSE(events.empty());
  EXPECT_EQ(events.back().type, RoomEvent::Type::kGameOver);
  EXPECT_EQ(events.back().winner, Side::kRed);
  EXPECT_EQ(events.back().reason, GameOverReason::kStepTimeout);
}

TEST(RoomManagerTest, DisconnectTimeoutAndReconnectCancel) {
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
  ASSERT_NE(room, nullptr);

  // 黑方掉线 -> 30s 后重连 -> 取消掉线计时器
  ASSERT_TRUE(room->UpdatePresence(402, false));
  scheduler.AdvanceMs(30'000);
  EXPECT_EQ(room->State(), RoomState::kPlaying);
  ASSERT_TRUE(room->UpdatePresence(402, true));

  // 再经过 40s（超过原 60s 阈值）仍正常进行
  scheduler.AdvanceMs(40'000);
  EXPECT_EQ(room->State(), RoomState::kPlaying);

  // 红方掉线超过 60s -> 断线判负，黑方胜
  ASSERT_TRUE(room->UpdatePresence(401, false));
  scheduler.AdvanceMs(60'000);
  EXPECT_EQ(room->State(), RoomState::kFinished);
  auto over = room->GetGameOverInfo();
  EXPECT_EQ(over.winner, Side::kBlack);
  EXPECT_EQ(over.reason, GameOverReason::kDisconnectTimeout);
  ASSERT_FALSE(events.empty());
  EXPECT_EQ(events.back().reason, GameOverReason::kDisconnectTimeout);
}

TEST(RoomManagerTest, WeakPtrSafetyAfterRoomDestruction) {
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
    ASSERT_NE(room, nullptr);
    ASSERT_TRUE(room->UpdatePresence(501, false));
    mgr.RemoveRoom("room-uaf");
    room.reset();
  }
  // 此时 Room 已完全析构，触发所有残留回调必须安全无副作用
  scheduler.FireAll();
  EXPECT_EQ(event_count.load(), 0);
}

TEST(RoomManagerTest, OfflineDuringWaitingArmsDisconnectTimerOnJoin) {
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
  ASSERT_NE(room, nullptr);

  // 红方在 WAITING 阶段掉线
  ASSERT_TRUE(room->UpdatePresence(451, false));
  EXPECT_EQ(scheduler.PendingCount(), 0U);

  // 黑方加入切入 PLAYING 后，必须为已离线的红方补挂 60s 掉线计时器
  RoomPlayer black{.uid = 452, .nickname = "Black", .side = Side::kBlack};
  ASSERT_TRUE(room->JoinPlayer(black));
  EXPECT_EQ(room->State(), RoomState::kPlaying);
  EXPECT_EQ(scheduler.PendingCount(), 2U);  // 步时定时器 + 红方掉线定时器

  scheduler.AdvanceMs(60'000);
  EXPECT_EQ(room->State(), RoomState::kFinished);
  auto over = room->GetGameOverInfo();
  EXPECT_EQ(over.winner, Side::kBlack);
  EXPECT_EQ(over.reason, GameOverReason::kDisconnectTimeout);
}

TEST(RoomManagerTest, RealStdTimerScheduler) {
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
  ASSERT_NE(room, nullptr);

  for (int i = 0; i < 40 && !timed_out.load(); ++i) {
    std::this_thread::sleep_for(std::chrono::milliseconds(15));
  }
  EXPECT_TRUE(timed_out.load());
  EXPECT_EQ(room->State(), RoomState::kFinished);
  EXPECT_EQ(room->GetGameOverInfo().winner, Side::kBlack);
}

TEST(RoomManagerTest, StdTimerSchedulerReallocSafety) {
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
    EXPECT_EQ(fired.load(), 1);
  }
}

TEST(RoomManagerTest, UnlimitedTimeRoomNeverTimesOut) {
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
  ASSERT_NE(room, nullptr);
  EXPECT_TRUE(room->IsUnlimitedTime());
  EXPECT_EQ(room->State(), RoomState::kPlaying);
  EXPECT_EQ(scheduler.PendingCount(), 0U);

  auto snap_before = room->FullSnapshotFor(701);
  EXPECT_EQ(snap_before.red_player.step_left_ms, 0);
  EXPECT_EQ(snap_before.red_player.total_left_ms, 0);
  EXPECT_EQ(snap_before.black_player.step_left_ms, 0);
  EXPECT_EQ(snap_before.black_player.total_left_ms, 0);

  // 推进虚拟时钟 10 分钟仍保持进行中且无步时/总局时定时器触发
  scheduler.AdvanceMs(600'000);
  EXPECT_EQ(room->State(), RoomState::kPlaying);
  EXPECT_EQ(scheduler.PendingCount(), 0U);

  // 落子后依然保持不限时（步时/局时均为 0 且不挂步时定时器）
  auto r1 = room->SubmitMove(701, Move{{6, 0}, {5, 0}});
  ASSERT_TRUE(r1.ok);
  EXPECT_EQ(scheduler.PendingCount(), 0U);
  scheduler.AdvanceMs(600'000);
  EXPECT_EQ(room->State(), RoomState::kPlaying);

  auto snap_after = room->FullSnapshotFor(701);
  EXPECT_EQ(snap_after.red_player.step_left_ms, 0);
  EXPECT_EQ(snap_after.red_player.total_left_ms, 0);
  EXPECT_EQ(snap_after.black_player.step_left_ms, 0);
  EXPECT_EQ(snap_after.black_player.total_left_ms, 0);
  ASSERT_EQ(events.size(), 1U);
  EXPECT_EQ(events[0].type, RoomEvent::Type::kGameStarted);
}

TEST(RoomManagerTest, UndoMovesRestoresBoardAndResetsClock) {
  MockTimerScheduler scheduler;
  std::vector<RoomEvent> events;
  RoomManager mgr(&scheduler,
                  [&events](const RoomEvent& ev) { events.push_back(ev); });

  RoomPlayer red{.uid = 801, .nickname = "Red", .side = Side::kRed};
  RoomPlayer black{.uid = 802, .nickname = "Black", .side = Side::kBlack};
  RoomConfig cfg{.step_timeout_ms = 30'000,
                 .total_timeout_ms = 600'000,
                 .disconnect_timeout_ms = 60'000};
  auto room = mgr.CreateRoom("room-undo", "match-undo", GameMode::kJieqi, red,
                             black, cfg);
  ASSERT_NE(room, nullptr);

  std::string reason;
  EXPECT_FALSE(room->UndoMoves(1, &reason));
  EXPECT_FALSE(reason.empty());

  ASSERT_TRUE(room->SubmitMove(801, Move{{6, 0}, {5, 0}}).ok);
  ASSERT_TRUE(room->SubmitMove(802, Move{{3, 0}, {4, 0}}).ok);
  EXPECT_EQ(room->FullSnapshotFor(801).board.move_count, 2);

  // 经过 20s 后悔棋 2 步：恢复 30 枚暗子、步数归零、步时重新计满 30s
  scheduler.AdvanceMs(20'000);
  ASSERT_TRUE(room->UndoMoves(2, &reason));
  auto snap = room->FullSnapshotFor(801);
  EXPECT_EQ(snap.board.move_count, 0);
  EXPECT_EQ(snap.board.current_turn, Side::kRed);
  int hidden = 0;
  for (const auto& p : snap.board.pieces) {
    if (p.is_hidden) {
      EXPECT_EQ(p.visible_type, PieceType::kHidden);
      ++hidden;
    }
  }
  EXPECT_EQ(hidden, 30);

  // 悔棋后重新计时 30s：推进 20s 仍未超时，再推进 10s 触发步时判负
  scheduler.AdvanceMs(20'000);
  EXPECT_EQ(room->State(), RoomState::kPlaying);
  scheduler.AdvanceMs(10'000);
  EXPECT_EQ(room->State(), RoomState::kFinished);
  EXPECT_FALSE(room->UndoMoves(1, &reason));

  // 无限时模式：仅走 1 步时请求撤 2 步按实际可撤步数撤回 1 步，且不挂定时器
  RoomConfig unlimited_cfg{.step_timeout_ms = 0,
                           .total_timeout_ms = 0,
                           .disconnect_timeout_ms = 60'000};
  auto pve = mgr.CreateRoom("room-undo-pve", "match-undo-pve", GameMode::kJieqi,
                            red, black, unlimited_cfg);
  ASSERT_TRUE(pve->SubmitMove(801, Move{{6, 2}, {5, 2}}).ok);
  EXPECT_EQ(scheduler.PendingCount(), 0U);
  ASSERT_TRUE(pve->UndoMoves(2, &reason));
  EXPECT_EQ(pve->FullSnapshotFor(801).board.move_count, 0);
  EXPECT_EQ(pve->FullSnapshotFor(801).board.current_turn, Side::kRed);
  EXPECT_EQ(scheduler.PendingCount(), 0U);
}

}  // namespace
