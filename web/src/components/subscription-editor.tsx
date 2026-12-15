import { ArrowDownOutlined, ArrowUpOutlined } from '@ant-design/icons'
import { arrayMove } from '@dnd-kit/sortable'
import { Button, Card, Checkbox, Collapse, Input, Select, Tag } from 'antd'
import { useId, useState } from 'react'

import { title, type Panel, type Status, type Subscription } from '../api.ts'
import { displayNames } from '../labels.ts'
import { Edit } from './edit.tsx'
import { SortableList } from './sortable-list.tsx'
import { fresh, namedSource, SourceFields, trialLabel } from './source-fields.tsx'

import '../styles/subscriptions.css'

function Selection({
  label,
  items,
  selected,
  update,
}: {
  label: string
  items: { name: string; title?: string }[]
  selected: string[] | undefined
  update: (s: string[] | undefined) => void
}) {
  return (
    <Collapse
      className="selection"
      size="small"
      items={[
        {
          key: label,
          label,
          extra: (
            <Tag>
              {selected === undefined
                ? `全部 · ${items.length}`
                : `${selected.length} / ${items.length}`}
            </Tag>
          ),
          children: (
            <div className="stack">
              <Checkbox
                checked={selected === undefined}
                onChange={(e) => update(e.target.checked ? undefined : [])}
              >
                全部，含今后新增
              </Checkbox>
              <div className="subscription-options">
                {items.map((item) => (
                  <Checkbox
                    key={item.name}
                    checked={selected === undefined || selected.includes(item.name)}
                    onChange={(e) => {
                      const previous = selected ?? items.map((x) => x.name)
                      update(
                        e.target.checked
                          ? [...previous, item.name]
                          : previous.filter((n) => n !== item.name),
                      )
                    }}
                  >
                    <span className="break">{title(item)}</span>
                  </Checkbox>
                ))}
              </div>
            </div>
          ),
        },
      ]}
    />
  )
}

function SourcePicker({
  items,
  selected,
  update,
}: {
  items: Status[]
  selected: string[]
  update: (sources: string[]) => void
}) {
  const sources = new Map<string, Status>()
  const names = displayNames(items)
  for (const item of items) sources.set(item.name, item)
  const picked = new Set(selected)
  const ordered = [
    ...selected,
    ...items.filter((item) => !picked.has(item.name)).map((item) => item.name),
  ]
  function move(from: number, to: number) {
    if (to < selected.length) update(arrayMove(selected, from, to))
  }
  return (
    <div className="subscription-sources">
      <SortableList
        label="节点来源顺序"
        move={move}
        rows={ordered.map((name, index) => {
          const item = sources.get(name)
          const chosen = index < selected.length
          const label = names.get(name) ?? name
          return {
            id: name,
            label,
            fixed: !chosen,
            content: (
              <div className="flex grow">
                <Checkbox
                  className="grow"
                  checked={chosen}
                  onChange={() =>
                    update(chosen ? selected.filter((n) => n !== name) : [...selected, name])
                  }
                >
                  <span className="break">{label}</span>
                  <small className="block break">{item?.count ?? 0} 个节点</small>
                </Checkbox>
                {chosen && index > 0 && (
                  <Button
                    type="text"
                    aria-label="上移"
                    icon={<ArrowUpOutlined />}
                    onClick={() => move(index, index - 1)}
                  />
                )}
                {chosen && index < selected.length - 1 && (
                  <Button
                    type="text"
                    aria-label="下移"
                    icon={<ArrowDownOutlined />}
                    onClick={() => move(index, index + 1)}
                  />
                )}
              </div>
            ),
          }
        })}
      />
    </div>
  )
}

export function Editor({
  panel,
  sub,
  close,
}: {
  panel: Panel
  sub: Subscription
  close: () => void
}) {
  const { data } = panel
  const editing = !!sub.name
  const [draft, set] = useState(sub)
  const [create, toggle] = useState(!data.sources.length)
  const [source, setSource] = useState(() => fresh(panel))
  const [device, rename] = useState('我的设备')
  const [makeLink, link] = useState(!editing)
  const policyId = useId()
  function select(key: 'sections' | 'groups', values: string[] | undefined) {
    const next = { ...draft }
    if (values) next[key] = values
    else delete next[key]
    set(next)
  }
  return (
    <Edit
      panel={panel}
      close={close}
      heading={editing ? '编辑配置' : '生成配置'}
      label={create ? trialLabel(source) : '预览生成结果'}
      wide
      change={() => {
        if (!draft.title?.trim() && !draft.name) throw new Error('请输入配置名称')
        if (!draft.sources.length && !create) throw new Error('请选择节点来源')
        return {
          subscription: draft,
          ...(create ? { source: namedSource(source, panel) } : {}),
          ...(makeLink ? { device } : {}),
        }
      }}
    >
      <div className="columns">
        <label className="field">
          配置名称
          <Input
            data-focus
            required
            placeholder="例如 我的手机"
            value={draft.title ?? draft.name}
            onChange={(e) => set({ ...draft, title: e.target.value })}
          />
        </label>
        <div className="field">
          <label htmlFor={policyId}>代理组策略</label>
          <Select
            id={policyId}
            value={draft.policy}
            onChange={(policy) => set({ ...draft, policy })}
            options={data.policies.map((p) => ({ value: p.name, label: title(p) }))}
          />
        </div>
      </div>
      {!!data.sources.length && (
        <Card
          size="small"
          title={
            <>
              节点来源 <Tag>{draft.sources.length + (create ? 1 : 0)}</Tag>
            </>
          }
          extra={
            <Checkbox checked={create} onChange={(e) => toggle(e.target.checked)}>
              同时添加新来源
            </Checkbox>
          }
        >
          <SourcePicker
            items={data.sources}
            selected={draft.sources}
            update={(sources) => set({ ...draft, sources })}
          />
        </Card>
      )}
      {create && <SourceFields panel={panel} source={source} set={setSource} />}
      <Selection
        label="路由规则分段"
        items={data.sections}
        selected={draft.sections}
        update={(v) => select('sections', v)}
      />
      <Selection
        label="代理组"
        items={data.groups}
        selected={draft.groups}
        update={(v) => select('groups', v)}
      />
      {draft.groups !== undefined && <small>规则、嵌套组和前置代理依赖的组会自动加入。</small>}
      {!editing && (
        <Checkbox checked={makeLink} onChange={(e) => link(e.target.checked)}>
          生成订阅链接
        </Checkbox>
      )}
      {makeLink && (
        <label className="field">
          链接备注
          <Input required value={device} onChange={(e) => rename(e.target.value)} />
        </label>
      )}
    </Edit>
  )
}
