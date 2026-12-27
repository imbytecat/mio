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

import { incomplete, type Forced, type Processing, type RuleErrors } from './model'

interface Props {
  value: Processing
  onChange: (edit: Partial<Processing>) => void
}

/** Fields for expressions, which show what is wrong with them. */
interface RuleProps extends Props {
  errors: RuleErrors
}

export function FilterFields({
  value,
  onChange,
  types,
  errors,
  elsewhere,
  aside,
}: RuleProps & {
  /** The protocols of the nodes. */
  types: string[]
  /** Expressions that leave nodes out and are shown in another way. */
  elsewhere?: ReadonlySet<string>
  aside?: ReactNode
}) {
  return (
    <>
      <NameFilter
        label="保留节点"
        hint="不选则保留全部。关键词支持正则表达式。"
        error={errors.filter}
        value={value.filter}
        onChange={(filter) => onChange({ filter })}
      />
      <NameFilter
        exclude
        label="排除节点"
        error={errors.excludeFilter}
        aside={aside}
        value={value.excludeFilter}
        onChange={(excludeFilter) => onChange({ excludeFilter })}
        {...(elsewhere && { elsewhere })}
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
      hint="查找内容支持正则表达式，替换内容留空表示删除，可用 $1 引用捕获组。"
      error={incomplete(value) ? '请填写查找内容' : error}
    >
      <div className="grid justify-items-start gap-2">
        {value.map((rule, i) => (
          <div key={i} className="flex w-full items-center gap-1.5">
            <Input
              value={rule.pattern}
              onChange={(e) => put(i, { pattern: e.target.value })}
              placeholder="查找，例如 \s*\[.*?\]"
              aria-label={`第 ${i + 1} 条重命名规则的匹配表达式`}
              className="font-mono"
            />
            <span className="shrink-0 text-xs text-muted-foreground">替换为</span>
            <Input
              value={rule.target}
              onChange={(e) => put(i, { target: e.target.value })}
              placeholder="删除"
              aria-label={`第 ${i + 1} 条重命名规则的替换内容`}
              className="font-mono"
            />
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={`删除第 ${i + 1} 条重命名规则`}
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
  { value: '', label: '保持不变' },
  { value: 'true', label: '全部开启' },
  { value: 'false', label: '全部关闭' },
]

export function ForcedSettings({
  value: { set },
  onChange,
  settings,
}: Props & {
  /** What there is to force. */
  settings: Forced[]
}) {
  const put = (key: Settable, v: string) =>
    onChange({ set: { [key]: v === '' ? undefined : v === 'true' } })
  return (
    <div className="grid divide-y overflow-hidden rounded-lg border">
      {settings.map(({ key, label, hint }) => (
        <div key={key} className="flex items-center gap-3 px-3 py-2">
          <span className="grid min-w-0 flex-1 gap-0.5">
            <span className="text-sm">{label}</span>
            <span className="text-xs text-muted-foreground">{hint}</span>
          </span>
          <Select
            size="sm"
            className="w-28 shrink-0"
            aria-label={label}
            value={String(set[key] ?? '')}
            onChange={(v) => put(key, v)}
            options={FORCED}
          />
        </div>
      ))}
    </div>
  )
}
