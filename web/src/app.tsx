import { useQuery } from '@tanstack/react-query'
import { useEffect, type ComponentType, type CSSProperties, type ReactNode } from 'react'
import { Toaster, toast } from 'sonner'
import { Redirect, Route, Switch } from 'wouter'
import { navigate } from 'wouter/use-browser-location'

import { ErrorBoundary } from './components/error-boundary'
import { Shell } from './components/shell'
import { ConfirmHost, dismissConfirmation } from './components/ui/confirm'
import { TooltipProvider } from './components/ui/menu'
import { Loading } from './components/ui/misc'
import { errorMessage, setUnauthorizedHandler } from './lib/api'
import { lastProfile } from './lib/last-profile'
import { GLOBAL_PAGES } from './lib/pages'
import { queries, queryClient, signedOut } from './lib/query'
import { useTheme } from './lib/theme'
import { Login, Setup } from './pages/auth'
import { LogsPage } from './pages/logs'
import { Onboarding } from './pages/onboarding'
import { ProfileRoutes } from './pages/profile'
import { RuleSetsPage } from './pages/rulesets'
import { ProfilesPage, SettingsPage } from './pages/settings'
import { SourcesPage } from './pages/sources'
import { SystemPage } from './pages/system'
import { flush, isUnsaved, unloadProfile } from './store/editor'

setUnauthorizedHandler(() => void signedOut())

/** Sends "/" to a profile, or to onboarding when there is none. */
function Home() {
  const profiles = useQuery(queries.profiles)
  if (profiles.isPending) return <Loading className="h-full" />
  const profile = lastProfile(profiles.data)
  return profile ? <Redirect to={`/p/${profile.id}`} replace /> : <Onboarding />
}

const CONTENTS: Record<string, ComponentType> = {
  sources: SourcesPage,
  rulesets: RuleSetsPage,
  profiles: ProfilesPage,
  logs: LogsPage,
  system: SystemPage,
  settings: SettingsPage,
}

function Routes() {
  return (
    <Switch>
      <Route path="/p/:id" nest>
        {(params) => <ProfileRoutes id={params.id} />}
      </Route>
      {GLOBAL_PAGES.map(({ path, label }) => {
        const Contents = CONTENTS[path]!
        return (
          <Route key={path} path={`/${path}`}>
            <Shell title={label}>
              <ErrorBoundary>
                <Contents />
              </ErrorBoundary>
            </Shell>
          </Route>
        )
      })}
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
    refetchOnWindowFocus: (q) => (q.state.data?.authenticated ? 'always' : false),
    refetchOnReconnect: (q) => (q.state.data?.authenticated ? 'always' : false),
  })
  const authenticated = session.data?.authenticated
  useEffect(() => {
    if (authenticated === false) {
      dismissConfirmation()
      // Edits the ended session could not save stay here until the next login.
      if (!isUnsaved()) unloadProfile()
      queryClient.removeQueries({ predicate: (q) => q.queryKey[0] !== 'session' })
      toast.dismiss()
    } else if (authenticated) {
      void flush()
    }
  }, [authenticated])
  const theme = useTheme((s) => s.theme)

  // Leaving a setup link in the address bar would leak the code.
  useEffect(() => {
    if (authenticated && location.hash.startsWith('#setup=')) navigate('/', { replace: true })
  }, [authenticated])

  let content: ReactNode
  if (session.isPending) {
    content = <Loading className="h-full" />
  } else if (!session.data) {
    content = (
      <p className="flex min-h-full items-center justify-center p-6 text-sm text-muted-foreground">
        {errorMessage(session.error)}
      </p>
    )
  } else if (session.data.setupRequired) {
    content = <Setup />
  } else if (!session.data.authenticated) {
    content = <Login />
  } else {
    content = <Routes />
  }

  return (
    <TooltipProvider delayDuration={400}>
      <ErrorBoundary key={String(authenticated)}>{content}</ErrorBoundary>
      {authenticated && <ConfirmHost />}
      <Toaster
        position="bottom-right"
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
          classNames: {
            toast: 'font-sans text-sm gap-2.5! shadow-popover!',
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
