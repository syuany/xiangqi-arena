# Xiangqi Arena 系统架构设计文档

## 1. 整体架构与语言边界

```text
[ H5 网页客户端 (Vue 3 + TypeScript + Canvas + WebSocket JSON) ]
                                  │
                                  ▼
┌──────────────────────────────────────────────────────────────────────┐
│  Go 统一接入与业务网关 (server-go/cmd/gateway)                          │
│  ├─ gateway : WebSocket 长连接、心跳保活、顶号踢人、协议路由、静态资源   │
│  ├─ match   : ELO 动态扩圈匹配池、拟人化 AI 兜底分配                    │
│  ├─ lobby   : 账号/游客鉴权 (HS256 JWT)、房间/世界聊天、ELO 排行榜      │
│  ├─ shop    : 积分钱包、皮肤商城与背包、Redis 分布式锁与幂等扣款         │
│  ├─ replay  : 对局落盘记录、REST 复盘导出、只读局面 AI 分析              │
│  └─ wallp.  : Wallhaven/Bing 壁纸代理、SSRF 防护、LRU 缓存与每日归档     │
└───────┬──────────────────────────┬───────────────────────┬───────────┘
        │ gRPC + Protobuf          │ UCI 子进程协议         │ MySQL / Redis
        ▼                          ▼                       ▼
┌───────────────────────────┐  ┌──────────────────┐  ┌────────────────────┐
│ C++20 战斗房间服           │  │ PikaJieQi 揭棋 AI │  │ 数据与可观测层      │
│ (server-cpp/battle_server)│  │ (third_party/)   │  │ ├─ MySQL 8 (持久化) │
│ ├─ gRPC BattleService     │  │ └─ 多难度搜索/    │  │ ├─ Redis 7 (PubSub/ │
│ ├─ epoll + timerfd 时间轮 │  │    提示/复盘分析  │  │ │   ZSET/缓存/锁)   │
│ ├─ 房间状态机与断线快照    │  └──────────────────┘  │ └─ Prometheus 指标  │
│ └─ engine: GameLogic 抽象  │                        └────────────────────┘
└───────────────────────────┘
```

### 为什么拆分 Go 与 C++？
- **Go 负责高并发 I/O 与业务编排**：Goroutine 天然适配海量 WebSocket 长连接、HTTP 静态资源与壁纸代理、RPC 聚合、MySQL/Redis 事务与快速迭代外围业务（商城、背包、排行榜、聊天、匹配、复盘）。
- **C++20 负责 CPU 密集型与低延迟确定性状态**：房间状态机、Linux `epoll` + `timerfd` 精确时间轮读秒、揭棋权威规则裁决（无 GC STW 抖动，可结合 ASan/UBSan 严格校验内存安全）。
- **AI 引擎解耦**：通过标准 UCI 子进程协议对接开源强引擎 **PikaJieQi**（并在未部署二进制时平滑回退至内置策略 Bot），兼顾棋力与可维护性。

---

## 2. 核心服务端机制

### 2.1 服务端绝对权威 & 防透视（Fog of War）
- 开局洗牌在 C++ `JieqiLogic::InitBoard()` 中使用密码学安全随机源（Linux `getrandom(2)` / `/dev/urandom`）生成所有暗子的真实身份。
- `JieqiLogic` 内部严格隔离 `hidden_truth_[90]`（仅驻留服务端内存）与 `visible_board_[90]`。
- 调用 `SerializeSnapshot(viewer_side)` 生成发往客户端的数据时，所有未翻开的暗子一律脱敏为 `PIECE_HIDDEN`，绝不下发真实子力类型。
- 仅当客户端提交 `MoveReq` 且服务端校验合法后，执行翻子并把本次翻开的 `revealed_piece` 随 `MoveBroadcast` 广播给双方。

