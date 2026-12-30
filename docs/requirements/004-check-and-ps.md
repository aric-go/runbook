# 004 - 把 justfile 里的 ps / check 收编为子命令

> 状态：已实施（2026-12-30）
> 决策点按"建议"列执行（D1 steps 进 runbook.yml、D2 production、D3 port 0、D4 提供 --json、D5 lsof 仅增强、D6 deploy 不接 check）
> 前置文档：003-deploy-git-pull.md
> 后续文档：005-config-command-unification.md（`steps` 已改名为 `run`，`smoke` 布尔已改为 `smoke.enabled` 对象；本文中的配置片段是当时的形态）
> 样例工程：~/github/aric-tpls/hono-cms-bun-starter
> 实施偏差见文末第 11 节



***

## 0. 一句话结论

`ps` 和 `check` 都属于「runbook 本来就知道答案、却在 justfile 里用 shell 重新猜一遍」的 recipe：端口、pid 路径、健康路径在 `runbook.yml` 里都是唯一事实，shell 版却各自硬编码一份（`PORT` 变量、`.run/server.pid`、`/api/health`）。收编成 `runbook ps` / `runbook check` 后配置回到单一来源；其中 `check` 还顺带修掉一个真实缺陷 ——**服务已在运行时执行检查，检查失败会把正在用的服务杀掉，检查通过检查的却是别人的进程**。



***

## 1. 现状与问题

### 1.1 `ps`



```
ps:
    @bash -c 'pid=$(cat .run/server.pid 2>/dev/null || echo "-"); echo "pid: $pid"; ps -p "$pid" -o pid=,etime=,command= 2>/dev/null || echo "进程未在运行"; lsof -nP -iTCP:{{port}} -sTCP:LISTEN 2>/dev/null || echo "端口 {{port}} 未被占用"'
```



| # | 做法                          | 问题                                                                                                     |
| - | --------------------------- | ------------------------------------------------------------------------------------------------------ |
| 1 | `cat .run/server.pid` 硬编码路径 | `runbook.yml` 的 `project.start.pid_file` 可以改；改了就静默读错文件                                                 |
| 2 | `ps -p "$pid"` 判断存活         | 无法区分「没启动」和「pid 文件残留（进程已死）」，两种情况都只说 "进程未在运行"                                                            |
| 3 | `lsof -nP -iTCP:{{port}}`   | `lsof` 在精简 Linux 上常缺失，缺失时输出 "端口未被占用" 的**误判**；`port` 来自 justfile 变量（`PORT` 或 3210），与 `runbook.yml` 两份配置 |
| 4 | 两段输出拼接、永远退出 0               | 脚本 / CI 无法据此判断服务状态                                                                                     |
| 5 | pid 文件为空或内容脏时 `ps` 报内核错误    | 错误信息不可读                                                                                                |

### 1.2 `check`



```
check: typecheck css-build
    @bash -c 'set -eu; trap "runbook down >/dev/null 2>&1 || true" EXIT; runbook start; curl -fsS http://127.0.0.1:{{port}}/api/health; echo; runbook down'
```

语义：`bunx tsc --noEmit` → `bun run css:build` → 起一次生产入口、探健康、停掉。



| # | 做法                                  | 问题                                                                                                                      |
| - | ----------------------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| 1 | `runbook start` 之后再用 curl 探健康       | **重复**：`start` 内部就是 `proc.Start` + `WaitHealth(layout.HealthPath)`；curl 唯一增量是打印响应体，代价是引入 `curl` 依赖和第三份 `health_path` 配置 |
| 2 | `trap ... EXIT` 里无条件 `runbook down` | 若服务本来就在跑（dev 或旧后台进程），`start` 返回 `ErrAlreadyRunning` → `set -eu` 中止 → trap 仍执行 `down`，**杀掉正在用的服务**                       |
| 3 | 前台 `just dev` 在跑时                   | 没有 pid 文件 → `start` 起新进程但端口被占 → 健康检查连上的是 dev 服务 → **检查 "通过" 是假通过**                                                      |
| 4 | `typecheck css-build` 作为 just 依赖    | 检查步骤只存在于 justfile：CI 或别的机器复现要复制粘贴；而同一类「本地预检」的 `deploy.build_script` 却在 `runbook.yml` 里，两套模型                             |
| 5 | 失败时只有 `curl` / `start` 的原始输出        | 不知道是第几步失败；`bash -c` 嵌套引号脆弱                                                                                              |



