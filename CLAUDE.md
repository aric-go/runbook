# CLAUDE.md

本文件为 Claude Code（claude.ai/code）在此仓库中工作时提供指导。

## 项目概述

基于 Cobra + Viper 的 Go CLI 模板仓库（gtpl）。根命令无参数时打印 banner、欢迎语和帮助；版本号在构建时注入，文案通过 `go:embed` 打包，不依赖外部配置文件。

模板占位符为 `runbook`（Go module 路径）、`runbook`（CLI 命令名）、`Reusable Go CLI for project tasks, releases, and daemon lifecycle.`（项目描述），由 gtpl 在生成项目时替换。不要覆盖为字面值。

## 技术栈

- Go：以 `go.mod` 为准（当前 `go 1.27.0`）
- Cobra：命令结构；Viper：读取内嵌文案
- just：任务运行器（见 `justfile`，用 `just --list` 查看全部任务）
- Node 用于文档站与 release-it；文档站依赖（`@rspress/core`、`@types/node`、`react`、`react-dom`）以 `devDependencies` 声明在根目录 `package.json`，由 `pnpm-lock.yaml` 锁定，本地与 GitHub Actions 均执行 `pnpm install`

## 开发命令

```shell
# 运行（等价于 go run main.go ...）
just start
just start --version

# 构建
just macos-build                 # dist/runbook
just linux-build                 # dist/runbook-linux-amd64
just windows-build               # dist/runbook-windows-amd64.exe
just build-unix-like             # macOS + Linux（别名 b）
just build-all                   # 三平台

# 本机安装（先构建再软链到 /usr/local/bin）
just macos-build && just macos-link
just macos-unlink                # 移除软链

# 上传到微云 / 服务器
just macos-upload-to-weiyun
just linux-upload-to-weiyun
just windows-upload-to-weiyun
just linux-upload-server         # scp 到 aly1，可指定 server

# 其他
just tidy                        # go mod tidy
just init-tag                    # 打 v1.0.0 tag 并推送

# 测试
go test ./...
go test -v ./...
go test ./internal/config

# 文档站（先 pnpm install）
pnpm docs:dev
pnpm docs:build
pnpm docs:preview
```

## 架构

```
main.go                         入口，调用 cmd.Execute()
cmd/root.go                     根命令定义与 Execute()
cmd/bump.go                     bump 命令（别名 bp，纯 Go 读写当前目录 package.json）
cmd/start.go                    start 命令（别名 up，后台启动 apps/server 并轮询健康）
cmd/down.go                     down 命令（别名 dw，SIGTERM/SIGKILL 停止后台服务并清理 PID）
cmd/dev.go                      dev 命令（别名 d，前台 bun run dev、进程组信号转发与退出码透传）
cmd/logs.go                     logs 命令（别名 l，纯 Go 跟踪 .run/server.log）
cmd/init.go                     init 命令（别名 i，从内嵌模板生成项目根 runbook.yml）
cmd/deploy.go                   deploy 命令（别名 dp，读取 runbook.yml 执行构建与本机/远端发布）
internal/config/config.go       InitConfig()，用 go:embed 读取 strings.yml
internal/config/project.go      LoadProject / ValidateDeploy，独立 viper 实例读取 runbook.yml
internal/config/assets/strings.yml   banner / welcome / description 与命令文案
internal/config/assets/runbook.yml.tpl   runbook init 使用的项目级配置模板
internal/project/               解析 -c/--cwd、FindRoot 服务命令项目根、固定路径常量
internal/proc/                  PID 原子读写、后台脱离启动、优雅停止与 SIGKILL 兜底、进程组信号转发、健康轮询、日志尾部诊断与持续跟踪
internal/version/               顶层 version 字节定位、semver 递增、原位替换（含表驱动测试）
justfile                         构建、运行、上传任务
__sites__/                       多页 Rspress 文档（mdx + _meta.json + styles/custom.css + public/logo.png）
rspress.config.ts                文档站 logo、favicon、导航、侧边栏与 base 配置
docs/requirements/              需求与实施计划（NNN-标题.md）
```

**版本**：源码默认值 `1.0.0` 只是 fallback；构建时由 `-ldflags "-X cmd.version=$(vst show)"` 注入，版本来源见 `vstamp.yaml`（读 `package.json`）。不要在命令里写死版本。

**配置**：`//go:embed assets/strings.yml` 把文案编译进二进制，`InitConfig()` 用 `viper.ReadConfig(f)` 从 embed.FS 读取。`init` / `deploy` 按需读取项目根 `runbook.yml`（入 git，仅放非敏感配置，无 `version` 字段，按子命令分段，由 `runbook init` 从 `assets/runbook.yml.tpl` 生成）；`config.LoadProject` 使用独立 `*viper.Viper` 实例，不污染全局文案配置，其余 5 个命令保持零配置可用。部署参数不读环境变量。

**文档站**：Rspress 2 多页文档（参考 `aric-go/gfl`），结构为 `__sites__/index.mdx`（介绍）、`quick-start.mdx`、`commands/*.mdx`、`faq.mdx`、`_meta.json` 与 `styles/custom.css`；导航与侧边栏集中在根目录 `rspress.config.ts`（`defineConfig` 来自本地 `@rspress/core`）。依赖由 `package.json` / `pnpm-lock.yaml` 管理，本地先 `pnpm install` 再运行 `pnpm docs:dev` / `docs:build` / `docs:preview`；`--base /runbook/` 已写进 package.json 脚本。发布工作流为 `.github/workflows/docs.yml`（`pnpm install --frozen-lockfile` → `pnpm docs:build` → Pages），Pages source 设为 GitHub Actions。

## 新增命令

1. 用 `cobra-cli add <command-name>` 在 `cmd/` 新建命令文件，会自动注册到根命令。
2. 每个命令都要有别名：`Aliases: []string{"xx"}`；根命令的 `aliasUsageTemplate` 会自动在 `Available Commands` 每行末尾追加 `[alias: xx]`，新增命令无需改模板。
3. 所有 flag 必须用带短名的 `StringP` / `BoolP` / `IntP` 等 `P` 系列方法，不要使用无短名的 `String` / `Bool` / `Int`。
4. 文案集中在 `internal/config/assets/strings.yml`，由 Viper 读取，不硬编码在命令里。
5. 有初始化 `init` 命令时，模板文件放在 `internal/config/assets/`，用 `//go:embed` 打进二进制。
6. 更新后同步 `README.md` 与文档站：在 `__sites__/commands/` 新增对应 `.mdx`、更新两份 `_meta.json`、`__sites__/index.mdx` 命令速览与 `rspress.config.ts` 的 `commandGroups`。
7. `docs/requirements/` 下按 `NNN-标题.md` 三位数字编号命名（如 `001-prompt.md`），新文档沿用下一个可用编号；`docs/superpowers/` 沿用其自身规则。

## 测试策略

个人工具，从简：只写表达式生成的表驱动测试（最容易出错的纯逻辑），其余模块靠手动 dry-run 验证，不追求覆盖率。
