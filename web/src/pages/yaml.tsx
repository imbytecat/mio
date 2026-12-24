import { CheckIcon, CopyIcon, DownloadIcon, GitCompareArrowsIcon, Share2Icon } from 'lucide-react'
import { useMemo, useState } from 'react'

import { CodeEditor, type LineDiagnostic } from '@/components/code-editor'
import { ShareDialog } from '@/components/distribution/share-dialog'
import { LevelIcon } from '@/components/problems'
import { Button } from '@/components/ui/button'
import { Tooltip } from '@/components/ui/menu'
import { copyText } from '@/lib/clipboard'
import { useIntentOf } from '@/lib/intent'
import { cn, saveYAML, yamlFileName } from '@/lib/utils'
import { docOf, redo, setText, undo, useDiagnostics, useEditor } from '@/store/editor'

function localDiagnostics(text: string): LineDiagnostic[] {
  const doc = docOf(text)
  return [
    ...doc.errors.map((e) => ({
      line: e.linePos?.[0].line ?? 1,
      level: 'error' as const,
      message: `YAML 语法错误：${e.message}`,
    })),
    ...doc.warnings.map((w) => ({
      line: w.linePos?.[0].line ?? 1,
      level: 'warning' as const,
      message: w.message,
    })),
  ]
}

export function YamlPage() {
  const text = useEditor((s) => s.text)
  const name = useEditor((s) => s.name)
  const published = useEditor((s) => s.published)
  const publishedNumber = useEditor((s) => s.publishedNumber)
  const problems = useDiagnostics()
  const unreadable = useEditor((s) => s.inspection?.error)
  const [compare, setCompare] = useState(false)
  const [sharing, setSharing] = useState(false)
  const [focus, setFocus] = useState<{ line: number; nonce: number } | null>(null)
  const [current, setCurrent] = useState<LineDiagnostic | null>(null)

  const diagnostics = useMemo(() => {
    const syntax = unreadable
      ? [
          {
            ...unreadable,
            line: unreadable.line ?? 1,
            message: `YAML 语法错误：${unreadable.message}`,
          },
        ]
      : []
    return [...localDiagnostics(text), ...syntax, ...problems]
      .flatMap(({ line, level, message }) => (line ? [{ line, level, message }] : []))
      .sort((a, b) => a.line - b.line)
  }, [text, unreadable, problems])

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

  const shown = current && diagnostics.includes(current) ? current : null

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex h-10 shrink-0 items-center gap-2 border-b px-2 md:px-3">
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
                  <LevelIcon level="error" className="size-3.5" />
                  {errors} 个错误
                </span>
              )}
              {warnings > 0 && (
                <span className="flex items-center gap-1">
                  <LevelIcon level="warning" className="size-3.5" />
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
      {sharing && <ShareDialog name={name} text={text} onClose={() => setSharing(false)} />}
    </div>
  )
}
