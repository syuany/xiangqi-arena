#include "xiangqi/engine/jieqi_logic.h"

#include <gtest/gtest.h>

#include <string>
#include <vector>

namespace {

using xiangqi::GameOverReason;
using xiangqi::JieqiLogic;
using xiangqi::Move;
using xiangqi::PieceType;
using xiangqi::Position;
using xiangqi::Side;

TEST(JieqiLogicTest, InitialBoardAndFogOfWar) {
  JieqiLogic logic;
  auto snap = logic.BuildSnapshot(Side::kRed);

  ASSERT_EQ(snap.pieces.size(), 32U);
  EXPECT_EQ(snap.current_turn, Side::kRed);
  EXPECT_EQ(snap.move_count, 0);

  int hidden_count = 0;
  int general_count = 0;
  for (const auto& p : snap.pieces) {
    if (p.is_hidden) {
      EXPECT_EQ(p.visible_type, PieceType::kHidden);
      ++hidden_count;
    } else {
      EXPECT_EQ(p.visible_type, PieceType::kGeneral);
      ++general_count;
    }
  }
  EXPECT_EQ(hidden_count, 30);
  EXPECT_EQ(general_count, 2);

  // 非当前回合玩家禁止走子
  std::string reason;
  EXPECT_FALSE(logic.ValidateMove(Side::kBlack, Move{{3, 0}, {4, 0}}, &reason));

  // 红方暗兵向前一步翻明
  auto res = logic.ApplyMove(Side::kRed, Move{{6, 0}, {5, 0}});
  ASSERT_TRUE(res.ok);
  EXPECT_TRUE(res.revealed);
  EXPECT_NE(res.revealed_piece, PieceType::kHidden);
  EXPECT_NE(res.revealed_piece, PieceType::kNone);
  EXPECT_EQ(logic.CurrentTurn(), Side::kBlack);

  // 快照中该枚棋子变为明子，其余 29 枚仍严格脱敏为 kHidden
  auto snap2 = logic.BuildSnapshot(Side::kBlack);
  int hidden2 = 0;
  bool found_revealed = false;
  for (const auto& p : snap2.pieces) {
    if (p.pos == Position{5, 0}) {
      EXPECT_FALSE(p.is_hidden);
      EXPECT_EQ(p.visible_type, res.revealed_piece);
      found_revealed = true;
    } else if (p.is_hidden) {
      EXPECT_EQ(p.visible_type, PieceType::kHidden);
      ++hidden2;
    }
  }
  EXPECT_TRUE(found_revealed);
  EXPECT_EQ(hidden2, 29);
}

TEST(JieqiLogicTest, HiddenRevealAndSwitchToRealType) {
  JieqiLogic logic;
  // 在红兵初位 (6,0) 放一枚真实身份为车的暗子；在 (5,2)
  // 放一枚黑暗子（真实为马）
  logic.LoadCustomBoard(
      {
          {.side = Side::kRed, .real_type = PieceType::kGeneral, .pos = {9, 4}},
          {.side = Side::kBlack,
           .real_type = PieceType::kGeneral,
           .pos = {0, 3}},
          {.side = Side::kRed,
           .real_type = PieceType::kChariot,
           .initial_slot_type = PieceType::kSoldier,
           .is_hidden = true,
           .pos = {6, 0}},
          {.side = Side::kBlack,
           .real_type = PieceType::kHorse,
           .initial_slot_type = PieceType::kSoldier,
           .is_hidden = true,
           .pos = {5, 2}},
          {.side = Side::kBlack,
           .real_type = PieceType::kCannon,
           .initial_slot_type = PieceType::kSoldier,
           .is_hidden = true,
           .pos = {3, 4}},
      },
      Side::kRed);

  // 未翻开前按初位(兵)校验：不能像车一样直冲 3 格，也不能横走
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{6, 0}, {3, 0}}));
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{6, 0}, {6, 1}}));

  // 按兵初位前进一步并翻明为车
  auto r1 = logic.ApplyMove(Side::kRed, Move{{6, 0}, {5, 0}});
  ASSERT_TRUE(r1.ok);
  EXPECT_TRUE(r1.revealed);
  EXPECT_EQ(r1.revealed_piece, PieceType::kChariot);

  // 黑将走一步
  auto b1 = logic.ApplyMove(Side::kBlack, Move{{0, 3}, {1, 3}});
  ASSERT_TRUE(b1.ok);

  // 翻明后按真实身份(车)走子，吃掉 (5,2) 黑暗子：吃子栏展示真实子力并标记暗吃
  auto r2 = logic.ApplyMove(Side::kRed, Move{{5, 0}, {5, 2}});
  ASSERT_TRUE(r2.ok);
  EXPECT_FALSE(r2.revealed);
  EXPECT_TRUE(r2.captured);
  EXPECT_EQ(r2.captured_piece, PieceType::kHorse);
  EXPECT_TRUE(r2.captured_was_hidden);

  // 棋盘上其余未吃暗子仍 100% 严格保密为
  // kHidden，吃子栏同步记录真实子力与暗吃标志
  auto snap = logic.BuildSnapshot(Side::kRed);
  ASSERT_EQ(snap.red_captured.size(), 1U);
  ASSERT_EQ(snap.red_captured_hidden.size(), 1U);
  EXPECT_EQ(snap.red_captured[0], PieceType::kHorse);
  EXPECT_TRUE(snap.red_captured_hidden[0]);

  bool found_remaining_hidden = false;
  for (const auto& p : snap.pieces) {
    if (p.pos == Position{3, 4}) {
      EXPECT_TRUE(p.is_hidden);
      EXPECT_EQ(p.visible_type, PieceType::kHidden);
      found_remaining_hidden = true;
    }
  }
  EXPECT_TRUE(found_remaining_hidden);
}

