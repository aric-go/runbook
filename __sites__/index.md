---
title: 'runbook'
description: 'Reusable Go CLI for project tasks, releases, and daemon lifecycle.'
---

# runbook

零配置、单二进制的 Go CLI，用固定约定收敛跨项目重复的任务命令。当前已实现 `bump`（纯 Go 版本号递增，无需 npm / node / bun），后续将补齐 `dev` / `start` / `down` / `logs`。

## 安装

```sh
just macos-build && just macos-link   # 构建并软链到 /usr/local/bin
# 或仅构建当前平台
just macos-build
./dist/runbook --help
```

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
pnpm docs          # 需要全局 @rspress/core
pnpm docs:build
```
