import { usePrefetchQuery, useQuery } from '@tanstack/react-query'
import {
  AlertTriangleIcon,
  CheckIcon,
  ChevronsUpDownIcon,
  CloudAlertIcon,
  LayersIcon,
  LogOutIcon,
  MenuIcon,
  PlusIcon,
  Redo2Icon,
  RocketIcon,
  ScanSearchIcon,
  SearchIcon,
  Undo2Icon,
} from 'lucide-react'
import { Dialog as D } from 'radix-ui'
import { useEffect, useState, type ComponentProps, type ReactNode } from 'react'
import { toast } from 'sonner'
import { Link } from 'wouter'
import { navigate, usePathname } from 'wouter/use-browser-location'

import logo from '@/assets/mio.svg'
import { Button } from '@/components/ui/button'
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
import { Dot, Spinner } from '@/components/ui/misc'
import { confirmDiscard } from '@/components/unsaved'
import { api, errorMessage } from '@/lib/api'
import { useHotkeys } from '@/lib/keys'
import { alertOf, type Cache } from '@/lib/library'
import {
  addressOf,
  ADVANCED_PAGES,
  LIBRARY_PAGES,
  MANAGE_PAGE,
  pageAt,
  PROFILE_PAGES,
  RULE_SETS_PAGE,
  SETTINGS_PAGE,
  SOURCES_PAGE,
  type Page,
} from '@/lib/pages'
import { queries } from '@/lib/query'
import type { ProfileInfo } from '@/lib/types'
import { useDebounced } from '@/lib/use-debounced'
import { useMedia } from '@/lib/use-media'
import { useTitle } from '@/lib/use-title'
import { cn, modKey } from '@/lib/utils'
import {
  flush,
  redo,
  undo,
  unloadProfile,
  useDiagnostics,
  useDirty,
  useEditor,
  useSyntaxError,
} from '@/store/editor'

import { DraftDialogs } from './draft-dialogs'
import { Palette, usePalette } from './palette'
import { goTo, levelOf, ProblemCount, useProblems } from './problems'
import { useCurrentProfile } from './profiles/current'
import { ProfileBadge } from './profiles/profile-badge'
import { openPublish, PublishDialog, usePublish } from './publish-dialog'
import { Tester, useTester } from './tester'

const navItem =
  'flex h-8 items-center gap-2.5 rounded-md px-2.5 text-[13.5px] text-muted-foreground transition-colors hover:bg-black/[0.035] hover:text-foreground dark:hover:bg-white/[0.045] [&_svg]:size-4 [&_svg]:opacity-80'
const navActive =
  'bg-card font-medium text-foreground shadow-xs ring-1 ring-black/[0.05] hover:bg-card dark:bg-white/[0.07] dark:ring-white/[0.06] dark:hover:bg-white/[0.07] [&_svg]:opacity-100'

function NavLinks({
  pages,
  base = '',
  alerts,
  onNavigate,
  className,
}: {
  pages: Page[]
  /** The address of the profile they are about. */
  base?: string
  /** What there is to look after on some of them. */
  alerts?: Map<Page, Cache | undefined>
  onNavigate: (() => void) | undefined
  className?: string
}) {
  const pathname = usePathname()
  const errors = useDiagnostics().filter((d) => d.level === 'error')
  const inside = pathname === base || pathname.startsWith(`${base}/`)
  const at = inside ? (pathname.slice(base.length).split('/')[1] ?? '') : null
  return pages.map((page) => {
    const wrong = errors.filter((d) => pageAt(addressOf(d.path)) === page).length
    const active = page.path === at
    const alert = alerts?.get(page)
    return (
      <Link
        key={page.path}
        href={`~${base}${page.path && '/'}${page.path}`}
        onClick={onNavigate}
        aria-current={active ? 'page' : undefined}
        className={cn(navItem, active && navActive, className)}
      >
        <page.icon />
        <span className="flex-1 truncate">{page.label}</span>
        {wrong > 0 && (
          <span className="tone tone-red rounded-full px-1.5 text-[11px] leading-4 font-semibold tabular-nums">
            {wrong}
          </span>
        )}
        {alert && <Dot {...alert} className="mr-1" />}
      </Link>
    )
  })
}

