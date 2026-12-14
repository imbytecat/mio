import { ArrowUp } from 'lucide-react'
import { useState } from 'react'

import { title, type Panel, type Subscription } from '../api.ts'
import { Edit } from './edit.tsx'
import { fresh, SourceFields } from './source-fields.tsx'

export function Editor({
  panel,
  sub,
  close,
  remove,
}: {
  panel: Panel
  sub: Subscription
  close: () => void
  remove: () => void
}) {
  const { data } = panel
  const editing = !!sub.name
  const [draft, set] = useState(sub)
  const [create, toggle] = useState(!data.sources.length)
  const [source, setSource] = useState(fresh(panel))
  const [device, rename] = useState('我的手机')
  const ordered = [
    ...draft.sources,
    ...data.sources.map((s) => s.name).filter((x) => !draft.sources.includes(x)),
  ]
  const [makeLink, link] = useState(!editing)
  return (
    <Edit
      heading={editing ? '修改订阅' : '创建订阅'}
      panel={panel}
      close={close}
      label={create ? '试读并预览' : '预览改动'}
      change={() => ({
        subscription: draft,
        ...(create ? { source } : {}),
        ...(makeLink ? { device } : {}),
      })}
    >
      <label className="field">
        订阅名称
        <input
          data-focus
          required
          placeholder="例如 日常使用"
          value={draft.title ?? draft.name}
          onChange={(e) => set({ ...draft, title: e.target.value })}
        />
        {editing && <small>订阅 ID · {draft.name}，改名不影响分享链接。</small>}
      </label>
      <label className="field">
        分流策略
        <select value={draft.policy} onChange={(e) => set({ ...draft, policy: e.target.value })}>
          {data.policies.map((p) => (
            <option key={p.name} value={p.name}>
              {title(p)}
            </option>
          ))}
        </select>
        <small>{data.policies.find((p) => p.name === draft.policy)?.note}</small>
      </label>
      <div className="choices">
        <b>节点来源</b>
        <small>按勾选顺序合并，第一份来源提供用量信息。重名节点会自动区分。</small>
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
                    {name} · {item?.count ?? 0} 个节点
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
      {!editing && (
        <label className="flex">
          <input type="checkbox" checked={makeLink} onChange={(e) => link(e.target.checked)} />
          同时生成设备链接
        </label>
      )}
      {makeLink && (
        <label className="field">
          设备备注
          <input required value={device} onChange={(e) => rename(e.target.value)} />
        </label>
      )}
      {editing && (
        <button type="button" className="text bad" onClick={remove}>
          删除订阅
        </button>
      )}
    </Edit>
  )
}
