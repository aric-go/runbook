# 设计：`init` / `deploy` 子命令与项目级 `runbook.yml`

日期：2026-12-29

## 背景

`konstaui-bun-starter` 已完成前 5 个命令（`bump` / `dev` / `start` / `down` / `logs`）向 `runbook` 的迁移，但 `bin/deploy` 仍留在项目内。该脚本有 189 行，通过 7 个 `DEPLOY_*` 环境变量、`API_PORT`、`BUN_REGISTRY` 与两个位置参数控制行为，并以 `DEPLOY_HOST` 是否非空隐式切换本机验证 / 远端发布两种模式；同时存在远端依赖预检漏 `runbook`、远端端口与本机耦合、健康检查窗口固定 10s、shell 字符串拼接等缺陷。

两份前置文档已给出结论与配置契约：

- `~/github/aric-tpls/konstaui-bun-starter/docs/001-deploy-analysis.md`：`bin/deploy` 全链路分析、8 类风险与简化方案 A / B / C。
- `~/github/aric-tpls/konstaui-bun-starter/docs/002-deploy-config.md`：项目级配置 `runbook.yml` 的写法——按子命令分段、当前仅落地 `deploy:` 段、取消整套环境变量、无 `version` 字段。

本文回答：**在 `runbook` 中如何设计 `init` 与 `deploy` 两个子命令**，以及它们共用的项目级配置加载机制。

### 与既有约束的关系

`docs/requirements/002-implementation-plan.md` §1 曾定下「零配置文件」与「最小命令集 5 个」两条硬约束。本设计是**有意识的修订**，而非遗漏：

1. 配置项过多且存在模式切换，继续用 flag + 环境变量会重现 `bin/deploy` 的隐式行为与校验分散问题。
2. 项目级 `runbook.yml` **按需加载**：`bump` / `dev` / `start` / `down` / `logs` 仍保持零配置可用，不因引入配置文件而改变既有命令的行为或增加使用门槛。
3. 顶层按子命令分段，为后续命令预留扩展位，避免每个命令各建一个配置文件。

---

## 设计

### 1. 命令定义

| 项 | 值 |
|---|---|
| 命令名 | `deploy` |
| 别名 | `dp`（对齐 `konstaui-bun-starter` 的 `just dp`） |
| 用法 | `runbook deploy [target] [level]` |
| 位置参数 | `target`：`all` \| `web` \| `api`（默认取 `deploy.target`）；`level`：`patch` \| `minor` \| `major`（默认取 `deploy.level`） |
| 新增 flag | `-n/--dry-run`：只做配置与依赖校验，打印将要执行的步骤与外部命令，不产生副作用 |
| 全局 flag | `-c/--cwd`（项目根定位起点，默认 `.`）、`-V/--verbose` |
| 文案 | `short` / `long` / flag 说明集中在 `internal/config/assets/strings.yml`，遵循 `CLAUDE.md`「所有 flag 用 `P` 系列方法」的约定 |

`justfile` 中的 `deploy` 保持一行薄包装：`@runbook deploy {{target}} {{level}}`；不再透传任何环境变量。

### 2. `init` 命令（生成 `runbook.yml`）

| 项 | 值 |
|---|---|
| 命令名 | `init` |
| 别名 | `i` |
| 用法 | `runbook init` / `runbook init -f` |
| 新增 flag | `-f/--force`：目标文件已存在时允许覆盖（默认拒绝覆盖，提示使用 `-f`） |
| 全局 flag | `-c/--cwd`（项目根定位起点，默认 `.`）、`-V/--verbose` |
| 模板 | `internal/config/assets/runbook.yml.tpl`，由 `//go:embed` 打进二进制（沿用 `CLAUDE.md`「有 `init` 命令时模板放在 `internal/config/assets/`」的既有约定） |

执行流程：

