import { useQuery } from '@tanstack/react-query'
import {
  CheckIcon,
  CopyIcon,
  EyeIcon,
  EyeOffIcon,
  KeyRoundIcon,
  PlusIcon,
  RefreshCwIcon,
} from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, Input } from '@/components/ui/input'
import { Select } from '@/components/ui/menu'
import { Badge, Card, Spinner } from '@/components/ui/misc'
import type { IssuedMcpKey, McpKey } from '@/gen/mio/v1/mcp_key_pb'
import { api, errorMessage } from '@/lib/api'
import { clients, mcpConfig, mcpEndpoint, permissions, type McpClient } from '@/lib/mcp'
import { queryClient } from '@/lib/query'
import type { ProfileInfo } from '@/lib/types'
import { cn, copyText, formatTime, timeAgo } from '@/lib/utils'

const keyQuery = ['mcp-keys'] as const
const allProfiles = '*'
const lifetimes = [
  { value: '30', label: '30 天' },
  { value: '90', label: '90 天' },
  { value: '365', label: '1 年' },
  { value: '0', label: '永久有效' },
]

async function copy(text: string, label: string) {
  try {
    if (await copyText(text)) {
      toast.success(label === 'MCP 配置' ? '已复制 MCP 配置' : '已复制' + label)
      return true
    }
  } catch {
    // Some browsers disable programmatic clipboard access.
  }
  toast.error('复制失败，请检查浏览器权限或手动复制')
  return false
}

function KeyForm({
  profiles,
  close,
  issue,
  pending,
}: {
  profiles: ProfileInfo[]
  close: () => void
  issue: (fn: () => Promise<IssuedMcpKey>) => Promise<void>
  pending: boolean
}) {
  const [name, setName] = useState('')
  const [scope, setScope] = useState(
    () =>
      profiles.find((p) => p.id === localStorage.getItem('mio-last-profile'))?.id ??
      profiles[0]?.id ??
      allProfiles,
  )
  const [permission, setPermission] = useState<(typeof permissions)[number]['value']>('inspect')
  const [days, setDays] = useState('90')
  const selected = permissions.find((item) => item.value === permission)!
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!name.trim() || pending) return
    void issue(() =>
      api.createMcpKey(
        name.trim(),
        scope === allProfiles ? '' : scope,
        selected.access,
        Number(days),
      ),
    )
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>创建 MCP 密钥</DialogTitle>
        <DialogDescription>为每个 Agent 分别授权，便于单独撤销。</DialogDescription>
      </DialogHeader>
      <form className="grid min-w-0 gap-4" onSubmit={submit}>
        <Field label="名称" htmlFor="mcp-name">
          <Input
            id="mcp-name"
            value={name}
            onChange={(e) => setName(e.target.value)}
            autoFocus
            maxLength={60}
            autoComplete="off"
            placeholder="例如，工作电脑上的 Codex"
          />
        </Field>
        <Field label="可访问的配置" htmlFor="mcp-scope">
          <Select
            id="mcp-scope"
            value={scope}
            onChange={setScope}
            options={[
              ...profiles.map((p) => ({ value: p.id, label: p.name })),
              { value: allProfiles, label: '全部配置（含新建配置）' },
            ]}
          />
        </Field>
        <Field label="访问权限" htmlFor="mcp-access" hint={selected.hint}>
          <Select
            id="mcp-access"
            value={permission}
            onChange={setPermission}
            options={permissions.map(({ value, label }) => ({ value, label }))}
          />
        </Field>
        <Field label="有效期" htmlFor="mcp-lifetime">
          <Select id="mcp-lifetime" value={days} onChange={setDays} options={lifetimes} />
        </Field>
        <DialogFooter>
          <Button variant="outline" onClick={close} disabled={pending}>
            取消
          </Button>
          <Button type="submit" disabled={pending || !name.trim()}>
            {pending && <Spinner />}创建密钥
          </Button>
        </DialogFooter>
      </form>
    </>
  )
}

