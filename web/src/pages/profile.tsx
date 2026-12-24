import { Code } from '@connectrpc/connect'
import { useQuery } from '@tanstack/react-query'
import { lazy, Suspense, useEffect, useRef, type ReactNode } from 'react'
import { toast } from 'sonner'
import { Redirect, Route, Switch } from 'wouter'
import { navigate, usePathname } from 'wouter/use-browser-location'

import { ErrorBoundary } from '@/components/error-boundary'
import { Shell } from '@/components/shell'
import { Empty, Loading } from '@/components/ui/misc'
import { confirmDiscard } from '@/components/unsaved'
import { isCode, errorMessage } from '@/lib/api'
import { rememberProfile } from '@/lib/last-profile'
import { pageAt } from '@/lib/pages'
import { queries, queryClient } from '@/lib/query'
import {
  fetchProfile,
  flush,
  loadProfile,
  syncProfile,
  undoAction,
  unloadProfile,
  useEditor,
} from '@/store/editor'

import { GroupsPage } from './groups'
import { OverviewPage } from './overview'
import { ProxiesPage } from './proxies'
import { RulesPage } from './rules'

const YamlPage = lazy(() => import('./yaml').then((m) => ({ default: m.YamlPage })))
const DnsPage = lazy(() => import('./dns').then((m) => ({ default: m.DnsPage })))
const GeneralPage = lazy(() => import('./general').then((m) => ({ default: m.GeneralPage })))
const TargetsPage = lazy(() => import('./targets').then((m) => ({ default: m.TargetsPage })))
const LinksPage = lazy(() => import('./links').then((m) => ({ default: m.LinksPage })))
const HistoryPage = lazy(() => import('./history').then((m) => ({ default: m.HistoryPage })))

/** Goes on to another profile, as this one does not exist, or not anymore. */
function Missing({ id }: { id: string }) {
  useEffect(() => {
    const { profileId, name } = useEditor.getState()
    if (profileId === id) {
      unloadProfile()
      toast(`「${name}」已在其他地方删除`)
    }
    // The list may still have it, and "/" would lead back here.
    queryClient.setQueryData(queries.profiles.queryKey, (list) => list?.filter((p) => p.id !== id))
    void queryClient.invalidateQueries(queries.profiles)
    navigate('/', { replace: true })
  }, [id])
  return null
}

export function ProfileRoutes({ id }: { id: string }) {
  const profile = useQuery({
    queryKey: ['profile', id],
    queryFn: () => fetchProfile(id),
    gcTime: 0,
    staleTime: 0,
    // An agent or another window may have edited it while this one was not in use.
    refetchOnWindowFocus: true,
  })
  const loaded = useEditor((s) => s.profileId === id)
  const unsaved = useEditor((s) => s.text !== s.saved)
  const name = useEditor((s) => s.name)
  const pathname = usePathname()
  // The page to return to when the editor stays with the profile it has.
  const edited = useRef<string>(undefined)
  useEffect(() => {
    if (loaded) edited.current = pathname
  }, [loaded, pathname])

  const snapshot = profile.data
  useEffect(() => {
    if (!snapshot) return
    const p = snapshot.profile
    const from = useEditor.getState().profileId
    let cancelled = false
    const show = async () => {
      if (from === p.id) {
        if (await syncProfile(snapshot))
          toast('草稿已在其他地方修改，已载入最新内容', { action: undoAction() })
        return
      }
      // Save what is pending for the profile we are leaving first.
      const saved = await flush()
      if (cancelled) return
      const leave = saved || (await confirmDiscard('切换配置'))
      if (cancelled) return
      if (!leave) {
        navigate(edited.current ?? `/p/${from}`, { replace: true })
        return
      }
      loadProfile(p)
      rememberProfile(p.id)
    }
    void show()
    return () => {
      cancelled = true
    }
  }, [snapshot])

  const page = pageAt(pathname.slice(`/p/${id}/`.length))
  const title: ReactNode = loaded ? (
    <span className="flex items-center gap-1.5">
      <span className="truncate text-muted-foreground">{name}</span>
      <span className="text-muted-foreground/50">/</span>
      <span>{page?.label}</span>
    </span>
  ) : null

  // What is unsaved stays on the screen, as it can be copied at least.
  if (isCode(profile.error, Code.NotFound) && !(loaded && unsaved)) return <Missing id={id} />
  // What is loaded can still be edited when only asking for it again failed.
  if (profile.isError && !loaded) {
    return (
      <Shell>
        <Empty title="无法加载配置">{errorMessage(profile.error)}</Empty>
      </Shell>
    )
  }

  return (
    <Shell title={title} editing={loaded}>
      {!loaded ? (
        <Loading className="h-full" />
      ) : (
        <ErrorBoundary>
          <Suspense fallback={<Loading className="h-full" />}>
            <Switch>
              <Route path="/" component={OverviewPage} />
              <Route path="/proxies" component={ProxiesPage} />
              <Route path="/groups" component={GroupsPage} />
              <Route path="/rules" component={RulesPage} />
              <Route path="/dns" component={DnsPage} />
              <Route path="/general" component={GeneralPage} />
              <Route path="/targets/:format?" component={TargetsPage} />
              <Route path="/yaml" component={YamlPage} />
              <Route path="/links" component={LinksPage} />
              <Route path="/history" component={HistoryPage} />
              <Route>
                <Redirect to="/" replace />
              </Route>
            </Switch>
          </Suspense>
        </ErrorBoundary>
      )}
    </Shell>
  )
}
