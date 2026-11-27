#include "xiangqi/engine/jieqi_logic.h"

#include <cassert>
#include <iostream>
#include <string>
#include <vector>

namespace {

using xiangqi::GameOverReason;
using xiangqi::JieqiLogic;
using xiangqi::Move;
using xiangqi::PieceType;
using xiangqi::Position;
using xiangqi::Side;

void TestInitialBoardAndFogOfWar() {
  JieqiLogic logic;
  auto snap = logic.BuildSnapshot(Side::kRed);

  assert(snap.pieces.size() == 32);
  assert(snap.current_turn == Side::kRed);
  assert(snap.move_count == 0);

  int hidden_count = 0;
  int general_count = 0;
  for (const auto& p : snap.pieces) {
    if (p.is_hidden) {
      assert(p.visible_type == PieceType::kHidden);
      ++hidden_count;
    } else {
      assert(p.visible_type == PieceType::kGeneral);
      ++general_count;
    }
  }
  assert(hidden_count == 30);
  assert(general_count == 2);

  // 非当前回合玩家禁止走子
  std::string reason;
  assert(!logic.ValidateMove(Side::kBlack, Move{{3, 0}, {4, 0}}, &reason));

  // 红方暗兵向前一步翻明
  auto res = logic.ApplyMove(Side::kRed, Move{{6, 0}, {5, 0}});
  assert(res.ok);
  assert(res.revealed);
  assert(res.revealed_piece != PieceType::kHidden);
  assert(res.revealed_piece != PieceType::kNone);
  assert(logic.CurrentTurn() == Side::kBlack);

  // 快照中该枚棋子变为明子，其余 29 枚仍严格脱敏为 kHidden
  auto snap2 = logic.BuildSnapshot(Side::kBlack);
  int hidden2 = 0;
  bool found_revealed = false;
  for (const auto& p : snap2.pieces) {
    if (p.pos == Position{5, 0}) {
      assert(!p.is_hidden);
      assert(p.visible_type == res.revealed_piece);
      found_revealed = true;
    } else if (p.is_hidden) {
      assert(p.visible_type == PieceType::kHidden);
      ++hidden2;
    }
  }
  assert(found_revealed);
  assert(hidden2 == 29);
}

void TestHiddenRevealAndSwitchToRealType() {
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
      },
      Side::kRed);

  // 未翻开前按初位(兵)校验：不能像车一样直冲 3 格，也不能横走
  assert(!logic.ValidateMove(Side::kRed, Move{{6, 0}, {3, 0}}));
  assert(!logic.ValidateMove(Side::kRed, Move{{6, 0}, {6, 1}}));

  // 按兵初位前进一步并翻明为车
  auto r1 = logic.ApplyMove(Side::kRed, Move{{6, 0}, {5, 0}});
  assert(r1.ok && r1.revealed && r1.revealed_piece == PieceType::kChariot);

  // 黑将走一步
  auto b1 = logic.ApplyMove(Side::kBlack, Move{{0, 3}, {1, 3}});
  assert(b1.ok);

  // 翻明后按真实身份(车)走子，吃掉 (5,2) 黑暗子，吃子结果不泄露对方暗子身份
  auto r2 = logic.ApplyMove(Side::kRed, Move{{5, 0}, {5, 2}});
  assert(r2.ok);
  assert(!r2.revealed);
  assert(r2.captured);
  assert(r2.captured_piece == PieceType::kHidden);
}

void TestGeneralAndFlyingGeneral() {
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
  assert(!logic.ValidateMove(Side::kRed, Move{{9, 4}, {8, 3}}));

  // 移走中间阻挡的车会导致将帅对面，必须被拦截
  std::string reason;
  assert(!logic.ValidateMove(Side::kRed, Move{{5, 4}, {5, 3}}, &reason));

  // 帅平移到 (9,3) 离开中路合法
  assert(logic.ApplyMove(Side::kRed, Move{{9, 4}, {9, 3}}).ok);

  // 黑将平移到 (0,3) 将与红帅 (9,3) 直接对面，必须被拦截
  assert(!logic.ValidateMove(Side::kBlack, Move{{0, 4}, {0, 3}}));
  // 黑将移到 (0,5) 合法
  assert(logic.ApplyMove(Side::kBlack, Move{{0, 4}, {0, 5}}).ok);

  // 红帅移到 (9,2) 出九宫必须被拦截
  assert(!logic.ValidateMove(Side::kRed, Move{{9, 3}, {9, 2}}));
}

void TestAdvisorHiddenVsRevealed() {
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
  assert(!logic.ValidateMove(Side::kRed, Move{{9, 3}, {8, 2}}));
  // 暗仕斜走到九宫内 (8,4) 合法
  assert(logic.ValidateMove(Side::kRed, Move{{9, 3}, {8, 4}}));

  // 明仕允许出九宫并过河：(5,3) -> (4,2) 合法
  assert(logic.ApplyMove(Side::kRed, Move{{5, 3}, {4, 2}}).ok);
}

void TestElephantEyeAndRiverRules() {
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
  assert(!logic.ValidateMove(Side::kRed, Move{{5, 2}, {3, 0}}));
  // 暗相在己方半场 (5,2)->(7,0) 合法
  assert(logic.ValidateMove(Side::kRed, Move{{5, 2}, {7, 0}}));

  // 明相往 (3,4) 象眼 (4,5) 被塞住，非法
  assert(!logic.ValidateMove(Side::kRed, Move{{5, 6}, {3, 4}}));
  // 明相往 (3,8) 过河且象眼 (4,7) 无阻，合法！
  assert(logic.ApplyMove(Side::kRed, Move{{5, 6}, {3, 8}}).ok);
}

