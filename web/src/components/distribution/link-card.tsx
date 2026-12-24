import { useMutation, useQuery } from '@tanstack/react-query'
import {
  CopyIcon,
  EyeIcon,
  HistoryIcon,
  PencilIcon,
  QrCodeIcon,
  RotateCcwKeyIcon,
  SquareArrowOutUpRightIcon,
  SmartphoneIcon,
  Trash2Icon,
  TriangleAlertIcon,
} from 'lucide-react'
import { useState } from 'react'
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
import {
  DropdownMenuItem,
  DropdownMenuSeparator,
  MoreMenu,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Segmented,
  Select,
  Tooltip,
} from '@/components/ui/menu'
import { Card, Empty, Loading, Mono, Spinner } from '@/components/ui/misc'
import { api, errorMessage, linkURL } from '@/lib/api'
import { clientLabel } from '@/lib/client'
import { copyText } from '@/lib/clipboard'
import { queries, queryClient } from '@/lib/query'
import type { Link, Target } from '@/lib/types'
import { cn, formatTime, timeAgo } from '@/lib/utils'
import { useEditor } from '@/store/editor'

import { NameEditor } from './name-editor'
import { OutputPreview } from './output-preview'
import { QRCode } from './qr-code'
import { askedFor, fetchCommand, installURL, useTargets } from './targets'

export function isLoopback() {
  return ['localhost', '[::1]'].includes(location.hostname) || location.hostname.startsWith('127.')
}

function setLinks(profileId: string, change: (list: Link[]) => Link[]) {
  queryClient.setQueryData(queries.links(profileId).queryKey, (list) => list && change(list))
}

const replaceLink = (next: Link) =>
  setLinks(next.profile, (list) => list.map((l) => (l.id === next.id ? next : l)))

const copyLink = (url: string, target?: Target) =>
  copyText(url, target ? `已复制 ${target.name} 订阅链接` : '已复制链接')

const copyCommand = (command: string) => copyText(command, '已复制命令')

/** A token as shown on the screen, where others may see it. */
const shortened = (token: string) => `${token.slice(0, 6)}…`

/**
 * A link in one of the formats: the one its device asked for last, or the
 * default one, until another is chosen.
 */
function useFormat(link: Link) {
  const targets = useTargets().data ?? []
  const name = useEditor((s) => s.name)
  const [chosen, choose] = useState('')
  const last = link.lastVisit?.kind === 'config' ? link.lastVisit.name : ''
  const target = targets.find((t) => t.id === (chosen || last)) ?? targets[0]
  // The default format needs no ?format=.
  const format = target && target !== targets[0] ? target.id : ''
  const url = linkURL(link.token, format)
  const install = target && installURL(target, url, name)
  return {
    targets,
    target,
    choose,
    format,
    url,
    install,
    // Clients of the default format scan the link itself, others what opens them.
    scan: format ? install : url,
    command: target && fetchCommand(target, url),
  }
}

const commandHint = (target: Target) =>
  `在设备上以 root 运行，下载配置并让 ${target.name} 重新加载。加入定时任务可以自动更新。`

/** The command for a client that takes in no links; a click copies it. */
function Command({ command, token }: { command: string; token: string }) {
  return (
    <button
      type="button"
      onClick={() => void copyCommand(command)}
      title="复制命令"
      className="flex min-w-0 items-start gap-2 rounded-md border bg-muted/40 px-2.5 py-2 text-left transition-colors hover:bg-muted"
    >
      <Mono className="min-w-0 flex-1 text-xs leading-relaxed wrap-anywhere text-muted-foreground">
        {command.replace(token, shortened(token))}
      </Mono>
      <CopyIcon className="mt-0.5 size-3.5 shrink-0 text-muted-foreground" />
    </button>
  )
}

