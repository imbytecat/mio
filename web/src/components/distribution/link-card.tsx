import { useMutation, useQuery } from '@tanstack/react-query'
import {
  CheckIcon,
  ChevronDownIcon,
  CopyIcon,
  EyeIcon,
  HistoryIcon,
  MoreHorizontalIcon,
  PencilIcon,
  QrCodeIcon,
  RotateCcwKeyIcon,
  SquareArrowOutUpRightIcon,
  SmartphoneIcon,
  Trash2Icon,
  TriangleAlertIcon,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'

import { CodeEditor } from '@/components/code-editor'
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
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Tooltip,
} from '@/components/ui/menu'
import { Card, Empty, Mono, Spinner } from '@/components/ui/misc'
import { api, errorMessage, linkURL } from '@/lib/api'
import { queryClient } from '@/lib/query'
import type { Link, Target, Visit } from '@/lib/types'
import { cn, copyText, formatBytes, formatTime, timeAgo } from '@/lib/utils'
import { useEditor } from '@/store/editor'

import { QRCode } from './qr-code'
import { installURL, useTargets } from './targets'

export function isLoopback() {
  return ['localhost', '[::1]'].includes(location.hostname) || location.hostname.startsWith('127.')
}

function replaceLink(next: Link) {
  queryClient.setQueryData<Link[]>(['links', next.profile], (list) =>
    list?.map((l) => (l.id === next.id ? next : l)),
  )
}

async function copyLink(url: string, target?: Target) {
  if (await copyText(url)) toast.success(target ? `已复制 ${target.name} 订阅链接` : '已复制链接')
  else toast.error('复制失败，请手动选择复制')
}

function maskedURL(token: string): string {
  return `${location.host}/sub/${token.slice(0, 6)}…`
}

/** What a device asked for, in words. */
function asked(v: Visit, targets: Target[]): string {
  if (v.kind === 'geo') return `Geo 数据库 ${v.name}`
  const format = targets.find((t) => t.id === v.name)?.name ?? v.name
  return `${format} 配置${v.version ? ` · 第 ${v.version} 版` : ''}`
}

