import { useQuery } from '@tanstack/react-query'
import {
  BookMarkedIcon,
  CodeIcon,
  FileTextIcon,
  GlobeIcon,
  HistoryIcon,
  InfoIcon,
  LayoutDashboardIcon,
  LibraryBigIcon,
  LinkIcon,
  ListPlusIcon,
  ListTreeIcon,
  MoonIcon,
  PlusIcon,
  Redo2Icon,
  RocketIcon,
  ScanSearchIcon,
  ScrollTextIcon,
  ServerIcon,
  SettingsIcon,
  SlidersHorizontalIcon,
  Undo2Icon,
  WaypointsIcon,
} from 'lucide-react'
import { Dialog as D } from 'radix-ui'
import { useCallback, useMemo, type ReactNode } from 'react'
import { navigate } from 'wouter/use-browser-location'
import { create } from 'zustand'

import { kindOf, providersOf } from '@/components/library/model'
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandSeparator,
} from '@/components/ui/command'
import { Kbd } from '@/components/ui/input'
import { api } from '@/lib/api'
import { request, type Intent } from '@/lib/intent'
import { cycleTheme } from '@/lib/theme'
import { modKey } from '@/lib/utils'
import { namedItems } from '@/lib/yaml'
import { flush, redo, undo, useDoc, useEditor } from '@/store/editor'

import { usePublish } from './publish-dialog'
import { useTester } from './tester'

export const usePalette = create<{ open: boolean; setOpen: (open: boolean) => void }>((set) => ({
  open: false,
  setOpen: (open) => set({ open }),
}))

interface Action {
  id: string
  label: string
  icon: ReactNode
  keywords?: string[]
  shortcut?: string
  run: () => void
}

