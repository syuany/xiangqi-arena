# Xiangqi Arena 系统架构设计文档

## 1. 整体架构与语言边界

```text
[ H5 网页客户端 (Vue 3 + TypeScript + Canvas + WebSocket + Protobuf) ]
                                  │
                                  ▼
┌──────────────────────────────────────────────────────────────────────┐
│  Go 业务与接入层 (server-go)                                           │
│  ├─ gateway : WebSocket 长连接维护、心跳保活、顶号踢人、协议路由、推送     │
│  ├─ match   : ELO 动态扩圈匹配池、机器人兜底分配                        │
│  ├─ lobby   : 登录鉴权(JWT)、世界/房间聊天(Redis Pub/Sub)、排行榜、复盘   │
│  └─ shop    : 积分钱包、皮肤商城、背包、分布式锁与幂等扣款               │
└───────────────┬──────────────────────────────────────┬───────────────┘
                │ gRPC + Protobuf (proto/internal)     │ MySQL / Redis
                ▼                                      ▼
┌─────────────────────────────────────────┐   ┌────────────────────────┐
│  C++20 核心战斗与计算层 (server-cpp)      │   │  数据与可观测层 (deploy) │
│  ├─ battle (房间服)                      │   │  ├─ MySQL 8 (持久化)    │
│  │   ├─ gRPC 服务入口                    │   │  ├─ Redis 7 (缓存/PubSub│
│  │   ├─ Linux epoll + timerfd 时间轮     │   │  │   /分布式锁/Stream)  │
│  │   ├─ 房间状态机 + 全量断线快照         │   │  └─ Prometheus+Grafana │
│  │   └─ engine: IGameLogic 多棋类抽象     │   └────────────────────────┘
│  └─ ai (ChessAI 搜索服务)                │
│      ├─ Alpha-Beta(暗子期望) / ISMCTS     │
│      └─ Zobrist 哈希置换表 + 多线程搜索   │
└─────────────────────────────────────────┘
```

### 为什么拆分 Go 与 C++？
- **Go 负责高并发 I/O 与业务编排**：Goroutine 天然适配海量 WebSocket 长连接、RPC 聚合、Redis/MySQL 事务与快速迭代外围业务（商城、排行榜、聊天、匹配、LLM 异步复盘）。
- **C++20 负责 CPU 密集型与低延迟确定性状态**：房间状态机、精确时间轮读秒（`epoll` + `timerfd`）、揭棋权威规则裁决、多线程博弈树搜索（无 GC STW 抖动，可结合 `perf` / ASan 深度调优）。

---

## 2. 六大核心服务端机制

### 2.1 服务端绝对权威 & 防透视（Fog of War）
- 开局洗牌在 C++ `JieqiLogic::InitBoard()` 中使用密码学安全随机源（Linux `/dev/urandom` / `getrandom(2)`）生成所有暗子的真实身份。
- `JieqiLogic` 内部维护 `hidden_truth_[90]`（仅驻留服务端内存）与 `visible_board_[90]`。
- 调用 `SerializeSnapshot(viewer_side)` 生成发往客户端的协议数据时，所有未翻开的暗子一律填充 `PIECE_HIDDEN`，绝不下发真实子力类型。
- 仅当客户端提交 `MoveReq` 且服务端校验合法后，执行翻子并把本次翻开的 `revealed_piece` 随 `MoveBroadcast` 广播给双方。

### 2.2 断线重连、顶号踢人、时间轮读秒
- **断线重连**：Gateway 维护 `uid -> room_id`（可同步存 Redis）。客户端重连鉴权后，若检测到存在进行中的房间，Gateway 调用 C++ `BattleService.GetSnapshot` 拉取全量局面快照（明子、暗子位置、双方吃子池、步时/局时剩余毫秒数、当前回合方、皮肤装扮）下发，客户端无感恢复。
- **顶号踢人**：同一 `uid` 建立新 WS 连接并通过鉴权时，`Hub.Register()` 先向旧连接发送 `KickOutNotify(reason=DUPLICATE_LOGIN)` 并关闭旧连接，再接管新连接。
- **Linux `epoll` + `timerfd` 时间轮**：C++ `battle` 服务使用单/多级时间轮管理所有房间的步时倒计时（如 30s）、总局时（如 10min）与断线宽限期（如 60s），避免为每个房间创建独立定时器线程或 O(N) 轮询。

### 2.3 ELO 动态扩圈匹配 + 拟人化 AI 兜底
- 玩家进入匹配池后，匹配协程每 1 秒扫描：
  - `0 ~ 5s`：仅匹配分差 `±50` 的真人；
  - `5 ~ 10s`：扩圈至 `±150`；
  - `> 10s`：扩圈至 `±300`；
  - 超过阈值（如 `8s` 可配置）仍无真人匹配时，分配一个拟人化 AI 对手（随机昵称/头像/段位、调用 C++ `AIService` 计算走法并模拟 `1~3s` 思考延迟），保证随时可秒开对局。

### 2.4 商城与结算并发安全
- **防超卖 & 防负积分**：兑换皮肤时通过 `Redis 分布式锁 (lock:shop:uid)` 拦截连点；MySQL 事务中使用条件更新 `UPDATE user_wallets SET points = points - ? WHERE uid = ? AND points >= ?`，并依赖 `shop_orders.order_no` 唯一索引保证幂等。
- **对局结算幂等性**：`matches.match_id` 为唯一键，结算流水表记录 `match_id + uid` 唯一索引，防止 gRPC 超时重试重复发放积分。
- **皮肤生效**：用户当前装备的 `board_skin_id`、`piece_skin_id` 缓存在 Redis（`user:skin:{uid}`），创建房间时随 `PlayerInfo` 注入，双方对局可见。

### 2.5 双重 AI 能力（C++ 博弈引擎 + 异步大模型复盘）
- **C++ 揭棋 AI (`server-cpp/ai`)**：
  - 面对暗子未知池，基于未翻暗子集合维护期望价值表，支持 Alpha-Beta（迭代加深 + 期望估值 + Zobrist 置换表）与 ISMCTS（信息集蒙特卡洛树搜索）；
  - 通过搜索深度 / 模拟次数控制 **入门 / 进阶 / 大师** 三档难度。
- **大模型复盘（异步解耦）**：
  - 对局结束后，用户点击【AI 复盘】向 `lobby` 提交请求；
  - `lobby` 投递任务至 Redis Stream（`stream:ai_review`），异步 Worker 先调用 C++ AI 引擎对关键步打分（胜率曲线），再拼装棋谱调用 LLM API 生成复盘报告并落库推送。

### 2.6 多棋类可扩展性 (`IGameLogic`)
- `server-cpp/engine` 将房间生命周期（进房、准备、读秒、认输、求和、聊天、结算）与棋类规则彻底解耦。
- 所有棋类实现统一接口 `IGameLogic`：
  - `JieqiLogic`（揭棋，首发）
  - `XiangqiLogic`（标准象棋，复用 80% 走法校验）
  - `BanqiLogic`（翻翻棋，暗棋 4x8 网格扩展）

---

## 3. 通信协议规范

- **客户端 <-> Gateway**：WebSocket 二进制帧承载 `client.Envelope` Protobuf 消息，通过 `cmd` 路由到对应服务。
- **Go 各服务 <-> C++ Battle / AI**：内部 gRPC（HTTP/2 + Protobuf），定义位于 `proto/internal/`。
  - Battle 主动事件（如读秒超时判负、房间销毁、AI 自动落子）可通过 `BattleService.StreamRoomEvents` 双向/服务端流推送回 Gateway 广播给客户端。
