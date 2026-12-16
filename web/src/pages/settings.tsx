import { useMutation, useQuery } from '@tanstack/react-query'
import {
  DownloadIcon,
  LaptopIcon,
  LogOutIcon,
  MonitorIcon,
  MoonIcon,
  PlusIcon,
  SmartphoneIcon,
  SunIcon,
  UploadIcon,
} from 'lucide-react'
import { useRef, useState, type FormEvent, type ReactNode } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'

import { ProfileManager } from '@/components/distribution/profile-manager'
import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import { Field, Input } from '@/components/ui/input'
import { Segmented, type Option } from '@/components/ui/menu'
import { Badge, Card, Spinner } from '@/components/ui/misc'
import { api, ApiError, errorMessage } from '@/lib/api'
import { queryClient } from '@/lib/query'
import { setTheme, useTheme, type Theme } from '@/lib/theme'
import type { BrowserSession } from '@/lib/types'
import { formatDate, timeAgo } from '@/lib/utils'

function Section({
  title,
  description,
  action,
  children,
}: {
  title: ReactNode
  description?: ReactNode
  action?: ReactNode
  children: ReactNode
}) {
  return (
    <section className="grid gap-3">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0">
          <h2 className="text-sm font-medium">{title}</h2>
          {description && (
            <p className="mt-0.5 text-[13px] leading-relaxed text-muted-foreground">
              {description}
            </p>
          )}
        </div>
        {action}
      </div>
      {children}
    </section>
  )
}

const THEMES: Option<Theme>[] = [
  {
    value: 'system',
    label: (
      <>
        <MonitorIcon />
        跟随系统
      </>
    ),
  },
  {
    value: 'light',
    label: (
      <>
        <SunIcon />
        浅色
      </>
    ),
  },
  {
    value: 'dark',
    label: (
      <>
        <MoonIcon />
        深色
      </>
    ),
  },
]

function Appearance() {
  const theme = useTheme((s) => s.theme)
  return (
    <Card className="flex flex-wrap items-center justify-between gap-3 px-4 py-3.5">
      <div>
        <p className="text-sm">主题</p>
        <p className="text-xs text-muted-foreground">只在这个浏览器生效。</p>
      </div>
      <Segmented value={theme} onChange={setTheme} options={THEMES} />
    </Card>
  )
}

interface PasswordErrors {
  current?: string | undefined
  next?: string | undefined
  again?: string | undefined
}

function PasswordForm() {
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [again, setAgain] = useState('')
  const [errors, setErrors] = useState<PasswordErrors>({})

  const change = useMutation({
    mutationFn: () => api.changePassword(current, next),
    onSuccess: () => {
      setCurrent('')
      setNext('')
      setAgain('')
      setErrors({})
      void queryClient.invalidateQueries({ queryKey: ['sessions'] })
      toast.success('已修改密码', { description: '其他浏览器已退出登录，需要用新密码重新登录。' })
    },
    onError: (err) => {
      const message = errorMessage(err)
      if (err instanceof ApiError && err.status === 429) setErrors({ current: message })
      else if (err instanceof ApiError && err.status === 400) {
        setErrors(message.startsWith('当前密码') ? { current: message } : { next: message })
      } else toast.error(message)
    },
  })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const found: PasswordErrors = {}
    // Characters as the server counts them (code points).
    const length = Array.from(next).length
    if (!current) found.current = '请输入当前密码'
    if (length < 8 || length > 128 || !next.trim()) {
      found.next = '新密码需要 8 到 128 个字符，不能全是空白'
    } else if (next === current) found.next = '新密码须与当前密码不同'
    if (!found.next && again !== next) found.again = '两次输入的新密码不一致'
    setErrors(found)
    if (Object.keys(found).length === 0) change.mutate()
  }

  return (
    <Card>
      <form className="grid max-w-sm gap-4 p-4" onSubmit={submit} noValidate>
        <Field label="当前密码" htmlFor="password-current" error={errors.current}>
          <Input
            id="password-current"
            type="password"
            autoComplete="current-password"
            value={current}
            aria-invalid={Boolean(errors.current)}
            onChange={(e) => {
              setCurrent(e.target.value)
              setErrors((x) => ({ ...x, current: undefined }))
            }}
          />
        </Field>
        <Field
          label="新密码"
          htmlFor="password-next"
          error={errors.next}
          hint="8 到 128 个字符。修改后，其他浏览器会退出登录。"
        >
          <Input
            id="password-next"
            type="password"
            autoComplete="new-password"
            value={next}
            aria-invalid={Boolean(errors.next)}
            onChange={(e) => {
              setNext(e.target.value)
              setErrors((x) => ({ ...x, next: undefined }))
            }}
          />
        </Field>
        <Field label="再输入一次新密码" htmlFor="password-again" error={errors.again}>
          <Input
            id="password-again"
            type="password"
            autoComplete="new-password"
            value={again}
            aria-invalid={Boolean(errors.again)}
            onChange={(e) => {
              setAgain(e.target.value)
              setErrors((x) => ({ ...x, again: undefined }))
            }}
          />
        </Field>
        <div>
          <Button type="submit" disabled={change.isPending || !current || !next || !again}>
            {change.isPending && <Spinner className="text-current" />}
            修改密码
          </Button>
        </div>
      </form>
    </Card>
  )
}

const MOBILE = /android|iphone|ipad|ios|mobile/i

