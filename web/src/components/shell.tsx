import { useQuery } from '@tanstack/react-query'
import {
  AlertTriangleIcon,
  BookMarkedIcon,
  CheckIcon,
  ChevronsUpDownIcon,
  CloudAlertIcon,
  CodeIcon,
  CommandIcon,
  GlobeIcon,
  HistoryIcon,
  LayersIcon,
  LayoutDashboardIcon,
  LibraryBigIcon,
  LinkIcon,
  ListTreeIcon,
  LogOutIcon,
  MenuIcon,
  MonitorIcon,
  MoonIcon,
  PlusIcon,
  Redo2Icon,
  RocketIcon,
  ScanSearchIcon,
  ScrollTextIcon,
  ServerIcon,
  SettingsIcon,
  SlidersHorizontalIcon,
  SunIcon,
  Undo2Icon,
  WaypointsIcon,
} from 'lucide-react'
import { Dialog as D } from 'radix-ui'
import { useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { Link } from 'wouter'
import { navigate, usePathname } from 'wouter/use-browser-location'

import logo from '@/assets/mio.svg'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Tooltip,
} from '@/components/ui/menu'
import { Spinner } from '@/components/ui/misc'
import { api } from '@/lib/api'
import { useHotkeys } from '@/lib/intent'
import { queryClient } from '@/lib/query'
import { cycleTheme, useTheme } from '@/lib/theme'
import type { Diagnostic, ProfileInfo } from '@/lib/types'
import { cn, modKey } from '@/lib/utils'
import {
  flush,
  redo,
  resolveConflict,
  undo,
  unloadProfile,
  useDiagnostics,
  useDirty,
  useEditor,
  useSyntaxError,
} from '@/store/editor'

import { Palette, usePalette } from './palette'
import { PublishDialog, usePublish } from './publish-dialog'
import { Tester, useTester } from './tester'

interface NavItem {
  path: string
  label: string
  icon: ReactNode
  /** Top-level keys whose diagnostics show on this item. */
  keys?: string[]
}

const PROFILE_NAV: NavItem[] = [
  { path: '', label: '概览', icon: <LayoutDashboardIcon /> },
  { path: '/proxies', label: '节点', icon: <ServerIcon />, keys: ['proxies', 'proxy-providers'] },
  { path: '/groups', label: '策略组', icon: <WaypointsIcon />, keys: ['proxy-groups'] },
  {
    path: '/rules',
    label: '规则',
    icon: <ListTreeIcon />,
    keys: ['rules', 'rule-providers'],
  },
  { path: '/dns', label: 'DNS', icon: <GlobeIcon />, keys: ['dns'] },
  { path: '/general', label: '通用', icon: <SlidersHorizontalIcon /> },
  { path: '/yaml', label: 'YAML', icon: <CodeIcon /> },
]

const DELIVERY_NAV: NavItem[] = [
  { path: '/links', label: '订阅链接', icon: <LinkIcon /> },
  { path: '/history', label: '历史版本', icon: <HistoryIcon /> },
]

const KNOWN_KEYS = new Set(PROFILE_NAV.flatMap((n) => n.keys ?? []))

function countFor(item: NavItem, diagnostics: Diagnostic[]): number {
  return diagnostics.filter((d) => {
    if (d.level !== 'error') return false
    const key = String(d.path[0] ?? '')
    if (item.keys) return item.keys.includes(key)
    return item.path === '/general' && key !== '' && !KNOWN_KEYS.has(key)
  }).length
}

const navItem =
  'flex h-8 items-center gap-2.5 rounded-md px-2.5 text-[13.5px] text-muted-foreground transition-colors hover:bg-black/[0.035] hover:text-foreground dark:hover:bg-white/[0.045] [&_svg]:size-4 [&_svg]:opacity-80'
const navActive =
  'bg-card font-medium text-foreground shadow-xs ring-1 ring-black/[0.05] hover:bg-card dark:bg-white/[0.07] dark:ring-white/[0.06] dark:hover:bg-white/[0.07] [&_svg]:opacity-100'