export function Palette({ editing }: { editing: boolean }) {
  const { open, setOpen } = usePalette()
  const profileId = useEditor((s) => s.profileId)
  const doc = useDoc()
  const profiles = useQuery({ queryKey: ['profiles'], queryFn: api.profiles, enabled: open })
  const library = useQuery({ queryKey: ['sources'], queryFn: api.sources, enabled: open })
  const ruleSets = useQuery({ queryKey: ['rulesets'], queryFn: api.ruleSets, enabled: open })
  const base = `/p/${profileId}`

  const close = () => setOpen(false)
  const go = useCallback(
    (path: string, intent?: Intent) => {
      setOpen(false)
      navigate(path)
      if (intent) request(intent)
    },
    [setOpen],
  )

  const pages: Action[] = profileId
    ? [
        { id: 'overview', label: '概览', icon: <LayoutDashboardIcon />, run: () => go(base) },
        {
          id: 'proxies',
          label: '节点',
          icon: <ServerIcon />,
          keywords: ['proxy', 'subscription', '订阅'],
          run: () => go(`${base}/proxies`),
        },
        {
          id: 'groups',
          label: '策略组',
          icon: <WaypointsIcon />,
          keywords: ['group'],
          run: () => go(`${base}/groups`),
        },
        {
          id: 'rules',
          label: '分流规则',
          icon: <ListTreeIcon />,
          keywords: ['rule'],
          run: () => go(`${base}/rules`),
        },
        { id: 'dns', label: 'DNS', icon: <GlobeIcon />, run: () => go(`${base}/dns`) },
        {
          id: 'general',
          label: '通用设置',
          icon: <SlidersHorizontalIcon />,
          keywords: ['port', 'tun', 'general'],
          run: () => go(`${base}/general`),
        },
        {
          id: 'yaml',
          label: 'YAML 编辑器',
          icon: <CodeIcon />,
          keywords: ['yaml', 'source'],
          run: () => go(`${base}/yaml`),
        },
        {
          id: 'links',
          label: '设备与订阅',
          icon: <LinkIcon />,
          keywords: ['link', 'qr'],
          run: () => go(`${base}/links`),
        },
        {
          id: 'history',
          label: '历史版本',
          icon: <HistoryIcon />,
          keywords: ['version'],
          run: () => go(`${base}/history`),
        },
      ]
    : []
  const actions: Action[] = [
    ...(editing && profileId
      ? [
          {
            id: 'publish',
            label: '发布',
            icon: <RocketIcon />,
            shortcut: `${modKey} S`,
            run: () => (close(), usePublish.getState().setOpen(true)),
          },
          {
            id: 'test',
            label: '测试分流',
            icon: <ScanSearchIcon />,
            shortcut: `${modKey} J`,
            run: () => (close(), useTester.getState().show()),
          },
          {
            id: 'add-rule',
            label: '添加规则',
            icon: <ListPlusIcon />,
            run: () => go(`${base}/rules`, { kind: 'add-rule' }),
          },
          {
            id: 'add-nodes',
            label: '添加节点',
            icon: <PlusIcon />,
            keywords: ['subscription', '订阅'],
            run: () => go(`${base}/proxies`, { kind: 'add-nodes' }),
          },
          {
            id: 'undo',
            label: '撤销',
            icon: <Undo2Icon />,
            shortcut: `${modKey} Z`,
            run: () => (close(), undo()),
          },
          {
            id: 'redo',
            label: '重做',
            icon: <Redo2Icon />,
            shortcut: `${modKey} ⇧ Z`,
            run: () => (close(), redo()),
          },
        ]
      : []),
    { id: 'manage', label: '管理配置', icon: <FileTextIcon />, run: () => go('/profiles') },
    { id: 'new', label: '新建配置', icon: <PlusIcon />, run: () => go('/new') },
    {
      id: 'theme',
      label: '切换外观',
      icon: <MoonIcon />,
      keywords: ['theme', 'dark'],
      run: () => cycleTheme(),
    },
    {
      id: 'system',
      label: '系统信息',
      icon: <InfoIcon />,
      keywords: ['system', 'version', 'update', '版本', '检查更新', '运行状态'],
      run: () => go('/system'),
    },
    {
      id: 'settings',
      label: '系统设置',
      icon: <SettingsIcon />,
      keywords: ['password', 'session', 'MCP', 'Agent', '密钥'],
      run: () => go('/settings'),
    },
    {
      id: 'sources',
      label: '节点库',
      icon: <LibraryBigIcon />,
      keywords: ['library', 'subscription', '订阅'],
      run: () => go('/sources'),
    },
    {
      id: 'rulesets',
      label: '规则库',
      icon: <BookMarkedIcon />,
      keywords: ['rule', 'ruleset', '规则集'],
      run: () => go('/rulesets'),
    },
    {
      id: 'logs',
      label: '日志',
      icon: <ScrollTextIcon />,
      keywords: ['logs', 'error', '错误'],
      run: () => go('/logs'),
    },
  ]

  const entities = useMemo(() => {
    const sets = (ruleSets.data ?? []).map((s) => ({
      id: `rs:${s.id}`,
      label: s.name,
      hint: '规则集',
      icon: <FileTextIcon />,
      run: () => go('/rulesets', { kind: 'ruleset', id: s.id }),
    }))
    if (!profileId) return sets
    return [
      ...namedItems(doc, 'proxy-groups').map((g) => ({
        id: `g:${g.name}`,
        label: g.name,
        hint: '策略组',
        icon: <WaypointsIcon />,
        run: () => go(`${base}/groups`, { kind: 'group', name: g.name }),
      })),
      ...providersOf(doc).map((p) => ({
        id: `pp:${p.name}`,
        label: p.name,
        hint: kindOf(p, library.data) === 'nodes' ? '自建节点' : '订阅',
        icon: <ServerIcon />,
        run: () => go(`${base}/proxies`, { kind: 'proxy-provider', name: p.name }),
      })),
      ...sets,
    ]
  }, [doc, profileId, base, go, library.data, ruleSets.data])

  return (
    <D.Root open={open} onOpenChange={setOpen}>
      <D.Portal>
        <D.Overlay className="fixed inset-0 z-50 bg-black/20 backdrop-blur-[2px] dark:bg-black/50 data-[state=open]:animate-in data-[state=open]:fade-in-0" />
        <D.Content className="fixed top-[14dvh] left-1/2 z-50 w-[calc(100%-2rem)] max-w-xl -translate-x-1/2 overflow-hidden rounded-xl bg-popover shadow-popover data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-98">
          <D.Title className="sr-only">命令面板</D.Title>
          <D.Description className="sr-only">搜索页面、操作或配置项</D.Description>
          <Command loop>
            <CommandInput placeholder="搜索页面、操作、策略组、订阅…" autoFocus />
            <CommandList className="max-h-[56dvh]">
              <CommandEmpty>没有找到</CommandEmpty>
              {pages.length > 0 && (
                <CommandGroup heading="页面">
                  {pages.map((a) => (
                    <CommandItem
                      key={a.id}
                      value={a.id}
                      keywords={[a.label, ...(a.keywords ?? [])]}
                      onSelect={a.run}
                    >
                      {a.icon}
                      {a.label}
                    </CommandItem>
                  ))}
                </CommandGroup>
              )}
              <CommandGroup heading="操作">
                {actions.map((a) => (
                  <CommandItem
                    key={a.id}
                    value={`action:${a.id}`}
                    keywords={[a.label, ...(a.keywords ?? [])]}
                    onSelect={a.run}
                  >
                    {a.icon}
                    {a.label}
                    {a.shortcut && <Kbd className="ml-auto">{a.shortcut}</Kbd>}
                  </CommandItem>
                ))}
              </CommandGroup>
              {entities.length > 0 && (
                <>
                  <CommandSeparator />
                  <CommandGroup heading="当前配置">
                    {entities.map((e) => (
                      <CommandItem
                        key={e.id}
                        value={e.id}
                        keywords={[e.label, e.hint]}
                        onSelect={e.run}
                      >
                        {e.icon}
                        <span className="truncate">{e.label}</span>
                        <span className="ml-auto text-xs text-muted-foreground">{e.hint}</span>
                      </CommandItem>
                    ))}
                  </CommandGroup>
                </>
              )}
              {(profiles.data?.length ?? 0) > 1 && (
                <CommandGroup heading="切换配置">
                  {profiles.data
                    ?.filter((p) => p.id !== profileId)
                    .map((p) => (
                      <CommandItem
                        key={p.id}
                        value={`profile:${p.id}`}
                        keywords={[p.name]}
                        onSelect={() => {
                          close()
                          void flush().then(() => navigate(`/p/${p.id}`))
                        }}
                      >
                        <FileTextIcon />
                        {p.name}
                      </CommandItem>
                    ))}
                </CommandGroup>
              )}
            </CommandList>
          </Command>
        </D.Content>
      </D.Portal>
    </D.Root>
  )
}