TEST(JieqiLogicTest, GeneralAndFlyingGeneral) {
  JieqiLogic logic;
  logic.LoadCustomBoard(
      {
          {.side = Side::kRed, .real_type = PieceType::kGeneral, .pos = {9, 4}},
          {.side = Side::kBlack,
           .real_type = PieceType::kGeneral,
           .pos = {0, 4}},
          {.side = Side::kRed, .real_type = PieceType::kChariot, .pos = {5, 4}},
      },
      Side::kRed);

  // 帅不能出九宫、不能斜走
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{9, 4}, {8, 3}}));

  // 移走中间阻挡的车会导致将帅对面，必须被拦截
  std::string reason;
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{5, 4}, {5, 3}}, &reason));

  // 帅平移到 (9,3) 离开中路合法
  ASSERT_TRUE(logic.ApplyMove(Side::kRed, Move{{9, 4}, {9, 3}}).ok);

  // 黑将平移到 (0,3) 将与红帅 (9,3) 直接对面，必须被拦截
  EXPECT_FALSE(logic.ValidateMove(Side::kBlack, Move{{0, 4}, {0, 3}}));
  // 黑将移到 (0,5) 合法
  ASSERT_TRUE(logic.ApplyMove(Side::kBlack, Move{{0, 4}, {0, 5}}).ok);

  // 红帅移到 (9,2) 出九宫必须被拦截
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{9, 3}, {9, 2}}));
}

TEST(JieqiLogicTest, AdvisorHiddenVsRevealed) {
  JieqiLogic logic;
  logic.LoadCustomBoard(
      {
          {.side = Side::kRed, .real_type = PieceType::kGeneral, .pos = {9, 4}},
          {.side = Side::kBlack,
           .real_type = PieceType::kGeneral,
           .pos = {0, 3}},
          // 红暗仕在原位 (9,3)，真实身份也是仕
          {.side = Side::kRed,
           .real_type = PieceType::kAdvisor,
           .initial_slot_type = PieceType::kAdvisor,
           .is_hidden = true,
           .pos = {9, 3}},
          // 红明仕已在河界 (5,3)
          {.side = Side::kRed,
           .real_type = PieceType::kAdvisor,
           .is_hidden = false,
           .pos = {5, 3}},
      },
      Side::kRed);

  // 暗仕按原位九宫斜走：不能走出九宫到 (8,2)
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{9, 3}, {8, 2}}));
  // 暗仕斜走到九宫内 (8,4) 合法
  EXPECT_TRUE(logic.ValidateMove(Side::kRed, Move{{9, 3}, {8, 4}}));

  // 明仕允许出九宫并过河：(5,3) -> (4,2) 合法
  EXPECT_TRUE(logic.ApplyMove(Side::kRed, Move{{5, 3}, {4, 2}}).ok);
}

