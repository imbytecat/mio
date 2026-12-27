import { Code } from '@connectrpc/connect'
import { useMutation, useQuery } from '@tanstack/react-query'
import { ArrowUpRightIcon, CopyIcon, DownloadIcon, RefreshCwIcon } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'

import logo from '@/assets/mio.svg'
import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import { Badge, Card, SectionHeader } from '@/components/ui/misc'
import { api, isCode, errorMessage } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { complain } from '@/lib/complain'
import { channelLabel, systemEnvironment, systemStats, systemSummary } from '@/lib/system'
import type { SystemInfo } from '@/lib/types'

const releases = 'https://github.com/imbytecat/mio/releases'
const composeUpdate = 'docker compose pull && docker compose up -d'

/** away: for how long the server has not answered, in milliseconds. */
function VersionCard({
  info,
  away,
  onInstall,
}: {
  info: SystemInfo
  away: number
  onInstall: () => void
}) {
  const dev = info.channel === 'development'
  const check = useQuery({
    queryKey: ['system-update', info.channel, info.version],
    queryFn: api.checkUpdate,
    enabled: !dev && !info.installing,
    staleTime: 60 * 60 * 1000,
    retry: false,
  })
  const install = useMutation({
    mutationFn: api.installUpdate,
    onSuccess: onInstall,
    onError: (err) => {
      complain(err)
      if (isCode(err, Code.Aborted)) void check.refetch()
    },
  })
  const release = check.isError ? undefined : check.data
  const busy = install.isPending || !!info.installing
  const tag = info.channel === 'nightly' ? 'nightly' : 'v' + release?.version
  const notes = release ? releases + '/tag/' + encodeURIComponent(tag) : releases

  const update = async () => {
    if (!release?.available) return
    const ok = await confirm({
      title: `更新至 Mio ${release.version}？`,
      description:
        '安装前会自动备份数据库并保留当前程序。安装完成后 Mio 将重启，面板和设备更新会短暂中断。',
      confirm: '安装并重启',
    })
    if (ok) install.mutate(release.version)
  }

  let status = '开发版仅支持手动更新'
  if (info.installing && away > 60_000) status = '未能确认新版本已启动，请检查服务状态和启动日志'
  else if (info.installing && away) status = '正在重启 Mio…'
  else if (busy) status = '正在下载并安装更新…'
  else if (check.isFetching) status = '正在检查更新…'
  else if (check.isError) status = errorMessage(check.error)
  else if (release) {
    if (dev) status = '最新正式版 ' + release.version
    else if (release.available) status = '发现新版本 ' + release.version
    else status = release.version === info.version ? '已是最新版本' : '暂无可用更新'
  }

  return (
    <Card>
      <div className="flex flex-wrap items-center justify-between gap-4 p-5">
        <div className="flex min-w-0 items-center gap-3.5">
          <img src={logo} alt="" className="size-12 shrink-0" />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-base font-semibold tracking-tight wrap-anywhere">
                Mio{!dev && ' ' + info.version}
              </h2>
              <Badge variant={info.channel === 'stable' ? 'secondary' : 'default'}>
                {channelLabel[info.channel]}
              </Badge>
            </div>
            <p role="status" className="mt-1 text-[13px] text-muted-foreground wrap-anywhere">
              {status}
            </p>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button asChild size="sm" variant="ghost" className="max-sm:order-1">
            <a href={notes} target="_blank" rel="noreferrer">
              更新说明
              <ArrowUpRightIcon />
            </a>
          </Button>
          {release?.available && info.canInstall ? (
            <Button size="sm" pending={busy} disabled={check.isFetching} onClick={update}>
              <DownloadIcon />
              安装更新
            </Button>
          ) : (
            <Button
              size="sm"
              variant="outline"
              disabled={check.isFetching || busy}
              onClick={() => void check.refetch()}
            >
              <RefreshCwIcon className={check.isFetching ? 'animate-spin' : ''} />
              检查更新
            </Button>
          )}
        </div>
      </div>
      {info.installError && !busy && (
        <p role="alert" className="border-t px-5 py-3 text-[13px] text-destructive">
          {info.installError}
        </p>
      )}
      {release?.available && !info.canInstall && (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2 border-t px-5 py-3 text-[13px]">
          {info.deployment === 'docker' ? (
            <>
              <span>使用 Docker Compose 更新</span>
              <code className="text-xs text-muted-foreground">{composeUpdate}</code>
              <Button
                variant="ghost"
                size="sm"
                onClick={() => void copyText(composeUpdate, '已复制更新命令')}
              >
                <CopyIcon />
                复制命令
              </Button>
            </>
          ) : (
            <span>请从发布页下载并手动安装更新。</span>
          )}
        </div>
      )}
    </Card>
  )
}

export function System() {
  const [now, setNow] = useState(Date.now)
  const system = useQuery({
    queryKey: ['system'],
    queryFn: api.system,
    refetchInterval: ({ state }) => (state.data?.installing ? 1000 : 10_000),
    retry: false,
  })
  // Tick between samples without depending on the server and browser clocks agreeing.
  useEffect(() => {
    if (system.isError) return
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [system.isError])
  const elapsed = Math.max(0, Math.floor((now - system.dataUpdatedAt) / 1000))
  const info = system.data && { ...system.data, uptime: system.data.uptime + elapsed }

  // After an update, the open panel is that of the version before.
  const version = info?.version
  const opened = useRef(version)
  useEffect(() => {
    opened.current ??= version
    if (version !== opened.current) window.location.reload()
  }, [version])

  if (!info) return <Awaiting of={system} className="py-16" />

  return (
    <div className="@container grid grid-cols-1 gap-7">
      <VersionCard
        info={info}
        away={system.isError ? system.errorUpdatedAt - system.dataUpdatedAt : 0}
        onInstall={() => void system.refetch()}
      />

      <section className="grid gap-3">
        <SectionHeader title="运行状态" />
        {system.isError && !info.installing && (
          <p role="status" className="text-[13px] text-warning">
            刷新失败，当前显示上次获取的数据。
          </p>
        )}
        <Card>
          <dl className="grid grid-cols-2 gap-y-5 py-5 @2xl:grid-cols-4">
            {systemStats(info).map(([label, value]) => (
              <div key={label} className="px-4 even:border-l @2xl:px-5 @2xl:not-first:border-l">
                <dt className="text-[13px] text-muted-foreground">{label}</dt>
                <dd className="mt-1.5 text-base font-medium tracking-tight tabular-nums @2xl:text-lg">
                  {value}
                </dd>
              </div>
            ))}
          </dl>
        </Card>
      </section>

      <section className="grid gap-3">
        <SectionHeader
          title="运行环境"
          actions={
            <Button
              variant="outline"
              size="sm"
              onClick={() => void copyText(systemSummary(info), '已复制系统信息')}
            >
              <CopyIcon />
              复制
            </Button>
          }
        />
        <Card className="px-4 @xl:px-5">
          <dl className="grid divide-y @xl:grid-cols-2 @xl:gap-x-10 @xl:[&>*:nth-last-child(2)]:border-b-0">
            {systemEnvironment(info).map(([label, value]) => (
              <div key={label} className="flex items-center justify-between gap-3 py-3.5 text-sm">
                <dt className="shrink-0 text-muted-foreground">{label}</dt>
                <dd className="text-right wrap-anywhere tabular-nums">{value}</dd>
              </div>
            ))}
          </dl>
        </Card>
      </section>
    </div>
  )
}