***

## 2. 范围 / 非目标

**做**



* 新增 `runbook ps`：pid 三态（running /stale/none）+ 端口三态（本进程监听 / 其他进程占用 / 空闲）+ 可选 `--json`。

* 新增 `runbook check`：顺序执行 `project.check.steps` + 一次隔离的 smoke（起生产入口 → 探健康 → 停掉）。

* `internal/config` 增加 `project.check` 段；`runbook.yml.tpl`、`strings.yml`、README、`doc_build/commands/` 同步。

* `internal/proc` 增加状态查询与端口探测原语（unix 实现，windows 保持 stub 语义）。

* hono-cms 的 justfile 收敛为一行转发。

**不做**



* 不让 `deploy` 自动调用 `check`（留扩展口，见 D6）。

* 不引入持续监控 / `--watch`、TUI、指标上报。

* 不理解 `bun` / `tsc` 生态：`steps` 里的命令原样交给 `sh -c`，不做语言级解析。

* 不补 Windows 的后台进程能力：`proc_windows.go` 现状是 "只保证编译"，`ps`/`check` 在 Windows 上按不支持后台进程提示。



***

## 3. 目标形态



| 命令                         | 别名   | 作用                                         |
| -------------------------- | ---- | ------------------------------------------ |
| `runbook ps`               | `st` | 观察：pid 三态、运行时长、命令行、端口归属、日志路径               |
| `runbook ps --json`        |      | 机器可读（脚本 / CI 判活）                           |
| `runbook check`            | `ch` | 检查：`steps` 全跑 → smoke 起停一次 → 汇总，失败退出码非零    |
| `runbook check --no-smoke` |      | 只跑 steps（等价现在的 `just typecheck css-build`） |
| `runbook check -n`         |      | 只打印将要执行的步骤与 smoke 计划（与 `deploy -n` 一致）     |

### 3.1 `ps` 输出样例

```text
$ runbook ps
no pid file (.run/server.pid): server not started
  port     3210 free
```

```text
$ runbook ps                      # 进程存活
pid 48213 (running, up 12m38s)
  command  /Users/afei/.bun/bin/bun app/server.tsx
  port     3210 listening (pid 48213)
  log      .run/server.log
```

```text
$ runbook ps                      # pid 文件残留
pid 999999 (stale: process gone, pid file left behind)
  hint     runbook down   # removes the leftover pid file
  port     3210 free
  log      .run/server.log
```

```text
$ runbook ps -p 3300              # 端口被别的进程占
pid 58524 (running, up 30s)
  command  /Users/afei/.bun/bin/bun app/server.tsx
  port     3300 occupied by pid 2272 (bun), not managed by runbook
  log      .run/server.log
```

### 3.2 `check` 输出样例

```text
$ runbook check
▸ 1/2 bunx tsc --noEmit
▸ 2/2 bun run css:build
▸ smoke: start entry on :61885 (NODE_ENV=development)
✓ smoke up, pid 59664 -> http://localhost:61885/api/health
✓ smoke down
✓ check complete in 1.389s (2 steps, smoke ok on :61885)
```

```text
$ runbook check
▸ 1/2 bunx tsc --noEmit
app/server.tsx(31,7): error TS2322: Type 'string' is not assignable to type 'number'.
check failed at step 1/2: "bunx tsc --noEmit": exit status 2
```

