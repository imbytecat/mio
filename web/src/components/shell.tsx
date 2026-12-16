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
  InfoIcon,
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
import { useEffect, useState, type ReactNode } from 'react'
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
import { api, errorMessage } from '@/lib/api'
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
    label: '分流规则',
    icon: <ListTreeIcon />,
    keys: ['rules', 'rule-providers'],
  },
  { path: '/dns', label: 'DNS', icon: <GlobeIcon />, keys: ['dns'] },
  { path: '/general', label: '通用设置', icon: <SlidersHorizontalIcon /> },
  { path: '/yaml', label: 'YAML 编辑器', icon: <CodeIcon /> },
]

const DELIVERY_NAV: NavItem[] = [
  { path: '/links', label: '设备与订阅', icon: <LinkIcon /> },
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

function useNavigationProfile() {
  const active = useEditor((s) => s.profileId)
  const profiles = useQuery({ queryKey: ['profiles'], queryFn: api.profiles })
  const last = active ?? localStorage.getItem('mio-last-profile')
  return profiles.data?.find((p) => p.id === last) ?? profiles.data?.[0]
}

function ProfileSwitcher({ onNavigate }: { onNavigate?: () => void }) {
  const profiles = useQuery({ queryKey: ['profiles'], queryFn: api.profiles })
  const profile = useNavigationProfile()
  const current = profile?.id
  const name = profile?.name ?? ''
  const go = async (id: string) => {
    await flush()
    onNavigate?.()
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
        <DropdownMenuItem onSelect={() => navigate('/profiles')}>
          <LayersIcon />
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
  try {
    await api.logout()
    await queryClient.cancelQueries({ queryKey: ['session'] })
    queryClient.setQueryData(['session'], { setupRequired: false, authenticated: false })
  } catch (err) {
    toast.error('退出登录失败', { description: errorMessage(err) })
  }
}

function Sidebar({ onNavigate }: { onNavigate?: () => void }) {
  const profileId = useNavigationProfile()?.id
  const pathname = usePathname()
  const base = profileId ? `/p/${profileId}` : ''
  const openPalette = usePalette((s) => s.setOpen)
  return (
    <div className="flex h-full flex-col gap-3 overflow-y-auto px-3 py-3 [&>*]:shrink-0">
      <div className="flex h-8 items-center gap-2 px-1">
        <img src={logo} alt="" className="size-6" />
        <span className="text-[15px] font-semibold tracking-tight">Mio</span>
        <Tooltip content="命令面板" shortcut={`${modKey} K`}>
          <Button
            variant="ghost"
            size="icon-sm"
            className="ml-auto text-muted-foreground"
            aria-label="命令面板"
            onClick={() => {
              onNavigate?.()
              openPalette(true)
            }}
          >
            <CommandIcon />
          </Button>
        </Tooltip>
      </div>
      <div className="grid gap-0.5">
        <div className="px-2.5 pb-1 text-xs font-medium text-muted-foreground">全局资源</div>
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
      </div>
      <div className="grid gap-2 border-t pt-3">
        <div className="px-2.5 text-xs font-medium text-muted-foreground">当前配置</div>
        <ProfileSwitcher {...(onNavigate ? { onNavigate } : {})} />
      </div>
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
          <div className="mt-2 mb-1 px-2.5 text-[11px] font-medium tracking-wider text-muted-foreground/70">
            发布与分发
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
      <div className="mt-auto grid gap-0.5 border-t pt-2">
        <Link
          href="~/profiles"
          onClick={onNavigate}
          className={cn(navItem, pathname === '/profiles' && navActive)}
        >
          <LayersIcon />
          管理配置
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
          href="~/system"
          onClick={onNavigate}
          className={cn(navItem, pathname === '/system' && navActive)}
        >
          <InfoIcon />
          系统信息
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
              aria-label="退出登录"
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
        YAML 语法错误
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
          <DialogTitle>草稿版本冲突</DialogTitle>
          <DialogDescription>
            服务器上已有更新的草稿。可加载最新版本，或用当前修改覆盖服务器草稿。
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" onClick={() => resolveConflict('theirs')}>
            加载最新草稿
          </Button>
          <Button onClick={() => resolveConflict('mine')}>覆盖服务器草稿</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function TopBar({
  title,
  onMenu,
  editing,
}: {
  title: ReactNode
  onMenu: () => void
  editing: boolean
}) {
  const profileId = useEditor((s) => s.profileId)
  const path = usePathname()
  const overview = path === '/p/' + profileId || path === '/p/' + profileId + '/'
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
      {editing && profileId && (
        <>
          <div className="mr-1 hidden sm:block">
            <SaveState />
          </div>
          <div
            className={cn(
              'mr-1 flex items-center text-muted-foreground',
              !canUndo && !canRedo && 'max-sm:hidden',
            )}
          >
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
                className="max-sm:disabled:hidden"
                size="icon-sm"
                disabled={!canRedo}
                onClick={() => notify(redo(), '已重做')}
                aria-label="重做"
              >
                <Redo2Icon />
              </Button>
            </Tooltip>
          </div>
          <Tooltip content="测试分流规则" shortcut={`${modKey} J`}>
            <Button variant="outline" size="sm" aria-label="测试分流" onClick={() => openTester()}>
              <ScanSearchIcon />
              <span className="hidden lg:inline">测试</span>
            </Button>
          </Tooltip>
          {!overview && (
            <Tooltip content={dirty ? '发布当前草稿' : '查看已发布的版本'} shortcut={`${modKey} S`}>
              <Button
                size="sm"
                variant={dirty ? 'default' : 'outline'}
                onClick={() => (dirty ? openPublish(true) : navigate(`/p/${profileId}/history`))}
              >
                <RocketIcon />
                {dirty ? '发布' : `第 ${publishedNumber} 版`}
              </Button>
            </Tooltip>
          )}
        </>
      )}
    </header>
  )
}

function notify(label: string | null, verb: string) {
  if (label) toast(`${verb}：${label}`, { duration: 1500 })
}

export function Shell({
  title,
  children,
  editing = false,
}: {
  title?: ReactNode
  children: ReactNode
  editing?: boolean
}) {
  const [menu, setMenu] = useState(false)
  const profileId = useEditor((s) => s.profileId)
  const openTester = useTester((s) => s.show)
  const openPublish = usePublish((s) => s.setOpen)
  const dirty = useDirty()
  const setPalette = usePalette((s) => s.setOpen)
  useEffect(() => {
    if (!editing) {
      useTester.getState().hide()
      usePublish.getState().setOpen(false)
    }
  }, [editing])

  useHotkeys([
    { combo: 'mod+k', handler: () => setPalette(true), inInputs: true },
    ...(editing && profileId
      ? [
          { combo: 'mod+j', handler: () => profileId && openTester(), inInputs: true },
          {
            combo: 'mod+s',
            handler: () => (dirty ? openPublish(true) : navigate('/p/' + profileId + '/history')),
            inInputs: true,
          },
          { combo: 'mod+z', handler: () => notify(undo(), '已撤销') },
          { combo: 'mod+shift+z', handler: () => notify(redo(), '已重做') },
          { combo: 'mod+y', handler: () => notify(redo(), '已重做') },
        ]
      : []),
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
          <TopBar editing={editing} title={title} onMenu={() => setMenu(true)} />
          <main className="min-h-0 flex-1 overflow-y-auto">{children}</main>
        </div>
      </div>
      <Palette editing={editing} />
      {editing && profileId && (
        <>
          <Tester />
          <PublishDialog />
          <ConflictDialog />
        </>
      )}
    </div>
  )
}
