import { useQuery } from '@tanstack/react-query'
import { EyeIcon } from 'lucide-react'
import { useState } from 'react'

import { CodeEditor } from '@/components/code-editor'
import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import {
  DialogContent,
  DialogDescription,
  DialogFor,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Facts } from '@/components/ui/item'
import { Select } from '@/components/ui/menu'
import { Badge } from '@/components/ui/misc'
import type { Device } from '@/lib/types'
import { formatBytes } from '@/lib/utils'
import { useEditor } from '@/store/editor'

import { outputOf, useTargets } from './targets'

/** Shows what devices get of the draft, first those with a client. */
export function DraftPreviewButton({
  target,
  size = 'sm',
}: {
  target?: string
  size?: 'sm' | 'default'
}) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button size={size} variant="outline" onClick={() => setOpen(true)}>
        <EyeIcon />
        预览
      </Button>
      <DialogFor value={open || null} onClose={() => setOpen(false)}>
        {() => <OutputPreview target={target} />}
      </DialogFor>
    </>
  )
}

/** What a device gets of the published version, or what any of them would get of the draft. */
export function OutputPreview({
  device,
  target: first = '',
}: {
  device?: Device
  /** The client to begin with. */
  target?: string | undefined
}) {
  const all = useTargets()
  const [chosen, setChosen] = useState(device?.target ?? first)
  const targets = all.data ?? []
  const target = targets.find((t) => t.id === chosen) ?? targets[0]
  const text = useEditor((s) => (device ? s.published : s.text))
  const version = useEditor((s) => s.publishedNumber)
  const compiled = useQuery(outputOf(target?.id, text, !device || version !== null))
  return (
    <DialogContent className="flex h-[min(86dvh,880px)] max-w-4xl flex-col gap-0 overflow-hidden p-0">
      <DialogHeader className="border-b px-5 py-4 pr-12">
        <DialogTitle className="flex flex-wrap items-center gap-2">
          {device ? `「${device.name}」获取到的配置` : '草稿预览'}
          {!device && targets.length > 1 ? (
            <Select
              size="sm"
              aria-label="客户端"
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
          <Facts
            of={[
              device ? `第 ${version} 版` : '发布后设备将获取到这些内容',
              compiled.data && formatBytes(compiled.data.bytes),
              compiled.data && `gzip ${formatBytes(compiled.data.gzip)}`,
              '已隐藏令牌',
            ]}
          />
        </DialogDescription>
      </DialogHeader>
      <div className="min-h-0 flex-1">
        {!compiled.data ? (
          <Awaiting of={[all, compiled]} failure="无法生成配置" className="h-full" />
        ) : (
          <CodeEditor
            key={target?.id}
            label="生成的配置"
            value={compiled.data.text}
            extension={target?.extension}
            readOnly
          />
        )}
      </div>
    </DialogContent>
  )
}
