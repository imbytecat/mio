import { ArrowUp } from 'lucide-react'
import { useState } from 'react'

import { title, type Panel, type Subscription } from '../api.ts'
import { Edit } from './edit.tsx'
import { fresh, SourceFields, trialLabel } from './source-fields.tsx'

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
    <details className="selection">
      <summary>
        {label}
        <span className="chip">
          {selected === undefined ? '全部' : selected.length} / {items.length}
        </span>
      </summary>
      <div className="stack inset">
        <label className="flex">
          <input
            type="checkbox"
            checked={selected === undefined}
            onChange={(e) => update(e.target.checked ? undefined : [])}
          />
          全部，含今后新增
        </label>
        <div className="select-grid">
          {items.map((item) => (
            <label className="flex" key={item.name}>
              <input
                type="checkbox"
                checked={selected === undefined || selected.includes(item.name)}
                onChange={(e) => {
                  const previous = selected ?? items.map((x) => x.name)
                  update(
                    e.target.checked
                      ? [...previous, item.name]
                      : previous.filter((n) => n !== item.name),
                  )
                }}
              />
              {title(item)}
            </label>
          ))}
        </div>
      </div>
    </details>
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
  const [source, setSource] = useState(fresh(panel))
  const [device, rename] = useState('我的设备')
  const [makeLink, link] = useState(!editing)
  const ordered = [
    ...draft.sources,
    ...data.sources.map((s) => s.name).filter((n) => !draft.sources.includes(n)),
  ]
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
          ...(create ? { source } : {}),
          ...(makeLink ? { device } : {}),
        }
      }}
    >
      <div className="columns">
        <label className="field">
          配置名称
          <input
            data-focus
            required
            placeholder="例如 我的手机"
            value={draft.title ?? draft.name}
            onChange={(e) => set({ ...draft, title: e.target.value })}
          />
        </label>
        <label className="field">
          代理组策略
          <select value={draft.policy} onChange={(e) => set({ ...draft, policy: e.target.value })}>
            {data.policies.map((p) => (
              <option key={p.name} value={p.name}>
                {title(p)}
              </option>
            ))}
          </select>
        </label>
      </div>
      <div className="choices source-picker">
        <b>节点来源 · {draft.sources.length + (create ? 1 : 0)}</b>
        {ordered.map((name, index) => {
          const item = data.sources.find((s) => s.name === name)
          const chosen = draft.sources.includes(name)
          return (
            <div className="flex" key={name}>
              <label className="choice grow">
                <input
                  type="checkbox"
                  checked={chosen}
                  onChange={() =>
                    set({
                      ...draft,
                      sources: chosen
                        ? draft.sources.filter((n) => n !== name)
                        : [...draft.sources, name],
                    })
                  }
                />
                <span>
                  {item ? title(item) : name}
                  <small className="block">
                    {item?.count ?? 0} 个节点
                    {item &&
                      data.sources.some(
                        (other) => other !== item && title(other) === title(item),
                      ) &&
                      ` · ${item.name}`}
                  </small>
                </span>
              </label>
              {chosen && index > 0 && (
                <button
                  type="button"
                  className="icon"
                  aria-label="上移"
                  onClick={() => {
                    const list = draft.sources.filter((n) => n !== name)
                    list.splice(index - 1, 0, name)
                    set({ ...draft, sources: list })
                  }}
                >
                  <ArrowUp size={16} />
                </button>
              )}
            </div>
          )
        })}
        {!!ordered.length && (
          <label className="flex">
            <input type="checkbox" checked={create} onChange={(e) => toggle(e.target.checked)} />
            同时添加新来源
          </label>
        )}
      </div>
      {create && <SourceFields panel={panel} source={source} set={setSource} />}
      <Selection
        label="分流分组"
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
        <label className="flex">
          <input type="checkbox" checked={makeLink} onChange={(e) => link(e.target.checked)} />
          生成订阅链接
        </label>
      )}
      {makeLink && (
        <label className="field">
          链接备注
          <input required value={device} onChange={(e) => rename(e.target.value)} />
        </label>
      )}
    </Edit>
  )
}
