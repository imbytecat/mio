import { useQuery } from '@tanstack/react-query'
import {
  CircleCheckIcon,
  CopyIcon,
  SquareArrowOutUpRightIcon,
  TriangleAlertIcon,
} from 'lucide-react'
import { useState, type ReactNode } from 'react'

import { Notice } from '@/components/form/fields'
import { Button } from '@/components/ui/button'
import { DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Mono, Spinner } from '@/components/ui/misc'
import { clientLabel } from '@/lib/client'
import { queries } from '@/lib/query'
import type { Device } from '@/lib/types'
import { useEditor } from '@/store/editor'

import { copyLink, importLink, isLoopback, isLocal, isShare, linkName, masked } from './model'
import { QRCode } from './qr-code'

/** Tells how it went as soon as the device asks for what it gets. */
function Arrival({ device, since }: { device: Device; since: number }) {
  const visit = device.lastVisit
  const share = isShare(device)
  if (!visit || visit.at <= since)
    // Someone else may take days.
    return share ? null : (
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
        ? `${clientLabel(visit.client, share ? '对方' : '设备')} 已获取${share ? '节点' : '配置'}`
        : `获取失败：${visit.error}`}
    </p>
  )
}

/** What it takes for a link to work elsewhere, when it does not. */
function limitsOf({ url, ...device }: Device): ReactNode {
  if (isLoopback(url))
    return isShare(device)
      ? '此链接仅限本机使用。如需分享给他人，请通过对方可访问的地址打开 Mio。'
      : '此链接仅限本机使用。如需导入其他设备，请通过其可访问的地址打开 Mio。'
  // The devices of the owner may well be in the same network.
  if (isShare(device) && isLocal(url))
    return '此链接仅限局域网内使用。如需分享给外部用户，请通过对方可访问的地址打开 Mio。'
  return null
}

/** How the config of a device of the open profile, or what is shared, gets into a client. */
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
          <DialogDescription>
            {isShare(asked) ? '分享已被删除。' : '设备已被删除，或已改用其他配置。'}
          </DialogDescription>
        </DialogHeader>
      </DialogContent>
    )
  const share = isShare(device)
  // Other devices get nowhere with the address of this one.
  const here = isLoopback(device.url)
  const limits = limitsOf(device)
  return (
    <DialogContent className="max-w-sm">
      <DialogHeader>
        <DialogTitle className="wrap-anywhere">
          {share ? `“${device.name}”的${linkName(device)}` : `导入到“${device.name}”`}
        </DialogTitle>
        <DialogDescription>
          {here
            ? '复制链接，在客户端中添加为订阅。'
            : share
              ? '将二维码或链接发送给对方，在客户端中添加为订阅。持有链接的人均可获取节点。'
              : '使用客户端扫描二维码，或复制链接添加为订阅。'}
        </DialogDescription>
      </DialogHeader>
      {device.disabled && (
        <Notice>
          {share ? '分享已停用，启用后才能获取节点。' : '设备已停用，启用后才能导入。'}
        </Notice>
      )}
      {limits && <Notice>{limits}</Notice>}
      {!here && <QRCode value={device.url} className="mx-auto size-52" />}
      <div className="grid gap-2">
        <button
          type="button"
          title="复制"
          onClick={() => void copyLink(device)}
          className="rounded-md border bg-muted/40 px-3 py-2 text-left transition-colors hover:bg-muted"
        >
          <Mono className="text-xs leading-relaxed wrap-anywhere text-muted-foreground">
            {masked(device)}
          </Mono>
        </button>
        <Button onClick={() => void copyLink(device)} autoFocus>
          <CopyIcon />
          复制链接
        </Button>
        {!share && (
          <Button asChild variant="outline">
            <a href={importLink(device.url, profile)}>
              <SquareArrowOutUpRightIcon />
              在本机客户端中打开
            </a>
          </Button>
        )}
      </div>
      <Arrival device={device} since={since} />
    </DialogContent>
  )
}