TEST(JieqiLogicTest, ElephantEyeAndRiverRules) {
  JieqiLogic logic;
  logic.LoadCustomBoard(
      {
          {.side = Side::kRed, .real_type = PieceType::kGeneral, .pos = {9, 4}},
          {.side = Side::kBlack,
           .real_type = PieceType::kGeneral,
           .pos = {0, 3}},
          // 暗相置于 (5,2)（自定义测过河拦截）
          {.side = Side::kRed,
           .real_type = PieceType::kElephant,
           .initial_slot_type = PieceType::kElephant,
           .is_hidden = true,
           .pos = {5, 2}},
          // 明相置于 (5,6)，象眼 (4,5) 被红兵塞住，(4,7) 空畅
          {.side = Side::kRed,
           .real_type = PieceType::kElephant,
           .is_hidden = false,
           .pos = {5, 6}},
          {.side = Side::kRed, .real_type = PieceType::kSoldier, .pos = {4, 5}},
      },
      Side::kRed);

  // 暗相不允许过河到 (3,0)
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{5, 2}, {3, 0}}));
  // 暗相在己方半场 (5,2)->(7,0) 合法
  EXPECT_TRUE(logic.ValidateMove(Side::kRed, Move{{5, 2}, {7, 0}}));

  // 明相往 (3,4) 象眼 (4,5) 被塞住，非法
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{5, 6}, {3, 4}}));
  // 明相往 (3,8) 过河且象眼 (4,7) 无阻，合法！
  EXPECT_TRUE(logic.ApplyMove(Side::kRed, Move{{5, 6}, {3, 8}}).ok);
}

TEST(JieqiLogicTest, HorseLegAndChariotAndCannon) {
  JieqiLogic logic;
  logic.LoadCustomBoard(
      {
          {.side = Side::kRed, .real_type = PieceType::kGeneral, .pos = {9, 4}},
          {.side = Side::kBlack,
           .real_type = PieceType::kGeneral,
           .pos = {0, 3}},
          {.side = Side::kRed, .real_type = PieceType::kHorse, .pos = {5, 4}},
          {.side = Side::kRed,
           .real_type = PieceType::kSoldier,
           .pos = {4, 4}},  // 蹩住上方马腿
          {.side = Side::kRed,
           .real_type = PieceType::kSoldier,
           .pos = {5, 5}},  // 蹩住右方马腿
          {.side = Side::kRed, .real_type = PieceType::kChariot, .pos = {8, 0}},
          {.side = Side::kRed, .real_type = PieceType::kCannon, .pos = {7, 1}},
          {.side = Side::kBlack,
           .real_type = PieceType::kSoldier,
           .pos = {5, 1}},  // 炮架1
          {.side = Side::kBlack,
           .real_type = PieceType::kSoldier,
           .pos = {3, 1}},  // 目标1
          {.side = Side::kBlack,
           .real_type = PieceType::kSoldier,
           .pos = {1, 1}},  // 隔两子目标
      },
      Side::kRed);

  // 马腿被蹩：向上日字 (3,3)/(3,5) 与向右日字 (4,6)/(6,6) 均非法
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{5, 4}, {3, 3}}));
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{5, 4}, {3, 5}}));
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{5, 4}, {4, 6}}));
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{5, 4}, {6, 6}}));
  // 向左与向下无蹩马腿：合法
  EXPECT_TRUE(logic.ValidateMove(Side::kRed, Move{{5, 4}, {7, 3}}));
  EXPECT_TRUE(logic.ValidateMove(Side::kRed, Move{{5, 4}, {4, 2}}));

  // 车：直线无阻合法，斜线非法
  EXPECT_TRUE(logic.ValidateMove(Side::kRed, Move{{8, 0}, {1, 0}}));
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{8, 0}, {7, 1}}));

  // 炮：平走无阻合法，平走越子非法
  EXPECT_TRUE(logic.ValidateMove(Side::kRed, Move{{7, 1}, {6, 1}}));
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{7, 1}, {4, 1}}));
  // 炮：吃子需恰好隔一炮架
  EXPECT_FALSE(
      logic.ValidateMove(Side::kRed, Move{{7, 1}, {5, 1}}));  // 0 炮架不可吃
  EXPECT_TRUE(
      logic.ValidateMove(Side::kRed, Move{{7, 1}, {3, 1}}));  // 1 炮架可吃
  EXPECT_FALSE(
      logic.ValidateMove(Side::kRed, Move{{7, 1}, {1, 1}}));  // 2 炮架不可吃
}

