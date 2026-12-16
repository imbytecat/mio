import { useQuery } from '@tanstack/react-query'
import { AlertTriangleIcon, CheckIcon, CopyIcon, DownloadIcon } from 'lucide-react'
import { useMemo } from 'react'
import { toast } from 'sonner'

import { CodeEditor } from '@/components/code-editor'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { copyText, saveYAML, yamlFileName } from '@/lib/utils'

import { shareable, type ShareReport } from './share'

/** What sharing took out, in a few lines. */
function summarize(report: ShareReport): string[] {
  const out: string[] = []
  if (report.slots.length > 0) {
    const names = report.slots.map((s) => `「${s}」`).join('')
    out.push(`用到的订阅和节点只留下名称：${names}，朋友从自己的节点库里选`)
  }
  if (report.ruleSets.length > 0)
    out.push(
      `规则用到的 ${report.ruleSets.length} 个规则集合一起带上，朋友导入时会放进自己的规则库`,
    )
  if (report.nodes.length > 0) out.push(`去掉了直接写在配置里的 ${report.nodes.length} 个节点`)
  if (report.named.length > 0)
    out.push(`去掉了按名称用到的 ${report.named.length} 个节点，朋友那边没有它们`)
  if (report.removed.length > 0) out.push(`去掉了 ${report.removed.join('、')}`)
  out.push('策略组、规则、DNS 和其他设置原样保留，注释也在')
  return out
}

/** A profile as it goes to someone else's Mio, to copy or save as a file. */
export function ShareDialog({
  name,
  text,
  onClose,
}: {
  name: string
  text: string
  onClose: () => void
}) {
  const ruleSets = useQuery({ queryKey: ['rulesets'], queryFn: api.ruleSets })
  // The names the library's nodes have here, which groups and rules may use.
  const inspection = useQuery({ queryKey: ['inspect', text], queryFn: () => api.inspect(text) })
  // Sets of the rule library go as what they hold, so they are needed first.
  const shared = useMemo(() => {
    if (!ruleSets.data || inspection.isPending) return undefined
    const nodes = (inspection.data?.nodes ?? []).filter((n) => n.source !== '').map((n) => n.name)
    return shareable(text, ruleSets.data, nodes)
  }, [text, ruleSets.data, inspection.isPending, inspection.data])

  const copy = async () => {
    if (!shared) return
    if (await copyText(shared.yaml)) toast.success('已复制，发给朋友吧')
    else toast.error('复制失败，下载成文件再发吧')
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="flex flex-col sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>分享「{name}」</DialogTitle>
          <DialogDescription>
            发出去的是去掉隐私数据的副本。朋友在自己的 Mio 里「新建配置 → 粘贴
            YAML」粘贴或读取文件，再在「节点」页从自己的节点库里选上订阅和节点。
          </DialogDescription>
        </DialogHeader>
        {shared === undefined ? (
          ruleSets.isError ? (
            <p className="text-sm text-destructive">{errorMessage(ruleSets.error)}</p>
          ) : (
            <div className="flex justify-center py-10">
              <Spinner />
            </div>
          )
        ) : shared ? (
          <div className="flex min-h-0 flex-col gap-4">
            <ul className="grid shrink-0 gap-1.5 text-sm">
              {summarize(shared.report).map((line) => (
                <li key={line} className="flex gap-2">
                  <CheckIcon className="mt-0.5 size-4 shrink-0 text-success" />
                  <span>{line}</span>
                </li>
              ))}
            </ul>
            {shared.report.checks.length > 0 && (
              <div className="tone tone-amber grid shrink-0 gap-1.5 rounded-lg px-3 py-2.5 text-sm">
                <span className="flex items-center gap-2 font-medium">
                  <AlertTriangleIcon className="size-4 shrink-0" />
                  发送前看一眼
                </span>
                <ul className="grid list-disc gap-1 pl-10">
                  {shared.report.checks.map((check) => (
                    <li key={check}>{check}</li>
                  ))}
                </ul>
              </div>
            )}
            {/* Gives way on short screens, so the buttons stay in sight. */}
            <div className="h-64 min-h-28 overflow-hidden rounded-lg border">
              <CodeEditor value={shared.yaml} readOnly />
            </div>
          </div>
        ) : (
          <p className="text-sm text-destructive">YAML 有语法错误，改好后再分享。</p>
        )}
        <DialogFooter>
          <Button
            variant="outline"
            disabled={!shared}
            onClick={() => shared && saveYAML(yamlFileName(`${name} 分享`), shared.yaml)}
          >
            <DownloadIcon />
            下载文件
          </Button>
          <Button disabled={!shared} onClick={() => void copy()}>
            <CopyIcon />
            复制
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