/** How devices use the link; a device refused since the last update shows first. */
function Usage({ link, onHistory }: { link: Link; onHistory: () => void }) {
  const last = link.lastVisit
  const refused = last?.error && last.at >= link.lastUsed ? last : undefined
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      {refused ? (
        <span className="flex min-w-0 items-center gap-1 text-warning" title={refused.error}>
          <TriangleAlertIcon className="size-3.5 shrink-0" />
          <span className="truncate">
            {timeAgo(refused.at)}有设备没拿到
            {refused.kind === 'geo' ? ` Geo 数据库 ${refused.name}` : '配置'}：{refused.error}
          </span>
        </span>
      ) : link.uses > 0 ? (
        <span className="truncate">
          {timeAgo(link.lastUsed)}获取
          {last?.kind === 'config' && last.version ? '第 ' + last.version + ' 版' : '配置'} · 共{' '}
          {link.uses} 次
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

/** The format a link gives, and the clients that read it. */
function FormatPicker({
  targets,
  value,
  onChange,
}: {
  targets: Target[]
  value: Target
  onChange: (id: string) => void
}) {
  const [open, setOpen] = useState(false)
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="flex h-full shrink-0 items-center gap-1 rounded-l-md border-r px-2.5 text-xs font-medium transition-colors hover:bg-muted"
          aria-label={`格式：${value.name}`}
        >
          {value.name}
          <ChevronDownIcon className="size-3 text-muted-foreground" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80 p-1.5">
        <p className="px-2 pt-1 pb-1.5 text-xs text-muted-foreground">链接给哪种客户端</p>
        {targets.map((t) => (
          <button
            key={t.id}
            type="button"
            aria-pressed={t.id === value.id}
            onClick={() => {
              onChange(t.id)
              setOpen(false)
            }}
            className="flex w-full items-start gap-2 rounded-md px-2 py-1.5 text-left transition-colors hover:bg-muted"
          >
            <CheckIcon
              className={cn(
                'mt-0.5 size-4 shrink-0 text-primary',
                t.id !== value.id && 'invisible',
              )}
            />
            <span className="min-w-0">
              <span className="block text-sm font-medium">{t.name}</span>
              <span className="block text-xs leading-relaxed text-muted-foreground">
                {t.clients.join('、')}
              </span>
            </span>
          </button>
        ))}
      </PopoverContent>
    </Popover>
  )
}

function LabelEditor({
  initial,
  onSave,
  onCancel,
}: {
  initial: string
  onSave: (label: string) => void
  onCancel: () => void
}) {
  const [value, setValue] = useState(initial)
  const ref = useRef<HTMLInputElement>(null)
  useEffect(() => ref.current?.select(), [])
  const finish = () => {
    const v = value.trim()
    if (v && v !== initial) onSave(v)
    else onCancel()
  }
  return (
    <Input
      ref={ref}
      autoFocus
      value={value}
      maxLength={60}
      onChange={(e) => setValue(e.target.value)}
      onBlur={finish}
      onKeyDown={(e) => {
        if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
          e.preventDefault()
          finish()
        }
        if (e.key === 'Escape') onCancel()
      }}
      className="h-7 w-48"
    />
  )
}

export function LinkCard({
  link,
  profileName,
  published,
}: {
  link: Link
  profileName: string
  /** Whether a version exists, so devices can get a config at all. */
  published: boolean
}) {
  const targets = useTargets().data ?? []
  const [format, setFormat] = useState('')
  const target = targets.find((t) => t.id === format) ?? targets[0]
  // The default format needs no ?format=.
  const url = linkURL(link.token, target && target !== targets[0] ? target.id : '')
  const install = target && installURL(target, url, profileName)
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
      toast.success('已换成新的链接地址', {
        description: '旧地址已失效，请在设备上重新导入。',
        action: {
          label: '复制新地址',
          onClick: () =>
            void copyLink(
              linkURL(next.token, target && target !== targets[0] ? target.id : ''),
              target,
            ),
        },
      })
    },
    onError: (err) => toast.error(errorMessage(err)),
  })

  const remove = useMutation({
    mutationFn: () => api.deleteLink(link.id),
    onSuccess: () => {
      queryClient.setQueryData<Link[]>(['links', link.profile], (list) =>
        list?.filter((l) => l.id !== link.id),
      )
      void queryClient.invalidateQueries({ queryKey: ['profiles'] })
      toast.success('已删除链接')
    },
    onError: (err) => toast.error(errorMessage(err)),
  })

  const askRotate = async () => {
    const ok = await confirm({
      title: '换一个链接地址？',
      description:
        '会生成新的地址，旧地址立即失效。已经导入旧地址的设备需要重新导入，适合链接泄露的时候。',
      confirm: '换新地址',
      destructive: true,
    })
    if (ok) rotate.mutate()
  }

  const askRemove = async () => {
    const ok = await confirm({
      title: `删除链接「${link.label}」？`,
      description: '用这个链接的设备将无法再更新配置。',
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
            <LabelEditor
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
            <Usage link={link} onHistory={() => setHistory(true)} />
          </div>
        </div>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon-sm" aria-label="更多操作">
              <MoreHorizontalIcon />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent>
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
              换一个地址
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem destructive onSelect={() => void askRemove()}>
              <Trash2Icon />
              删除
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>

      <div className="mt-3 flex flex-wrap items-center gap-2">
        <div className="flex h-8 min-w-0 basis-full items-center rounded-md border bg-muted/40 md:flex-1">
          {target && <FormatPicker targets={targets} value={target} onChange={setFormat} />}
          <button
            type="button"
            onClick={() => void copyLink(url, target)}
            className="flex h-full min-w-0 flex-1 items-center gap-2 rounded-r-md px-2.5 text-left transition-colors hover:bg-muted"
            title="复制完整链接"
          >
            <Mono className="truncate text-muted-foreground">{maskedURL(link.token)}</Mono>
            <CopyIcon className="ml-auto size-3.5 shrink-0 text-muted-foreground" />
          </button>
        </div>
        <Button size="sm" variant="outline" onClick={() => void copyLink(url, target)}>
          <CopyIcon />
          复制
        </Button>
        <Popover>
          <PopoverTrigger asChild>
            <Button size="sm" variant="outline">
              <QrCodeIcon />
              二维码
            </Button>
          </PopoverTrigger>
          <PopoverContent align="end" className="grid w-64 justify-items-center gap-2 p-4">
            <QRCode value={url} className="size-52 p-1" />
            <p className="text-center text-xs text-muted-foreground">
              {isLoopback() ? '仅限本机，手机无法使用此地址' : '在设备的客户端扫码导入'}
            </p>
          </PopoverContent>
        </Popover>
        {target && install && (
          <Tooltip
            content={`在本机已安装的 ${target.clients.slice(0, 3).join('、')} 等客户端中打开`}
          >
            <Button size="sm" variant="outline" asChild>
              <a href={install}>
                <SquareArrowOutUpRightIcon />
                一键导入
              </a>
            </Button>
          </Tooltip>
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

      {target && <PreviewDialog open={preview} onOpenChange={setPreview} target={target} />}
      <VisitsDialog link={link} targets={targets} open={history} onOpenChange={setHistory} />
    </Card>
  )
}

/** The config devices get in a format: the published version, compiled. */
function PreviewDialog({
  open,
  onOpenChange,
  target,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  target: Target
}) {
  const profileId = useEditor((s) => s.profileId)
  const number = useEditor((s) => s.publishedNumber)
  const compiled = useQuery({
    queryKey: ['compiled', profileId, number, target.id],
    queryFn: () => api.compile(useEditor.getState().published, target.id),
    enabled: open && number !== null,
    staleTime: 30_000,
  })
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex h-[min(86dvh,880px)] max-w-4xl flex-col gap-0 overflow-hidden p-0">
        <DialogHeader className="border-b px-5 py-4">
          <DialogTitle>设备拿到的配置</DialogTitle>
          <DialogDescription>
            第 {number} 版 · {target.name}
            {compiled.data &&
              ` · ${formatBytes(compiled.data.bytes)}，传输时再压缩为 ${formatBytes(compiled.data.gzip)}`}
            · 已隐藏链接令牌
          </DialogDescription>
        </DialogHeader>
        <div className="min-h-0 flex-1">
          {compiled.isPending ? (
            <div className="flex h-full items-center justify-center gap-2 text-sm text-muted-foreground">
              <Spinner />
              正在生成…
            </div>
          ) : compiled.isError ? (
            <p className="p-5 text-sm text-destructive">{errorMessage(compiled.error)}</p>
          ) : (
            <CodeEditor value={compiled.data.text} readOnly />
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}

/** What devices asked the link for, newest first. */
function VisitsDialog({
  link,
  targets,
  open,
  onOpenChange,
}: {
  link: Link
  targets: Target[]
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const visits = useQuery({
    queryKey: ['visits', link.id],
    queryFn: () => api.visits(link.id),
    enabled: open,
    refetchInterval: open ? 15_000 : false,
  })
  const list = visits.data ?? []
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[min(80dvh,720px)] max-w-3xl flex-col gap-0 overflow-hidden p-0">
        <DialogHeader className="border-b px-5 py-4">
          <DialogTitle>「{link.label}」的访问记录</DialogTitle>
          <DialogDescription>
            设备每次来拿配置或 Geo 数据库都记一条，保留最近 200 条；客户端一栏是设备发来的
            User-Agent。
          </DialogDescription>
        </DialogHeader>
        <div className="min-h-0 flex-1 overflow-auto">
          {visits.isPending ? (
            <div className="flex items-center justify-center py-16">
              <Spinner />
            </div>
          ) : visits.isError ? (
            <p className="p-5 text-sm text-destructive">{errorMessage(visits.error)}</p>
          ) : list.length === 0 ? (
            <Empty icon={<HistoryIcon />} title="还没有访问记录">
              设备导入这个链接后，每次更新配置都会出现在这里。
            </Empty>
          ) : (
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
                {list.map((v, i) => (
                  <tr key={`${v.at}-${i}`} className="border-b align-top last:border-0">
                    <td
                      className="py-2 pr-2 pl-5 whitespace-nowrap tabular-nums"
                      title={timeAgo(v.at)}
                    >
                      {formatTime(v.at)}
                    </td>
                    <td className="px-2 py-2 whitespace-nowrap">
                      <Mono className="text-xs">{v.ip || '—'}</Mono>
                    </td>
                    <td className="px-2 py-2">
                      <span className={cn(v.error && 'text-muted-foreground')}>
                        {asked(v, targets)}
                      </span>
                      {v.error && (
                        <span className="block text-xs text-destructive">没拿到：{v.error}</span>
                      )}
                    </td>
                    <td className="max-w-64 py-2 pr-5 pl-2" title={v.agent}>
                      <Mono className="block truncate text-xs text-muted-foreground">
                        {v.agent || '—'}
                      </Mono>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}

export function CreateLinkDialog({
  open,
  onOpenChange,
  profileId,
  first,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  profileId: string
  /** No links yet: suggest a label. */
  first: boolean
}) {
  const [label, setLabel] = useState('')
  const [created, setCreated] = useState<Link | null>(null)
  const published = useEditor((s) => s.publishedNumber !== null)
  const profile = useEditor((s) => s.name)
  const targets = useTargets().data

  useEffect(() => {
    if (open) setLabel(first ? '我的设备' : '')
    else setCreated(null)
  }, [open, first])

  const create = useMutation({
    mutationFn: () => api.createLink(profileId, label.trim()),
    onSuccess: (link) => {
      queryClient.setQueryData<Link[]>(['links', profileId], (list) => [...(list ?? []), link])
      void queryClient.invalidateQueries({ queryKey: ['profiles'] })
      setCreated(link)
    },
    onError: (err) => toast.error(errorMessage(err)),
  })

  if (created) {
    const url = linkURL(created.token)
    const target = targets?.[0]
    const install = target && installURL(target, url, profile)
    return (
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent className="max-w-sm">
          <DialogHeader>
            <DialogTitle>导入到「{created.label}」</DialogTitle>
            <DialogDescription>
              {!published
                ? '发布后链接可用。'
                : isLoopback()
                  ? '仅限本机。跨设备导入请用设备能访问的地址打开 Mio。'
                  : '在客户端扫码或粘贴订阅链接。'}
            </DialogDescription>
          </DialogHeader>
          {!isLoopback() && published && <QRCode value={url} className="mx-auto size-52" />}
          <Button onClick={() => void copyLink(url, target)}>
            <CopyIcon />
            复制订阅链接
          </Button>
          {install && published && (
            <Button asChild variant="outline">
              <a href={install}>
                <SquareArrowOutUpRightIcon />
                在本机打开
              </a>
            </Button>
          )}
          <Button variant="ghost" onClick={() => onOpenChange(false)}>
            完成
          </Button>
        </DialogContent>
      </Dialog>
    )
  }
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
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
              placeholder="例如：手机、笔记本、家里的路由器"
            />
          </Field>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              取消
            </Button>
            <Button type="submit" disabled={!label.trim() || create.isPending}>
              {create.isPending && <Spinner className="text-primary-foreground" />}
              生成链接
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