TEST(JieqiLogicTest, SoldierRules) {
  JieqiLogic logic;
  logic.LoadCustomBoard(
      {
          {.side = Side::kRed, .real_type = PieceType::kGeneral, .pos = {9, 4}},
          {.side = Side::kBlack,
           .real_type = PieceType::kGeneral,
           .pos = {0, 3}},
          {.side = Side::kRed,
           .real_type = PieceType::kSoldier,
           .pos = {6, 2}},  // 未过河红兵
          {.side = Side::kRed,
           .real_type = PieceType::kSoldier,
           .pos = {4, 6}},  // 已过河红兵
          {.side = Side::kBlack,
           .real_type = PieceType::kSoldier,
           .pos = {3, 2}},  // 未过河黑卒
          {.side = Side::kBlack,
           .real_type = PieceType::kSoldier,
           .pos = {5, 6}},  // 已过河黑卒
      },
      Side::kRed);

  // 未过河红兵只能前进
  EXPECT_TRUE(logic.ValidateMove(Side::kRed, Move{{6, 2}, {5, 2}}));
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{6, 2}, {6, 3}}));
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{6, 2}, {7, 2}}));

  // 已过河红兵可前可左右不可退
  EXPECT_TRUE(logic.ValidateMove(Side::kRed, Move{{4, 6}, {3, 6}}));
  EXPECT_TRUE(logic.ValidateMove(Side::kRed, Move{{4, 6}, {4, 5}}));
  EXPECT_TRUE(logic.ValidateMove(Side::kRed, Move{{4, 6}, {4, 7}}));
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{4, 6}, {5, 6}}));

  ASSERT_TRUE(logic.ApplyMove(Side::kRed, Move{{4, 6}, {4, 5}}).ok);

  // 黑卒规则对称校验
  EXPECT_TRUE(logic.ValidateMove(Side::kBlack, Move{{3, 2}, {4, 2}}));
  EXPECT_FALSE(logic.ValidateMove(Side::kBlack, Move{{3, 2}, {3, 3}}));
  EXPECT_FALSE(logic.ValidateMove(Side::kBlack, Move{{3, 2}, {2, 2}}));
  EXPECT_TRUE(logic.ValidateMove(Side::kBlack, Move{{5, 6}, {6, 6}}));
  EXPECT_TRUE(logic.ValidateMove(Side::kBlack, Move{{5, 6}, {5, 7}}));
  EXPECT_FALSE(logic.ValidateMove(Side::kBlack, Move{{5, 6}, {4, 6}}));
}

TEST(JieqiLogicTest, SelfCheckRejection) {
  JieqiLogic logic;
  // 黑车在 (2,4) 牵制红车 (5,4)，红帅在 (9,4)
  logic.LoadCustomBoard(
      {
          {.side = Side::kRed, .real_type = PieceType::kGeneral, .pos = {9, 4}},
          {.side = Side::kBlack,
           .real_type = PieceType::kGeneral,
           .pos = {0, 3}},
          {.side = Side::kRed, .real_type = PieceType::kChariot, .pos = {5, 4}},
          {.side = Side::kBlack,
           .real_type = PieceType::kChariot,
           .pos = {2, 4}},
      },
      Side::kRed);

  // 红车横向离开导致本方被黑车将军（送将），必须被拒绝
  std::string reason;
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{5, 4}, {5, 5}}, &reason));
  // 红车沿纵线直吃黑车合法
  EXPECT_TRUE(logic.ValidateMove(Side::kRed, Move{{5, 4}, {2, 4}}));
}

