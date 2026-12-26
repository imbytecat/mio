import { useQuery } from '@tanstack/react-query'
import { AlertTriangleIcon, CheckIcon, CopyIcon, DownloadIcon } from 'lucide-react'
import { useMemo } from 'react'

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
import { copyText } from '@/lib/clipboard'
import { queries } from '@/lib/query'
import { formatCount, quoted, saveYAML, yamlFileName } from '@/lib/utils'

import { shareable, type ShareReport } from './share'

/** What sharing took out, in a few lines. */
function summarize(report: ShareReport): string[] {
  const out: string[] = []
  if (report.slots.length > 0)
    out.push(`仅保留来源名称（${quoted(report.slots)}），导入后需重新关联`)
  if (report.ruleSets.length > 0)
    out.push(`包含 ${report.ruleSets.length} 个规则集，导入时将添加到接收方的规则库`)
  if (report.nodes.length > 0)
    out.push(`已移除直接写在配置里的 ${formatCount(report.nodes.length)} 个节点`)
  if (report.named.length > 0)
    out.push(`已移除对 ${formatCount(report.named.length)} 个节点的直接引用`)
  if (report.removed.length > 0) out.push(`已移除 ${report.removed.join('、')}`)
  out.push('保留策略组、分流规则、DNS 设置和注释')
  return out
}

/** A profile as it goes to someone else's Mio, to copy or save as a file. */
export function ShareDialog({ name, text }: { name: string; text: string }) {
  return (
    <DialogContent className="flex flex-col sm:max-w-2xl">
      <Shared name={name} text={text} />
    </DialogContent>
  )
}

function Shared({ name, text }: { name: string; text: string }) {
  const ruleSets = useQuery(queries.ruleSets)
  // The names of its nodes, which groups and rules may use.
  const inspection = useQuery(queries.inspection(text, { wait: true }))
  // Sets of the rule library go as what they hold, so they are needed first.
  const shared = useMemo(() => {
    if (!ruleSets.data || !inspection.data) return undefined
    return shareable(text, ruleSets.data, inspection.data.nodes)
  }, [text, ruleSets.data, inspection.data])

  return (
    <>
      <DialogHeader>
        <DialogTitle>分享「{name}」</DialogTitle>
        <DialogDescription>
          分享前请检查副本中的地址和规则。接收方可通过「新建配置」导入文件或粘贴 YAML。
        </DialogDescription>
      </DialogHeader>
      {shared === undefined ? (
        <Awaiting of={[ruleSets, inspection]} className="py-10" />
      ) : shared ? (
        <div className="flex min-h-0 flex-col gap-4 overflow-y-auto">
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
                分享前请确认
              </span>
              <ul className="grid list-disc gap-1 pl-10">
                {shared.report.checks.map((check) => (
                  <li key={check}>{check}</li>
                ))}
              </ul>
            </div>
          )}
          {/* Gives way first on short screens, so the buttons stay in sight. */}
          <div className="h-64 min-h-28 overflow-hidden rounded-lg border">
            <CodeEditor label="分享的配置" value={shared.yaml} readOnly />
          </div>
        </div>
      ) : (
        <p className="text-sm text-destructive">YAML 语法错误，请修复后再分享。</p>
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
        <Button
          disabled={!shared}
          onClick={() => shared && void copyText(shared.yaml, '已复制配置副本')}
        >
          <CopyIcon />
          复制
        </Button>
      </DialogFooter>
    </>
  )
}
