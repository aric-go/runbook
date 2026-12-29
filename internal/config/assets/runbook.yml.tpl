# runbook.yml —— 项目级配置（随项目进 git，仅放非敏感配置）
# 由 `runbook init` 生成；凭据仍放在被 gitignore 的 .env.production 等文件中

## 布局：dev / start / down / logs / deploy 按这里定位根目录与入口
project:
  layout: workspace                    # workspace（apps/web + apps/server）| single（单包项目）
  dev:
    script: dev                        # `runbook dev` 执行的 package.json 脚本
  start:
    dir: apps/server                   # 服务进程工作目录，single 布局填 "."
    entry: src/index.ts                # 入口，相对 dir
    port: 3300
    health_path: /health
    pid_file: .run/server.pid
    log_file: .run/server.log
    env_file: apps/server/.env.production   # 留空表示 --prod 时不校验

deploy:
  mode: local                          # local | remote
  target: all                          # all | web | api，可被位置参数 $1 覆盖
  level: patch                         # patch | minor | major，可被位置参数 $2 覆盖
  bump: true                           # false 跳过版本递增
  build_script: bun run build:prod     # 用户可配置的构建脚本；留空则跳过构建
  version_file: apps/web/package.json  # 递增版本号的文件，single 布局填 package.json
  web_dist: apps/web/dist              # 静态产物目录，single 布局通常填 public

  local:
    api_port: 3300
    health_path: /health
    health_timeout: 10s
    env_file: apps/server/.env.production

  # 切换到 mode: remote 时取消注释并按需填写：
  # remote:
  #   host: prod                       # ssh 别名
  #   app_dir: /srv/konstaui-bun-starter
  #   web_dir: /var/www/example.com
  #   service: konstaui-bun-starter-api
  #   public_url: https://example.com  # 可选，公网验收
  #   api_port: 3300
  #   health_path: /health
  #   health_timeout: 30s
  #   bun_registry: https://registry.npmmirror.com
  #   rsync_delete: false              # 默认 false，显式开启 rsync --delete
  #   src: ""                          # single 布局填 "."，整仓 rsync；留空走 workspace 上传
  #   excludes: []                     # 留空时 src 非空才使用内置排除清单
  #   db_file: ""                      # 例如 /var/lib/app/app.sqlite3，部署前用 sqlite3 .backup 备份
  #   backup_dir: backups              # 备份目录：相对路径挂 app_dir 下，绝对路径原样使用
  #   migrate_script: ""               # 例如 "bun db/migrate.ts"，重启前在远端执行
