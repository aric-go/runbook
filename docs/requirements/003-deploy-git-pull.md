# 003 - deploy 重构：从「本地 rsync 推送」改为「服务器 Git 克隆 + pull 重启」

> 状态：已实施（2026-12-29），实施结果与本文一致；决策点按"建议"列执行（D1 默认要求已 push，`--push` 显式推送；D3 全删 rsync；D4 本地 `build_script` 仅预检；D5 每次 `bun install`；D6 不自动 clone；D7 默认 ff-only + `--hard` 逃生门；D9 输出 old/new commit 与回滚命令）
> 前置文档：
>
> [002-implementation-plan](002-implementation-plan.md)
>
> 、
>
> [deploy 子命令设计](../superpowers/specs/2026-12-29-deploy-command-design.md)
> 样例工程：
>
> `~/github/aric-tpls/hono-cms-bun-starter`
>
> （当前唯一使用 
>
> `mode: remote`
>
>  的项目）



***

## 0. 一句话结论

服务器上每个项目保持一份 **git 克隆**；`runbook deploy` 不再上传任何文件，只做「本地确认已 push → ssh 到 `app_dir` → `git pull` → 装依赖 → 备份库 → 迁移 → 重启 → 健康检查 → 校验远端 HEAD == 本地 HEAD」。配置里所有 rsync 相关的字段（`src` / `excludes` / `rsync_delete` / `web_dir` / `web_dist` / `target`）全部删除。



***

## 1. 现状与问题

当前 `deploy.remote` 是「本地构建 + rsync 推送」模型：本地产出代码 / 产物，再逐项覆盖到服务器。问题在于这套模型把「代码分发」和「部署动作」耦合成一堆互相影响的参数：



| # | 现状逻辑                                                                                             | 为什么脏                                                                                     |
| - | ------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------- |
| 1 | `deploy.remote.src` 决定是「整仓 rsync」还是「`package.json` + `bun.lock` + `apps/server`」的历史 workspace 上传 | 同一条命令两套实现，`syncProject` / `syncWorkspaceServer` 逻辑重复约 60 行                               |
| 2 | `excludes` 默认清单硬编码 `.git` / `node_modules` / `.run` / `public` / `.env*` / `*.sqlite3*`          | 排除清单是「怕 rsync 覆盖服务器上的运行期文件」，本质是 rsync 模型自带的伤口；项目每多一种运行期目录就要改清单（hono-cms 已手写一份 `storage`） |
| 3 | `rsync_delete: false`                                                                            | 同上；删了会误删服务器数据，不删会残留旧文件                                                                   |
| 4 | `target: all \| web \| api` + `web_dist` + `web_dir`                                             | 前端产物靠本地 build 后 rsync 到 nginx 目录，服务器上的代码和产物可能不同步                                         |
| 5 | `src: "."` 整仓同步约 10s 起，且每次全量比对                                                                   | 与「服务器本来就有克隆、只差一个 commit」的事实完全不符                                                          |
| 6 | 部署后无法回答「服务器上跑的是哪个 commit」                                                                        | 没有 HEAD 校验，出问题只能靠 `journalctl` 猜                                                         |
| 7 | 服务器上如果被手工改过文件，rsync 会静默覆盖（或静默漏传）                                                                 | 没有版本管理，无法回滚、无法 diff                                                                      |

服务器侧本来就是一份完整克隆（用户的实际做法），那么「分发」这件事 git 已经做得更好：**pull 只传增量、有历史、可回滚、可校验**。这是本次重构的全部理由。



***

## 2. 范围 / 非目标

**做**：`mode: remote` 的执行流水线、`deploy.remote` 配置契约、`runbook init` 模板、README 与帮助文案、hono-cms 的配置迁移样例。

**不做**：



* 不改 `dev` / `start` / `down` / `logs` / `bump` 的行为；

* 不改 `mode: local`（本机起停）的逻辑；

* 不做服务器初始化（装 bun /systemd unit /nginx/ 建目录 / 首次 clone）—— 这些仍是一次性人工动作，`deploy` 只负责「已经 clone 好的项目，更新并重启」；

* 不做滚动发布、蓝绿、多机、容器；

* 不做 `deploy` 的 push 之外的 Git 操作（不改 branch、不打 tag）。



***