function NavLink({
  item,
  base,
  onNavigate,
}: {
  item: NavItem
  base: string
  onNavigate?: () => void
}) {
  const pathname = usePathname()
  const href = base + item.path
  const active =
    item.path === '' ? pathname === base || pathname === `${base}/` : pathname.startsWith(href)
  const diagnostics = useDiagnostics()
  const errors = countFor(item, diagnostics)
  return (
    <Link href={`~${href}`} onClick={onNavigate} className={cn(navItem, active && navActive)}>
      {item.icon}
      <span className="flex-1 truncate">{item.label}</span>
      {errors > 0 && (
        <span className="tone tone-red rounded-full px-1.5 text-[11px] leading-4 font-semibold tabular">
          {errors}
        </span>
      )}
    </Link>
  )
}

/** A profile's initial, filled for the profile being edited. */
function ProfileBadge({ name, active }: { name: string; active: boolean }) {
  return (
    <span
      className={cn(
        'flex size-6 shrink-0 items-center justify-center rounded-md text-[11px] font-semibold',
        active ? 'bg-primary text-primary-foreground' : 'bg-muted text-muted-foreground',
      )}
    >
      {name.trim().slice(0, 1).toUpperCase() || '·'}
    </span>
  )
}

/** What devices get of a profile. */
function PublishState({ profile }: { profile: ProfileInfo }) {
  if (!profile.published) return <>未发布</>
  return (
    <>
      第 {profile.published.number} 版
      {profile.dirty && <span className="text-warning"> · 有未发布的修改</span>}
    </>
  )
}

