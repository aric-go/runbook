# 002 - runbook 实施计划

> 目标：把跨项目重复的任务入口（`justfile` + `bin/` shell 脚本 + 根 `package.json` 编排）收敛为一个 Go 单二进制 `runbook`，每个项目只需一份声明式配置。
> 参考样本：`konstaui-bun-starter`（`justfile` 86 行 + `bin/` 4 个脚本 318 行 + 根 `package.json` scripts）。

---

## 1. 背景与范围

### 1.1 要解决的真实问题

从 `konstaui-bun-starter` 的梳理结果看，每个同类项目都在重复实现同一套与业务无关的逻辑：

| 重复内容 | 当前实现 | 痛点 |
|---|---|---|
| 后台服务生命周期 | `bin/up`（50 行）+ `bin/down`（30 行） | PID 文件、陈旧 PID、`SIGTERM → SIGKILL` 兜底、单次健康检查（与远端 20 次重试不一致） |
| 版本号递增 | `bin/bump-version`（26 行） | 需要为每个项目复制 `npm version ... --no-git-tag-version --workspaces=false` 与 stdout 去 `v` 前缀 |
| 发布流水线 | `bin/deploy`（189 行） | 本机验证/远端 ssh+rsync+systemd 两套分支、参数校验、健康检查轮询、journalctl 兜底；注释还残留旧项目名 |
| 命令入口 | `justfile`（86 行）+ 根 `package.json` | 9 个别名、变量注入、薄转发规则需要在每个项目重复维护 |
| 状态与日志 | `just logs` + `.run/` | 无 `status` 命令；`bin/deploy` 反向调用 `just`，与入口层形成循环依赖 |

### 1.2 设计目标

1. **一份配置、一个二进制**：项目根放 `runbook.yml`（进 git），声明目录、端口、env、命令与部署参数；`runbook` 二进制跨项目通用。
2. **正交原子命令 + 高层组合命令**：`bump`、`build`、`serve`、`deploy` 各司其职，消除 `serve-prod` 与 `deploy` 的语义重叠。
3. **契约稳定**：保持与 `just` 习惯一致的短命令与别名；stdout 纯净（可供管道或脚本捕获），诊断信息走 stderr。
4. **消除隐式依赖**：CLI 直接执行底层工具，不再反向调用 `just`。

### 1.3 非目标

- 不取代 `just`、Bun/npm、Vite、drizzle-kit 等底层工具；`runbook` 只负责编排与进程/状态管理。
- 不做通用任务调度器、CI/CD 平台或分布式部署系统。
- 不接管数据库迁移 SQL 的生成规则，仅调用项目配置的命令。
- 首期不承诺 Windows 后台进程管理（Unix 信号与 PID 语义）。

---

## 2. 现有仓库基线

`runbook` 由 gtpl 初始化，现状如下，后续实现必须沿用：

- **技术栈**：Go 1.27.0、`github.com/spf13/cobra v1.8.1`、`github.com/spf13/viper v1.20.1`。
- **入口**：`main.go` → `cmd/root.go` → `internal/config.InitConfig()`（用 `go:embed` 读取 `internal/config/assets/strings.yml`）。
- **仓库约定**（见 `CLAUDE.md`）：
  - 所有 flag 使用带短名的 `StringP` / `BoolP` / `IntP` 等 `P` 系列方法；
  - 每个子命令都要有 `Aliases`；
  - 文案集中在 `internal/config/assets/strings.yml`，由 Viper 读取，不硬编码；
  - 版本号由构建时 `-ldflags "-X cmd.version=$(vst show)"` 注入，不写死运行时逻辑；
  - 用户级配置约定位置为 `~/.config/runbook/config.yml`；
  - 需求/计划文档放 `docs/requirements/NNN-标题.md`；
  - 测试从简：只对容易出错的纯逻辑写表驱动测试，其余靠 dry-run 与真实项目手动验证。
- **保留的构建链路**：`justfile` 中的 `just start`、`just macos-build`、`just linux-build`、`just build-all` 等用于构建 `runbook` 自身，与项目配置文件 `runbook.yml` 互不冲突。

---

## 3. 核心设计

### 3.1 配置模型（v1）

项目根 `runbook.yml` 草案（所有路径相对项目根，支持环境变量覆盖）：

