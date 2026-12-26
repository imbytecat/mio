import { useQuery } from '@tanstack/react-query'
import {
  BotIcon,
  CopyIcon,
  EyeIcon,
  EyeOffIcon,
  KeyRoundIcon,
  PlusIcon,
  RotateCcwKeyIcon,
  Trash2Icon,
} from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'

import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import {
  Cancel,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogFor,
  DialogHeader,
  DialogTitle,
  useHold,
} from '@/components/ui/dialog'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Facts, Item, Items } from '@/components/ui/item'
import { DropdownMenuItem, DropdownMenuSeparator, MoreMenu, Select } from '@/components/ui/menu'
import { Badge, Card, Empty, Mono, SectionHeader } from '@/components/ui/misc'
import type { IssuedMcpKey, McpKey } from '@/gen/mio/v1/mcp_key_pb'
import { api } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { complain } from '@/lib/complain'
import { lastProfile } from '@/lib/last-profile'
import { clients, mcpConfig, mcpEndpoint, permissions, type McpClient } from '@/lib/mcp'
import { queries, queryClient } from '@/lib/query'
import type { ProfileInfo } from '@/lib/types'
import { cn, formatTime, timeAgo } from '@/lib/utils'

const keyQuery = ['mcp-keys'] as const
const allProfiles = '*'
const lifetimes = [
  { value: '30', label: '30 天' },
  { value: '90', label: '90 天' },
  { value: '365', label: '1 年' },
  { value: '0', label: '永久有效' },
]

function KeyForm({
  profiles,
  issue,
  pending,
}: {
  profiles: ProfileInfo[]
  issue: (fn: () => Promise<IssuedMcpKey>) => Promise<void>
  pending: boolean
}) {
  const [name, setName] = useState('')
  const [scope, setScope] = useState(() => lastProfile(profiles)?.id ?? allProfiles)
  const [permission, setPermission] = useState<(typeof permissions)[number]['value']>('inspect')
  const [days, setDays] = useState('90')
  useHold(pending)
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
        <DialogTitle>添加 Agent</DialogTitle>
        <DialogDescription>每个 Agent 使用自己的密钥，可以单独撤销。</DialogDescription>
      </DialogHeader>
      <form className="grid min-w-0 gap-4" onSubmit={submit}>
        <Field label="名称">
          <Input
            value={name}
            onChange={(e) => setName(e.target.value)}
            autoFocus
            maxLength={60}
            autoComplete="off"
            placeholder="例如 工作电脑上的 Codex"
          />
        </Field>
        <Field label="可访问的配置">
          <Select
            value={scope}
            onChange={setScope}
            options={[
              ...profiles.map((p) => ({ value: p.id, label: p.name })),
              { value: allProfiles, label: '全部配置（含新建配置）' },
            ]}
          />
        </Field>
        <Field label="访问权限" hint={selected.hint}>
          <Select
            value={permission}
            onChange={setPermission}
            options={permissions.map(({ value, label }) => ({ value, label }))}
          />
        </Field>
        <Field label="有效期">
          <Select value={days} onChange={setDays} options={lifetimes} />
        </Field>
        <DialogFooter>
          <Cancel />
          <Button type="submit" pending={pending} disabled={!name.trim()}>
            创建密钥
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
  const display = visible ? issued.secret : (issued.key?.prefix ?? 'mio_mcp_') + '••••••••'
  const config = clients.find((x) => x.value === client)!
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
          <Button
            variant="outline"
            size="sm"
            onClick={() => void copyText(issued.secret, '已复制密钥')}
          >
            <CopyIcon />
            复制密钥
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
            onChange={setClient}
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
        <Button
          onClick={() =>
            void copyText(mcpConfig(client, endpoint, issued.secret), '已复制 MCP 配置')
          }
        >
          <CopyIcon />
          复制 MCP 配置
        </Button>
      </DialogFooter>
    </>
  )
}

const scopeOf = (key: McpKey, profiles: ProfileInfo[] | undefined) =>
  key.profileId ? (profiles?.find((p) => p.id === key.profileId)?.name ?? '指定配置') : '全部配置'

