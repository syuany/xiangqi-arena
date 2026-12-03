# Google 代码规范落地指南（Xiangqi Arena）

本项目已将 Google 官方开源代码规范与工程实践完整下载至 [`docs/styleguide/`](styleguide/)，并结合本项目 C++20 / Go / TypeScript / Shell / Protobuf 混合技术栈完成了落地重构与裁剪说明。

## 一、本地规范文档导航

| 语言 / 领域 | 本地规范文档 | 来源 |
| :--- | :--- | :--- |
| **C++20** | [`docs/styleguide/cppguide.md`](styleguide/cppguide.md) | `google/styleguide` |
| **Go** | [`docs/styleguide/go/index.md`](styleguide/go/index.md)（含 `guide.md` / `decisions.md` / `best-practices.md`） | `google/styleguide` |
| **TypeScript** | [`docs/styleguide/tsguide.md`](styleguide/tsguide.md) | `google/styleguide` |
| **Shell** | [`docs/styleguide/shellguide.md`](styleguide/shellguide.md) | `google/styleguide` |
| **Markdown / Doc** | [`docs/styleguide/docguide/style.md`](styleguide/docguide/style.md) | `google/styleguide` |
| **Code Review 规范** | [`docs/styleguide/eng-practices/review/index.md`](styleguide/eng-practices/review/index.md) | `google/eng-practices` |

---

## 二、各语言落地细则与裁剪说明

### 1. C++20（`server-cpp/`）
- **文件命名**：头文件统一 `.h`，实现文件统一 `.cc`，测试文件统一 `*_test.cc`。
- **Include Guard**：禁止 `#pragma once`，一律使用 `#ifndef XIANGQI_<MODULE>_<FILE>_H_` / `#define` / `#endif  // XIANGQI_...`。
- **命名规则**：
  - 接口不加 `I` 前缀（`GameLogic`、`TimerScheduler`）；
  - 类型/函数 `UpperCamelCase`，廉价内联访问器可用 `snake_case`（如 `room_id()`）；
  - 常量与枚举值 `kUpperCamelCase`；类私有成员 `snake_case_`，结构体公开字段 `snake_case`。
- **函数签名约束**：
  - **禁止在虚函数上使用默认参数**（改由基类非虚重载转发，如 `GameLogic::ValidateMove` / `IsGameOver`）；
  - 可变输出参数及非拥有型可变依赖传递指针（`TimerScheduler*`、`RoomManager*`、`RoomPlayer*`），让调用方显式看到可变性；
  - 单参构造函数标 `explicit`；零 `using namespace`。
- **自动格式化**：仓库根目录提供 [`.clang-format`](../.clang-format)（`BasedOnStyle: Google`，80 列宽，左对齐指针，自动分组排序 `#include`）。
- **理性裁剪**：引擎与房间服业务代码遵循无异常风格（返回 `bool` / `MoveResult`），但保留与系统 `libgrpc++-dev` 头文件的兼容。

### 2. Go（`server-go/`）
- **格式与检查**：强制 `gofmt -s` + `go vet ./...` + `go test -race ./...`。
- **命名与防口吃（Stutter）**：消除包名与类型名重复（如 `match.Result` 替代 `match.MatchResult`）；缩写词大小写一致（`UID`、`ID`、`GRPC`、`ELO`、`WS`）。
- **注释规范**：所有导出类型、函数、方法与哨兵错误以完整 GoDoc 注释（以符号名开头）说明用途。
- **并发与错误处理**：`context.Context` 居首参且不存入结构体；错误信息小写且无末尾标点，使用 `%w` 包装。

### 3. TypeScript / Vue（`web-client/`）
- **基础风格**：2 空格缩进、单引号、分号、多行尾逗号、严格模式零 `any`、禁用魔法数字（抽离 `CONSTANT_CASE` 常量，如 `BOARD_ROWS`、`HEARTBEAT_INTERVAL_MS`、`PieceType.GENERAL`）。
- **文档注释**：导出类型、类与方法使用标准 JSDoc `/** ... */`。
- **理性裁剪**：面向服务端 JSON/Protobuf 协议的 Wire DTO 字段（如 `room_id`、`is_hidden`）按 `tsguide.md` 外部序列化例外保留 `snake_case`，与 `proto/` 零转换对齐。

### 4. Shell（`scripts/`）
- `set -euo pipefail`、文件头用途说明、`readonly UPPER_CASE` 全局常量、`local lower_case` 局部变量、错误输出定向 `>&2`、逻辑封装在 `main()` 中并以 `main "$@"` 调用。

### 5. Git Commit 原子性与提交规范（对标 `google/eng-practices` Small CLs）
- **单一职责（Atomic Commit）**：每次 commit 只做一件独立、完整的事（一个独立 Bug 修复、一个内聚特性或一次纯重构），禁止把互不相关的 UI 改动、后端重构、文档修改打包进同一个巨型 commit。
- **独立可编译、可测试、可回滚**：每个 commit 检出后都必须能通过 `make lint`、`go test -race ./...` 与前端构建，且 `git revert <sha>` 不会误伤其他功能。
- **Conventional Commits 格式**：`<type>(<scope>): <concise summary>`（如 `fix(gateway): purge stale room binding on postgame disconnect`、`feat(web): add browser history navigation for lobby and room`）。
- **结构变更与行为变更分离**：涉及有限状态机/模块重构时，先提交重构或明确界定边界，再提交功能/修复，便于 Code Review 逐行把关。

---

## 三、自动化格式与检查命令

```bash
# 一键格式化 C++ (.clang-format) 与 Go (gofmt -s)
make fmt

# 一键风格与静态检查（CI 门禁）
make lint
```
