# 002 - runbook 实施计划（零配置 · 最小命令集）

> 目标：用一个 Go 单二进制收敛跨项目重复的高频任务命令。
> 参考样本：`konstaui-bun-starter`（`justfile` + `bin/` 脚本）。
> 注：§1 的「零配置文件 / 5 命令」为首期约束，后续为 `init` / `deploy` 做了有意识修订，见 [deploy 子命令设计](../superpowers/specs/2026-12-29-deploy-command-design.md)。

---

## 1. 首期三条硬约束

1. **零配置文件**：前 5 个命令不读任何项目级或用户级配置文件；Viper 仅读取 `go:embed` 的 `strings.yml` 文案。后续 `init` / `deploy` 按需加载项目根 `runbook.yml`（入 git、无 `version` 字段、按子命令分段），不影响前 5 个命令的零配置行为。
2. **`bump` 必须存在且零 Node 依赖**：不调用 `npm version` / `bun` / `node`，用 Go 标准库直接完成版本号递增，保证在没有 npm 的机器上可用。
3. **最小命令集**：首期只做 5 个命令 —— `bump`、`dev`、`start`、`down`、`logs`。后续新增 `init`（别名 `i`）与 `deploy`（别名 `dp`），仍不做 `status`、`build`、`typecheck`、`lint`、`serve`、`db` 及自定义命令转发。

---

## 2. 约定优于配置

没有配置文件，意味着用固定约定替代配置。以下约定直接取自当前常见项目结构（Bun workspaces + `apps/web` / `apps/server`）：

| 约定项 | 固定值 | 可覆盖方式 |
|---|---|---|
| `bump` 工作目录 | 当前目录的 `package.json` 顶层 `version`；不向上查找，不假定任何 workspace 布局 | `-c/--cwd` 全局 flag 指定目录 |
| 项目根定位（服务命令） | 从 `-c/--cwd` 向上查找同时含 `package.json`、`apps/web/package.json`、`apps/server/` 的目录 | `-c/--cwd` 全局 flag 指定起始目录 |
| 后端工作目录与启动命令 | `apps/server` 下 `bun src/index.ts` | 无 |
| 环境切换 | `--prod` 设 `NODE_ENV=production`（要求 `apps/server/.env.production` 存在）；默认 `development` 加载 `.env` | `-P/--prod`、`-e/--env` |
| 后端端口 | `3300` | `-p/--port` |
| 运行时目录 | `.run/`，PID 写 `.run/server.pid`，日志追加写 `.run/server.log` | 无 |
| 健康检查 | `GET http://localhost:<port>/health`，带超时轮询 | `-H/--health-path`、`-t/--timeout` |
| 开发启动 | 根 `package.json` 的 `bun run dev`（内部并行拉起前后端） | 无 |
| 停止策略 | `SIGTERM` → 500ms 宽限 → `SIGKILL` 兜底 → 删 PID | `--grace` |

**适用边界**：服务命令只服务这一套固定结构的项目，结构不同的项目不强行兼容，也不为此预留配置层；`bump` 则通用于任何含顶层 `version` 的 `package.json`。少量运行期差异通过命令行 flag 覆盖。

---

## 3. 命令规格

所有命令沿用 `CLAUDE.md` 约定：设置 `Aliases`，flag 使用带短名的 `P` 系列方法，帮助文案集中在 `internal/config/assets/strings.yml`。全局 flag：`-c/--cwd`（指定项目根目录）、`-V/--verbose`（`-v` 已由模板占用为 `--version` 短名）。

### 3.1 `bump`（别名 `bv`）—— 核心命令，纯 Go 实现

```sh
runbook bump                      # patch +1（默认），如 0.0.0 -> 0.0.1
runbook bump minor                # minor +1，patch 归零
runbook bump major                # major +1，minor/patch 归零
runbook bump --preid beta         # 预发布递增，如 0.0.0 -> 0.0.1-beta.0
runbook bump patch --preid rc     # 指定级别 + 预发布标识
```

