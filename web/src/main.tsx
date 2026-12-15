import { CheckCircleFilled, CloseOutlined, UndoOutlined } from '@ant-design/icons'

import '@fontsource-variable/inter/index.css'
import { App, Button, ConfigProvider, Flex, Layout, Spin, theme } from 'antd'
import zhCN from 'antd/locale/zh_CN'
import { useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import useSWR from 'swr'

import { api, type State, type Device, type Panel } from './api.ts'
import { LinkBox } from './components/devices.tsx'
import { SessionGate } from './components/login.tsx'
import { Dialog, Notice, reason, useAction } from './components/ui.tsx'
import { Navigation, navigate, usePage } from './navigation.tsx'
import { Versions } from './pages/history.tsx'
import { ProxyGroups } from './pages/proxy-groups.tsx'
import { Routing } from './pages/routing.tsx'
import { Settings } from './pages/settings.tsx'
import { Sources } from './pages/sources.tsx'
import { Subscriptions } from './pages/subscriptions.tsx'

import './styles/style.css'

const appearance = window.matchMedia('(prefers-color-scheme: dark)')
const nonce = document.querySelector<HTMLElement>('meta[name="mio-styles"]')?.nonce

function Application() {
  const [dark, change] = useState(appearance.matches)
  useEffect(() => {
    const follow = () => change(appearance.matches)
    appearance.addEventListener('change', follow)
    return () => appearance.removeEventListener('change', follow)
  }, [])
  return (
    <ConfigProvider
      locale={zhCN}
      csp={nonce ? { nonce } : {}}
      wave={{ disabled: true }}
      button={{ autoInsertSpace: false }}
      theme={{
        algorithm: dark ? theme.darkAlgorithm : theme.defaultAlgorithm,
        token: {
          colorPrimary: '#16766c',
          colorInfo: '#16766c',
          colorBgLayout: dark ? '#101416' : '#f4f6f8',
          borderRadius: 8,
          controlHeight: 36,
          fontFamily: '"Inter Variable", "PingFang SC", "Microsoft YaHei", system-ui, sans-serif',
        },
        components: {
          Table: { headerBg: dark ? '#20272a' : '#f8fafb' },
          Card: { borderRadiusLG: 12 },
          Modal: { borderRadiusLG: 14 },
        },
      }}
    >
      <App>
        <SessionGate>
          <Workspace />
        </SessionGate>
      </App>
    </ConfigProvider>
  )
}

function Workspace() {
  const [data, set] = useState<State>()
  const [error, report] = useState('')
  const [quick, search] = useState(false)
  const [device, setDevice] = useState<Device>()
  const [selected, choose] = useState('')
  const [receipt, confirm] = useState<{
    version: number
    previous: number
    host: string
    moved: boolean
  }>()
  const page = usePage()
  const action = useAction()
  const polling = data !== undefined && page === 'subscriptions'
  const { data: links, mutate: updateLinks } = useSWR<Device[]>(
    'links',
    () => api<Device[]>('links'),
    {
      revalidateOnMount: false,
      refreshInterval: polling ? 10000 : 0,
      isPaused: () => !polling || document.hidden || !!document.querySelector('[role=dialog]'),
    },
  )
  async function reload() {
    try {
      const v = await api<State>('state')
      await updateLinks(v.links, { revalidate: false })
      set(v)
      report('')
      return v
    } catch (e) {
      report(reason(e))
      throw e
    }
  }
  useEffect(() => {
    void reload().catch(() => {})
  }, [])
  useEffect(() => {
    search(false)
  }, [page])
  if (!data)
    return (
      <div className="center">
        {error ? (
          <Notice>
            {error}{' '}
            <Button size="small" onClick={() => location.reload()}>
              重试
            </Button>
          </Notice>
        ) : (
          <Spin size="large" />
        )}
      </div>
    )
  const panel: Panel = {
    data: links && links !== data.links ? { ...data, links } : data,
    reload,
    openSubscription(name) {
      choose(name)
      navigate('subscriptions')
    },
    saved: async (change, version, preview) => {
      await reload()
      if (preview.subscriptionId) {
        choose(preview.subscriptionId)
        navigate('subscriptions')
      }
      if (preview.linkId) setDevice(await api<Device>('links/' + preview.linkId))
      confirm({
        version,
        previous: data.version,
        host: change.override?.host ?? '',
        moved: change.route?.action === 'move' || change.section?.action === 'move',
      })
      if (change.override) {
        search(false)
        navigate('routing')
      }
    },
  }
  return (
    <Layout className="workspace-shell">
      <Navigation page={page} data={data} search={() => search(true)} />
      <Layout.Content className="workspace-content">
        {error && <Notice>{error}</Notice>}
        {page === 'sources' && <Sources panel={panel} />}
        {page === 'groups' && <ProxyGroups panel={panel} />}
        {page === 'routing' && <Routing initial={receipt?.host ?? ''} panel={panel} />}
        {page === 'subscriptions' && (
          <Subscriptions panel={panel} selected={selected} choose={choose} />
        )}
        {page === 'history' && <Versions panel={panel} />}
        {page === 'settings' && <Settings panel={panel} />}
      </Layout.Content>
      {receipt && receipt.version === data.version && (
        <div className="receipt" role="status">
          <Flex align="center" gap={12}>
            <CheckCircleFilled className="success-icon" />
            <strong>{receipt.moved ? '顺序已保存' : `已保存版本 ${receipt.version}`}</strong>
            <Button
              type="link"
              size="small"
              icon={<UndoOutlined />}
              loading={action.busy}
              onClick={() =>
                void action.run(async () => {
                  const p = await api<{ key: string }>('preview', {
                    base: receipt.version,
                    restore: receipt.previous,
                  })
                  await api('apply', { key: p.key })
                  confirm(undefined)
                  await reload()
                })
              }
            >
              撤销
            </Button>
            <Button
              size="small"
              type="text"
              icon={<CloseOutlined />}
              aria-label="关闭保存提示"
              onClick={() => confirm(undefined)}
            />
          </Flex>
          {action.failure}
        </div>
      )}
      {quick && (
        <Dialog title="查询分流" close={() => search(false)}>
          <Routing panel={panel} quick />
        </Dialog>
      )}
      {device && (
        <Dialog title="订阅已生成" close={() => setDevice(undefined)}>
          <LinkBox link={device} />
        </Dialog>
      )}
    </Layout>
  )
}
const root = document.getElementById('root')
if (root) createRoot(root).render(<Application />)
