import {
  Alert,
  Button,
  Card,
  Collapse,
  ConfigProvider,
  Flex,
  Form,
  Input,
  Spin,
  Typography,
} from 'antd'
import { useEffect, useState, type ReactNode } from 'react'
import useSWR, { SWRConfig } from 'swr'

import { api } from '../api.ts'
import { NewPasswordFields, PasswordField, PasswordHelp, newPassword } from './password.tsx'
import { Brand, Notice, useAction } from './ui.tsx'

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
            <Button type="link" onClick={() => void mutate()}>
              重试
            </Button>
          </Notice>
        ) : (
          <Spin size="large" />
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
    <div className="center auth-shell">
      <Card className="login" variant="borderless">
        <Flex vertical align="center" gap={20} className="auth-heading">
          <Brand />
          <Typography.Title level={1}>{setup ? '设置管理员密码' : '登录管理面板'}</Typography.Title>
        </Flex>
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
          {message && <Alert showIcon type="info" title={message} />}
          <Input type="hidden" name="username" autoComplete="username" value="admin" />
          <ConfigProvider componentDisabled={action.busy} componentSize="large">
            <Form layout="vertical" component={false} requiredMark={false}>
              {setup ? (
                <>
                  {code ? (
                    <Alert
                      type="success"
                      showIcon
                      title="已读取一次性设置码"
                      action={
                        <Button type="link" size="small" onClick={clearCode}>
                          更换
                        </Button>
                      }
                    />
                  ) : (
                    <>
                      <Form.Item label="一次性设置码" htmlFor="setup-code">
                        <Input.Password
                          aria-label="一次性设置码"
                          id="setup-code"
                          name="code"
                          autoComplete="one-time-code"
                          required
                          placeholder="设置码或完整启动链接"
                        />
                      </Form.Item>
                      <Collapse
                        size="small"
                        ghost
                        items={[
                          {
                            key: 'setup',
                            label: '在哪里找到设置码？',
                            children: (
                              <Flex vertical gap={10}>
                                <Typography.Text>
                                  打开启动时显示的链接，或粘贴 #setup= 后的设置码。链接有效期 15
                                  分钟，过期请重启服务。
                                </Typography.Text>
                                <Typography.Text code copyable>
                                  docker compose logs mio
                                </Typography.Text>
                              </Flex>
                            ),
                          },
                        ]}
                      />
                    </>
                  )}
                  <NewPasswordFields />
                </>
              ) : (
                <PasswordField current label="管理员密码" name="password" />
              )}
            </Form>
            {action.failure}
            <Button htmlType="submit" block type="primary" loading={action.busy}>
              {setup ? '设置密码并进入' : '登录'}
            </Button>
          </ConfigProvider>
          {!setup && <PasswordHelp />}
        </form>
      </Card>
    </div>
  )
}
