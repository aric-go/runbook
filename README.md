# runbook

> Reusable Go CLI for project tasks, releases, and daemon lifecycle.

单二进制的 Go CLI，用约定收敛跨项目重复的任务命令。`bump` / `dev` / `start` / `down` / `logs` / `ps` 在没有配置时按 Bun workspace 约定零配置可用；项目根出现 `runbook.yml` 后，按其中的 `project:` / `deploy:` 段工作（随项目进 git，不读部署环境变量），`check` 要跑的命令也来自这里的 `project.check`。

## 安装

```sh
just macos-build && just macos-link   # 构建并软链到 /usr/local/bin
# 或仅构建当前平台
just macos-build
./dist/runbook --help
```

## 项目布局

`dev` / `start` / `down` / `logs` / `ps` / `check` / `deploy` 都从当前目录（或 `-c/--cwd`）向上定位项目根，再按布局决定入口与运行文件。两种布局：

| 布局 | 判定方式 | 默认入口 |
| --- | --- | --- |
| `workspace`（缺省） | 目录同时含 `package.json`、`apps/web/package.json`、`apps/server/` | `apps/server` + `src/index.ts`，PID/日志在 `.run/` |
| `single` | `runbook.yml` 声明 `project.layout: single`，目录含 `package.json` | 由 `project.start` 决定，例如 `app/server.tsx` |

单包项目在 `runbook.yml` 里声明布局与入口：

```yaml
project:
  layout: single
  dev:
    run: bun run dev             # runbook dev 执行这一条前台命令
  start:
    entry: app/server.tsx        # 入口，相对 dir
    port: 3210
    health_path: /api/health
    pid_file: .run/server.pid
    log_file: .run/server.log
```

未声明的字段回落到该布局的默认值；`-p/--port`、`-H/--health-path` 等 flag 仍可临时覆盖。

### 执行命令只有一种写法

`runbook.yml` 里凡是要「执行命令」的地方，字段名一律是 `run`，值是**一条命令**或**命令列表**：

```yaml
deploy:
  run: bunx tsc --noEmit            # 一条命令
  remote:
    run:                            # 命令列表：按顺序执行，失败即停
      - bun run css:build
      - bun db/migrate.ts
```

- 每条命令原文交给平台 shell（`sh -c`；Windows 为 `cmd /C`），支持 `&&`、管道、多步命令。
- **没有裸词解析**：不会把 `dev` 猜成 `package.json` 的 `dev` 脚本，要跑它就得写 `bun run dev`。
- **没有兼容层**：旧字段名（`project.dev.script` / `project.check.steps` / `deploy.build_script` / `deploy.remote.build_script` / `deploy.remote.migrate_script`）已删除，出现即报错并提示新名字。
- **未知字段直接报错**：写错字段名不会静默沿用旧行为。
- **行为开关必须显式写**：`deploy.bump`、`project.check.smoke.enabled` 不给默认值；纯参数（`timeout` / `port` / `install_args`）保留默认并由模板写明。
- `project.dev.run` 必须恰好一条（dev 是前台进程）；`deploy.run` / `deploy.remote.run` / `deploy.remote.exclude` / `project.check.run` 可以是空列表（跳过）。

## `dev`（别名 `d`）

定位项目根后，在根目录前台执行 `project.dev.run`（经由平台 shell；项目没有 `runbook.yml` 时用内建默认 `bun run dev`）：

- 子进程置于独立进程组（`Setpgid`），`SIGINT` / `SIGTERM` 转发给整个进程组，2s 后仍存活则 `SIGKILL` 兜底；Ctrl-C 时前后端一起退出。
- stdout / stderr 与退出码原样透传；被信号终止时返回 `128 + 信号值`（如 `SIGINT` → `130`）。

```sh
runbook dev              # 前台启动开发环境
runbook d                # 别名
runbook -c apps/web dev  # 从子目录定位项目根
```

无需额外 flag，仅使用全局 `-c/--cwd` 与 `-V/--verbose`（`-V` 输出子进程 PID、项目根与命令到 stderr）。`project.dev.run` 写了多条会直接报错。

## `bump`（别名 `bv`）

只读写当前目录（或 `-c/--cwd` 指定目录）下的 `package.json` 顶层 `version`：

