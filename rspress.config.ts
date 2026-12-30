import * as path from 'node:path';
import { defineConfig } from '@rspress/core';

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
      { text: 'ps · 运行状态', link: '/commands/ps' },
    ],
  },
  {
    text: '版本管理',
    commands: [{ text: 'bump · 递增版本', link: '/commands/bump' }],
  },
  {
    text: '配置与发布',
    commands: [
      { text: 'init · 生成配置', link: '/commands/init' },
      { text: 'deploy · 构建与发布', link: '/commands/deploy' },
    ],
  },
];

export default defineConfig({
  root: SITE_ROOT,
  title: 'runbook',
  description: 'Reusable Go CLI for project tasks, releases, and daemon lifecycle.',
  icon: '/logo.png',
  logo: '/logo.png',
  logoText: 'runbook',
  lang: 'zh',
  base: BASE,
  globalStyles: path.join(SITE_ROOT, 'styles/custom.css'),
  themeConfig: {
    nav: [
      { text: '指南', link: '/' },
      { text: '快速开始', link: '/quick-start' },
      { text: '配置参考', link: '/config' },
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
        { sectionHeaderText: '配置' },
        { text: '配置参考', link: '/config' },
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
});
