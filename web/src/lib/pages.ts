import {
  BookMarkedIcon,
  CodeIcon,
  FileOutputIcon,
  GlobeIcon,
  HistoryIcon,
  InfoIcon,
  LayersIcon,
  LayoutDashboardIcon,
  LibraryBigIcon,
  LinkIcon,
  ListTreeIcon,
  ScrollTextIcon,
  ServerIcon,
  SettingsIcon,
  SlidersHorizontalIcon,
  WaypointsIcon,
  type LucideIcon,
} from 'lucide-react'

import { CLIENT_SECTIONS } from './yaml'

export interface Page {
  /** Its address, inside a profile for what is about one. */
  path: string
  label: string
  icon: LucideIcon
  /** What else people look for it by. */
  keywords?: string[]
}

/** The pages that edit a profile. */
export const EDIT_PAGES: Page[] = [
  { path: '', label: '概览', icon: LayoutDashboardIcon },
  {
    path: 'proxies',
    label: '节点',
    icon: ServerIcon,
    keywords: ['proxy', 'subscription', '订阅'],
  },
  { path: 'groups', label: '策略组', icon: WaypointsIcon, keywords: ['group'] },
  { path: 'rules', label: '分流规则', icon: ListTreeIcon, keywords: ['rule'] },
  { path: 'dns', label: 'DNS', icon: GlobeIcon },
  {
    path: 'general',
    label: '通用设置',
    icon: SlidersHorizontalIcon,
    keywords: ['port', 'tun', 'general'],
  },
  {
    path: 'targets',
    label: '输出格式',
    icon: FileOutputIcon,
    keywords: ['format', 'target', 'mihomo', 'clash', 'sing-box', 'dae'],
  },
  { path: 'yaml', label: 'YAML 编辑器', icon: CodeIcon, keywords: ['yaml', 'source'] },
]

/** The pages about what devices get of it. */
export const DELIVERY_PAGES: Page[] = [
  { path: 'links', label: '设备与订阅', icon: LinkIcon, keywords: ['link', 'qr'] },
  { path: 'history', label: '历史版本', icon: HistoryIcon, keywords: ['version'] },
]

export const PAGES = [...EDIT_PAGES, ...DELIVERY_PAGES]

/** The libraries every profile takes from. */
export const LIBRARY_PAGES: Page[] = [
  {
    path: 'sources',
    label: '节点库',
    icon: LibraryBigIcon,
    keywords: ['library', 'subscription', '订阅'],
  },
  {
    path: 'rulesets',
    label: '规则库',
    icon: BookMarkedIcon,
    keywords: ['rule', 'ruleset', '规则集'],
  },
]

/** The pages about Mio itself. */
export const SYSTEM_PAGES: Page[] = [
  { path: 'profiles', label: '管理配置', icon: LayersIcon, keywords: ['profile'] },
  { path: 'logs', label: '日志', icon: ScrollTextIcon, keywords: ['logs', 'error', '错误'] },
  {
    path: 'system',
    label: '系统信息',
    icon: InfoIcon,
    keywords: ['system', 'version', 'update', '版本', '检查更新', '运行状态'],
  },
  {
    path: 'settings',
    label: '系统设置',
    icon: SettingsIcon,
    keywords: ['password', 'session', 'MCP', 'Agent', '密钥'],
  },
]

export const GLOBAL_PAGES = [...LIBRARY_PAGES, ...SYSTEM_PAGES]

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