- 不向上查找项目根，不假定任何 workspace 布局；
- 不调用 `npm` / `node` / `bun`，无外部运行时依赖；
- 没有 `version` 字段时，先在 `name` 之后补 `"version": "0.0.0"` 再递增，新脚手架也能直接用；
- 已有 `version` 时仅替换该值的字面量，**key 顺序、缩进、换行与其余字节原样保留**，嵌套 `version` 字段不受影响；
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

## `start`（别名 `up`）

定位项目根后，在 layout 决定的目录下（`workspace` → `apps/server`，`single` → 项目根）后台启动 `bun <project.start.entry>`（单包项目只要 `entry: app/server.tsx`）：

- PID 经临时文件原子写入 `project.start.pid_file`（默认 `.run/server.pid`），stdout/stderr 追加到 `project.start.log_file`（默认 `.run/server.log`）；进程以 `Setsid` 脱离终端。
- 幂等：若 PID 存活则直接提示已运行；若为陈旧 PID 则清理后启动。
- 轮询 `http://localhost:<port><health_path>`（端口与路径取 `project.start`，flag 可覆盖；默认 10s，间隔 250ms）；失败时杀掉子进程、清除 PID 并打印日志尾部 20 行。
- 环境由 `-m/--mode` 决定，跟 Vite 一样：`NODE_ENV=<mode>`，dotenv 文件就是 `.env.<mode>`（`development` → `.env.development`，`production` → `.env.production`）。runbook 不读也不校验这些文件——Bun 自己按 `NODE_ENV` 加载，有没有都照常启动。

```sh
runbook start              # 本地，NODE_ENV=development
runbook up -m production   # 生产，NODE_ENV=production + .env.production
runbook start -p 3399      # 覆盖端口
runbook start -H /ready -t 3s
```

| Flag | 说明 |
| --- | --- |
| `-p, --port <int>` | 后端端口，默认取 `project.start.port`（workspace 布局为 `3300`） |
| `-m, --mode <name>` | 模式，默认 `development`：决定 `NODE_ENV` 与 `.env.<mode>` |
| `-H, --health-path <path>` | 健康检查路径，默认取 `project.start.health_path`（缺省 `/health`） |
| `-t, --timeout <dur>` | 健康检查超时，默认 `10s` |

## `down`（别名 `dw`）

读 `project.start.pid_file`（默认 `.run/server.pid`）停止由 `start` 启动的后台服务：

- 向服务进程组发送 `SIGTERM`，等待 `--grace`（默认 `500ms`），仍存活则 `SIGKILL` 兜底；最后删除 PID 文件。
- PID 文件不存在时输出 `no running server` 并正常返回；陈旧 PID 自动清理。

```sh
runbook down             # 优雅停止，500ms 宽限期
runbook dw -g 2s         # 别名 + 延长宽限期
```

| Flag | 说明 |
| --- | --- |
| `-g, --grace <dur>` | `SIGTERM` 后等待退出的宽限期，默认 `500ms` |

## `logs`（别名 `l`）

纯 Go 跟踪 `project.start.log_file`（默认 `.run/server.log`，不依赖 `tail`）：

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

## `ps`（别名 `st`）

读 `project.start.pid_file`（默认 `.run/server.pid`）报告服务状态，不新增配置：

- **pid 三态**：`none`（没启动过）/ `stale`（进程已退出但 pid 文件残留，附带 `runbook down` 清理建议）/ `running`（存活，附运行时长与命令行）。
- **端口三态**：`listening`（占用者是本 pid）/ `occupied`（别的进程占着，用 `lsof`、Linux 退 `ss` 打占用者）/ `free`。探测先 connect `127.0.0.1` 与 `[::1]`，再试绑 `0.0.0.0`——macOS 上 `SO_REUSEADDR` 会让"绑定成功"并不等于端口空闲，只用 bind 判定会误报。
- 运行时长优先取 `ps` 的 `etime`，取不到回落到 pid 文件 mtime；stale 不让退出码变红，脚本判活用 `--json`。

```sh
runbook ps                # 人类可读
runbook st --json         # 机器可读
runbook ps -p 3300        # 探测别的端口
```

| Flag | 说明 |
| --- | --- |
| `-p, --port <int>` | 要探测的端口，默认取 `project.start.port` |
| `--json` | 输出机器可读 JSON（`state` / `port_state` 等） |

## `check`（别名 `ch`）

读 `runbook.yml` 的 `project.check`，先跑 `run` 再按 `smoke` 做一次隔离的冒烟：

