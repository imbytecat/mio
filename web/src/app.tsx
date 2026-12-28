import { useQuery } from '@tanstack/react-query'
import { useEffect, useState, type CSSProperties, type ReactNode } from 'react'
import { Toaster, toast } from 'sonner'
import { Redirect, Route, Switch } from 'wouter'
import { navigate } from 'wouter/use-browser-location'

import { Shell } from './components/shell'
import { Awaiting } from './components/ui/awaiting'
import { ConfirmHost } from './components/ui/confirm'
import { ErrorBoundary } from './components/ui/error-boundary'
import { TooltipProvider } from './components/ui/menu'
import { setUnauthorizedHandler, setUpdatedHandler } from './lib/api'
import { lastProfile } from './lib/last-profile'
import { MANAGE_PAGE, RULE_SETS_PAGE, SETTINGS_PAGE, SOURCES_PAGE, type Page } from './lib/pages'
import { queries, queryClient, setAuthenticated } from './lib/query'
import { useTheme } from './lib/theme'
import { useKeptFocus } from './lib/use-kept-focus'
import { useMedia } from './lib/use-media'
import { Login, LoginAgain, Setup } from './pages/auth'
import { Onboarding } from './pages/onboarding'
import { ProfileRoutes } from './pages/profile'
import { ProfilesPage } from './pages/profiles'
import { RuleSetsPage } from './pages/rulesets'
import { SettingsPage } from './pages/settings'
import { SourcesPage } from './pages/sources'
import { flush } from './store/editor'

setUnauthorizedHandler(() => void setAuthenticated(false))

setUpdatedHandler(() => {
  const reload = () => location.reload()
  // Whoever installs an update waits for it there, and has nothing to lose.
  if (location.pathname === '/settings/system') reload()
  else {
    toast.info('Mio 已更新', {
      duration: Infinity,
      action: { label: '重新加载', onClick: reload },
    })
  }
})

/** Sends "/" to a profile, or to onboarding when there is none. */
function Home() {
  const profiles = useQuery(queries.profiles)
  if (!profiles.data) return <Awaiting of={profiles} className="h-full" />
  const profile = lastProfile(profiles.data)
  return profile ? <Redirect to={`/p/${profile.id}`} replace /> : <Onboarding />
}

/** The pages that are not about one profile; those with tabs have an address for each. */
const PAGES: { page: Page; contents: (tab: string | undefined) => ReactNode; tabs?: boolean }[] = [
  { page: SOURCES_PAGE, contents: () => <SourcesPage /> },
  { page: RULE_SETS_PAGE, contents: (tab) => <RuleSetsPage tab={tab} />, tabs: true },
  { page: MANAGE_PAGE, contents: () => <ProfilesPage /> },
  { page: SETTINGS_PAGE, contents: (tab) => <SettingsPage tab={tab} />, tabs: true },
]

function Routes() {
  return (
    <Switch>
      <Route path="/p/:id" nest>
        {(params) => <ProfileRoutes id={params.id} />}
      </Route>
      {PAGES.map(({ page: { path, label }, contents, tabs }) => (
        <Route key={path} path={`/${path}${tabs ? '/:tab?' : ''}`}>
          {({ tab }: { tab?: string }) => (
            <Shell page={label}>
              <ErrorBoundary key={tab ?? ''}>{contents(tab)}</ErrorBoundary>
            </Shell>
          )}
        </Route>
      ))}
      <Route path="/new">
        <Onboarding />
      </Route>
      <Route path="/">
        <Home />
      </Route>
      <Route>
        <Redirect to="/" replace />
      </Route>
    </Switch>
  )
}

export function App() {
  const session = useQuery({
    ...queries.session,
    staleTime: Infinity,
    refetchOnWindowFocus: 'always',
    refetchOnReconnect: 'always',
  })
  const authenticated = session.data?.authenticated
  // Whether there is a page, which stays as it is when the session ends.
  const [entered, setEntered] = useState(false)
  if (authenticated && !entered) setEntered(true)
  useEffect(() => {
    if (authenticated === false) toast.dismiss()
    if (!authenticated) return
    // Without a session nothing could be saved, nor asked for.
    void queryClient.invalidateQueries({ predicate: (q) => q.queryKey[0] !== 'session' })
    void flush()
  }, [authenticated])
  useKeptFocus()
  const theme = useTheme((s) => s.theme)
  // The shell has its sidebar from here on.
  const wide = useMedia('(min-width: 768px)')

  // Leaving a setup link in the address bar would leak the code.
  useEffect(() => {
    if (authenticated && location.hash.startsWith('#setup=')) navigate('/', { replace: true })
  }, [authenticated])

  let content: ReactNode
  if (!session.data) content = <Awaiting of={session} className="h-full" />
  else if (session.data.setupRequired) content = <Setup />
  else if (!entered) content = <Login />
  else
    content = (
      <>
        <Routes />
        <ConfirmHost />
        {!authenticated && <LoginAgain />}
      </>
    )

  return (
    <TooltipProvider delayDuration={400}>
      <ErrorBoundary>{content}</ErrorBoundary>
      <Toaster
        containerAriaLabel="通知"
        // Clear of the sidebar and the top bar, and of the buttons at the end of sheets and dialogs.
        position={wide ? 'bottom-left' : 'top-center'}
        offset={{ top: 56, bottom: 24, left: 256 }}
        mobileOffset={{ top: 56, left: 12, right: 12 }}
        theme={theme}
        closeButton
        style={
          {
            '--normal-bg': 'var(--popover)',
            '--normal-text': 'var(--popover-foreground)',
            '--normal-border': 'transparent',
            '--border-radius': 'calc(var(--radius) + 2px)',
          } as CSSProperties
        }
        toastOptions={{
          closeButtonAriaLabel: '关闭通知',
          classNames: {
            // A dialog takes the pointer from everything else.
            toast: 'pointer-events-auto font-sans text-sm gap-2.5! shadow-popover!',
            description: 'text-muted-foreground! leading-relaxed',
            actionButton:
              'bg-primary! text-primary-foreground! rounded-md! font-medium! h-7! px-2.5! shadow-button',
            cancelButton: 'bg-secondary! text-secondary-foreground! rounded-md! h-7! px-2.5!',
            closeButton:
              'bg-popover! text-muted-foreground! border-0! shadow-popover! hover:text-foreground!',
            success: '[&_[data-icon]]:text-success',
            error: '[&_[data-icon]]:text-destructive',
            warning: '[&_[data-icon]]:text-warning',
            info: '[&_[data-icon]]:text-brand',
          },
        }}
      />
    </TooltipProvider>
  )
}
