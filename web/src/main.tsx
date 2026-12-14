import { useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import useSWR, { mutate } from 'swr'

import { api, type State, type Device, type Panel } from './api.ts'
import { LinkBox } from './components/devices.tsx'
import { Login } from './components/login.tsx'
import { Brand, Dialog, Notice, reason, useAction } from './components/ui.tsx'
import { Rail, navigate, usePage } from './navigation.tsx'
import { Versions } from './pages/history.tsx'
import { Routing } from './pages/routing.tsx'
import { Settings } from './pages/settings.tsx'
import { Sources } from './pages/sources.tsx'
import { Subscriptions } from './pages/subscriptions.tsx'

import './styles/style.css'
import './styles/workflow.css'

function App() {
  const [data, set] = useState<State>()
  const [login, show] = useState(false)
  const [error, report] = useState('')
  const [quick, search] = useState(false)
  const [device, setDevice] = useState<Device>()
  const [selected, choose] = useState('')
  const [receipt, confirm] = useState<{ version: number; previous: number; host: string }>()
  const page = usePage()
  const action = useAction()
  const polling = data !== undefined && page === 'subscriptions'
  const { data: links, mutate: updateLinks } = useSWR<Device[]>(
    'links',
    () => api<Device[]>('links'),
    {
      revalidateOnMount: false,
      refreshInterval: polling ? 10000 : 0,
      isPaused: () => !polling || document.hidden || !!document.querySelector('dialog[open]'),
    },
  )
  async function reload() {
    try {
      const v = await api<State>('state')
      await updateLinks(v.links, { revalidate: false })
      set(v)
      report('')
      show(false)
      return v
    } catch (e) {
      report(reason(e))
      throw e
    }
  }
  useEffect(() => {
    const logout = () => {
      void mutate((key) => key === 'links' || key === 'bots', undefined, { revalidate: false })
      set(undefined)
      show(true)
      search(false)
      setDevice(undefined)
      confirm(undefined)
    }
    window.addEventListener('logout', logout)
    void reload().catch(() => {})
    return () => window.removeEventListener('logout', logout)
  }, [])
  useEffect(() => {
    search(false)
  }, [page])
  if (login) return <Login enter={reload} />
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
    saved: async (change, version, preview) => {
      await reload()
      if (preview.subscriptionId) choose(preview.subscriptionId)
      if (preview.linkId) setDevice(await api<Device>('links/' + preview.linkId))
      confirm({ version, previous: data.version, host: change.override?.host ?? '' })
      if (change.override) {
        search(false)
        navigate('routing')
      }
    },
  }
  const warn = [...data.sources, ...data.rules].some((s) => s.failure)
  return (
    <>
      <Rail page={page} warn={warn} search={() => search(true)} />
      <main>
        {error && <Notice>{error}</Notice>}
        {receipt && receipt.version === data.version && (
          <div className="delivery" role="status">
            <div className="split">
              <b>版本 {receipt.version} 已保存，请在设备上更新订阅。</b>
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
                撤销这次改动
              </button>
            </div>
            {action.failure}
          </div>
        )}
        {page === 'subscriptions' && (
          <Subscriptions panel={panel} selected={selected} choose={choose} />
        )}
        {page === 'sources' && <Sources panel={panel} />}
        {page === 'routing' && (
          <Routing key={receipt?.version} initial={receipt?.host ?? ''} panel={panel} />
        )}
        {page === 'history' && <Versions panel={panel} />}
        {page === 'settings' && <Settings panel={panel} />}
      </main>
      {quick && (
        <Dialog title="查域名或操作" close={() => search(false)}>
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
if (root) createRoot(root).render(<App />)
