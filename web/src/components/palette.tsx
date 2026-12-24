import { useQuery } from '@tanstack/react-query'
import {
  FileTextIcon,
  ListPlusIcon,
  MoonIcon,
  PlusIcon,
  Redo2Icon,
  RocketIcon,
  ScanSearchIcon,
  ServerIcon,
  Undo2Icon,
  WaypointsIcon,
} from 'lucide-react'
import type { ReactNode } from 'react'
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
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { Kbd } from '@/components/ui/input'
import { request, type Intent } from '@/lib/intent'
import { GLOBAL_PAGES, PAGES, type Page } from '@/lib/pages'
import { queries } from '@/lib/query'
import { cycleTheme } from '@/lib/theme'
import { modKey } from '@/lib/utils'
import { namedItems } from '@/lib/yaml'
import { redo, undo, useDoc, useEditor } from '@/store/editor'

import { usePublish } from './publish-dialog'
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

function go(path: string, intent?: Intent) {
  navigate(path)
  if (intent) request(intent)
}

const pageEntries = (pages: Page[], base = ''): Entry[] =>
  pages.map(({ path, label, icon: Icon, keywords = [] }) => ({
    id: `page:${path || 'overview'}`,
    label,
    icon: <Icon />,
    keywords,
    run: () => go(path ? `${base}/${path}` : base),
  }))

const EDITING: Entry[] = [
  {
    id: 'publish',
    label: '发布',
    icon: <RocketIcon />,
    shortcut: `${modKey} S`,
    run: () => usePublish.getState().setOpen(true),
  },
  {
    id: 'test',
    label: '测试分流',
    icon: <ScanSearchIcon />,
    shortcut: `${modKey} J`,
    run: () => useTester.getState().show(),
  },
  { id: 'undo', label: '撤销', icon: <Undo2Icon />, shortcut: `${modKey} Z`, run: undo },
  { id: 'redo', label: '重做', icon: <Redo2Icon />, shortcut: `${modKey} ⇧ Z`, run: redo },
]

function Entries({ editing }: { editing: boolean }) {
  const profileId = useEditor((s) => s.profileId)
  const doc = useDoc()
  const profiles = useQuery(queries.profiles).data ?? []
  const library = useQuery(queries.sources).data
  const ruleSets = useQuery(queries.ruleSets).data ?? []
  const base = `/p/${profileId}`

  const actions: Entry[] = [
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
  ]
  const contents: Entry[] = [
    ...namedItems(doc, 'proxy-groups').map(({ name }) => ({
      id: `group:${name}`,
      label: name,
      hint: '策略组',
      icon: <WaypointsIcon />,
      run: () => go(`${base}/groups`, { kind: 'group', name }),
    })),
    ...providersOf(doc).map((p) => ({
      id: `provider:${p.name}`,
      label: p.name,
      hint: kindOf(p, library) === 'nodes' ? '自建节点' : '订阅',
      icon: <ServerIcon />,
      run: () => go(`${base}/proxies`, { kind: 'proxy-provider', name: p.name }),
    })),
  ]
  return (
    <>
      {profileId && <Group heading="页面" entries={pageEntries(PAGES, base)} />}
      <Group
        heading="操作"
        entries={[
          ...(editing && profileId ? [...EDITING, ...actions] : []),
          { id: 'new', label: '新建配置', icon: <PlusIcon />, run: () => go('/new') },
          {
            id: 'theme',
            label: '切换外观',
            icon: <MoonIcon />,
            keywords: ['theme', 'dark'],
            run: cycleTheme,
          },
        ]}
      />
      <Group heading="全局" entries={pageEntries(GLOBAL_PAGES)} />
      <CommandSeparator />
      {profileId && <Group heading="当前配置" entries={contents} />}
      <Group
        heading="规则库"
        entries={ruleSets.map(({ id, name }) => ({
          id: `ruleset:${id}`,
          label: name,
          hint: '规则集',
          icon: <FileTextIcon />,
          run: () => go('/rulesets', { kind: 'ruleset', id }),
        }))}
      />
      <Group
        heading="切换配置"
        entries={profiles
          .filter((p) => p.id !== profileId)
          .map(({ id, name }) => ({
            id: `profile:${id}`,
            label: name,
            icon: <FileTextIcon />,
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
        <DialogTitle className="sr-only">命令面板</DialogTitle>
        <DialogDescription className="sr-only">搜索页面、操作或配置项</DialogDescription>
        <Command loop>
          <CommandInput placeholder="搜索页面、操作、策略组、订阅…" autoFocus />
          <CommandList className="max-h-[56dvh]">
            <CommandEmpty>没有找到</CommandEmpty>
            <Entries editing={editing} />
          </CommandList>
        </Command>
      </DialogContent>
    </Dialog>
  )
}
