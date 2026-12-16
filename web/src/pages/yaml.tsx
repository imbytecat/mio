import {
  AlertCircleIcon,
  AlertTriangleIcon,
  CheckIcon,
  CopyIcon,
  DownloadIcon,
  GitCompareArrowsIcon,
  Share2Icon,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'

import { CodeEditor, type LineDiagnostic } from '@/components/code-editor'
import { ShareDialog } from '@/components/distribution/share-dialog'
import { Button } from '@/components/ui/button'
import { Tooltip } from '@/components/ui/menu'
import { Badge } from '@/components/ui/misc'
import { useIntentOf } from '@/lib/intent'
import { cn, copyText, saveYAML, yamlFileName } from '@/lib/utils'
import { describeYamlError } from '@/lib/yaml'
import { docOf, redo, setText, undo, useDiagnostics, useEditor } from '@/store/editor'

function localDiagnostics(text: string): LineDiagnostic[] {
  const doc = docOf(text)
  return [
    ...doc.errors.map((e) => ({
      line: e.linePos?.[0].line ?? 1,
      level: 'error' as const,
      message: `YAML 语法错误：${describeYamlError(e)}`,
    })),
    ...doc.warnings.map((w) => ({
      line: w.linePos?.[0].line ?? 1,
      level: 'warning' as const,
      message: describeYamlError(w),
    })),
  ]
}

function notify(label: string | null, verb: string) {
  if (label) toast(`${verb}：${label}`, { duration: 1500 })
}

export function YamlPage() {
  const text = useEditor((s) => s.text)
  const name = useEditor((s) => s.name)
  const published = useEditor((s) => s.published)
  const publishedNumber = useEditor((s) => s.publishedNumber)
  const inspection = useDiagnostics()
  const [compare, setCompare] = useState(false)
  const [sharing, setSharing] = useState(false)
  const [focus, setFocus] = useState<{ line: number; nonce: number } | null>(null)
  const [current, setCurrent] = useState<LineDiagnostic | null>(null)

  const diagnostics = useMemo(() => {
    const local = localDiagnostics(text)
    const hasLocal = local.some((d) => d.level === 'error')
    // The server's syntax errors are older than what the parser here sees.
    const server = inspection.flatMap((d) =>
      d.line && !(hasLocal && d.message.startsWith('YAML 语法错误'))
        ? [{ line: d.line, level: d.level, message: d.message }]
        : [],
    )
    return [...local, ...server].sort((a, b) => a.line - b.line)
  }, [text, inspection])

  const errors = diagnostics.filter((d) => d.level === 'error').length
  const warnings = diagnostics.length - errors
  const canCompare = publishedNumber !== null
  const comparing = compare && canCompare

  useIntentOf('line', (i) => {
    setCurrent(diagnostics.find((d) => d.line === i.line) ?? null)
    setFocus({ line: i.line, nonce: Date.now() })
  })

  const jumpNext = () => {
    if (diagnostics.length === 0) return
    const at = current ? diagnostics.indexOf(current) : -1
    // After an edit the list is new: carry on from the line we were at.
    const next =
      at >= 0
        ? diagnostics[(at + 1) % diagnostics.length]!
        : (diagnostics.find((d) => d.line > (current?.line ?? 0)) ?? diagnostics[0]!)
    setCurrent(next)
    setFocus({ line: next.line, nonce: Date.now() })
  }

  const copy = async () => {
    if (await copyText(text)) toast.success('已复制 YAML')
    else toast.error('复制失败，请在编辑器中手动复制')
  }

  const download = () => saveYAML(yamlFileName(name), text)

  const shown = current && diagnostics.includes(current) ? current : null

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex h-10 shrink-0 items-center gap-2 border-b px-2 md:px-3">
        <Badge variant="outline" className="hidden sm:flex">
          Mihomo
        </Badge>
        {diagnostics.length === 0 ? (
          <span className="flex items-center gap-1.5 px-1.5 text-xs text-muted-foreground">
            <CheckIcon className="size-3.5 text-success" />
            未发现问题
          </span>
        ) : (
          <Tooltip content="定位下一个问题">
            <Button variant="ghost" size="xs" onClick={jumpNext} className="tabular-nums">
              {errors > 0 && (
                <span className="flex items-center gap-1">
                  <AlertCircleIcon className="text-destructive" />
                  {errors} 个错误
                </span>
              )}
              {warnings > 0 && (
                <span className="flex items-center gap-1">
                  <AlertTriangleIcon className="text-warning" />
                  {warnings} 个警告
                </span>
              )}
            </Button>
          </Tooltip>
        )}
        <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground">
          {shown && (
            <>
              <span className="tabular-nums">第 {shown.line} 行</span>
              <span className="mx-1.5 text-muted-foreground/50">·</span>
              {shown.message}
            </>
          )}
        </span>
        <Tooltip
          content={canCompare ? `和已发布的第 ${publishedNumber} 版对比` : '暂无已发布版本可供对比'}
        >
          {/* A wrapper keeps the tooltip working while the button is disabled. */}
          <span>
            <Button
              variant="ghost"
              size="xs"
              aria-pressed={comparing}
              disabled={!canCompare}
              onClick={() => setCompare((c) => !c)}
              className={cn(comparing && 'bg-accent text-accent-foreground')}
            >
              <GitCompareArrowsIcon />
              对比已发布
            </Button>
          </span>
        </Tooltip>
        <Tooltip content="分享配置副本（移除节点、订阅地址和密码）">
          <Button
            variant="ghost"
            size="icon-xs"
            aria-label="分享配置"
            onClick={() => setSharing(true)}
          >
            <Share2Icon />
          </Button>
        </Tooltip>
        <Tooltip content="复制">
          <Button variant="ghost" size="icon-xs" aria-label="复制 YAML" onClick={() => void copy()}>
            <CopyIcon />
          </Button>
        </Tooltip>
        <Tooltip content={`下载 ${yamlFileName(name)}`}>
          <Button variant="ghost" size="icon-xs" aria-label="下载 YAML" onClick={download}>
            <DownloadIcon />
          </Button>
        </Tooltip>
      </div>
      <CodeEditor
        className="flex-1"
        value={text}
        onChange={(t) => setText(t, '编辑 YAML', 'yaml')}
        onUndo={() => notify(undo(), '已撤销')}
        onRedo={() => notify(redo(), '已重做')}
        diagnostics={diagnostics}
        focusLine={focus}
        placeholder="# 输入 Mihomo 配置"
        original={comparing ? published : undefined}
      />
      {sharing && <ShareDialog name={name} text={text} onClose={() => setSharing(false)} />}
    </div>
  )
}