// The only place a secret lives in the UI. Never put issuance responses
// in a query, mutation cache, URL, browser storage or notifications.
function Connection({
  issued,
  endpoint,
  close,
}: {
  issued: IssuedMcpKey
  endpoint: string
  close: () => void
}) {
  const [client, setClient] = useState<McpClient>('json')
  const [visible, setVisible] = useState(false)
  const [copied, setCopied] = useState<'key' | 'config' | null>(null)
  const display = visible ? issued.secret : (issued.key?.prefix ?? 'mio_mcp_') + '••••••••'
  const config = clients.find((x) => x.value === client)!
  const copyKey = async () => {
    if (await copy(issued.secret, '密钥')) setCopied('key')
  }
  const copyConfig = async () => {
    if (await copy(mcpConfig(client, endpoint, issued.secret), 'MCP 配置')) setCopied('config')
  }
  return (
    <>
      <DialogHeader>
        <DialogTitle className="wrap-anywhere">连接「{issued.key?.name}」</DialogTitle>
        <DialogDescription>密钥仅显示一次。复制 MCP 配置时会自动包含完整密钥。</DialogDescription>
      </DialogHeader>
      <div className="grid min-w-0 gap-2">
        <div className="flex items-center justify-between">
          <h3 className="text-sm font-medium">访问密钥</h3>
          <Button
            variant="ghost"
            size="sm"
            aria-pressed={visible}
            onClick={() => setVisible(!visible)}
          >
            {visible ? <EyeOffIcon /> : <EyeIcon />}
            {visible ? '隐藏密钥' : '显示密钥'}
          </Button>
        </div>
        <div className="flex min-w-0 items-center gap-2">
          <code
            className={cn(
              'min-w-0 flex-1 rounded-md border bg-muted/50 px-3 py-2 font-mono text-xs leading-5 break-all',
              visible ? 'select-all' : 'select-none',
            )}
          >
            {display}
          </code>
          <Button variant="outline" size="sm" onClick={() => void copyKey()}>
            {copied === 'key' ? <CheckIcon /> : <CopyIcon />}复制密钥
          </Button>
        </div>
      </div>
      <div className="grid min-w-0 gap-2">
        <div className="flex items-center justify-between gap-3">
          <h3 className="text-sm font-medium">MCP 配置</h3>
          <Select<McpClient>
            aria-label="配置格式"
            size="sm"
            className="w-36"
            value={client}
            onChange={(next) => {
              setClient(next)
              setCopied(null)
            }}
            options={[...clients]}
          />
        </div>
        <pre
          className={cn(
            'min-w-0 overflow-auto rounded-lg border bg-muted/50 p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap wrap-anywhere',
            !visible && 'select-none',
          )}
        >
          {mcpConfig(client, endpoint, display)}
        </pre>
        <p className="text-xs leading-relaxed text-muted-foreground">
          复制后添加到 <code className="font-mono">{config.file}</code>
          ，请勿公开或提交含密钥的文件。
        </p>
      </div>
      <DialogFooter>
        <Button variant="outline" onClick={close}>
          完成
        </Button>
        <Button onClick={() => void copyConfig()}>
          {copied === 'config' ? <CheckIcon /> : <CopyIcon />}复制 MCP 配置
        </Button>
      </DialogFooter>
    </>
  )
}

