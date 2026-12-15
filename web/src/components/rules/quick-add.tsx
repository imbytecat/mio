import { CornerDownLeftIcon, PlusIcon } from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type SyntheticEvent } from 'react'
import { toast } from 'sonner'

import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { Kbd } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger, Tooltip } from '@/components/ui/menu'
import { Mono } from '@/components/ui/misc'
import { request } from '@/lib/intent'
import { insertRules, quickRules, readRows, ruleType, splitRule, writeRows } from '@/lib/rules'
import { cn } from '@/lib/utils'
import { ensureSeq } from '@/lib/yaml'
import { apply, useEditor } from '@/store/editor'

import { CATEGORY_BADGE } from './rule-row'

/**
 * Turns what was typed or pasted into rules. They go to the top of the list,
 * where they match first, or first into a section when one is given.
 */
export function QuickAdd({
  focusNonce = 0,
  section,
  onAdded,
}: {
  focusNonce?: number
  section?: { id: string; title: string }
  onAdded?: () => void
}) {
  const profileId = useEditor((s) => s.profileId)
  const [input, setInput] = useState('')
  const [target, setTarget] = useState(
    () => localStorage.getItem(`mio-quick-target:${profileId}`) ?? '',
  )
  const ref = useRef<HTMLTextAreaElement>(null)

  useEffect(() => {
    if (focusNonce > 0) ref.current?.focus()
  }, [focusNonce])

  const preview = useMemo(
    () => (input.trim() ? quickRules(input, target || '选择出口') : []),
    [input, target],
  )
  const multiline = input.includes('\n')

  const submit = () => {
    if (!target) {
      toast.error('请先选择这些规则要走的出口')
      return
    }
    const added = quickRules(input, target)
    if (added.length === 0) {
      toast.error('没有识别出规则', {
        description: '可以输入域名、网址、IP、geosite:分类，或完整的规则',
      })
      return
    }
    let first = -1
    const ok = apply(
      (doc) => {
        const seq = ensureSeq(doc, 'rules')
        const rows = readRows(seq)
        const at = insertRules(rows, added, section?.id)
        first = rows.slice(0, at).filter((r) => r.kind === 'rule' && !r.disabled).length
        writeRows(seq, rows)
      },
      added.length === 1 ? `添加规则 ${added[0]}` : `添加 ${added.length} 条规则`,
    )
    if (!ok) {
      toast.error('YAML 有语法错误，请先在 YAML 页修复')
      return
    }
    localStorage.setItem(`mio-quick-target:${profileId}`, target)
    setInput('')
    onAdded?.()
    if (first >= 0) request({ kind: 'rule', index: first })
    toast.success(added.length === 1 ? '已添加规则' : `已添加 ${added.length} 条规则`)
  }

  const field = (
    <div className="relative min-w-0 flex-1">
      <textarea
        ref={ref}
        value={input}
        rows={Math.min(8, Math.max(section ? 2 : 1, input.split('\n').length))}
        onChange={(e) => setInput(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
            e.preventDefault()
            submit()
          }
        }}
        aria-label={section ? `添加到「${section.title}」` : '添加规则'}
        spellCheck={false}
        className="block min-h-9 w-full resize-none rounded-md bg-transparent px-2 py-2 text-sm outline-none"
      />
      {!input && (
        <span
          aria-hidden
          className="pointer-events-none absolute inset-x-2 top-2 truncate text-sm text-muted-foreground/70"
        >
          {section ? (
            '域名、网址、IP 或完整规则，可多行'
          ) : (
            <>
              <span className="sm:hidden">添加规则：域名、网址、IP 或完整规则</span>
              <span className="max-sm:hidden">
                添加规则：输入或粘贴域名、网址、IP、geosite:分类，或完整规则（可多行）
              </span>
            </>
          )}
        </span>
      )}
    </div>
  )

  const controls = (
    <div className={cn('flex items-center gap-2', !section && 'w-full sm:w-auto')}>
      <span className="shrink-0 text-sm text-muted-foreground">走</span>
      <OutboundPicker
        value={target}
        onChange={setTarget}
        className={cn('min-w-0 flex-1', !section && 'sm:w-44 sm:flex-none')}
      />
      <Button onClick={submit} disabled={!input.trim()} className="max-sm:px-2.5">
        <PlusIcon />
        <span className="max-sm:sr-only">添加</span>
      </Button>
    </div>
  )

  const footer = preview.length > 0 && (
    <div className="mt-1 flex flex-wrap items-center gap-1.5 border-t px-2 pt-2 pb-1">
      {preview.slice(0, section ? 4 : 8).map((raw, i) => {
        const t = ruleType(splitRule(raw).type)
        return (
          <span
            key={i}
            className="flex max-w-full items-center gap-1.5 rounded-md bg-muted px-1.5 py-0.5"
          >
            <span
              className={cn('rounded px-1 text-[11px] font-medium', CATEGORY_BADGE(t?.category))}
            >
              {t?.label ?? '规则'}
            </span>
            <Mono className="truncate text-xs">{raw}</Mono>
          </span>
        )
      })}
      {preview.length > (section ? 4 : 8) && (
        <span className="text-xs text-muted-foreground">等 {preview.length} 条</span>
      )}
      <span className="ml-auto flex items-center gap-1 text-xs text-muted-foreground">
        <Kbd>
          <CornerDownLeftIcon className="size-3" />
        </Kbd>
        {section ? '添加' : '加到最前面'}
        {multiline ? '，Shift + Enter 换行' : ''}
      </span>
    </div>
  )

  if (section) {
    return (
      <div className="grid gap-2">
        <p className="truncate px-2 text-[13px] font-medium">
          添加到「{section.title || '无标题'}」
          <span className="ml-1.5 font-normal text-muted-foreground">排在这一组最前面</span>
        </p>
        <div className="rounded-lg border bg-card">{field}</div>
        {controls}
        {footer}
      </div>
    )
  }
  return (
    <div className="rounded-xl border bg-card p-2 shadow-xs">
      <div className="flex flex-wrap items-start gap-2">
        <div className="flex min-w-60 flex-1">{field}</div>
        {controls}
      </div>
      {footer}
    </div>
  )
}

const stop = (e: SyntheticEvent) => e.stopPropagation()

/** The "+" on a section header: adds rules into that section, right where it is. */
export function SectionAdd({ section, title }: { section: string; title: string }) {
  const [open, setOpen] = useState(false)
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <Tooltip content="在这个分组里添加规则">
        <PopoverTrigger asChild>
          <button
            type="button"
            onClick={stop}
            onDoubleClick={stop}
            aria-label={`在「${title}」里添加规则`}
            className="flex size-6 shrink-0 items-center justify-center rounded text-muted-foreground/80 hover:bg-background/60 hover:text-foreground data-[state=open]:bg-background/60 data-[state=open]:text-foreground"
          >
            <PlusIcon className="size-4" />
          </button>
        </PopoverTrigger>
      </Tooltip>
      {/* Events from the portal still bubble through the header row in React. */}
      <PopoverContent
        align="end"
        className="w-[26rem] max-w-[calc(100vw-2rem)] p-2"
        onClick={stop}
        onDoubleClick={stop}
      >
        <QuickAdd section={{ id: section, title }} onAdded={() => setOpen(false)} />
      </PopoverContent>
    </Popover>
  )
}
