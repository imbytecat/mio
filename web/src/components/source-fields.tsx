import { Combobox } from '@base-ui/react/combobox'
import { Eye, EyeOff, ChevronsUpDown, Check } from 'lucide-react'
import { useState } from 'react'

import { title, type Panel, type Source, type State } from '../api.ts'
import { ManualNodes } from './manual-nodes.tsx'

const words = (s: string) =>
  s
    .split(/[,，\n]/)
    .map((x) => x.trim())
    .filter(Boolean)
export const fresh = (panel: Panel): Source => ({
  name: '',
  role: panel.data.roles[0]?.name ?? '',
  adapter: panel.data.adapters.find((a) => a.kind === 'url')?.name ?? '',
  params: {},
})
export const trialLabel = (source: Source) => (source.adapter === 'nodes' ? '解析节点' : '拉取节点')

function UrlField({
  value,
  change,
  editing,
}: {
  value: string
  change: (s: string) => void
  editing: boolean
}) {
  const [visible, show] = useState(!editing)
  return (
    <div className="field">
      订阅地址
      <div className="flex">
        <input
          aria-label="订阅地址"
          required
          type={visible ? 'url' : 'password'}
          placeholder="https://…"
          autoComplete="off"
          spellCheck={false}
          value={value}
          onChange={(e) => change(e.target.value.trim())}
        />
        <button className="btn" type="button" onClick={() => show(!visible)}>
          {visible ? <EyeOff size={16} /> : <Eye size={16} />}
          {visible ? '隐藏' : '显示'}
        </button>
      </div>
    </div>
  )
}

export function SourceFields({
  panel,
  source: s,
  set,
}: {
  panel: Panel
  source: Source
  set: (s: Source) => void
}) {
  const { adapters } = panel.data
  const schema = adapters.find((a) => a.name === s.adapter)
  const accounts = adapters.filter((a) => a.kind === 'account')
  const providers = adapters.filter((a) => a.kind !== 'account')
  function select(a: State['adapters'][number]) {
    if (a.name !== s.adapter)
      set({ ...s, role: a.fixedRole || fresh(panel).role, adapter: a.name, params: {} })
  }
  const advancedFields = (
    <>
      {!schema?.fixedRole && (
        <label className="field">
          节点角色
          <select value={s.role} onChange={(e) => set({ ...s, role: e.target.value })}>
            {panel.data.roles.map((r) => (
              <option key={r.name} value={r.name}>
                {title(r)}
              </option>
            ))}
          </select>
        </label>
      )}
      <div className="columns">
        {(['include', 'exclude'] as const).map((key) => (
          <label className="field" key={key}>
            {key === 'include' ? '只保留含关键词的节点' : '排除含关键词的节点'}
            <input
              placeholder="多个关键词用逗号分隔"
              defaultValue={s[key]?.join(', ')}
              onChange={(e) => set({ ...s, [key]: words(e.target.value) })}
            />
          </label>
        ))}
      </div>
      <div className="columns">
        <label className="field">
          名称后缀
          <input
            placeholder="可选"
            value={s.label ?? ''}
            onChange={(e) => set({ ...s, label: e.target.value })}
          />
        </label>
        <label className="field">
          备注
          <input value={s.note ?? ''} onChange={(e) => set({ ...s, note: e.target.value })} />
        </label>
      </div>
    </>
  )
  return (
    <>
      <div className="segmented" aria-label="来源类型">
        {providers.map((a) => (
          <button
            key={a.name}
            type="button"
            aria-pressed={schema?.kind === a.kind}
            onClick={() => select(a)}
          >
            {a.title}
          </button>
        ))}
        {accounts[0] && (
          <button
            type="button"
            aria-pressed={schema?.kind === 'account'}
            onClick={() => {
              const first = accounts[0]
              if (first && schema?.kind !== 'account') select(first)
            }}
          >
            服务商账号
          </button>
        )}
      </div>
      {schema?.kind === 'account' && (
        <div className="field">
          服务商
          <Combobox.Root
            items={accounts}
            value={schema}
            itemToStringLabel={(a) => a.title}
            itemToStringValue={(a) => a.name}
            onValueChange={(a) => {
              if (a) select(a)
            }}
          >
            <Combobox.Trigger className="btn vendor-trigger" aria-label="选择服务商">
              <Combobox.Value />
              <ChevronsUpDown size={15} />
            </Combobox.Trigger>
            <Combobox.Portal>
              <Combobox.Positioner sideOffset={5} className="vendor-position">
                <Combobox.Popup className="vendor-popup">
                  <Combobox.Input
                    aria-label="搜索服务商"
                    placeholder="搜索服务商"
                    autoComplete="off"
                  />
                  <Combobox.Empty className="vendor-empty">找不到服务商</Combobox.Empty>
                  <Combobox.List className="vendor-list">
                    {(a: State['adapters'][number]) => (
                      <Combobox.Item className="vendor-option" key={a.name} value={a}>
                        {a.title}
                        <Combobox.ItemIndicator>
                          <Check size={15} />
                        </Combobox.ItemIndicator>
                      </Combobox.Item>
                    )}
                  </Combobox.List>
                </Combobox.Popup>
              </Combobox.Positioner>
            </Combobox.Portal>
          </Combobox.Root>
        </div>
      )}
      {schema?.fields.map(({ key, label, input, initial }) => {
        const value = s.params[key] ?? initial
        const change = (v: Source['params'][string]) =>
          set({ ...s, params: { ...s.params, [key]: v } })
        const text =
          typeof value === 'string' ? value : Array.isArray(value) ? value.join(', ') : ''
        if (input === 'url')
          return <UrlField key={key} value={text} change={change} editing={!!s.name} />
        if (input === 'preset')
          return (
            <label key={key} className="field">
              {label}
              <select
                value={text}
                onChange={(e) => {
                  const params = { ...s.params }
                  delete params.names
                  if (e.target.value) params[key] = e.target.value
                  else delete params[key]
                  set({ ...s, params })
                }}
              >
                <option value="">原样导入</option>
                {Object.entries(initial).map(([id, name]) => (
                  <option key={id} value={id}>
                    {name}
                  </option>
                ))}
              </select>
            </label>
          )
        if (input === 'pairs') {
          if (!s.params.preset) return null
          const pairs = typeof value === 'object' && !Array.isArray(value) ? value : {}
          return (
            <details key={key}>
              <summary>{label}</summary>
              <div className="stack inset">
                {Object.entries(pairs).map(([id, name]) => (
                  <label className="field" key={id}>
                    {id}
                    <input
                      required
                      value={name}
                      onChange={(e) => change({ ...pairs, [id]: e.target.value })}
                    />
                  </label>
                ))}
              </div>
            </details>
          )
        }
        if (input === 'code') return <ManualNodes key={key} value={text} onChange={change} />
        return (
          <label key={s.adapter + key} className="field">
            {label}
            <input
              required
              autoComplete="off"
              type={input === 'list' ? 'text' : input}
              defaultValue={text}
              onChange={(e) => change(input === 'list' ? words(e.target.value) : e.target.value)}
            />
          </label>
        )
      })}
      <label className="field">
        来源名称
        <input
          placeholder="例如 日常线路"
          value={s.title ?? s.name}
          required
          onChange={(e) => set({ ...s, title: e.target.value })}
        />
      </label>
      <details>
        <summary>筛选、后缀与角色</summary>
        <div className="stack inset">{advancedFields}</div>
      </details>
    </>
  )
}