- `run` 在项目根通过平台 shell 顺序执行，stdout/stderr 直通，任一条非零退出立即中止并报告失败位置。
- `smoke.enabled: true` 时用 `.run/check.pid` 起入口，**不碰 `project.start.pid_file`**；端口默认由内核分配（`port: 0`），因此 `just dev` 或后台服务正在运行时既不会被杀，也不会把自己的健康响应当成本次 smoke 通过。`proc.Start` 内建的健康轮询成功即通过，不需要额外 `curl`。
- 收尾用 2s 宽限期优雅停止（`-V` 才显示强制 kill 的诊断）。smoke 不写日志文件：这个进程只活几秒，输出直接打在终端上，失败原因当场可见。

```yaml
project:
  start:
    entry: app/server.tsx
    port: 3210
    health_path: /api/health
  check:
    run:                          # 顺序执行，失败即停
      - bunx tsc --noEmit
      - bun run css:build
    smoke:                        # 行为开关，必须显式写
      enabled: true               # false = 只跑 run
      mode: production            # 决定 NODE_ENV 与 .env.<mode>
      port: 0                     # 0 = 自动挑空闲端口
      timeout: 20s
```

```sh
runbook check              # run + smoke
runbook ch --no-smoke      # 只跑 run（等价原来的 just typecheck css-build）
runbook check -n           # 只看计划
runbook check -e development   # 本机没有 .env.production 时退让（flag 优先于配置）
```

| Flag | 说明 |
| --- | --- |
| `--no-smoke` | 只跑 `run`，跳过 smoke |
| `-p, --port <int>` | smoke 端口，`0` 表示自动分配（默认取 `project.check.smoke.port`） |
| `-m, --mode <name>` | smoke 的模式，默认取 `project.check.smoke.mode`（`production`） |
| `-t, --timeout <dur>` | smoke 健康检查预算，默认取 `project.check.smoke.timeout`（`20s`） |
| `-n, --dry-run` | 只打印步骤与 smoke 计划 |

## `init`（别名 `i`）

从内嵌模板 `internal/config/assets/runbook.yml.tpl` 在项目根生成 `runbook.yml`；尚未识别出项目根时写入当前目录（方便单包项目第一次落地）：

```sh
runbook init          # 生成 runbook.yml；已存在时报错
runbook i -f          # 覆盖已存在的文件
```

生成文件按子命令分段：`project:`（`layout` / `dev.run` / `start` / `check.run` + `check.smoke`）与 `deploy:`（`bump` / `run` / `local: {}`，远端示例以注释给出 `host` / `app_dir` / `service` / `exclude` / `run`），不含 `version` 字段；文件随项目进 git，只放非敏感配置，凭据留在被 gitignore 的 `.env.production`。

| Flag | 说明 |
| --- | --- |
| `-f, --force` | 允许覆盖已存在的 `runbook.yml` |

## `deploy`（别名 `dp`）

读取项目根 `runbook.yml` 的 `deploy:` 段，校验后按「干净树校验 → 本机构建 → 版本号递增 → 发布」执行：

- 干净树校验：`git status --porcelain` 有未提交的改动就中止——服务器拿到的就是这棵树，能跑的东西必须能被某个 commit 说清；构建产物被 gitignore，不会挡住部署。确实要发脏树时加 `--allow-dirty`（会打印警告）。
- 本机构建：`deploy.run` 按顺序在本机执行（CSS、JS、类型检查都放这里），**所有打包只发生在这台机器**，服务器只负责收产物和跑进程。
- 版本递增：文件由 `project.layout` 推导——workspace 是 `apps/server/package.json`，single 是根 `package.json`——递增后提交 `chore(release): vX.Y.Z`；`bump` 一个键就是目标级别（`patch` / `minor` / `major`），写 `none` 跳过递增。顺序是本机先构建、再 bump，所以部署失败不会留下版本已递增的空转提交。
- 目标就是 `deploy` 段里声明的那个子段，且只能声明一个：`deploy.local` 或 `deploy.remote`。
- `deploy.local`：本机部署，没有别的输入——复用 `internal/proc` 以 `NODE_ENV=production`（即 `-m production`，会加载 `.env.production`）重启后端并轮询健康检查，端口与健康路径取 `project.start`。
- `deploy.remote`：服务器上**没有 git，也不打包**，整棵树 rsync 过去，远端只装依赖、跑命令、重启。要配的只有 `host` / `app_dir` / `service` / `exclude` / `run`，其余全部推导：

