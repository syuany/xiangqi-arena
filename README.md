# Xiangqi Arena (多棋类在线竞技平台 · 揭棋首发)

面向真实商业棋牌/休闲竞技服务端架构设计的 **C++20 + Go + Linux** 混合技术栈页游项目，对标《天天象棋》。首发核心玩法为**揭棋（不完全信息博弈）**，并在核心规则层抽象 `GameLogic` 接口，平滑扩展**标准象棋**与**翻翻棋**。

## 核心亮点

- **Go + C++ 工业级微服务分层**
  - **Go 接入与业务层**：Gateway（WebSocket 长连接 / 心跳 / 顶号踢人）、Match（ELO 动态扩圈 + AI 机器人兜底）、Lobby（鉴权 / Redis PubSub 聊天 / 排行榜 / 异步大模型复盘）、Shop（积分钱包 / 皮肤商城 / 分布式锁与幂等扣款）。
  - **C++20 Linux 核心战斗与计算层**：Battle 房间服（gRPC + Linux `epoll`/`timerfd` 时间轮读秒 + 状态机 + 断线快照）、ChessAI 引擎（Alpha-Beta / ISMCTS + Zobrist 置换表 + 多线程搜索）。
- **揭棋服务端绝对权威 & 防透视（Fog of War）**：所有暗子真实身份仅驻留 C++ 房间服内存，下发快照统一脱敏为 `PIECE_HIDDEN`，仅在合法翻子/走子校验通过后广播翻开结果。
- **Linux 工程化与可观测性**：`sysctl` 内核调优、systemd 守护、Docker Compose + Nginx（WS 反代）+ Prometheus/Grafana、Go 并发压测机器人、`perf` + FlameGraph / `pprof` / ASan 剖析指南。

## 目录结构

```text
xiangqi-arena/
├── docs/                  # 架构设计文档与 6 周开发里程碑
├── proto/                 # Protobuf + gRPC 统一协议定义 (Single Source of Truth)
│   ├── common/            # 棋类枚举、坐标、棋子(含 PIECE_HIDDEN)、皮肤、错误码
│   ├── client/            # H5 <-> Gateway WebSocket 协议
│   └── internal/          # Go <-> C++ 内部 gRPC 服务协议
├── server-go/             # Go 业务与接入层 (gateway / match / lobby / shop / loadtest)
├── server-cpp/            # C++20 核心战斗引擎、Linux 房间服与揭棋 AI 引擎
├── web-client/            # H5 前端骨架 (Vue 3 + TypeScript + Vite + Canvas)
├── deploy/                # Docker Compose / MySQL DDL / Nginx / Prometheus / Linux 调优
└── scripts/               # Linux 依赖安装与 Protobuf 代码生成脚本
```

## 快速开始（Linux / WSL 推荐）

> 服务端按纯 Linux（`epoll` / `timerfd` / gRPC）设计，建议在 WSL2 (Ubuntu 22.04/24.04) 或 Linux 云主机上进行 C++ 编译与压测。

1. **安装 Linux 开发依赖**
   ```bash
   chmod +x scripts/*.sh
   ./scripts/dev_linux_deps.sh
   ```
2. **生成 Go / C++ Protobuf & gRPC 代码**
   ```bash
   make proto
   ```
3. **启动基础设施（MySQL / Redis / Prometheus / Grafana）**
   ```bash
   make infra-up
   ```
4. **编译 Go 与 C++ 服务**
   ```bash
   make build-go
   make build-cpp
   ```
5. **启动 H5 前端开发服务器**
   ```bash
   cd web-client && npm install && npm run dev
   ```

## 文档导航

- 架构与核心机制设计：[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)
- 6 周分阶段开发与压测路线图：[docs/ROADMAP.md](docs/ROADMAP.md)
- Google 代码规范落地指南：[docs/STYLE_ADOPTION.md](docs/STYLE_ADOPTION.md)（完整官方规范见 [docs/styleguide/](docs/styleguide/)）
- 开源项目学习与可复用轮子指南：[docs/OPEN_SOURCE_REFERENCES.md](docs/OPEN_SOURCE_REFERENCES.md)

## 公开资源与致谢 (Open-Source Credits)

本项目在开发与体验打磨过程中使用或参考了以下优秀的开源项目与公开免费素材，特此致谢：

- **揭棋 AI 引擎 — PikaJieQi / Pikafish**
  - 来源：[Pikafish](https://github.com/official-pikafish/Pikafish) 及其揭棋分支 PikaJieQi（基于 Stockfish / NNUE 架构的中国象棋与揭棋开源引擎，GPL-3.0 许可）。
  - 用途：作为高强度揭棋对弈与复盘分析的可选后端 AI 引擎（通过 UCI/管道桥接调用，未启用时自动回退至本项目自研 C++20 Alpha-Beta / ISMCTS 引擎）。
- **棋类实录音效 — Lichess (`lila`)**
  - 来源：[lichess-org/lila](https://github.com/lichess-org/lila/tree/master/public/sound)（`lisp` 与 `standard` 主题音效包）。
  - 用途：用于落子、吃子、选中、翻棋、将军提醒及终局胜负的实木质感音效。
- **高清桌面壁纸（如启用）— Unsplash**
  - 来源：[Unsplash](https://unsplash.com/)（Unsplash License，免费商用高清摄影作品）。
  - 用途：对局室可选背景壁纸。
- **工程规范 — Google Style Guides**
  - 来源：[google/styleguide](https://github.com/google/styleguide)（CC-BY-3.0），详见 [docs/styleguide/](docs/styleguide/)。
- **核心开源框架与依赖**
  - 前端：Vue 3、TypeScript、Vite；后端：Go、gorilla/websocket、go-redis、zap、Prometheus、gRPC / Protobuf。
