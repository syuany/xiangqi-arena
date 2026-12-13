# Xiangqi Arena 部署、服务器迁移与集群扩容指南

本文档面向生产上线与演进需求，覆盖 **单机 Docker 一行部署**、**平滑迁移至更高配置服务器（Scale-Up）** 以及 **演进至多节点高可用集群 / Kubernetes（Scale-Out）** 的完整操作与架构方案。

---

## 目录

1. [新服务器一行部署（Docker Compose）](#1-新服务器一行部署docker-compose)
2. [迁移至更高性能服务器（Scale-Up 垂直扩容）](#2-迁移至更高性能服务器scale-up-垂直扩容)
3. [高配单机参数调优与容量对照表](#3-高配单机参数调优与容量对照表)
4. [演进至多节点集群与 K8s（Scale-Out 水平扩容）](#4-演进至多节点集群与-k8sscale-out-水平扩容)
5. [多节点集群化代码演进清单](#5-多节点集群化代码演进清单)
6. [上线与迁移 Checklist](#6-上线与迁移-checklist)

---

## 1. 新服务器一行部署（Docker Compose）

### 1.1 服务器环境初始化（Ubuntu 22.04 / 24.04）

```bash
# 1. 安装 Docker 与 Compose 插件
curl -fsSL https://get.docker.com | sudo sh
sudo usermod -aG docker "$USER"
# 重新登录 SSH 使 docker 组生效

# 2. 拉取代码
git clone <YOUR_REPO_URL> ~/xiangqi-arena
cd ~/xiangqi-arena

# 3. 应用高并发内核调优与文件描述符上限
sudo cp deploy/linux/sysctl-tuning.conf /etc/sysctl.d/99-xiangqi-arena.conf
sudo sysctl --system
echo -e "* soft nofile 65535\n* hard nofile 65535" | sudo tee /etc/security/limits.d/99-xiangqi-nofile.conf
```

### 1.2 配置生产环境变量

```bash
cp deploy/.env.example deploy/.env
vim deploy/.env
```

务必修改以下生产密钥（禁止保留默认值）：
- `JWT_SECRET`：至少 32 位高熵随机字符串（可用 `openssl rand -hex 32` 生成）
- `MYSQL_ROOT_PASSWORD` / `MYSQL_PASSWORD`：强密码
- `GF_SECURITY_ADMIN_PASSWORD`：Grafana 强密码
- `AI_WORKERS`：默认 `0`（自动匹配宿主机 CPU 核数）；若与数据库同机部署，建议设为 `核数 - 1` 或 `核数 / 2`，为网关与数据库预留算力

### 1.3 一行全栈构建并启动

```bash
# 启动核心全栈（MySQL 8 + Redis 7 + C++20 Battle + Go Gateway/H5/PikaJieQi + Nginx）
docker compose -f deploy/docker-compose.yml --env-file deploy/.env up -d --build

# （可选）同时启动 Prometheus + Grafana 监控栈
docker compose -f deploy/docker-compose.yml --env-file deploy/.env --profile monitoring up -d

# 验证服务健康
docker compose -f deploy/docker-compose.yml ps
curl -fsS http://127.0.0.1/healthz && echo " OK"
```

### 1.4 日常增量更新与回滚

```bash
# 仅更新 Go 网关与 H5 前端（~15s，不动 MySQL / Redis / Battle）
git pull && docker compose -f deploy/docker-compose.yml up -d --build --no-deps gateway

# 仅更新 C++ 战斗服（重建后重启 gateway 刷新 gRPC 连接）
git pull && docker compose -f deploy/docker-compose.yml up -d --build --no-deps battle \
  && docker compose -f deploy/docker-compose.yml restart gateway
```

> **生产推荐（CI/CD 镜像仓库模式）**：使用 GitHub Actions 构建并推送带版本号的镜像（如 `ghcr.io/<org>/xiangqi-gateway:v1.2.0`），线上服务器只需 `docker compose pull && docker compose up -d`，不占用线上 CPU 且支持 5 秒回滚到上一版本 Tag。

---

## 2. 迁移至更高性能服务器（Scale-Up 垂直扩容）

当现有服务器（例如 `2 vCPU / 4 GiB`）出现 CPU 瓶颈或需要升级至 `8 vCPU / 16 GiB` 等更高规格主机时，按以下 **5 步零丢数据迁移流程** 执行：

### 步骤 1：新服务器提前准备（零停机阶段）

在新服务器完成第 1 节的环境初始化、配置相同的 `deploy/.env`（特别注意 **`JWT_SECRET` 必须与旧机一致**，否则在线玩家 Token 会失效），并提前构建好镜像：

```bash
# 在新服务器上仅构建镜像并拉起基础设施空壳，暂不切入线上流量
docker compose -f deploy/docker-compose.yml --env-file deploy/.env build
docker compose -f deploy/docker-compose.yml --env-file deploy/.env up -d mysql redis
```

### 步骤 2：旧服务器进入短维护窗口（停写保护一致性）

为避免迁移期间产生增量写丢失，短暂停掉业务入口（通常维护窗口仅需 **1~3 分钟**）：

```bash
# 在旧服务器执行：停止入口与业务层，保留 MySQL 和 Redis 运行以导出数据
cd ~/xiangqi-arena
docker compose -f deploy/docker-compose.yml stop nginx gateway battle
```

### 步骤 3：旧服务器全量导出数据

```bash
# 在旧服务器执行
mkdir -p /tmp/xiangqi-migration

# 1. 导出 MySQL 完整数据库（含 user_profiles / match_settlements / user_wallets / user_inventory / shop_orders）
docker exec xiangqi-mysql mysqldump \
  --single-transaction --routines --triggers --hex-blob \
  -uxiangqi -pxiangqi_dev xiangqi_arena > /tmp/xiangqi-migration/xiangqi_arena.sql

# 2. 触发 Redis 落盘并拷贝持久化目录（排行榜 ZSET / 皮肤缓存）
docker exec xiangqi-redis redis-cli BGSAVE
sleep 2
docker cp xiangqi-redis:/data /tmp/xiangqi-migration/redis_data

# 3. 打包运行时数据与对局复盘目录
tar -czf /tmp/xiangqi-migration/app_files.tgz -C ~/xiangqi-arena data replays

# 4. 校验文件大小并传输至新服务器
ls -lh /tmp/xiangqi-migration/
scp -r /tmp/xiangqi-migration/ <NEW_SERVER>:/tmp/
```

### 步骤 4：新服务器导入恢复与验证

```bash
# 在新服务器执行
cd ~/xiangqi-arena

# 1. 导入 MySQL
docker exec -i xiangqi-mysql mysql -uxiangqi -pxiangqi_dev xiangqi_arena < /tmp/xiangqi-migration/xiangqi_arena.sql

# 2. 恢复 Redis 数据
docker compose -f deploy/docker-compose.yml stop redis
docker cp /tmp/xiangqi-migration/redis_data/. xiangqi-redis:/data/
docker compose -f deploy/docker-compose.yml start redis

# 3. 解压 data/ 与 replays/
tar -xzf /tmp/xiangqi-migration/app_files.tgz -C ~/xiangqi-arena

# 4. 启动全栈服务
docker compose -f deploy/docker-compose.yml --env-file deploy/.env up -d

# 5. 核对数据行数与健康检查
docker exec xiangqi-mysql mysql -uxiangqi -pxiangqi_dev xiangqi_arena \
  -e "SELECT COUNT(*) AS users FROM user_profiles; SELECT COUNT(*) AS wallets FROM user_wallets; SELECT COUNT(*) AS settlements FROM match_settlements;"
curl -fsS http://127.0.0.1/healthz && echo " OK"
```

### 步骤 5：切换流量与保留回滚窗口

- **切流量**：将域名 DNS A 记录（建议迁移前 24 小时把 TTL 调低至 `60s`）或云厂商弹性公网 IP（EIP）指向新服务器。
- **保留旧机 24~72 小时**：确认新机日志、Prometheus 指标、登录/对局/商城/复盘全部正常后再释放旧机；若出现异常，直接将 DNS/EIP 切回旧机并 `docker compose start` 即可回滚。

---

## 3. 高配单机参数调优与容量对照表

结合在 `2 vCPU / 3.8 GiB` 环境上的实测基线，不同规格单机推荐参数与预估承载上限如下：

| 服务器规格 | 推荐 `AI_WORKERS` | 推荐 `AI_QUEUE_SIZE` | MySQL Buffer Pool | Nginx `worker_connections` | 预估稳定在线 (WS) | 预估并发活跃房 | 预估 AI 吞吐 (`difficulty=1`) |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| **2 vCPU / 4 GiB**（当前实测） | `2` | `16` | `512M` | `4096` | 1,500 ~ 2,500 | 300 ~ 500 | ~1.9 req/s |
| **4 vCPU / 8 GiB** | `3` | `24` | `2G` | `8192` | 4,000 ~ 6,000 | 800 ~ 1,500 | ~2.9 req/s |
| **8 vCPU / 16 GiB** | `6` | `48` | `4G` | `16384` | 10,000 ~ 15,000 | 2,500 ~ 4,000 | ~5.8 req/s |
| **16 vCPU / 32 GiB** | `12` | `96` | `8G` | `32768` | 20,000 ~ 35,000 | 6,000 ~ 10,000 | ~11.5 req/s |

> **说明**：当单机在线超过 **10,000** 或 AI 复盘/人机算力需求激增时，继续堆单机性价比下降，应进入第 4 节的集群架构。

---

## 4. 演进至多节点集群与 K8s（Scale-Out 水平扩容）

### 4.1 四阶段演进架构

```text
阶段 1（< 2k 在线）   : 单机 Docker Compose（全组件同机）
         │
         ▼
阶段 2（2k ~ 10k 在线）: 存储与 AI 剥离
                        ├─ 云 RDS MySQL（主从）+ 云 Redis（主从/集群）
                        ├─ 对象存储 OSS/S3（存 replays/ 与头像）
                        └─ 独立 AI Worker 节点池（Lichess fishnet 模式）
         │
         ▼
阶段 3（10k ~ 100k+） : 全链路水平扩展集群
                        ┌───────────────────────────────────────┐
                        │  云 SLB / ALB / 多活 Nginx (HTTPS/WSS) │
                        └───────────────────┬───────────────────┘
                                            │
                        ┌───────────────────┼───────────────────┐
                        ▼                   ▼                   ▼
                  [Gateway-1]         [Gateway-2]         [Gateway-N]   (无状态 Go 集群)
                        │                   │                   │
             ┌──────────┼───────────────────┼───────────────────┼──────────┐
             ▼          ▼                   ▼                   ▼          ▼
        [Match 服]  [Battle-0]          [Battle-1]          [Battle-K]  [AI Worker 池]
       (全局匹配)   (房间分片 0)         (房间分片 1)         (房间分片 K) (独立算力集群)
             │          └─────────┬─────────┘                   │
             └────────────────────┼─────────────────────────────┘
                                  ▼
              [Redis 集群 (路由/PubSub/锁/榜)] + [MySQL 主从] + [OSS/S3]
```

### 4.2 各层集群化核心设计要点

#### 1. 接入层（SLB / Nginx / Envoy）
- 开启 **WebSocket 长连接支持**与长空闲超时（`proxy_read_timeout 3600s`），TLS 证书统一在 LB 层终结。
- 静态 H5 资源与皮肤/音效/字体直接上 **CDN + OSS/S3**，将 90%+ 静态带宽流量卸载出源站。

#### 2. Go Gateway 集群（无状态水平扩容）
- 多个 Gateway 副本并行部署，任意玩家连到任意节点均可工作（鉴权依赖无状态 HS256 JWT）。
- 跨节点通信全部走 Redis：
  - 世界聊天与房间广播 -> Redis Pub/Sub（项目已内置 `RedisChatBroker`）；
  - 排行榜 -> Redis ZSET（项目已内置 `RedisLeaderboard`）；
  - 商城防并发 -> Redis 分布式锁（项目已内置 `RedisLocker`）。

#### 3. C++20 Battle 战斗服集群（有状态分片路由）
- 象棋对局房间包含内存态棋盘、暗子真相与 `epoll + timerfd` 读秒时间轮，属于**有状态服务**，**同一 `room_id` 的所有请求必须路由到同一台 Battle 节点**。
- **推荐分片方案（目录路由表）**：
  1. 建房时，Match/Gateway 按各 Battle 节点当前房间数选取最轻节点（如 `battle-2:50051`），在 Redis 写入 `xiangqi:room_route:<room_id> = battle-2:50051`（TTL 2 小时）；
  2. 后续所有 `JoinRoom` / `SubmitMove` / `GetSnapshot` / `Resign` 均先查路由（本地 LRU 缓存 + Redis 兜底），直连对应 Battle 节点；
  3. 扩缩容或发布 Battle 节点时，先将该节点标记为 `draining`（不再分配新房间），等待存量对局自然结束后再优雅下线，实现**对局零中断滚动升级**。

#### 4. PikaJieQi AI 独立算力集群（Lichess `fishnet` 分布式模式）
- 当前项目已在单机内实现了 `AIWorkerPool` 三级优先级队列（`Realtime > Hint > Analysis`）。
- 扩大规模后，只需将 `AIWorkerPool` 封装为独立微服务 `ai-worker`（暴露 gRPC 接口或消费 Redis Stream / NATS 优先级队列），即可：
  - 部署在廉价高核计算节点（甚至 Spot 抢占式实例）上独立扩缩容；
  - 彻底隔离 AI 满载搜索对实时 PVP 对弈与网关延迟的影响。

#### 5. 存储层高可用
- **MySQL**：升级至云托管 RDS（主从高可用 + 自动每日备份 + 慢日志审计）；读写分离（复盘查询/后台统计走只读副本，登录/钱包/结算走主库）。
- **Redis**：升级至主从哨兵（Sentinel）或 Redis Cluster，开启 AOF 持久化。
- **复盘与静态文件**：`replays/<match_id>.json` 从本地磁盘迁移至对象存储（OSS / S3 / MinIO），实现多 Gateway 共享读取与无限容量扩展。

### 4.3 Kubernetes（K8s）编排映射参考

| 组件 | K8s 资源类型 | 弹性伸缩策略（HPA） | 关键配置 |
| :--- | :--- | :--- | :--- |
| **Go Gateway** | `Deployment` | CPU > 65% 或单 Pod WS 连接 > 3,000 | `terminationGracePeriodSeconds: 30`、`readinessProbe: /healthz`、`PodDisruptionBudget` |
| **C++ Battle** | `StatefulSet` + Headless Service | 按活跃房间数手动/定时扩容 | 固定域名 `battle-0.battle.svc:50051`；升级前先 Drain 停接新房 |
| **AI Worker** | `Deployment` | 按 `xiangqi_ai_queue_depth` 队列深度扩容 | 独立计算节点污点/亲和性，避免与 Gateway 混部 |
| **MySQL / Redis** | 云托管 RDS / ElastiCache | 云平台自动扩容 | 强烈不建议在生产自建有状态数据库 Pod |
| **监控告警** | `kube-prometheus-stack` | — | 采集 `/metrics`，配置 P99 延迟、错误率、AI 队列积压告警 |

---

## 5. 多节点集群化代码演进清单

当前仓库大部分外围模块已具备集群能力，真正部署 **多台 Gateway + 多台 Battle** 前，仅需按以下清单完成 5 处轻量改造：

| 模块 | 当前状态 | 集群化改造要点 |
| :--- | :--- | :--- |
| **聊天 / 排行榜 / 商城锁** | ✅ 已集群就绪 | 已原生基于 Redis Pub/Sub、ZSET、分布式锁与 MySQL 事务 |
| **UserStore 用户存储** | ⚠️ MySQL + 本地全量内存缓存 | 多 Gateway 场景下将 `GetByUID` 等改为 **Redis Cache-Aside + MySQL**（或写操作通过 Redis Pub/Sub 广播失效本地缓存），避免多节点数据不一致 |
| **Hub 跨节点顶号踢人** | ⚠️ 单机内存 `Hub` | 玩家登录时写入 Redis `xiangqi:online:<uid> = gateway_id`，检测到旧连接在另一台 Gateway 时通过 Redis Pub/Sub 通知旧节点下发 `CmdKickOutNotify` 并踢出 |
| **MatchPool 匹配池** | ⚠️ 内嵌在 Gateway 进程 | 拆为独立 `cmd/match` 服务（或通过 Redis 选主仅由 Leader 节点运行匹配循环），避免多 Gateway 各自匹配割裂池子 |
| **Battle gRPC 客户端** | ⚠️ 单目标 `BATTLE_GRPC_ADDR` | 扩展为 `RouterBattleClient`：建房选轻载节点写 Redis 路由表，其余 RPC 按 `room_id` 路由到对应 `battle-k` |
| **Replay 复盘存储** | ⚠️ 本地目录 `REPLAY_DIR` | 抽象 `ReplayStorage` 接口，集群版切换为 S3/OSS 后端 |

---

## 6. 上线与迁移 Checklist

- [ ] **密钥安全**：`JWT_SECRET`、`MYSQL_PASSWORD`、`GF_SECURITY_ADMIN_PASSWORD` 均已替换为强随机值，且 `.env` 不提交 Git
- [ ] **内核与句柄**：宿主机已应用 `deploy/linux/sysctl-tuning.conf`，`ulimit -n >= 65535`，容器 `nofile` 已配置 `65535`
- [ ] **HTTPS / WSS**：生产域名已配置 TLS 证书（443 端口），前端通过 `wss://` 连接
- [ ] **自动备份**：已配置每日定时 `mysqldump` 备份至异地对象存储，并演练过恢复流程
- [ ] **监控与告警**：Prometheus + Grafana 已采集 `xiangqi_ws_online_connections`、`xiangqi_active_rooms`、`xiangqi_move_latency_seconds`、`go_goroutines` 及主机 CPU/内存/磁盘水位
- [ ] **回归压测**：每次迁移或扩容后，使用内置 `loadtest` 工具跑一轮基准回归（`ws` + `pvp` + `ai`），确认 P99 与错误率达标
