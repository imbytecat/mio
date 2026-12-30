// The settings of a source that fold away: what happens to its nodes, and what
// Mio gets them with.
import { useEffect, useRef } from 'react'

import { useFilterText } from '@/components/node-filter'
import { Field } from '@/components/ui/field'
import { Fold } from '@/components/ui/fold'
import { Input, Textarea } from '@/components/ui/input'
import { Select, type Option } from '@/components/ui/menu'

import {
  downloadText,
  forcedText,
  LIBRARY_SETTABLE,
  namingText,
  type Errors,
  type SourceForm,
} from './model'
import { FilterFields, ForcedSettings, NamingFields, type ByName } from './processing'

export interface Props {
  form: SourceForm
  errors: Errors
  onChange: (edit: Partial<SourceForm>) => void
}

const FLAGS: Option<SourceForm['flag']>[] = [
  { value: '', label: '保持不变' },
  { value: 'add', label: '自动添加', hint: '按节点名称识别地区' },
  { value: 'remove', label: '移除' },
]

export function ProcessingFolds({
  form,
  errors,
  types,
  byName,
  onChange,
}: Props & {
  /** The protocols of the nodes. */
  types: string[]
  byName?: ByName | undefined
}) {
  const kept = useFilterText(form)
  return (
    <>
      <Fold
        title="筛选节点"
        summary="按地区、关键词或协议"
        set={kept}
        forceOpen={[errors.filter, errors.excludeFilter, errors.excludeType].some(Boolean)}
      >
        <FilterFields
          value={form}
          onChange={onChange}
          types={types}
          errors={errors}
          byName={byName}
        />
      </Fold>
      <Fold
        title="重命名"
        summary="国旗、前后缀和文本替换"
        set={namingText(form)}
        forceOpen={errors.renames !== undefined}
      >
        <NamingFields value={form} onChange={onChange} errors={errors}>
          <Field label="国旗">
            <Select value={form.flag} onChange={(flag) => onChange({ flag })} options={FLAGS} />
          </Field>
        </NamingFields>
      </Fold>
      <Fold title="连接参数" summary="UDP、TCP Fast Open 等" set={forcedText(form)}>
        <ForcedSettings value={form} onChange={onChange} settings={LIBRARY_SETTABLE} />
      </Fold>
    </>
  )
}

export function DownloadFold({
  form,
  errors,
  asked,
  onChange,
}: Props & {
  /** How often someone was sent here, for a proxy. */
  asked: number
}) {
  const script = form.kind === 'script'
  const proxy = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (asked > 0) proxy.current?.focus()
  }, [asked])
  return (
    <Fold
      title="下载设置"
      summary={script ? '代理' : '代理和请求头'}
      set={downloadText(form)}
      forceOpen={errors.proxy !== undefined || errors.headers !== undefined}
      asked={asked}
    >
      <Field
        label="下载代理"
        error={errors.proxy}
        hint={`仅用于${script ? '脚本发送请求' : ' Mio 下载订阅'}，例如 http://192.168.1.2:7890`}
      >
        <Input
          ref={proxy}
          value={form.proxy}
          onChange={(e) => onChange({ proxy: e.target.value })}
          placeholder="不使用"
          className="font-mono text-[12.5px]"
          autoComplete="off"
        />
      </Field>
      {!script && (
        <Field label="请求头" error={errors.headers} hint="每行一个">
          <Textarea
            value={form.headers}
            onChange={(e) => onChange({ headers: e.target.value })}
            className="min-h-16 font-mono text-[12.5px]"
            placeholder="User-Agent: clash.meta"
          />
        </Field>
      )}
    </Fold>
  )
}
