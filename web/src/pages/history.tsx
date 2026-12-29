import { useQuery } from '@tanstack/react-query'
import { ArchiveRestoreIcon, CopyIcon, DownloadIcon, HistoryIcon } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'

import { Changes, EditedSince } from '@/components/changes'
import { CodeEditor } from '@/components/code-editor'
import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import { Segmented, Tooltip } from '@/components/ui/menu'
import { Badge, Empty } from '@/components/ui/misc'
import { api } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import type { VersionInfo } from '@/lib/types'
import { cn, formatTime, saveYAML, timeAgo, yamlFileName } from '@/lib/utils'
import { setText, undoable, useEditor } from '@/store/editor'

type Compare = 'previous' | 'draft'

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
        {live && <Badge variant="success">当前</Badge>}
        <span className="ml-auto text-xs text-muted-foreground">{timeAgo(version.created)}</span>
      </div>
      {version.note && <p className="truncate text-xs text-muted-foreground">{version.note}</p>}
    </button>
  )
}

export function HistoryPage() {
  const profileId = useEditor((s) => s.profileId) ?? ''
  const name = useEditor((s) => s.name)
  const draft = useEditor((s) => s.text)
  const versions = useQuery({
    queryKey: ['versions', profileId],
    queryFn: () => api.versions(profileId),
  })
  // The newest first.
  const list = versions.data ?? []
  const [chosen, setChosen] = useState<number | null>(null)
  const [compare, setCompare] = useState<Compare>('previous')

  const selected = list.find((v) => v.number === chosen) ?? list[0]
  const previous = selected ? list.find((v) => v.number < selected.number) : undefined
  const body = useVersionBody(profileId, selected?.number)
  const previousBody = useVersionBody(
    profileId,
    compare === 'previous' ? previous?.number : undefined,
  )

  if (!versions.data) return <Awaiting of={versions} className="h-full" />
  if (!selected) return <Empty icon={<HistoryIcon />} title="还没有发布过" className="h-full" />

  const text = body.data
  const base = compare === 'draft' ? text : previous ? previousBody.data : ''
  const target = compare === 'draft' ? draft : text
  const ready = text !== undefined && base !== undefined && target !== undefined
  const same = ready && base === target
  const isDraft = text !== undefined && text === draft

  const restore = () => {
    if (text === undefined) return
    setText(text, `恢复第 ${selected.number} 版`)
    toast.success(
      `已恢复第 ${selected.number} 版${selected === list[0] ? '' : '，发布后生效'}`,
      undoable(),
    )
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
            <h2 className="text-sm font-medium">第 {selected.number} 版</h2>
            <p className="text-xs text-muted-foreground">{formatTime(selected.created)}</p>
          </div>
          <Segmented
            size="sm"
            aria-label="和哪一版对比"
            value={compare}
            onChange={setCompare}
            options={[
              { value: 'previous', label: '对比上一版' },
              { value: 'draft', label: '对比现在的内容' },
            ]}
          />
          <div className="flex items-center gap-1">
            <Button
              size="sm"
              variant="outline"
              onClick={restore}
              disabled={text === undefined || isDraft}
            >
              <ArchiveRestoreIcon />
              恢复这个版本
            </Button>
            <Tooltip content="复制">
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="复制 YAML"
                disabled={text === undefined}
                onClick={() => text !== undefined && void copyText(text, '已复制 YAML')}
              >
                <CopyIcon />
              </Button>
            </Tooltip>
            <Tooltip content="下载">
              <Button
                size="icon-sm"
                variant="ghost"
                aria-label="下载 YAML"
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
          <div className="grid shrink-0 gap-2 border-b px-4 py-3 empty:hidden md:px-5 lg:max-h-48 lg:overflow-auto">
            {same ? (
              <p className="text-xs text-muted-foreground">内容相同</p>
            ) : (
              <Changes before={base} after={target} />
            )}
            <EditedSince text={text} at={selected.created} />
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