1. 从 `-c/--cwd` 调用 `internal/project.FindRoot` 定位项目根。
2. 检查 `<root>/runbook.yml`：已存在且未指定 `-f/--force` 时，报错并提示「已存在 runbook.yml，如需覆盖请加 -f」，不修改文件。
3. 读取内嵌模板 `runbook.yml.tpl` 并原样写入 `<root>/runbook.yml`，stdout 输出生成路径。

模板内容为 `002-deploy-config.md` §3 的**本机最小配置**（`deploy.mode: local`、`target: all`、`level: patch`、`local` 段），远端段以注释形式给出示例，用户按需启用。模板不含 `version` 字段。

**取舍**：不额外维护仓库根目录的 `runbook.example.yml`，避免两份模板漂移；`init` 是配置文件的唯一生成入口，模板随二进制版本一起演进。`runbook.yml` 纳入目标项目 git 管理（**不加入 `.gitignore`**），与代码一同版本化、可审查；文件内只放非敏感配置，凭据仍留在各自被忽略的 `.env.production` 等文件中。

### 3. 项目级配置加载

- **文件**：项目根 `runbook.yml`（纳入 git 版本控制，不加入 `.gitignore`），由 `runbook init` 生成。无 `version` 字段。
- **定位**：从 `-c/--cwd` 出发调用 `internal/project.FindRoot` 定位项目根，再读取根目录 `runbook.yml`；`deploy.local.env_file` 等相对路径均相对项目根解析。
- **与内置文案隔离**：`internal/config/config.go` 的 `InitConfig()` 继续用 `//go:embed` 读取全局 `strings.yml`。新增 `config.LoadProject(root string)`，使用**独立的 `*viper.Viper` 实例**读取 `runbook.yml` 并反序列化为强类型结构，不向全局 viper 合并，避免键污染与命令文案被覆盖。

```go
type ProjectConfig struct {
    Deploy DeployConfig `mapstructure:"deploy"`
}

type DeployConfig struct {
    Mode        string       `mapstructure:"mode"`         // local | remote
    Target      string       `mapstructure:"target"`       // all | web | api
    Level       string       `mapstructure:"level"`        // patch | minor | major
    BuildScript string       `mapstructure:"build_script"` // 用户配置的构建脚本；留空跳过构建
    Local       LocalConfig  `mapstructure:"local"`
    Remote      RemoteConfig `mapstructure:"remote"`
}

type LocalConfig struct {
    APIPort       int    `mapstructure:"api_port"`
    HealthPath    string `mapstructure:"health_path"`
    HealthTimeout string `mapstructure:"health_timeout"`
    EnvFile       string `mapstructure:"env_file"`
}

type RemoteConfig struct {
    Host          string `mapstructure:"host"`
    AppDir        string `mapstructure:"app_dir"`
    WebDir        string `mapstructure:"web_dir"`
    Service       string `mapstructure:"service"`
    PublicURL     string `mapstructure:"public_url"`
    APIPort       int    `mapstructure:"api_port"`
    HealthPath    string `mapstructure:"health_path"`
    HealthTimeout string `mapstructure:"health_timeout"`
    BunRegistry   string `mapstructure:"bun_registry"`
    RSyncDelete   bool   `mapstructure:"rsync_delete"`
}
```

未知顶层段忽略（向前兼容其他子命令），`deploy:` 段缺失则报错。

### 4. 校验前置（一次性、无副作用）

在 `RunE` 开头按 `002-deploy-config.md` §5 顺序完成，任一失败直接返回错误且不触碰文件与远端：

1. `runbook.yml` 存在；缺失时提示先运行 `runbook init`。
2. `deploy:` 段存在，其他未知顶层段忽略。
3. 枚举白名单：`mode`、`target`、`level`。
4. 按 `mode × target` 校验条件必填（`local.api_port` / `local.env_file`；`remote.host` / `remote.web_dir` / `remote.app_dir` / `remote.service`）。
5. 字符串字段安全校验：`host`、`app_dir`、`web_dir`、`service`、`public_url` 只允许安全字符，禁止空白、引号、`;`、`$`、反引号与换行。
6. 依赖预检：本机 `runbook`、`bun`、`curl`、`git`；`mode: remote` 再检 `ssh`、`rsync`。
7. `mode` 无关的另一侧配置段忽略，不因缺失报错。
8. 旧环境变量检测：若仍残留 `DEPLOY_*` / `API_PORT` / `BUN_REGISTRY`，打印一次迁移提示并忽略，不参与任何分支判断。

