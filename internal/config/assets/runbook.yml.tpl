# runbook.yml —— 项目级配置（随项目进 git，仅放非敏感配置）
# 由 `runbook init` 生成；凭据放 .env.<mode>（如 .env.production），那些文件被 gitignore
#
# 执行命令只有一种写法：run。值是「一条命令」或「命令列表」，每条原样交给平台
# shell（sh -c / cmd /C）执行；列表按顺序执行、失败即停。没有裸词解析，没有
# package.json script 推断，未知字段一律报错。

## 布局：dev / start / down / logs / check / deploy 按这里定位根目录与入口
project:
  layout: workspace                    # workspace（apps/web + apps/server）| single（单包项目）
  dev:
    run: bun run dev                   # 只接受一条前台命令（dev 是前台进程）
  start:
    entry: src/index.ts                # 入口，相对 layout 决定的目录（workspace: apps/server，single: 项目根）
    port: 3300
    health_path: /health

  # `runbook check`：先顺序跑 run，再按 smoke 起一次生产入口探 health_path 后停掉。
  # smoke 用独立的 .run/check.pid（不写日志，输出直接到终端），默认自动挑空闲端口，不会碰
  # 正在运行的 start 进程，也不会误杀它。
  check:
    run: []                            # 例如 ["bunx tsc --noEmit", "bun run css:build"]
    smoke:                             # 是否做冒烟是行为开关，必须显式写
      enabled: true                    # false = 只跑 run
      mode: production                 # NODE_ENV 与 .env.<mode> 都由它决定（Vite 那套）
      port: 0                          # 0 = 自动分配空闲端口；写死端口用于验证端口相关代码
      timeout: 20s                     # 健康检查总预算

deploy:
  bump: patch                          # patch | minor | major | none（none = 不递增版本）
  run: []                              # 本机构建/预检，如 [bun run css:build, bun run js:build]；所有打包都在这台机器做

  # 目标就是这里声明的段，只能有一个：
  #   deploy.local  —— 在本机重启服务，没有别的输入（端口/健康路径取 project.start）
  #   deploy.remote —— 把整棵树 rsync 到服务器，服务器上没有 git、也不打包
  local: {}
  # remote:
  #   host: prod                          # ssh 别名
  #   app_dir: /srv/konstaui-bun-starter  # 服务器上的目录（不存在就 mkdir -p，内容会被覆盖成这棵树）
  #   service: konstaui-bun-starter-api   # systemd unit
  #   exclude: []                         # 在固定排除规则之外追加的 rsync exclude（如 docs/、*.log）
  #   run: []                             # 同步之后、重启之前逐条执行（迁移放这里，失败即中止、不重启）
  #
  # remote 只做这几步：校验工作区干净 → deploy.run 在本机构建 → bump → rsync 整棵树 →
  # bun install --frozen-lockfile → remote.run → systemctl restart → 探 health_path。
  # rsync 固定排除 .git/ node_modules/ storage/ .run/ tmp/ .env* .DS_Store：
  # 服务器的运行期数据（库、上传、.env.production）不会被同步，也不会被 --delete 删掉。
  # 端口 / 健康路径 / 版本文件都推导（project.start、layout），不在这里重复配置；
  # 备份、清库是运维动作，不进配置。
