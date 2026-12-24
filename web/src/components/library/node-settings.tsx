// What a source and a profile can both do to the nodes: rename them and force
// some of their settings.
import { PlusIcon, XIcon } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Field, Input } from '@/components/ui/input'
import { Select } from '@/components/ui/menu'
import type { Rename, Settable } from '@/lib/types'

import { incomplete, SETTABLE } from './model'

export function RenameRules({
  value,
  onChange,
}: {
  value: Rename[]
  onChange: (next: Rename[]) => void
}) {
  const put = (at: number, edited: Partial<Rename>) =>
    onChange(value.map((rule, i) => (i === at ? { ...rule, ...edited } : rule)))
  return (
    <Field
      label="重命名规则"
      hint="按顺序替换匹配内容。用 $1 引用第一个捕获组，留空则删除匹配内容。"
      error={incomplete(value) && '请填写查找表达式'}
    >
      <div className="grid justify-items-start gap-2">
        {value.map((rule, i) => (
          <div key={i} className="flex w-full items-center gap-1.5">
            <Input
              value={rule.pattern}
              onChange={(e) => put(i, { pattern: e.target.value })}
              placeholder="正则表达式，例如 \s*\[.*?\]"
              aria-label={`第 ${i + 1} 条重命名规则的匹配表达式`}
              className="font-mono"
            />
            <span className="shrink-0 text-xs text-muted-foreground">替换为</span>
            <Input
              value={rule.target}
              onChange={(e) => put(i, { target: e.target.value })}
              placeholder="留空删除匹配内容"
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
          添加重命名规则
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
  value,
  onChange,
}: {
  /** undefined keeps what each node has. */
  value: Partial<Record<Settable, boolean | undefined>>
  onChange: (key: Settable, on: boolean | undefined) => void
}) {
  return (
    <Field label="统一设置" hint="选择「保持不变」可保留节点原有设置。">
      <div className="grid divide-y overflow-hidden rounded-lg border">
        {SETTABLE.map(({ key, label, hint }) => (
          <div key={key} className="flex items-center gap-3 px-3 py-2">
            <span className="grid min-w-0 flex-1 gap-0.5">
              <span className="text-sm">{label}</span>
              <span className="text-xs text-muted-foreground">{hint}</span>
            </span>
            <Select
              size="sm"
              className="w-28 shrink-0"
              aria-label={label}
              value={String(value[key] ?? '')}
              onChange={(v) => onChange(key, v === '' ? undefined : v === 'true')}
              options={FORCED}
            />
          </div>
        ))}
      </div>
    </Field>
  )
}
