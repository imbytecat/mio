import { OwnSettings } from '@/components/form/own-settings'
import { OutboundPicker } from '@/components/outbound-picker'
import { useTargets } from '@/components/targets/targets'
import { CommitInput } from '@/components/ui/commit-input'
import { Fold } from '@/components/ui/fold'
import { Segmented, Select } from '@/components/ui/menu'
import type { Diagnostic, GroupMembers } from '@/lib/types'
import { setValue } from '@/lib/yaml/values'

import { NumberInput, Section, SettingField, shows } from './fields'
import {
  editGroup,
  GROUP_TYPES,
  hasSetting,
  isGroupType,
  STRATEGIES,
  strategyOf,
  TYPE_INFO,
  type GroupType,
  type GroupView,
} from './model'

const DEFAULT_TEST_URL = 'https://www.gstatic.com/generate_204'

/** Automatic groups test their members; a select group only when told to. */
export function testsMembers({ type, url, interval }: GroupView): boolean {
  return type !== 'select' || url !== '' || interval !== ''
}

const urlProblem = (text: string) =>
  text === '' || /^https?:\/\/\S+$/i.test(text) ? null : '请填写 http:// 或 https:// 开头的网址'

const typeHint = (type: string) =>
  isGroupType(type)
    ? TYPE_INFO[type].hint
    : type
      ? `不支持策略类型「${type}」，请选择其他类型。`
      : '请选择策略类型。'

/** How a group picks one of its members. */
export function TypeChoice({ group }: { group: GroupView }) {
  return (
    <div className="grid grid-cols-1 gap-5">
      <div {...shows(group, 'type')} className="grid gap-2">
        <Segmented<GroupType>
          aria-label="策略类型"
          value={group.type}
          onChange={(type) =>
            editGroup(
              group,
              `将策略组「${group.name}」的类型更改为${TYPE_INFO[type].label}`,
              (doc, node) => setValue(doc, node, 'type', type),
            )
          }
          options={GROUP_TYPES.map((t) => ({ value: t, label: TYPE_INFO[t].label }))}
          className="max-sm:flex max-sm:[&>button]:flex-1 max-sm:[&>button]:px-1 sm:justify-self-start"
        />
        <p className="text-[13px] leading-relaxed text-muted-foreground">{typeHint(group.type)}</p>
      </div>
      {group.type === 'load-balance' && <Strategy group={group} />}
    </div>
  )
}

/** How a group that balances load picks a member. */
function Strategy({ group }: { group: GroupView }) {
  const value = strategyOf(group)
  const options = STRATEGIES.some((s) => s.value === value)
    ? STRATEGIES
    : [...STRATEGIES, { value, label: `${value}（无效）`, hint: '请选择其他方式' }]
  return (
    <SettingField of={group} at="strategy" label="分配方式">
      <Select
        value={value}
        options={options}
        onChange={(v) =>
          editGroup(group, `修改「${group.name}」的分配方式`, (doc, node) => {
            const keep = v !== strategyOf({ strategy: '' }) || node.has('strategy')
            setValue(doc, node, 'strategy', keep ? v : undefined)
          })
        }
      />
    </SettingField>
  )
}

export function TestSection({ group }: { group: GroupView }) {
  const auto = group.type !== 'select'
  const set = (key: string, label: string) => (v: string | number | undefined) =>
    editGroup(group, `修改「${group.name}」的${label}`, (doc, node) => setValue(doc, node, key, v))

  return (
    <Section title="测速" description={auto ? undefined : '结果只供参考，不会自动切换成员。'}>
      <div className="grid gap-x-4 gap-y-5 sm:grid-cols-2">
        <SettingField of={group} at="url" label="测速地址" className="sm:col-span-2">
          <CommitInput
            mono
            inputMode="url"
            value={group.url}
            placeholder={DEFAULT_TEST_URL}
            validate={urlProblem}
            onCommit={set('url', '测速地址')}
          />
        </SettingField>
        <SettingField
          of={group}
          at="interval"
          label="测速间隔"
          hint={auto ? undefined : '留空表示不定时测速。'}
        >
          <NumberInput
            value={group.interval}
            unit="秒"
            placeholder={auto ? '300' : ''}
            onCommit={set('interval', '测速间隔')}
          />
        </SettingField>
        {group.type === 'url-test' && (
          <SettingField
            of={group}
            at="tolerance"
            label="切换容差"
            hint="延迟改善超过这个值时才切换成员。"
          >
            <NumberInput
              value={group.tolerance}
              unit="毫秒"
              placeholder="默认"
              max={65535}
              onCommit={set('tolerance', '切换容差')}
            />
          </SettingField>
        )}
      </div>
    </Section>
  )
}

/** The member a select group uses until another one is chosen on the device. */
export function DefaultSection({ group, list }: { group: GroupView; list: GroupMembers | null }) {
  const value = group.defaultSelected
  const first = list?.members[0]
  const gone = value && list && !list.pending?.length && !list.members.includes(value)
  return (
    <Section
      shown={shows(group, 'default-selected')}
      title="默认成员"
      description="在客户端选择其他成员之前使用。"
    >
      <div className="grid gap-1.5">
        <OutboundPicker
          aria-label="默认成员"
          value={value}
          onChange={(name) =>
            editGroup(group, `修改「${group.name}」的默认成员`, (doc, node) =>
              setValue(doc, node, 'default-selected', name),
            )
          }
          only={list?.members}
          clearable
          placeholder={first ? `第一个成员（${first}）` : '第一个成员'}
        />
        {gone && (
          <p className="text-xs text-warning">「{value}」不是当前成员，将使用第一个成员。</p>
        )}
      </div>
    </Section>
  )
}

/**
 * What stands in while a group has no members, and what only one client can
 * do with a group, which goes into the client's section of it.
 */
export function AdvancedSettings({
  group,
  readOnly,
  problems,
}: {
  group: GroupView
  readOnly: boolean
  problems: Diagnostic[]
}) {
  const targets = useTargets().data?.filter((t) => t.groupSettings.length > 0) ?? []
  const names = ['备用出口', ...targets.map((t) => t.name)]
  const keys = ['empty-fallback', ...targets.map((t) => t.id)]
  const set = names.filter((_, i) => group.node.has(keys[i]!))
  return (
    <Fold
      title="高级设置"
      summary={set.length > 0 ? `已设置${set.join('、')}` : names.join('、')}
      forceOpen={problems.some((d) => keys.includes(String(d.path[2])))}
      className="py-5"
    >
      {/* Only this: unfolding what clients have works even when editing does not. */}
      <fieldset disabled={readOnly} className="min-w-0">
        <SettingField
          of={group}
          at="empty-fallback"
          label="备用出口"
          hint="没有成员时使用。不设置时，其他策略组会跳过它，经过它的连接会直连。"
        >
          <OutboundPicker
            value={group.emptyFallback}
            onChange={(name) =>
              editGroup(group, `修改「${group.name}」的备用出口`, (doc, node) =>
                setValue(doc, node, 'empty-fallback', name),
              )
            }
            exclude={[group.name]}
            clearable
            placeholder="不设置"
          />
        </SettingField>
      </fieldset>
      {targets.map((t) => (
        <OwnSettings
          key={t.id}
          id={`group.${t.id}`}
          title={t.name}
          base={['proxy-groups', group.index, t.id]}
          settings={t.groupSettings.filter((s) => hasSetting(group, s))}
          defaultOpen={group.node.has(t.id)}
        />
      ))}
    </Fold>
  )
}
