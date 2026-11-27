#pragma once

#include <memory>

#include "xiangqi/common/types.hpp"

namespace xiangqi {

// 多棋类统一规则抽象接口：将房间管理与具体棋类规则完全解耦。
// 新增玩法（揭棋 -> 标准象棋 -> 翻翻棋）只需实现此接口并注册到工厂。
class IGameLogic {
 public:
  virtual ~IGameLogic() = default;

  virtual GameMode Mode() const = 0;

  // 初始化棋盘（揭棋/翻翻棋需在服务端用密码学安全随机数完成洗牌）
  virtual void InitBoard() = 0;

  // 校验走子合法性（不修改棋盘状态）
  virtual bool ValidateMove(Side actor, const Move& move, std::string* reason = nullptr) const = 0;

  // 权威执行走子（含暗子翻明、吃子、将军/将死判定）
  virtual MoveResult ApplyMove(Side actor, const Move& move) = 0;

  // 当前轮到哪一方走子
  virtual Side CurrentTurn() const = 0;

  // 对局是否结束及胜者
  virtual bool IsGameOver(Side* winner = nullptr) const = 0;

  // 生成发往指定视角的脱敏全量快照（严禁泄露服务端隐藏信息）
  virtual BoardSnapshot BuildSnapshot(Side viewer) const = 0;
};

} // namespace xiangqi