## 3. 目标形态



```
本地                                    服务器 (ssh host)
────────────────────────────────        ──────────────────────────────────────
1. bump version (+chore commit)         
2. 检查 @{u} 关系                       
   ahead 0 / behind 0  （否则报错）      
3. [--push] git push origin HEAD        
                                       4. cd app_dir && git rev-parse HEAD   (old)
                                       5. git fetch --prune origin
                                       6. git merge --ff-only origin/<branch>
                                       7. git rev-parse HEAD                 (new)
                                       8. bun install --frozen-lockfile
                                       9. sqlite3 .backup → backup_dir      (有 db_file 时)
                                      10. DATABASE_FILE=… migrate_script
                                      11. systemctl restart <service>
                                      12. curl health_path（轮询至超时）
本地校验                                 13. 打印 old → new、备份路径
14. new == 本地 HEAD ? 不一致即失败
```

一次 deploy 的输出示例：



```
▸ bump version in package.json (patch)
✓ package.json -> 1.4.2
✓ committed chore(release): v1.4.2
▸ verify local branch is pushed (main)
✓ local main == origin/main (7a1c2f9)
▸ pull on aly1:/srv/hono-cms
  old 0b93e70  new 7a1c2f9
✓ fast-forward 0b93e70..7a1c2f9 (12 files)
▸ install remote dependencies
✓ remote dependencies ready
▸ backup remote database -> /srv/hono-cms/backups/app-20261229-041233.sqlite3
✓ database backed up
▸ run remote migrations
✓ migrations applied
▸ restart service hono-cms
✓ remote backend healthy (http://localhost:3210/api/health)
✓ deploy complete: commit 7a1c2f9, previous 0b93e70 (rollback: git reset --hard 0b93e70 && systemctl restart hono-cms)
```



***

## 4. 配置设计（runbook.yml v2）

### 4.1 新 `deploy:` 段



```
deploy:
  mode: remote                        # local | remote
  level: patch                        # patch | minor | major
  bump: true                          # 部署前递增版本并提交 chore(release)
  version_file: package.json          # 递增的文件（single 缺省 package.json）
  build_script: ""                    # 本地预检/构建（如 bunx tsc --noEmit），失败即中止

  local:                              # 与现在完全一致
    api_port: 3210
    health_path: /api/health
    health_timeout: 10s
    env_file: .env.production

  remote:
    host: aly1                        # ssh 别名（BatchMode + ConnectTimeout=10）
    app_dir: /srv/hono-cms            # 服务器上已有的 git 克隆（绝对路径）
    branch: ""                        # 留空＝本地当前分支；显式写死更稳
    service: hono-cms                 # systemd unit
    public_url: https://example.com   # 可选，公网验收
    api_port: 3210
    health_path: /api/health
    health_timeout: 30s
    bun_registry: https://registry.npmmirror.com
    install_args: --frozen-lockfile   # 留空＝跳过 bun install
    build_script: ""                  # 远端构建（pull 之后、重启之前），如 bun run build
    db_file: /var/lib/hono-cms/app.sqlite3
    backup_dir: /srv/hono-cms/backups # 相对则挂 app_dir 下，绝对原样使用
    migrate_script: bun db/migrate.ts # 带 DATABASE_FILE= 前缀执行
```

### 4.2 字段增删总览



| 字段                           | 动作     | 说明                                                                                                                                                           |
| ---------------------------- | ------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `deploy.target`              | **删除** | pull 是全仓更新，web/api 拆分没有意义；位置参数也随之变化                                                                                                                          |
| `deploy.web_dist`            | **删除** | 静态产物由服务器自己 build（`remote.build_script`），nginx 直接指向 `app_dir` 下目录                                                                                             |
| `deploy.remote.src`          | **删除** | 不再上传文件，`app_dir` 就是克隆目录                                                                                                                                      |
| `deploy.remote.excludes`     | **删除** | 运行期文件靠项目 `.gitignore` 保证（hono-cms 已有 `storage/*`、`.env.production`）                                                                                          |
| `deploy.remote.rsync_delete` | **删除** | 同上                                                                                                                                                           |
| `deploy.remote.web_dir`      | **删除** | 同上                                                                                                                                                           |
| `deploy.remote.branch`       | **新增** | 服务器要 pull 的分支；缺省取本地当前分支                                                                                                                                      |
| `deploy.remote.install_args` | **新增** | `bun install` 附加参数，默认 `--frozen-lockfile`；置空跳过安装                                                                                                             |
| `deploy.remote.build_script` | **新增** | 远端构建脚本，默认空                                                                                                                                                   |
| `deploy.build_script`        | 语义收紧   | 只做「本地预检」，其产物不再上传；纯服务端项目通常留空                                                                                                                                  |
| 其余 `remote.*`                | 保持     | `host` / `app_dir` / `service` / `public_url` / `api_port` / `health_path` / `health_timeout` / `bun_registry` / `db_file` / `backup_dir` / `migrate_script` |

