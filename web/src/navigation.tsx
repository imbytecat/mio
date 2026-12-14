import { FileSliders, History, Layers, Route, Search, Server, Settings } from 'lucide-react'
import { useEffect } from 'react'
import { navigate as navigateHash, useHashLocation } from 'wouter/use-hash-location'

import { Brand } from './components/ui.tsx'

const routes = [
  { id: 'sources', label: '代理', icon: Server },
  { id: 'groups', label: '代理组', icon: Layers },
  { id: 'routing', label: '分流规则', icon: Route },
  { id: 'subscriptions', label: '配置订阅', icon: FileSliders },
  { id: 'history', label: '历史', icon: History },
  { id: 'settings', label: '设置', icon: Settings },
] as const
type Page = (typeof routes)[number]['id']

export function navigate(page: Page) {
  navigateHash('/' + page)
}
export function usePage() {
  const [path] = useHashLocation()
  const current = routes.find((item) => path === '/' + item.id)
  useEffect(() => {
    document.title = 'Mio · ' + (current?.label ?? '代理')
    window.scrollTo(0, 0)
  }, [current])
  return current?.id ?? 'sources'
}

export function Rail({
  page,
  warn,
  version,
  search,
}: {
  page: Page
  warn: boolean
  version: number
  search: () => void
}) {
  useEffect(() => {
    function shortcut(event: KeyboardEvent) {
      if (
        (event.metaKey || event.ctrlKey) &&
        event.key.toLowerCase() === 'k' &&
        !document.querySelector('[role=dialog]')
      ) {
        event.preventDefault()
        search()
      }
    }
    window.addEventListener('keydown', shortcut)
    return () => window.removeEventListener('keydown', shortcut)
  }, [search])
  const items = routes.map(({ id, label, icon: Icon }) => (
    <button
      key={id}
      className="navitem"
      aria-current={id === page ? 'page' : undefined}
      aria-label={label}
      onClick={() => navigate(id)}
    >
      <Icon size={17} />
      <span>{label}</span>
      {id === 'sources' && warn && <i aria-label="有异常" className="dot warn" />}
    </button>
  ))
  return (
    <aside>
      <Brand />
      <div id="tools">
        <button className="navitem search" aria-label="查询分流" onClick={search}>
          <Search size={16} />
          <span>查询分流</span>
          <kbd>{navigator.platform.includes('Mac') ? '⌘' : 'Ctrl'} K</kbd>
        </button>
      </div>
      <nav aria-label="主导航">{items}</nav>
      <div className="rail-meta">
        <i className="dot" />
        配置版本 {version}
      </div>
    </aside>
  )
}
