import { Code } from '@connectrpc/connect'
import { useMutation, useQuery } from '@tanstack/react-query'
import {
  DownloadIcon,
  LaptopIcon,
  TabletIcon,
  GlobeIcon,
  BotIcon,
  RefreshCwIcon,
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
import { McpKeys } from '@/components/mcp-keys'
import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import { Field, Input } from '@/components/ui/input'
import { Segmented, type Option } from '@/components/ui/menu'
import { Badge, Card, Spinner } from '@/components/ui/misc'
import { api, isCode, errorMessage } from '@/lib/api'
import { clientLabel } from '@/lib/client'
import { queryClient } from '@/lib/query'
import { setTheme, useTheme, type Theme } from '@/lib/theme'
import type { BrowserSession } from '@/lib/types'
import { formatTime, timeAgo } from '@/lib/utils'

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
        <p className="text-xs text-muted-foreground">仅对当前浏览器生效。</p>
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
      void queryClient.invalidateQueries({ queryKey: ['mcp-keys'] })
      toast.success('已修改密码', { description: '其他浏览器已退出登录，所有 MCP 密钥已撤销。' })
    },
    onError: (err) => {
      const message = errorMessage(err)
      if (isCode(err, Code.ResourceExhausted) || isCode(err, Code.PermissionDenied)) {
        setErrors({ current: message })
      } else if (isCode(err, Code.InvalidArgument)) setErrors({ next: message })
      else toast.error(message)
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
          hint="8 到 128 个字符。修改密码会退出其他会话并撤销全部 MCP 密钥。"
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
        <Field label="确认新密码" htmlFor="password-again" error={errors.again}>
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

const deviceIcons = {
  desktop: LaptopIcon,
  mobile: SmartphoneIcon,
  tablet: TabletIcon,
  bot: BotIcon,
  unknown: GlobeIcon,
}

function SessionRow({
  session,
  pending,
  onRevoke,
}: {
  session: BrowserSession
  pending: boolean
  onRevoke: () => void
}) {
  const Icon = deviceIcons[session.client?.type] ?? GlobeIcon
  const title = clientLabel(session.client, '未知浏览器')
  return (
    <li className="flex items-center gap-3 px-4 py-3">
      <span className="grid size-9 shrink-0 place-items-center rounded-lg bg-muted text-muted-foreground">
        <Icon className="size-[18px]" />
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <span className="break-words text-sm font-medium">{title}</span>
          {session.current && <Badge variant="secondary">当前浏览器</Badge>}
        </div>
        <div className="mt-1 flex flex-wrap gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
          <span title={formatTime(session.created)}>{formatTime(session.created)} 登录</span>
          {!session.current && !!session.lastActive && (
            <span title={formatTime(session.lastActive)}>
              最近活动 · {timeAgo(session.lastActive)}
            </span>
          )}
          <span>最晚 {formatTime(session.expires)} 失效</span>
        </div>
      </div>
      {!session.current && (
        <Button
          variant="ghost"
          size="sm"
          aria-label={'退出 ' + title + ' 会话'}
          disabled={pending}
          onClick={onRevoke}
        >
          退出
        </Button>
      )}
    </li>
  )
}

function Backup() {
  const input = useRef<HTMLInputElement>(null)
  const restore = useMutation({
    mutationFn: (file: File) => api.restoreBackup(file),
    onSuccess: (counts) => {
      void queryClient.invalidateQueries()
      toast.success('已从备份恢复', {
        description: `${counts.profiles} 份配置、${counts.sources} 个节点来源、${counts.ruleSets} 个规则集、${counts.links} 条订阅链接。订阅和规则列表会在后台重新下载。`,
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
        '恢复备份将覆盖当前配置、节点库、规则库和订阅链接，且无法撤销。备份中的链接将恢复有效，其余链接将失效。仅授权给指定配置的 MCP 密钥将被撤销。管理员密码和登录状态不受影响。',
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
  const sessions = useQuery({
    queryKey: ['sessions'],
    queryFn: api.sessions,
    staleTime: 0,
    refetchOnWindowFocus: true,
    gcTime: 0,
  })
  const list = sessions.data ?? []
  const others = list.filter((s) => !s.current)

  const revoke = useMutation({
    mutationFn: async (id: string | null) => {
      if (id === null) return (await api.revokeOtherSessions()).revoked
      await api.revokeSession(id)
      return 1
    },
    onSuccess: (count, id) => {
      queryClient.setQueryData<BrowserSession[]>(['sessions'], (current) =>
        current?.filter((s) => (id === null ? s.current : s.id !== id)),
      )
      toast.success(count ? '已注销 ' + count + ' 个会话' : '暂无其他登录会话')
    },
    onError: (err) => toast.error(errorMessage(err)),
    onSettled: () => void queryClient.invalidateQueries({ queryKey: ['sessions'] }),
  })

  const revokeOthers = async () => {
    const ok = await confirm({
      title: '退出所有其他会话？',
      description: '其他浏览器需要重新登录。当前会话和设备订阅链接不受影响。',
      confirm: '退出其他会话',
      destructive: true,
    })
    if (ok) revoke.mutate(null)
  }

  return (
    <Section
      title="登录会话"
      description="连续 7 天未活动或登录满 30 天后，会话自动失效。"
      action={
        <div className="flex items-center gap-1.5">
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label="刷新登录会话"
            disabled={sessions.isFetching || revoke.isPending}
            onClick={() => void sessions.refetch()}
          >
            <RefreshCwIcon className={sessions.isFetching ? 'animate-spin' : ''} />
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={!others.length || revoke.isPending || sessions.isError}
            onClick={revokeOthers}
          >
            <LogOutIcon />
            退出其他会话
          </Button>
        </div>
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
          <ul className="divide-y">
            {list.map((s) => (
              <SessionRow
                key={s.id}
                session={s}
                pending={revoke.isPending}
                onRevoke={() => revoke.mutate(s.id)}
              />
            ))}
          </ul>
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
        description="拖动可调整配置菜单中的显示顺序。"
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
      <Section title="MCP 接入" description="为 Agent 创建访问密钥，限定可访问的配置和操作。">
        <McpKeys />
      </Section>
      <Section title="修改密码">
        <PasswordForm />
      </Section>
      <Sessions />
      <Backup />
    </div>
  )
}
