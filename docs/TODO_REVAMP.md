# Xiangqi Arena 体验与引擎重构 TODO 清单

根据实机试玩反馈，整理以下 6 大重构任务，采用双 Agent 模式逐项开发并经过严格 Code Review + 双平台验证后规范提交：

## TODO 清单

- [x] **TODO 1：AI 引擎切换为 Pikafish (`jieqi_old`)（参考 `mistboard-jieqi`）**
  - 新增 `scripts/build_pikafish_jieqi.sh` 从 `official-pikafish/Pikafish` (`jieqi_old` 分支) 构建独立 UCI 引擎 `PikaJieQi`（`USE_NNUEEVAL 0`，零外部网络依赖）。
  - 在 `server-go/internal/rpc/` 实现脱敏 `RoomSnapshot -> Pikafish Jieqi FEN` 与 UCI 走法互转（严守 Fog-of-War，绝不透视暗子），实现持久化 UCI 进程客户端 `PikafishAIClient`（支持入门/进阶/大师三档搜索预算、胜率解析、超时 `stop` 与崩溃自愈）及完整单元测试。
  - `cmd/gateway` 默认支持 `AI_BACKEND=pikafish`（配置 `PIKAFISH_BIN` 启用，未配置时平滑回退到现有 C++ AI）。

- [x] **TODO 2：人机对战模式取消限时**
  - C++ `Room` (`room.h/.cc`) 支持 `step_timeout_ms == 0 && total_timeout_ms == 0` 无限时模式（不挂步时/总局时定时器，不扣局时，不触发超时判负）。
  - 同步适配 `battle_service.cc`、`bridge_main.cc`、`grpc_battle_client.go`、`gateway/server.go`（PvE 人机房自动传入无限时配置），前端人机对局隐藏倒计时并标注「不限时」。
  - 补充 C++ 与 Go 单元测试覆盖人机无限时对局。

- [x] **TODO 3：1:1 复刻 `ref/1.jpg` & `ref/2.jpg` 静态棋盘与棋子图片资产（支持皮肤目录换肤）**
  - 在 `web-client/public/assets/skins/` 下生成静态图片皮肤包（经典木纹 1:1 复刻 `ref/1.jpg` 明子 + `ref/2.jpg` 回纹旋木暗子 + 暖木纹棋盘；同步生成青花瓷/墨玉棋盘与翡翠/玄铁棋子静态皮肤包，目录化方便后续继续扩充皮肤）。
  - 重构 `web-client/src/game/boardRenderer.ts` 使用静态图片资源加载与缓存绘制棋盘与明/暗子，简化落子与选中反馈（去花哨特效）。

- [x] **TODO 4：吃子记录参考 `ref/3.jpg` 在棋盘上下方紧凑展示**
  - 在棋盘正上方（对手信息条）与正下方（己方信息条）直接渲染一排紧凑的迷你静态棋子图片吃子栏（暗子区分暗色样式），移除旧版冗杂吃子区块。

- [x] **TODO 5：移除前端「对局动态」，改为后台 AI 友好型完整对局记录与复盘导出**
  - 前端彻底删除「对局动态」面板。
  - 后端新增 `server-go/internal/replay/`，自动记录完整对局结构化 JSON（含 `match_id`、`initial_fen`、每步 `ply`/`side`/`uci`/`fen_before`/`fen_after`/`revealed_piece`/`captured_piece`/`is_check`/`timestamp_ms`、胜负与原因，直接兼容 Pikafish 复盘与大模型分析），持久化到 `REPLAY_DIR` 并暴露 `GET /api/replays` 与 `GET /api/replays/{match_id}`。
  - 前端提供极简「保存棋谱」按钮，支持随时导出完整 JSON 棋谱用于复盘。

- [x] **TODO 6：极简克制 UI 重做（默认暗色 + 亮暗切换 + 透明黑白矢量右侧栏 + 极简导航栏）**
  - 彻底移除界面中的 `已连接 ws://...` 与调试连接栏。
  - 重做顶部极简导航栏（低饱和单色风格，去五颜六色配色），新增亮/暗主题切换按钮（默认暗色，持久化 `localStorage`）。
  - 新增页面右侧透明侧栏（默认展开，可一键隐藏），全部使用黑白/灰色矢量 SVG 图标 + 简短文字（「账号」「建房」「进房」「排行」「聊天」「商城」），点击弹出简洁克制的功能抽屉。
  - 全部通过 Google 代码规范检查与 Code Review 后，重新部署到 `azure-dev` 验证上线。
