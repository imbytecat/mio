import { useQuery } from '@tanstack/react-query'
import { LinkIcon, PlusIcon, RocketIcon, TriangleAlertIcon } from 'lucide-react'
import { useState } from 'react'

import { CreateLinkDialog, LinkCard } from '@/components/distribution/link-card'
import { UsageChoice } from '@/components/distribution/usage-choice'
import { usePublish } from '@/components/publish-dialog'
import { Button } from '@/components/ui/button'
import { Card, Empty, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { useIntentOf } from '@/lib/intent'
import { cn, timeAgo } from '@/lib/utils'
import { useDirty, useEditor } from '@/store/editor'

function PublishNotice() {
  const number = useEditor((s) => s.publishedNumber)
  const at = useEditor((s) => s.publishedAt)
  const dirty = useDirty()
  const open = usePublish((s) => s.setOpen)
  if (number !== null && !dirty) return null
  const unpublished = number === null
  return (
    <div
      className={cn(
        'flex flex-wrap items-center gap-3 rounded-xl border px-4 py-3 text-sm',
        unpublished ? 'border-warning/40 bg-warning/5' : 'bg-muted/40',
      )}
    >
      {unpublished && <TriangleAlertIcon className="size-4 shrink-0 text-warning" />}
      <p className="min-w-0 flex-1 text-muted-foreground">
        {unpublished ? (
          <>
            <span className="font-medium text-foreground">还没有发布。</span>
            设备现在导入链接只会收到「这份配置还没有发布」，发布第一版后就能用了。
          </>
        ) : (
          <>
            <span className="font-medium text-foreground">草稿里有未发布的修改。</span>
            设备拿到的仍是第 {number} 版（{timeAgo(at)}发布）。
          </>
        )}
      </p>
      <Button size="sm" variant={unpublished ? 'default' : 'outline'} onClick={() => open(true)}>
        <RocketIcon />
        发布
      </Button>
    </div>
  )
}

export function LinksPage() {
  const profileId = useEditor((s) => s.profileId) ?? ''
  const name = useEditor((s) => s.name)
  const published = useEditor((s) => s.publishedNumber !== null)
  const links = useQuery({ queryKey: ['links', profileId], queryFn: () => api.links(profileId) })
  const [creating, setCreating] = useState(false)
  useIntentOf('add-link', () => setCreating(true))
  const list = links.data ?? []

  return (
    <div className="mx-auto grid max-w-4xl gap-5 px-4 py-6 md:px-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <p className="max-w-xl text-sm leading-relaxed text-muted-foreground">
          把链接导入客户端就能使用。设备拿到的是最新<span className="text-foreground">发布</span>
          版本编译好的配置：订阅里的节点和规则列表都已写进文件，策略组的成员也已算好，Geo 数据库也从
          Mio 下载，设备不用再访问各个上游。草稿里的修改不会影响设备。
        </p>
        {list.length > 0 && (
          <Button onClick={() => setCreating(true)}>
            <PlusIcon />
            新建链接
          </Button>
        )}
      </div>

      <PublishNotice />

      {links.isPending ? (
        <div className="flex justify-center py-12">
          <Spinner />
        </div>
      ) : links.isError ? (
        <Card>
          <Empty title="无法加载订阅链接">{errorMessage(links.error)}</Empty>
        </Card>
      ) : list.length === 0 ? (
        <Card>
          <Empty
            icon={<LinkIcon />}
            title="还没有订阅链接"
            action={
              <Button onClick={() => setCreating(true)}>
                <PlusIcon />
                新建链接
              </Button>
            }
          >
            每台设备或每个人建一个链接，以后可以单独停用，也能看到它最近一次更新的时间。
          </Empty>
        </Card>
      ) : (
        <div className="grid gap-3">
          {list.map((link) => (
            <LinkCard key={link.id} link={link} profileName={name} published={published} />
          ))}
        </div>
      )}

      {list.length > 0 && <UsageChoice />}

      {list.length > 0 && (
        <p className="text-xs leading-relaxed text-muted-foreground">
          「一键导入」适用于 Clash Verge Rev、Mihomo Party、FlClash、Clash Meta for Android 等支持
          clash:// 链接的客户端；其他客户端复制链接后添加为远程配置（订阅）即可。Mio
          在后台按各自的更新间隔刷新订阅和规则列表，并建议客户端每 12 小时更新一次配置。
        </p>
      )}

      <CreateLinkDialog
        open={creating}
        onOpenChange={setCreating}
        profileId={profileId}
        first={list.length === 0}
      />
    </div>
  )
}
