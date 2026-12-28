import { CheckIcon, CopyIcon, DownloadIcon, GitCompareArrowsIcon, Share2Icon } from 'lucide-react'
import { useMemo, useState } from 'react'

import { CodeEditor, type LineDiagnostic } from '@/components/code-editor'
import { LevelIcon } from '@/components/problems'
import { ShareDialog } from '@/components/profiles/share-dialog'
import { Button } from '@/components/ui/button'
import { DialogFor } from '@/components/ui/dialog'
import { Tooltip } from '@/components/ui/menu'
import { copyText } from '@/lib/clipboard'
import { useIntentOf } from '@/lib/intent'
import { cn, formatCount, saveYAML, yamlFileName } from '@/lib/utils'
import { redo, setText, undo, useDiagnostics, useDraftDoc, useEditor } from '@/store/editor'

export function YamlPage() {
  const text = useEditor((s) => s.text)
  const name = useEditor((s) => s.name)
  const published = useEditor((s) => s.published)
  const publishedNumber = useEditor((s) => s.publishedNumber)
  const problems = useDiagnostics()
  const { warnings: noticed } = useDraftDoc()
  const [compare, setCompare] = useState(false)
  const [sharing, setSharing] = useState(false)
  const [focus, setFocus] = useState<{ line: number; nonce: number } | null>(null)
  const [current, setCurrent] = useState<LineDiagnostic | null>(null)

  const diagnostics = useMemo(
    () =>
      [
        ...problems,
        ...noticed.map(({ linePos, message }) => ({
          line: linePos?.[0].line,
          level: 'warning' as const,
          message,
        })),
      ]
        .flatMap(({ line, level, message }) => (line ? [{ line, level, message }] : []))
        .sort((a, b) => a.line - b.line),
    [problems, noticed],
  )

  const firstError = diagnostics.find((d) => d.level === 'error')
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
      (at >= 0
        ? diagnostics[(at + 1) % diagnostics.length]
        : current
          ? diagnostics.find((d) => d.line > current.line)
          : firstError) ?? diagnostics[0]!
    setCurrent(next)
    setFocus({ line: next.line, nonce: Date.now() })
  }

  const shown = current && diagnostics.includes(current) ? current : firstError

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex shrink-0 flex-wrap items-center gap-x-2 gap-y-1 border-b px-2 py-2 md:px-3">
        {diagnostics.length === 0 ? (
          <span className="flex items-center gap-1.5 px-1.5 text-xs text-muted-foreground">
            <CheckIcon className="size-3.5 text-success" />
            没有问题
          </span>
        ) : (
          <Tooltip content="定位下一个问题">
            <Button variant="ghost" size="xs" onClick={jumpNext} className="tabular-nums">
              {errors > 0 && (
                <span className="flex items-center gap-1">
                  <LevelIcon level="error" className="size-3.5" />
                  {formatCount(errors)} 个错误
                </span>
              )}
              {warnings > 0 && (
                <span className="flex items-center gap-1">
                  <LevelIcon level="warning" className="size-3.5" />
                  {formatCount(warnings)} 个警告
                </span>
              )}
            </Button>
          </Tooltip>
        )}
        {/* On a phone it has a line of its own, with room for all of it. */}
        {shown && (
          <p
            title={shown.message}
            className="min-w-0 text-xs text-muted-foreground max-md:order-last max-md:basis-full max-md:px-1.5 md:flex-1 md:truncate"
          >
            <span className="tabular-nums">第 {shown.line} 行</span>
            <span className="mx-1.5 text-muted-foreground/50">·</span>
            {shown.message}
          </p>
        )}
        <Tooltip content={canCompare ? `和已发布的第 ${publishedNumber} 版对比` : '还没有发布过'}>
          {/* A wrapper keeps the tooltip working while the button is disabled. */}
          <span className="ml-auto">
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
        <Tooltip content="分享（不含节点、订阅地址和密码）">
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
          <Button
            variant="ghost"
            size="icon-xs"
            aria-label="复制 YAML"
            onClick={() => void copyText(text, '已复制 YAML')}
          >
            <CopyIcon />
          </Button>
        </Tooltip>
        <Tooltip content={`下载 ${yamlFileName(name)}`}>
          <Button
            variant="ghost"
            size="icon-xs"
            aria-label="下载 YAML"
            onClick={() => saveYAML(yamlFileName(name), text)}
          >
            <DownloadIcon />
          </Button>
        </Tooltip>
      </div>
      <CodeEditor
        label="配置 YAML"
        className="flex-1"
        value={text}
        onChange={(t) => setText(t, '编辑 YAML', 'yaml')}
        onUndo={undo}
        onRedo={redo}
        diagnostics={diagnostics}
        focusLine={focus}
        placeholder="输入 YAML 配置"
        original={comparing ? published : undefined}
      />
      <DialogFor value={sharing || null} onClose={() => setSharing(false)}>
        {() => <ShareDialog name={name} text={text} />}
      </DialogFor>
    </div>
  )
}
