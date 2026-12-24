import { AlertTriangleIcon } from 'lucide-react'
import { Component, type ReactNode } from 'react'
import { navigate, usePathname } from 'wouter/use-browser-location'

import { Button } from '@/components/ui/button'
import { Empty } from '@/components/ui/misc'
import { errorMessage } from '@/lib/api'

type Fallback = (message: string, retry: () => void) => ReactNode

interface State {
  failure: { error: unknown } | null
}

class Boundary extends Component<{ path: string; fallback: Fallback; children: ReactNode }, State> {
  state: State = { failure: null }

  static getDerivedStateFromError(error: unknown): State {
    return { failure: { error } }
  }

  componentDidUpdate(before: { path: string }) {
    if (this.state.failure && before.path !== this.props.path) this.retry()
  }

  retry = () => this.setState({ failure: null })

  render() {
    const { failure } = this.state
    if (!failure) return this.props.children
    return this.props.fallback(errorMessage(failure.error), this.retry)
  }
}

/** The script of a page is gone after an update of the server, until the panel is loaded again. */
const outdated = (message: string) => /dynamically imported|module script/i.test(message)

const goBack = () =>
  'navigation' in window && window.navigation.canGoBack ? history.back() : navigate('/')

function PageError({ message, retry }: { message: string; retry: () => void }) {
  const reload = outdated(message)
  return (
    <div className="flex h-full items-center justify-center">
      <Empty
        icon={<AlertTriangleIcon />}
        title={reload ? '页面加载失败' : '页面出现错误'}
        action={
          <div className="flex gap-2">
            <Button variant="outline" onClick={goBack}>
              返回
            </Button>
            <Button onClick={reload ? () => location.reload() : retry}>
              {reload ? '重新加载' : '重试'}
            </Button>
          </div>
        }
      >
        {reload ? 'Mio 可能已更新，或网络连接中断。' : '草稿不受影响，可重试或返回上一页。'}
        <p className="mt-2 font-mono text-xs break-words">{message}</p>
      </Empty>
    </div>
  )
}

/**
 * Keeps a failure while rendering to the part of the panel it happened in,
 * rather than blanking all of it. Going to another page starts over.
 */
export function ErrorBoundary({
  children,
  fallback = (message, retry) => <PageError message={message} retry={retry} />,
}: {
  children: ReactNode
  fallback?: Fallback
}) {
  const path = usePathname()
  return (
    <Boundary path={path} fallback={fallback}>
      {children}
    </Boundary>
  )
}
