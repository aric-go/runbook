import * as path from 'node:path';

const BASE = process.env.DOC_BASE || '/runbook/';
const SITE_ROOT = path.resolve(process.cwd(), '__sites__');

type Command = { text: string; link: string };
type CommandGroup = { text: string; commands: Command[] };

// 命令分组：顶部导航与左侧菜单共用同一份数据，避免两处结构漂移。
const commandGroups: CommandGroup[] = [
  {
    text: '开发与运维',
    commands: [
      { text: 'dev · 前台开发', link: '/commands/dev' },
      { text: 'start · 后台启动', link: '/commands/start' },
      { text: 'down · 停止服务', link: '/commands/down' },
      { text: 'logs · 跟踪日志', link: '/commands/logs' },
    ],
  },
  {
    text: '版本管理',
    commands: [{ text: 'bump · 递增版本', link: '/commands/bump' }],
  },
];

// Plain object export (no @rspress/core import) so the config works with a
// globally installed Rspress as well as in CI without local node_modules.
export default {
  root: SITE_ROOT,
  title: 'runbook',
  description: 'Reusable Go CLI for project tasks, releases, and daemon lifecycle.',
  lang: 'zh',
  base: BASE,
  globalStyles: path.join(SITE_ROOT, 'styles/custom.css'),
  themeConfig: {
    nav: [
      { text: '指南', link: '/' },
      { text: '快速开始', link: '/quick-start' },
      {
        text: '命令',
        items: [
          { text: '命令总览', link: '/commands/' },
          ...commandGroups.map((group) => ({
            text: group.text,
            items: group.commands,
          })),
        ],
      },
      { text: '常见问题', link: '/faq' },
    ],
    // 显式定义 sidebar：一旦配置 nav，Rspress 不再从 _meta.json 自动生成侧边栏。
    sidebar: {
      '/': [
        { sectionHeaderText: '开始' },
        { text: '介绍', link: '/' },
        { text: '快速开始', link: '/quick-start' },
        { sectionHeaderText: '命令参考' },
        { text: '总览', link: '/commands/' },
        ...commandGroups.map((group) => ({
          text: group.text,
          collapsible: true,
          collapsed: false,
          items: group.commands,
        })),
        { sectionHeaderText: '指南' },
        { text: '常见问题', link: '/faq' },
      ],
    },
    socialLinks: [
      {
        icon: 'github',
        mode: 'link',
        content: 'https://github.com/aric-go/runbook',
      },
    ],
  },
};
