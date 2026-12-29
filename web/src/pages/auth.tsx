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
import { Glow } from '@/components/ui/misc'
import { api, errorMessage, isCode } from '@/lib/api'
import { knownSession, setAuthenticated } from '@/lib/query'

function AuthCard({
  title,
  description,
  footer,
  children,
}: {
  title: string
  description?: string | undefined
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
          {description && <p className="mt-1.5 text-sm text-muted-foreground">{description}</p>}
        </div>
        <div className="rounded-xl bg-card p-6 shadow-panel">{children}</div>
        {footer && (
          <p className="mt-5 text-center text-xs leading-relaxed text-muted-foreground">{footer}</p>
        )}
      </div>
    </main>
  )
}

/** Something to run on the server. */
const Command = ({ children }: { children: React.ReactNode }) => (
  <code className="rounded bg-foreground/[0.06] px-1 py-0.5 font-mono text-foreground/80">
    {children}
  </code>
)

const signedIn = () => setAuthenticated(true)

export function Login({ again = false }: { again?: boolean }) {
  const [password, setPassword] = useState('')
  const login = useMutation({ mutationFn: () => api.login(password), onSuccess: signedIn })
  const { around } = useRefusal<HTMLFormElement>(login.error)
  return (
    <AuthCard
      title="登录 Mio"
      description={again ? '登录已过期，请重新登录' : undefined}
      footer={
        <>
          忘记密码？在服务器上运行 <Command>{knownSession()?.resetCommand}</Command>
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
        <Button type="submit" pending={login.isPending} disabled={!password}>
          登录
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

/** What the link to set Mio up by ends with. It may be opened where this page already is. */
const SETUP = /#setup=(\S+)/
const linkedCode = () => SETUP.exec(location.hash)?.[1] ?? ''

function SetupForm({ linked }: { linked: string }) {
  const [code, setCode] = useState(linked)
  // A link brings its code along, which is only shown when it is not right.
  const [asking, setAsking] = useState(!linked)
  const [password, setPassword] = useState('')
  const [again, setAgain] = useState('')
  const setup = useMutation({
    mutationFn: () => api.setup(code, password),
    onSuccess: signedIn,
    onError: (err) => isCode(err, Code.Unauthenticated) && setAsking(true),
  })
  const { around } = useRefusal<HTMLFormElement>(setup.error)
  const mismatch = again !== '' && again !== password
  const wrongCode = isCode(setup.error, Code.Unauthenticated)
  const unfit = isCode(setup.error, Code.InvalidArgument)
  const { logCommand } = knownSession() ?? {}
  return (
    <form
      ref={around}
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (code && password && !mismatch) setup.mutate()
      }}
    >
      {asking && (
        <Field
          label="初始化码"
          hint={
            logCommand ? (
              <>
                在启动日志中，运行 <Command>{logCommand}</Command> 查看
              </>
            ) : (
              '在启动日志中'
            )
          }
          error={wrongCode && errorMessage(setup.error)}
        >
          <Input
            autoFocus
            autoComplete="off"
            autoCapitalize="characters"
            spellCheck={false}
            className="font-mono"
            value={code}
            onChange={(e) => {
              // The log may have a link with the code in it.
              setCode(SETUP.exec(e.target.value)?.[1] ?? e.target.value)
              setup.reset()
            }}
            placeholder="XXXX-XXXX-XXXX"
          />
        </Field>
      )}
      <Field label="管理员密码" hint="8 到 128 个字符" error={unfit && errorMessage(setup.error)}>
        <Input
          type="password"
          autoComplete="new-password"
          autoFocus={!asking}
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
      {setup.error && !wrongCode && !unfit && (
        <p role="alert" className="text-sm text-destructive">
          {errorMessage(setup.error)}
        </p>
      )}
      <Button
        type="submit"
        pending={setup.isPending}
        disabled={!code || !password || !again || mismatch}
      >
        设置密码
      </Button>
    </form>
  )
}

export function Setup() {
  const linked = useLocationProperty(linkedCode)
  return (
    <AuthCard title="欢迎使用 Mio" description="设置管理员密码">
      <SetupForm key={linked} linked={linked} />
    </AuthCard>
  )
}
