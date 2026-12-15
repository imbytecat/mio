import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'

import logo from '@/assets/mio.svg'
import { Button } from '@/components/ui/button'
import { Field, Input } from '@/components/ui/input'
import { Glow } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { queryClient } from '@/lib/query'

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
    <div className="relative isolate flex min-h-full items-center justify-center overflow-hidden bg-app p-6">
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
    </div>
  )
}

function signedIn() {
  // Keep the session query itself: the app is subscribed to it and re-renders on the update.
  queryClient.removeQueries({ predicate: (q) => q.queryKey[0] !== 'session' })
  queryClient.setQueryData(['session'], { setupRequired: false, authenticated: true })
}

export function Login() {
  const [password, setPassword] = useState('')
  const login = useMutation({ mutationFn: () => api.login(password), onSuccess: signedIn })
  return (
    <AuthCard
      title="登录 Mio"
      description="Mihomo 配置管理"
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
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (password) login.mutate()
        }}
      >
        <Field
          label="管理员密码"
          htmlFor="password"
          error={login.error ? errorMessage(login.error) : undefined}
        >
          <Input
            id="password"
            type="password"
            autoComplete="current-password"
            autoFocus
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            aria-invalid={login.isError}
          />
        </Field>
        <Button type="submit" disabled={!password || login.isPending}>
          {login.isPending ? '正在登录…' : '登录'}
        </Button>
      </form>
    </AuthCard>
  )
}

export function Setup() {
  const code = new URLSearchParams(location.hash.slice(1)).get('setup') ?? ''
  const [password, setPassword] = useState('')
  const [again, setAgain] = useState('')
  const setup = useMutation({ mutationFn: () => api.setup(code, password), onSuccess: signedIn })
  const mismatch = again !== '' && again !== password

  if (!code) {
    return (
      <AuthCard title="欢迎使用 Mio" description="首次启动需要设置管理员密码">
        <p className="text-sm leading-relaxed text-muted-foreground">
          请打开 Mio 启动时在终端或日志里打印的设置链接（带有{' '}
          <code className="font-mono">#setup=</code>
          ）。链接 15 分钟内有效，过期后重启 Mio 即可获得新的链接。
        </p>
      </AuthCard>
    )
  }
  return (
    <AuthCard title="欢迎使用 Mio" description="设置管理员密码后开始使用">
      <form
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (password && !mismatch) setup.mutate()
        }}
      >
        <Field label="新密码" htmlFor="pw" hint="8 到 128 个字符">
          <Input
            id="pw"
            type="password"
            autoComplete="new-password"
            autoFocus
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
        <Field
          label="再次输入"
          htmlFor="pw2"
          error={mismatch ? '两次输入不一致' : setup.error ? errorMessage(setup.error) : undefined}
        >
          <Input
            id="pw2"
            type="password"
            autoComplete="new-password"
            value={again}
            onChange={(e) => setAgain(e.target.value)}
            aria-invalid={mismatch}
          />
        </Field>
        <Button type="submit" disabled={!password || !again || mismatch || setup.isPending}>
          {setup.isPending ? '正在设置…' : '设置密码并进入'}
        </Button>
      </form>
    </AuthCard>
  )
}
