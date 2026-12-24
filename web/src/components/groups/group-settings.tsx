import { useTargets } from '@/components/distribution/targets'
import { OwnSettings } from '@/components/form/own-settings'
import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { CommitInput } from '@/components/ui/commit-input'
import { Field } from '@/components/ui/input'
import { Select } from '@/components/ui/menu'
import type { GroupMembers } from '@/lib/types'
import { setValue } from '@/lib/yaml'

import { NumberInput, Section } from './fields'
import { editGroup, STRATEGIES, type GroupView } from './model'

const DEFAULT_TEST_URL = 'https://www.gstatic.com/generate_204'

/** Automatic groups test their members; a select group only when told to. */
export function testsMembers({ type, url, interval }: GroupView): boolean {
  return type !== 'select' || url !== '' || interval !== null
}

const urlProblem = (text: string) =>
  text === '' || /^https?:\/\/\S+$/i.test(text) ? null : '请填写 http:// 或 https:// 开头的网址'

/** How a group that balances load picks a member. */
export function Strategy({ group }: { group: GroupView }) {
  const value = group.strategy || 'consistent-hashing'
  const options = STRATEGIES.some((s) => s.value === value)
    ? STRATEGIES
    : [...STRATEGIES, { value, label: `${value}（无效）`, hint: '请选择其他方式' }]
  return (
    <Field label="分配方式" htmlFor="group-strategy">
      <Select
        id="group-strategy"
        value={value}
        options={options}
        onChange={(v) =>
          editGroup(group, `修改「${group.name}」的分配方式`, (doc, node) => {
            const keep = v !== 'consistent-hashing' || node.has('strategy')
            setValue(doc, node, 'strategy', keep ? v : undefined)
          })
        }
      />
    </Field>
  )
}

export function TestSection({ group }: { group: GroupView }) {
  const auto = group.type !== 'select'
  const set = (key: string, label: string) => (v: string | number | undefined) =>
    editGroup(group, `修改「${group.name}」的${label}`, (doc, node) => setValue(doc, node, key, v))

  return (
    <Section title="测速" description={auto ? undefined : '测速结果只供参考，不会自动切换成员。'}>
      <div className="grid gap-x-4 gap-y-5 sm:grid-cols-2">
        <Field label="测速地址" htmlFor="group-url" className="sm:col-span-2">
          <CommitInput
            id="group-url"
            mono
            inputMode="url"
            value={group.url}
            placeholder={DEFAULT_TEST_URL}
            validate={urlProblem}
            onCommit={set('url', '测速地址')}
          />
        </Field>
        <Field
          label="测速间隔"
          htmlFor="group-interval"
          hint={auto ? undefined : '留空表示不定时测速。'}
        >
          <NumberInput
            id="group-interval"
            value={group.interval}
            unit="秒"
            placeholder={auto ? '300' : ''}
            onCommit={set('interval', '测速间隔')}
          />
        </Field>
        {group.type === 'url-test' && (
          <Field label="切换容差" htmlFor="group-tolerance" hint="延迟改善超过这个值时才切换成员。">
            <NumberInput
              id="group-tolerance"
              value={group.tolerance}
              unit="毫秒"
              placeholder="默认"
              max={65535}
              onCommit={set('tolerance', '切换容差')}
            />
          </Field>
        )}
      </div>
    </Section>
  )
}

/** An outbound a group names for one purpose, which has a default. */
function OutboundSection({
  group,
  title,
  description,
  yamlKey,
  problem,
  ...picker
}: {
  group: GroupView
  title: string
  description: string
  yamlKey: 'default-selected' | 'empty-fallback'
  problem?: string | undefined
  value: string
  placeholder: string
  only?: string[] | undefined
  include?: ('groups' | 'builtins' | 'proxies')[]
}) {
  const set = (name: string | undefined) =>
    editGroup(group, `修改「${group.name}」的${title}`, (doc, node) =>
      setValue(doc, node, yamlKey, name),
    )
  return (
    <Section
      title={title}
      description={description}
      aside={
        picker.value && (
          <Button
            variant="ghost"
            size="xs"
            className="text-muted-foreground"
            onClick={() => set(undefined)}
          >
            恢复默认
          </Button>
        )
      }
    >
      <div className="grid gap-1.5">
        <OutboundPicker {...picker} onChange={set} />
        {problem && <p className="text-xs text-warning">{problem}</p>}
      </div>
    </Section>
  )
}

/** The member a select group uses until another one is chosen on the device. */
export function DefaultSection({ group, list }: { group: GroupView; list: GroupMembers | null }) {
  const value = group.defaultSelected
  const gone = value && list && !list.pending?.length && !list.members.includes(value)
  return (
    <OutboundSection
      group={group}
      title="默认成员"
      description="在客户端选择其他成员之前使用，默认是第一个成员。"
      yamlKey="default-selected"
      value={value}
      only={list?.members}
      placeholder={list?.members[0] ? `${list.members[0]}（第一个）` : '第一个成员'}
      problem={gone ? `「${value}」不是当前成员，将使用第一个成员。` : undefined}
    />
  )
}

export function FallbackSection({ group }: { group: GroupView }) {
  return (
    <OutboundSection
      group={group}
      title="备用出口"
      description="没有可用成员时使用，默认直连。"
      yamlKey="empty-fallback"
      value={group.emptyFallback}
      include={['builtins', 'proxies']}
      placeholder="COMPATIBLE（默认）"
    />
  )
}

/** What only one client can do with a group; it is written into the client's section there. */
export function ClientSections({ group }: { group: GroupView }) {
  const targets = useTargets().data?.filter((t) => t.groupSettings.length > 0) ?? []
  if (targets.length === 0) return null
  return (
    <Section title="客户端设置" description="每一项只对这种客户端生效。">
      <div className="grid gap-3">
        {targets.map((t) => (
          <OwnSettings
            key={t.id}
            id={`group.${t.id}`}
            title={t.name}
            base={['proxy-groups', group.index, t.id]}
            settings={t.groupSettings}
          />
        ))}
      </div>
    </Section>
  )
}
