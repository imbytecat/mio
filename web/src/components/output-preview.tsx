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
import { api } from '@/lib/api'
import type { Device } from '@/lib/types'
import { formatBytes } from '@/lib/utils'
import { useEditor } from '@/store/editor'

/** Shows what devices get of the draft. */
export function DraftPreviewButton({ size = 'sm' }: { size?: 'sm' | 'default' }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button size={size} variant="outline" onClick={() => setOpen(true)}>
        <EyeIcon />
        预览
      </Button>
      <DialogFor value={open || null} onClose={() => setOpen(false)}>
        {() => <OutputPreview />}
      </DialogFor>
    </>
  )
}

/** What a device gets of the published version, or what any of them would get of the draft. */
export function OutputPreview({ device }: { device?: Device }) {
  const text = useEditor((s) => (device ? s.published : s.text))
  const version = useEditor((s) => s.publishedNumber)
  const compiled = useQuery({
    queryKey: ['compiled', text],
    queryFn: ({ signal }) => api.compile(text, signal),
    enabled: !device || version !== null,
    // These are large, and out of date with the next edit.
    gcTime: 0,
  })
  return (
    <DialogContent className="flex h-[min(86dvh,880px)] max-w-4xl flex-col gap-0 overflow-hidden p-0">
      <DialogHeader className="border-b px-5 py-4 pr-12">
        <DialogTitle>{device ? `「${device.name}」获取到的配置` : '草稿预览'}</DialogTitle>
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
          <Awaiting of={compiled} failure="无法生成配置" className="h-full" />
        ) : (
          <CodeEditor label="生成的配置" value={compiled.data.text} readOnly />
        )}
      </div>
    </DialogContent>
  )
}
