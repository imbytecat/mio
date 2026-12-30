import { useQuery } from '@tanstack/react-query'
import {
  ListPlusIcon,
  MonitorSmartphoneIcon,
  MoonIcon,
  PlusIcon,
  Redo2Icon,
  RocketIcon,
  ScanSearchIcon,
  ServerIcon,
  Share2Icon,
  Undo2Icon,
  WaypointsIcon,
} from 'lucide-react'
import { createElement, type ReactNode } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'
import { create } from 'zustand'

import { iconOf, KIND_NAMES } from '@/components/library/model'
import { useProviderNames, useProviders } from '@/components/library/use-providers'
import { ProfileBadge } from '@/components/profiles/profile-badge'
import { iconOf as setIcon } from '@/components/rulesets/model'
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  useSearch,
} from '@/components/ui/command'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { Kbd } from '@/components/ui/input'
import { isOff, namedItems, switchedOff } from '@/lib/config'
import { request, type Intent } from '@/lib/intent'
import { LIBRARY_PAGES, MANAGE_PAGE, PAGES, SETTINGS_PAGES, type Page } from '@/lib/pages'
import { queries } from '@/lib/query'
import { cycleTheme, type Theme } from '@/lib/theme'
import { finds, modKey } from '@/lib/utils'
import { redo, undo, useDirty, useDoc, useEditor } from '@/store/editor'

import { openPublish } from './publish-dialog'
import { useTester } from './tester'

export const usePalette = create<{ open: boolean; setOpen: (open: boolean) => void }>((set) => ({
  open: false,
  setOpen: (open) => set({ open }),
}))

interface Entry {
  id: string
  label: string
  icon: ReactNode
  keywords?: string[]
  shortcut?: string
  /** What it is, said at the end of the line. */
  hint?: string
  run: () => void
}

function Group({ heading, entries }: { heading: string; entries: Entry[] }) {
  if (entries.length === 0) return null
  return (
    <CommandGroup heading={heading}>
      {entries.map(({ id, label, icon, keywords = [], shortcut, hint, run }) => (
        <CommandItem
          key={id}
          value={id}
          keywords={[label, ...keywords, ...(hint ? [hint] : [])]}
          onSelect={() => {
            usePalette.setState({ open: false })
            run()
          }}
        >
          {icon}
          <span className="truncate">{label}</span>
          {shortcut && <Kbd className="ml-auto">{shortcut}</Kbd>}
          {hint && <span className="ml-auto text-xs text-muted-foreground">{hint}</span>}
        </CommandItem>
      ))}
    </CommandGroup>
  )
}

const THEME: Record<Theme, string> = {
  system: '跟随系统外观',
  light: '浅色外观',
  dark: '深色外观',
}

/** Goes on to the next look, and says which that is: two of them may look the same. */
const switchTheme = () => toast(THEME[cycleTheme()], { id: 'theme', duration: 1500 })

function go(path: string, intent?: Intent) {
  navigate(path)
  if (intent) request(intent)
}

const pageEntries = (pages: Page[], base = '', hint?: string): Entry[] =>
  pages.map(({ path, label, icon: Icon, keywords = [] }) => ({
    id: `page:${path || 'overview'}`,
    label,
    icon: <Icon />,
    keywords,
    ...(hint && { hint }),
    run: () => go(path ? `${base}/${path}` : base),
  }))

/** Too many to list them before something is typed. */
function Nodes({ base }: { base: string }) {
  const search = useSearch()
  const nodes = useEditor((s) => s.inspection?.nodes) ?? []
  const off = switchedOff(useEditor((s) => s.inspection?.off) ?? [])
  const nameOf = useProviderNames()
  if (search.trim() === '') return null
  const found = [...nodes, ...off].flatMap(({ name, provider }, i): Entry[] => {
    const source = nameOf(provider)
    if (!finds(search, name, source)) return []
    const hint = [source, i >= nodes.length && '已停用'].filter(Boolean).join(' · ')
    const run = () => go(`${base}/proxies`, { kind: 'proxy', name, source: provider })
    return [{ id: `node:${i}`, label: name, hint, icon: <ServerIcon />, run }]
  })
  return <Group heading="节点" entries={found.slice(0, 30)} />
}

