import { Code } from '@connectrpc/connect'
import { useQuery } from '@tanstack/react-query'
import { CodeIcon } from 'lucide-react'
import { lazy, Suspense, useEffect, useRef } from 'react'
import { toast } from 'sonner'
import { Redirect, Route, Switch } from 'wouter'
import { navigate, usePathname } from 'wouter/use-browser-location'

import { DraftNotice } from '@/components/draft-notice'
import { useProblems } from '@/components/problems'
import { Shell } from '@/components/shell'
import { Awaiting } from '@/components/ui/awaiting'
import { ErrorBoundary } from '@/components/ui/error-boundary'
import { Empty, Loading } from '@/components/ui/misc'
import { confirmDiscard } from '@/components/unsaved'
import { isCode } from '@/lib/api'
import { rememberProfile } from '@/lib/last-profile'
import { pageAt } from '@/lib/pages'
import { queries } from '@/lib/query'
import {
  fetchProfile,
  flush,
  loadProfile,
  refreshInspection,
  syncProfile,
  undoable,
  forgetProfile,
  useEditor,
  useNothingReadable,
} from '@/store/editor'

import { GroupsPage } from './groups'
import { OverviewPage } from './overview'
import { ProxiesPage } from './proxies'
import { RulesPage } from './rules'

const YamlPage = lazy(() => import('./yaml').then((m) => ({ default: m.YamlPage })))
const DnsPage = lazy(() => import('./dns').then((m) => ({ default: m.DnsPage })))
const GeneralPage = lazy(() => import('./general').then((m) => ({ default: m.GeneralPage })))
const DevicesPage = lazy(() => import('./devices').then((m) => ({ default: m.DevicesPage })))
const HistoryPage = lazy(() => import('./history').then((m) => ({ default: m.HistoryPage })))

/** Goes on to another profile, as this one does not exist, or not anymore. */
function Missing({ id }: { id: string }) {
  useEffect(() => {
    const { profileId, name } = useEditor.getState()
    if (profileId === id) toast(`“${name}”已在其他地方删除`)
    forgetProfile(id)
    navigate('/', { replace: true })
  }, [id])
  return null
}

/**
 * Sources change on their own. That shows in what is wrong with the version
 * devices get, and has the draft checked once more.
 */
function useFreshDraft(id: string) {
  const problems = useProblems(id)
  const known = useRef(problems)
  useEffect(() => {
    if (known.current && problems && known.current !== problems) void refreshInspection()
    known.current = problems
  }, [problems])
}

/** In place of the forms, which would look as if there was nothing in the config. */
function NothingReadable() {
  return (
    <Empty className="h-full" icon={<CodeIcon />} title="暂时无法显示">
      YAML 修复后，这里会显示配置的内容。
    </Empty>
  )
}

/** Asks for the profile again when the list has another draft or version of it, or not even the profile. */
function useLatest(id: string, ask: () => unknown) {
  const list = useQuery(queries.profiles).data
  useEffect(() => {
    const { profileId, rev, publishedNumber, name } = useEditor.getState()
    if (!list || profileId !== id) return
    const listed = list.find((p) => p.id === id)
    if (
      !listed ||
      listed.draftRev !== rev ||
      (listed.published?.number ?? null) !== publishedNumber ||
      listed.name !== name
    )
      ask()
  }, [id, list, ask])
}

export function ProfileRoutes({ id }: { id: string }) {
  const profile = useQuery({
    queryKey: ['profile', id],
    queryFn: () => fetchProfile(id),
    gcTime: 0,
    // An agent or another window may have edited it while this one was not in use.
    staleTime: 0,
  })
  const loaded = useEditor((s) => s.profileId === id)
  const unsaved = useEditor((s) => s.text !== s.saved)
  const name = useEditor((s) => s.name)
  const nothing = useNothingReadable()
  const pathname = usePathname()
  // The page to return to when the editor stays with the profile it has.
  const edited = useRef<string>(undefined)
  useEffect(() => {
    if (loaded) edited.current = pathname
  }, [loaded, pathname])

  useFreshDraft(id)
  useLatest(id, profile.refetch)
  const { data: snapshot, dataUpdatedAt } = profile
  useEffect(() => {
    if (!snapshot) return
    const p = snapshot.profile
    const from = useEditor.getState().profileId
    let cancelled = false
    const show = async () => {
      if (from === p.id) {
        if (await syncProfile(snapshot)) toast('配置已在其他地方修改，已载入最新内容', undoable())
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
  }, [snapshot, dataUpdatedAt])

  const page = pageAt(pathname.slice(`/p/${id}/`.length))
  // What is unsaved stays on the screen: it can be saved as another one.
  if (isCode(profile.error, Code.NotFound) && !(loaded && unsaved)) return <Missing id={id} />
  return (
    <Shell
      page={loaded ? page?.label : undefined}
      profile={loaded ? name : undefined}
      notice={loaded && page && <DraftNotice page={page} />}
      editing={loaded}
    >
      {!loaded ? (
        <Awaiting of={profile} className="h-full" />
      ) : page?.form && nothing ? (
        <NothingReadable />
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
              <Route path="/yaml" component={YamlPage} />
              <Route path="/devices" component={DevicesPage} />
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