健康检查端口与超时分别来自 `deploy.local` 与 `deploy.remote`，彻底解耦本机与远端（修复 001 §7.3、§7.4）；依赖预检统一包含 `runbook`（修复 001 §7.1）。

### 5. 执行编排

| 阶段 | 本机模式（`mode: local`） | 远端模式（`mode: remote`） |
|---|---|---|
| 版本递增 | `target ∈ {web, all}` 时调用 `internal/version` 递增 `apps/web/package.json`（复用 `bump` 逻辑，不启动子进程），并 `git commit -m "chore(release): vX.Y.Z" -- apps/web/package.json` | 同左 |
| 前端构建 | 执行 `deploy.build_script`（默认 `bun run build:prod`，留空跳过构建）→ `apps/web/dist` | 同左，静态产物目录固定 `apps/web/dist` |
| 服务启停 | `target ∈ {api, all}` 时复用 `internal/proc.Stop` + `Start`，按 `deploy.local` 传入端口、`NODE_ENV=production`、`health_path`、`health_timeout` | `target ∈ {web, all}`：`rsync` 静态产物到 `web_dir`；`target ∈ {api, all}`：`rsync` 代码到 `app_dir/apps/server`、远端 `bun install --production --filter @starter/server --registry=...`、`systemctl restart <service>` |
| 验收 | 复用 `internal/proc` 的健康轮询，打印 `http://localhost:<api_port><health_path>` | 轮询远端 `http://<host>:<api_port><health_path>`；`public_url` 非空时额外验收公网 `/health`，失败仅警告 |

**关键实现约束**

- 除用户配置的 `deploy.build_script` 外，所有外部命令使用 `exec.Command(name, args...)` 参数数组，不拼接 shell 字符串（修复 001 §7.5）；`build_script` 属于随项目进 git 的受信任脚本，通过 `sh -c`（Windows `cmd /C`）执行以支持多步命令；`--dry-run` 输出将执行的命令与参数供人工核对。
- 版本提交仍先于构建（001 §7.2），沿用现有脚本行为；不做自动回滚（001 §7.7）。
- 远端 `rsync --delete` 仅在 `deploy.remote.rsync_delete: true` 时启用，默认关闭，避免误删线上文件。
- 跨平台：本机模式与其他命令一致；远端模式依赖 `ssh` / `rsync`，在 Windows 上预检失败时给出明确错误（与 `start` / `down` 的处理方式一致）。

### 6. 同步与迁移清单

实现 `init` 与 `deploy` 时需同步：

| 位置 | 改动 |
|---|---|
| `cmd/init.go`、`cmd/deploy.go`、`cmd/root.go`、`strings.yml` | 两个新命令注册、别名 `i` / `dp`、文案与 `-f/--force`、`-n/--dry-run` |
| `internal/config/` | `runbook.yml.tpl` 内嵌模板、`LoadProject` + 配置结构 + 表驱动校验测试 |
| `CLAUDE.md` | 架构树、配置章节（补充项目级 `runbook.yml` 与 `init` 模板）、新增命令约定 |
| `docs/requirements/002-implementation-plan.md` | 修订 §1 硬约束与 §7 迁移表（增加 `just deploy` → `runbook deploy`） |
| `__sites__/` | 新增 `commands/init.mdx` 与 `commands/deploy.mdx`、更新两份 `_meta.json`、`index.mdx` 命令速览与 `rspress.config.ts` 的 `commandGroups` |
| `README.md` | 命令列表补充 `init` / `deploy` 与 `runbook.yml` 说明 |
| 样本项目 `konstaui-bun-starter` | `justfile` 薄包装改为 `runbook deploy`；删除 `bin/deploy`；运行 `runbook init` 生成 `runbook.yml` 并提交进 git（不动 `.gitignore`）；清理 `AGENTS.md` / `README.md` 中的 `DEPLOY_*` 说明 |