export function McpKeys() {
  const endpoint = mcpEndpoint(window.location.origin)
  const profiles = useQuery({ queryKey: ['profiles'], queryFn: api.profiles })
  const list = useQuery({
    queryKey: keyQuery,
    queryFn: api.mcpKeys,
    staleTime: 0,
    refetchOnWindowFocus: true,
    gcTime: 0,
  })
  const [open, setOpen] = useState(false)
  const [issued, setIssued] = useState<IssuedMcpKey | null>(null)
  const [pending, setPending] = useState(false)
  const close = () => {
    if (!pending) {
      setOpen(false)
      setIssued(null)
    }
  }
  const refresh = () => void queryClient.invalidateQueries({ queryKey: keyQuery })
  const issue = async (fn: () => Promise<IssuedMcpKey>) => {
    setPending(true)
    try {
      const result = await fn()
      setIssued(result)
      setOpen(true)
      refresh()
    } catch (err) {
      toast.error(errorMessage(err))
    } finally {
      setPending(false)
    }
  }
  const rotate = async (key: McpKey) => {
    if (
      !(await confirm({
        title: '重新生成「' + key.name + '」的密钥？',
        description:
          '原密钥将立即失效。新密钥沿用原权限和配置范围，有效期重新计算。请更新客户端配置。',
        confirm: '重新生成',
        destructive: true,
      }))
    )
      return
    await issue(() => api.rotateMcpKey(key.id))
  }
  const revoke = async (key: McpKey) => {
    if (
      !(await confirm({
        title: '撤销「' + key.name + '」的密钥？',
        description: '使用此密钥的 Agent 将无法继续访问 Mio。此操作无法撤销。',
        confirm: '撤销密钥',
        destructive: true,
      }))
    )
      return
    setPending(true)
    try {
      await api.revokeMcpKey(key.id)
      refresh()
      toast.success('已撤销 MCP 密钥')
    } catch (err) {
      toast.error(errorMessage(err))
    } finally {
      setPending(false)
    }
  }
  return (
    <>
      <Card className="min-w-0 divide-y">
        <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3.5">
          <div className="min-w-0">
            <p className="text-[13px] text-muted-foreground">服务地址 · Streamable HTTP</p>
            <div className="mt-0.5 flex items-center gap-1.5">
              <code className="font-mono text-[13px] wrap-anywhere select-all">{endpoint}</code>
              <Button
                variant="ghost"
                size="icon-xs"
                aria-label="复制 MCP 服务地址"
                onClick={() => void copy(endpoint, '服务地址')}
              >
                <CopyIcon />
              </Button>
            </div>
          </div>
          <Button
            variant="outline"
            size="sm"
            onClick={() => setOpen(true)}
            disabled={pending || !profiles.data || list.isPending}
          >
            <PlusIcon />
            创建密钥
          </Button>
        </div>
        {(list.isError || profiles.isError) && (
          <div className="flex items-center justify-between gap-2 px-4 py-3 text-[13px] text-destructive">
            {errorMessage(list.error ?? profiles.error)}
            <Button
              size="sm"
              variant="ghost"
              onClick={() => {
                void list.refetch()
                void profiles.refetch()
              }}
            >
              重试
            </Button>
          </div>
        )}
        {list.isPending ? (
          <div className="grid place-items-center p-4">
            <Spinner />
          </div>
        ) : (
          !!list.data?.length && (
            <ul className="divide-y">
              {list.data.map((key) => {
                const scope = key.profileId
                  ? (profiles.data?.find((p) => p.id === key.profileId)?.name ?? '指定配置')
                  : '全部配置'
                return (
                  <li key={key.id} className="flex flex-wrap items-center gap-3 px-4 py-3">
                    <span className="grid size-9 shrink-0 place-items-center rounded-lg bg-muted text-muted-foreground">
                      <KeyRoundIcon className="size-[18px]" />
                    </span>
                    <div className="min-w-0 flex-1 basis-52">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="text-sm font-medium wrap-anywhere">{key.name}</span>
                        <Badge variant="secondary">
                          {permissions.find((p) => p.access === key.access)?.label}
                        </Badge>
                        {key.expired && <Badge variant="warning">已过期</Badge>}
                      </div>
                      <p className="mt-1 text-xs wrap-anywhere text-muted-foreground">
                        {scope} · <span className="font-mono">{key.prefix}…</span>
                      </p>
                      <p
                        className="mt-1 text-xs text-muted-foreground"
                        title={'创建于 ' + formatTime(Number(key.created))}
                      >
                        {key.lastUsed ? '最近使用 ' + timeAgo(Number(key.lastUsed)) : '从未使用'} ·{' '}
                        {key.expires ? formatTime(Number(key.expires)) + ' 到期' : '永久有效'}
                      </p>
                    </div>
                    <div className="ml-auto flex items-center gap-1">
                      <Button
                        disabled={pending}
                        variant="ghost"
                        size="sm"
                        aria-label={'重新生成密钥 ' + key.name}
                        onClick={() => void rotate(key)}
                      >
                        <RefreshCwIcon />
                        重新生成
                      </Button>
                      <Button
                        disabled={pending}
                        variant="ghost"
                        size="sm"
                        aria-label={'撤销密钥 ' + key.name}
                        onClick={() => void revoke(key)}
                      >
                        撤销
                      </Button>
                    </div>
                  </li>
                )
              })}
            </ul>
          )
        )}
      </Card>
      <Dialog
        open={open}
        onOpenChange={(value) => {
          if (!value) close()
        }}
      >
        <DialogContent className="max-w-xl" closeButton={!pending}>
          {issued ? (
            <Connection issued={issued} endpoint={endpoint} close={close} />
          ) : (
            <KeyForm profiles={profiles.data ?? []} issue={issue} pending={pending} close={close} />
          )}
        </DialogContent>
      </Dialog>
    </>
  )
}