### 4.3 命令与位置参数



| 旧                                 | 新                        |
| --------------------------------- | ------------------------ |
| `runbook deploy [target] [level]` | `runbook deploy [level]` |
| `runbook dp web minor`            | `runbook dp minor`       |

新增 flag：



| Flag            | 行为                                                                  |
| --------------- | ------------------------------------------------------------------- |
| `-n, --dry-run` | 保留：打印每一步的远程命令，不产生任何副作用（包括不 bump、不 push）                             |
| `--push`        | 本地领先上游时，先把当前分支推到 `origin`；不加则报错退出                                   |
| `--hard`        | 远端使用 `git reset --hard origin/<branch>` 而不是 `--ff-only`（服务器有手改残留时用） |

远端依赖：`git` 必须在服务器 PATH 中且有仓库读权限；`bun`、`sqlite3`（配了 `db_file` 时）、`curl` 按需预检。



***

## 5. 执行细节与失败策略



| 阶段 | 动作                                                                                                                   | 失败时                                                              |
| -- | -------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------- |
| 0  | 校验 `runbook.yml`；`mode: remote` 必填 `host` / `app_dir` / `service`；`safeValueRe` 过滤 `app_dir` / `branch` 等拼接值         | 直接报错，不产生副作用                                                      |
| 1  | 本地 `git rev-parse --abbrev-ref HEAD`；detached HEAD 报错；`git rev-list --count @{u}..HEAD`（ahead）与 `HEAD..@{u}`（behind） | ahead>0 且无 `--push` → 报错「先 push 或加 --push」；behind>0 → 报错「先 pull」 |
| 2  | `git push origin HEAD:<branch>`（仅 `--push`）                                                                          | push 失败即中止                                                       |
| 3  | `ssh host test -d <app_dir>/.git`                                                                                    | 报错并打印一次性初始化指引（见 §7.3），不自动 clone                                  |
| 4  | `git rev-parse HEAD`（old）                                                                                            | 中止                                                               |
| 5  | `git fetch --prune origin`                                                                                           | 中止                                                               |
| 6  | `git merge --ff-only origin/<branch>`（`--hard` 时改 `reset --hard`）                                                    | 报错并打印远端 `git status --porcelain`，提示「服务器有本地改动，确认后可 `--hard`」      |
| 7  | `git rev-parse HEAD`（new），与本地 `HEAD` 比对                                                                              | 不一致即失败（部署的不是你以为的 commit）                                         |
| 8  | `cd app_dir && bun install <install_args> --registry=<bun_registry>`                                                 | 中止，不重启（旧进程继续服务）                                                  |
| 9  | `sqlite3 <db_file> ".backup <backup_dir>/app-<UTC时间戳>.sqlite3"`                                                      | 中止                                                               |
| 10 | `DATABASE_FILE=<db_file> <migrate_script>`                                                                           | 中止，旧进程仍在跑                                                        |
| 11 | `systemctl restart <service>`                                                                                        | 中止                                                               |
| 12 | 每 500ms `curl -fsS -m 2 http://localhost:<port><health_path>` 直到 `health_timeout`                                    | 失败打印 `journalctl -u <service> -n 50` 尾部                          |
| 13 | 打印 old/new、备份路径、回滚命令                                                                                                 | —                                                                |

刻意保持「先装依赖 / 迁移、后重启」的顺序：前置步骤失败时线上仍是旧进程，只有重启这一步是不可逆的切换点。



***

## 6. 待拍板的决策点