```text
$ runbook check
▸ smoke: start entry on :61887 (NODE_ENV=development)
recent log output:
  error: Cannot find module 'app/server.tsx'
smoke output streams to the terminal (no log file)
check failed at smoke: health check failed after 20s: ...
```

## 4. 配置设计

### 4.1 `ps` 不新增任何配置

`ps` 完全复用 `project.start`（`pid_file` / `log_file` / `port` / `health_path`）。唯一新增的是 flag `-p/--port`（临时覆盖，默认读 layout）与 `--json`。

### 4.2 新增 `project.check`



```
project:
  layout: single
  start:
    entry: app/server.tsx
    port: 3210                        # 不变：start / deploy / ps 用它
    health_path: /api/health
  check:
    steps:                            # 顺序执行，失败即停，sh -c 运行
      - bunx tsc --noEmit
      - bun run css:build
    smoke: true                       # false = 只跑 steps
    env: production                   # smoke 的 NODE_ENV
    port: 0                           # 0 = 自动分配空闲端口（不碰真在跑的端口）
    timeout: 20s                      # smoke 健康检查预算
```



| 字段        | 默认值          | 说明                                                    |
| --------- | ------------ | ----------------------------------------------------- |
| `steps`   | `[]`         | 空数组 = 跳过步骤阶段，check 等于只做 smoke                         |
| `smoke`   | `true`       | `false` 时 check 只跑 steps                              |
| `env`     | `production` | 传给子进程的 `NODE_ENV`；`production` 且配置了 `env_file` 时校验其存在 |
| `port`    | `0`          | `0` = 由 runbook 挑一个空闲端口；写死端口用于验证端口相关代码                |
| `timeout` | `20s`        | smoke 健康检查总预算（与 `start -t` 同义）                        |

### 4.3 字段增删总览



| 位置                | 增 / 删 / 不变 | 说明                         |
| ----------------- | ---------- | -------------------------- |
| `project.start.*` | 不变         | `ps` / `check` 都建立在它之上     |
| `project.check.*` | 新增         | 见 4.2                      |
| `deploy.*`        | 不变         | 本期不把 check 接进 deploy（见 D6） |



***

## 5. 执行细节

### 5.1 `check` 流水线



1. 解析 layout + `project.check`（缺省 `steps: []`、`smoke: true`）；`-n` 时打印计划后返回。

2. **steps 阶段**：逐条 `sh -c <step>`（Windows 用 `cmd /C`），工作目录＝项目根，stdout/stderr 直通；任一步失败立即返回 `check failed at step i/n: <step> (exit status N)`。复用 `deploy` 里 `runScript` 的实现，抽到 `cmd/script.go` 供两处共用。

3. **smoke 阶段**：

* 选端口：`port: 0` 时 `net.Listen("tcp", "127.0.0.1:0")` 取一个空闲端口后立即关闭（存在极小的 TOCTOU 窗口，可接受；输出里打印实际端口，失败时一眼能看出是否端口冲突）；

* 用**临时 pid**：`.run/check.pid`，绝不写 `.run/server.pid`；不落日志文件，输出直接到终端；

* `proc.Start`（复用，含 `WaitHealth`）→ 成功即健康通过，**不需要 curl**；

* `defer proc.Stop` 收尾：只停自己建的那个 pid，不会碰任何已有服务；

* 失败时 `PrintLogTail` 打尾部日志并给出日志路径。

1. 汇总：`✓ check complete in 9.4s (2 steps, smoke ok)`。

### 5.2 `ps` 状态机



| pid 文件      | 进程存活 | 状态        | 输出                                   |
| ----------- | ---- | --------- | ------------------------------------ |
| 不存在         | -    | `none`    | 服务未启动 + 端口状态                         |
| 存在且可读       | 是    | `running` | pid /uptime/ 命令行 / 端口归属 / 日志路径       |
| 存在且可读       | 否    | `stale`   | pid + "进程已不存在" + `runbook down` 清理建议 |
| 存在但内容非法 / 空 | -    | `error`   | 指出文件路径与内容，退出码非零                      |



