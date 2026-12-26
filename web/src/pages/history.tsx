import { useQuery } from '@tanstack/react-query'
import { ArchiveRestoreIcon, CopyIcon, DownloadIcon, HistoryIcon, RocketIcon } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'

import { Changes, ResourceUpdates } from '@/components/changes'
import { CodeEditor } from '@/components/code-editor'
import { usePublish } from '@/components/publish-dialog'
import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import { Segmented, Tooltip } from '@/components/ui/menu'
import { Badge, Empty } from '@/components/ui/misc'
import { api } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import type { VersionInfo } from '@/lib/types'
import { cn, formatBytes, formatTime, saveYAML, timeAgo, yamlFileName } from '@/lib/utils'
import { setText, undoable, useEditor } from '@/store/editor'

type Compare = 'draft' | 'previous'

function useVersionBody(profileId: string, number: number | undefined) {
  return useQuery({
    queryKey: ['version', profileId, number],
    queryFn: () => api.version(profileId, number!),
    enabled: number !== undefined,
    // Versions never change once published.
    staleTime: Infinity,
  })
}

function VersionItem({
  version,
  live,
  selected,
  onSelect,
}: {
  version: VersionInfo
  live: boolean
  selected: boolean
  onSelect: () => void
}) {
  return (
    <button
      type="button"
      onClick={onSelect}
      className={cn(
        'grid w-full gap-0.5 rounded-lg px-3 py-2.5 text-left transition-colors',
        selected ? 'bg-accent' : 'hover:bg-muted/60',
      )}
    >
      <div className="flex items-center gap-2">
        <span className="text-sm font-medium tabular-nums">第 {version.number} 版</span>
        {live && <Badge variant="success">线上</Badge>}
        <span className="ml-auto text-xs text-muted-foreground">{timeAgo(version.created)}</span>
      </div>
      <p
        className={cn(
          'truncate text-xs',
          version.note ? 'text-foreground/80' : 'text-muted-foreground',
        )}
      >
        {version.note || '无版本说明'}
      </p>
      <p className="text-xs text-muted-foreground tabular-nums">
        {formatTime(version.created)} · {formatBytes(version.size)}
      </p>
    </button>
  )
}

export function HistoryPage() {
  const profileId = useEditor((s) => s.profileId) ?? ''
  const name = useEditor((s) => s.name)
  const draft = useEditor((s) => s.text)
  const openPublish = usePublish((s) => s.setOpen)
  const versions = useQuery({
    queryKey: ['versions', profileId],
    queryFn: () => api.versions(profileId),
  })
  // The newest first.
  const list = versions.data ?? []
  const [chosen, setChosen] = useState<number | null>(null)
  const [compare, setCompare] = useState<Compare>('draft')

  const selected = list.find((v) => v.number === chosen) ?? list[0]
  const previous = selected ? list.find((v) => v.number < selected.number) : undefined
  const body = useVersionBody(profileId, selected?.number)
  const previousBody = useVersionBody(
    profileId,
    compare === 'previous' ? previous?.number : undefined,
  )

  if (!versions.data) return <Awaiting of={versions} className="h-full" />
  if (!selected) {
    return (
      <Empty
        icon={<HistoryIcon />}
        title="暂无发布记录"
        className="h-full"
        action={
          <Button onClick={() => openPublish(true)}>
            <RocketIcon />
            首次发布
          </Button>
        }
      >
        发布后可对比历史版本，或将指定版本恢复至草稿。
      </Empty>
    )
  }

  const text = body.data
  const base = compare === 'draft' ? text : previous ? previousBody.data : ''
  const target = compare === 'draft' ? draft : text
  const ready = text !== undefined && base !== undefined && target !== undefined
  const same = ready && base === target
  const isDraft = text !== undefined && text === draft

  const restore = () => {
    if (text === undefined) return
    setText(text, `恢复第 ${selected.number} 版`)
    toast.success(`已将第 ${selected.number} 版恢复至草稿`, {
      description: '发布后，设备下次更新配置时生效。',
      ...undoable(),
    })
  }

  return (
    <div className="flex h-full flex-col overflow-y-auto lg:flex-row lg:overflow-hidden">
      <aside
        aria-label="版本"
        className="flex max-h-56 shrink-0 flex-col border-b lg:max-h-none lg:w-72 lg:border-r lg:border-b-0"
      >
        <div className="min-h-0 flex-1 space-y-0.5 overflow-y-auto p-2">
          {list.map((v, i) => (
            <VersionItem
              key={v.number}
              version={v}
              live={i === 0}
              selected={v === selected}
              onSelect={() => setChosen(v.number)}
            />
          ))}
        </div>
        <p className="hidden border-t px-4 py-2.5 text-xs text-muted-foreground lg:block">
          保留最近 50 个版本
        </p>
      </aside>

      <section className="flex min-w-0 flex-1 flex-col lg:overflow-y-auto">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2 border-b px-4 py-3 md:px-5">
          <div className="min-w-0 flex-1 basis-56">
            <div className="flex items-center gap-2">
              <h2 className="text-sm font-medium">第 {selected.number} 版</h2>
              <span className="text-xs text-muted-foreground">{formatTime(selected.created)}</span>
            </div>
            <p className="truncate text-xs text-muted-foreground">
              {compare === 'draft'
                ? `从第 ${selected.number} 版到当前草稿的改动`
                : previous
                  ? `第 ${selected.number} 版相对第 ${previous.number} 版的改动`
                  : '当前为最早保留的版本，显示完整配置'}
            </p>
          </div>
          <Segmented
            size="sm"
            aria-label="和哪一版对比"
            value={compare}
            onChange={setCompare}
            options={[
              { value: 'draft', label: '对比草稿' },
              { value: 'previous', label: '对比上一版' },
            ]}
          />
          <div className="flex items-center gap-1">
            <Tooltip content={isDraft ? '草稿与这一版相同' : '可以撤销'}>
              <span>
                <Button
                  size="sm"
                  variant="outline"
                  onClick={restore}
                  disabled={text === undefined || isDraft}
                >
                  <ArchiveRestoreIcon />
                  恢复到草稿
                </Button>
              </span>
            </Tooltip>
            <Tooltip content="复制">
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="复制"
                disabled={text === undefined}
                onClick={() => text !== undefined && void copyText(text, '已复制')}
              >
                <CopyIcon />
              </Button>
            </Tooltip>
            <Tooltip content="下载">
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="下载"
                disabled={text === undefined}
                onClick={() =>
                  text !== undefined &&
                  saveYAML(yamlFileName(`${name}-第${selected.number}版`), text)
                }
              >
                <DownloadIcon />
              </Button>
            </Tooltip>
          </div>
        </div>

        {ready && (
          <div className="grid max-h-32 shrink-0 gap-2 overflow-auto border-b px-4 py-3 md:px-5">
            {same ? (
              <p className="text-xs text-muted-foreground">配置文件内容相同</p>
            ) : (
              <Changes before={base} after={target} />
            )}
            <ResourceUpdates text={text} at={selected.created} />
          </div>
        )}

        <div className="min-h-72 flex-1">
          {ready ? (
            <CodeEditor
              key={`${selected.number}:${compare}`}
              label="版本内容"
              value={target}
              original={base}
              readOnly
            />
          ) : (
            <Awaiting of={[body, previousBody]} className="h-full" />
          )}
        </div>
      </section>
    </div>
  )
}