function Entries({ editing }: { editing: boolean }) {
  const profileId = useEditor((s) => s.profileId)
  const doc = useDoc()
  const dirty = useDirty()
  const canUndo = useEditor((s) => s.past.length > 0)
  const canRedo = useEditor((s) => s.future.length > 0)
  const profiles = useQuery(queries.profiles).data ?? []
  const library = useQuery(queries.sources).data
  const ruleSets = useQuery(queries.ruleSets).data ?? []
  const providers = useProviders()
  const base = `/p/${profileId}`

  const actions: Entry[] = [
    ...(dirty
      ? [
          {
            id: 'publish',
            label: '发布',
            icon: <RocketIcon />,
            shortcut: `${modKey} S`,
            run: openPublish,
          },
        ]
      : []),
    {
      id: 'test',
      label: '测试分流',
      icon: <ScanSearchIcon />,
      shortcut: `${modKey} J`,
      run: () => useTester.getState().show(),
    },
    ...(canUndo
      ? [{ id: 'undo', label: '撤销', icon: <Undo2Icon />, shortcut: `${modKey} Z`, run: undo }]
      : []),
    ...(canRedo
      ? [{ id: 'redo', label: '重做', icon: <Redo2Icon />, shortcut: `${modKey} ⇧ Z`, run: redo }]
      : []),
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
      id: 'add-device',
      label: '添加设备',
      icon: <MonitorSmartphoneIcon />,
      keywords: ['link', 'qr', '二维码', '配置链接'],
      run: () => go(`${base}/devices`, { kind: 'add-device' }),
    },
  ]
  const contents: Entry[] = [
    ...namedItems(doc, 'proxy-groups').map(({ name, node }) => ({
      id: `group:${name}`,
      label: name,
      hint: isOff(node) ? '策略组 · 已停用' : '策略组',
      icon: <WaypointsIcon />,
      run: () => go(`${base}/groups`, { kind: 'group', name }),
    })),
    ...providers.map(({ id, key, name, node }) => {
      const source = library?.find((s) => s.id === id)
      const kind = KIND_NAMES[source?.kind ?? 'subscription']
      return {
        id: `provider:${key}`,
        label: name,
        keywords: [key],
        hint: isOff(node) || source?.disabled ? `${kind} · 已停用` : kind,
        icon: createElement(iconOf(source)),
        run: () => go(`${base}/proxies`, { kind: 'proxy-provider', key }),
      }
    }),
  ]
  return (
    <>
      {profileId && <Group heading="页面" entries={pageEntries(PAGES, base)} />}
      <Group
        heading="操作"
        entries={[
          ...(editing && profileId ? actions : []),
          { id: 'new', label: '新建配置', icon: <PlusIcon />, run: () => go('/new') },
          ...(library?.length
            ? [
                {
                  id: 'share-nodes',
                  label: '分享节点',
                  icon: <Share2Icon />,
                  keywords: ['share', 'subscription', '订阅链接'],
                  run: () => go('/sources', { kind: 'share-nodes' }),
                },
              ]
            : []),
          {
            id: 'theme',
            label: '切换外观',
            icon: <MoonIcon />,
            keywords: ['theme', 'dark'],
            run: switchTheme,
          },
        ]}
      />
      <Group
        heading="所有配置共用"
        entries={[
          ...pageEntries([...LIBRARY_PAGES, MANAGE_PAGE]),
          ...pageEntries(SETTINGS_PAGES, '', '设置'),
        ]}
      />
      {profileId && <Group heading="当前配置" entries={contents} />}
      {profileId && <Nodes base={base} />}
      <Group
        heading="规则库"
        entries={ruleSets.map((set) => ({
          id: `ruleset:${set.id}`,
          label: set.name,
          keywords: [set.key],
          hint: '规则集',
          icon: createElement(setIcon(set)),
          run: () => go('/rulesets', { kind: 'ruleset', id: set.id }),
        }))}
      />
      <Group
        heading="切换配置"
        entries={profiles
          .filter((p) => p.id !== profileId)
          .map(({ id, name }) => ({
            id: `profile:${id}`,
            label: name,
            icon: <ProfileBadge name={name} active={false} className="size-4 rounded text-[9px]" />,
            run: () => go(`/p/${id}`),
          }))}
      />
    </>
  )
}

export function Palette({ editing }: { editing: boolean }) {
  const { open, setOpen } = usePalette()
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent
        closeButton={false}
        className="top-[14dvh] block max-w-xl translate-y-0 overflow-hidden p-0"
      >
        <DialogTitle className="sr-only">搜索页面和操作</DialogTitle>
        <Command loop>
          <CommandInput placeholder="搜索页面、操作、策略组、节点…" autoFocus />
          <CommandList className="max-h-[56dvh]">
            <CommandEmpty>没有匹配的结果</CommandEmpty>
            <Entries editing={editing} />
          </CommandList>
        </Command>
      </DialogContent>
    </Dialog>
  )
}
