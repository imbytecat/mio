import { useQuery } from '@tanstack/react-query'
import {
  CircleCheckIcon,
  CopyIcon,
  SquareArrowOutUpRightIcon,
  TriangleAlertIcon,
} from 'lucide-react'
import { useState } from 'react'
import { navigate } from 'wouter/use-browser-location'

import { Notice } from '@/components/form/fields'
import { usePublish } from '@/components/publish-dialog'
import { useTargets } from '@/components/targets/targets'
import { Button } from '@/components/ui/button'
import { DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Mono, Spinner } from '@/components/ui/misc'
import { clientLabel } from '@/lib/client'
import { copyText } from '@/lib/clipboard'
import { queries } from '@/lib/query'
import type { Device, Target } from '@/lib/types'
import { useEditor } from '@/store/editor'

import { isLoopback, masked, waysInto } from './model'
import { QRCode } from './qr-code'

/** Copies what a device takes its config in by. */
export const copyWay = ({ address, command }: { address: string; command: string }) =>
  copyText(command || address, command ? '已复制命令' : '已复制配置链接')

function explain(target: Target | undefined, scannable: boolean): string {
  if (target?.command)
    return `在设备上以 root 运行这条命令，下载配置并让 ${target.name} 重新加载。加入定时任务后可以自动更新。`
  const ways = scannable ? '用客户端扫描二维码，或复制配置链接' : '复制配置链接'
  return `${ways}，在客户端中添加订阅。之后客户端会自动获取更新。`
}

/** Tells how it went as soon as the device asks for its config. */
function Arrival({ device, since }: { device: Device; since: number }) {
  const visit = device.lastVisit
  if (!visit || visit.at <= since)
    return (
      <p className="flex items-center justify-center gap-2 text-xs text-muted-foreground">
        <Spinner className="size-3.5" />
        等待设备获取配置
      </p>
    )
  const ok = !visit.error
  return (
    <p
      role="status"
      className={`flex items-center justify-center gap-2 text-sm ${ok ? 'text-success' : 'text-destructive'}`}
    >
      {ok ? (
        <CircleCheckIcon className="size-4 shrink-0" />
      ) : (
        <TriangleAlertIcon className="size-4 shrink-0" />
      )}
      {ok
        ? `${clientLabel(visit.client, '设备')} 已获取第 ${visit.version} 版配置`
        : `获取失败：${visit.error}`}
    </p>
  )
}

/** The profile a device has, which need not be the one that is open. */
function useProfileOf({ profileId }: Device) {
  const open = useEditor((s) => s.profileId === profileId)
  const name = useEditor((s) => s.name)
  const published = useEditor((s) => s.publishedNumber !== null)
  const other = useQuery({ ...queries.profiles, enabled: !open }).data?.find(
    (p) => p.id === profileId,
  )
  return open
    ? { open, name, published }
    : { open, name: other?.name ?? '', published: other ? other.published !== null : true }
}

/** How the config of a device gets into its client. */
export function ImportDialog({ device: asked, onClose }: { device: Device; onClose: () => void }) {
  const { open, name, published } = useProfileOf(asked)
  const openPublish = usePublish((s) => s.setOpen)
  const [since] = useState(asked.lastVisit?.at ?? 0)
  const device =
    useQuery({ ...queries.devices(asked.profileId), refetchInterval: 3000 }).data?.find(
      (d) => d.id === asked.id,
    ) ?? asked
  const target = useTargets().data?.find((t) => t.id === device.target)
  const ways = waysInto(device, target, name)
  // Other devices get nowhere with the address of this one.
  const here = isLoopback()
  const scannable = published && ways.code !== '' && !here
  return (
    <DialogContent className="max-w-sm">
      <DialogHeader>
        <DialogTitle className="wrap-anywhere">导入到「{device.name}」</DialogTitle>
        <DialogDescription>
          {published
            ? explain(target, scannable)
            : `${open ? '配置' : `「${name}」`}还没有发布。发布后，设备才能获取到内容。`}
        </DialogDescription>
      </DialogHeader>
      {published && here && (
        <Notice>
          现在打开的是本机地址，{ways.command ? '这条命令' : '配置链接'}
          只能在这台电脑上使用。其他设备请先用它们能访问的地址打开 Mio。
        </Notice>
      )}
      {scannable && <QRCode value={ways.code} className="mx-auto size-52" />}
      <div className="grid gap-2">
        <button
          type="button"
          title="复制"
          onClick={() => void copyWay(ways)}
          className="rounded-md border bg-muted/40 px-3 py-2 text-left transition-colors hover:bg-muted"
        >
          <Mono className="text-xs leading-relaxed wrap-anywhere text-muted-foreground">
            {masked(ways.command || ways.address, device)}
          </Mono>
        </button>
        <Button
          variant={published ? 'default' : 'outline'}
          onClick={() => void copyWay(ways)}
          autoFocus
        >
          <CopyIcon />
          {ways.command ? '复制命令' : '复制配置链接'}
        </Button>
        {published && ways.link && (
          <Button asChild variant="outline">
            <a href={ways.link}>
              <SquareArrowOutUpRightIcon />
              在这台设备的客户端中打开
            </a>
          </Button>
        )}
        {!published && (
          <Button
            onClick={() => {
              onClose()
              if (open) openPublish(true)
              else navigate(`/p/${asked.profileId}`)
            }}
          >
            去发布
          </Button>
        )}
      </div>
      {published && <Arrival device={device} since={since} />}
    </DialogContent>
  )
}
