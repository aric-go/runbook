# 005 - 配置里"执行命令"只有一种写法

> 状态：已实施（2026-12-30）
> 决策点按"建议"列执行（D1 字段名统一为 `run`、D2 不做 tasks 表、D3 未知键直接报错、D4 行为开关显式、D5 不做兼容层、D6 `remote.migrate` 同样接受列表、D7 零配置项目的默认值只保留 `dev`）
> 同日第二轮（§11）：deploy 继续瘦身——只保留 `host` / `app_dir` / `service` / `run`，删除 `deploy.local` 与所有应用层字段（库、备份、迁移、install 参数、registry、公网验收）。
> 前置文档：003-deploy-git-pull.md、004-check-and-ps.md
> 样例工程：~/github/aric-tpls/hono-cms-bun-starter


***

## 0. 一句话结论

`runbook.yml` 里所有"要执行命令"的字段统一叫 `run`，值只接受 **字符串 | 字符串列表**，一律原样交给平台 shell（`sh -c`，Windows `cmd /C`）执行；删除裸词解析、删除兼容层、未知字段直接报错，模板与样例工程同步改写。


***

## 1. 现状与问题

重构前同一个 `runbook.yml` 里并存四种"执行脚本"的写法：

| 位置 | 写法 | 实际语义 |
| --- | --- | --- |
| `project.dev.script: dev` | 裸词 | 拼成 `bun run dev`，隐式依赖 Bun |
| `project.check.steps: [...]` | shell 列表 | 每条 `sh -c` |
| `deploy.build_script: "pnpm build && ..."` | shell 单条 | `sh -c` |
| `deploy.remote.build_script` / `migrate_script` | shell 单条 | 远端 `ssh` 拼进 `&&` 链 |

问题：

1. **同一件事三种语法**：读配置要先判断"这个字段是裸词还是 shell"，写配置要靠记忆。
2. **裸词是隐式解析**：`dev: dev` 之所以能跑，是因为代码里写死了 `bun run <script>`；换语言、换包管理器（pnpm / npm）就废，且看不出到底执行了什么。
3. **兼容层无收益**：`DeprecatedDeployKeys`、`LegacyEnv`（`DEPLOY_*` 环境变量提示）、旧键友好提示，一共三处"照顾旧配置"的代码，没有外部使用者。
4. **拼错的键静默生效旧默认**：viper 默认忽略未知键，`project.dev.rnu: xxx` 不会报错，命令照旧跑默认值。
5. **行为开关混在参数里**：`smoke: true` 既是开关又是标量，`smoke.enabled` 与 `smoke.port` 挤在同一层，无法表达"必须显式声明"。

前提约束（用户明确）：这是个人自用工具，**不需要任何向后兼容**，**不允许任何隐式解析**。


***

## 2. 范围与非目标

**范围内**

* `internal/config`：`Commands` 类型、字段改名、严格未知键、行为开关显式化、删兼容层。
* 新增 `internal/shell`：唯一的命令执行器（本地 `Run` / `Each`、进程构造 `Cmd`）。
* `cmd/dev.go` / `cmd/check.go` / `cmd/deploy.go`：改用新 schema 与新执行器；删除 `cmd/script.go`。
* 模板 `runbook.yml.tpl`、`strings.yml`、README、`__sites__` 页面、样例工程 `runbook.yml`。

**非目标**

* 不做命名命令表（`project.tasks` 之类"名字 → 命令"的间接层）：读配置时仍要跳一层，属于隐式。
* 不做"裸词按 tasks → package.json script → 报错"的顺序解析。
* 不改 `deploy` 的发布模型（003 的 pull 模型不动）、不改 `check` 的 smoke 隔离策略（004 不动）。
* 不做配置迁移脚本：只有两个仓库需要手改（本仓库模板 + hono 样例），已是本次改动的一部分。


***

## 3. 规则

**三条硬规则**

1. **一律叫 `run`**。值是 `字符串 | 字符串列表`；列表按顺序执行，失败即停。单值与单元素列表等价。
2. **一种执行器**。值原样交给平台 shell：`sh -c "<值>"`（Windows `cmd /C "<值>"`）。没有裸词、没有 package.json script 解析、没有 bun 特殊语义。
3. **没有兼容层**。旧字段名直接消失，出现即报"未知键 + 新名字"。`DeprecatedDeployKeys`、`LegacyEnv` 一并删除。