/** How devices use the link; a device refused since the last update shows first. */
function Usage({
  link,
  targets,
  onHistory,
}: {
  link: Link
  targets: Target[]
  onHistory: () => void
}) {
  const last = link.lastVisit
  const refused = last?.error && last.at >= link.lastUsed ? last : undefined
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      {refused ? (
        <span className="flex min-w-0 items-center gap-1 text-warning" title={refused.error}>
          <TriangleAlertIcon className="size-3.5 shrink-0" />
          <span className="truncate">
            {timeAgo(refused.at)}获取失败 · {askedFor(refused, targets)}：{refused.error}
          </span>
        </span>
      ) : link.uses > 0 ? (
        <span className="truncate">
          {timeAgo(link.lastUsed)}获取 {last?.kind === 'config' ? askedFor(last, targets) : '配置'}{' '}
          · 共 {link.uses} 次
        </span>
      ) : (
        <span className="truncate">等待首次获取</span>
      )}
      {last && (
        <>
          <span aria-hidden>·</span>
          <button
            type="button"
            onClick={onHistory}
            className="shrink-0 text-foreground/80 underline decoration-border underline-offset-2 hover:text-foreground hover:decoration-foreground"
          >
            访问记录
          </button>
        </>
      )}
    </span>
  )
}

export function LinkCard({ link }: { link: Link }) {
  // Without a version devices get no config at all.
  const published = useEditor((s) => s.publishedNumber !== null)
  const { targets, target, choose, format, url, install, scan, command } = useFormat(link)
  const [editing, setEditing] = useState(false)
  const [preview, setPreview] = useState(false)
  const [history, setHistory] = useState(false)

  const rename = useMutation({
    mutationFn: (label: string) => api.renameLink(link.id, label),
    onSuccess: replaceLink,
    onError: (err) => toast.error(errorMessage(err)),
  })

  const rotate = useMutation({
    mutationFn: () => api.rotateLink(link.id),
    onSuccess: (next) => {
      replaceLink(next)
      toast.success('已重置订阅链接', {
        description: '旧地址已失效，请在设备上重新导入。',
        action: {
          label: '复制新地址',
          onClick: () => void copyLink(linkURL(next.token, format), target),
        },
      })
    },
    onError: (err) => toast.error(errorMessage(err)),
  })

  const remove = useMutation({
    mutationFn: () => api.deleteLink(link.id),
    onSuccess: () => {
      setLinks(link.profile, (list) => list.filter((l) => l.id !== link.id))
      void queryClient.invalidateQueries(queries.profiles)
      toast.success('已删除链接')
    },
    onError: (err) => toast.error(errorMessage(err)),
  })

  const askRotate = async () => {
    const ok = await confirm({
      title: '重置订阅链接？',
      description: '原链接将立即失效。已关联的设备需重新导入新链接。',
      confirm: '重置链接',
      destructive: true,
    })
    if (ok) rotate.mutate()
  }

  const askRemove = async () => {
    const ok = await confirm({
      title: `删除链接「${link.label}」？`,
      description: '使用此链接的设备将无法继续更新配置。',
      confirm: '删除',
      destructive: true,
    })
    if (ok) remove.mutate()
  }

  return (
    <Card className="p-4">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <span className="grid size-9 place-items-center rounded-xl bg-brand/10 text-brand">
          <SmartphoneIcon className="size-4" />
        </span>
        <div className="min-w-0 flex-1">
          {editing ? (
            <NameEditor
              label="设备名称"
              className="w-48"
              initial={link.label}
              onCancel={() => setEditing(false)}
              onSave={(label) => {
                setEditing(false)
                rename.mutate(label)
              }}
            />
          ) : (
            <button
              type="button"
              onClick={() => setEditing(true)}
              className="group flex max-w-full items-center gap-1.5 text-left font-medium"
            >
              <span className="truncate">{link.label}</span>
              <PencilIcon className="size-3.5 shrink-0 text-muted-foreground opacity-0 group-hover:opacity-100" />
            </button>
          )}
          <div className="mt-0.5 text-xs text-muted-foreground">
            <Usage link={link} targets={targets} onHistory={() => setHistory(true)} />
          </div>
        </div>
        <MoreMenu>
          <DropdownMenuItem onSelect={() => setEditing(true)}>
            <PencilIcon />
            重命名
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => setHistory(true)}>
            <HistoryIcon />
            访问记录
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => void askRotate()}>
            <RotateCcwKeyIcon />
            重置链接
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem destructive onSelect={() => void askRemove()}>
            <Trash2Icon />
            删除
          </DropdownMenuItem>
        </MoreMenu>
      </div>

      <div className="mt-3 flex flex-wrap items-center gap-2">
        <div className="flex h-8 min-w-0 basis-full items-center rounded-md border bg-muted/40 md:flex-1">
          {target && targets.length > 1 && (
            <Select
              size="sm"
              aria-label="输出格式"
              className="w-auto"
              value={target.id}
              onChange={choose}
              options={targets.map((t) => ({ value: t.id, label: t.name }))}
            />
          )}
          <button
            type="button"
            onClick={() => void copyLink(url, target)}
            className="flex h-full min-w-0 flex-1 items-center gap-2 rounded-md px-2.5 text-left transition-colors hover:bg-muted"
            title="复制完整链接"
          >
            <Mono className="truncate text-muted-foreground">{`${location.host}/sub/${shortened(link.token)}`}</Mono>
            <CopyIcon className="ml-auto size-3.5 shrink-0 text-muted-foreground" />
          </button>
        </div>
        <Button size="sm" variant="outline" onClick={() => void copyLink(url, target)}>
          <CopyIcon />
          复制
        </Button>
        {scan && (
          <Popover>
            <PopoverTrigger asChild>
              <Button size="sm" variant="outline">
                <QrCodeIcon />
                二维码
              </Button>
            </PopoverTrigger>
            <PopoverContent align="end" className="grid w-64 justify-items-center gap-2 p-4">
              <QRCode value={scan} className="size-52 p-1" />
              <p className="text-center text-xs text-muted-foreground">
                {isLoopback() ? '仅限本机，手机无法使用此地址' : '在设备的客户端扫码导入'}
              </p>
            </PopoverContent>
          </Popover>
        )}
        {install && (
          <Button size="sm" variant="outline" asChild>
            <a href={install}>
              <SquareArrowOutUpRightIcon />
              一键导入
            </a>
          </Button>
        )}
        <Tooltip content={published ? undefined : '发布后才能预览'}>
          <span>
            <Button
              size="sm"
              variant="ghost"
              onClick={() => setPreview(true)}
              disabled={!published}
            >
              <EyeIcon />
              预览
            </Button>
          </span>
        </Tooltip>
      </div>
      {target && command && (
        <div className="mt-3 grid gap-1.5">
          <p className="text-xs leading-relaxed text-muted-foreground">{commandHint(target)}</p>
          <Command command={command} token={link.token} />
        </div>
      )}

      {target && preview && <OutputPreview linkTarget={target} onClose={() => setPreview(false)} />}
      <Dialog open={history} onOpenChange={setHistory}>
        <DialogContent className="flex max-h-[min(80dvh,720px)] max-w-3xl flex-col gap-0 overflow-hidden p-0">
          <DialogHeader className="border-b px-5 py-4">
            <DialogTitle>「{link.label}」的访问记录</DialogTitle>
            <DialogDescription>
              保留最近 200 条访问记录。客户端信息根据 User-Agent 识别。
            </DialogDescription>
          </DialogHeader>
          <div className="min-h-0 flex-1 overflow-auto">
            <Visits link={link} targets={targets} />
          </div>
        </DialogContent>
      </Dialog>
    </Card>
  )
}

