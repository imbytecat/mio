import { useMutation, useQuery } from '@tanstack/react-query'
import { AlertCircleIcon, DatabaseIcon, DownloadIcon, RefreshCwIcon } from 'lucide-react'
import { toast } from 'sonner'

import { SectionHeader } from '@/components/proxies/section'
import { urlLabel } from '@/components/rulesets/model'
import { Button } from '@/components/ui/button'
import { Tooltip } from '@/components/ui/menu'
import { Badge, Card, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { queryClient } from '@/lib/query'
import type { GeoDatabase } from '@/lib/types'
import { cn, formatBytes, timeAgo } from '@/lib/utils'

/** What each database of geox-url is for in Mihomo. */
const PURPOSE: Record<string, string> = {
  geosite: '域名分类，GEOSITE 规则和 DNS 的 geosite: 用它',
  geoip: 'IP 归属地，开了 geodata-mode 时 GEOIP 规则用它',
  mmdb: 'IP 归属地，GEOIP 规则默认用它',
  asn: 'IP 所属的网络，IP-ASN 规则用它',
}

function Status({ db, refreshing }: { db: GeoDatabase; refreshing: boolean }) {
  if (refreshing) {
    return (
      <span className="flex items-center gap-1.5 text-muted-foreground">
        <Spinner className="size-3" />
        正在下载
      </span>
    )
  }
  if (!db.fetched) {
    return db.error ? (
      <span className="flex min-w-0 items-center gap-1 text-destructive" title={db.error}>
        <AlertCircleIcon className="size-3.5 shrink-0" />
        <span className="truncate">下载失败：{db.error}</span>
      </span>
    ) : (
      <span className="text-muted-foreground">还没有下载，设备第一次用到时下载</span>
    )
  }
  const copy = `${formatBytes(db.size ?? 0)} · ${timeAgo(db.fetched)}更新`
  return db.error ? (
    <Tooltip content={db.error}>
      <span className="truncate text-warning">
        {formatBytes(db.size ?? 0)} · 最近一次更新失败，用的是{timeAgo(db.fetched)}的内容
      </span>
    </Tooltip>
  ) : (
    <span className="truncate text-muted-foreground">{copy}</span>
  )
}

/** The Geo databases devices download through Mio, and Mio's copies. */
export function GeoSection() {
  const geo = useQuery({
    queryKey: ['geo'],
    queryFn: api.geo,
    refetchInterval: (q) => (q.state.data?.some((d) => d.refreshing) ? 1500 : false),
  })
  const refresh = useMutation({
    mutationFn: (url: string) => api.refreshGeo(url),
    onSuccess: (list, url) => {
      queryClient.setQueryData(['geo'], list)
      const db = list.find((d) => d.url === url)
      toast.success(db ? `已更新 ${db.name}` : '已更新')
    },
    onError: (err) => toast.error(errorMessage(err)),
  })
  const list = geo.data ?? []

  return (
    <section className="grid gap-4">
      <SectionHeader
        title="Geo 数据库"
        count={geo.data ? list.length : undefined}
        description="GEOSITE、GEOIP 这类规则查的数据库，不用建集合。设备从订阅链接经 Mio 下载：第一次有设备要的时候 Mio 去下载，之后每天更新。地址在每份配置的「通用 → GEO 数据」里改。"
      />
      {geo.isPending ? (
        <div className="flex justify-center py-8">
          <Spinner />
        </div>
      ) : geo.isError ? (
        <p className="text-sm text-destructive">{errorMessage(geo.error)}</p>
      ) : (
        <Card className="divide-y overflow-hidden">
          {list.map((db) => {
            const busy =
              (refresh.isPending && refresh.variables === db.url) || Boolean(db.refreshing)
            return (
              <div key={`${db.name} ${db.url}`} className="flex items-center gap-3 px-4 py-3">
                <div className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground [&_svg]:size-4">
                  <DatabaseIcon />
                </div>
                <div className="grid min-w-0 flex-1 gap-0.5">
                  <span className="flex min-w-0 items-center gap-1.5">
                    <span className="font-medium">{db.name}</span>
                    {!db.default && <Badge variant="outline">自定义地址</Badge>}
                    <span className="truncate text-sm text-muted-foreground">
                      {PURPOSE[db.name]}
                    </span>
                  </span>
                  <span className="flex min-w-0 items-center gap-2 text-xs">
                    <span
                      className="max-w-[45%] shrink-0 truncate text-muted-foreground"
                      title={db.url}
                    >
                      {urlLabel(db.url)}
                    </span>
                    <Status db={db} refreshing={busy} />
                  </span>
                </div>
                <span
                  className="hidden max-w-48 shrink-0 truncate text-xs text-muted-foreground md:block"
                  title={db.profiles.join('、')}
                >
                  {db.profiles.length > 0
                    ? `用于${db.profiles.map((p) => `「${p}」`).join('')}`
                    : '新建的配置会用它'}
                </span>
                <Tooltip content={db.fetched ? '立即更新' : '现在下载'}>
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    onClick={() => refresh.mutate(db.url)}
                    disabled={busy}
                    aria-label={db.fetched ? `立即更新 ${db.name}` : `现在下载 ${db.name}`}
                  >
                    {db.fetched ? (
                      <RefreshCwIcon className={cn(busy && 'animate-spin')} />
                    ) : (
                      <DownloadIcon />
                    )}
                  </Button>
                </Tooltip>
              </div>
            )
          })}
        </Card>
      )}
    </section>
  )
}