**四条反隐式措施**

1. 未知键报错：`runbook.yml has unknown keys: project.dev.script (renamed to project.dev.run)`。
2. 值形状严格：`run: [42]` 报错而不是强转成 `"42"`；空字符串条目报 `deploy.run[1] is empty`。
3. 行为开关必须显式：`deploy.bump`、`project.check.smoke`、`project.check.smoke.enabled` 缺省即报错。
4. 只有纯参数保留默认（`smoke.env` / `.port` / `.timeout` / `deploy.level`），且模板逐行写明默认值；其余"能推导的"一律不配置（见 §11）。


***

## 4. 配置设计

### 4.1 字段对照

| 旧 | 新 | 说明 |
| --- | --- | --- |
| `project.dev.script: dev` | `project.dev.run: bun run dev` | 必须恰好一条；多条报错 |
| `project.check.steps: [...]` | `project.check.run: [...]` | 0..n 条，空列表跳过 |
| `project.check.smoke: true` | `project.check.smoke: { enabled: true, ... }` | `smoke` 段必须存在 |
| `project.check.env` / `port` / `timeout` | `project.check.smoke.env` / `.port` / `.timeout` | 参数，带默认 |
| `deploy.build_script: "..."` | `deploy.run: [...]` | 本地预检，0..n 条 |
| `deploy.remote.build_script` | `deploy.remote.run: [...]` | pull 之后、重启之前 |
| `deploy.remote.migrate_script: "..."` | `deploy.remote.run: [...]` | 迁移没有特权，就是一条命令（§11 已删除 `remote.migrate`） |

删除且不再提示的字段：`deploy.target`、`deploy.web_dist`、`deploy.remote.src`、`deploy.remote.excludes`、`deploy.remote.rsync_delete`、`deploy.remote.web_dir`（003 已从模型中移除，本次连"友好提示"一起去掉，归入未知键报错）。

删除的环境变量读取：`DEPLOY_*`、`BUN_REGISTRY`、`API_PORT`。

### 4.2 完整示例

```yaml
project:
  layout: single
  dev:
    run: bun run dev
  start:
    dir: .
    entry: app/server.tsx
    port: 3210
    health_path: /api/health
    pid_file: .run/server.pid
    log_file: .run/server.log
    env_file: .env.production
  check:
    run:
      - bunx tsc --noEmit
      - bun run css:build
    smoke:
      enabled: true
      env: development
      port: 0
      timeout: 20s

deploy:
  mode: remote
  level: patch
  bump: true
  run: []
  version_file: package.json
  remote:
    host: aly1
    app_dir: /srv/hono-cms
    service: hono-cms
    run:
      - bun run css:build
      - mkdir -p /srv/hono-cms/backups && sqlite3 /var/lib/hono-cms/app.sqlite3 ".backup /srv/hono-cms/backups/app-$(date +%Y%m%d-%H%M%S).sqlite3"
      - DATABASE_FILE=/var/lib/hono-cms/app.sqlite3 bun db/migrate.ts
```

（上面的 `remote` 是 §11 之后的最终形态：端口、健康路径、分支、install 参数都不再配置。）

### 4.3 显式 vs 默认

| 字段 | 缺省行为 | 为什么 |
| --- | --- | --- |
| `project.check` 段 | 报错 | `check` 没有"什么都不做"的合理语义 |
| `project.check.smoke` / `.enabled` | 报错 | 要不要起服务是有副作用的开关 |
| `deploy.bump` | 报错 | 要不要改版本文件是有副作用的开关 |
| `project.dev.run` | 报错（存在 `runbook.yml` 时） | 猜测 `package.json` 的 `dev` 就是隐式 |
| `run` 列表缺省 | 空列表 | "没有命令要跑"是唯一自然读法，不涉及猜测 |
| `smoke.env` / `.port` / `.timeout` | `production` / `0` / `20s` | 纯参数，模板写明 |
| `deploy.level` | `patch` | 纯参数，模板写明 |
| deploy 的健康预算 | local `10s`、remote `30s` | 固定常量，不开放配置 |
| deploy 的依赖安装 | `bun install --frozen-lockfile` | 固定命令，不开放参数与镜像 |
| deploy 的远端端口 / 健康路径 / 分支 | 取 `project.start` 与当前检出 | 已在别处声明，重复配置必然漂移 |


