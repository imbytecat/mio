// The settings of a source that fold away: what happens to its nodes, and how
// it is downloaded.
import { ChevronRightIcon } from 'lucide-react'
import { useState, type ReactNode } from 'react'

import { RegionChips } from '@/components/region-chips'
import { Field, Input, Textarea } from '@/components/ui/input'
import { Select, type Option } from '@/components/ui/menu'
import { cn } from '@/lib/utils'

import { customDownload, processes, type Errors, type SourceForm } from './model'
import { ForcedSettings, RenameRules } from './node-settings'

interface Props {
  form: SourceForm
  /** What is wrong, once saving was tried. */
  errors: Errors
  put: <K extends keyof SourceForm>(key: K, value: SourceForm[K]) => void
}

function Collapsible({
  defaultOpen,
  forceOpen,
  title,
  summary,
  children,
}: {
  defaultOpen: boolean
  /** Shows what is wrong in it. */
  forceOpen: boolean
  title: string
  summary: string
  children: ReactNode
}) {
  const [opened, setOpened] = useState(defaultOpen)
  const open = opened || forceOpen
  return (
    <div className="grid gap-4 border-t pt-4">
      <button
        type="button"
        onClick={() => setOpened(!opened)}
        className="flex items-center gap-1.5 text-left text-sm font-medium"
        aria-expanded={open}
      >
        <ChevronRightIcon
          className={cn(
            'size-4 shrink-0 text-muted-foreground transition-transform',
            open && 'rotate-90',
          )}
        />
        {title}
        <span className="truncate text-xs font-normal text-muted-foreground">{summary}</span>
      </button>
      {open && <div className="grid gap-5">{children}</div>}
    </div>
  )
}

const FLAGS: Option<SourceForm['flag']>[] = [
  { value: '', label: '保持不变' },
  { value: 'add', label: '自动添加', hint: '根据节点名称识别地区并更新标识' },
  { value: 'remove', label: '移除' },
]

export function ProcessingFields({ form, errors, put }: Props) {
  return (
    <Collapsible
      defaultOpen={processes(form)}
      forceOpen={errors.renames !== undefined}
      title="筛选与重命名"
      summary="适用于所有引用该来源的配置"
    >
      <Field htmlFor="source-filter" label="保留节点" hint="选择地区或输入正则表达式">
        <div className="grid gap-2">
          <Input
            id="source-filter"
            value={form.filter}
            onChange={(e) => put('filter', e.target.value)}
            className="font-mono"
          />
          <RegionChips value={form.filter} onChange={(v) => put('filter', v)} />
        </div>
      </Field>
      <Field htmlFor="source-exclude" label="排除节点" hint="正则表达式，例如 到期|剩余|官网">
        <div className="grid gap-2">
          <Input
            id="source-exclude"
            value={form.excludeFilter}
            onChange={(e) => put('excludeFilter', e.target.value)}
            className="font-mono"
          />
          <RegionChips
            exclude
            value={form.excludeFilter}
            onChange={(v) => put('excludeFilter', v)}
          />
        </div>
      </Field>
      <div className="grid gap-5 sm:grid-cols-2">
        <Field htmlFor="source-exclude-type" label="排除协议" hint="用 | 分隔，例如 ss|http">
          <Input
            id="source-exclude-type"
            value={form.excludeType}
            onChange={(e) => put('excludeType', e.target.value)}
            className="font-mono"
          />
        </Field>
        <Field label="地区标识" hint="在节点名称前显示地区旗帜">
          <Select
            aria-label="地区标识"
            value={form.flag}
            onChange={(v) => put('flag', v)}
            options={FLAGS}
          />
        </Field>
        <div className="grid grid-cols-2 gap-3 sm:col-span-2">
          <Field htmlFor="source-prefix" label="名称前缀">
            <Input
              id="source-prefix"
              value={form.prefix}
              onChange={(e) => put('prefix', e.target.value)}
              placeholder="例如 A | "
            />
          </Field>
          <Field htmlFor="source-suffix" label="名称后缀">
            <Input
              id="source-suffix"
              value={form.suffix}
              onChange={(e) => put('suffix', e.target.value)}
            />
          </Field>
        </div>
      </div>
      <RenameRules value={form.renames} onChange={(renames) => put('renames', renames)} />
      <ForcedSettings
        value={form.set}
        onChange={(key, on) => put('set', { ...form.set, [key]: on })}
      />
    </Collapsible>
  )
}

export function DownloadFields({ form, errors, put }: Props) {
  return (
    <Collapsible
      defaultOpen={customDownload(form)}
      forceOpen={errors.proxy !== undefined || errors.headers !== undefined}
      title="下载设置"
      summary="下载代理与请求头"
    >
      <Field
        htmlFor="source-proxy"
        label="下载代理"
        error={errors.proxy}
        hint="仅用于下载订阅。「主机:端口」默认使用 HTTP 代理。"
      >
        <Input
          id="source-proxy"
          value={form.proxy}
          onChange={(e) => put('proxy', e.target.value)}
          placeholder="留空表示直连，例如 192.168.1.2:7890、socks5://127.0.0.1:1080"
          className="font-mono"
          autoComplete="off"
        />
      </Field>
      <Field
        htmlFor="source-headers"
        label="请求头"
        error={errors.headers}
        hint="每行一个请求头，例如 User-Agent: clash.meta"
      >
        <Textarea
          id="source-headers"
          value={form.headers}
          onChange={(e) => put('headers', e.target.value)}
          className="min-h-16 font-mono text-[12.5px]"
          placeholder="User-Agent: clash.meta"
        />
      </Field>
    </Collapsible>
  )
}