```yaml
deploy:
  bump: patch                      # patch | minor | major | none
  run: [bun run css:build, bun run js:build]   # 本机构建，CSS 与 JS 都在这台机器打包
  remote:                          # 声明这一段 = 部署到服务器（本机部署写 local: {}）
    host: aly1                     # ssh 别名
    app_dir: /srv/hono-cms         # 服务器上的目录，不存在就 mkdir -p，内容被这棵树覆盖
    service: hono-cms              # systemd unit
    exclude: []                    # 在固定排除规则之外追加的 rsync exclude（如 docs/、*.log）
    run: []                        # 同步之后、重启之前跑的命令，迁移放这里
```

  流水线固定六步：
  1. 校验工作区干净（`--allow-dirty` 可放宽），避免把无人描述的树发到服务器。
  2. 本机 `deploy.run` 构建，任一条失败即停。
  3. `bump` 递增版本并提交（`none` 跳过）。
  4. 预检远端：`mkdir -p app_dir`，检查 `bun` / `curl` / `rsync` 就位（服务器不需要 git）。
  5. `rsync -az --delete --itemize-changes <root>/ <host>:<app_dir>/` 同步整棵树，固定排除 `.git/` `node_modules/` `storage/` `.run/` `tmp/` `.env*` `.DS_Store`，再叠加 `remote.exclude`；随后 `bun install --frozen-lockfile`，`remote.run` 以多行 `set -eu` 脚本下发（失败即中止，不会重启）。
  6. `systemctl restart <service>` → 轮询 `project.start.health_path`（30s 预算），失败时打印 `journalctl -n 50`；成功则写 `.deploy-revision`（`<sha>[+dirty] <时间>`，服务器上唯一能回答"这里跑的是哪版"的东西）。
- 运行期数据不参与同步：`storage/`（库、上传、备份）、`.run/`、`.env*` 都在固定排除里，`--delete` 也不会把它们删掉；迁移脚本是源码，随 rsync 走，"什么时候跑迁移"由 `remote.run` 决定（迁移失败即中止、旧进程继续服务）。
- 回滚：服务器没有 git，回滚就是本地 `git checkout` 回旧提交再 `runbook deploy --allow-dirty`（或直接部署旧分支）；输出里会打印上一个 revision。
- 任何未知字段（含已删除的 `deploy.mode` / `deploy.level` / `deploy.target` / `deploy.remote.copy` / `deploy.remote.branch` / `deploy.version_file` / `db_file` / `backup_dir` / `migrate` / `health_path` / `install_args` 等）都会在加载 `runbook.yml` 时报错，不做兼容。
- `-n/--dry-run` 只做配置与依赖预检并打印计划（含 rsync / ssh 原文），不产生副作用；不再读取任何 `DEPLOY_*` / `BUN_REGISTRY` 环境变量。

```sh
runbook init                     # 首次生成配置
runbook deploy -n                # 预演计划
runbook deploy                   # 构建 + bump + 发布
runbook dp minor                 # 位置参数覆盖 bump 级别
runbook dp --allow-dirty         # 明知有未提交改动仍发布
```

| Flag | 说明 |
| --- | --- |
| `-n, --dry-run` | 只打印将要执行的步骤与命令，不修改文件与远端 |
| `--allow-dirty` | 允许部署未提交的改动（默认拒绝，因为服务器跑的是这棵树） |

## 设计与计划

- [实施计划](docs/requirements/002-implementation-plan.md)：命令规格与真实项目迁移验证（含按需加载 `runbook.yml` 的修订说明）。
- [deploy 子命令设计](docs/superpowers/specs/2026-12-29-deploy-command-design.md)：`init` / `deploy` 的配置契约、校验规则与执行编排。
- [check / ps 收编](docs/requirements/004-check-and-ps.md)：把 justfile 里的检查与状态探测收进 CLI。
- [配置命令写法统一](docs/requirements/005-config-command-unification.md)：`run` 一种写法、单一执行器、无兼容层、未知键报错。
- [deploy 改为 rsync 整树同步](docs/requirements/006-deploy-rsync.md)：服务器不留 git、不在远端打包，本机构建后整树 rsync。
- 帮助文案集中在 `internal/config/assets/strings.yml`，由 Viper 读取内嵌文案。

## 开发

```sh
go test ./...
go vet ./...
just macos-build
```