TEST(JieqiLogicTest, CheckAndCheckmate) {
  JieqiLogic logic;
  // 双车错杀局面：黑将在 (0,4)，红车1 在 (1,0) 封锁第 1 行，红车2 从 (2,8) 进
  // (0,8) 将死
  logic.LoadCustomBoard(
      {
          {.side = Side::kRed, .real_type = PieceType::kGeneral, .pos = {9, 3}},
          {.side = Side::kBlack,
           .real_type = PieceType::kGeneral,
           .pos = {0, 4}},
          {.side = Side::kRed, .real_type = PieceType::kChariot, .pos = {1, 0}},
          {.side = Side::kRed, .real_type = PieceType::kChariot, .pos = {2, 8}},
      },
      Side::kRed);

  auto res = logic.ApplyMove(Side::kRed, Move{{2, 8}, {0, 8}});
  ASSERT_TRUE(res.ok);
  EXPECT_TRUE(res.is_check);
  EXPECT_TRUE(res.game_over);
  EXPECT_EQ(res.winner, Side::kRed);
  EXPECT_EQ(res.game_over_reason, GameOverReason::kCheckmate);

  Side winner = Side::kNone;
  EXPECT_TRUE(logic.IsGameOver(&winner));
  EXPECT_EQ(winner, Side::kRed);

  // 终局后禁止继续落子
  EXPECT_FALSE(logic.ValidateMove(Side::kBlack, Move{{0, 4}, {0, 3}}));
}

TEST(JieqiLogicTest, StalemateWin) {
  JieqiLogic logic;
  // 困毙局面：黑将在 (0,3)，红帅在 (9,4) 控住第 4 列，红车在 (2,0) 移动到 (1,0)
  // 控住第 1 行 此时黑将不在被将军状态，但 (0,4) 将帅对面非法、(1,3)
  // 被红车攻击非法 -> 黑方无合法着法 -> 红胜
  logic.LoadCustomBoard(
      {
          {.side = Side::kRed, .real_type = PieceType::kGeneral, .pos = {9, 4}},
          {.side = Side::kBlack,
           .real_type = PieceType::kGeneral,
           .pos = {0, 3}},
          {.side = Side::kRed, .real_type = PieceType::kChariot, .pos = {2, 0}},
      },
      Side::kRed);

  auto res = logic.ApplyMove(Side::kRed, Move{{2, 0}, {1, 0}});
  ASSERT_TRUE(res.ok);
  EXPECT_FALSE(res.is_check);
  EXPECT_TRUE(res.game_over);
  EXPECT_EQ(res.winner, Side::kRed);
  EXPECT_EQ(res.game_over_reason, GameOverReason::kStalemate);
}

