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
  version_file: apps/web/package.json  # 递增版本号的文件，single 布局填 package.json

  local:
    api_port: 3300
    health_path: /health
    health_timeout: 10s
    env_file: apps/server/.env.production

  # remote 模型：服务器上放一份整仓 git 克隆，deploy 只做 pull + 装依赖 + 迁移 + 重启，
  # 不上传任何文件。运行期数据（库、上传、.env.production）由项目 .gitignore 保证。
  # 切换到 mode: remote 时取消注释并按需填写：
  # remote:
  #   host: prod                       # ssh 别名
  #   app_dir: /srv/konstaui-bun-starter   # 服务器上已有的克隆（绝对路径）
  #   branch: ""                       # 留空＝本地当前分支；显式写死更稳
  #   service: konstaui-bun-starter-api    # systemd unit
  #   public_url: https://example.com  # 可选，公网验收
  #   api_port: 3300
  #   health_path: /health
  #   health_timeout: 30s
  #   bun_registry: https://registry.npmmirror.com
  #   install_args: --frozen-lockfile  # 追加到 bun install；留空跳过安装
  #   run: []                          # pull 之后、重启之前，例如 [bun run build]
  #   db_file: ""                      # 例如 /var/lib/app/app.sqlite3，部署前用 sqlite3 .backup 备份
  #   backup_dir: backups              # 备份目录：相对路径挂 app_dir 下，绝对路径原样使用
  #   migrate: []                      # 例如 [bun db/migrate.ts]，重启前在远端执行（带 DATABASE_FILE=）
