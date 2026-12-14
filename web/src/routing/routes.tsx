import { ChevronRight } from 'lucide-react'
import { useState } from 'react'

import { type Panel, type RouteEdit, title } from '../api.ts'
import { ShareButton } from '../components/devices.tsx'
import { Edit } from '../components/edit.tsx'
import { Section } from '../components/ui.tsx'
import { RuleSetEditor } from './rule-set-editor.tsx'

export function Routes({ panel }: { panel: Panel }) {
  const { data } = panel
  const [draft, set] = useState<RouteEdit>()
  const [query, search] = useState('')
  const [create, creating] = useState(false)
  const [remove, removing] = useState('')
  const sets = new Map(data.sets.map((s) => [s.name, s]))
  const active = data.sections.find((s) => s.name === draft?.section)?.routes?.[draft?.index ?? 0]
  const selected = active && sets.get(active.set)
  const filter = query.trim().toLowerCase()
  return (
    <Section
      title="分流顺序"
      count={data.sets.length}
      actions={
        <button className="btn" onClick={() => creating(true)}>
          添加规则集
        </button>
      }
    >
      {create && <RuleSetEditor panel={panel} close={() => creating(false)} />}
      {remove && <RuleSetEditor panel={panel} remove={remove} close={() => removing('')} />}
      <div className="stack">
        <input
          type="search"
          aria-label="查找规则集"
          placeholder="按服务、出口或本地规则内容查找"
          value={query}
          onChange={(e) => search(e.target.value)}
        />
        {data.sections.map((sec) => {
          const routes = (sec.routes ?? []).flatMap((r, i) => {
            const item = sets.get(r.set)
            if (
              !item ||
              ![item.title, item.name, item.rules, r.target, sec.title].some((value) =>
                value.toLowerCase().includes(filter),
              )
            )
              return []
            return [
              <div className="rule-row" key={i}>
                <button
                  className="row"
                  onClick={() =>
                    set({
                      section: sec.name,
                      index: i,
                      target: r.target,
                      ...(item.rules ? { rules: item.rules } : {}),
                    })
                  }
                >
                  <span className="grow">
                    <b>{title(item)}</b>
                    <small className="block">
                      {item.rules
                        ? '本地规则'
                        : data.refresh.localRulesOnly
                          ? '远程 · 未启用'
                          : '远程列表'}{' '}
                      · {item.name}
                    </small>
                  </span>
                  <b>{r.target}</b>
                  <ChevronRight size={16} />
                </button>
                <ShareButton kind="rules" label={title(item)} panel={panel} name={item.name} />
              </div>,
            ]
          })
          if (!routes.length) return null
          return (
            <details className="table" key={sec.name} open={!!filter}>
              <summary className="row">
                <span className="grow">
                  {title(sec)} {sec.beforeOverrides && <small>· 优先于个人规则</small>}
                </span>
                <span className="chip">{routes.length}</span>
                <ChevronRight size={16} />
              </summary>
              <p className="under">{sec.note}</p>
              {routes}
            </details>
          )
        })}
      </div>
      {draft && selected && (
        <Edit
          heading={title(selected)}
          panel={panel}
          close={() => set(undefined)}
          change={() => ({ route: draft })}
          wide
        >
          {selected.note && <p>{selected.note}</p>}
          <label className="field">
            目标出口
            <select
              value={draft.target}
              onChange={(e) => set({ ...draft, target: e.target.value })}
            >
              {data.targets.map((t) => (
                <option key={t}>{t}</option>
              ))}
            </select>
          </label>
          {draft.rules !== undefined ? (
            <label className="field">
              匹配条件<small>每行一条，不含出口。所有使用这份规则集的分流都会更新。</small>
              <textarea
                required
                className="input-code"
                spellCheck={false}
                rows={12}
                value={draft.rules}
                onChange={(e) => set({ ...draft, rules: e.target.value })}
              />
            </label>
          ) : (
            <p>匹配条件来自上游列表，可在来源页刷新。</p>
          )}
          <button
            type="button"
            className="text bad"
            onClick={() => {
              set(undefined)
              removing(selected.name)
            }}
          >
            删除规则集
          </button>
        </Edit>
      )}
    </Section>
  )
}
