# 006 · deploy 改为「本机构建 + rsync 推送，远端无 git」

状态：已实施（决策见 §7，代码见 commit `refactor(deploy): push the whole tree by rsync`）
前置：005（配置统一为 run、deploy 拆 local/remote）已落地，commit `b51326a`

## 1. 现在的问题

1. **远端被假定有一份 git 克隆**。整条远端流水线是围绕 `app_dir` 是个 clone 设计的：校验本地分支已 push、`git fetch --prune` + `merge --ff-only`、比对远端 `HEAD` 与本地 `HEAD`、失败时 `git status --porcelain`、回滚用 `git reset --hard`。这与"服务器性能差、只负责跑服务"的实际形态不匹配：服务器上不需要仓库历史、不需要 remote 凭据、也不该有 git 带来的状态。
2. **`remote.copy` 是个补丁，不是模型**。它是上一轮为"CSS 产物不进 git"临时加的：只能列产物目录，多一种产物（JS bundle、`public/assets`、字体、图片）就要多补一行，`deploy.run` 与 `remote.copy` 之间靠人肉对齐。
3. **构建只覆盖了 CSS**。现在样例工程的构建命令是 `bun run css:build`；真要做前端 JS（workspace 布局的 `apps/web`、single 布局的客户端脚本）时，产物在 `apps/web/dist` 之类的位置，`copy` 还得再改。
4. 交付物实际是"服务器上一份目录"，不是"服务器上一个提交"——用 git 描述它，反而把约束（必须 clone、必须 push、必须有 upstream）压到了使用者身上。

## 2. 目标模型

一次部署 = **本机把东西做出来 → 一次 rsync 推上去 → 远端重启**。远端没有 git、没有构建、没有仓库元数据。

```
本机                                         服务器 (host:app_dir)
1  干净树校验      tracked 文件必须已提交（失败就停，不白构建、不白 bump）
2  deploy.run      构建 CSS / JS / 任何产物
3  bump            版本号 +1，commit（本地 git）
4  rsync          整棵工作树 → app_dir（固定 exclude 运行期数据）
5  bun install    远端只装依赖，不编译            ← 决策 1
6  remote.run     迁移等"让服务跑起来"的命令       ← 决策 5（DB 变更就在这里）
7  systemctl restart → 探 health_path
```

服务器侧只剩三样东西：被覆盖的代码目录、`storage/`（库、上传）、`.env.production`（密钥）。这三样都不进 rsync，靠固定 exclude 保护——**库文件就在 `storage/production.sqlite3`，所以 rsync 天生不会碰它**（连 `-wal` / `-shm` 一起排除）。

## 3. 配置形态

```yaml
# 现在（005 + 上一轮补丁）
deploy:
  bump: patch
  run: [bun run css:build]        # 只编 CSS
  remote:
    host: aly1
    app_dir: /srv/hono-cms
    service: hono-cms
    copy: [app/assets/builds]     # 产物白名单，多一种产物多一行
    run: []

# 之后（006）
deploy:
  bump: patch
  run: [bun run build]            # CSS + JS 都在这台机器上产出，runbook 不关心产物去哪
  remote:
    host: aly1
    app_dir: /srv/hono-cms
    service: hono-cms
    run: []                       # 只放"运行服务"需要的命令（如迁移）
```

- `copy` 删除。同步的是整棵工作树，产物在哪儿 runbook 不需要知道——这也顺手解决了"JS 部分"。
- 目标仍然是"声明 `local: {}` 还是 `remote:`"，规则不变。
- `remote` 字段从 5 个回到 4 个：`host` / `app_dir` / `service` / `run`。

## 4. 同步规则（固定，不配置）

```
rsync -az --delete --itemize-changes \
  --exclude '.git/' --exclude 'node_modules/' --exclude 'storage/' \
  --exclude '.run/' --exclude 'tmp/' --exclude '.env*' --exclude '.DS_Store' \
  <root>/ <host>:<app_dir>/
```

- `--delete`：远端严格跟随本地，删掉的文件在远端也消失。
- 固定 exclude 全是"运行期数据 / 本地缓存 / 密钥"，一个都不允许被覆盖：`storage/`（Rails 8 约定：库与上传）、`.env*`（生产密钥）、`.run/`（pid、日志）、`node_modules/`、`.git/`、`tmp/`。
- `--itemize-changes` 让输出能看出改了哪些文件，`-n` 预演时把整条命令与排除项一起打出来。

## 5. 随之删掉的东西

