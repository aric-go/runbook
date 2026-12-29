# runbook.yml —— 项目级配置（随项目进 git，仅放非敏感配置）
# 由 `runbook init` 生成；凭据仍放在被 gitignore 的 .env.production 等文件中

deploy:
  mode: local                          # local | remote
  target: all                          # all | web | api，可被位置参数 $1 覆盖
  level: patch                         # patch | minor | major，可被位置参数 $2 覆盖
  build_script: bun run build:prod     # 用户可配置的构建脚本；留空则跳过构建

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
