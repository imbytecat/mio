import { useQuery } from '@tanstack/react-query'
import { EyeIcon } from 'lucide-react'
import { useState } from 'react'

import { CodeEditor } from '@/components/code-editor'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Select } from '@/components/ui/menu'
import { Badge, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import type { Target } from '@/lib/types'
import { formatBytes } from '@/lib/utils'
import { useEditor } from '@/store/editor'

import { useTargets } from './targets'

export function DraftPreviewButton() {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
        <EyeIcon />
        输出预览
      </Button>
      {open && <OutputPreview open onOpenChange={setOpen} />}
    </>
  )
}

/** A link fixes the published version and output format. Draft previews never publish. */
export function OutputPreview({
  open,
  onOpenChange,
  linkTarget,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  linkTarget?: Target
}) {
  const formats = useTargets()
  const [chosen, setChosen] = useState('')
  const targets = formats.data ?? []
  const target = linkTarget ?? targets.find((t) => t.id === chosen) ?? targets[0]
  const text = useEditor((s) => (linkTarget ? s.published : s.text))
  const version = useEditor((s) => s.publishedNumber)
  const compiled = useQuery({
    queryKey: ['compiled', target?.id, text],
    queryFn: ({ signal }) => api.compile(text, target!.id, signal),
    enabled: open && !!target && (!linkTarget || version !== null),
    gcTime: 0,
    retry: false,
  })
  const error = formats.error ?? compiled.error
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex h-[min(86dvh,880px)] max-w-4xl flex-col gap-0 overflow-hidden p-0">
        <DialogHeader className="border-b px-5 py-4 pr-12">
          <DialogTitle className="flex flex-wrap items-center gap-2">
            {linkTarget ? '设备配置预览' : '输出预览'}
            {!linkTarget && targets.length > 1 ? (
              <Select
                size="sm"
                aria-label="输出格式"
                className="w-auto"
                value={target?.id ?? ''}
                options={targets.map((t) => ({ value: t.id, label: t.name }))}
                onChange={setChosen}
              />
            ) : (
              target && <Badge variant="outline">{target.name}</Badge>
            )}
          </DialogTitle>
          <DialogDescription>
            {linkTarget ? '已发布 · 第 ' + version + ' 版' : '当前草稿'}
            {compiled.data &&
              ' · ' +
                formatBytes(compiled.data.bytes) +
                ' · gzip ' +
                formatBytes(compiled.data.gzip)}
            {' · 已隐藏订阅链接令牌'}
          </DialogDescription>
        </DialogHeader>
        <div className="min-h-0 flex-1">
          {error ? (
            <p className="p-5 text-sm text-destructive">{errorMessage(error)}</p>
          ) : !target && !formats.isPending ? (
            <p className="p-5 text-sm text-muted-foreground">暂无可用输出格式</p>
          ) : !compiled.data ? (
            <div className="flex h-full items-center justify-center gap-2 text-sm text-muted-foreground">
              <Spinner />
              正在生成预览…
            </div>
          ) : (
            <CodeEditor key={target?.id} value={compiled.data.text} readOnly />
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
