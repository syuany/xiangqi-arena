# Xiangqi Arena 运维与手动维护指南

本文档记录如何在日常开发中将本地改动安全同步并滚动部署到云服务器（`ssh azure-dev`），以及基础设施启停、日志排查与数据备份流程。

---

## 1. 环境与目录对照

| 位置 | 路径 | 说明 |
| :--- | :--- | :--- |
| **本地开发机（Windows）** | `E:\workspace\class_101\xiangqi-arena` | 源码编辑、本地单测与前端 Vite 构建 |
| **远端服务器（Linux）** | `azure-dev:~/xiangqi-arena` | 生产/测试运行环境（Nginx / Gateway `:8080` / C++ Battle `:50051`） |
| **运行时数据目录** | `~/xiangqi-arena/data/` | 礼品码审计日志 (`gift_code_audit.jsonl`)、必应壁纸每日归档 (`bing_wallpapers.json`) 与 JSON 回退存档 |
| **对局复盘目录** | `~/xiangqi-arena/replays/` | 对局复盘 JSON 记录 |
| **运行日志与 PID** | `~/xiangqi-arena/logs/`、`run/` | `gateway.log`、`battle_server.log` 与进程 PID 文件 |

---

## 2. 前端同步与原子滚动发布（`web-client/`）

前端构建产物位于 `web-client/dist/`，由 Go Gateway 的静态文件服务直接托管（`STATIC_DIR=~/xiangqi-arena/web-client/dist`）。

### 步骤 1：本地类型检查与生产构建

```powershell
cd E:\workspace\class_101\xiangqi-arena\web-client
npx vue-tsc --noEmit
npm run build
```

### 步骤 2：打包上传并原子切换 `dist`

> **注意**：在 Windows PowerShell 中避免使用 `tar -cf - | ssh` 管道传输二进制流（PowerShell 管道可能按文本处理导致卡死），建议先打 `.tgz` 包再 `scp`。

```powershell
cd E:\workspace\class_101\xiangqi-arena\web-client
tar -czf "$env:TEMP\xiangqi-dist.tgz" -C dist .
scp "$env:TEMP\xiangqi-dist.tgz" azure-dev:/tmp/xiangqi-dist.tgz
Remove-Item "$env:TEMP\xiangqi-dist.tgz" -Force

ssh azure-dev 'set -euo pipefail
  rm -rf ~/xiangqi-arena/web-client/dist.new
  mkdir -p ~/xiangqi-arena/web-client/dist.new
  tar -C ~/xiangqi-arena/web-client/dist.new -xzf /tmp/xiangqi-dist.tgz
  rm -f /tmp/xiangqi-dist.tgz
  rm -rf ~/xiangqi-arena/web-client/dist.old
  mv ~/xiangqi-arena/web-client/dist ~/xiangqi-arena/web-client/dist.old 2>/dev/null || true
  mv ~/xiangqi-arena/web-client/dist.new ~/xiangqi-arena/web-client/dist
  rm -rf ~/xiangqi-arena/web-client/dist.old
'
```

前端纯静态资源更新**无需重启** Go Gateway，刷新页面即可生效（`index.html` 与 `version.json` 默认 `no-cache`，带哈希的 JS/CSS 资源自动命中新路径）。

---

## 3. Go 网关同步与滚动部署（`server-go/`）

### 步骤 1：本地格式、静态检查与竞态测试

```powershell
cd E:\workspace\class_101\xiangqi-arena\server-go
gofmt -s -w .
go vet ./...
go test -race -count=1 ./...
```

### 步骤 2：同步改动文件到服务器

按需 `scp` 修改过的 `.go` 文件（或在服务器上 `git pull`）：

```powershell
scp server-go\internal\gateway\wallpapers.go azure-dev:~/xiangqi-arena/server-go/internal/gateway/wallpapers.go
```

### 步骤 3：远端带 `-tags grpcproto` 编译、原子替换并重启

> **重要**：生产环境 Gateway 通过 gRPC 连接 C++ `battle_server`，编译时**必须**携带 `-tags grpcproto`（`start.sh` 也会自动检查该编译标签）。

```bash
ssh azure-dev 'set -euo pipefail
  export PATH="$PATH:/usr/local/go/bin:$HOME/go/bin"
  cd ~/xiangqi-arena/server-go
  go build -tags grpcproto -o bin/gateway.new ./cmd/gateway
  mv bin/gateway.new bin/gateway
  cd ~/xiangqi-arena
  ./stop.sh && ./start.sh
  curl -fsS http://127.0.0.1:8080/healthz
'
```

---

## 4. C++20 战斗服重建与重启（`server-cpp/`）

当修改了 `server-cpp/` 或 `proto/` 后，在 Linux 服务器上重新编译 `battle_server`：

```bash
ssh azure-dev 'set -euo pipefail
  cd ~/xiangqi-arena
  # 若修改了 proto/，先重新生成桩代码：
  # ./scripts/gen_proto.sh
  cmake -S server-cpp -B server-cpp/build -DCMAKE_BUILD_TYPE=Release -DENABLE_GRPC=ON
  cmake --build server-cpp/build -j"$(nproc)"
  ./stop.sh && ./start.sh
  curl -fsS http://127.0.0.1:8080/healthz
'
```

运行 C++ 单元测试（推荐 Debug + ASan/UBSan）：

```bash
ssh azure-dev 'cd ~/xiangqi-arena && make test-cpp'
```

---

## 5. 基础设施（MySQL / Redis）管理

MySQL 8 与 Redis 7 通过 `deploy/docker-compose.yml` 管理：

```bash
# 启动 MySQL 与 Redis（或加上 prometheus grafana）
ssh azure-dev 'cd ~/xiangqi-arena && docker compose -f deploy/docker-compose.yml up -d mysql redis'

# 查看容器状态
ssh azure-dev 'cd ~/xiangqi-arena && docker compose -f deploy/docker-compose.yml ps'
```

---

## 6. 日常运维：日志排查、健康检查与备份

### 健康检查与运行状态

```bash
ssh azure-dev 'curl -fsS http://127.0.0.1:8080/healthz && echo ""'
ssh azure-dev 'ps aux | grep -E "bin/gateway|battle_server|PikaJieQi" | grep -v grep'
```

### 查看实时日志

```bash
ssh azure-dev 'tail -n 100 -f ~/xiangqi-arena/logs/gateway.log'
ssh azure-dev 'tail -n 100 -f ~/xiangqi-arena/logs/battle_server.log'
```

### 数据备份建议

定期备份以下三类持久化数据：

1. **MySQL 数据库**：
   ```bash
   ssh azure-dev 'docker exec xiangqi-mysql mysqldump -uxiangqi -pxiangqi_dev xiangqi_arena > ~/backup_xiangqi_$(date +%F).sql'
   ```
2. **运行时数据目录**：`~/xiangqi-arena/data/`（含 `bing_wallpapers.json`、`gift_code_audit.jsonl` 等）。
3. **对局复盘目录**：`~/xiangqi-arena/replays/`。
