# 开源项目学习与可复用轮子指南

做 `xiangqi-arena` 时，最忌讳两种极端：**全靠手搓导致烂尾**，或 **全套黑盒框架导致面试答不出底层原理**。
本文档按技术栈整理了**可直接集成复用的工业级轮子**与**值得源码精读的标杆开源项目**，并给出「自研 vs 复用」的边界建议。

---

## 一、 核心原则：哪些自己写，哪些用轮子？

| 模块 | 建议策略 | 原因（面试价值最大化） |
| :--- | :--- | :--- |
| **揭棋/象棋规则 (`IGameLogic`) & 防透视快照** | **核心自研** | 项目灵魂与面试必问亮点，代码量可控且最体现设计模式与安全意识 |
| **Linux `epoll` + `timerfd` 时间轮** | **核心自研** | 展示 Linux 系统编程与高并发定时器设计功底 |
| **揭棋 AI 搜索 (Alpha-Beta / ISMCTS / Zobrist)** | **核心自研**（参考开源引擎思路） | 不完全信息博弈核心亮点，极适合用 `perf` 做热点优化 |
| **ELO 动态扩圈匹配 + AI 机器人兜底** | **核心自研**（参考 Open Match 抽象） | 游戏服务端核心业务，代码清晰、易于压测与讲解 |
| **RPC 通信 & 协议序列化** | **直接复用** (`gRPC` + `Protobuf`) | 工业标准，避免把精力耗在粘包拆包和跨语言序列化兼容上 |
| **日志 / 监控 / 测试 / 内存分配器** | **直接复用** (`spdlog` / `zap` / `Prometheus` / `GTest`) | 体现现代工程规范与可观测性意识 |
| **数据库 / 缓存 / 分布式锁驱动** | **直接复用** (`go-redis` / `database/sql`) | 重点放在事务边界、条件更新、幂等设计与缓存一致性 |

---

## 二、 棋类引擎与不完全信息博弈 AI（垂类必看）

