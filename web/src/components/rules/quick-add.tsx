import { CornerDownLeftIcon, PlusIcon } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'

import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { Kbd } from '@/components/ui/input'
import { Select } from '@/components/ui/menu'
import { Mono } from '@/components/ui/misc'
import { request } from '@/lib/intent'
import {
  quickRules,
  readRows,
  ruleType,
  sections,
  splitRule,
  writeRows,
  type RuleRow,
} from '@/lib/rules'
import { cn } from '@/lib/utils'
import { ensureSeq } from '@/lib/yaml'
import { apply, useEditor } from '@/store/editor'

import { CATEGORY_BADGE } from './rule-row'

/** Where new rules go: "top", "end" (before MATCH) or a section header id. */
export type Position = string

export function insertAt(rows: RuleRow[], position: Position): number {
  if (position === 'top') return 0
  if (position === 'end') {
    const match = rows.findIndex((r) => r.kind === 'rule' && splitRule(r.raw).type === 'MATCH')
    return match < 0 ? rows.length : match
  }
  const header = rows.findIndex((r) => r.id === position)
  return header < 0 ? 0 : header + 1
}

const PERSONAL = /个人|自定义|custom|personal|my /i

/** Choices for where to insert, defaulting to a "个人规则" style section when there is one. */
export function usePosition(rows: RuleRow[]) {
  const [position, setPosition] = useState<Position>('')
  const secs = useMemo(() => sections(rows), [rows])
  useEffect(() => {
    if (
      position &&
      (position === 'top' || position === 'end' || secs.some((s) => s.id === position))
    )
      return
    const personal = secs.find((s) => PERSONAL.test(s.title))
    setPosition(personal?.id ?? 'top')
  }, [secs, position])
  const options = [
    { value: 'top', label: '放在最前面' },
    ...secs.map((s) => ({ value: s.id, label: `「${s.title || '无标题'}」开头` })),
    { value: 'end', label: '放在 MATCH 之前' },
  ]
  return { position, setPosition, options }
}

export function QuickAdd({ rows, focusNonce }: { rows: RuleRow[]; focusNonce: number }) {
  const profileId = useEditor((s) => s.profileId)
  const [input, setInput] = useState('')
  const [target, setTarget] = useState(
    () => localStorage.getItem(`mio-quick-target:${profileId}`) ?? '',
  )
  const { position, setPosition, options: positions } = usePosition(rows)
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
        const current = readRows(seq)
        const at = insertAt(current, position)
        first = current.slice(0, at).filter((r) => r.kind === 'rule' && !r.disabled).length
        const fresh: RuleRow[] = added.map((raw, i) => ({
          kind: 'rule',
          id: `new-${i}`,
          raw,
          note: '',
          index: -1,
          node: null,
        }))
        current.splice(at, 0, ...fresh)
        writeRows(seq, current)
      },
      added.length === 1 ? `添加规则 ${added[0]}` : `添加 ${added.length} 条规则`,
    )
    if (!ok) {
      toast.error('YAML 有语法错误，请先在 YAML 页修复')
      return
    }
    localStorage.setItem(`mio-quick-target:${profileId}`, target)
    setInput('')
    if (first >= 0) request({ kind: 'rule', index: first })
    toast.success(added.length === 1 ? '已添加规则' : `已添加 ${added.length} 条规则`)
  }

  return (
    <div className="rounded-xl border bg-card p-2 shadow-xs">
      <div className="flex flex-wrap items-start gap-2">
        <div className="relative min-w-60 flex-1">
          <textarea
            ref={ref}
            value={input}
            rows={multiline ? Math.min(8, input.split('\n').length) : 1}
            onChange={(e) => setInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
                e.preventDefault()
                submit()
              }
            }}
            aria-label="添加规则"
            spellCheck={false}
            className="block min-h-9 w-full resize-none rounded-md bg-transparent px-2 py-2 text-sm outline-none"
          />
          {!input && (
            <span
              aria-hidden
              className="pointer-events-none absolute inset-x-2 top-2 truncate text-sm text-muted-foreground/70"
            >
              <span className="sm:hidden">添加规则：域名、网址、IP 或完整规则</span>
              <span className="max-sm:hidden">
                添加规则：输入或粘贴域名、网址、IP、geosite:分类，或完整规则（可多行）
              </span>
            </span>
          )}
        </div>
        <div className="flex w-full items-center gap-2 sm:w-auto">
          <span className="shrink-0 text-sm text-muted-foreground">走</span>
          <OutboundPicker
            value={target}
            onChange={setTarget}
            className="min-w-0 flex-1 sm:w-44 sm:flex-none"
          />
          <Select
            value={position}
            onChange={setPosition}
            options={positions}
            className="min-w-0 flex-1 sm:w-44 sm:flex-none"
            aria-label="插入位置"
          />
          <Button onClick={submit} disabled={!input.trim()} className="max-sm:px-2.5">
            <PlusIcon />
            <span className="max-sm:sr-only">添加</span>
          </Button>
        </div>
      </div>
      {preview.length > 0 && (
        <div className="mt-1 flex flex-wrap items-center gap-1.5 border-t px-2 pt-2 pb-1">
          {preview.slice(0, 8).map((raw, i) => {
            const t = ruleType(splitRule(raw).type)
            return (
              <span key={i} className="flex items-center gap-1.5 rounded-md bg-muted px-1.5 py-0.5">
                <span
                  className={cn(
                    'rounded px-1 text-[11px] font-medium',
                    CATEGORY_BADGE(t?.category),
                  )}
                >
                  {t?.label ?? '规则'}
                </span>
                <Mono className="text-xs">{raw}</Mono>
              </span>
            )
          })}
          {preview.length > 8 && (
            <span className="text-xs text-muted-foreground">等 {preview.length} 条</span>
          )}
          <span className="ml-auto flex items-center gap-1 text-xs text-muted-foreground">
            <Kbd>
              <CornerDownLeftIcon className="size-3" />
            </Kbd>
            添加{multiline ? '，Shift + Enter 换行' : ''}
          </span>
        </div>
      )}
    </div>
  )
}