```yaml
schema: 1
name: konstaui-bun-starter

paths:
  web: apps/web
  server: apps/server
  run: .run
  versionFile: apps/web/package.json

ports:
  api: 3300
  web: 5300

service:
  command: "bun src/index.ts"        # 在 paths.server 下执行
  workdir: apps/server
  envFile: .env                      # local
  envFileProd: .env.production       # production
  healthPath: /health
  pidFile: .run/server.pid
  logFile: .run/server.log
  stopGracePeriod: 500ms             # SIGTERM → SIGKILL 等待
  healthTimeout: 10s                 # 统一轮询超时与间隔

commands:
  dev: "bun run --parallel dev:api dev:web"
  build: "bun run build:prod"
  typecheck: "bun run typecheck"
  lint: "bun run lint"
  dbGenerate: "bun run --cwd apps/server db:generate"
  dbMigrate: "bun run --cwd apps/server db:migrate"
  dbBackup: "bash apps/server/script/db_backup.sh"

deploy:
  target: all                        # all | web | api
  webDist: apps/web/dist
  remote:
    # 敏感信息不进 git，由环境变量或 ~/.config/runbook/config.yml 提供
    host: "${DEPLOY_HOST}"
    appDir: "${DEPLOY_APP_DIR}"
    webDir: "${DEPLOY_WEB_DIR}"
    systemdService: "${DEPLOY_SERVICE}"
    publicUrl: "${DEPLOY_PUBLIC_URL}"
    bunRegistry: "https://registry.npmmirror.com"
```

**配置查找顺序**：`--config/-c` 指定 → 当前目录向上查找 `runbook.yml` → 默认值 + `~/.config/runbook/config.yml`。使用 Viper 加载并启用未知字段校验，避免拼写错误被静默忽略。

**环境变量优先级**：命令行 flag > 环境变量（如 `API_PORT`、`WEB_PORT`、`DEPLOY_*`）> 项目 `runbook.yml` > 内置默认值。`runbook init` 从 `//go:embed` 模板生成带注释的 `runbook.yml`。

### 3.2 命令设计

与 `just` 别名习惯对齐，命令与短别名如下（具体文案进入 `strings.yml`）：

| 命令 | 别名 | 职责 | 关键参数 |
|---|---|---|---|
| `init` | `i` | 生成 `runbook.yml` 模板 | `-f/--force` 覆盖 |
| `dev` | `d` | 前台并行执行 `commands.dev`，整组信号转发与退出 | `--env` |
| `up` | `u` | 后台启动 `service.command`，写 PID、追加日志、健康轮询 | `-e/--env=local\|prod`、`-p/--port` |
| `down` | `dw` | 读 PID → `SIGTERM` → 等待 → `SIGKILL` 兜底 → 清 PID | — |
| `logs` | `l` | 跟踪 `service.logFile` | `-n/--lines=100`、`-f/--follow=true` |
| `status` | `st` | 显示 PID 存活与 `/health` 探测结果（新增，补齐现状空白） | `-p/--port` |
| `build` | `b` | 执行 `commands.build` | `--dry-run` |
| `typecheck` | `tc` | 执行 `commands.typecheck` | `--dry-run` |
| `lint` | `ln` | 执行 `commands.lint` | `--dry-run` |
| `bump` | `bv` | 在 `paths.web` 下调用 `npm version <level> --no-git-tag-version --workspaces=false`，去 `v` 前缀后输出纯版本号 | `-l/--level=patch\|minor\|major`、`-c/--commit` |
| `serve` | `sp` | `build` → `down` → `up --env=prod`，仅本机生产验证，不 bump、不 commit | — |
| `deploy` | `dp` | 发布流水线：`target=all\|web\|api`；无 `DEPLOY_HOST` 走本机验证，否则远端 ssh/rsync/systemd | `-t/--target`、`-l/--level`、`--commit`、`--dry-run` |
| `db` | — | 子命令组：`generate` / `migrate` / `backup`（`backup` 支持保留份数与 `--dry-run`） | 见各子命令 |

**全局 flag**：`-c/--config`、`-v/--verbose`、`--dry-run`、`--version`。

**命令语义澄清**：
- `bump` 只改版本、不打 tag、不自动 commit；`--commit` 显式开启时才提交 `paths.versionFile`（消息 `chore(release): vX.Y.Z`）。
- `deploy` 在 `target` 含 `web` 时默认 `bump patch`；`target=api` 不动版本号；`--commit` 控制版本提交，`--no-bump` 可显式禁用。
- `serve` 与 `deploy` 完全解耦，前者不触发 bump。

### 3.3 关键实现策略

