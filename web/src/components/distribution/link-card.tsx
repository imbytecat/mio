import { useMutation, useQuery } from '@tanstack/react-query'
import {
  CopyIcon,
  EyeIcon,
  MoreHorizontalIcon,
  PencilIcon,
  QrCodeIcon,
  RotateCcwKeyIcon,
  SquareArrowOutUpRightIcon,
  Trash2Icon,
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
  Segmented,
  Select,
  Tooltip,
} from '@/components/ui/menu'
import { Card, Mono, Spinner } from '@/components/ui/misc'
import { api, errorMessage, linkURL } from '@/lib/api'
import { queryClient } from '@/lib/query'
import type { Link, LinkMode } from '@/lib/types'
import { copyText, timeAgo } from '@/lib/utils'
import { useEditor } from '@/store/editor'

import { MODE_ORDER, MODES } from './modes'
import { QRCode } from './qr-code'

function replaceLink(next: Link) {
  queryClient.setQueryData<Link[]>(['links', next.profile], (list) =>
    list?.map((l) => (l.id === next.id ? next : l)),
  )
}

/** clash://install-config opens the client and adds the link as a remote profile. */
export function installURL(url: string, name: string): string {
  return `clash://install-config?url=${encodeURIComponent(url)}&name=${encodeURIComponent(name)}`
}

async function copyLink(url: string) {
  if (await copyText(url)) toast.success('已复制链接')
  else toast.error('复制失败，请手动选择复制')
}

function maskedURL(token: string): string {
  return `${location.host}/sub/${token.slice(0, 6)}…`
}

function Usage({ link }: { link: Link }) {
  if (link.uses === 0) return <span>还没有设备用过这个链接</span>
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      <span className="shrink-0">
        {timeAgo(link.lastUsed)}有设备更新 · 共 {link.uses.toLocaleString('zh-CN')} 次
      </span>
      {link.lastAgent && (
        <span className="truncate" title={link.lastAgent}>
          · {link.lastAgent}
        </span>
      )}
    </span>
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
  const url = linkURL(link.token)
  const [editing, setEditing] = useState(false)
  const [preview, setPreview] = useState(false)

  const update = useMutation({
    mutationFn: (v: { label: string; mode: LinkMode }) => api.updateLink(link.id, v.label, v.mode),
    onSuccess: (next, v) => {
      replaceLink(next)
      if (v.mode !== link.mode)
        toast.success(`已改为「${MODES[v.mode].label}」`, { description: '设备下次更新时生效。' })
    },
    onError: (err) => toast.error(errorMessage(err)),
  })

  const rotate = useMutation({
    mutationFn: () => api.rotateLink(link.id),
    onSuccess: (next) => {
      replaceLink(next)
      toast.success('已换成新的链接地址', {
        description: '旧地址已失效，请在设备上重新导入。',
        action: { label: '复制新地址', onClick: () => void copyLink(linkURL(next.token)) },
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
        <div className="min-w-0 flex-1">
          {editing ? (
            <LabelEditor
              initial={link.label}
              onCancel={() => setEditing(false)}
              onSave={(label) => {
                setEditing(false)
                update.mutate({ label, mode: link.mode })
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
            <Usage link={link} />
          </div>
        </div>
        <Select
          size="sm"
          value={link.mode}
          onChange={(mode) => update.mutate({ label: link.label, mode })}
          options={MODE_ORDER.map((m) => ({ value: m, label: MODES[m].label }))}
          className="w-36"
          aria-label="链接模式"
        />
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
        <button
          type="button"
          onClick={() => void copyLink(url)}
          className="flex h-8 min-w-0 flex-1 items-center gap-2 rounded-md border bg-muted/40 px-2.5 text-left transition-colors hover:bg-muted"
          title="复制完整链接"
        >
          <Mono className="truncate text-muted-foreground">{maskedURL(link.token)}</Mono>
          <CopyIcon className="ml-auto size-3.5 shrink-0 text-muted-foreground" />
        </button>
        <Button size="sm" variant="outline" onClick={() => void copyLink(url)}>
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
              用手机上的客户端扫码，添加为远程配置
            </p>
          </PopoverContent>
        </Popover>
        <Tooltip content="在本机已安装的客户端中打开">
          <Button size="sm" variant="outline" asChild>
            <a href={installURL(url, profileName)}>
              <SquareArrowOutUpRightIcon />
              一键导入
            </a>
          </Button>
        </Tooltip>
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

      <PreviewDialog open={preview} onOpenChange={setPreview} mode={link.mode} />
    </Card>
  )
}

/** The config a device gets through a link of this mode, from the published version. */
export function PreviewDialog({
  open,
  onOpenChange,
  mode,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  mode: LinkMode
}) {
  const profileId = useEditor((s) => s.profileId)
  const number = useEditor((s) => s.publishedNumber)
  const render = useQuery({
    queryKey: ['render', profileId, number, mode],
    queryFn: () => api.render(useEditor.getState().published, mode),
    enabled: open && number !== null,
    staleTime: 30_000,
  })
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex h-[min(86dvh,880px)] max-w-4xl flex-col gap-0 overflow-hidden p-0">
        <DialogHeader className="border-b px-5 py-4">
          <DialogTitle>设备拿到的配置</DialogTitle>
          <DialogDescription>
            第 {number} 版 · {MODES[mode].label}。链接里的令牌显示为「&lt;令牌&gt;」。
          </DialogDescription>
        </DialogHeader>
        <div className="min-h-0 flex-1">
          {render.isPending ? (
            <div className="flex h-full items-center justify-center gap-2 text-sm text-muted-foreground">
              <Spinner />
              正在生成…
            </div>
          ) : render.isError ? (
            <p className="p-5 text-sm text-destructive">{errorMessage(render.error)}</p>
          ) : (
            <CodeEditor value={render.data.yaml} readOnly />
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
  const [mode, setMode] = useState<LinkMode>('mirror')

  useEffect(() => {
    if (!open) return
    setLabel(first ? '我的设备' : '')
    setMode('mirror')
  }, [open, first])

  const create = useMutation({
    mutationFn: () => api.createLink(profileId, label.trim(), mode),
    onSuccess: (link) => {
      queryClient.setQueryData<Link[]>(['links', profileId], (list) => [...(list ?? []), link])
      void queryClient.invalidateQueries({ queryKey: ['profiles'] })
      onOpenChange(false)
      toast.success('已创建链接', {
        action: { label: '复制', onClick: () => void copyLink(linkURL(link.token)) },
      })
    },
    onError: (err) => toast.error(errorMessage(err)),
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>新建订阅链接</DialogTitle>
          <DialogDescription>每台设备或每个人用一个链接，以后可以单独停用。</DialogDescription>
        </DialogHeader>
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            if (label.trim()) create.mutate()
          }}
        >
          <Field label="名称" htmlFor="link-label">
            <Input
              id="link-label"
              autoFocus
              value={label}
              maxLength={60}
              onChange={(e) => setLabel(e.target.value)}
              placeholder="例如：手机、笔记本、家里的路由器"
            />
          </Field>
          <Field label="订阅和规则集合怎么下发">
            <Segmented
              value={mode}
              onChange={setMode}
              options={MODE_ORDER.map((m) => ({ value: m, label: MODES[m].label }))}
            />
            <p className="text-xs leading-relaxed text-muted-foreground">{MODES[mode].detail}</p>
          </Field>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              取消
            </Button>
            <Button type="submit" disabled={!label.trim() || create.isPending}>
              {create.isPending && <Spinner className="text-primary-foreground" />}
              创建
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