| 现有 | 处理 | 原因 |
| --- | --- | --- |
| `deploy.remote.copy` | 删除 | 整树同步后没有白名单概念 |
| `--push` + 已 push 校验（`checkPushed`/`countCommits`） | 删除 | 远端不再 pull，push 不再是部署前提 |
| `--hard` + `merge --ff-only` / `reset --hard` | 删除 | 同上 |
| 远端 `HEAD` 比对、`shortSHA`、old/new commit 输出 | 删除 | 远端没有 git |
| 回滚提示 `git reset --hard <old>` | 删除 | 无 git 可回滚，改为"重新部署旧提交"（本地 `git checkout` 后再 deploy） |
| `preflightRemote` 的 `.git` 检查 | 改成"目录不存在则创建" | 首部署不再需要 `git clone` |
| `copyToRemote` + rsync 逐条 | 换成一次整树 `syncTree` | — |

新增一个便于排查的产物：部署完成后在远端写 `app_dir/.deploy-revision`（本地 commit + 是否 dirty + 时间），没有 git 之后这是"这台服务器跑的是哪版"的唯一答案。

## 6. 数据库变更怎么处理

先把边界说清：**DB 文件是运行期数据，不走 rsync；DB 的结构变更（迁移）是源码，跟着 rsync 走。** 两者在 006 里天然分开：

| 东西 | 在哪 | 怎么到远端 |
| --- | --- | --- |
| `storage/production.sqlite3`（表 + 数据） | 服务器本地 | 不传。固定 exclude，永不被覆盖、永不被 `--delete` 删掉 |
| 迁移脚本（`db/migrate.ts`、`db/*.sql`） | 本地 git 里 | 随整树 rsync 过去，和普通源码没区别 |
| 执行迁移 | 服务器上跑一次命令 | 只有两种可能位置，见下面的选项 |

因为库不进同步通道，"新代码 + 旧库"这个阶段是常态，所以真正的问题只有一个：**迁移命令在哪儿跑**。上面流程图把它放在 `remote.run`（重启之前），对应的语义是：

- rsync 覆盖代码后、重启之前跑迁移；
- 迁移失败 → 部署中止、**不重启**，旧进程继续对外服务（它内存里还是旧代码），失败原因原样打印；
- 迁移成功 → 重启，新代码面对新 schema。

三种可选做法：

| 选项 | 迁移写在 | 失败时的表现 | 代价 |
| --- | --- | --- | --- |
| A | `remote.run: [bin/migrate]`，进程启动时**不再**自动迁移 | 部署中止、不重启，旧进程还在跑；错误信息在部署输出里 | 迁移只在一个地方发生，行为可预测；但与"启动即 db:prepare"的项目约定冲突 |
| B | 什么都不写，进程启动时 `db:prepare` 自迁移 | 进程起不来 → 健康探测超时 → 部署失败，要去看 `journalctl` | 最省事，但"改库"发生在服务启动的副作用里，部署输出看不到迁移错误 |
| C（已采用） | `remote.run: [bin/migrate]` + 启动时 `db:prepare` 幂等兜底 | 同 A：迁移先跑，失败即中止不重启 | 跑两次（都是幂等记账，代价是启动时多一条进程） |

**为什么选 C 而不是 A**：hono-cms 这条模板的既定约定就是"启动即 `db:prepare`（缺库建库、缺表迁移），种子只在 development 灌"。把它删掉会让 `just dev`、`runbook check` 的冒烟在干净克隆上直接失败，而 runbook 的原则是不接管应用层。C 把"迁移错误能在部署输出里看到、失败不重启"这个收益拿到手，同时保留启动自愈；两边都按 `schema_migrations` 记账，重复执行是空操作。

配套约定（无论选哪个）：

- **破坏性迁移前先备份**：备份是运维动作，不进 runbook（005 已定）。服务器上 `sqlite3 storage/production.sqlite3 ".backup storage/backups/<时间>.sqlite3"`；WAL 模式下不能 `cp`。
- **迁移与 schema 一起提交**：迁移脚本和"用到新列的代码"在同一个 commit，因为 006 里远端代码严格等于本地工作树。
- **窗口提示**：rsync 完成后到重启前的这段时间，`app_dir` 里已经是新代码、进程还在跑旧代码。如果此时旧进程自己重启（OOM、systemd 抖动），它会跑新代码 —— 要真正的原子切换需要 `releases/` + `current` symlink（Rails 部署形态），属于后续可选升级，不在 006 里做。

## 7. 需要你拍板的 5 件事

1. **依赖怎么来**：推荐远端仍跑 `bun install --frozen-lockfile`（只装、不编；跨平台安全）。若连 `node_modules` 一起 rsync，macOS 编的原生二进制到 Linux 上会坏，且传输量大。选 A 还是 B？
2. **未提交改动**：推荐默认拒绝（tracked 文件必须已提交，`deploy.run` 产物是 gitignore 的不受影响），需要时 `--allow-dirty` 放行。选 A（拒绝）还是 B（放行 + 打印 dirty）？
3. **首部署**：`app_dir` 不存在时变成 `mkdir -p` 后直接 rsync（不再要求先 `git clone`）。确认可以？
4. **额外排除**：固定 exclude 之外，是否保留一个 `deploy.remote.exclude: []` 追加位（比如排除 `docs/`、测试数据）？推荐保留，空列表 = 只用固定清单。
5. **迁移在哪跑**：见 §6，采 C（`remote.run` 里跑 `bin/migrate`，启动时的 `db:prepare` 作为幂等兜底保留）。