* **uptime** 用 pid 文件 mtime 计算（零依赖、跨平台），本机有 `ps` 时用其 `etime` 校准；

* **端口三态**：

1. `net.Listen("tcp", "0.0.0.0:<port>")` 成功 → 空闲（立即关闭，无副作用）；

2. 失败且 `pid` 存活 → `listening (pid N)`，判定为本进程；

3. 失败且 pid 不存活 → `被占用`，尽力用 `lsof -nP -iTCP:<port> -sTCP:LISTEN`（Linux 退 `ss -ltnp`）打印占用者 pid / 名字；查不到就只报 "被其他进程占用"，**不误判为空闲**。

### 5.3 失败策略



| 场景                | 行为                                                          |
| ----------------- | ----------------------------------------------------------- |
| step 失败           | 立即中止，带步骤名与退出码，退出码非零                                         |
| smoke 起不来 / 不健康   | 杀掉子进程、删掉临时 pid、打日志尾部、退出码非零                                  |
| `env_file` 缺失     | 明确报错（与 `start --prod` 一致），提示 `--env development` 退让         |
| `ps` 遇 stale pid  | 正常输出，退出码 0（观察命令不应因残留文件变红）；仅 `--json` + 显式 `--check` 时用退出码表达 |
| `ps` 遇 pid 文件内容损坏 | 退出码非零，给出文件内容片段                                              |



***

## 6. 待拍板的决策点



| #  | 决策点                                | 建议                                                           | 备选 / 理由                                               |
| -- | ---------------------------------- | ------------------------------------------------------------ | ----------------------------------------------------- |
| D1 | `steps` 放 `runbook.yml` 还是只做 smoke | **放&#x20;**`runbook.yml`：与 `deploy.build_script` 同一模型，CI 可复现 | 只做 `runbook smoke`，编译步骤留在 justfile 依赖里；职责更窄，但 CI 仍需拼装 |
| D2 | smoke 默认环境                         | `production`（就是 "起一次生产入口" 的本意）                               | `development` 更接近 dev server，但验证不到生产入口                |
| D3 | smoke 端口                           | `port: 0`**&#x20;自动分配**（不可能撞上 dev / 后台进程）                    | 写死 `layout.Port`，撞端口时降级为 "复用已有服务"—— 会引入假通过风险          |
| D4 | `ps` 是否需要 `--json`                 | **提供**，成本约 10 行，是唯一能让 CI 判活的方式                               | 只做人类可读输出                                              |
| D5 | 占用者查询是否依赖 `lsof`                   | **只作增强**：`net.Listen` 定性质，`lsof` 定归属，缺失即降级                   | 完全不做归属查询，输出更简单但排查信息少                                  |
| D6 | 是否给 `deploy` 加 `--check` 前置        | **本期不做**，仅保留扩展口（`deploy` 里调用 `runCheck()`）                   | 做了会让 deploy 变慢一倍（每次多启停一次）                             |



***

## 7. 风险与缓解