Flag：`-l/--level`（`patch` | `minor` | `major`，也可作为位置参数传入，不传时按默认 patch 语义处理）、`-p/--preid <id>`（预发布标识，如 `beta`、`rc`）。

执行流程：
1. 读取 `-c/--cwd`（默认当前目录）下的 `package.json`，不做向上查找。
2. 用 JSON 解码器定位**顶层** `version` 字符串值的字节区间，按级别与 `--preid` 计算下一个版本；嵌套对象中的 `version` 字段一律忽略。
3. 仅替换该值的字节区间并写回文件，**key 顺序、缩进、换行与其余所有字节原样保留**（不做 JSON 反序列化再序列化）。
4. stdout **只输出新版本号**（如 `0.0.1`、`0.0.1-beta.0`），诊断信息走 stderr。

预发布递增规则（与 `npm version --preid` 对齐）：

| 当前版本 | 命令 | 结果 |
|---|---|---|
| `1.2.3` | `bump --preid beta` | `1.2.4-beta.0`（按默认 patch 位 +1 并进入预发布） |
| `1.2.3` | `bump minor --preid beta` | `1.3.0-beta.0`（minor 递增，patch 归零） |
| `1.2.3` | `bump major --preid rc` | `2.0.0-rc.0`（major 递增，minor/patch 归零） |
| `1.2.4-beta.0` | `bump --preid beta` | `1.2.4-beta.1`（同 preid，序号 +1） |
| `1.2.4-beta.1` | `bump --preid rc` | `1.2.4-rc.0`（preid 变化，序号归零） |
| `1.2.4-beta.1` | `bump patch --preid beta` | `1.2.5-beta.0`（显式 patch 级别时先升 patch 位，序号归零） |
| `1.2.4-beta.1` | `bump`（不带 preid） | `1.2.4`（退出预发布，不再额外 +1） |
| `1.2.4-beta.1` | `bump minor` | `1.3.0` |

规则概括：显式传级别（`patch` / `minor` / `major`）时先按级别递增、归零低位、预发布序号从 `0` 开始；不传级别时，稳定版按 patch +1（有 `--preid` 则进入预发布），预发布版保持基础版本号不变——同 preid 序号 +1、不同 preid 序号归零、不带 `--preid` 则退出预发布。

> 典型操作：`1.0.6-beta.0 -> 1.0.6-beta.1` 用 `runbook bump -p beta`（**不传 `-l`**）；若写成 `runbook bump -l patch -p beta`，结果会是 `1.0.7-beta.0`。

关键约束：
- 不调用 npm / node / bun，只用 Go 标准库；无外部运行时依赖。
- 不打 git tag、不自动 commit（保持与现有 `bin/bump-version` 相同的 stdout 契约，供上层脚本直接捕获）。
- 非法级别、非法 preid（含空格或非法字符）、找不到文件、顶层 `version` 缺失或格式不合法时明确报错并以非零码退出，不产生半写入。
- 支持 `major.minor.patch` 及预发布后缀 `-<preid>.<n>`，不处理 build 元数据（`+build`）。

> 说明：样本项目 `konstaui-bun-starter` 目前用 `npm version ... --workspaces=false` 实现 bump；`runbook` 用纯 Go 实现是为了满足「无 npm 场景」这一独立要求，两者不冲突。

### 3.2 `dev`（别名 `d`）

```sh
runbook dev
runbook d                # 别名
runbook -c apps/web dev  # 从子目录定位项目根
```

- 由 `FindRoot` 定位项目根，在根 `package.json` 所在目录前台执行 `bun run dev`，由项目自身的并行脚本拉起前后端。
- 子进程以 `Setpgid` 置于独立进程组（保留控制终端），收到 `SIGINT` / `SIGTERM` 时转发给整个进程组，2s 后仍存活则 `SIGKILL` 兜底。
- stdout / stderr 与退出码原样透传；被信号终止时返回 `128 + 信号值`（`SIGINT` → `130`）。命令自身不新增 flag，仅用全局 `-c/--cwd` 与 `-V/--verbose`。
- 与现有 `just dev` 行为一致，Ctrl-C 前后端一起退出；Windows 仅保证编译通过。