已定的结果（"开龙吧"后按推荐项实施）：

1. 依赖仍远端 `bun install --frozen-lockfile`（只装不编）。
2. 未提交改动默认拒绝，`--allow-dirty` 放行并打印警告。
3. `app_dir` 不存在时 `mkdir -p`，不再要求先 clone。
4. 保留 `deploy.remote.exclude: []` 追加位（固定排除之外）。

## 8. 代码改动清单

| 文件 | 改动 |
| --- | --- |
| `internal/config/project.go` | 删 `RemoteConfig.Copy`；`keyHints` 增 `deploy.remote.copy` → "removed, the whole tree is rsynced"；按决策 4 决定是否加 `Exclude`（复用 `validateRelativePath`） |
| `cmd/deploy.go` | 删 `checkPushed` / `countCommits` / `remoteHead` / `localBranch` / `shortSHA` / `--push` / `--hard`；`copyToRemote` → `syncTree`（`rsync -az --delete --itemize-changes` + 固定 exclude）；`preflightRemote` 改为"目录就绪 + 工具就位（bun/curl/rsync）"；`execute` 顺序为 干净树校验 → build → bump → 发布；新增 `--allow-dirty`；dry-run 打印 rsync 全命令与被排除项 |
| `cmd/deploy.go`（输出） | `deploy complete: target=remote` 后追加 `revision <sha> (dirty|clean)`；失败时提示"回滚＝`git checkout <old>` 后重新 deploy" |
| `internal/config/assets/runbook.yml.tpl` | `copy` 行删除；`run` 注释改为"CSS/JS 产物都在这台机器上构建"；远端注释改为"服务器没有 git，整树 rsync 过去" |
| `internal/config/assets/strings.yml` | deploy 长说明重写（去掉 push/pull/HEAD 语义，写入 rsync 语义） |
| `README.md`、`__sites__/commands/deploy.mdx`、`__sites__/faq.mdx`、`__sites__/index.mdx` | 部署段整体重写：远端无 git、rsync 同步、exclude 清单、首部署、回滚方式 |
| `docs/requirements/006-deploy-rsync.md` | 本文件；005 里"git pull 型部署"的表述标注为已被 006 取代 |
| 测试 | `TestValidateDeployCopyStaysInsideRoot` 改为 exclude 版（或删除）；新增"copy 键报错"用例；config 矩阵补 `exclude` 越界用例 |

样例工程 `hono-cms-bun-starter`：

| 位置 | 改动 |
| --- | --- |
| `runbook.yml` | `deploy.run: [bun run css:build]` 保留（真做 JS 时再加一条 `bun run js:build`）；删 `copy`；`remote` 回到 `host` / `app_dir` / `service` / `run`；`remote.run: [bin/migrate]`（决策 5 选 C） |
| `app/server.tsx` | 不动：启动时 `db:prepare` 作为幂等兜底保留（决策 5 选 C） |
| `README.md`、`AGENTS.md`、`justfile` | 部署段改为"本机构建 + rsync"；`git clone` 的一次性准备工作删掉，改为 `mkdir -p /srv/hono-cms` + 放 `.env.production` + systemd unit |
| `.gitignore` 注释 | 说明产物在本地构建后随 rsync 上去，不依赖远端编译 |

## 9. 验收

1. `runbook deploy -n`（hono）打印：`$ rsync -az --delete --itemize-changes … <root>/ aly1:/srv/hono-cms/`，排除项逐条可见；随后 `ssh … bun install --frozen-lockfile`、`systemctl restart`、健康探测。
2. 临时目录模拟远端（`rsync` 到本地另一个目录 + 假 `app_dir`），验证：新增/删除文件双向同步、`storage/` 与 `.env.production` 不被覆盖、`--delete` 生效。
3. `app_dir` 不存在时首次部署自动建目录。
4. 有未提交的 tracked 改动时按决策 2 行为表现；`deploy.remote.copy` 报错并给出替代说明。
6. DB 场景：目标目录里预置一个 `storage/production.sqlite3`（+ `-wal`/`-shm`），rsync 后文件逐字节不变、`--delete` 没有删它；迁移命令失败时进程未被重启（旧 pid 不变）。
7. `go build` / `go vet` / `go test ./...` 全绿，`pnpm docs:build` 正常。

## 10. 实施顺序（每步一个英文 commit，不 push）

1. `refactor(deploy): replace the git clone pipeline with an rsync push` —— config 删 copy、新增 exclude（若采纳）、cmd/deploy.go 重写远端段、测试跟改。
2. `docs(deploy): describe the rsync-only remote` —— 模板、strings、README、`__sites__`、005 标注。
3. `chore(template): deploy hono-cms by rsync` —— 样例工程配置与文档。
