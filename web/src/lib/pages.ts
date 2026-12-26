import {
  AppWindowIcon,
  BookMarkedIcon,
  BotIcon,
  CodeIcon,
  GlobeIcon,
  HistoryIcon,
  InfoIcon,
  LayersIcon,
  LayoutDashboardIcon,
  LibraryBigIcon,
  ListTreeIcon,
  MonitorSmartphoneIcon,
  ScrollTextIcon,
  ServerIcon,
  SettingsIcon,
  SlidersHorizontalIcon,
  WaypointsIcon,
  type LucideIcon,
} from 'lucide-react'
import { navigate } from 'wouter/use-browser-location'

import { CLIENT_SECTIONS } from './config'

export interface Page {
  /** Its address, inside a profile for what is about one. */
  path: string
  label: string
  icon: LucideIcon
  /** What else people look for it by. */
  keywords?: string[]
  /** It has forms for a part of the draft, which change nothing while its YAML cannot be read. */
  form?: true
  /** It is not about the draft. */
  apart?: true
}

/** What everyone does with a profile, from its nodes to the devices that use it. */
export const PROFILE_PAGES: Page[] = [
  { path: '', label: '概览', icon: LayoutDashboardIcon },
  {
    path: 'proxies',
    label: '节点',
    icon: ServerIcon,
    keywords: ['proxy', 'subscription', '订阅'],
    form: true,
  },
  { path: 'groups', label: '策略组', icon: WaypointsIcon, keywords: ['group'], form: true },
  { path: 'rules', label: '分流规则', icon: ListTreeIcon, keywords: ['rule'], form: true },
  {
    path: 'devices',
    label: '设备',
    icon: MonitorSmartphoneIcon,
    keywords: ['device', 'link', 'qr', '配置链接', '二维码', '导入客户端'],
    apart: true,
  },
  { path: 'history', label: '历史版本', icon: HistoryIcon, keywords: ['version'], apart: true },
]

/** The settings of a profile that work as they are for most. */
export const ADVANCED_PAGES: Page[] = [
  { path: 'dns', label: 'DNS', icon: GlobeIcon, form: true },
  {
    path: 'general',
    label: '通用设置',
    icon: SlidersHorizontalIcon,
    keywords: ['port', 'tun', 'general'],
    form: true,
  },
  {
    path: 'targets',
    label: '客户端设置',
    icon: AppWindowIcon,
    keywords: ['target', 'client', 'mihomo', 'clash', 'sing-box', 'dae', '预览', '差异'],
    form: true,
  },
  { path: 'yaml', label: 'YAML 编辑器', icon: CodeIcon, keywords: ['yaml', 'source'] },
]

export const PAGES = [...PROFILE_PAGES, ...ADVANCED_PAGES]

export const SOURCES_PAGE: Page = {
  path: 'sources',
  label: '节点库',
  icon: LibraryBigIcon,
  keywords: ['library', 'subscription', '订阅'],
}

export const RULE_SETS_PAGE: Page = {
  path: 'rulesets',
  label: '规则库',
  icon: BookMarkedIcon,
  keywords: ['rule', 'ruleset', '规则集', 'geo', 'geosite', 'geoip'],
}

/** The libraries every profile takes from. */
export const LIBRARY_PAGES = [SOURCES_PAGE, RULE_SETS_PAGE]

export const MANAGE_PAGE: Page = {
  path: 'profiles',
  label: '管理配置',
  icon: LayersIcon,
  keywords: ['profile'],
}

export const SETTINGS_PAGE: Page = { path: 'settings', label: '设置', icon: SettingsIcon }

/** The tabs of the settings of Mio itself. */
export const SETTINGS_PAGES: Page[] = [
  {
    path: 'settings',
    label: '常规',
    icon: SettingsIcon,
    keywords: [
      'settings',
      'password',
      'session',
      'theme',
      'backup',
      '外观',
      '密码',
      '会话',
      '备份',
    ],
  },
  {
    path: 'settings/agents',
    label: 'Agent 接入',
    icon: BotIcon,
    keywords: ['MCP', 'agent', '密钥'],
  },
  {
    path: 'settings/logs',
    label: '日志',
    icon: ScrollTextIcon,
    keywords: ['logs', 'error', '错误'],
  },
  {
    path: 'settings/system',
    label: '系统信息',
    icon: InfoIcon,
    keywords: ['system', 'version', 'update', '版本', '检查更新', '运行状态'],
  },
]

/** The page at an address inside a profile, such as "rules" or "targets/dae". */
export function pageAt(address: string): Page | undefined {
  return PAGES.find((p) => p.path === address.split('/')[0])
}

const PAGE_OF: Record<string, string> = {
  proxies: 'proxies',
  'proxy-providers': 'proxies',
  'proxy-groups': 'groups',
  rules: 'rules',
  'rule-providers': 'rules',
  dns: 'dns',
}

/** The address of the page that edits what is at a path of the config. */
export function addressOf([key]: readonly (string | number)[]): string {
  if (typeof key !== 'string') return 'yaml'
  return CLIENT_SECTIONS.includes(key) ? `targets/${key}` : (PAGE_OF[key] ?? 'general')
}

/** Goes to the page before this one, or to the first when that was none of Mio's. */
export const goBack = () =>
  'navigation' in window && window.navigation.canGoBack ? history.back() : navigate('/')
