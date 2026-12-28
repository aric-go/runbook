---
title: 'runbook'
description: 'Reusable Go CLI for project tasks, releases, and daemon lifecycle.'
---

# runbook

零配置、单二进制的 Go CLI，用固定约定收敛跨项目重复的任务命令。当前已实现 `dev`（前台开发）、`start` / `down` / `logs`（后台服务生命周期）与 `bump`（纯 Go 版本号递增，无需 npm / node / bun）。

## 安装

```sh
just macos-build && just macos-link   # 构建并软链到 /usr/local/bin
# 或仅构建当前平台
just macos-build
./dist/runbook --help
```

## dev（别名 d）

从当前目录（或 `-c/--cwd`）向上定位 Bun workspace 项目根（需含 `package.json`、`apps/web/package.json`、`apps/server/`），在根目录下前台执行 `bun run dev`（即根 `package.json` 的 `dev` 脚本）：

- 子进程置于独立进程组（`Setpgid`），`SIGINT` / `SIGTERM` 转发给整个进程组，2s 后仍存活则 `SIGKILL` 兜底；Ctrl-C 时前后端一起退出。
- stdout / stderr 与退出码原样透传；被信号终止时返回 `128 + 信号值`（如 `SIGINT` → `130`）。

```sh
runbook dev              # 前台启动开发环境
runbook d                # 别名
runbook -c apps/web dev  # 从子目录定位项目根
```

无需额外 flag，仅使用全局 `-c/--cwd` 与 `-V/--verbose`（`-V` 输出子进程 PID 与项目根到 stderr）。

## bump（别名 bv）

只读写当前目录（或 `-c/--cwd` 指定目录）下的 `package.json` 顶层 `version`：

- 不向上查找项目根，不假定任何 workspace 布局；
- 不调用 `npm` / `node` / `bun`，无外部运行时依赖；
- 仅替换顶层 `version` 的值字面量，**key 顺序、缩进、换行与其余字节原样保留**，嵌套 `version` 字段不受影响；
- stdout 只输出新版本号，不打 git tag、不自动 commit。

```sh
runbook bump                       # 0.0.0 -> 0.0.1（默认 patch）
runbook bump minor                 # 1.2.3 -> 1.3.0
runbook bump major                 # 1.2.3 -> 2.0.0
runbook bump --preid beta          # 1.0.5 -> 1.0.6-beta.0
runbook bump -p beta               # 1.0.6-beta.0 -> 1.0.6-beta.1（序号递增）
runbook bump                       # 1.0.6-beta.0 -> 1.0.6（退出预发布）

runbook -c apps/web bump           # 指定目录
runbook -c apps/web bump -l patch -p beta -V   # -V 输出诊断到 stderr
```

### 预发布递增规则

| 当前版本 | 命令 | 结果 |
| --- | --- | --- |
| `1.0.6-beta.0` | `bump -p beta` | `1.0.6-beta.1`（同 preid，序号 +1，基础版本不变） |
| `1.0.6-beta.1` | `bump -p rc` | `1.0.6-rc.0`（换 preid，序号归零） |
| `1.0.6-beta.1` | `bump` | `1.0.6`（退出预发布，不额外 +1） |
| `1.0.6-beta.1` | `bump -l patch -p beta` | `1.0.7-beta.0`（显式级别先升 patch 位） |
| `1.0.5` | `bump minor -p beta` | `1.1.0-beta.0` |

要点：只想让预发布序号 `+1` 时**不要传 `-l/--level`**，只传 `-p/--preid beta`。

### Flag

| Flag | 说明 |
| --- | --- |
| `-l, --level <level>` | `patch`（默认）/ `minor` / `major`，也可作为位置参数传入 |
| `-p, --preid <id>` | 预发布标识，如 `beta`、`rc` |
| `-c, --cwd <dir>` | 全局：包含 `package.json` 的工作目录，默认当前目录 |
| `-V, --verbose` | 全局：输出诊断信息到 stderr（`-v` 已用于 `--version`） |

## start（别名 up）

从当前目录（或 `-c/--cwd`）向上定位 Bun workspace 项目根（含 `package.json`、`apps/web/package.json`、`apps/server/`），在 `apps/server` 下后台启动 `bun src/index.ts`：

- PID 经临时文件原子写入 `.run/server.pid`，stdout/stderr 追加到 `.run/server.log`；进程以 `Setsid` 脱离终端。
- 幂等：若 PID 存活则直接提示已运行；若为陈旧 PID 则清理后启动。
- 轮询 `http://localhost:<port>/health`（默认 10s，间隔 250ms）；失败时杀掉子进程、清除 PID 并打印日志尾部 20 行。

```sh
runbook start              # 本地，NODE_ENV=development，端口 3300
runbook up -P              # 生产，需存在 apps/server/.env.production
runbook start -p 3399      # 覆盖端口
runbook start -H /ready -t 3s
```

| Flag | 说明 |
| --- | --- |
| `-P, --prod` | 设 `NODE_ENV=production`（要求 `apps/server/.env.production`） |
| `-p, --port <int>` | 后端端口，默认 `3300` |
| `-e, --env <name>` | `NODE_ENV` 值，默认 `development`；与 `--prod` 冲突时报错 |
| `-H, --health-path <path>` | 健康检查路径，默认 `/health` |
| `-t, --timeout <dur>` | 健康检查超时，默认 `10s` |

## down（别名 dw）

读 `.run/server.pid` 停止由 `start` 启动的后台服务：

- 向服务进程组发送 `SIGTERM`，等待 `--grace`（默认 `500ms`），仍存活则 `SIGKILL` 兜底；最后删除 PID 文件。
- PID 文件不存在时输出 `no running server` 并正常返回；陈旧 PID 自动清理。

```sh
runbook down             # 优雅停止，500ms 宽限期
runbook dw -g 2s         # 别名 + 延长宽限期
```

| Flag | 说明 |
| --- | --- |
| `-g, --grace <dur>` | `SIGTERM` 后等待退出的宽限期，默认 `500ms` |

## logs（别名 l）

纯 Go 跟踪 `.run/server.log`（不依赖 `tail`）：

- 先输出最近 `-n/--lines` 行（默认 `100`），再持续轮询新增内容，正确处理不完整的尾行与日志截断/轮转。
- `SIGINT` / `SIGTERM`（Ctrl-C）干净退出；日志文件不存在时明确报错并提示先启动服务。

```sh
runbook logs            # 跟踪日志，先输出最近 100 行
runbook l -n 200        # 别名 + 先输出最近 200 行
runbook logs -n 0       # 只跟踪新增内容
```

| Flag | 说明 |
| --- | --- |
| `-n, --lines <int>` | 初始输出的行数，默认 `100`；`0` 表示不输出历史行 |

## 根命令与构建

```sh
runbook                  # 打印 banner、欢迎语与帮助
runbook --version        # 或 -v，输出构建时注入的版本号
just macos-build         # dist/runbook
just linux-build         # dist/runbook-linux-amd64
just windows-build       # dist/runbook-windows-amd64.exe
```

## 约定

- 零外部配置文件；帮助文案集中在 `internal/config/assets/strings.yml`，通过 `go:embed` 编译进二进制，由 Viper 读取。
- 所有 flag 使用带短名的 `StringP` / `BoolP` / `IntP` 等 `P` 系列方法；每个命令都设别名。
- 实施计划见 `docs/requirements/002-implementation-plan.md`。

## 开发

```sh
go test ./...
go vet ./...
pnpm docs:dev      # 需要全局 @rspress/core
pnpm docs:build
```
