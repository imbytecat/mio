import { useQuery } from '@tanstack/react-query'
import { AlertTriangleIcon, CheckIcon, CopyIcon, DownloadIcon } from 'lucide-react'

import { CodeEditor } from '@/components/code-editor'
import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import {
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { api } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { saveYAML, yamlFileName } from '@/lib/utils'

/** A profile as it goes to someone else's Mio, to copy or save as a file. */
export function ShareDialog({ name, text }: { name: string; text: string }) {
  const query = useQuery({
    queryKey: ['shared', text],
    queryFn: ({ signal }) => api.share(text, signal),
    gcTime: 0,
  })
  const shared = query.data
  return (
    <DialogContent className="flex flex-col sm:max-w-2xl">
      <DialogHeader>
        <DialogTitle>分享“{name}”</DialogTitle>
        <DialogDescription>对方可以在“新建配置”中导入。</DialogDescription>
      </DialogHeader>
      {shared ? (
        <div className="flex min-h-0 flex-col gap-4 overflow-y-auto">
          <ul className="grid shrink-0 gap-1.5 text-sm">
            {shared.summary.map((line) => (
              <li key={line} className="flex gap-2">
                <CheckIcon className="mt-0.5 size-4 shrink-0 text-success" />
                <span>{line}</span>
              </li>
            ))}
          </ul>
          {shared.checks.length > 0 && (
            <div className="tone tone-amber grid shrink-0 gap-1.5 rounded-lg px-3 py-2.5 text-sm">
              <span className="flex items-center gap-2 font-medium">
                <AlertTriangleIcon className="size-4 shrink-0" />
                分享前请确认
              </span>
              <ul className="grid list-disc gap-1 pl-10">
                {shared.checks.map((check) => (
                  <li key={check}>{check}</li>
                ))}
              </ul>
            </div>
          )}
          {/* Gives way first on short screens, so the buttons stay in sight. */}
          <div className="h-64 min-h-28 overflow-hidden rounded-lg border">
            <CodeEditor label="分享的配置" value={shared.text} readOnly />
          </div>
        </div>
      ) : (
        <Awaiting of={query} failure="无法分享" className="py-10" />
      )}
      <DialogFooter>
        <Button
          variant="outline"
          disabled={!shared}
          onClick={() => shared && saveYAML(yamlFileName(`${name} 分享`), shared.text)}
        >
          <DownloadIcon />
          下载文件
        </Button>
        <Button disabled={!shared} onClick={() => shared && void copyText(shared.text, '已复制')}>
          <CopyIcon />
          复制
        </Button>
      </DialogFooter>
    </DialogContent>
  )
}