/** What devices asked the link for, newest first. */
function Visits({ link, targets }: { link: Link; targets: Target[] }) {
  const visits = useQuery({
    queryKey: ['visits', link.id],
    queryFn: () => api.visits(link.id),
    refetchInterval: 15_000,
  })
  if (visits.isPending) return <Loading className="py-16" />
  if (visits.isError)
    return <p className="p-5 text-sm text-destructive">{errorMessage(visits.error)}</p>
  if (visits.data.length === 0)
    return (
      <Empty icon={<HistoryIcon />} title="暂无访问记录">
        设备首次请求订阅后将显示访问记录。
      </Empty>
    )
  return (
    <table className="w-full text-sm">
      <thead className="sticky top-0 bg-background text-xs text-muted-foreground shadow-[inset_0_-1px_0] shadow-border">
        <tr>
          <th className="py-2 pr-2 pl-5 text-left font-normal">时间</th>
          <th className="px-2 py-2 text-left font-normal">IP</th>
          <th className="px-2 py-2 text-left font-normal">内容</th>
          <th className="py-2 pr-5 pl-2 text-left font-normal">客户端</th>
        </tr>
      </thead>
      <tbody>
        {visits.data.map((v, i) => (
          <tr key={`${v.at}-${i}`} className="border-b align-top last:border-0">
            <td className="py-2 pr-2 pl-5 whitespace-nowrap tabular-nums" title={timeAgo(v.at)}>
              {formatTime(v.at)}
            </td>
            <td className="px-2 py-2 whitespace-nowrap">
              <Mono className="text-xs">{v.ip || '—'}</Mono>
            </td>
            <td className="px-2 py-2">
              <span className={cn(v.error && 'text-muted-foreground')}>{askedFor(v, targets)}</span>
              {v.error && (
                <span className="block text-xs text-destructive">获取失败：{v.error}</span>
              )}
            </td>
            <td className="max-w-64 py-2 pr-5 pl-2" title={clientLabel(v.client)}>
              <Mono className="block truncate text-xs text-muted-foreground">
                {clientLabel(v.client)}
              </Mono>
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

/** How to get a new link into its device. */
function Import({ link, onDone }: { link: Link; onDone: () => void }) {
  const published = useEditor((s) => s.publishedNumber !== null)
  const { targets, target, choose, url, install, scan, command } = useFormat(link)
  return (
    <>
      <DialogHeader>
        <DialogTitle>导入到「{link.label}」</DialogTitle>
        <DialogDescription>
          {!published
            ? '发布配置后链接生效。'
            : isLoopback()
              ? '仅限本机。跨设备导入请用设备能访问的地址打开 Mio。'
              : target && command
                ? commandHint(target)
                : '在客户端扫码或粘贴订阅链接。'}
        </DialogDescription>
      </DialogHeader>
      {target && targets.length > 1 && (
        <Segmented
          value={target.id}
          onChange={choose}
          options={targets.map((t) => ({ value: t.id, label: t.name }))}
          className="justify-self-center"
        />
      )}
      {scan && !isLoopback() && published && <QRCode value={scan} className="mx-auto size-52" />}
      {command && <Command command={command} token={link.token} />}
      <Button onClick={() => void (command ? copyCommand(command) : copyLink(url, target))}>
        <CopyIcon />
        {command ? '复制命令' : '复制订阅链接'}
      </Button>
      {install && published && (
        <Button asChild variant="outline">
          <a href={install}>
            <SquareArrowOutUpRightIcon />
            在本机打开
          </a>
        </Button>
      )}
      <Button variant="ghost" onClick={onDone}>
        完成
      </Button>
    </>
  )
}

/** Asks for the name of a device and makes a link for it. */
function CreateLink({ first, onClose }: { first: boolean; onClose: () => void }) {
  const profileId = useEditor((s) => s.profileId) ?? ''
  const [label, setLabel] = useState(first ? '我的设备' : '')
  const create = useMutation({
    mutationFn: () => api.createLink(profileId, label.trim()),
    onSuccess: (link) => {
      setLinks(profileId, (list) => [...list, link])
      void queryClient.invalidateQueries(queries.profiles)
    },
    onError: (err) => toast.error(errorMessage(err)),
  })
  if (create.data) return <Import link={create.data} onDone={onClose} />
  return (
    <>
      <DialogHeader>
        <DialogTitle>添加设备</DialogTitle>
        <DialogDescription>生成专属订阅链接。</DialogDescription>
      </DialogHeader>
      <form
        className="grid gap-5"
        onSubmit={(e) => {
          e.preventDefault()
          if (label.trim()) create.mutate()
        }}
      >
        <Field label="设备名称" htmlFor="link-label">
          <Input
            id="link-label"
            autoFocus
            value={label}
            maxLength={60}
            onChange={(e) => setLabel(e.target.value)}
            placeholder="例如 手机、笔记本或路由器"
          />
        </Field>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            取消
          </Button>
          <Button type="submit" disabled={!label.trim() || create.isPending}>
            {create.isPending && <Spinner className="text-primary-foreground" />}
            生成链接
          </Button>
        </DialogFooter>
      </form>
    </>
  )
}

export function CreateLinkDialog({
  open,
  onOpenChange,
  first,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** No links yet: suggest a label. */
  first: boolean
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-sm">
        <CreateLink first={first} onClose={() => onOpenChange(false)} />
      </DialogContent>
    </Dialog>
  )
}
