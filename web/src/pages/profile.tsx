import { Code } from '@connectrpc/connect'
import { useQuery } from '@tanstack/react-query'
import { lazy, Suspense, useEffect, type ReactNode } from 'react'
import { Redirect, Route, Switch } from 'wouter'
import { usePathname } from 'wouter/use-browser-location'

import { Shell } from '@/components/shell'
import { Empty, Spinner } from '@/components/ui/misc'
import { api, isCode, errorMessage } from '@/lib/api'
import { flush, loadProfile, useEditor } from '@/store/editor'

import { GroupsPage } from './groups'
import { OverviewPage } from './overview'
import { ProxiesPage } from './proxies'
import { RulesPage } from './rules'

const YamlPage = lazy(() => import('./yaml').then((m) => ({ default: m.YamlPage })))
const DnsPage = lazy(() => import('./dns').then((m) => ({ default: m.DnsPage })))
const GeneralPage = lazy(() => import('./general').then((m) => ({ default: m.GeneralPage })))
const LinksPage = lazy(() => import('./links').then((m) => ({ default: m.LinksPage })))
const HistoryPage = lazy(() => import('./history').then((m) => ({ default: m.HistoryPage })))

const TITLES: Record<string, string> = {
  '': '概览',
  proxies: '节点',
  groups: '策略组',
  rules: '分流规则',
  dns: 'DNS',
  general: '通用设置',
  yaml: 'YAML 编辑器',
  links: '设备与订阅',
  history: '历史版本',
}

function Loading() {
  return (
    <div className="flex h-full items-center justify-center">
      <Spinner />
    </div>
  )
}

export function ProfileRoutes({ id }: { id: string }) {
  const profile = useQuery({
    queryKey: ['profile', id],
    queryFn: () => api.profile(id),
    gcTime: 0,
    staleTime: 0,
  })
  const loaded = useEditor((s) => s.profileId === id)
  const name = useEditor((s) => s.name)
  const pathname = usePathname()

  useEffect(() => {
    const p = profile.data
    if (!p || useEditor.getState().profileId === p.id) return
    let cancelled = false
    // Save what is pending for the profile we are leaving first.
    void flush().then(() => {
      if (!cancelled) loadProfile(p)
    })
    localStorage.setItem('mio-last-profile', p.id)
    return () => {
      cancelled = true
    }
  }, [profile.data])

  const section = pathname.slice(`/p/${id}`.length).split('/')[1] ?? ''
  const title: ReactNode = loaded ? (
    <span className="flex items-center gap-1.5">
      <span className="truncate text-muted-foreground">{name}</span>
      <span className="text-muted-foreground/50">/</span>
      <span>{TITLES[section] ?? ''}</span>
    </span>
  ) : null

  if (profile.isError) {
    if (isCode(profile.error, Code.NotFound)) {
      localStorage.removeItem('mio-last-profile')
      return <Redirect to="~/" replace />
    }
    return (
      <Shell>
        <Empty title="无法加载配置">{errorMessage(profile.error)}</Empty>
      </Shell>
    )
  }

  return (
    <Shell title={title} editing={loaded}>
      {!loaded ? (
        <Loading />
      ) : (
        <Suspense fallback={<Loading />}>
          <Switch>
            <Route path="/" component={OverviewPage} />
            <Route path="/proxies" component={ProxiesPage} />
            <Route path="/groups" component={GroupsPage} />
            <Route path="/rules" component={RulesPage} />
            <Route path="/dns" component={DnsPage} />
            <Route path="/general" component={GeneralPage} />
            <Route path="/yaml" component={YamlPage} />
            <Route path="/links" component={LinksPage} />
            <Route path="/history" component={HistoryPage} />
            <Route>
              <Redirect to="/" replace />
            </Route>
          </Switch>
        </Suspense>
      )}
    </Shell>
  )
}