***

## 5. 实现落点

### 5.1 `internal/config`

* `type Commands []string` + `commandsDecodeHook()`：把 `string` / `[]string` / `[]any` 归一成 `Commands`，非字符串元素报错。
  viper 默认的 `StringToSliceHookFunc(",")` 会按逗号切分——对命令是灾难，所以 `Unmarshal` 时用 `viper.DecodeHook(ComposeDecodeHookFunc(StringToTimeDurationHookFunc(), commandsDecodeHook()))` 显式替换默认 hook 集合。
* 严格未知键：`viper.Unmarshal(&cfg, ..., func(c *mapstructure.DecoderConfig){ c.Metadata = &md })`，把 `md.Unused` 排序后用 `describeUnknownKeys` 渲染，命中的旧名给出 `(renamed to ...)`。
* 归一与校验：`normalizeCommands(name, cmds)` 去空白、拒绝空条目；`DevRun()` 断言恰好一条；`ValidateCheck()` / `ValidateDeploy()` 负责开关必填与参数默认。
* `Layout()` 不再承载 dev 命令：`project.Layout.DevScript` 字段删除，布局只管路径与入口。

### 5.2 `internal/shell`（新包）

| 函数 | 用途 |
| --- | --- |
| `Cmd(dir, command)` | 构造未启动的进程（`sh -c` / `cmd /C`），`dev` 用它保留进程组与信号转发 |
| `Run(stdout, stderr, dir, command, verbose)` | 执行单条命令，错误带命令原文 |
| `Each(stdout, stderr, dir, commands, verbose)` | 顺序执行，失败即停，错误带 `i/n` 位置 |

原 `cmd/script.go` 的 `runShellScript` 删除：`deploy.run`、`check.run`、`dev` 三处共用 `internal/shell`，执行器只剩一份。

### 5.3 `cmd`

* `dev`：不再 `exec.LookPath("bun")`；无 `runbook.yml` 时用 `config.DefaultDevRun`（`bun run dev`），有配置时必须由 `project.dev.run` 指定。
* `check`：`cfg.Run` + `cfg.Smoke.*`；汇总文案 `N commands`；flag 仍可覆盖（flag > 配置 > 默认）。
* `deploy`：本地 `deploy.run` 走 `shell.Each`；远端只剩 `remote.run` 一段（§11 删掉了 `remote.migrate`），由 `remoteScript(appDir, commands)` 组装多行脚本：

```
set -eu
command -v bun >/dev/null || export PATH="/usr/local/bin:$PATH"
cd <app_dir>
<command 1>
<command 2>
```

  `set -eu` 在第一行、`cd` 单独一行，避免旧写法 `cd x && set -eu; ...` 中 `cd` 失败后后续命令照样执行的问题。`-n` 时多行脚本以 `$ ssh host <<'EOF' … EOF` 展示，不再用 `%q` 把换行转义成 `\n`。

### 5.4 测试

* `internal/config`：模板可加载且 `run`/`smoke` 全通过校验；`run` 接受字符串与列表；未知键报错并提示新名；非字符串命令报错；`DevRun` 零条/多条报错；`check`/`smoke`/`bump` 缺省报错；命令空条目报错。
* `internal/shell`：顺序执行、失败即停、错误带位置、`Cmd(dir)` 生效。
* `cmd`：`check` 的 run 列表执行 / 失败中止 / `-n` 不执行；`ps` 三态与 JSON。


***

## 6. 待拍板决策点