### 2.2 断线重连、顶号踢人、时间轮读秒
- **断线重连**：Gateway 维护 `uid -> room_id`。客户端重连鉴权后，若存在进行中的房间，Gateway 调用 C++ `BattleService.GetSnapshot` 拉取全量局面快照（明暗子位置、双方吃子池、步时/局时剩余毫秒数、当前回合方、装备皮肤）下发，客户端无感恢复。
- **顶号踢人**：同一 `uid` 建立新 WS 连接并通过鉴权时，`Hub.Register()` 先向旧连接发送 `KickOutNotify(code=DUPLICATE_LOGIN)` 并关闭旧连接，再接管新连接。
- **Linux `epoll` + `timerfd` 时间轮**：C++ `battle_server` 使用分层时间轮统一管理所有房间的步时倒计时、总局时与断线宽限期，避免每房间独立定时器线程或 O(N) 轮询。

### 2.3 ELO 动态扩圈匹配 + 拟人化 AI 兜底
- 玩家进入匹配池后，匹配循环定期扫描：
  - `0 ~ 5s`：仅匹配分差 `±50` 的真人；
  - `5 ~ 10s`：扩圈至 `±150`；
  - `> 10s`：扩圈至 `±300`；
  - 超过阈值（默认 8 秒，对应 `config.BotFallbackMs`）仍无真人匹配时，自动分配拟人化 AI 对手并模拟自然思考延迟，保证随时可开局。

### 2.4 商城与结算并发安全
- **防超卖 & 防负积分**：兑换皮肤/道具时通过 Redis 分布式锁拦截并发连点；MySQL 事务采用条件更新 `UPDATE user_wallets SET points = points - ? WHERE uid = ? AND points >= ?`，并依赖 `shop_orders.order_no` 主键保证幂等。
- **对局结算幂等性**：`matches.match_id` 为唯一主键，防止超时重试重复结算积分与 ELO。
- **皮肤与背包生效**：用户装备的 `board_skin_id`、`piece_skin_id` 缓存在 Redis，建房与快照同步时随 `PlayerInfo` 下发双方可见；消耗品（如改名卡）支持叠加购买与原子核销。

### 2.5 壁纸代理与每日必应归档
- Gateway 提供 `GET /api/wallpapers`、`GET /api/wallpapers/image`、`GET /api/wallpapers/download` 三个接口，内置主机白名单 + 私有 IP 拦截 + 重定向校验防 SSRF，以及有界内存 LRU 图片缓存（零图片落盘）。
- 针对微软必应官方 `HPImageArchive.aspx` 仅保留近 ~16 天滚动窗口的限制，Gateway 将每日必应壁纸**纯元数据**持久化至 `DATA_DIR/bing_wallpapers.json` 并通过后台定时刷新持续归档，同时提供分页查询供前端无限下拉浏览。

### 2.6 多棋类可扩展性 (`GameLogic`)
- `server-cpp/engine` 将房间生命周期（建房、准备、改时控、读秒、认输、求和、悔棋、结算）与棋类规则彻底解耦。
- 所有棋类实现统一抽象接口 `GameLogic`：当前已落地 `JieqiLogic`（揭棋），预留扩展 `XiangqiLogic`（标准象棋）与 `BanqiLogic`（翻翻棋）。

---

## 3. 通信协议规范

- **客户端 <-> Gateway**：WebSocket JSON 帧（`WsEnvelope`，指令 ID 与错误码对齐 `proto/client/` 与 `proto/common/`），辅以 REST 接口（账号注册/登录/验证码、对局复盘列表与详情、壁纸代理、`/metrics`、`/healthz`）。
- **Go Gateway <-> C++ `battle_server`**：内部 gRPC（HTTP/2 + Protobuf，定义位于 `proto/internal/`，编译 Gateway 时启用 `-tags grpcproto`）。Battle 主动事件（如读秒超时判负、房间销毁）通过 `BattleService.StreamRoomEvents` 服务端流实时推送至 Gateway 广播给客户端。