/** The agents that may use Mio over MCP, each by a key of its own. */
export function AgentSettings() {
  const endpoint = mcpEndpoint(window.location.origin)
  const profiles = useQuery(queries.profiles)
  const list = useQuery({
    queryKey: keyQuery,
    queryFn: api.mcpKeys,
    staleTime: 0,
    gcTime: 0,
  })
  // Asks for a new one, then shows the key it got.
  const [dialog, setDialog] = useState<'add' | IssuedMcpKey | null>(null)
  const [pending, setPending] = useState(false)
  const close = () => setDialog(null)
  const refresh = () => void queryClient.invalidateQueries({ queryKey: keyQuery })
  const issue = async (fn: () => Promise<IssuedMcpKey>) => {
    setPending(true)
    try {
      setDialog(await fn())
      refresh()
    } catch (err) {
      complain(err)
    } finally {
      setPending(false)
    }
  }
  const rotate = async (key: McpKey) => {
    const ok = await confirm({
      title: `重新生成「${key.name}」的密钥？`,
      description:
        '原密钥将立即失效。新密钥沿用原权限和配置范围，有效期重新计算。请更新客户端配置。',
      confirm: '重新生成',
      destructive: true,
    })
    if (ok) await issue(() => api.rotateMcpKey(key.id))
  }
  const revoke = async (key: McpKey) => {
    const ok = await confirm({
      title: `撤销「${key.name}」的密钥？`,
      description: '使用此密钥的 Agent 将无法继续访问 Mio。此操作无法撤销。',
      confirm: '撤销密钥',
      destructive: true,
    })
    if (!ok) return
    setPending(true)
    try {
      await api.revokeMcpKey(key.id)
      refresh()
      toast.success('已撤销密钥')
    } catch (err) {
      complain(err)
    } finally {
      setPending(false)
    }
  }
  const add = (
    <Button size="sm" onClick={() => setDialog('add')} disabled={pending || !profiles.data}>
      <PlusIcon />
      添加 Agent
    </Button>
  )
  return (
    <>
      <section className="grid gap-3">
        <SectionHeader
          title="Agent"
          count={list.data?.length || undefined}
          description="让 Claude Code、Codex、Cursor 等通过 MCP 查看和编辑配置。"
          actions={!!list.data?.length && add}
        />
        {!list.data || !profiles.data ? (
          <Awaiting of={[list, profiles]} className="py-6" />
        ) : list.data.length === 0 ? (
          <Card>
            <Empty icon={<BotIcon />} title="尚未接入 Agent" action={add}>
              为每个 Agent 创建一个密钥，限定它可以访问的配置和操作。
            </Empty>
          </Card>
        ) : (
          <Items>
            {list.data.map((key) => (
              <Item
                key={key.id}
                icon={KeyRoundIcon}
                name={key.name}
                marks={
                  <>
                    <Badge variant="secondary">
                      {permissions.find((p) => p.access === key.access)?.label}
                    </Badge>
                    {key.expired && <Badge variant="warning">已过期</Badge>}
                  </>
                }
                detail={
                  <Facts
                    of={[
                      scopeOf(key, profiles.data),
                      key.lastUsed ? `${timeAgo(Number(key.lastUsed))}使用` : '从未使用',
                      key.expires ? `${formatTime(Number(key.expires))} 到期` : '永久有效',
                    ]}
                  />
                }
                aside={<Mono className="text-xs">{key.prefix}…</Mono>}
                actions={
                  <MoreMenu label={`管理「${key.name}」`}>
                    <DropdownMenuItem disabled={pending} onSelect={() => void rotate(key)}>
                      <RotateCcwKeyIcon />
                      重新生成密钥
                    </DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      destructive
                      disabled={pending}
                      onSelect={() => void revoke(key)}
                    >
                      <Trash2Icon />
                      撤销密钥
                    </DropdownMenuItem>
                  </MoreMenu>
                }
              />
            ))}
          </Items>
        )}
      </section>
      <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-[13px] text-muted-foreground">
        MCP 服务地址（Streamable HTTP）
        <span className="inline-flex min-w-0 items-center gap-1">
          <Mono className="text-foreground wrap-anywhere select-all">{endpoint}</Mono>
          <Button
            variant="ghost"
            size="icon-xs"
            aria-label="复制 MCP 服务地址"
            onClick={() => void copyText(endpoint, '已复制服务地址')}
          >
            <CopyIcon />
          </Button>
        </span>
      </p>
      <DialogFor value={dialog} onClose={close}>
        {(shown) => (
          // A key shown once does not go away by a click beside it.
          <DialogContent className="max-w-xl" locked={shown !== 'add'}>
            {shown === 'add' ? (
              <KeyForm profiles={profiles.data ?? []} issue={issue} pending={pending} />
            ) : (
              <Connection issued={shown} endpoint={endpoint} close={close} />
            )}
          </DialogContent>
        )}
      </DialogFor>
    </>
  )
}