| 编号 | 问题 | 建议（已执行） | 备选 |
| --- | --- | --- | --- |
| D1 | 字段名 | **`run`**：短、和"执行命令"同义，四处统一 | `command` / `cmd`：多一个词，且容易和 shell 内建混淆 |
| D2 | 要不要 `project.tasks` 命名表 | **不要**：读配置仍要跳一层，属于隐式间接 | 提供命名表让 `run: dev` 复用；少了重复，但多一层查找 |
| D3 | 未知键 | **报错**，并给旧名映射提示 | 忽略：改错字段名时行为不变，最难排查 |
| D4 | 行为开关范围 | **`smoke` 整段 + `smoke.enabled` + `deploy.bump` 必填**；纯参数保留默认 | 全部必填：配置冗长，收益低 |
| D5 | 兼容层 | **全删**（`DeprecatedDeployKeys` / `LegacyEnv` / 旧键提示） | 保留提示：本次已确认无外部使用者 |
| D6 | `remote.migrate` 是否列表化 | **是**：迁移常常一条，但列表不额外增加成本 | 只允许单条：与 `run` 不一致，又回到"两种写法" |
| D7 | 零配置项目的 `dev` 默认 | **保留 `bun run dev`**，仅在完全没有 `runbook.yml` 时生效 | 强制先 `init`：零配置 workspace 约定会失效 |


***

## 7. 风险

| 风险 | 处理 |
| --- | --- |
| 忘记改配置 → 命令不执行 | 未知键报错；`smoke`/`bump` 缺省报错；`deploy.run: []` 是显式空 |
| 列表里放长驻 / 交互命令 | 文档明确"非交互、有退出码"；长驻用 `dev` 或 `start` |
| 多行远端脚本拼接出错 | `set -eu` 与 `cd` 各自独立一行；失败即中止，`systemctl restart` 不会执行 |
| 命令含逗号被 viper 切开 | 显式替换 viper 默认 hook 集合，去掉 `StringToSliceHookFunc(",")` |
| Windows 与 Unix 的 shell 差异 | 只做 `sh -c` / `cmd /C` 两分支；Windows 仍只保证编译与本地命令 |


***

## 8. 改动清单

**runbook 仓库**

* 新增：`internal/shell/shell.go`、`internal/shell/shell_test.go`
* 删除：`cmd/script.go`
* 重写：`internal/config/project.go`（`Commands` / 新 schema / 严格未知键 / 删兼容层）
* 改：`internal/project/layout.go`（删 `DevScript`）、`cmd/dev.go`、`cmd/check.go`、`cmd/deploy.go`
* 模板与文案：`internal/config/assets/runbook.yml.tpl`、`internal/config/assets/strings.yml`
* 文档：`README.md`（新增"执行命令只有一种写法"）、`__sites__/commands/{dev,check,deploy,init,index}.mdx`、`__sites__/{index,quick-start,faq}.mdx`、本文
* 测试：`internal/config/project_test.go`、`internal/project/layout_test.go`、`cmd/check_test.go`、新增 `internal/shell/shell_test.go`

**样例工程 hono-cms-bun-starter**

* `runbook.yml` 按 §4.2 改写（`dev.run`、`check.run` + `smoke` 对象、`deploy.run: []`、`remote` 只留四个字段，备份与迁移写成 `remote.run` 命令）；`justfile` 无需改动（`ps` / `check` 仍调 `runbook ps` / `runbook check`）。


***

## 9. 验收

1. `go build ./...`、`go vet ./...`、`go test ./...`、`gofmt -l .` 全部干净；Windows / Linux 交叉编译通过。
2. 样例工程 `runbook check` 端到端通过，输出 `N commands, smoke ok on :PORT`。
3. 样例工程 `runbook deploy -n` 打印本地命令与远端 heredoc 脚本，顺序为 pull → install → `remote.run` → restart → 健康检查，没有任何 db/migrate/公网探测步骤。
4. 样例工程 `runbook dev` 前台起服务，`SIGINT` 后整个进程组退出、端口释放。
5. 故意写错字段（`project.dev.script`、`run: [a, b]`、缺 `smoke`）都被拒绝并给出可执行的错误信息。
6. `pnpm docs:build` 通过。


***

## 10. 附录：迁移做法

只有两个仓库要改，直接按 §4.1 替换字段名即可，无脚本：

```sh
# runbook 仓库
grep -rn "build_script\|migrate_script\|dev\.script\|steps:" --include=*.yml --include=*.go --include=*.md .
# 样例工程
cd ~/github/aric-tpls/hono-cms-bun-starter && $EDITOR runbook.yml
runbook check && runbook deploy -n
```

遇到报错时的读法：`unknown keys` → 字段名写错或被删除；`must be set` → 行为开关没写；`has N commands` → `dev` 写了多条；`is empty` → 列表里有空串。