| 项目 | 语言 | 定位 | 推荐学习 / 借鉴点 |
| :--- | :--- | :--- | :--- |
| **[Pikafish (皮卡鱼)](https://github.com/official-pikafish/Pikafish)** | C++20 | 开源最强中国象棋引擎（基于 Stockfish） | 位棋盘（Bitboard）、Magic Bitboard 车炮走法生成、Alpha-Beta + PVS + LMR 剪枝、Zobrist 置换表、Lazy SMP 多线程并行搜索 |
| **[ElephantEye (象眼)](https://github.com/xqbase/eleeye)** | C++ | 经典开源中国象棋引擎 | 代码精炼易懂，非常适合作为象棋/揭棋着法生成、将军/长将判例与传统启发式评估的入门参考源码 |
| **[Fairy-Stockfish](https://github.com/fairy-stockfish/Fairy-Stockfish)** | C++ | 多变体棋类统一引擎 | 支持象棋、暗棋、揭棋等多种变体，重点学习其**多棋类规则抽象与配置驱动扩展设计**（对应本项目的 `IGameLogic`） |
| **[OpenSpiel (Google DeepMind)](https://github.com/google-deepmind/open_spiel)** | C++ / Python | 博弈论与强化学习框架 | 内置 **ISMCTS（信息集蒙特卡洛树搜索）** 与 CFR 算法标准实现，重点学习如何处理不完全信息状态采样（Determinization） |

---

## 三、 C++20 / Linux 服务端与高性能基础设施

### 1. 值得源码精读的标杆项目
| 项目 | 定位 | 推荐学习重点 |
| :--- | :--- | :--- |
| **[muduo (陈硕)](https://github.com/chenshuo/muduo)** | Linux C++ 多线程网络库教科书 | One Loop Per Thread Reactor 模型、`epoll` + `eventfd` + `timerfd` 封装、时间轮踢空闲连接、Buffer 设计。面试被问 Linux 网络编程时极高含金量 |
| **[Apache brpc](https://github.com/apache/brpc)** | 百度开源工业级 C++ RPC 框架 | 大厂游戏/后端高频使用；学习 bthread M:N 用户态协程、高并发连接复用、内置 HTTP `/status` 与 CPU/Heap 火焰图诊断页设计 |
| **[Sogou Workflow](https://github.com/sogou/workflow)** | 搜狗开源 C++ 异步任务流引擎 | 任务 DAG 编排、异步网络与计算线程池解耦思想 |

### 2. 推荐直接集成复用的 C++ 轮子
| 库名 | 用途 | 在本项目中的落地场景 |
| :--- | :--- | :--- |
| **[gRPC](https://github.com/grpc/grpc) + [Protobuf](https://github.com/protocolbuffers/protobuf)** | 跨语言 RPC & 序列化 | `Go Gateway/Match` 与 `C++ Battle/AI` 通信；双向流推送读秒超时与 AI 自动落子 |
| **[spdlog](https://github.com/gabime/spdlog) + [fmt](https://github.com/fmtlib/fmt)** | 高性能异步日志与格式化 | 战斗服开启异步日志模式，避免磁盘 I/O 抖动拖慢房间逻辑 |
| **[GoogleTest](https://github.com/google/googletest) + [Google Benchmark](https://github.com/google/benchmark)** | 单元测试 & 微基准测试 | 编写揭棋规则单测（防透视、蹩马腿、将帅对面）及 AI 走法生成/棋盘拷贝的纳秒级性能对比 |
| **[Abseil-cpp](https://github.com/abseil/abseil-cpp)** | Google C++ 基础库 | `absl::flat_hash_map`（开放寻址哈希表）替代 `std::unordered_map` 提升房间表与缓存命中率 |
| **[prometheus-cpp](https://github.com/jupp0r/prometheus-cpp)** | C++ 指标埋点 | 给 `battle_server` 暴露 `/metrics`（活跃房间数、时间轮触发延迟、每步裁决耗时） |
| **[jemalloc](https://github.com/jemalloc/jemalloc) / [mimalloc](https://github.com/microsoft/mimalloc)** | 高性能内存分配器 | 生产部署通过 `LD_PRELOAD` 替换默认 `glibc malloc`，降低高并发房间创建/销毁导致的内存碎片 |

---

## 四、 Go 高并发游戏服务端与微服务生态

### 1. 值得参考的游戏服务端框架（学架构思想）
| 项目 | 定位 | 推荐学习重点 |
| :--- | :--- | :--- |
| **[Pitaya (TopFreeGames)](https://github.com/topfreegames/pitaya)** | 生产级 Go 分布式游戏服务端框架（演化自 Nano） | Gateway（Frontend）与业务服（Backend）分离、Session 绑定与路由、广播推送、服务发现与热扩缩容 |
| **[Due](https://github.com/dobyte/due)** / **[Cherry](https://github.com/cherry-game/cherry)** | 国内主流 Go 游戏框架（Actor / 分布式集群） | 房间路由、消息编解码封包、分布式 Gate + Node 架构，贴合国内棋牌/休闲游戏厂实践 |
| **[Open Match (Google / Unity)](https://github.com/googleforgames/open-match)** | 开源游戏匹配框架 | 学习其 `Ticket -> Pool -> MatchFunction -> Assignment` 分层抽象，用于打磨本项目的 ELO 动态扩圈匹配服 |
| **[gnet](https://github.com/panjf2000/gnet)** + **[gobwas/ws](https://github.com/gobwas/ws)** | 高性能事件驱动网络库 + 零拷贝 WS | 进阶优化参考：对比标准 `gorilla/websocket`（每连接 2 个 Goroutine），研究如何用 epoll 事件驱动把单机并发连接内存压到极致 |

### 2. 推荐直接集成复用的 Go 轮子
| 库名 | 用途 | 在本项目中的落地场景 |
| :--- | :--- | :--- |
| **[gorilla/websocket](https://github.com/gorilla/websocket)** 或 **[coder/websocket](https://github.com/coder/websocket)** | WebSocket 长连接 | Gateway 接入 H5 客户端（前期推荐先用这两个稳定落地，第 6 周压测后再做 `gobwas/ws` 对比优化） |
| **[go-redis/v9](https://github.com/redis/go-redis)** | Redis 客户端 | 聊天室 Pub/Sub、排行榜 ZSET、皮肤缓存、AI 复盘 Stream 队列 |
| **[redsync](https://github.com/go-redsync/redsync)** | Redis 分布式锁 | 商城皮肤兑换防并发连点（结合 MySQL 条件更新做双保险） |
| **[uber-go/zap](https://github.com/uber-go/zap)** | 零分配结构化日志 | Gateway / Match / Shop 生产级高性能 JSON 日志 |
| **[golang-jwt/jwt](https://github.com/golang-jwt/jwt)** | JWT 鉴权 | Lobby 签发令牌、Gateway 握手校验身份 |
| **[prometheus/client_golang](https://github.com/prometheus/client_golang)** | 指标监控 | 暴露在线连接数、匹配平均耗时、商城 QPS、gRPC P99 延迟 |
| **[golang.org/x/sync/errgroup](https://pkg.go.dev/golang.org/x/sync/errgroup)** | 并发编排 | 压测机器人集群与多微服务优雅启动/退出 |

---

## 五、 前端 H5 与工程化工具链

| 项目 | 用途 | 推荐理由 |
| :--- | :--- | :--- |
| **[Buf](https://github.com/bufbuild/buf) + [protobuf-es](https://github.com/bufbuild/protobuf-es)** | Protobuf Lint / Breaking Check / TS 生成 | 现代 Protobuf 工具链，比原生 `protoc` 更方便管理多语言生成，还能做协议向后兼容性检查 |
| **[Konva.js](https://github.com/konvajs/konva)** 或 **[PixiJS](https://github.com/pixijs/pixijs)** | H5 2D Canvas 渲染引擎 | 原生 Canvas 跑通 MVP 后，如想做出媲美《天天象棋》的翻子翻转动画、吃子特效、动态棋盘皮肤，可平滑切入 |
| **[FlameGraph](https://github.com/brendangregg/FlameGraph)** | Linux 性能火焰图 | 第 6 周配合 `perf record -F 99 -g` 可视化 C++ 房间服与 AI 搜索的 CPU 热点 |
| **[k6 (Grafana)](https://github.com/grafana/k6)** | 开源 WebSocket/HTTP 压测工具 | 可与本项目自研的 Go `loadtest` 机器人互相对照验证压测数据 |

---

## 六、 推荐阅读顺序（结合 6 周开发节奏）

1. **第 1~2 周（打牢规则与通信）**：翻阅 `ElephantEye` 走法规则 + `gRPC-C++` 官方异步/回调示例 + `gorilla/websocket` Chat Demo。
2. **第 3 周（高并发与 Linux 底层）**：精读 `muduo` 的 `TimerQueue`（`timerfd` + `epoll`）与 `Pitaya` 的 Gateway Session 管理，参考 `Open Match` 完善匹配池。
3. **第 4 周（商城与揭棋 AI）**：参考 `redsync` 分布式锁设计；研读 `Pikafish` 的 Zobrist/Alpha-Beta 置换表结构与 `OpenSpiel` 的 ISMCTS 思路。
4. **第 5~6 周（扩展与压测调优）**：对照 `Fairy-Stockfish` 检查 `IGameLogic` 扩展性；使用 `Google Benchmark` + `FlameGraph` + `pprof` + `Prometheus/Grafana` 输出量化性能优化报告。
