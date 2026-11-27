#include <cassert>
#include <iostream>

#include "xiangqi/engine/jieqi_logic.hpp"

int main() {
  xiangqi::JieqiLogic logic;
  auto snap = logic.BuildSnapshot(xiangqi::Side::kRed);

  // 1. 揭棋开局总共 32 枚棋子：2 枚明帅/将 + 30 枚暗子
  assert(snap.pieces.size() == 32);

  int hidden_count = 0;
  int general_count = 0;
  for (const auto& p : snap.pieces) {
    if (p.is_hidden) {
      // 安全断言：所有未翻暗子在快照中必须严格脱敏为 kHidden，绝不能暴露真实身份
      assert(p.visible_type == xiangqi::PieceType::kHidden);
      ++hidden_count;
    } else {
      assert(p.visible_type == xiangqi::PieceType::kGeneral);
      ++general_count;
    }
  }
  assert(hidden_count == 30);
  assert(general_count == 2);

  // 2. 验证移动一枚红方暗子后服务端翻开其真实身份（不再是 kHidden）
  auto move_res = logic.ApplyMove(xiangqi::Side::kRed,
                                  xiangqi::Move{{6, 0}, {5, 0}});
  assert(move_res.ok);
  assert(move_res.revealed);
  assert(move_res.revealed_piece != xiangqi::PieceType::kHidden);
  assert(move_res.revealed_piece != xiangqi::PieceType::kNone);

  std::cout << "[PASS] jieqi_logic_test: Fog-of-War snapshot & reveal check passed!\n";
  return 0;
}
