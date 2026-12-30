# runbook.yml —— 项目级配置（随项目进 git，只放非敏感配置）
# 由 `runbook init` 生成；凭据放 .env.<mode>（如 .env.production），那些文件被 gitignore。
#
# 这份模板列全了 runbook 认识的所有字段：
#   - 未声明（或注释掉）的字段回落到下面写明的默认值；
#   - 字段名写错不会静默沿用旧行为，直接报错（旧字段名会提示新名字）；
#   - 凡是要执行命令的字段一律叫 run，值是「一条命令」或「命令列表」，每条原样交给
#     平台 shell（sh -c；Windows 为 cmd /C）执行，列表按顺序执行、失败即停。
#     没有裸词解析，也不会去 package.json 里找同名 script。

## project：dev / start / down / logs / ps / deploy 都按这里定位根目录、入口与运行文件
project:
  # workspace（缺省）：多包项目，目录含 package.json + apps/web/package.json + apps/server/；
  #                    服务目录 apps/server，默认入口 src/index.ts，PID 与日志在 .run/
  # single：单包项目，目录只含 package.json；服务目录就是项目根，入口由 start.entry 决定
  layout: workspace

  # runbook dev（别名 d）：前台执行的唯一一条命令，必须恰好一条（dev 是前台进程）
  dev:
    run: bun run dev

  # runbook start（别名 up）：在布局决定的目录下跑 bun <entry>，起来后探 health_path
  # 未声明的字段按布局取默认值；-p/--port、-H/--health-path 等 flag 仍可临时覆盖
  start:
    entry: src/index.ts    # 相对布局目录（workspace: apps/server，single: 项目根），单包项目写 app/server.tsx
    port: 3300
    health_path: /health

## deploy：校验干净树 → 在本机构建 → 递增版本 → 发到声明的目标 → 重启 → 探 health_path
deploy:
  # 版本递增行为，必须显式写：patch | minor | major | none（none = 不递增）
  # 递增的文件按布局推导（workspace: apps/server/package.json，single: package.json）
  bump: patch

  # 本机构建 / 预检，两个目标都会执行；CSS、JS、类型检查等所有打包都发生在这台机器
  # 可以是一条命令，也可以是命令列表；空列表 [] 表示跳过
  run: []
  # run:
  #   - bun run css:build
  #   - bun run js:build

  # 目标就是这里声明的段，两者互斥，只能保留一个：
  #   local  —— 在本机重启服务；不需要任何别的输入（端口、健康路径取 project.start）
  #   remote —— 把整棵树 rsync 到服务器；服务器上没有 git，也不打包
  local: {}

  # remote:
  #   host: prod                       # ssh 别名（~/.ssh/config 里的 Host）
  #   app_dir: /srv/my-app             # 服务器上的目录，不存在就 mkdir -p，内容会被覆盖成这棵树
  #   service: my-app-api              # systemd unit 名
  #   exclude: []                      # 在固定排除规则之外追加的 rsync exclude，如 docs/、*.log
  #   run: []                          # 同步之后、重启之前逐条执行（迁移放这里，失败即中止、不重启）
  #
  # remote 固定按这个顺序执行：校验工作区干净 → deploy.run 在本机构建 → bump → rsync 整棵树 →
  # bun install --frozen-lockfile → remote.run → systemctl restart → 探 health_path。
  # rsync 固定排除 .git/ node_modules/ storage/ .run/ tmp/ .env* .DS_Store：
  # 服务器的运行期数据（库、上传、.env.production）不会被同步，也不会被 --delete 删掉。
  # 端口 / 健康路径 / 版本文件都从 project.start 与 layout 推导，不在这里重复配置；
  # 备份、清库属于运维动作，不进配置。
