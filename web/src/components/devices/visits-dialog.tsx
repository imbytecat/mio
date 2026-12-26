import { useQuery } from '@tanstack/react-query'
import { HistoryIcon } from 'lucide-react'
import type { ReactNode } from 'react'

import { useTargets } from '@/components/targets/targets'
import { Awaiting } from '@/components/ui/awaiting'
import { DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Facts } from '@/components/ui/item'
import { Empty, Mono } from '@/components/ui/misc'
import { api } from '@/lib/api'
import { clientLabel } from '@/lib/client'
import type { Device } from '@/lib/types'
import { formatTime, timeAgo } from '@/lib/utils'

import { askedFor } from './model'

/** What a device asked for, the latest first. */
export function VisitsDialog({ device }: { device: Device }) {
  const targets = useTargets().data ?? []
  const visits = useQuery({
    queryKey: ['visits', device.id],
    queryFn: () => api.visits(device.id),
    refetchInterval: 15_000,
  })
  let body: ReactNode
  if (!visits.data) body = <Awaiting of={visits} className="py-16" />
  else if (visits.data.length === 0)
    body = (
      <Empty icon={<HistoryIcon />} title="暂无访问记录">
        设备第一次获取配置后，这里会显示记录。
      </Empty>
    )
  else
    body = (
      <ul className="divide-y">
        {visits.data.map((v, i) => (
          <li key={`${v.at}-${i}`} className="grid gap-0.5 px-5 py-2.5">
            <div className="flex items-baseline justify-between gap-3">
              <span className="min-w-0 truncate text-sm">{askedFor(v, targets)}</span>
              <time
                className="shrink-0 text-xs text-muted-foreground tabular-nums"
                title={timeAgo(v.at)}
              >
                {formatTime(v.at)}
              </time>
            </div>
            <p className="text-xs text-muted-foreground wrap-anywhere">
              <Facts
                of={[clientLabel(v.client), v.ip && <Mono className="text-xs">{v.ip}</Mono>]}
              />
            </p>
            {v.error && <p className="text-xs text-destructive">获取失败：{v.error}</p>}
          </li>
        ))}
      </ul>
    )
  return (
    <DialogContent className="flex max-h-[min(80dvh,720px)] max-w-xl flex-col gap-0 overflow-hidden p-0">
      <DialogHeader className="border-b px-5 py-4 pr-12">
        <DialogTitle className="wrap-anywhere">「{device.name}」的访问记录</DialogTitle>
        <DialogDescription>最近 200 次，客户端由它自己报告的 User-Agent 识别。</DialogDescription>
      </DialogHeader>
      <div className="min-h-0 flex-1 overflow-auto">{body}</div>
    </DialogContent>
  )
}
