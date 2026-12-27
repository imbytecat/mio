import { useQuery } from '@tanstack/react-query'
import {
  CircleCheckIcon,
  CopyIcon,
  SquareArrowOutUpRightIcon,
  TriangleAlertIcon,
} from 'lucide-react'
import { useState } from 'react'

import { Notice } from '@/components/form/fields'
import { Button } from '@/components/ui/button'
import { DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Mono, Spinner } from '@/components/ui/misc'
import { configURL } from '@/lib/api'
import { clientLabel } from '@/lib/client'
import { queries } from '@/lib/query'
import type { Device } from '@/lib/types'
import { useEditor } from '@/store/editor'

import { copyLink, importLink, isLoopback, masked } from './model'
import { QRCode } from './qr-code'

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
      {ok ? `${clientLabel(visit.client, '设备')} 已获取配置` : `获取失败：${visit.error}`}
    </p>
  )
}

/** How the config of a device of the open profile gets into its client. */
export function ImportDialog({ device: asked }: { device: Device }) {
  const profile = useEditor((s) => s.name)
  const [since] = useState(asked.lastVisit?.at ?? 0)
  const devices = useQuery({ ...queries.devices(asked.profileId), refetchInterval: 3000 }).data
  const device = devices ? devices.find((d) => d.id === asked.id) : asked
  if (!device)
    return (
      <DialogContent className="max-w-sm">
        <DialogHeader>
          <DialogTitle className="wrap-anywhere">“{asked.name}”已不在列表中</DialogTitle>
          <DialogDescription>设备已删除，或已改用其他配置。</DialogDescription>
        </DialogHeader>
      </DialogContent>
    )
  const address = configURL(device.token)
  // Other devices get nowhere with the address of this one.
  const here = isLoopback()
  return (
    <DialogContent className="max-w-sm">
      <DialogHeader>
        <DialogTitle className="wrap-anywhere">导入到“{device.name}”</DialogTitle>
        <DialogDescription>
          {here ? '复制链接，在客户端中添加为订阅。' : '用客户端扫描二维码，或复制链接添加为订阅。'}
        </DialogDescription>
      </DialogHeader>
      {here ? (
        <Notice>这个链接只能在本机使用。要导入其他设备，请用它们能访问的地址打开 Mio。</Notice>
      ) : (
        <QRCode value={address} className="mx-auto size-52" />
      )}
      <div className="grid gap-2">
        <button
          type="button"
          title="复制"
          onClick={() => void copyLink(device)}
          className="rounded-md border bg-muted/40 px-3 py-2 text-left transition-colors hover:bg-muted"
        >
          <Mono className="text-xs leading-relaxed wrap-anywhere text-muted-foreground">
            {masked(address, device)}
          </Mono>
        </button>
        <Button onClick={() => void copyLink(device)} autoFocus>
          <CopyIcon />
          复制链接
        </Button>
        <Button asChild variant="outline">
          <a href={importLink(address, profile)}>
            <SquareArrowOutUpRightIcon />
            在本机客户端中打开
          </a>
        </Button>
      </div>
      <Arrival device={device} since={since} />
    </DialogContent>
  )
}
