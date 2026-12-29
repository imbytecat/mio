// What a source does to its nodes for every profile, and a profile for itself:
// keep some, rename them and force some of their settings.
import { PlusIcon, XIcon } from 'lucide-react'
import type { ReactNode } from 'react'

import { NameFilter, TypeFilter } from '@/components/node-filter'
import { Button } from '@/components/ui/button'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/menu'
import type { Rename, Settable } from '@/lib/types'
import { cn } from '@/lib/utils'

import { incomplete, type Forced, type Processing, type RuleErrors } from './model'

interface Props {
  value: Processing
  onChange: (edit: Partial<Processing>) => void
}

/** Fields for expressions, which show what is wrong with them. */
interface RuleProps extends Props {
  errors: RuleErrors
}

/** What is said of single nodes that are switched off, which their expressions do not show. */
export interface ByName {
  patterns: ReadonlySet<string>
  aside: ReactNode
}

export function FilterFields({
  value,
  onChange,
  types,
  errors,
  byName,
}: RuleProps & {
  /** The protocols of the nodes. */
  types: string[]
  byName?: ByName | undefined
}) {
  return (
    <>
      <NameFilter
        label="保留节点"
        hint="不选时保留全部"
        error={errors.filter}
        value={value.filter}
        onChange={(filter) => onChange({ filter })}
      />
      <NameFilter
        exclude
        label="排除节点"
        error={errors.excludeFilter}
        aside={byName?.aside}
        value={value.excludeFilter}
        onChange={(excludeFilter) => onChange({ excludeFilter })}
        elsewhere={byName?.patterns}
      />
      <TypeFilter
        error={errors.excludeType}
        value={value.excludeType}
        onChange={(excludeType) => onChange({ excludeType })}
        types={types}
      />
    </>
  )
}

export function NamingFields({
  value,
  onChange,
  errors,
  children,
}: RuleProps & { children?: ReactNode }) {
  return (
    <>
      <div className="grid grid-cols-2 gap-3">
        <Field label="名称前缀">
          <Input
            value={value.prefix}
            onChange={(e) => onChange({ prefix: e.target.value })}
            placeholder="例如 A | "
          />
        </Field>
        <Field label="名称后缀">
          <Input value={value.suffix} onChange={(e) => onChange({ suffix: e.target.value })} />
        </Field>
      </div>
      {children}
      <RenameRules
        value={value.renames}
        error={errors.renames}
        onChange={(renames) => onChange({ renames })}
      />
    </>
  )
}

function RenameRules({
  value,
  error,
  onChange,
}: {
  value: Rename[]
  error: string | undefined
  onChange: (next: Rename[]) => void
}) {
  const put = (at: number, edited: Partial<Rename>) =>
    onChange(value.map((rule, i) => (i === at ? { ...rule, ...edited } : rule)))
  return (
    <Field
      group
      label="替换名称中的文字"
      hint="支持正则表达式和 $1"
      error={incomplete(value) ? '请填写查找内容' : error}
    >
      <div className="grid justify-items-start gap-2">
        {value.map((rule, i) => (
          <div key={i} className="flex w-full items-center gap-1.5">
            <Input
              value={rule.pattern}
              onChange={(e) => put(i, { pattern: e.target.value })}
              placeholder="查找"
              aria-label={`第 ${i + 1} 条的查找内容`}
              className="font-mono"
            />
            <span className="shrink-0 text-xs text-muted-foreground">替换为</span>
            <Input
              value={rule.target}
              onChange={(e) => put(i, { target: e.target.value })}
              placeholder="删除"
              aria-label={`第 ${i + 1} 条的替换内容`}
              className="font-mono"
            />
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={`删除第 ${i + 1} 条替换`}
              className="text-muted-foreground"
              onClick={() => onChange(value.filter((_, at) => at !== i))}
            >
              <XIcon />
            </Button>
          </div>
        ))}
        <Button
          size="sm"
          variant="outline"
          onClick={() => onChange([...value, { pattern: '', target: '' }])}
        >
          <PlusIcon />
          添加
        </Button>
      </div>
    </Field>
  )
}

const FORCED = [
  { value: 'true', label: '全部开启' },
  { value: 'false', label: '全部关闭' },
]

export function ForcedSettings({
  value: { set },
  onChange,
  settings,
  given = {},
}: Props & {
  /** What there is to force. */
  settings: Forced[]
  /** What the library does, unless it is told otherwise here. */
  given?: Processing['set'] | undefined
}) {
  const put = (key: Settable, v: string) =>
    onChange({ set: { [key]: v === '' ? undefined : v === 'true' } })
  return (
    <div className="grid divide-y overflow-hidden rounded-lg border">
      {settings.map(({ key, label, hint }) => {
        const [own, theirs] = [set[key], given[key]]
        const usual =
          theirs === undefined
            ? { value: '', label: '保持不变' }
            : { value: '', label: `节点库：${theirs ? '开启' : '关闭'}`, hint: '跟随节点库的设置' }
        return (
          <div key={key} className="flex items-center gap-3 px-3 py-2">
            <span className="grid min-w-0 flex-1 gap-0.5">
              <span className="text-sm">{label}</span>
              {own !== undefined && theirs !== undefined && own !== theirs ? (
                <span className="text-xs text-brand">
                  覆盖了节点库的“全部{theirs ? '开启' : '关闭'}”
                </span>
              ) : (
                <span className="text-xs text-muted-foreground">{hint}</span>
              )}
            </span>
            <Select
              size="sm"
              className={cn('w-34 shrink-0', own !== undefined && 'text-brand')}
              aria-label={label}
              value={String(own ?? '')}
              onChange={(v) => put(key, v)}
              options={[usual, ...FORCED]}
            />
          </div>
        )
      })}
    </div>
  )
}
