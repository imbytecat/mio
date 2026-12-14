import { CheckCircle, LockKeyhole } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import useSWR, { SWRConfig } from 'swr'

import { api } from '../api.ts'
import { NewPasswordFields, PasswordField, PasswordHelp, newPassword } from './password.tsx'
import { Brand, Notice, Submit, useAction } from './ui.tsx'

type Session = { setupRequired: boolean; authenticated: boolean }

// The fragment is never sent in an HTTP request. Remove it before the router mounts.
function takeCode() {
  if (!location.hash.startsWith('#setup=')) return ''
  const code = new URLSearchParams(location.hash.slice(1)).get('setup') ?? ''
  history.replaceState(history.state, '', location.pathname + location.search)
  return code
}

function readCode(value: FormDataEntryValue | null) {
  if (typeof value !== 'string') return ''
  const input = value.trim()
  const marker = input.indexOf('#setup=')
  return marker < 0 ? input : (new URLSearchParams(input.slice(marker + 1)).get('setup') ?? '')
}

export function SessionGate({ children }: { children: ReactNode }) {
  const [code, setCode] = useState(takeCode)
  const [message, notify] = useState('')
  const { data, error, mutate } = useSWR<Session, Error>('session', () => api<Session>('session'), {
    shouldRetryOnError: false,
    refreshInterval: (session) => (session?.authenticated ? 60000 : 0),
  })
  useEffect(() => {
    const logout = (event: Event) => {
      setCode('')
      notify(event instanceof CustomEvent ? String(event.detail) : '登录已过期，请重新登录。')
      void mutate({ setupRequired: false, authenticated: false }, { revalidate: false })
    }
    const updateCode = () => {
      const next = takeCode()
      if (next) {
        setCode(next)
        void mutate()
      }
    }
    window.addEventListener('logout', logout)
    window.addEventListener('hashchange', updateCode)
    return () => {
      window.removeEventListener('logout', logout)
      window.removeEventListener('hashchange', updateCode)
    }
  }, [mutate])
  useEffect(() => {
    if (data && !data.setupRequired) setCode('')
  }, [data])
  if (data?.authenticated)
    return <SWRConfig value={{ provider: () => new Map() }}>{children}</SWRConfig>
  if (!data)
    return (
      <div className="center">
        {error ? (
          <Notice>
            {error.message}
            <button onClick={() => void mutate()}>重试</button>
          </Notice>
        ) : (
          <Brand />
        )}
      </div>
    )
  return (
    <Login
      key={String(data.setupRequired)}
      setup={data.setupRequired}
      code={code}
      clearCode={() => {
        setCode('')
        void mutate()
      }}
      message={message}
      enter={async () => {
        notify('')
        setCode('')
        const session = await mutate()
        if (!session?.authenticated)
          throw new Error('无法确认登录状态，请允许本站使用 Cookie 后重试。')
      }}
    />
  )
}

function Login({
  setup,
  code,
  clearCode,
  message,
  enter,
}: {
  setup: boolean
  code: string
  clearCode: () => void
  message: string
  enter: () => Promise<void>
}) {
  const action = useAction()
  useEffect(() => {
    document.title = setup ? 'Mio · 首次设置' : 'Mio · 登录'
  }, [setup])
  return (
    <div className="center">
      <div className="login">
        <div className="login-banner">
          <Brand />
        </div>
        <form
          className="stack"
          method="post"
          onSubmit={(event) => {
            event.preventDefault()
            const form = new FormData(event.currentTarget)
            void action.run(async () => {
              if (setup) {
                const password = newPassword(form)
                const setupCode = code || readCode(form.get('code'))
                if (!setupCode) throw new Error('请填写启动时显示的一次性设置码。')
                try {
                  await api('setup', { code: setupCode, password })
                } catch (error) {
                  clearCode()
                  throw error
                }
              } else {
                await api('session', { password: form.get('password') })
              }
              await enter()
            })
          }}
        >
          <div className="login-heading">
            <h1>{setup ? '欢迎使用 Mio' : '登录管理面板'}</h1>
            <p>
              {setup
                ? '为这个实例设置管理员密码。以后只需密码就能登录。'
                : '输入管理员密码，管理订阅和分流。'}
            </p>
          </div>
          {message && (
            <p role="status" className="auth-message">
              {message}
            </p>
          )}
          <input type="hidden" name="username" autoComplete="username" value="admin" />
          <fieldset disabled={action.busy} className="stack">
            {setup ? (
              <>
                {code ? (
                  <div className="auth-message flex">
                    <CheckCircle size={17} />
                    已读取一次性设置码
                    <button type="button" className="text push" onClick={clearCode}>
                      更换
                    </button>
                  </div>
                ) : (
                  <>
                    <label className="field">
                      一次性设置码
                      <input
                        name="code"
                        type="password"
                        required
                        autoComplete="one-time-code"
                        placeholder="粘贴设置码或完整启动链接"
                      />
                    </label>
                    <details className="login-help">
                      <summary>在哪里找到设置码？</summary>
                      <p>
                        打开 Mio 启动时显示的链接，或复制 <code>#setup=</code> 后面的设置码。链接 15
                        分钟内有效。过期时请重启服务并使用最新链接。
                      </p>
                      <small>Docker Compose 查看启动日志</small>
                      <code>docker compose logs mio</code>
                    </details>
                  </>
                )}
                <NewPasswordFields />
              </>
            ) : (
              <PasswordField current label="管理员密码" name="password" />
            )}
          </fieldset>
          {action.failure}
          <Submit busy={action.busy} label={setup ? '设置密码并进入' : '登录'} />
          {setup ? (
            <small className="flex">
              <LockKeyhole size={14} />
              设置成功后，一次性链接立即失效。
            </small>
          ) : (
            <PasswordHelp />
          )}
        </form>
      </div>
    </div>
  )
}