***

## 11. 第二轮：deploy 只保留必要配置

### 11.1 触发

用户在样例工程上连续指出两件事：

1. `remote` 里的 `db_file` / `backup_dir` / `migrate` —— "这些都不是这个 cmd 需要关心的问题"。
2. 整段 `remote` 有十来个字段 —— "我不要这么多配置，我只希望这个过程变得很清晰就行"。

结论：deploy 的职责边界收窄为**取代码 → 装依赖 → 跑项目给的命令 → 重启 → 探健康**，任何"应用怎么构建 / 库在哪 / 怎么备份"都不进 deploy 的模型。

### 11.2 删除与推导

| 字段 | 处置 | 依据 |
| --- | --- | --- |
| `deploy.local`（`api_port` / `health_path` / `health_timeout` / `env_file`） | 整段删除 | 端口与健康路径取 `project.start`；健康预算固定 10s；`env_file` 只在布局声明时要求存在 |
| `remote.branch` | 删除 | 永远跟随当前检出分支（`localBranch()`），配置只会和 HEAD 不一致 |
| `remote.public_url` | 删除 | 只探服务自身健康路径，公网可达性不是部署的前置条件 |
| `remote.api_port` / `health_path` / `health_timeout` | 删除 | 取 `project.start.port` / `.health_path`；预算固定 30s |
| `remote.install_args` | 删除 | 固定 `bun install --frozen-lockfile`，跳过安装没有正当场景 |
| `remote.bun_registry` | 删除 | 用服务器默认 registry，镜像属于机器配置而非项目配置 |
| `remote.db_file` / `backup_dir` / `migrate` | 删除 | deploy 不管理数据库；备份与迁移写成 `remote.run` 里的一条命令（自己带 `DATABASE_FILE=`） |

删除后 `remote` 只剩 `host` / `app_dir` / `service` / `run`；`deploy` 只剩 `mode` / `level` / `bump` / `run` / `version_file` / `remote`。

### 11.3 迁移示例（hono-cms-bun-starter）

删除前：

```yaml
  remote:
    branch: ""
    public_url: https://example.com
    api_port: 3210
    health_path: /api/health
    health_timeout: 30s
    install_args: --frozen-lockfile
    run: [bun run css:build]
    db_file: /var/lib/hono-cms/app.sqlite3
    backup_dir: /srv/hono-cms/backups
    migrate: [bun db/migrate.ts]
```

删除后：

```yaml
  remote:
    host: aly1
    app_dir: /srv/hono-cms
    service: hono-cms
    run:
      - bun run css:build
      - mkdir -p /srv/hono-cms/backups && sqlite3 /var/lib/hono-cms/app.sqlite3 ".backup /srv/hono-cms/backups/app-$(date +%Y%m%d-%H%M%S).sqlite3"
      - DATABASE_FILE=/var/lib/hono-cms/app.sqlite3 bun db/migrate.ts
```

十行配置变四行，`deploy -n` 的输出也从"backup → migrate → restart"变成一条干净的 `remote.run` heredoc。

### 11.4 旧字段的报错提示

`keyHints` 直接给出改法，避免"字段没了但不知道为什么"：

| 旧键 | 提示 |
| --- | --- |
| `deploy.local` | removed, taken from project.start |
| `remote.branch` | deploy follows the checked-out branch |
| `remote.public_url` | deploy only probes the service health path |
| `remote.api_port` / `health_path` | taken from `project.start.port` / `.health_path` |
| `remote.health_timeout` | fixed at 30s |
| `remote.install_args` | always `bun install --frozen-lockfile` |
| `remote.bun_registry` | bun install uses the server default registry |
| `remote.db_file` / `backup_dir` / `migrate` / `migrate_script` | removed, write it as a `deploy.remote.run` command |

### 11.5 仍然保留的东西（刻意）

- `host` / `app_dir` / `service`：ssh 目标、克隆路径、systemd unit 无法从项目内容推导。
- `systemctl restart` 与 `bun install` 仍是内建行为：换了进程管理器（supervisor / docker）再谈抽象，现在抽象只会多一层配置。
- `bump` + `chore(release): vX.Y.Z` 提交：属于 deploy 的版本契约，不在 §11 调整范围。
