import { Code } from '@connectrpc/connect'
import { useMutation } from '@tanstack/react-query'
import { Dialog as D } from 'radix-ui'
import { useState } from 'react'
import { useLocationProperty } from 'wouter/use-browser-location'

import logo from '@/assets/mio.svg'
import { Button } from '@/components/ui/button'
import { Field, useRefusal } from '@/components/ui/field'
import { giveBack, openerNow } from '@/components/ui/focus'
import { Input } from '@/components/ui/input'
import { Glow, Mono } from '@/components/ui/misc'
import { api, errorMessage, isCode } from '@/lib/api'
import { queries, queryClient } from '@/lib/query'

function AuthCard({
  title,
  description,
  footer,
  children,
}: {
  title: string
  description: string
  footer?: React.ReactNode
  children: React.ReactNode
}) {
  return (
    <main className="relative isolate flex min-h-full items-center justify-center overflow-hidden bg-app p-6">
      <Glow />
      <div className="w-full max-w-[22rem] pb-[8vh]">
        <div className="mb-7 flex flex-col items-center text-center">
          <img src={logo} alt="" className="mb-5 size-11 drop-shadow-sm" />
          <h1 className="text-xl font-semibold tracking-tight">{title}</h1>
          <p className="mt-1.5 text-sm text-muted-foreground">{description}</p>
        </div>
        <div className="rounded-xl bg-card p-6 shadow-panel">{children}</div>
        {footer && (
          <p className="mt-5 text-center text-xs leading-relaxed text-muted-foreground">{footer}</p>
        )}
      </div>
    </main>
  )
}

const signedIn = () =>
  queryClient.setQueryData(queries.session.queryKey, { setupRequired: false, authenticated: true })

export function Login({ again = false }: { again?: boolean }) {
  const [password, setPassword] = useState('')
  const login = useMutation({ mutationFn: () => api.login(password), onSuccess: signedIn })
  const { around } = useRefusal<HTMLFormElement>(login.error)
  return (
    <AuthCard
      title="登录 Mio"
      description={again ? '登录已过期，重新登录后继续编辑。' : 'Mihomo 订阅转换与配置管理'}
      footer={
        <>
          忘记密码？在服务器上运行{' '}
          <code className="rounded bg-foreground/[0.06] px-1 py-0.5 font-mono text-foreground/80">
            mio reset-password
          </code>
        </>
      }
    >
      <form
        ref={around}
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (password) login.mutate()
        }}
      >
        <Field label="管理员密码" error={login.error ? errorMessage(login.error) : undefined}>
          <Input
            type="password"
            autoComplete="current-password"
            autoFocus
            value={password}
            onChange={(e) => {
              setPassword(e.target.value)
              login.reset()
            }}
          />
        </Field>
        <Button type="submit" disabled={!password || login.isPending}>
          {login.isPending ? '正在登录…' : '登录'}
        </Button>
      </form>
    </AuthCard>
  )
}

/** Covers the page when the session has ended, with all that is being filled in still behind it. */
export function LoginAgain() {
  const [from] = useState(openerNow)
  const stay = (e: Event) => e.preventDefault()
  return (
    <D.Root open>
      <D.Portal>
        <D.Content
          className="fixed inset-0 z-50 overflow-y-auto bg-app outline-none"
          aria-describedby={undefined}
          onEscapeKeyDown={stay}
          onInteractOutside={stay}
          onCloseAutoFocus={(e) => giveBack(e, from)}
        >
          <D.Title className="sr-only">登录已过期</D.Title>
          <Login again />
        </D.Content>
      </D.Portal>
    </D.Root>
  )
}

/** The code of the setup link, which may be opened where this page already is. */
const setupCode = () => new URLSearchParams(location.hash.slice(1)).get('setup') ?? ''

export function Setup() {
  const code = useLocationProperty(setupCode)
  const [password, setPassword] = useState('')
  const [again, setAgain] = useState('')
  const setup = useMutation({ mutationFn: () => api.setup(code, password), onSuccess: signedIn })
  const { around } = useRefusal<HTMLFormElement>(setup.error)
  const mismatch = again !== '' && again !== password
  const unfit = isCode(setup.error, Code.InvalidArgument)

  if (!code) {
    return (
      <AuthCard title="欢迎使用 Mio" description="首次启动需要设置管理员密码">
        <div className="grid gap-3 text-sm leading-relaxed text-muted-foreground">
          <p>
            请打开 Mio 启动时在终端或容器日志中输出的初始化链接。链接有效期为 15 分钟，过期后请重启
            Mio 获取新链接。
          </p>
          <p>
            如果链接中的地址无法访问，请把 <Mono>#setup=</Mono> 之前的部分换成{' '}
            <Mono className="wrap-anywhere">{location.origin}/</Mono>
          </p>
        </div>
      </AuthCard>
    )
  }
  return (
    <AuthCard title="欢迎使用 Mio" description="设置管理员密码">
      <form
        ref={around}
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (password && !mismatch) setup.mutate()
        }}
      >
        <Field label="新密码" hint="8 到 128 个字符" error={unfit && errorMessage(setup.error)}>
          <Input
            type="password"
            autoComplete="new-password"
            autoFocus
            value={password}
            onChange={(e) => {
              setPassword(e.target.value)
              setup.reset()
            }}
          />
        </Field>
        <Field label="确认密码" error={mismatch && '两次输入不一致'}>
          <Input
            type="password"
            autoComplete="new-password"
            value={again}
            onChange={(e) => setAgain(e.target.value)}
          />
        </Field>
        {setup.error && !unfit && (
          <p role="alert" className="text-sm text-destructive">
            {errorMessage(setup.error)}
          </p>
        )}
        <Button type="submit" disabled={!password || !again || mismatch || setup.isPending}>
          {setup.isPending ? '正在设置…' : '设置密码并进入'}
        </Button>
      </form>
    </AuthCard>
  )
}