function NavGroup({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-1 gap-0.5">
      <h2 className="px-2.5 pb-1 text-[11px] font-medium text-muted-foreground">{title}</h2>
      {children}
    </div>
  )
}

/** What could not be updated in the libraries, which goes on with what it has meanwhile. */
function useAlerts(): Map<Page, Cache | undefined> {
  const refetchInterval = 60_000
  const sources = useQuery({ ...queries.sources, refetchInterval }).data
  const ruleSets = useQuery({ ...queries.ruleSets, refetchInterval }).data
  return new Map([
    [SOURCES_PAGE, alertOf(sources?.filter((src) => !src.disabled) ?? [])],
    [RULE_SETS_PAGE, alertOf(ruleSets ?? [])],
  ])
}

/** What devices get of a profile. */
function PublishState({ profile: { id, published, dirty } }: { profile: ProfileInfo }) {
  const problems = useProblems(id)
  if (!published) return <>未发布</>
  return (
    <>
      第 {published.number} 版
      {problems?.length ? (
        <>
          {' · '}
          <ProblemCount problems={problems} />
        </>
      ) : (
        dirty && <span className="text-warning"> · 有未发布的修改</span>
      )}
    </>
  )
}

function ProfileSwitcher({ onNavigate }: { onNavigate: (() => void) | undefined }) {
  const profiles = useQuery(queries.profiles)
  const problems = Object.values(useQuery(queries.problems).data ?? {}).flat()
  const failing = levelOf(problems) === 'error'
  const profile = useCurrentProfile()
  const go = (id: string) => {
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
          {profile ? (
            <ProfileBadge name={profile.name} active />
          ) : (
            <span className="flex size-6 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground">
              <LayersIcon className="size-3.5" />
            </span>
          )}
          <span className="min-w-0 flex-1 truncate font-medium">{profile?.name ?? '选择配置'}</span>
          {problems.length > 0 && (
            <span
              role="img"
              aria-label={`已发布的配置有${failing ? '错误' : '警告'}`}
              className="flex"
            >
              <Dot tone={failing ? 'red' : 'amber'} />
            </span>
          )}
          <ChevronsUpDownIcon className="size-3.5 shrink-0 text-muted-foreground" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-64">
        <DropdownMenuLabel>配置</DropdownMenuLabel>
        <DropdownMenuRadioGroup value={profile?.id ?? ''} onValueChange={go}>
          {profiles.data?.map((p) => (
            <DropdownMenuRadioItem key={p.id} value={p.id} className="gap-2.5">
              <ProfileBadge name={p.name} active={p === profile} />
              <span className="grid min-w-0 flex-1">
                <span className={cn('truncate', p === profile && 'font-medium')}>{p.name}</span>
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
        <DropdownMenuItem onSelect={() => navigate(`/${MANAGE_PAGE.path}`)}>
          <MANAGE_PAGE.icon />
          {MANAGE_PAGE.label}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

async function logout() {
  if (!(await flush()) && !(await confirmDiscard('退出登录'))) return
  try {
    await api.logout()
    unloadProfile()
    // Nothing of what was shown stays in the tab.
    location.reload()
  } catch (err) {
    toast.error('退出登录失败', { description: errorMessage(err) })
  }
}

function Sidebar({ onNavigate }: { onNavigate?: () => void }) {
  const profile = useCurrentProfile()
  const base = `/p/${profile?.id}`
  const alerts = useAlerts()
  const openPalette = usePalette((s) => s.setOpen)
  return (
    <div className="flex h-full flex-col py-3">
      <div className="mx-3 mb-2 flex h-8 shrink-0 items-center gap-2 px-1">
        <img src={logo} alt="" className="size-6" />
        <span className="text-[15px] font-semibold tracking-tight">Mio</span>
        <Tooltip content="搜索页面和操作" shortcut={`${modKey} K`}>
          <Button
            variant="ghost"
            size="icon-sm"
            className="ml-auto text-muted-foreground"
            aria-label="搜索页面和操作"
            onClick={() => {
              onNavigate?.()
              openPalette(true)
            }}
          >
            <SearchIcon />
          </Button>
        </Tooltip>
      </div>
      <nav
        className="grid min-h-0 flex-1 grid-cols-1 content-start gap-3 overflow-y-auto px-3 py-1"
        aria-label="页面"
      >
        <div className="grid grid-cols-1 gap-2">
          <ProfileSwitcher onNavigate={onNavigate} />
          {profile && (
            <div className="grid grid-cols-1 gap-0.5">
              <NavLinks pages={PROFILE_PAGES} base={base} onNavigate={onNavigate} />
            </div>
          )}
        </div>
        {profile && (
          <NavGroup title="高级">
            <NavLinks pages={ADVANCED_PAGES} base={base} onNavigate={onNavigate} />
          </NavGroup>
        )}
        <NavGroup title="所有配置共用">
          <NavLinks pages={LIBRARY_PAGES} alerts={alerts} onNavigate={onNavigate} />
        </NavGroup>
      </nav>
      <div className="mx-3 flex shrink-0 items-center gap-1 border-t pt-2">
        <NavLinks pages={[SETTINGS_PAGE]} onNavigate={onNavigate} className="min-w-0 flex-1" />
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
  )
}

/** What is in the way of the draft, as an icon only where there is little room. */
function Trouble({
  icon,
  className,
  children,
  ...props
}: { icon: ReactNode } & ComponentProps<'button'>) {
  return (
    <button
      type="button"
      className={cn(
        'mr-1 flex h-7 shrink-0 items-center gap-1.5 rounded-md px-2 text-xs font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring/40 [&_svg]:size-4 sm:[&_svg]:size-3.5',
        className,
      )}
      {...props}
    >
      {icon}
      <span className="max-sm:sr-only">{children}</span>
    </button>
  )
}

function SaveState() {
  const status = useEditor((s) => s.status)
  const error = useEditor((s) => s.saveError)
  const busy = useEditor((s) => s.status === 'saving' || s.text !== s.saved)
  // Most of it is done before one could read that it is under way.
  const long = useDebounced(busy, 300)
  const dirty = useDirty()
  const syntax = useSyntaxError()
  if (syntax)
    return (
      <Trouble
        icon={<AlertTriangleIcon />}
        className="text-warning hover:bg-warning/10"
        onClick={() => goTo(syntax)}
      >
        YAML 语法错误
      </Trouble>
    )
  if (status === 'error')
    return (
      <Tooltip content={error}>
        <Trouble
          icon={<CloudAlertIcon />}
          className="text-destructive hover:bg-destructive/10"
          // Without a pointer there is no tooltip.
          onClick={() => toast.error('保存失败，正在重试', { id: 'save', description: error })}
        >
          保存失败，正在重试
        </Trouble>
      </Tooltip>
    )
  // A dialog asks what to do then.
  if (status === 'gone') return null
  return (
    <span className="mr-1 flex items-center gap-1.5 text-xs text-muted-foreground max-sm:hidden [&_svg]:size-3.5">
      {busy && long ? (
        <>
          <Spinner />
          保存中
        </>
      ) : (
        <>
          <CheckIcon />
          {dirty ? '已保存，未发布' : '已发布'}
        </>
      )}
    </span>
  )
}

/** The navigation on a phone, which has no room for it beside the page. */
function PhoneMenu() {
  const [open, setOpen] = useState(false)
  // Turned sideways, the screen may have room for it.
  const wide = useMedia('(min-width: 768px)')
  if (open && wide) setOpen(false)
  return (
    <D.Root open={open} onOpenChange={setOpen}>
      <D.Trigger asChild>
        <Button variant="ghost" size="icon-sm" className="md:hidden" aria-label="菜单">
          <MenuIcon />
        </Button>
      </D.Trigger>
      <D.Portal>
        <D.Overlay className="fixed inset-0 z-40 bg-black/30 md:hidden" />
        <D.Content
          className="fixed inset-y-0 left-0 z-50 w-64 bg-app shadow-popover outline-none md:hidden"
          // The first button would show its tooltip.
          onOpenAutoFocus={(e) => {
            e.preventDefault()
            if (e.currentTarget instanceof HTMLElement) e.currentTarget.focus()
          }}
        >
          <D.Title className="sr-only">菜单</D.Title>
          <D.Description className="sr-only">导航</D.Description>
          <Sidebar onNavigate={() => setOpen(false)} />
        </D.Content>
      </D.Portal>
    </D.Root>
  )
}

function TopBar({
  page,
  profile,
  editing,
}: Pick<ShellProps, 'page' | 'profile'> & { editing: boolean }) {
  const profileId = useEditor((s) => s.profileId)
  const path = usePathname()
  const overview = path === '/p/' + profileId || path === '/p/' + profileId + '/'
  const canUndo = useEditor((s) => s.past.length > 0)
  const canRedo = useEditor((s) => s.future.length > 0)
  const dirty = useDirty()
  const openTester = useTester((s) => s.show)
  return (
    <header className="z-20 flex h-12 shrink-0 items-center gap-1.5 border-b px-3 md:px-4">
      <PhoneMenu />
      <div className="flex min-w-0 flex-1 items-center gap-1.5 text-[13.5px] font-medium">
        {profile && (
          <>
            <span className="truncate text-muted-foreground">{profile}</span>
            <span aria-hidden className="text-muted-foreground/50">
              /
            </span>
          </>
        )}
        <h1 className="shrink-0">{page}</h1>
      </div>
      {editing && profileId && (
        <>
          <SaveState />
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
                onClick={undo}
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
                onClick={redo}
                aria-label="重做"
              >
                <Redo2Icon />
              </Button>
            </Tooltip>
          </div>
          <Tooltip content="测试分流" shortcut={`${modKey} J`}>
            <Button variant="outline" size="sm" aria-label="测试分流" onClick={() => openTester()}>
              <ScanSearchIcon />
              <span className="hidden lg:inline">测试</span>
            </Button>
          </Tooltip>
          {dirty && !overview && (
            <Tooltip content="发布后设备将获取当前内容" shortcut={`${modKey} S`}>
              <Button size="sm" onClick={openPublish}>
                <RocketIcon />
                发布
              </Button>
            </Tooltip>
          )}
        </>
      )}
    </header>
  )
}

interface ShellProps {
  /** What the page is called. */
  page?: string | undefined
  /** The name of the profile it is about. */
  profile?: string | undefined
  /** What to know before anything on the page. */
  notice?: ReactNode
  children: ReactNode
  editing?: boolean
}

export function Shell({ page, profile, notice, children, editing = false }: ShellProps) {
  useTitle(page, profile)
  // Filters would first show the expressions of these, and then their names.
  usePrefetchQuery(queries.regions)
  const profileId = useEditor((s) => s.profileId)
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
          { combo: 'mod+j', handler: () => useTester.getState().show(), inInputs: true },
          { combo: 'mod+s', handler: openPublish, inInputs: true },
          { combo: 'mod+z', handler: undo },
          { combo: 'mod+shift+z', handler: redo },
          { combo: 'mod+y', handler: redo },
        ]
      : []),
  ])

  return (
    <div className="flex h-full bg-app">
      <a
        href="#content"
        className="sr-only focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:z-50 focus:rounded-md focus:bg-primary focus:px-3 focus:py-2 focus:text-sm focus:font-medium focus:text-primary-foreground"
      >
        跳到内容
      </a>
      <aside aria-label="导航" className="hidden w-60 shrink-0 md:block">
        <Sidebar />
      </aside>
      <div className="flex min-w-0 flex-1 flex-col md:py-2 md:pr-2">
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden bg-background md:rounded-xl md:shadow-panel">
          <TopBar page={page} profile={profile} editing={editing} />
          {notice}
          <main id="content" className="min-h-0 flex-1 overflow-y-auto">
            {children}
          </main>
        </div>
      </div>
      <Palette editing={editing} />
      {editing && profileId && (
        <>
          <Tester />
          <PublishDialog />
          <DraftDialogs />
        </>
      )}
    </div>
  )
}