| 风险                                            | 缓解                                                               |
| --------------------------------------------- | ---------------------------------------------------------------- |
| `port: 0` 后 smoke 验证不到端口相关代码（端口解析、env 注入）     | 配置可显式写死 `3210` 做端口敏感验证；输出始终打印实际端口                                |
| `net.Listen(:0)` 取端口后到 `start` 之间存在 TOCTOU 窗口 | 窗口毫秒级；失败时输出实际端口与日志尾部，能直接判断是否 EADDRINUSE                          |
| `steps` 里放入交互式 / 长驻命令                         | 文档与 `strings.yml` 明确 "只放非交互、有退出码的命令"；`--no-smoke` / `-n` 提供分步调试  |
| smoke 每次都跑一遍 bun 启动，check 变慢（hono 约 2s 起）     | 可接受；`--no-smoke` 给快速路径                                           |
| ~~临时 `.run/check.log` 堆积~~                     | 已改为不写日志（子进程输出直连终端），不再有这个文件                              |
| 前台 dev 占着 3210，用户仍想看端口归属                      | `ps` 的三态里第三态专门处理 "被非 runbook 进程占用"                               |
| Windows 上 `start` 不可用导致 check 失败              | check 先探测 `proc` 能力，Windows 直接报 "不支持后台进程，仅执行 steps"（与现有 stub 一致） |
| 与 `runbook start` 共享 `proc` 原语，改动波及 start     | `proc.Start/Stop` 签名不变，只新增 `Status` / `PortState` / `Describe`   |



***

## 8. 分阶段实施与改动清单

### 阶段 1：`runbook check`（优先，修的是真缺陷）



* `internal/config/project.go`：`ProjectSection.Check CheckConfig`（`steps`/`smoke`/`env`/`port`/`timeout`）+ `Layout` 外的默认值归一。

* `cmd/check.go`：`newCheckCmd()`，`--no-smoke` / `-p/--port` / `-e/--env` / `-t/--timeout` / `-n`。

* `cmd/script.go`：把 `deployRunner.runScript` 抽成可复用 `runScript(w, verbose, root, script)`。

* `internal/proc`：`FreePort()`（`net.Listen(:0)`）。

### 阶段 2：`runbook ps`（便利性）



* `internal/proc/inspect.go`：`Status{PID, Alive, Since}`、`Inspect(pidFile)`。

* `internal/proc/proc_unix.go` / `proc_windows.go`：`Describe(pid)`（命令 /etime）、`PortOwner(port)`（lsof /ss，Windows 返回空）。

* `cmd/ps.go`：`newPsCmd()`，`--json` / `-p/--port`。

### 阶段 3：文案与样例



* `internal/config/assets/strings.yml`：`commands.check.*`、`commands.ps.*`。

* `internal/config/assets/runbook.yml.tpl`：`project.check` 段（带注释）。

* `README.md`：新增两节 + 命令一览表更新。

* `doc_build/commands/check.md`、`doc_build/commands/ps.md`、`doc_build/commands/index.md` 索引。

* hono-cms `justfile`：`ps` / `check` 各收敛为一行转发。

### 文件清单



| 文件                                           | 改动                   | 估算        |
| -------------------------------------------- | -------------------- | --------- |
| `cmd/check.go`                               | 新增                   | \~130 行   |
| `cmd/ps.go`                                  | 新增                   | \~110 行   |
| `cmd/script.go`                              | 新增（从 deploy 抽出）      | \~25 行    |
| `cmd/deploy.go`                              | `runScript` 改为调用公共实现 | -20 行     |
| `internal/proc/inspect.go`                   | 新增                   | \~60 行    |
| `internal/proc/proc_unix.go` / `_windows.go` | 各加 2 个函数             | \~40 行    |
| `internal/config/project.go`                 | `CheckConfig`        | \~30 行    |
| `cmd/root.go`                                | `AddCommand` ×2      | 2 行       |
| `assets/strings.yml` / `runbook.yml.tpl`     | 文案与模板                | \~50 行    |
| `cmd/check_test.go` / `ps_test.go`           | 测试                   | \~120 行   |
| `README.md` / `doc_build/commands/*.md`      | 文档                   | 2 节 + 2 页 |



***

## 9. 验收清单



1. `runbook ps` 在 running /stale/none 三态输出与 §3.1 一致；`--json` 字段稳定。

2. **关键用例**：`just dev`（前台，无 pid 文件）正在 :3210 运行时，`runbook check` 必须

* 不杀掉 dev 进程；

* 在自己分配的端口上完成 smoke，不因 3210 被占而误判通过。

