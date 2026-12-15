import { useQuery } from '@tanstack/react-query'
import { ArchiveRestoreIcon, CopyIcon, DownloadIcon, HistoryIcon, RocketIcon } from 'lucide-react'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'

import { CodeEditor } from '@/components/code-editor'
import { usePublish } from '@/components/publish-dialog'
import { Button } from '@/components/ui/button'
import { Segmented, Tooltip } from '@/components/ui/menu'
import { Badge, Empty, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import type { VersionInfo } from '@/lib/types'
import { cn, copyText, formatBytes, formatTime, timeAgo } from '@/lib/utils'
import { setText, undo, useEditor } from '@/store/editor'

type Compare = 'draft' | 'previous'

function useVersionBody(id: number | undefined) {
  return useQuery({
    queryKey: ['version', id],
    queryFn: () => api.version(id!),
    enabled: id !== undefined,
    // Versions never change once published.
    staleTime: Infinity,
    select: (v) => v.body,
  })
}

function download(name: string, body: string) {
  const url = URL.createObjectURL(new Blob([body], { type: 'text/yaml;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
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
        <span className="text-sm font-medium tabular">第 {version.number} 版</span>
        {live && <Badge variant="success">线上</Badge>}
        <span className="ml-auto text-xs text-muted-foreground">{timeAgo(version.created)}</span>
      </div>
      <p
        className={cn(
          'truncate text-xs',
          version.note ? 'text-foreground/80' : 'text-muted-foreground',
        )}
      >
        {version.note || '没有说明'}
      </p>
      <p className="text-xs text-muted-foreground tabular">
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
  const list = useMemo(
    () => [...(versions.data ?? [])].sort((a, b) => b.number - a.number),
    [versions.data],
  )
  const [selectedId, setSelectedId] = useState<number | null>(null)
  const [compare, setCompare] = useState<Compare>('draft')

  const selected = list.find((v) => v.id === selectedId) ?? list[0]
  const previous = selected ? list.find((v) => v.number < selected.number) : undefined
  const body = useVersionBody(selected?.id)
  const previousBody = useVersionBody(compare === 'previous' ? previous?.id : undefined)

  if (versions.isPending) {
    return (
      <div className="flex h-full items-center justify-center">
        <Spinner />
      </div>
    )
  }
  if (versions.isError) {
    return <Empty title="无法加载历史版本">{errorMessage(versions.error)}</Empty>
  }
  if (!selected) {
    return (
      <Empty
        icon={<HistoryIcon />}
        title="还没有发布过"
        className="h-full"
        action={
          <Button onClick={() => openPublish(true)}>
            <RocketIcon />
            发布第一版
          </Button>
        }
      >
        每次发布都会留下一个版本，可以在这里对比改动，或者把旧版本恢复到草稿。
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
    toast.success(`已把第 ${selected.number} 版恢复到草稿`, {
      description: '发布之后设备才会拿到。',
      action: { label: '撤销', onClick: () => undo() },
    })
  }

  return (
    <div className="flex h-full min-h-0 flex-col md:flex-row">
      <aside className="flex max-h-56 shrink-0 flex-col border-b md:max-h-none md:w-72 md:border-r md:border-b-0">
        <div className="min-h-0 flex-1 space-y-0.5 overflow-y-auto p-2">
          {list.map((v, i) => (
            <VersionItem
              key={v.id}
              version={v}
              live={i === 0}
              selected={v.id === selected.id}
              onSelect={() => setSelectedId(v.id)}
            />
          ))}
        </div>
        <p className="hidden border-t px-4 py-2.5 text-xs text-muted-foreground md:block">
          保留最近 50 个版本
        </p>
      </aside>

      <section className="flex min-h-0 min-w-0 flex-1 flex-col">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2 border-b px-4 py-3 md:px-5">
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2">
              <h2 className="text-sm font-medium">第 {selected.number} 版</h2>
              <span className="text-xs text-muted-foreground">{formatTime(selected.created)}</span>
            </div>
            <p className="truncate text-xs text-muted-foreground">
              {compare === 'draft'
                ? `从第 ${selected.number} 版到当前草稿的改动`
                : previous
                  ? `第 ${selected.number} 版相对第 ${previous.number} 版的改动`
                  : '这是保留下来的最早一版，显示完整内容'}
            </p>
          </div>
          <Segmented
            size="sm"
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
                onClick={() => {
                  if (text === undefined) return
                  void copyText(text).then((ok) =>
                    ok ? toast.success('已复制') : toast.error('复制失败'),
                  )
                }}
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
                  text !== undefined && download(`${name}-第${selected.number}版.yaml`, text)
                }
              >
                <DownloadIcon />
              </Button>
            </Tooltip>
          </div>
        </div>

        {same && (
          <p className="border-b bg-muted/40 px-5 py-2 text-xs text-muted-foreground">
            {compare === 'draft' ? '当前草稿与这一版完全相同。' : '与上一版完全相同。'}
          </p>
        )}

        <div className="min-h-0 flex-1">
          {body.isError || previousBody.isError ? (
            <p className="p-5 text-sm text-destructive">
              {errorMessage(body.error ?? previousBody.error)}
            </p>
          ) : ready ? (
            <CodeEditor key={`${selected.id}:${compare}`} value={target} original={base} readOnly />
          ) : (
            <div className="flex h-full items-center justify-center">
              <Spinner />
            </div>
          )}
        </div>
      </section>
    </div>
  )
}