TEST(JieqiLogicTest, UndoMultiStepRestoresHiddenAndCaptured) {
  JieqiLogic logic;
  logic.LoadCustomBoard(
      {
          {.side = Side::kRed, .real_type = PieceType::kGeneral, .pos = {9, 4}},
          {.side = Side::kBlack,
           .real_type = PieceType::kGeneral,
           .pos = {0, 3}},
          {.side = Side::kRed,
           .real_type = PieceType::kChariot,
           .initial_slot_type = PieceType::kSoldier,
           .is_hidden = true,
           .pos = {6, 0}},
          {.side = Side::kBlack,
           .real_type = PieceType::kAdvisor,
           .initial_slot_type = PieceType::kSoldier,
           .is_hidden = true,
           .pos = {5, 2}},
          {.side = Side::kBlack,
           .real_type = PieceType::kElephant,
           .is_hidden = false,
           .pos = {5, 5}},
      },
      Side::kRed);

  // 无历史步时悔棋必须失败
  std::string reason;
  EXPECT_FALSE(logic.UndoLastMove(&reason));
  EXPECT_FALSE(reason.empty());

  const auto snap0 = logic.BuildSnapshot(Side::kRed);

  // 步 1：红暗兵进一翻明为车
  auto m1 = logic.ApplyMove(Side::kRed, Move{{6, 0}, {5, 0}});
  ASSERT_TRUE(m1.ok);
  EXPECT_TRUE(m1.revealed);

  // 步 2：黑将移一步
  auto m2 = logic.ApplyMove(Side::kBlack, Move{{0, 3}, {1, 3}});
  ASSERT_TRUE(m2.ok);

  // 步 3：红车吃掉 (5,2) 黑暗子（真实身份士）
  auto m3 = logic.ApplyMove(Side::kRed, Move{{5, 0}, {5, 2}});
  ASSERT_TRUE(m3.ok);
  EXPECT_TRUE(m3.captured);
  EXPECT_EQ(m3.captured_piece, PieceType::kAdvisor);
  EXPECT_TRUE(m3.captured_was_hidden);

  // 步 4：黑将移回
  auto m4 = logic.ApplyMove(Side::kBlack, Move{{1, 3}, {0, 3}});
  ASSERT_TRUE(m4.ok);

  // 步 5：红车再吃掉 (5,5) 黑明象
  auto m5 = logic.ApplyMove(Side::kRed, Move{{5, 2}, {5, 5}});
  ASSERT_TRUE(m5.ok);
  EXPECT_TRUE(m5.captured);
  EXPECT_EQ(m5.captured_piece, PieceType::kElephant);
  EXPECT_FALSE(m5.captured_was_hidden);

  auto snap5 = logic.BuildSnapshot(Side::kRed);
  ASSERT_EQ(snap5.red_captured.size(), 2U);
  ASSERT_EQ(snap5.red_captured_hidden.size(), 2U);
  EXPECT_EQ(snap5.red_captured[0], PieceType::kAdvisor);
  EXPECT_TRUE(snap5.red_captured_hidden[0]);
  EXPECT_EQ(snap5.red_captured[1], PieceType::kElephant);
  EXPECT_FALSE(snap5.red_captured_hidden[1]);

  // 撤销步 5、步 4、步 3 -> 黑明象与黑暗子均回到原位且吃子池清空
  ASSERT_TRUE(logic.UndoLastMove());
  ASSERT_TRUE(logic.UndoLastMove());
  ASSERT_TRUE(logic.UndoLastMove());
  auto snap2 = logic.BuildSnapshot(Side::kRed);
  EXPECT_EQ(snap2.move_count, 2);
  EXPECT_EQ(snap2.seq_version, 3U);
  EXPECT_EQ(snap2.current_turn, Side::kRed);
  EXPECT_TRUE(snap2.red_captured.empty());
  EXPECT_TRUE(snap2.red_captured_hidden.empty());

  bool found_restored_hidden = false;
  for (const auto& p : snap2.pieces) {
    if (p.pos == Position{5, 2}) {
      EXPECT_TRUE(p.is_hidden);
      EXPECT_EQ(p.visible_type, PieceType::kHidden);
      found_restored_hidden = true;
    }
  }
  EXPECT_TRUE(found_restored_hidden);

  // 再撤销步 2、步 1 -> 完整回到开局，红车恢复为未翻暗兵
  ASSERT_TRUE(logic.UndoLastMove());
  ASSERT_TRUE(logic.UndoLastMove());
  auto snap_restored = logic.BuildSnapshot(Side::kRed);
  EXPECT_EQ(snap_restored.move_count, snap0.move_count);
  EXPECT_EQ(snap_restored.seq_version, snap0.seq_version);
  EXPECT_EQ(snap_restored.current_turn, snap0.current_turn);
  EXPECT_EQ(snap_restored.pieces.size(), snap0.pieces.size());
  for (const auto& p : snap_restored.pieces) {
    if (p.pos == Position{6, 0}) {
      EXPECT_TRUE(p.is_hidden);
      EXPECT_EQ(p.visible_type, PieceType::kHidden);
    }
  }
  // 恢复后按暗兵规则：仍禁止横走或像车直冲
  EXPECT_FALSE(logic.ValidateMove(Side::kRed, Move{{6, 0}, {3, 0}}));
  EXPECT_TRUE(logic.ValidateMove(Side::kRed, Move{{6, 0}, {5, 0}}));
  EXPECT_FALSE(logic.UndoLastMove());
}

