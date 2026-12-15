import {
  ApiOutlined,
  ClusterOutlined,
  FileSyncOutlined,
  HistoryOutlined,
  PartitionOutlined,
  SearchOutlined,
  SettingOutlined,
} from '@ant-design/icons'
import { Badge, Button, Flex, Grid, Layout, Menu, Tooltip, Typography } from 'antd'
import { useEffect } from 'react'
import { navigate as navigateHash, useHashLocation } from 'wouter/use-hash-location'

import type { State } from './api.ts'
import { Brand } from './components/ui.tsx'

const routes = [
  { id: 'sources', label: '代理', icon: ApiOutlined },
  { id: 'groups', label: '代理组', icon: ClusterOutlined },
  { id: 'routing', label: '分流规则', icon: PartitionOutlined },
  { id: 'subscriptions', label: '配置订阅', icon: FileSyncOutlined },
  { id: 'history', label: '历史', icon: HistoryOutlined },
  { id: 'settings', label: '设置', icon: SettingOutlined },
] as const
type Page = (typeof routes)[number]['id']
export function navigate(page: Page) {
  navigateHash('/' + page)
}
export function usePage() {
  const [path] = useHashLocation()
  const current = routes.find((item) => path === '/' + item.id) ?? routes[0]
  useEffect(() => {
    document.title = 'Mio · ' + current.label
    window.scrollTo(0, 0)
  }, [current])
  return current.id
}
export function Navigation({
  page,
  data,
  search,
}: {
  page: Page
  data: State
  search: () => void
}) {
  const { lg: desktop } = Grid.useBreakpoint()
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
  const items = routes.map(({ id, label, icon: Icon }) => {
    const failed =
      id === 'sources'
        ? data.sources.some((x) => x.failure)
        : id === 'routing' && data.rules.some((x) => x.failure)
    return {
      key: id,
      label,
      icon: failed ? (
        <Badge dot color="orange">
          <Icon />
        </Badge>
      ) : (
        <Icon />
      ),
    }
  })
  return (
    <>
      <Layout.Header className="app-header">
        <Flex align="center" className="app-bar" gap={24}>
          <Brand />
          {desktop && (
            <nav aria-label="主导航" className="main-menu">
              <Menu
                mode="horizontal"
                items={items}
                selectedKeys={[page]}
                onClick={({ key }) => {
                  const item = routes.find((r) => r.id === key)
                  if (item) navigate(item.id)
                }}
              />
            </nav>
          )}
          <Flex align="center" gap={12} className="push">
            <Tooltip title="打开版本历史">
              <Button type="text" className="version-button" onClick={() => navigate('history')}>
                版本 {data.version}
              </Button>
            </Tooltip>
            <Button onClick={search} icon={<SearchOutlined />}>
              查询分流
              {desktop && (
                <Typography.Text keyboard>
                  {navigator.platform.includes('Mac') ? '⌘' : 'Ctrl'} K
                </Typography.Text>
              )}
            </Button>
          </Flex>
        </Flex>
      </Layout.Header>
      {!desktop && (
        <nav aria-label="主导航" className="mobile-nav">
          {items.map((item) => (
            <Button
              key={item.key}
              aria-label={item.label}
              type="text"
              aria-current={page === item.key ? 'page' : undefined}
              onClick={() => navigate(item.key)}
            >
              {item.icon}
              <span>{item.label}</span>
            </Button>
          ))}
        </nav>
      )}
    </>
  )
}