1. **进程与信号（Unix 优先）**
   - 后台启动使用 `exec.Command` + `SysProcAttr{Setsid: true}`，脱离父终端，重定向 stdout/stderr 到 `logFile`（追加模式）；PID 写文件采用临时文件 + 原子 rename。
   - `up` 的幂等检查：PID 存在且 `kill -0` 成功则提示已运行并返回 0；陈旧 PID 自动清理。
   - 健康检查统一为**带超时与固定间隔的轮询**（例如 10s / 250ms），替代 `bin/up` 单次 `sleep 1 && curl`；失败时打印日志尾部 N 行并清理 PID。
   - `down` 先 `SIGTERM`，等待 `stopGracePeriod` 后仍存活则 `SIGKILL`（保留对 Bun 1.4 后台进程收不到 SIGTERM 的兜底），最后删除 PID 文件。
   - `dev` 前台并行：维护子进程表，收到 `SIGINT/SIGTERM` 时向整组转发，全部退出后统一返回；不自行在 Go 里拼 `&` + `wait`。
2. **版本递增**
   - 固定调用 `npm version <level> --no-git-tag-version --workspaces=false`（`--workspaces=false` 绕开 `workspace:*` 的 `EUNSUPPORTEDPROTOCOL`）；解析最后一行 `vX.Y.Z`，去前缀输出。
   - 明确只使用 `paths.versionFile` 所在包作为版本源，与根 `package.json` 解耦；执行前校验 npm 可用与文件存在。
3. **远端部署**
   - 前置检查：本地工具（`bun`/`rsync`/`ssh`/`curl`）、必填环境变量、`ssh -o BatchMode=yes -o ConnectTimeout=6` 连通性。
   - `web`：`rsync -az --delete --no-owner --no-group <webDist>/ <host>:<webDir>/`。
   - `api`：同步根 `package.json` + `bun.lock` 与 `service.workdir`，排除 `node_modules`、`data`、`.run`、`dist`、`.env`、`.env.production`（保留远端私有配置与数据库）；远端 `bun install --production --filter <workspace> --registry=<bunRegistry>` → `systemctl restart <systemdService>` → 健康轮询 → 失败输出 `journalctl -u <service> -n 30 --no-pager`。
   - `verify_public`：配置 `publicUrl` 时检查 `<publicUrl><healthPath>`，失败仅警告。
4. **输出契约**
   - `step/ok/warn/die` 统一输出到 stderr（或 TTY 时带颜色），保证 `bump` 等命令的 stdout 只有机器可读结果。
   - 退出码：`0` 成功、`1` 一般失败、`2` 配置错误、`3` 前置依赖缺失；便于脚本分支判断。

### 3.4 目录结构规划

```
cmd/
  root.go            # 保留，注册全局 flag 与子命令
  init.go dev.go up.go down.go logs.go status.go
  build.go typecheck.go lint.go bump.go serve.go deploy.go db.go
internal/
  config/            # 现有 embed strings.yml + 新增 project.go（runbook.yml 加载与校验）
    project.go
    assets/strings.yml
    assets/runbook.yml     # init 命令的模板
  runner/            # 命令执行、并行编排、dry-run、stdin/stdout/stderr 接管
  proc/              # PID 文件、后台启动、信号停止、健康轮询
  version/           # npm version 封装、输出解析、可选 git commit
  deploy/            # 本机验证 / 远端 ssh+rsync+systemd 流水线
  ui/                # step/ok/warn/die 与颜色/TTY 降级
```

所有新增命令沿用 `CLAUDE.md` 约定：`Aliases`、带短名的 `P` 系列 flag、文案集中在 `strings.yml`、纯逻辑表驱动测试。

---

## 4. 分阶段实施路线

