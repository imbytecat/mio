import { Fragment, type ReactNode } from 'react'

import { ChoiceRow, Row, SwitchRow, TextRow } from '@/components/form/fields'
import { commit, type Path } from '@/components/form/model'
import { OutboundPicker } from '@/components/outbound-picker'
import { Fold } from '@/components/ui/fold'
import { Segmented } from '@/components/ui/menu'
import type { Diagnostic, GroupMembers } from '@/lib/types'
import { setValue } from '@/lib/yaml/values'
import { useLocked } from '@/store/editor'

import { shows } from './fields'
import {
  editGroup,
  GROUP_TYPES,
  isGroupType,
  STRATEGIES,
  strategyOf,
  TYPE_HINT,
  USUAL_STRATEGY,
  type GroupType,
  type GroupView,
} from './model'

const typeHint = (type: string) =>
  isGroupType(type) ? TYPE_HINT[type] : type ? `不支持类型“${type}”，请选择其他类型` : '请选择类型'

/** How a group picks one of its members. */
export function TypeChoice({ group }: { group: GroupView }) {
  return (
    <div {...shows(group, 'type')} className="grid gap-2">
      <Segmented<GroupType>
        aria-label="类型"
        value={group.type}
        onChange={(type) =>
          editGroup(group, `策略组“${group.name}”改为 ${type}`, (doc, node) =>
            setValue(doc, node, 'type', type),
          )
        }
        options={GROUP_TYPES.map((value) => ({ value }))}
        className="max-sm:flex max-sm:[&>button]:flex-1 max-sm:[&>button]:px-1 sm:justify-self-start"
      />
      <p className="text-[13px] leading-relaxed text-muted-foreground">{typeHint(group.type)}</p>
    </div>
  )
}

/** A setting that names one outbound. */
function OutboundRow({
  hint,
  value,
  ...at
}: {
  path: Path
  label: string
  hint: string
  value: string
} & Pick<Parameters<typeof OutboundPicker>[0], 'only' | 'exclude' | 'placeholder'>) {
  const { path, label, ...picker } = at
  const locked = useLocked()
  return (
    <Row path={path} label={label} hint={hint}>
      <fieldset disabled={locked} className="w-full min-w-0 sm:w-60">
        <OutboundPicker
          {...picker}
          value={value}
          onChange={(name) => commit(path, name, `修改“${label}”`)}
          clearable
        />
      </fieldset>
    </Row>
  )
}

/** Automatic groups test their members; a select group only when told to. */
const testsMembers = ({ type, url, interval }: GroupView): boolean =>
  type !== 'select' || url !== '' || interval !== ''

interface Setting {
  key: string
  label: string
  /** Which groups have it; all when not said. */
  fits?: (group: GroupView) => boolean
  row: (
    at: { path: Path; label: string },
    group: GroupView,
    members: string[] | undefined,
  ) => ReactNode
}

/** What a group does as it should without anyone setting it. */
const SETTINGS: Setting[] = [
  {
    key: 'default-selected',
    label: '默认成员',
    fits: ({ type }) => type === 'select',
    row: (at, group, members) => (
      <OutboundRow
        {...at}
        hint="客户端未选择成员时使用"
        value={group.defaultSelected}
        only={members}
        placeholder="首个成员"
      />
    ),
  },
  {
    key: 'strategy',
    label: '负载均衡策略',
    fits: ({ type }) => type === 'load-balance',
    row: (at) => (
      <ChoiceRow
        {...at}
        def={USUAL_STRATEGY}
        options={STRATEGIES.map(({ value }) => ({ value }))}
        hint={(value) => STRATEGIES.find((s) => s.value === value)?.hint}
      />
    ),
  },
  {
    key: 'hash-key',
    label: '哈希依据',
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
          { value: 'in-user', label: '入站用户' },
        ]}
        hint="按入站用户分配时，同一用户固定使用同一成员"
      />
    ),
  },
  {
    key: 'url',
    label: '测试地址',
    fits: testsMembers,
    row: (at) => <TextRow {...at} placeholder="https://www.gstatic.com/generate_204" wide />,
  },
  {
    key: 'interval',
    label: '测试间隔',
    fits: testsMembers,
    row: (at, { type }) =>
      type === 'select' ? (
        <TextRow {...at} hint="单位：秒，留空时不定时测试" number={{ min: 0 }} />
      ) : (
        <TextRow {...at} hint="单位：秒" placeholder="300" number={{ min: 0 }} />
      ),
  },
  {
    key: 'timeout',
    label: '测试超时',
    fits: testsMembers,
    row: (at) => <TextRow {...at} hint="单位：毫秒" placeholder="5000" number={{ min: 0 }} />,
  },
  {
    key: 'expected-status',
    label: '期望状态码',
    fits: testsMembers,
    row: (at) => (
      <TextRow {...at} hint="例如 204、200/204 或 200-299，留空时接受所有状态码" placeholder="*" />
    ),
  },
  {
    key: 'tolerance',
    label: '容差',
    fits: ({ type }) => type === 'url-test',
    row: (at) => (
      <TextRow
        {...at}
        hint="单位：毫秒，延迟差超过该值时才切换成员"
        placeholder="0"
        number={{ min: 0, max: 65535 }}
      />
    ),
  },
  {
    key: 'max-failed-times',
    label: '最大失败次数',
    fits: ({ type }) => type !== 'select',
    row: (at) => (
      <TextRow
        {...at}
        hint="连续失败达到该次数后立即重新测试"
        placeholder="5"
        number={{ min: 0 }}
      />
    ),
  },
  {
    key: 'lazy',
    label: '空闲时不测试',
    fits: testsMembers,
    row: (at) => <SwitchRow {...at} hint="策略组未被使用时不进行测试" def />,
  },
  {
    key: 'empty-fallback',
    label: '备用策略',
    row: (at, group) => (
      <OutboundRow
        {...at}
        hint="没有成员时使用。未设置时，经过此策略组的连接将直连。"
        value={group.emptyFallback}
        exclude={[group.name]}
        placeholder="未设置"
      />
    ),
  },
  {
    key: 'disable-udp',
    label: '禁用 UDP',
    row: (at) => <SwitchRow {...at} hint="UDP 连接将跳过使用此策略组的规则，继续向下匹配" />,
  },
  {
    key: 'hidden',
    label: '在客户端中隐藏',
    row: (at) => <SwitchRow {...at} hint="仍可在规则和其他策略组中使用" />,
  },
  {
    key: 'icon',
    label: '图标',
    row: (at) => <TextRow {...at} hint="客户端显示的图标" placeholder="https://…" wide />,
  },
]

export function AdvancedSettings({
  group,
  list,
  problems,
}: {
  group: GroupView
  list: GroupMembers | null
  problems: Diagnostic[]
}) {
  const settings = SETTINGS.filter(({ fits }) => !fits || fits(group))
  const set = settings.filter(({ key }) => group.node.has(key))
  return (
    <Fold
      title="高级设置"
      summary={`${group.type === 'select' ? '默认成员' : '延迟测试'}、备用策略等`}
      set={set.map(({ label }) => label).join('、')}
      forceOpen={problems.some((d) => settings.some(({ key }) => key === d.path[2]))}
      className="py-5"
    >
      <div className="divide-y rounded-lg border">
        {settings.map(({ key, label, row }) => (
          <Fragment key={key}>
            {row({ path: ['proxy-groups', group.index, key], label }, group, list?.members)}
          </Fragment>
        ))}
      </div>
    </Fold>
  )
}
