# Xiangqi Arena 里程碑与路线图

## 已完成里程碑

### 1. C++20 规则引擎与 Linux 战斗服 (`server-cpp/`)
- [x] `JieqiLogic` 权威揭棋规则：密码学洗牌（`getrandom(2)` / 跨平台回退）、暗子初位走法、翻子后按真实身份走子、送将拦截、将军/将死/困毙判定、Fog-of-War 快照脱敏
- [x] `server-cpp/common` 分层时间轮（Linux `epoll` + `timerfd`），统一管理步时、总局时与掉线超时判负
- [x] `battle_server` gRPC 服务（`CreateRoom / GetSnapshot / SubmitMove / Resign / UpdatePresence / StreamRoomEvents`）与跨平台 JSON-Line `battle_bridge`
- [x] `jieqi_logic_test`、`room_manager_test`、`timing_wheel_test` 全量 GTest 单元测试并通过 ASan + UBSan 校验

### 2. Go 统一接入与业务网关 (`server-go/`)
- [x] `cmd/gateway` 统一网关：WebSocket 长连接、心跳保活、顶号踢人 (`KickOutNotify`)、断线重连全量快照恢复、静态 H5 资源分层缓存托管
- [x] 账号与游客系统：注册/登录/图形验证码、游客原地升级、HS256 JWT 鉴权、7 天未活跃游客自动清理
- [x] 匹配与对局：ELO 动态扩圈匹配池、好友建房（含准备/改时控/再来一局）、悔棋/求和协商、房间与世界聊天、ELO 排行榜
- [x] 商城与背包：MySQL 8 + Redis 7 持久化与缓存、分布式锁 + 条件更新防负积分、幂等订单、棋盘/棋子多套皮肤、改名卡消耗品与隐藏礼品码审计
- [x] AI 与复盘：UCI 对接开源 **PikaJieQi**（入门/进阶/大师、对局提示、只读复盘局面分析）、对局落盘记录与 REST 复盘导出
- [x] 壁纸代理：Wallhaven / Bing 代理、SSRF 防护、有界内存 LRU 图片缓存、必应每日元数据自动归档 (`DATA_DIR/bing_wallpapers.json`) 与分页查询

### 3. H5 前端与工程化 (`web-client/`)
- [x] Vue 3 + TypeScript + Canvas 9×10 棋盘（多套皮肤渲染、音效、轨迹高亮、吃子池、移动端响应式适配）
- [x] iTab 风格对局室壁纸库（Wallhaven / 必应归档分页 / 纯色 / 我的收藏、滑动窗口预解码、棋盘透明度调节、右键菜单）
- [x] Google 代码规范落地（`docs/STYLE_ADOPTION.md`、`make fmt`、`make lint`）与 Prometheus 指标暴露（`/metrics`）

---

## 后续规划

- [ ] **多棋类扩展**：实现 `XiangqiLogic`（标准象棋）与 `BanqiLogic`（翻翻棋），前端增加模式切换入口
- [ ] **压测与性能剖析**：完善 `server-go/tools/loadtest` 并发机器人压测，结合 `perf` + FlameGraph（C++）与 `pprof`（Go）输出延迟与内存优化报告
- [ ] **生产安全加固**：配置 Nginx HTTPS/WSS 反向代理、严格 WebSocket Origin 校验与 Grafana 告警面板