function ProfileSwitcher() {
  const profiles = useQuery({ queryKey: ['profiles'], queryFn: api.profiles })
  const current = useEditor((s) => s.profileId)
  const name = useEditor((s) => s.name)
  const go = async (id: string) => {
    await flush()
    navigate(`/p/${id}`)
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          className="flex h-10 w-full items-center gap-2.5 rounded-lg bg-card px-2 text-left text-sm shadow-xs ring-1 ring-black/[0.06] outline-none hover:bg-card/80 focus-visible:ring-2 focus-visible:ring-ring/40 dark:bg-white/[0.05] dark:ring-white/[0.08]"
        >
          {current ? (
            <ProfileBadge name={name} active />
          ) : (
            <span className="flex size-6 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground">
              <LayersIcon className="size-3.5" />
            </span>
          )}
          <span className="min-w-0 flex-1 truncate font-medium">{current ? name : '选择配置'}</span>
          <ChevronsUpDownIcon className="size-3.5 shrink-0 text-muted-foreground" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-64">
        <DropdownMenuLabel>配置</DropdownMenuLabel>
        <DropdownMenuRadioGroup value={current ?? ''} onValueChange={(id) => void go(id)}>
          {profiles.data?.map((p) => (
            <DropdownMenuRadioItem key={p.id} value={p.id} className="gap-2.5">
              <ProfileBadge name={p.name} active={p.id === current} />
              <span className="grid min-w-0 flex-1">
                <span className={cn('truncate', p.id === current && 'font-medium')}>{p.name}</span>
                <span className="truncate text-xs text-muted-foreground">
                  <PublishState profile={p} />
                </span>
              </span>
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={() => navigate('/new')}>
          <PlusIcon />
          新建配置
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => navigate('/settings')}>
          <SettingsIcon />
          管理配置
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function ThemeIcon() {
  const theme = useTheme((s) => s.theme)
  return theme === 'dark' ? <MoonIcon /> : theme === 'light' ? <SunIcon /> : <MonitorIcon />
}

async function logout() {
  await flush()
  await api.logout().catch(() => {})
  unloadProfile()
  queryClient.removeQueries({ predicate: (q) => q.queryKey[0] !== 'session' })
  queryClient.setQueryData(['session'], { setupRequired: false, authenticated: false })
}

function Sidebar({ onNavigate }: { onNavigate?: () => void }) {
  const profileId = useEditor((s) => s.profileId)
  const pathname = usePathname()
  const base = profileId ? `/p/${profileId}` : ''
  const openPalette = usePalette((s) => s.setOpen)
  return (
    <div className="flex h-full flex-col gap-4 px-3 py-3">
      <div className="flex h-8 items-center gap-2 px-1">
        <img src={logo} alt="" className="size-6" />
        <span className="text-[15px] font-semibold tracking-tight">Mio</span>
        <Tooltip content="命令面板" shortcut={`${modKey} K`}>
          <Button
            variant="ghost"
            size="icon-sm"
            className="ml-auto text-muted-foreground"
            onClick={() => openPalette(true)}
          >
            <CommandIcon />
          </Button>
        </Tooltip>
      </div>
      <ProfileSwitcher />
      {profileId && (
        <nav className="grid gap-0.5">
          {PROFILE_NAV.map((item) => (
            <NavLink
              key={item.path}
              item={item}
              base={base}
              {...(onNavigate ? { onNavigate } : {})}
            />
          ))}
          <div className="mt-4 mb-1 px-2.5 text-[11px] font-medium tracking-wider text-muted-foreground/70">
            分发
          </div>
          {DELIVERY_NAV.map((item) => (
            <NavLink
              key={item.path}
              item={item}
              base={base}
              {...(onNavigate ? { onNavigate } : {})}
            />
          ))}
        </nav>
      )}
      <div className="mt-auto grid gap-0.5">
        <Link
          href="~/sources"
          onClick={onNavigate}
          className={cn(navItem, pathname.startsWith('/sources') && navActive)}
        >
          <LibraryBigIcon />
          节点库
        </Link>
        <Link
          href="~/rulesets"
          onClick={onNavigate}
          className={cn(navItem, pathname.startsWith('/rulesets') && navActive)}
        >
          <BookMarkedIcon />
          规则库
        </Link>
        <Link
          href="~/logs"
          onClick={onNavigate}
          className={cn(navItem, pathname.startsWith('/logs') && navActive)}
        >
          <ScrollTextIcon />
          日志
        </Link>
        <Link
          href="~/settings"
          onClick={onNavigate}
          className={cn(navItem, pathname.startsWith('/settings') && navActive)}
        >
          <SettingsIcon />
          系统设置
        </Link>
        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={() => {
              const t = cycleTheme()
              toast(t === 'system' ? '跟随系统外观' : t === 'dark' ? '深色外观' : '浅色外观')
            }}
            className={cn(navItem, 'flex-1')}
          >
            <ThemeIcon />
            外观
          </button>
          <Tooltip content="退出登录">
            <Button
              variant="ghost"
              size="icon-sm"
              className="text-muted-foreground"
              onClick={() => void logout()}
            >
              <LogOutIcon />
            </Button>
          </Tooltip>
        </div>
      </div>
    </div>
  )
}

function SaveState() {
  const status = useEditor((s) => s.status)
  const error = useEditor((s) => s.saveError)
  const pending = useEditor((s) => s.text !== s.saved)
  const syntax = useSyntaxError()
  const profileId = useEditor((s) => s.profileId)
  if (syntax) {
    return (
      <Link
        href={`~/p/${profileId}/yaml`}
        className="flex items-center gap-1.5 rounded-md px-2 py-1 text-xs font-medium text-warning hover:bg-warning/10"
      >
        <AlertTriangleIcon className="size-3.5" />
        YAML 有语法错误
      </Link>
    )
  }
  if (status === 'error') {
    return (
      <Tooltip content={error}>
        <span className="flex items-center gap-1.5 text-xs font-medium text-destructive">
          <CloudAlertIcon className="size-3.5" />
          保存失败，正在重试
        </span>
      </Tooltip>
    )
  }
  if (status === 'saving' || pending) {
    return (
      <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
        <Spinner className="size-3.5" />
        保存中
      </span>
    )
  }
  return (
    <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
      <CheckIcon className="size-3.5" />
      草稿已保存
    </span>
  )
}

function ConflictDialog() {
  const conflict = useEditor((s) => s.conflict)
  return (
    <Dialog open={conflict !== null}>
      <DialogContent
        closeButton={false}
        onEscapeKeyDown={(e) => e.preventDefault()}
        onPointerDownOutside={(e) => e.preventDefault()}
      >
        <DialogHeader>
          <DialogTitle>这份配置在别处被修改了</DialogTitle>
          <DialogDescription>
            另一个浏览器窗口保存了新的草稿。你可以保留这里的修改并覆盖它，或者载入那边的内容（之后仍可用撤销找回这里的修改）。
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" onClick={() => resolveConflict('theirs')}>
            载入那边的内容
          </Button>
          <Button onClick={() => resolveConflict('mine')}>保留我的修改</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function TopBar({ title, onMenu }: { title: ReactNode; onMenu: () => void }) {
  const profileId = useEditor((s) => s.profileId)
  const canUndo = useEditor((s) => s.past.length > 0)
  const canRedo = useEditor((s) => s.future.length > 0)
  const dirty = useDirty()
  const publishedNumber = useEditor((s) => s.publishedNumber)
  const openTester = useTester((s) => s.show)
  const openPublish = usePublish((s) => s.setOpen)
  return (
    <header className="z-20 flex h-12 shrink-0 items-center gap-1.5 border-b px-3 md:px-4">
      <Button
        variant="ghost"
        size="icon-sm"
        className="md:hidden"
        onClick={onMenu}
        aria-label="菜单"
      >
        <MenuIcon />
      </Button>
      <div className="min-w-0 flex-1 truncate text-[13.5px] font-medium">{title}</div>
      {profileId && (
        <>
          <div className="mr-1 hidden sm:block">
            <SaveState />
          </div>
          <div className="mr-1 flex items-center text-muted-foreground">
            <Tooltip content="撤销" shortcut={`${modKey} Z`}>
              <Button
                variant="ghost"
                size="icon-sm"
                disabled={!canUndo}
                onClick={() => notify(undo(), '已撤销')}
                aria-label="撤销"
              >
                <Undo2Icon />
              </Button>
            </Tooltip>
            <Tooltip content="重做" shortcut={`${modKey} ⇧ Z`}>
              <Button
                variant="ghost"
                size="icon-sm"
                disabled={!canRedo}
                onClick={() => notify(redo(), '已重做')}
                aria-label="重做"
              >
                <Redo2Icon />
              </Button>
            </Tooltip>
          </div>
          <Tooltip content="测试一个域名会走哪条规则" shortcut={`${modKey} J`}>
            <Button variant="outline" size="sm" onClick={() => openTester()}>
              <ScanSearchIcon />
              <span className="hidden lg:inline">测试</span>
            </Button>
          </Tooltip>
          <Tooltip
            content={dirty ? '把草稿发布给设备' : '设备已在使用当前内容'}
            shortcut={`${modKey} S`}
          >
            <Button
              size="sm"
              variant={dirty ? 'default' : 'outline'}
              onClick={() => openPublish(true)}
            >
              <RocketIcon />
              {dirty ? '发布' : `第 ${publishedNumber} 版`}
            </Button>
          </Tooltip>
        </>
      )}
    </header>
  )
}

function notify(label: string | null, verb: string) {
  if (label) toast(`${verb}：${label}`, { duration: 1500 })
}

export function Shell({ title, children }: { title?: ReactNode; children: ReactNode }) {
  const [menu, setMenu] = useState(false)
  const profileId = useEditor((s) => s.profileId)
  const openTester = useTester((s) => s.show)
  const openPublish = usePublish((s) => s.setOpen)
  const setPalette = usePalette((s) => s.setOpen)

  useHotkeys([
    { combo: 'mod+k', handler: () => setPalette(true), inInputs: true },
    { combo: 'mod+j', handler: () => profileId && openTester(), inInputs: true },
    { combo: 'mod+s', handler: () => profileId && openPublish(true), inInputs: true },
    { combo: 'mod+z', handler: () => notify(undo(), '已撤销') },
    { combo: 'mod+shift+z', handler: () => notify(redo(), '已重做') },
    { combo: 'mod+y', handler: () => notify(redo(), '已重做') },
  ])

  return (
    <div className="flex h-full bg-app">
      <aside className="hidden w-60 shrink-0 md:block">
        <Sidebar />
      </aside>
      <D.Root open={menu} onOpenChange={setMenu}>
        <D.Portal>
          <D.Overlay className="fixed inset-0 z-40 bg-black/30 md:hidden" />
          <D.Content className="fixed inset-y-0 left-0 z-50 w-64 bg-app shadow-popover md:hidden">
            <D.Title className="sr-only">菜单</D.Title>
            <D.Description className="sr-only">导航</D.Description>
            <Sidebar onNavigate={() => setMenu(false)} />
          </D.Content>
        </D.Portal>
      </D.Root>
      <div className="flex min-w-0 flex-1 flex-col md:py-2 md:pr-2">
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden bg-background md:rounded-xl md:shadow-panel">
          <TopBar title={title} onMenu={() => setMenu(true)} />
          <main className="min-h-0 flex-1 overflow-y-auto">{children}</main>
        </div>
      </div>
      <Palette />
      {profileId && (
        <>
          <Tester />
          <PublishDialog />
          <ConflictDialog />
        </>
      )}
    </div>
  )
}
