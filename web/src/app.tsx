import { useQuery } from '@tanstack/react-query'
import { useEffect, type CSSProperties } from 'react'
import { Toaster, toast } from 'sonner'
import { Redirect, Route, Switch, useLocation } from 'wouter'

import { Shell } from './components/shell'
import { ConfirmHost, dismissConfirmation } from './components/ui/confirm'
import { TooltipProvider } from './components/ui/menu'
import { Spinner } from './components/ui/misc'
import { api, errorMessage, setUnauthorizedHandler } from './lib/api'
import { queryClient } from './lib/query'
import { useTheme } from './lib/theme'
import { Login, Setup } from './pages/auth'
import { LogsPage } from './pages/logs'
import { Onboarding } from './pages/onboarding'
import { ProfileRoutes } from './pages/profile'
import { RuleSetsPage } from './pages/rulesets'
import { ProfilesPage, SettingsPage } from './pages/settings'
import { SourcesPage } from './pages/sources'
import { SystemPage } from './pages/system'
import { unloadProfile } from './store/editor'

setUnauthorizedHandler(() => {
  void queryClient.cancelQueries({ queryKey: ['session'] })
  queryClient.setQueryData(['session'], { setupRequired: false, authenticated: false })
})

function FullPage({ children }: { children: React.ReactNode }) {
  return <div className="flex min-h-full items-center justify-center p-6">{children}</div>
}

/** Sends "/" to the first profile, or to onboarding when there is none. */
function Home() {
  const profiles = useQuery({ queryKey: ['profiles'], queryFn: api.profiles })
  if (profiles.isPending) {
    return (
      <FullPage>
        <Spinner />
      </FullPage>
    )
  }
  const first = profiles.data?.[0]
  if (!first) return <Onboarding />
  const last = localStorage.getItem('mio-last-profile')
  const target = profiles.data?.find((p) => p.id === last) ?? first
  return <Redirect to={`/p/${target.id}`} replace />
}

function Routes() {
  return (
    <Switch>
      <Route path="/p/:id" nest>
        {(params) => <ProfileRoutes id={params.id} />}
      </Route>
      <Route path="/profiles">
        <Shell title="管理配置">
          <ProfilesPage />
        </Shell>
      </Route>
      <Route path="/settings">
        <Shell title="系统设置">
          <SettingsPage />
        </Shell>
      </Route>
      <Route path="/system">
        <Shell title="系统信息">
          <SystemPage />
        </Shell>
      </Route>
      <Route path="/sources">
        <Shell title="节点库">
          <SourcesPage />
        </Shell>
      </Route>
      <Route path="/rulesets">
        <Shell title="规则库">
          <RuleSetsPage />
        </Shell>
      </Route>
      <Route path="/logs">
        <Shell title="日志">
          <LogsPage />
        </Shell>
      </Route>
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
    queryKey: ['session'],
    queryFn: api.session,
    staleTime: Infinity,
    refetchOnWindowFocus: (q) => (q.state.data?.authenticated ? 'always' : false),
    refetchOnReconnect: (q) => (q.state.data?.authenticated ? 'always' : false),
  })
  const authenticated = session.data?.authenticated
  useEffect(() => {
    if (authenticated === false) {
      dismissConfirmation()
      unloadProfile()
      queryClient.removeQueries({ predicate: (q) => q.queryKey[0] !== 'session' })
      toast.dismiss()
    }
  }, [authenticated])
  const theme = useTheme((s) => s.theme)
  const [, navigate] = useLocation()

  // Leaving a setup link in the address bar would leak the code.
  useEffect(() => {
    if (session.data?.authenticated && location.hash.startsWith('#setup=')) {
      history.replaceState(null, '', location.pathname)
      navigate('/', { replace: true })
    }
  }, [session.data?.authenticated, navigate])

  let content: React.ReactNode
  if (session.isPending) {
    content = (
      <FullPage>
        <Spinner />
      </FullPage>
    )
  } else if (!session.data) {
    content = (
      <FullPage>
        <p className="text-sm text-muted-foreground">
          {session.error ? errorMessage(session.error) : '无法连接到 Mio'}
        </p>
      </FullPage>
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
      {content}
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
