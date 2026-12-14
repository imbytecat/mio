import { CSPProvider } from '@base-ui/react/csp-provider'

import '@fontsource-variable/inter/index.css'
import { useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import useSWR from 'swr'

import { api, type State, type Device, type Panel } from './api.ts'
import { LinkBox } from './components/devices.tsx'
import { SessionGate } from './components/login.tsx'
import { Brand, Dialog, Notice, reason, useAction } from './components/ui.tsx'
import { Rail, navigate, usePage } from './navigation.tsx'
import { Versions } from './pages/history.tsx'
import { ProxyGroups } from './pages/proxy-groups.tsx'
import { Routing } from './pages/routing.tsx'
import { Settings } from './pages/settings.tsx'
import { Sources } from './pages/sources.tsx'
import { Subscriptions } from './pages/subscriptions.tsx'

import './styles/style.css'
import './styles/management.css'

function App() {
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
            {error}
            <button onClick={() => location.reload()}>重试</button>
          </Notice>
        ) : (
          <Brand />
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
  const warn = [...data.sources, ...data.rules].some((s) => s.failure)
  return (
    <>
      <Rail page={page} warn={warn} version={data.version} search={() => search(true)} />
      <main>
        {error && <Notice>{error}</Notice>}
        {receipt && receipt.version === data.version && (
          <div className={receipt.moved ? 'delivery floating' : 'delivery'} role="status">
            <div className="split">
              <b>{receipt.moved ? '顺序已保存' : `已保存 · 版本 ${receipt.version}`}</b>
              <button
                className="text"
                disabled={action.busy}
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
              </button>
              <button className="icon" aria-label="关闭保存提示" onClick={() => confirm(undefined)}>
                ×
              </button>
            </div>
            {action.failure}
          </div>
        )}
        {page === 'subscriptions' && (
          <Subscriptions panel={panel} selected={selected} choose={choose} />
        )}
        {page === 'sources' && <Sources panel={panel} />}
        {page === 'groups' && <ProxyGroups panel={panel} />}
        {page === 'routing' && <Routing initial={receipt?.host ?? ''} panel={panel} />}
        {page === 'history' && <Versions panel={panel} />}
        {page === 'settings' && <Settings panel={panel} />}
      </main>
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
    </>
  )
}
const root = document.getElementById('root')
if (root)
  createRoot(root).render(
    <CSPProvider disableStyleElements>
      <SessionGate>
        <App />
      </SessionGate>
    </CSPProvider>,
  )