| 阶段 | 内容 | 验收标准 |
|---|---|---|
| **Phase 0 基线固化** | 在 `konstaui-bun-starter` 记录现有 `just` / `bin` 命令的行为与输出，确认 `runbook.yml` v1 schema | schema 能完整表达样本项目的全部配置；无遗漏字段 |
| **Phase 1 MVP 闭环** | `config/project.go`、`runner`、`proc`、`ui`；命令 `init`、`dev`、`up`、`down`、`logs`、`status`、`build`、`typecheck`、`lint`、`bump` | 在 `konstaui-bun-starter` 可替代对应 `just` 命令；`bump` 输出纯版本号且不打 tag/commit；`go test ./...` 与 `just macos-build` 通过 |
| **Phase 2 发布链路** | `serve`、`deploy`（本机验证 + 远端）、健康检查轮询、`--dry-run`、失败日志输出 | 替代 `just serve-prod` 与 `just deploy`；远端部署切断对 `just` 的反向依赖；`--dry-run` 输出完整可执行命令序列 |
| **Phase 3 数据库与自定义** | `db generate/migrate/backup`（`VACUUM INTO` + 备份轮转）；`commands:` 支持任意自定义命名命令 | 替代 `just db-generate` / `db-migrate` / `db-backup`；备份保留策略可配置 |
| **Phase 4 迁移与文档** | 选 1~2 个项目实际接入，将 `justfile` 收敛为薄别名或移除；同步 `README.md`、`__sites__/index.md`、`CLAUDE.md`；发布二进制 | `just macos-link` 或 `just linux-upload-server` 可用；文档与实现一致 |

第一阶段优先垂直切片：`config/project.go` + `runner` + `init` + `bump`，尽早跑通「配置加载 → 命令执行 → stdout 契约」主链路。

---

## 5. 风险与对策

| 风险 | 说明 | 对策 |
|---|---|---|
| Unix 信号与进程组 | `nohup ... &` 的后台进程可能受父终端影响；Bun 1.4 收不到 SIGTERM | 使用 `Setsid` 脱离终端；`SIGTERM` + 可配置宽限期 + `SIGKILL` 兜底；仅按 PID 文件管理单实例 |
| `workspace:*` 协议冲突 | 在 `apps/web` 直接跑 `npm version` 会先改文件再报 `EUNSUPPORTEDPROTOCOL` | 固定 `--no-git-tag-version --workspaces=false`，解析输出校验 `vX.Y.Z` 格式 |
| 双版本源歧义 | 根与 web 同时有 `version` 会导致部署版本不一致 | `versionFile` 明确指向 `apps/web/package.json`，`init` 模板与文档强调单一来源 |
| 配置漂移 | 项目结构演进后 `runbook.yml` 失效 | `schema: 1` 版本号 + 严格未知字段校验 + 必填项检查 |
| Windows 行为差异 | PID、信号、shell 与 Unix 不等价 | Phase 1~3 显式标记 Windows 不支持 `up`/`down`/`dev`，给出清晰错误而非静默异常；构建仍保持三平台通过 |
| 测试成本 | 进程与 ssh 等外部副作用难以单测 | 按 `CLAUDE.md` 从简策略，仅对配置解析、版本输出解析、健康判定、备份轮转等纯逻辑写表驱动测试，外部命令用 `--dry-run` + 真实项目验证 |
| 与仓库自身 `justfile` 混淆 | `runbook` 仓库用 `justfile` 构建自己 | 明确 `justfile` 只管本仓库开发/发布，`runbook.yml` 是被管理项目的配置 |

---

## 6. 迁移映射速查（以 `konstaui-bun-starter` 为例）

| 现有命令 | runbook 命令 | 备注 |
|---|---|---|
| `just dev` / `d` | `runbook dev` / `d` | 前台并行，信号整组转发 |
| `just up [prod]` | `runbook up [-e prod]` | 统一健康轮询 |
| `just down` / `dw` | `runbook down` / `dw` | SIGTERM → SIGKILL 兜底 |
| `just logs 200` / `l` | `runbook logs -n 200` / `l` | 日志跟踪 |
| — | `runbook status` / `st` | 新增状态查询 |
| `just bump [minor]` | `runbook bump [-l minor]` | 内部调用 `npm version` |
| `just build` / `b` | `runbook build` / `b` | 转发 `commands.build` |
| `just typecheck` / `tc` | `runbook typecheck` / `tc` | 转发 `commands.typecheck` |
| `just lint` | `runbook lint` / `ln` | 转发 `commands.lint` |
| `just serve-prod` | `runbook serve` / `sp` | 不 bump、不 commit |
| `just deploy [target] [level]` / `dp` | `runbook deploy [-t] [-l]` / `dp` | 本机验证或远端部署 |
| `just db-generate` / `g` | `runbook db generate` | Phase 3 |
| `just db-migrate` | `runbook db migrate` | Phase 3 |
| `just db-backup` | `runbook db backup` | Phase 3 |

---

## 7. 下一步

确认本计划后，从 **Phase 0 + Phase 1 垂直切片** 开始：先实现 `internal/config/project.go`、`internal/runner`、`cmd/init.go` 与 `cmd/bump.go`，并在 `konstaui-bun-starter` 上做首次真实项目验证。