TEST(JieqiLogicTest, AsymmetricCapturedHiddenFogOfWar) {
  JieqiLogic logic;
  logic.LoadCustomBoard(
      {
          {.side = Side::kRed, .real_type = PieceType::kGeneral, .pos = {9, 4}},
          {.side = Side::kBlack,
           .real_type = PieceType::kGeneral,
           .pos = {0, 3}},
          {.side = Side::kRed,
           .real_type = PieceType::kChariot,
           .is_hidden = false,
           .pos = {5, 0}},
          {.side = Side::kBlack,
           .real_type = PieceType::kHorse,
           .initial_slot_type = PieceType::kSoldier,
           .is_hidden = true,
           .pos = {5, 2}},
          {.side = Side::kBlack,
           .real_type = PieceType::kSoldier,
           .is_hidden = false,
           .pos = {5, 5}},
          {.side = Side::kBlack,
           .real_type = PieceType::kChariot,
           .is_hidden = false,
           .pos = {2, 8}},
          {.side = Side::kRed,
           .real_type = PieceType::kCannon,
           .initial_slot_type = PieceType::kSoldier,
           .is_hidden = true,
           .pos = {6, 8}},
          {.side = Side::kBlack,
           .real_type = PieceType::kElephant,
           .initial_slot_type = PieceType::kSoldier,
           .is_hidden = true,
           .pos = {3, 4}},
      },
      Side::kRed);

  // 1. 红车吃掉黑暗子（真实为马）：仅红方可见真实子力，黑方与观战者均为
  // kHidden
  auto r1 = logic.ApplyMove(Side::kRed, Move{{5, 0}, {5, 2}});
  ASSERT_TRUE(r1.ok);
  EXPECT_TRUE(r1.captured);
  EXPECT_EQ(r1.captured_piece, PieceType::kHorse);
  EXPECT_TRUE(r1.captured_was_hidden);

  // 2. 黑车吃掉红暗子（真实为炮）：仅黑方可见真实子力，红方与观战者均为
  // kHidden
  auto b1 = logic.ApplyMove(Side::kBlack, Move{{2, 8}, {6, 8}});
  ASSERT_TRUE(b1.ok);
  EXPECT_TRUE(b1.captured);
  EXPECT_EQ(b1.captured_piece, PieceType::kCannon);
  EXPECT_TRUE(b1.captured_was_hidden);

  // 3. 红车再吃掉黑明卒：所有视角均可见明吃子真实兵种
  auto r2 = logic.ApplyMove(Side::kRed, Move{{5, 2}, {5, 5}});
  ASSERT_TRUE(r2.ok);
  EXPECT_TRUE(r2.captured);
  EXPECT_EQ(r2.captured_piece, PieceType::kSoldier);
  EXPECT_FALSE(r2.captured_was_hidden);

  const auto red_snap = logic.BuildSnapshot(Side::kRed);
  ASSERT_EQ(red_snap.red_captured.size(), 2U);
  ASSERT_EQ(red_snap.red_captured_hidden.size(), 2U);
  EXPECT_EQ(red_snap.red_captured[0], PieceType::kHorse);
  EXPECT_TRUE(red_snap.red_captured_hidden[0]);
  EXPECT_EQ(red_snap.red_captured[1], PieceType::kSoldier);
  EXPECT_FALSE(red_snap.red_captured_hidden[1]);
  ASSERT_EQ(red_snap.black_captured.size(), 1U);
  ASSERT_EQ(red_snap.black_captured_hidden.size(), 1U);
  EXPECT_EQ(red_snap.black_captured[0], PieceType::kHidden);
  EXPECT_TRUE(red_snap.black_captured_hidden[0]);

  const auto black_snap = logic.BuildSnapshot(Side::kBlack);
  ASSERT_EQ(black_snap.red_captured.size(), 2U);
  ASSERT_EQ(black_snap.red_captured_hidden.size(), 2U);
  EXPECT_EQ(black_snap.red_captured[0], PieceType::kHidden);
  EXPECT_TRUE(black_snap.red_captured_hidden[0]);
  EXPECT_EQ(black_snap.red_captured[1], PieceType::kSoldier);
  EXPECT_FALSE(black_snap.red_captured_hidden[1]);
  ASSERT_EQ(black_snap.black_captured.size(), 1U);
  ASSERT_EQ(black_snap.black_captured_hidden.size(), 1U);
  EXPECT_EQ(black_snap.black_captured[0], PieceType::kCannon);
  EXPECT_TRUE(black_snap.black_captured_hidden[0]);

  const auto spec_snap = logic.BuildSnapshot(Side::kNone);
  ASSERT_EQ(spec_snap.red_captured.size(), 2U);
  EXPECT_EQ(spec_snap.red_captured[0], PieceType::kHidden);
  EXPECT_EQ(spec_snap.red_captured[1], PieceType::kSoldier);
  ASSERT_EQ(spec_snap.black_captured.size(), 1U);
  EXPECT_EQ(spec_snap.black_captured[0], PieceType::kHidden);

  // 棋盘上未翻暗子在所有视角下均为 kHidden
  for (const auto& snap : {red_snap, black_snap, spec_snap}) {
    bool found_board_hidden = false;
    for (const auto& p : snap.pieces) {
      if (p.pos == Position{3, 4}) {
        EXPECT_TRUE(p.is_hidden);
        EXPECT_EQ(p.visible_type, PieceType::kHidden);
        found_board_hidden = true;
      }
    }
    EXPECT_TRUE(found_board_hidden);
  }
}

}  // namespace
