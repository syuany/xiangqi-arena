# Xiangqi Arena 6 周开发与 Linux 压测路线图

## Week 1 ~ 2：核心主干跑通（MVP）
- [x] 在 Linux 环境（Ubuntu 24.04）跑通 `./scripts/gen_proto.sh`（`make proto`）生成 Go/C++ 桩代码并验证 `-DENABLE_GRPC=ON` 编译
- [x] 实现 `server-cpp/engine/src/jieqi_logic.cc`：密码学洗牌（Linux `getrandom(2)` / 跨平台回退）、暗子初位走法（按所在位置兵种走子）、翻子后按真实身份走子、送将拦截、将军/将死/困毙判定、Fog-of-War 快照脱敏
- [x] 补全 `server-cpp/tests/jieqi_logic_test.cc` 与 `room_manager_test.cc` 单元测试并在 Linux 下通过 ASan + UBSan 零内存错误校验
- [x] 实现 `server-cpp/battle` 房间状态机（`WAITING/PLAYING/FINISHED`、30s 步时与 60s 掉线定时器）、gRPC `BattleServiceImpl`（`CreateRoom / GetSnapshot / SubmitMove / Resign / UpdatePresence / StreamRoomEvents`）与跨平台 JSON-Line `battle_bridge`
- [x] 实现 `server-go/cmd/gateway` WebSocket 接入、心跳、顶号踢人、断线重连快照恢复以及 `SubprocessBattleClient` / `GRPCBattleClient` (`-tags grpcproto`) 双后端转发（当前 WS 采用 JSON Envelope，后续可按需切二进制 Protobuf Envelope）
- [x] 实现 `web-client` 9x10 Canvas 棋盘（九宫斜线、楚河汉界、明暗子、选中高亮、上一步轨迹）与双人开房实时对战，端到端验证暗子严格脱敏为 `kHidden` 不会泄露

## Week 3：核心业务闭环与高可用边界
- [ ] `server-cpp/common/include/xiangqi/common/timing_wheel.h` 落地 Linux `epoll` + `timerfd` 时间轮压测与集成（每步 30s、局时 10min、断线 60s 判负）
- [ ] `server-go/internal/gateway` 完善心跳超时检测、顶号踢人 (`KickOutNotify`)、断线重连拉取全量快照
- [ ] `server-go/cmd/match` 实现 ELO 积分计算 + 动态扩圈匹配队列
- [ ] `server-go/cmd/lobby` 实现登录鉴权（JWT）、房间/大厅即时聊天（Redis Pub/Sub）与 ELO 排行榜（Redis ZSET）

## Week 4：商城并发安全 + C++ 揭棋 AI
- [ ] `server-go/cmd/shop` 实现皮肤商城、积分流水、Redis 分布式锁 + MySQL 乐观条件更新 + 唯一订单幂等、换肤缓存生效
- [ ] 实现对局结算幂等落库与积分增减
- [ ] 实现 `server-cpp/ai` 揭棋 AI 引擎（Zobrist 哈希置换表 + Alpha-Beta 暗子期望估值 / ISMCTS + 多线程搜索）
- [ ] 接入人机对战与匹配超时 AI 机器人兜底（模拟 1~3s 思考延迟）

## Week 5：多棋类扩展 + 大模型复盘
- [ ] 实现 `XiangqiLogic`（复用揭棋明子走法规则），前端增加「揭棋 / 象棋」模式切换
- [ ] （可选）实现 `BanqiLogic`（翻翻棋）
- [ ] `server-go/cmd/lobby` 接入 Redis Stream 异步任务队列，结合 C++ AI 胜率分析 + 大模型 API 生成对局复盘报告

## Week 6：Linux 压测、性能剖析与上线部署
- [ ] 完善 `server-go/tools/loadtest`，模拟 1000~2000 并发 WebSocket 机器人（登录 -> 匹配 -> 对局 -> 聊天 -> 结算）
- [ ] 记录并优化关键指标：最大并发房间数、QPS、P99 落子延迟
- [ ] 使用 `perf record` + FlameGraph 分析 C++ Battle & AI 热点函数并记录优化前后对比
- [ ] 使用 Go `pprof` 排查 Gateway Goroutine 泄漏与 GC 停顿
- [ ] 使用 Valgrind / ASan 验证 C++ 房间销毁零内存泄漏
- [ ] 在 Linux 云服务器应用 `deploy/linux/sysctl-tuning.conf`，通过 Docker Compose + Nginx(HTTPS/WSS) + Prometheus/Grafana 部署上线
