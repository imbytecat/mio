import { useQuery } from '@tanstack/react-query'
import { LinkIcon, PlusIcon, RocketIcon } from 'lucide-react'
import { useState } from 'react'

import { CreateLinkDialog, LinkCard, isLoopback } from '@/components/distribution/link-card'
import { UsageChoice } from '@/components/distribution/usage-choice'
import { LevelIcon } from '@/components/problems'
import { usePublish } from '@/components/publish-dialog'
import { Button } from '@/components/ui/button'
import { Card, Empty, Loading } from '@/components/ui/misc'
import { errorMessage } from '@/lib/api'
import { useIntentOf } from '@/lib/intent'
import { queries } from '@/lib/query'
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
      {unpublished && <LevelIcon level="warning" />}
      <p className="min-w-0 flex-1 text-muted-foreground">
        {unpublished ? (
          <>
            <span className="font-medium text-foreground">尚未发布。</span>
            发布后链接可用。
          </>
        ) : (
          <>
            <span className="font-medium text-foreground">草稿包含未发布的更改。</span>
            当前分发版本为第 {number} 版（{timeAgo(at)}发布）。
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
  const links = useQuery(queries.links(profileId))
  const [creating, setCreating] = useState(false)
  useIntentOf('add-link', () => setCreating(true), links.isSuccess)
  const list = links.data ?? []

  return (
    <div className="mx-auto grid max-w-4xl grid-cols-1 gap-5 px-4 py-6 md:px-6">
      <div className="flex items-center justify-between gap-3">
        <h2 className="text-base font-semibold">
          设备订阅
          <span className="ml-2 text-sm font-normal text-muted-foreground">{list.length}</span>
        </h2>
        {list.length > 0 && (
          <Button size="sm" onClick={() => setCreating(true)}>
            <PlusIcon />
            添加设备
          </Button>
        )}
      </div>

      <PublishNotice />

      {links.isPending ? (
        <Loading />
      ) : links.isError ? (
        <Card>
          <Empty title="无法加载订阅链接">{errorMessage(links.error)}</Empty>
        </Card>
      ) : list.length === 0 ? (
        <Card>
          <Empty
            icon={<LinkIcon />}
            title="暂无设备"
            action={
              <Button onClick={() => setCreating(true)}>
                <PlusIcon />
                添加设备
              </Button>
            }
          >
            为每台设备生成独立的订阅链接。
          </Empty>
        </Card>
      ) : (
        <div className="grid grid-cols-1 gap-3">
          {list.map((link) => (
            <LinkCard key={link.id} link={link} />
          ))}
        </div>
      )}

      {list.length > 0 && <UsageChoice />}

      {list.length > 0 && isLoopback() && (
        <p className="flex items-center gap-2 rounded-lg bg-warning/10 px-3 py-2 text-sm">
          <LevelIcon level="warning" />
          当前链接仅限本机。请用其他设备能访问的地址打开 Mio 再复制链接。
        </p>
      )}
      <CreateLinkDialog open={creating} onOpenChange={setCreating} first={list.length === 0} />
    </div>
  )
}