function SessionRow({
  session,
  pending,
  onRevoke,
}: {
  session: BrowserSession
  pending: boolean
  onRevoke: () => void
}) {
  const Icon = MOBILE.test(session.device) ? SmartphoneIcon : LaptopIcon
  return (
    <div className="flex items-center gap-3 px-4 py-3">
      <Icon className="size-4 shrink-0 text-muted-foreground" />
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <span className="truncate text-sm">{session.device || '未知设备'}</span>
          {session.current && <Badge variant="secondary">当前浏览器</Badge>}
        </div>
        <p className="mt-0.5 text-xs text-muted-foreground">
          {timeAgo(session.created)}登录 · 有效期至 {formatDate(session.expires)}
        </p>
      </div>
      {!session.current && (
        <Button variant="ghost" size="sm" disabled={pending} onClick={onRevoke}>
          退出
        </Button>
      )}
    </div>
  )
}

function Backup() {
  const input = useRef<HTMLInputElement>(null)
  const restore = useMutation({
    mutationFn: (file: File) => api.restoreBackup(file),
    onSuccess: (counts) => {
      void queryClient.invalidateQueries()
      toast.success('已从备份恢复', {
        description: `${counts.profiles} 份配置、节点库里的 ${counts.sources} 项、${counts.ruleSets} 个规则集合、${counts.links} 条订阅链接。订阅和规则列表会在后台重新下载。`,
      })
      navigate('/')
    },
    onError: (err) => toast.error(errorMessage(err)),
  })

  const pick = async (file: File | undefined) => {
    if (input.current) input.current.value = ''
    if (!file) return
    const ok = await confirm({
      title: '从备份恢复？',
      description:
        '当前的配置、节点库、规则库和订阅链接会被备份里的替换，无法撤销。备份里的订阅链接恢复后可以继续使用，不在备份里的当前链接会失效。登录密码和登录状态不受影响。',
      confirm: '替换并恢复',
      destructive: true,
    })
    if (ok) restore.mutate(file)
  }

  return (
    <Section
      title="备份"
      description="备份包含配置（含历史版本）、节点库、规则库和订阅链接，不含登录密码和已下载的订阅、规则列表。"
    >
      <Card className="flex flex-wrap items-center gap-3 px-4 py-3.5">
        <Button variant="outline" size="sm" asChild>
          <a href="/api/backup" download>
            <DownloadIcon />
            下载备份
          </a>
        </Button>
        <Button
          variant="outline"
          size="sm"
          disabled={restore.isPending}
          onClick={() => input.current?.click()}
        >
          {restore.isPending ? <Spinner className="text-current" /> : <UploadIcon />}
          从备份恢复
        </Button>
        <input
          ref={input}
          type="file"
          accept=".sqlite"
          className="hidden"
          onChange={(e) => void pick(e.target.files?.[0])}
        />
      </Card>
    </Section>
  )
}

function Sessions() {
  const sessions = useQuery({ queryKey: ['sessions'], queryFn: api.sessions })
  const list = sessions.data ?? []
  const others = list.filter((s) => !s.current)

  const revoke = useMutation({
    mutationFn: (ids: string[]) => Promise.all(ids.map((id) => api.revokeSession(id))),
    onSuccess: (_, ids) => {
      queryClient.setQueryData<BrowserSession[]>(['sessions'], (current) =>
        current?.filter((s) => !ids.includes(s.id)),
      )
      toast.success(ids.length > 1 ? `已退出 ${ids.length} 个浏览器` : '已退出这个浏览器')
    },
    onError: (err) => toast.error(errorMessage(err)),
    onSettled: () => void queryClient.invalidateQueries({ queryKey: ['sessions'] }),
  })

  const revokeOthers = async () => {
    const ok = await confirm({
      title: `退出其他 ${others.length} 个浏览器？`,
      description: '这些浏览器需要重新输入密码才能登录。当前浏览器不受影响。',
      confirm: '全部退出',
      destructive: true,
    })
    if (ok) revoke.mutate(others.map((s) => s.id))
  }

  return (
    <Section
      title="登录的浏览器"
      description="怀疑密码泄露时，先修改密码，其他浏览器会一并退出。"
      action={
        others.length > 1 && (
          <Button variant="outline" size="sm" disabled={revoke.isPending} onClick={revokeOthers}>
            <LogOutIcon />
            退出其他浏览器
          </Button>
        )
      }
    >
      <Card className="overflow-hidden">
        {sessions.isPending ? (
          <div className="flex justify-center py-6">
            <Spinner />
          </div>
        ) : sessions.isError ? (
          <p className="px-4 py-3 text-sm text-muted-foreground">
            无法加载：{errorMessage(sessions.error)}
          </p>
        ) : (
          <div className="divide-y">
            {list.map((s) => (
              <SessionRow
                key={s.id}
                session={s}
                pending={revoke.isPending}
                onRevoke={() => revoke.mutate([s.id])}
              />
            ))}
          </div>
        )}
      </Card>
    </Section>
  )
}

export function ProfilesPage() {
  return (
    <div className="mx-auto grid max-w-4xl gap-8 px-4 py-6 md:px-6">
      <Section
        title="配置"
        description="拖动左侧把手调整顺序，切换配置的菜单按这个顺序显示。"
        action={
          <Button variant="outline" size="sm" onClick={() => navigate('/new')}>
            <PlusIcon />
            新建配置
          </Button>
        }
      >
        <ProfileManager />
      </Section>
    </div>
  )
}

export function SettingsPage() {
  return (
    <div className="mx-auto grid max-w-4xl gap-8 px-4 py-6 md:px-6">
      <Section title="外观">
        <Appearance />
      </Section>
      <Section title="修改密码">
        <PasswordForm />
      </Section>
      <Sessions />
      <Backup />
    </div>
  )
}