### 3.3 `start`（别名 `up`）

```sh
runbook start             # 后台起本地后端
runbook up -P             # 后台起生产后端（别名 + --prod）
runbook start -p 3399     # 覆盖端口
runbook start -e test -H /ready -t 3s
```

Flag：`-P/--prod`（`NODE_ENV=production`，要求 `apps/server/.env.production` 存在）、`-p/--port`（默认 `3300`）、`-e/--env`（默认 `development`）、`-H/--health-path`（默认 `/health`）、`-t/--timeout`（默认 `10s`）。`--prod` 与 `-e` 冲突时报错。

执行流程：
1. 若 `.run/server.pid` 存在且进程存活，提示已运行并正常返回（幂等）；若为陈旧 PID 则清理。
2. 在 `apps/server` 下以 `Setsid` 脱离终端启动 `bun src/index.ts`，设置 `PORT` 与 `NODE_ENV`，stdout/stderr 追加写入 `.run/server.log`，PID 经临时文件原子写入 `.run/server.pid`。
3. 轮询 `http://localhost:<port><health-path>` 直到 2xx/3xx 或超时（默认 10s，间隔 250ms）；失败时杀掉子进程、清理 PID、打印日志尾部 20 行并返回错误。

> `start` 对应样本项目 `just up` / `./bin/up`，但把单次 `sleep 1 && curl` 探测改为带超时的轮询。Windows 仅保证编译通过，后台启动在不支持的平台返回明确错误。

### 3.4 `down`（别名 `dw`）

```sh
runbook down
runbook dw -g 2s      # 延长宽限期
```

Flag：`-g/--grace`（宽限期，默认 `500ms`）。

- 由 `FindRoot` 定位项目根，读 `.run/server.pid`：文件不存在时输出 `no running server` 并正常返回；进程已不存在时清理残留 PID 并正常返回。
- 向服务所在进程组发送 `SIGTERM`（`start` 用 `Setsid` 启动，PID 即组 leader；组信号失败时回退单进程），等待 `--grace`，仍存活则 `SIGKILL` 兜底，最后删除 PID 文件。
- 保留对 Bun 1.4 后台进程收不到 SIGTERM 的兜底处理；Windows 仅保证编译通过。

### 3.5 `logs`（别名 `l`）

```sh
runbook logs              # 跟踪 .run/server.log（先输出最近 100 行）
runbook l -n 200          # 别名 + 先看最近 200 行再跟踪
runbook logs -n 0         # 只跟踪新增内容
```

Flag：`-n/--lines`（初始行数，默认 `100`，校验非负）。

- `internal/proc.Follow` 用 Go 标准库读取并持续轮询 `.run/server.log`（不依赖 `tail` 命令），正确处理不完整尾行与日志截断/轮转；`SIGINT` / `SIGTERM` 时干净退出。
- 文件不存在时给出明确提示（含路径与「先启动服务」提示）而非静默退出。
- 根命令设 `SilenceErrors` / `SilenceUsage`，由 `Execute()` 统一把错误打印到 stderr，避免 Cobra 重复输出错误与 Usage；根帮助模板自动显示 `[alias: ...]`。

---

## 4. 代码结构

保持现有 Cobra + Viper 技术栈，**不新增第三方依赖**，仅用 Go 标准库：

```
cmd/
  root.go           # 保留全局 flag 与子命令注册
  bump.go dev.go start.go down.go logs.go
internal/
  config/           # 现状不变：InitConfig() + embed strings.yml
  project/          # 解析 -c/--cwd、FindRoot（服务命令）、固定路径常量
  version/          # 顶层 version 字节定位、semver 解析与递增、原位替换（唯一表驱动测试模块）
  proc/             # PID 原子读写、后台脱离启动、进程组与信号转发、退出码转换、健康轮询、日志尾部诊断（Unix/Windows 构建标签）
```

