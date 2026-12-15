import { EditOutlined } from '@ant-design/icons'
import { Button, Collapse, Segmented, Select } from 'antd'
import { useState, type ComponentProps } from 'react'

import { title, type Panel, type RouteEdit, type State } from '../api.ts'
import { Edit } from '../components/edit.tsx'
import { Notice, Section } from '../components/ui.tsx'
import { destination, displayNames } from '../labels.ts'
import { Condition, emptyCondition, describeRule } from './condition.tsx'
import { OrderBoard } from './order-board.tsx'
import { RulePlacement } from './rule-placement.tsx'

export function targets(data: State) {
  return data.targets.map((value) => ({ value, label: destination(value) }))
}
export function defaultSection(data: State) {
  return (data.sections.find((s) => !s.beforeOverrides) ?? data.sections[0])?.name ?? 'main'
}

export function RuleEditor({
  panel,
  initial,
  close,
}: {
  panel: Panel
  initial: RouteEdit
  close: () => void
}) {
  const { data } = panel
  const creating = initial.action === 'insert'
  const [mode, switchMode] = useState(initial.set ? 'set' : 'single')
  const [rule, update] = useState(initial.rule || emptyCondition)
  const { type, value } = describeRule(rule)
  const labels = displayNames(data.sets)
  const [set, select] = useState(initial.set ?? '')
  const [target, choose] = useState(initial.target ?? 'DIRECT')
  const [position, place] = useState({
    section: initial.destination ?? initial.section,
    index: initial.position ?? initial.index,
  })
  const selected = data.sets.find((item) => item.name === set)
  const subject =
    initial.rule || data.sets.find((s) => s.name === initial.set)?.title || initial.set
  if (initial.action === 'delete')
    return (
      <Edit
        panel={panel}
        heading="删除分流规则"
        close={close}
        change={() => ({
          route: { action: 'delete', section: initial.section, index: initial.index },
        })}
      >
        <Notice>
          移除「{subject} → {initial.target}」{initial.set ? '，保留规则集。' : '。'}
        </Notice>
      </Edit>
    )
  return (
    <Edit
      panel={panel}
      heading={creating ? '添加规则' : '编辑规则'}
      wide
      close={close}
      change={() => {
        if (mode === 'set' && !set) throw new Error('请选择规则集')
        return {
          route: {
            action: initial.action,
            section: creating ? position.section : initial.section,
            index: creating ? position.index : initial.index,
            ...(creating ? {} : { destination: position.section, position: position.index }),
            target,
            ...(mode === 'set' ? { set } : { rule: `${type},${value.trim()}` }),
          },
        }
      }}
    >
      <div className="rule-composer">
        <div className="stack">
          <Segmented
            block
            aria-label="规则来源"
            value={mode}
            onChange={switchMode}
            options={[
              { value: 'single', label: '单条规则' },
              { value: 'set', label: '规则集合 · RULE-SET' },
            ]}
          />
          {mode === 'set' ? (
            <div className="field">
              规则集
              <Select<string>
                aria-label="规则集"
                aria-required
                placeholder="选择规则集"
                value={set || null}
                onChange={select}
                showSearch={{ optionFilterProp: 'label' }}
                options={data.sets.map((s) => ({ value: s.name, label: labels.get(s.name) }))}
              />
            </div>
          ) : (
            <Condition rule={rule} onChange={update} />
          )}
          <div className="field">
            目标出口
            <Select
              aria-label="目标出口"
              showSearch={{ optionFilterProp: 'label' }}
              value={target}
              onChange={choose}
              options={targets(data)}
            />
          </div>
          <Collapse
            size="small"
            ghost
            items={[
              {
                key: 'raw',
                label: '查看规则表达式',
                children: (
                  <code className="rule-sample">
                    {mode === 'set' ? `RULE-SET,${set}` : rule},{target}
                  </code>
                ),
              },
            ]}
          />
        </div>
        <RulePlacement
          data={data}
          initial={initial}
          position={position}
          move={place}
          label={
            mode === 'set' ? (selected ? title(selected) : '新规则集') : value.trim() || '新规则'
          }
          target={target}
        />
      </div>
    </Edit>
  )
}

export function Routes(props: ComponentProps<typeof OrderBoard>) {
  const { panel } = props
  const { data } = panel
  const [fallback, change] = useState<State['fallback']>()
  return (
    <div className="stack">
      <OrderBoard {...props} />
      <Section
        title="兜底规则"
        actions={
          <Button icon={<EditOutlined />} onClick={() => change(data.fallback)}>
            编辑兜底
          </Button>
        }
      >
        <div className="table">
          <div className="row">
            <code className="grow">GEOIP,CN</code>
            <b>{data.fallback.china}</b>
          </div>
          <div className="row">
            <code className="grow">MATCH</code>
            <b>{data.fallback.other}</b>
          </div>
        </div>
      </Section>
      {fallback && (
        <Edit
          heading="编辑兜底"
          panel={panel}
          close={() => change(undefined)}
          change={() => ({ fallback })}
        >
          {(['china', 'other'] as const).map((k) => (
            <div className="field" key={k}>
              {k === 'china' ? '大陆 IP · GEOIP,CN' : '其他流量 · MATCH'}
              <Select
                aria-label={k === 'china' ? '大陆 IP' : '其他流量'}
                showSearch
                value={fallback[k]}
                options={targets(data)}
                onChange={(next) => change({ ...fallback, [k]: next })}
              />
            </div>
          ))}
        </Edit>
      )}
    </div>
  )
}
