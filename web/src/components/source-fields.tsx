import { title, type Panel, type Source } from '../api.ts'

const words = (s: string) =>
  s
    .split(/[,，\n]/)
    .map((x) => x.trim())
    .filter(Boolean)
export const fresh = (panel: Panel): Source => ({
  name: '',
  role: panel.data.roles[0]?.name ?? '',
  adapter: panel.data.adapters[0]?.name ?? '',
  params: {},
})
export function SourceFields({
  panel,
  source: s,
  set,
  editing = false,
}: {
  panel: Panel
  source: Source
  set: (s: Source) => void
  editing?: boolean
}) {
  const schema = panel.data.adapters.find((x) => x.name === s.adapter)
  return (
    <>
      <label className="field">
        来源名称
        <input
          data-focus
          required
          placeholder="例如 我的订阅"
          value={s.title ?? s.name}
          onChange={(e) => set({ ...s, title: e.target.value })}
        />
        <small>{editing ? '来源 ID · ' + s.name : '可以重名，每份来源都会分配独立 ID。'}</small>
      </label>
      <label className="field">
        来源类型
        <select
          value={s.adapter}
          onChange={(e) => {
            const adapter = panel.data.adapters.find((x) => x.name === e.target.value)
            if (adapter)
              set({
                ...s,
                adapter: adapter.name,
                role: adapter.fixedRole || fresh(panel).role,
                params: {},
              })
          }}
        >
          {panel.data.adapters.map((a) => (
            <option key={a.name} value={a.name}>
              {a.title}
            </option>
          ))}
        </select>
      </label>
      {schema?.fields.map(({ key, label, input, initial }) => {
        const value = s.params[key] ?? initial
        const update = (v: Source['params'][string]) =>
          set({ ...s, params: { ...s.params, [key]: v } })
        if (input === 'pairs') {
          const pairs = typeof value === 'object' && !Array.isArray(value) ? value : {}
          return (
            <details key={key}>
              <summary>{label}</summary>
              <div className="stack inset">
                {Object.entries(pairs).map(([id, name]) => (
                  <label key={id} className="field">
                    {id}
                    <input
                      required
                      value={name}
                      onChange={(e) => update({ ...pairs, [id]: e.target.value })}
                    />
                  </label>
                ))}
              </div>
            </details>
          )
        }
        return (
          <label className="field" key={s.adapter + key}>
            {label}
            {input === 'code' ? (
              <textarea
                required
                className="input-code"
                rows={5}
                placeholder="每行一个分享链接，或粘贴完整配置"
                value={fieldValue(value)}
                onChange={(e) => update(e.target.value)}
              />
            ) : (
              <input
                required
                autoComplete="off"
                type={input === 'list' ? 'text' : input}
                defaultValue={fieldValue(value)}
                onChange={(e) => update(input === 'list' ? words(e.target.value) : e.target.value)}
              />
            )}
          </label>
        )
      })}
      <label className="field">
        角色
        <select
          disabled={!!schema?.fixedRole}
          value={s.role}
          onChange={(e) => set({ ...s, role: e.target.value })}
        >
          {panel.data.roles.map((r) => (
            <option key={r.name} value={r.name}>
              {title(r)}
            </option>
          ))}
        </select>
        <small>{panel.data.roles.find((r) => r.name === s.role)?.note}</small>
      </label>
      <details>
        <summary>标签和关键词筛选</summary>
        <div className="stack inset">
          <label className="field">
            备注
            <input value={s.note ?? ''} onChange={(e) => set({ ...s, note: e.target.value })} />
          </label>
          <label className="field">
            节点名称后缀
            <input defaultValue={s.label} onChange={(e) => set({ ...s, label: e.target.value })} />
          </label>
          {(['include', 'exclude'] as const).map((key) => (
            <label className="field" key={key}>
              {key === 'include' ? '只保留' : '排除'}
              <input
                placeholder="多个关键词用逗号分隔"
                defaultValue={s[key]?.join(', ')}
                onChange={(e) => set({ ...s, [key]: words(e.target.value) })}
              />
            </label>
          ))}
        </div>
      </details>
    </>
  )
}

function fieldValue(value: Source['params'][string]) {
  if (typeof value === 'string') return value
  return Array.isArray(value) ? value.join(', ') : ''
}
