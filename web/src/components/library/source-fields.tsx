// The settings of a source that fold away: what happens to its nodes, and how
// it is downloaded.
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
import { FilterFields, ForcedSettings, NamingFields } from './processing'

interface Props {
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
  onChange,
}: Props & {
  /** The protocols of the nodes. */
  types: string[]
}) {
  const kept = useFilterText(form)
  return (
    <>
      <Fold
        title="筛选节点"
        summary={kept || '按地区、关键词或协议'}
        forceOpen={[errors.filter, errors.excludeFilter, errors.excludeType].some(Boolean)}
      >
        <FilterFields value={form} onChange={onChange} types={types} errors={errors} />
      </Fold>
      <Fold
        title="修改名称"
        summary={namingText(form) || '国旗、前后缀和文字替换'}
        forceOpen={errors.renames !== undefined}
      >
        <NamingFields value={form} onChange={onChange} errors={errors}>
          <Field label="国旗">
            <Select value={form.flag} onChange={(flag) => onChange({ flag })} options={FLAGS} />
          </Field>
        </NamingFields>
      </Fold>
      <Fold title="连接参数" summary={forcedText(form) || 'UDP、TCP Fast Open 等'}>
        <ForcedSettings value={form} onChange={onChange} settings={LIBRARY_SETTABLE} />
      </Fold>
    </>
  )
}

export function DownloadFold({ form, errors, onChange }: Props) {
  return (
    <Fold
      title="下载设置"
      summary={downloadText(form) || '代理和请求头'}
      forceOpen={errors.proxy !== undefined || errors.headers !== undefined}
    >
      <Field
        label="下载代理"
        error={errors.proxy}
        hint="Mio 通过它下载订阅，节点不受影响。例如 http://192.168.1.2:7890"
      >
        <Input
          value={form.proxy}
          onChange={(e) => onChange({ proxy: e.target.value })}
          placeholder="不使用"
          className="font-mono text-[12.5px]"
          autoComplete="off"
        />
      </Field>
      <Field label="请求头" error={errors.headers} hint="每行一个">
        <Textarea
          value={form.headers}
          onChange={(e) => onChange({ headers: e.target.value })}
          className="min-h-16 font-mono text-[12.5px]"
          placeholder="User-Agent: clash.meta"
        />
      </Field>
    </Fold>
  )
}