`internal/version` 是全项目唯一包含复杂纯逻辑的模块，按 `CLAUDE.md`「测试从简」策略只对它写表驱动测试；进程、信号、日志相关逻辑靠 `--verbose` 与真实项目手动验证。`cmd/root.go` 定义 `ExitError`，由 `Execute()` 直接透传前台子进程的退出码而不重复打印错误。

---

## 5. 实施顺序

| 阶段 | 内容 | 验收标准 |
|---|---|---|
| **Phase 1：`bump` 垂直切片** ✅ | `internal/project`、`internal/version`、`cmd/bump.go`、文案与帮助 | 表驱动测试覆盖 patch/minor/major/`--preid`/非法输入、嵌套 version 与 key 顺序保留；在 PATH 中去掉 npm/node/bun 仍能成功 bump；stdout 纯版本号、文件仅顶层 version 字面量变化 |
| **Phase 2a：`start`** ✅ | `internal/proc`、`internal/project.FindRoot`、`cmd/start.go`、文案与文档 | 幂等启动、陈旧 PID 清理、健康检查轮询与失败回滚、生产环境 `.env.production` 校验均验证通过；macOS/Linux/Windows 三平台编译通过 |
| **Phase 2b：`down`** ✅ | `cmd/down.go`、`internal/proc.Stop` 与平台终止函数、文案与文档 | `SIGTERM` → 500ms → `SIGKILL` 兜底、残留 PID 清理；与 `just down` 行为对齐；三平台编译通过 |
| **Phase 2c：`logs`** ✅ | `cmd/logs.go`、`internal/proc.Follow`、文案与文档 | Go 实现日志跟踪，不依赖 `tail`；半行补全与信号退出均有回归测试；与 `just logs` 行为对齐 |
| **Phase 3：`dev` 与收尾** ✅ | `cmd/dev.go`、进程组信号转发、退出码透传、同步 `README.md` 与 `__sites__/index.md` | `SIGINT` 整组退出无残留子进程、退出码原样透传；`go test ./...` 与 `just build-all` 通过 |

---

## 6. 风险与取舍

| 事项 | 说明与对策 |
|---|---|
| 零配置的代价 | 目录结构与启动命令被写死；若后续出现结构不同的项目，再评估是否引入配置，本期不做预留 |
| 纯 Go bump vs `npm version` | 换来零 Node 依赖、不重写整个 JSON、输出可控；代价是需自行维护含 `--preid` 预发布规则的版本号解析与递增逻辑（重点靠表驱动测试覆盖） |
| Unix 信号与进程组 | 用 `Setsid` 脱离终端，`SIGTERM` + 宽限期 + `SIGKILL` 兜底；仅按 PID 文件管理单实例 |
| 跨平台 | Windows 仅保证编译通过，`start` / `down` / `dev` 在不支持的平台返回明确错误 |
| 与仓库自身 `justfile` 的关系 | `runbook` 仓库继续用 `justfile` 构建自己；两者职责独立，不互相调用 |

---

## 7. 迁移映射（以 `konstaui-bun-starter` 为例）

| 现有命令 | runbook 命令 |
|---|---|
| `just bump [level]` | `cd apps/web && runbook bump [level]` 或 `runbook -c apps/web bump [level]` |
| `just dev` / `d` | `runbook dev` / `d` |
| `just up [prod]` | `runbook start` / `up` `[--prod]` |
| `just down` / `dw` | `runbook down` / `dw` |
| `just logs 200` / `l` | `runbook logs -n 200` / `l` |
| `just deploy [target] [level]` / `dp` | `runbook deploy [target] [level]` / `dp`（读取项目根 `runbook.yml`） |
| `./bin/deploy` | `runbook deploy`（删除 `bin/deploy`，配置迁至 `runbook.yml`） |

---

## 8. 下一步

全部 7 个命令（`bump` / `dev` / `start` / `down` / `logs` / `init` / `deploy`）均已实现并验证，文档已同步。剩余工作：在 1~2 个真实项目（如 `konstaui-bun-starter`）按 §7 迁移映射做端到端验证，并按需迭代 `runbook.yml` 的其他子命令配置段。
