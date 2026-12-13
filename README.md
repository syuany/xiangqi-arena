# Xiangqi Arena

基于 **C++20 + Go + Vue 3** 的在线象棋/揭棋竞技平台。首发支持**揭棋（不完全信息博弈）**，规则层抽象 `GameLogic` 接口，支持后续扩展标准象棋与翻翻棋。

## 核心架构

- **前端（Vue 3 + TypeScript + Canvas）**：揭棋对弈、人机与 PVP 房间、复盘分析、皮肤商城与背包、壁纸库与收藏、账号/游客系统、移动端适配。
- **Go 接入与业务层**：Gateway（WebSocket、房间会话、鉴权、商城/背包、房间聊天、复盘分析、壁纸代理）与 Match / Lobby / Shop 模块。
- **C++20 战斗层**：Linux Battle 房间服（gRPC + `epoll`/`timerfd` 计时与状态机 + 揭棋规则与防透视权威校验）；AI 引擎对接开源 **PikaJieQi**（UCI 协议）。

## 目录结构

```text
xiangqi-arena/
├── proto/        # Protobuf / gRPC 协议定义
├── server-go/    # Go 接入与业务服务
├── server-cpp/   # C++20 规则引擎与 Battle 房间服
├── web-client/   # H5 前端 (Vue 3 + TypeScript + Vite)
├── deploy/       # Docker Compose / Nginx / Prometheus 配置
└── scripts/      # 依赖安装与构建脚本
```

## 快速开始（Linux / WSL）

```bash
# 1. 安装依赖并生成协议代码
./scripts/dev_linux_deps.sh && make proto

# 2. 编译后端服务
make build-go && make build-cpp

# 3. 启动前端开发服务器
cd web-client && npm install && npm run dev
```

## 文档导航

- [系统架构设计](docs/ARCHITECTURE.md)
- [部署、服务器迁移与集群扩容指南](docs/DEPLOYMENT_AND_SCALING.md)
- [运维与手动维护指南](docs/MAINTENANCE.md)
- [里程碑与路线图](docs/ROADMAP.md)
- [Google 代码规范落地指南](docs/STYLE_ADOPTION.md)
- [开源项目致谢与技术选型](docs/OPEN_SOURCE_REFERENCES.md)

## 开源致谢

- **AI 引擎**：[Pikafish](https://github.com/official-pikafish/Pikafish) / PikaJieQi（GPL-3.0）
- **棋类音效**：[lichess-org/lila](https://github.com/lichess-org/lila/tree/master/public/sound)
- **壁纸来源**：Bing 每日壁纸、Wallhaven
- **中文字体**（开源/免费商用子集化 WOFF2）：[思源宋体 (Noto Serif SC)](https://github.com/adobe-fonts/source-han-serif)、江西拙楷 (Jiangxi Zhuokai)、[马善政毛笔楷书 (Ma Shan Zheng)](https://github.com/google/fonts/tree/main/ofl/mashanzheng)
- **代码规范**：[Google Style Guides](https://github.com/google/styleguide)（CC-BY-3.0）
- **基础框架**：Vue 3、TypeScript、Vite、Go、gRPC、Protobuf、Prometheus