| #  | 决策                                     | 建议                                                                            |
| -- | -------------------------------------- | ----------------------------------------------------------------------------- |
| D1 | bump 之后怎么让服务器拿到这个 commit？              | **默认要求已 push，**`--push`**&#x20;显式推送**。符合「代码改完只 commit、不自动 push」的习惯；不静默替你 push |
| D2 | `bump` 是否还有意义（服务器不读 package.json 版本时）？ | 默认 `true` 保留（可作 UI / 健康接口的版本展示与回滚标识）；纯静态项目可 `bump: false`                     |
| D3 | 是否彻底删掉 rsync 与 `target` / `web` 静态发布？  | **全删**。静态站点让 nginx `root` 直接指向 `app_dir/public`（或 build 输出目录），不必再拷一份          |
| D4 | 本地 `build_script` 保留吗？                 | 保留但改语义为「本地预检」（如 typecheck），产物不上传；远端构建用 `remote.build_script`                  |
| D5 | `bun install` 每次跑还是按 `bun.lock` 变化跑？   | **每次跑**（缓存命中约 1s，行为简单可预测）；真嫌慢可 `install_args: ""` 关掉                          |
| D6 | 服务器 `app_dir` 不存在时自动 clone 吗？          | **不自动**，报错 + 打印 clone 指引。凭据、目录权限、`.env.production` 都应该人工确认一次                  |
| D7 | 服务器有本地改动时？                             | 默认 `--ff-only` 失败并打印 `git status`；`--hard` 才重置（一次显式确认）                        |
| D8 | 多服务共用一份克隆？                             | 不支持，一项目一克隆。多服务共用会让「重启谁」无法推断                                                   |
| D9 | 是否顺带打印远端 `git log -1 --format=%s`？     | 建议加：异常时能一眼看出服务器跑的是哪个提交                                                        |



***

## 7. 风险与缓解



| 风险                      | 缓解                                                                                               |
| ----------------------- | ------------------------------------------------------------------------------------------------ |
| 服务器仓库无读权限 / SSH key 未配置 | deploy 第一步就用只读命令探测（`git rev-parse`），早失败早报错；不使用 `-o StrictHostKeyChecking=no`                     |
| 服务器被手改过文件导致 pull 失败     | `--ff-only` + 打印 `git status --porcelain`；`--hard` 作为显式逃生门                                       |
| 运行期数据被误提交进仓库            | 与 deploy 无关但必须提醒：`storage/`、`.env.production`、`*.sqlite3` 必须在项目 `.gitignore` 里；迁移 hono-cms 时逐项核对 |
| 迁移脚本失败                  | 备份 + 迁移都在重启之前，失败时旧进程继续服务                                                                         |
| 重启后起不来                  | 健康检查失败打印 journalctl；回滚命令直接给在输出里                                                                  |
| 本地在 feature 分支上误部署到生产   | 输出里始终打印 `branch`（本地 / 远端各一次）；`remote.branch` 显式写死可锁死                                             |
| 删除 rsync 相关代码后旧配置报错     | `ValidateDeploy` 对已删除字段给出明确错误：`deploy.remote.src 已废弃（git pull 模型），请从 runbook.yml 删除`             |
| 旧环境变量 `DEPLOY_*` 残留     | 保留现有 `LegacyEnv` 提示逻辑不变                                                                          |



***

## 8. 分阶段实施与改动清单

### 阶段 1：配置契约（`internal/config`）



* 重写 `RemoteConfig`：删 `Src` / `Excludes` / `RSyncDelete` / `WebDir`，加 `Branch` / `InstallArgs` / `BuildScript`。

* 删 `DefaultExcludes`、`DeployConfig.WebDist`、`DeployConfig.Target`。

* `ValidateDeploy`：改为 mode × 必填字段矩阵（remote：`host`、`app_dir`、`service`）；对废弃字段给出显式错误而不是静默忽略。

* 表驱动测试：默认值、必填缺失、废弃字段、`app_dir` 非法字符、`branch` 含 `/` 合法。

### 阶段 2：执行层（`cmd/deploy.go`）



* 删除 `syncWeb` / `syncProject` / `syncWorkspaceServer`（约 180 行）与 `rsync` 依赖。

* 新增 `gitGuard()`（ahead/behind/detached 检查）、`gitPush()`、`remotePull()`、`remoteInstall()`、`remoteBuild()`、`remoteMigrate()`、`remoteRestart()`、`verifyRemoteHead()`。