void TestHorseLegAndChariotAndCannon() {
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
  assert(!logic.ValidateMove(Side::kRed, Move{{5, 4}, {3, 3}}));
  assert(!logic.ValidateMove(Side::kRed, Move{{5, 4}, {3, 5}}));
  assert(!logic.ValidateMove(Side::kRed, Move{{5, 4}, {4, 6}}));
  assert(!logic.ValidateMove(Side::kRed, Move{{5, 4}, {6, 6}}));
  // 向左与向下无蹩马腿：合法
  assert(logic.ValidateMove(Side::kRed, Move{{5, 4}, {7, 3}}));
  assert(logic.ValidateMove(Side::kRed, Move{{5, 4}, {4, 2}}));

  // 车：直线无阻合法，斜线非法
  assert(logic.ValidateMove(Side::kRed, Move{{8, 0}, {1, 0}}));
  assert(!logic.ValidateMove(Side::kRed, Move{{8, 0}, {7, 1}}));

  // 炮：平走无阻合法，平走越子非法
  assert(logic.ValidateMove(Side::kRed, Move{{7, 1}, {6, 1}}));
  assert(!logic.ValidateMove(Side::kRed, Move{{7, 1}, {4, 1}}));
  // 炮：吃子需恰好隔一炮架
  assert(
      !logic.ValidateMove(Side::kRed, Move{{7, 1}, {5, 1}}));    // 0 炮架不可吃
  assert(logic.ValidateMove(Side::kRed, Move{{7, 1}, {3, 1}}));  // 1 炮架可吃
  assert(
      !logic.ValidateMove(Side::kRed, Move{{7, 1}, {1, 1}}));  // 2 炮架不可吃
}

void TestSoldierRules() {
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
  assert(logic.ValidateMove(Side::kRed, Move{{6, 2}, {5, 2}}));
  assert(!logic.ValidateMove(Side::kRed, Move{{6, 2}, {6, 3}}));
  assert(!logic.ValidateMove(Side::kRed, Move{{6, 2}, {7, 2}}));

  // 已过河红兵可前可左右不可退
  assert(logic.ValidateMove(Side::kRed, Move{{4, 6}, {3, 6}}));
  assert(logic.ValidateMove(Side::kRed, Move{{4, 6}, {4, 5}}));
  assert(logic.ValidateMove(Side::kRed, Move{{4, 6}, {4, 7}}));
  assert(!logic.ValidateMove(Side::kRed, Move{{4, 6}, {5, 6}}));

  assert(logic.ApplyMove(Side::kRed, Move{{4, 6}, {4, 5}}).ok);

  // 黑卒规则对称校验
  assert(logic.ValidateMove(Side::kBlack, Move{{3, 2}, {4, 2}}));
  assert(!logic.ValidateMove(Side::kBlack, Move{{3, 2}, {3, 3}}));
  assert(!logic.ValidateMove(Side::kBlack, Move{{3, 2}, {2, 2}}));
  assert(logic.ValidateMove(Side::kBlack, Move{{5, 6}, {6, 6}}));
  assert(logic.ValidateMove(Side::kBlack, Move{{5, 6}, {5, 7}}));
  assert(!logic.ValidateMove(Side::kBlack, Move{{5, 6}, {4, 6}}));
}

void TestSelfCheckRejection() {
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
  assert(!logic.ValidateMove(Side::kRed, Move{{5, 4}, {5, 5}}, &reason));
  // 红车沿纵线直吃黑车合法
  assert(logic.ValidateMove(Side::kRed, Move{{5, 4}, {2, 4}}));
}

void TestCheckAndCheckmate() {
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

  // 先测仅将军未将死：红车2 走 (2,8)->(2,4) 不将军；先走 (2,8)->(0,8) 直接将死
  auto res = logic.ApplyMove(Side::kRed, Move{{2, 8}, {0, 8}});
  assert(res.ok);
  assert(res.is_check);
  assert(res.game_over);
  assert(res.winner == Side::kRed);
  assert(res.game_over_reason == GameOverReason::kCheckmate);

  Side winner = Side::kNone;
  assert(logic.IsGameOver(&winner));
  assert(winner == Side::kRed);

  // 终局后禁止继续落子
  assert(!logic.ValidateMove(Side::kBlack, Move{{0, 4}, {0, 3}}));
}

void TestStalemateWin() {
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
  assert(res.ok);
  assert(!res.is_check);
  assert(res.game_over);
  assert(res.winner == Side::kRed);
  assert(res.game_over_reason == GameOverReason::kStalemate);
}

}  // namespace

int main() {
  TestInitialBoardAndFogOfWar();
  TestHiddenRevealAndSwitchToRealType();
  TestGeneralAndFlyingGeneral();
  TestAdvisorHiddenVsRevealed();
  TestElephantEyeAndRiverRules();
  TestHorseLegAndChariotAndCannon();
  TestSoldierRules();
  TestSelfCheckRejection();
  TestCheckAndCheckmate();
  TestStalemateWin();

  std::cout << "[PASS] jieqi_logic_test: all 10 rule & Fog-of-War test suites "
               "passed!\n";
  return 0;
}
