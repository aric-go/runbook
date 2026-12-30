# runbook.yml —— 项目级配置（随项目进 git，仅放非敏感配置）
# 由 `runbook init` 生成；凭据仍放在被 gitignore 的 .env.production 等文件中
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
    dir: apps/server                   # 服务进程工作目录，single 布局填 "."
    entry: src/index.ts                # 入口，相对 dir
    port: 3300
    health_path: /health
    pid_file: .run/server.pid
    log_file: .run/server.log
    env_file: apps/server/.env.production   # 留空表示 --prod 时不校验

  # `runbook check`：先顺序跑 run，再按 smoke 起一次生产入口探 health_path 后停掉。
  # smoke 用独立的 .run/check.pid 与 .run/check.log，默认自动挑空闲端口，不会碰
  # 正在运行的 start 进程，也不会误杀它。
  check:
    run: []                            # 例如 ["bunx tsc --noEmit", "bun run css:build"]
    smoke:                             # 是否做冒烟是行为开关，必须显式写
      enabled: true                    # false = 只跑 run
      env: production                  # NODE_ENV；production 且配置了 env_file 时校验其存在
      port: 0                          # 0 = 自动分配空闲端口；写死端口用于验证端口相关代码
      timeout: 20s                     # 健康检查总预算

deploy:
  mode: local                          # local | remote
  level: patch                         # patch | minor | major，可被位置参数覆盖
  bump: true                           # 行为开关，必须显式写；false 跳过版本递增
  run: []                              # 本地预检命令，如 [bunx tsc --noEmit]；产物不上传

  # deploy 只做这五步：pull → bun install --frozen-lockfile → run → systemctl restart → 健康检查。
  # 端口 / 健康路径 / 分支 / 版本文件都推导：project.start、当前检出、layout（workspace 是
  # apps/server/package.json，single 是根 package.json），不在这里重复配置；
  # 构建、迁移这类要跑命令的动作写进 remote.run；备份、清库是运维动作，不进配置。
  # remote 模型：服务器上放一份整仓 git 克隆，deploy 只更新它，不上传任何文件；
  # 运行期数据（库、上传、.env.production）由项目 .gitignore 保证。
  # 切换到 mode: remote 时取消注释并填写：
  # remote:
  #   host: prod                          # ssh 别名
  #   app_dir: /srv/konstaui-bun-starter  # 服务器上已有的克隆（绝对路径）
  #   service: konstaui-bun-starter-api   # systemd unit
  #   run:                                # pull 之后、重启之前，逐条执行；空列表跳过
  #     - bun run build                   # 备份、迁移、灌种子都写在这里，deploy 不另设字段