* 新增 flag `--push` / `--hard`；`deploy` 位置参数只剩 `[level]`。

* 远端 ssh 统一 `-o BatchMode=yes -o ConnectTimeout=10`。

* 把每步拼装的远端脚本抽成纯函数（`pullScript`、`installScript`、`backupScript`、`migrateScript`），便于单测断言字符串与 dry-run 输出。

### 阶段 3：文案与模板



* `internal/config/assets/strings.yml`：`commands.deploy.long` 重写为 pull 流水线描述；新增 `--push` / `--hard` 说明。

* `internal/config/assets/runbook.yml.tpl`：远端示例改为 v2，删 rsync 字段。

* `README.md` 的 `deploy` 章节按新流水线重写。

### 阶段 4：样例迁移



* `~/github/aric-tpls/hono-cms-bun-starter/runbook.yml`：删除 `src` / `excludes` / `rsync_delete`，加 `branch` / `install_args`；justfile 的 `deploy` 注释同步。

* 服务器一次性动作（人工）：确认 `app_dir` 已是克隆且 `.gitignore` 覆盖 `storage/`、`.env.production`。

### 文件清单



| 文件                                                           | 动作                                                                        |
| ------------------------------------------------------------ | ------------------------------------------------------------------------- |
| `cmd/deploy.go`                                              | 大改（净减约 150 行）                                                             |
| `cmd/deploy_remote_test.go`                                  | 新增（脚本拼装、参数校验表驱动）                                                          |
| `internal/config/project.go`                                 | 改（`RemoteConfig`、`ValidateDeploy`、删 `DefaultExcludes`/`WebDist`/`Target`） |
| `internal/config/project_test.go`                            | 改（同步用例）                                                                   |
| `internal/config/assets/runbook.yml.tpl`                     | 改                                                                         |
| `internal/config/assets/strings.yml`                         | 改                                                                         |
| `README.md`                                                  | 改                                                                         |
| `docs/requirements/003-deploy-git-pull.md`                   | 新增（本文）                                                                    |
| `docs/superpowers/specs/2026-12-29-deploy-command-design.md` | 追加「修订：git pull 模型」小节，旧内容保留                                                |
| `~/github/aric-tpls/hono-cms-bun-starter/runbook.yml`        | 改（外部仓库，需单独确认）                                                             |



***

## 9. 验收清单



1. `runbook deploy -n`：打印 13 步计划，**不** bump、不 push、不 ssh 执行。

2. 本地领先上游、无 `--push`：报错「local main is 2 commits ahead of origin/main」并退出码非 0。

3. 本地落后上游：报错提示先 pull。

4. detached HEAD / 无 upstream：明确报错。

5. `app_dir` 不是 git 克隆：报错并给出 clone 指引。

6. 服务器有本地改动：`--ff-only` 失败，输出 `git status --porcelain`；加 `--hard` 后成功。

7. 正常路径：远端 HEAD == 本地 HEAD；迁移前有备份文件；健康检查通过；输出含 old/new 与回滚命令。

8. 迁移脚本失败（临时改错）：旧进程未被重启，`curl` 仍返回旧版本。

9. 健康检查失败（临时改坏 entry）：输出 journalctl 尾部。

10. `go test ./... && go vet ./...` 全绿；`just macos-build` 通过。

11. hono-cms 全链路真机跑一次：`runbook deploy` 后线上版本号 = 本地 package.json 版本。



***

## 10. 附录：迁移前后命令对照



| 场景         | 旧                          | 新                                                                               |
| ---------- | -------------------------- | ------------------------------------------------------------------------------- |
| 部署后端       | `runbook deploy api`       | `runbook deploy`                                                                |
| 部署并升 minor | `runbook deploy api minor` | `runbook deploy minor`                                                          |
| 部署前端静态     | `runbook deploy web`       | nginx `root` 指向 `app_dir/public`；如需构建加 `remote.build_script: bun run build`     |
| 预演         | `runbook deploy -n`        | `runbook deploy -n`（不变）                                                         |
| 回滚         | 手工 rsync 旧产物               | 服务器 `git reset --hard <old-sha> && systemctl restart <service>`（deploy 输出里直接给出） |