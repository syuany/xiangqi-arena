# 开源项目致谢与技术选型参考

本文档记录 `xiangqi-arena` 实际集成的开源组件与在架构/算法设计中参考的标杆开源项目，明确「核心自研 vs 工业级复用」边界。

---

## 一、核心原则：自研与复用边界

| 模块 | 策略 | 说明 |
| :--- | :--- | :--- |
| **揭棋规则 (`GameLogic`) & 防透视快照** | **核心自研** | 权威规则校验、密码学洗牌、暗子脱敏快照与多棋类抽象 |
| **Linux `epoll` + `timerfd` 时间轮** | **核心自研** | 单线程事件循环统一管理步时、局时与掉线超时 |
| **ELO 动态扩圈匹配 + 拟人化兜底** | **核心自研** | 分时段扩圈匹配与超时 AI 机器人分配 |
| **揭棋 AI 博弈引擎 (PikaJieQi)** | **集成复用** | 通过标准 UCI 子进程协议对接开源强引擎 PikaJieQi，兼顾棋力与可维护性 |
| **RPC 通信 & 协议序列化** | **直接复用** | `gRPC` + `Protobuf` 承载 Go Gateway 与 C++ `battle_server` 内部通信 |
| **日志 / 监控 / 测试 / 存储驱动** | **直接复用** | `spdlog` / `zap` / `Prometheus` / `GoogleTest` / `go-redis` / `go-sql-driver/mysql` |

---

## 二、已集成的开源组件与资源

### 1. AI 引擎与棋类素材
| 项目 | 协议 | 在本项目中的落地场景 |
| :--- | :--- | :--- |
| **[Pikafish](https://github.com/official-pikafish/Pikafish) / PikaJieQi** | GPL-3.0 | 揭棋人机对弈（入门/进阶/大师）、对局提示与复盘局面 AI 分析（Go `PikafishAIClient` UCI 对接） |
| **[lichess-org/lila](https://github.com/lichess-org/lila/tree/master/public/sound)** | AGPL-3.0 | 走子、吃子、将军、胜负等对弈音效素材 |
| **Bing 每日壁纸 / Wallhaven** | 公开 API | 对局室壁纸库远端数据源（通过 Go Gateway SSRF 防护代理 + 必应每日元数据归档访问） |
| **[Noto Serif SC / 思源宋体](https://github.com/adobe-fonts/source-han-serif)** | SIL OFL 1.1 | 首页棋类卡片、敬请期待页与人机准备卡标题子集化 WebFont（`NotoSerifSC-Subset.woff2`） |
| **[Jiangxi Zhuokai / 江西拙楷](https://www.zcool.com.cn/work/ZNDg3MTQzMDg=.html)** | 免费商用 | 全站主操作大按钮（登录、注册、重新连接、进入房间、创建/加入房间、开始、取消准备、再来一局、退出房间等）子集化 WebFont（`JiangxiZhuokai-Subset.woff2`） |
| **[Ma Shan Zheng / 马善政毛笔楷书](https://github.com/google/fonts/tree/main/ofl/mashanzheng)** | SIL OFL 1.1 | 棋盘内朱砂做旧仿真「已准备」印章子集化 WebFont（`MaShanZheng-Subset.woff2`） |

### 2. C++20 服务端依赖（`server-cpp/`）
| 库名 | 用途 | 落地场景 |
| :--- | :--- | :--- |
| **[gRPC](https://github.com/grpc/grpc) + [Protobuf](https://github.com/protocolbuffers/protobuf)** | 跨语言 RPC & 序列化 | `battle_server` gRPC 房间服务与 `StreamRoomEvents` 事件推送 |
| **[nlohmann/json](https://github.com/nlohmann/json)** | C++ JSON 解析与序列化 | `battle_bridge` JSON-Line 跨平台桥接协议（无异常模式 `allow_exceptions=false`） |
| **[spdlog](https://github.com/gabime/spdlog) + [fmt](https://github.com/fmtlib/fmt)** | 高性能日志与格式化 | `battle_server` 结构化启动、运行与停机日志 |
| **[GoogleTest](https://github.com/google/googletest)** | 单元测试 | `jieqi_logic_test`、`room_manager_test`、`timing_wheel_test` 全量单测（Debug + ASan/UBSan） |

### 3. Go 业务与网关依赖（`server-go/`）
| 库名 | 用途 | 落地场景 |
| :--- | :--- | :--- |
| **[gorilla/websocket](https://github.com/gorilla/websocket)** | WebSocket 长连接 | Gateway H5 接入、单写协程 `writePump` 与顶号踢人 |
| **[go-sql-driver/mysql](https://github.com/go-sql-driver/mysql)** | MySQL 驱动 | 用户档案、积分钱包条件更新、皮肤背包、幂等订单与对局记录 |
| **[go-redis/v9](https://github.com/redis/go-redis)** | Redis 客户端 | 聊天 Pub/Sub、ELO 排行榜 ZSET、皮肤缓存与商城分布式锁 |
| **[uber-go/zap](https://github.com/uber-go/zap)** | 结构化日志 | `internal/logging` 统一 JSON 日志输出 |
| **[golang-jwt/jwt/v5](https://github.com/golang-jwt/jwt)** | JWT 鉴权 | `internal/lobby/auth.go` HS256 令牌签发与强校验 |
| **[prometheus/client_golang](https://github.com/prometheus/client_golang)** | 指标监控 | `internal/metrics` 在线连接、活跃房间、落子延迟与商城指标（`GET /metrics`） |

### 4. 前端与工程规范
| 项目 | 落地场景 |
| :--- | :--- |
| **Vue 3 + TypeScript + Vite** | `web-client/` 棋盘 Canvas 渲染、大厅/房间交互、商城/背包、复盘与壁纸系统 |
| **[Google Style Guides](https://github.com/google/styleguide)**（CC-BY-3.0） | 本地存档于 `docs/styleguide/`，配合 `docs/STYLE_ADOPTION.md` 与 `make lint` 落地 C++ / Go / TS / Shell 规范 |

---

## 三、架构与算法参考项目

| 项目 | 定位 | 借鉴要点 |
| :--- | :--- | :--- |
| **[ElephantEye (象眼)](https://github.com/xqbase/eleeye)** | 经典开源中国象棋引擎 | 象棋着法生成、将军与长将判例参考 |
| **[Fairy-Stockfish](https://github.com/fairy-stockfish/Fairy-Stockfish)** | 多变体棋类统一引擎 | 多棋类规则抽象思路（对应 `GameLogic` 接口设计） |
| **[muduo (陈硕)](https://github.com/chenshuo/muduo)** | Linux C++ 多线程网络库 | Reactor 模型与 `epoll` + `timerfd` 时间轮定时器封装 |
| **[Open Match](https://github.com/googleforgames/open-match)** | 开源游戏匹配框架 | 匹配池分层与动态扩圈匹配思想 |
| **[Pitaya](https://github.com/topfreegames/pitaya)** | Go 分布式游戏服务端框架 | Gateway 会话管理、指令路由与广播推送模式 |