---

## 不做的事

- 不做交互式 `init` 向导、不自动探测端口 / 服务名 / 远端目录；模板只提供本机最小配置，用户按需编辑。
- 不做用户级 `~/.config/runbook/config.yml`，也不做多环境 profile、配置继承或 `version` 字段（已确认不需要）。
- 不读取任何环境变量作为部署配置回退，避免隐式覆盖。
- 不做回滚机制、灰度发布、并发锁与远端 `sudo` 权限自动修复。
- 不新增 `status` / `build` / `serve` 等其他子命令。

---

## 待评审决策

1. **功能范围**：采用 001 文档 §8 的方案 A（本机 + 远端双模式，完整 `deploy.local` / `deploy.remote`），还是方案 B（仅本机验证，`deploy.remote` 首期不落地，需要时再拆独立命令）？本设计按 A 给出完整结构，选 B 时只需裁剪 `RemoteConfig` 与远端执行分支。
2. **`-n/--dry-run`** 是否纳入首期？建议纳入：远端 `rsync` + `systemctl restart` 属于高风险操作，dry-run 是低成本的安全阀。

---

## 验证

- `runbook init` 验证：首次生成 `runbook.yml`；文件已存在时拒绝覆盖并提示 `-f`；`-f` 可覆盖；生成文件可直接通过 `deploy --dry-run` 的校验。
- 表驱动单元测试：配置解析与 7 条校验规则（枚举、条件必填、非法字符、未知顶层段忽略、旧环境变量提示）。
- `bash -n` 类静态检查对应 `gofmt -l .`、`go vet ./...`、`go test -race ./...`、`just build-all`。
- `runbook deploy --dry-run` 分别验证 `mode: local` 与 `mode: remote` 的计划输出，不触碰文件与远端。
- `konstaui-bun-starter` 端到端：用 `deploy.local.api_port: 3401` 避开占用端口，验证 `target` 为 `all` / `web` / `api` 时的版本号、`chore(release)` 提交、构建产物、`/health` 返回 `env: "production"` 与 `runbook down` 干净停止。
- 远端模式（若采用方案 A）：仅做预检与 dry-run 验证，未确认 `app_dir` / `web_dir` / `service` 与远端 `.env.production` 前不对真实主机执行。

---

## 修订（2026-12-29）：远端改用「服务器 git 克隆 + pull」

本文 §「设计」描述的远端模型是「本地 rsync 上传 + 远端 systemctl 重启」，其中 `target` / `web_dist` / `remote.src` / `remote.excludes` / `remote.rsync_delete` / `remote.web_dir` 为 rsync 模型自带的复杂度。实际使用中服务器上始终保留一份整仓 git 克隆，因此远端改为 pull 模型，详见 [003 - deploy 重构](../requirements/003-deploy-git-pull.md)。

要点（与本文冲突处以本节为准）：

- 配置删除 `deploy.target`、`deploy.web_dist`、`deploy.remote.src` / `excludes` / `rsync_delete` / `web_dir`；`deploy` 遇到这些字段直接报错要求删除。
- 新增 `deploy.remote.branch`（缺省本地当前分支）、`install_args`（默认 `--frozen-lockfile`，置空跳过安装）、`build_script`（远端构建）；`deploy.build_script` 降级为本地预检。
- 用法从 `deploy [target] [level]` 变为 `deploy [level]`，新增 `--push` / `--hard`。
- 远端流水线：校验本地分支已 push → 预检服务器克隆与工具 → `git fetch` + `ff-only merge`（`--hard` 时 `reset --hard`）→ 校验远端 HEAD == 本地 HEAD → `bun install` → 可选远端构建 → `sqlite3 .backup` → 迁移 → `systemctl restart` → 健康检查 → 打印回滚命令。
- 不再需要「远端依赖预检漏 `runbook`」这类顾虑：`runbook` 已完全不参与远端。
