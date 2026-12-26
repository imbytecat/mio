import { Fragment, type ReactNode } from 'react'

import { ChoiceRow, Row, SwitchRow, TextRow } from '@/components/form/fields'
import { commit, type Path } from '@/components/form/model'
import { OutboundPicker } from '@/components/outbound-picker'
import { CommitInput } from '@/components/ui/commit-input'
import { Fold } from '@/components/ui/fold'
import { Segmented, Select } from '@/components/ui/menu'
import type { Diagnostic, GroupMembers } from '@/lib/types'
import { setValue } from '@/lib/yaml/values'
import { useLocked } from '@/store/editor'

import { NumberInput, Section, SettingField, shows } from './fields'
import {
  editGroup,
  GROUP_TYPES,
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
            if (v === 'round-robin') node.delete('hash-key')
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

/** What stands in while a group has no members. */
function FallbackRow({ group, ...at }: { group: GroupView; path: Path; label: string }) {
  const locked = useLocked()
  return (
    <Row {...at} hint="没有成员时使用。不设置时，其他策略组会跳过它，经过它的连接会直连。">
      <fieldset disabled={locked} className="w-full min-w-0 sm:w-60">
        <OutboundPicker
          value={group.emptyFallback}
          onChange={(name) => commit(at.path, name, `修改「${group.name}」的备用出口`)}
          exclude={[group.name]}
          clearable
          placeholder="不设置"
        />
      </fieldset>
    </Row>
  )
}

/** Settings that few groups need: which groups have them, and the row of each. */
const RARE: {
  key: string
  label: string
  fits?: (group: GroupView) => boolean
  row: (at: { path: Path; label: string }, group: GroupView) => ReactNode
}[] = [
  {
    key: 'empty-fallback',
    label: '备用出口',
    row: (at, group) => <FallbackRow {...at} group={group} />,
  },
  {
    key: 'hash-key',
    label: '分配依据',
    // Mihomo refuses it for taking turns: it shows to be taken out.
    fits: (group) =>
      group.type === 'load-balance' &&
      (strategyOf(group) !== 'round-robin' || group.node.has('hash-key')),
    row: (at) => (
      <ChoiceRow<'' | 'in-user'>
        {...at}
        segmented
        def=""
        options={[
          { value: '', label: '目标地址' },
          { value: 'in-user', label: '登录用户' },
        ]}
        hint="按登录用户分配时，同一用户固定使用同一成员"
      />
    ),
  },
  {
    key: 'timeout',
    label: '测速超时',
    fits: testsMembers,
    row: (at) => (
      <TextRow {...at} hint="超时视为失败，单位毫秒" placeholder="5000" number={{ min: 0 }} />
    ),
  },
  {
    key: 'expected-status',
    label: '期望状态码',
    fits: testsMembers,
    row: (at) => (
      <TextRow {...at} hint="例如 204、200/204 或 200-299，留空接受所有状态码" placeholder="*" />
    ),
  },
  {
    key: 'max-failed-times',
    label: '连续失败阈值',
    fits: ({ type }) => type !== 'select',
    row: (at) => (
      <TextRow {...at} hint="连续失败达到此次数时立即测速" placeholder="5" number={{ min: 0 }} />
    ),
  },
  {
    key: 'lazy',
    label: '闲置时暂停测速',
    fits: testsMembers,
    row: (at) => <SwitchRow {...at} hint="测速间隔内没有连接时跳过本次测速" def />,
  },
  {
    key: 'disable-udp',
    label: '禁用 UDP',
    row: (at) => <SwitchRow {...at} hint="UDP 连接跳过指向此策略组的规则，继续匹配后续规则" />,
  },
  {
    key: 'hidden',
    label: '在客户端中隐藏',
    row: (at) => <SwitchRow {...at} hint="客户端不显示此策略组，规则仍可引用" />,
  },
  {
    key: 'icon',
    label: '图标',
    row: (at) => <TextRow {...at} hint="客户端显示的图标地址" placeholder="https://…" wide />,
  },
]

export function AdvancedSettings({
  group,
  problems,
}: {
  group: GroupView
  problems: Diagnostic[]
}) {
  const rows = RARE.filter(({ fits }) => !fits || fits(group))
  const set = rows.filter(({ key }) => group.node.has(key))
  const labels = (set.length > 0 ? set : rows).map(({ label }) => label).join('、')
  return (
    <Fold
      title="高级设置"
      summary={set.length > 0 ? `已设置${labels}` : labels}
      forceOpen={problems.some((d) => rows.some(({ key }) => key === d.path[2]))}
      className="py-5"
    >
      <div className="divide-y rounded-lg border">
        {rows.map(({ key, label, row }) => (
          <Fragment key={key}>
            {row({ path: ['proxy-groups', group.index, key], label }, group)}
          </Fragment>
        ))}
      </div>
    </Fold>
  )
}