1. `runbook check --no-smoke` 与现有 `just typecheck css-build` 输出 / 退出码等价。

2. `runbook check` 在 tsc 报错时退出码非零，且信息里含步骤序号与命令。

3. smoke 失败时输出已直接在终端可见，且 `.run/check.pid` 不残留、不产生日志文件。

4. 端口被外部进程占用时 `runbook ps` 输出占用者（macOS 有 `lsof`），`lsof` 不可用环境下退化为 "被其他进程占用"。

5. `GOOS=windows go build` 与 `GOOS=linux GOARCH=amd64 go build` 均通过。

6. `go test ./...` 通过；新增测试覆盖：pid 三态、`FreePort`、`check --no-smoke` 的步骤解析与失败传播、`-n` 输出。



***

## 10. 附录：hono-cms justfile 前后对照

**前**



```
ps:
    @bash -c 'pid=$(cat .run/server.pid 2>/dev/null || echo "-"); echo "pid: $pid"; ps -p "$pid" -o pid=,etime=,command= 2>/dev/null || echo "进程未在运行"; lsof -nP -iTCP:{{port}} -sTCP:LISTEN 2>/dev/null || echo "端口 {{port}} 未被占用"'

check: typecheck css-build
    @bash -c 'set -eu; trap "runbook down >/dev/null 2>&1 || true" EXIT; runbook start; curl -fsS http://127.0.0.1:{{port}}/api/health; echo; runbook down'
```

**后**



```
ps:
    @runbook ps

check:
    @runbook check
```

`typecheck` / `css-build` 两个 recipe 的职责移入 `runbook.yml` 的 `project.check.steps`；如果仍希望单独调用，justfile 保留 `typecheck: @bunx tsc --noEmit` 即可（与 steps 内容重复但无害）。
***

## 11. 实施记录（2026-12-30）

按第 6 节建议落地，另有 5 处实施时才发现、需要记录的偏差：

| # | 事项 | 处理 |
| - | --- | --- |
| 1 | 运行期输出语言 | 统一英文，与 `start` / `down` / `deploy` 一致；§3 的样例已替换为实际抓取的输出 |
| 2 | `proc.Start` 的子进程回收 | 新增 `go cmd.Wait()`。同进程内起停（`runbook check`）时子进程退出后成为僵尸，`kill(pid,0)` 仍成功 → `Stop` 永远等满宽限期并落到 SIGKILL（实测 ~2.8s 且打印误导性的 "forcing kill"）。回收后收尾即时且优雅（~0.3s） |
| 3 | smoke 停止宽限期 | 500ms → 2s；强制 kill 的诊断只在 `-V` 下输出，通过的 check 保持安静 |
| 4 | 端口判定顺序 | 改为「先 connect `127.0.0.1` / `[::1]`，再试绑 `0.0.0.0`」。macOS 的 SO_REUSEADDR 允许在 `127.0.0.1:port` 已被占用时成功绑定 `0.0.0.0:port`，只靠 bind 会把外部占用误判成空闲；`listening` 归属也改为与 `PortOwner` 对比，避免把别的进程的端口算到本进程头上 |
| 5 | 样例工程的 smoke 环境 | hono-cms 的 `project.check.env` 显式写 `development`：本机没有 `.env.production`，保持默认 production 会让 `just check` 在第一步就失败；有生产 env 的项目改回 `production` 即可 |

另外：`cmd/script.go` 抽出 `runShellScript`，`deploy.build_script` 与 `check.steps` 共用同一实现（原 `deployRunner.runScript` 里的 shell 选择逻辑没有复制第二份）。

验收结果：`go test ./...`、`go vet ./...`、三平台编译（macOS / linux amd64 / windows amd64）均通过；在 hono-cms 上 `just check` 端到端 1.4s，`just dev` 在 :3210 运行时 `runbook check` 不杀 dev、且把 smoke 跑在自己分配的端口上。
