import { useState } from 'react'

import { type Panel, type RuleDetails, type RouteEdit, title } from '../api.ts'
import { Edit } from '../components/edit.tsx'
import { Notice } from '../components/ui.tsx'
import { defaultSection, sections, targets } from './routes.tsx'

export const formats: Record<string, string> = {
  'clash-classical': 'Classical · YAML',
  surge: 'Classical · Text',
  'clash-domain': 'Domain · YAML',
  domain: 'Domain · Text',
  'mrs-domain': 'Domain · MRS',
  'clash-ipcidr': 'IP-CIDR · YAML',
  ipcidr: 'IP-CIDR · Text',
  'mrs-ipcidr': 'IP-CIDR · MRS',
}

export function RuleSetEditor({
  panel,
  current,
  remove,
  reference,
  close,
}: {
  panel: Panel
  current?: RuleDetails
  remove?: string
  reference?: RouteEdit | undefined
  close: () => void
}) {
  const { data } = panel
  const [label, rename] = useState(current ? title(current) : '')
  const [note, describe] = useState(current?.note ?? '')
  const [rules, write] = useState(current?.rules || current?.snapshot || '')
  const [url, address] = useState(current?.url ?? '')
  const [remote, toggle] = useState(!!current?.format)
  const [format, select] = useState(current?.format || 'clash-classical')
  const [link, attach] = useState(true)
  const [entire, all] = useState(!reference)
  const [section, layer] = useState(defaultSection(data))
  const [target, choose] = useState('DIRECT')
  const refs = data.sections.flatMap((s) =>
    (s.routes ?? [])
      .filter((r) => r.set && r.set === (remove || current?.name))
      .map((r) => `${title(s)} → ${r.target}`),
  )
  if (remove) {
    const set = data.sets.find((s) => s.name === remove)
    const links = data.links.filter((l) => l.kind === 'rules' && l.name === remove)
    return (
      <Edit
        heading={`删除 · ${set ? title(set) : remove}`}
        panel={panel}
        close={close}
        change={() =>
          reference && !entire
            ? { route: { action: 'delete', section: reference.section, index: reference.index } }
            : { removeRuleSet: remove }
        }
      >
        {reference && (
          <div className="stack">
            <label className="flex">
              <input type="radio" name="remove" checked={!entire} onChange={() => all(false)} />
              只移除这条分流
            </label>
            <label className="flex">
              <input type="radio" name="remove" checked={entire} onChange={() => all(true)} />
              删除整个规则集
            </label>
          </div>
        )}
        {entire && (
          <Notice>
            同时删除 {refs.length} 条分流引用和 {links.length} 条分享链接。
          </Notice>
        )}
        {entire && refs.map((r, i) => <code key={i}>{r}</code>)}
      </Edit>
    )
  }
  const fetch = remote && !data.refresh.localRulesOnly
  return (
    <Edit
      panel={panel}
      wide
      heading={current ? '编辑规则集' : '添加规则集'}
      close={close}
      label={fetch ? '拉取并预览' : '预览改动'}
      change={() => {
        if (!label.trim()) throw new Error('请输入规则集名称')
        return {
          ruleSet: {
            name: current?.name ?? '',
            title: label.trim(),
            note: note.trim(),
            ...(remote ? { format, url: url.trim(), fetch } : { rules }),
            ...(!current && link ? { section, target } : {}),
          },
        }
      }}
    >
      <div className="columns">
        <label className="field">
          规则集名称
          <input required data-focus value={label} onChange={(e) => rename(e.target.value)} />
        </label>
        <label className="field">
          备注
          <input value={note} placeholder="可选" onChange={(e) => describe(e.target.value)} />
        </label>
      </div>
      <div className="segmented">
        <button type="button" aria-pressed={!remote} onClick={() => toggle(false)}>
          本地规则
        </button>
        <button type="button" aria-pressed={remote} onClick={() => toggle(true)}>
          远程规则
        </button>
      </div>
      {remote ? (
        <>
          <label className="field">
            规则集地址
            <input
              type="url"
              required
              value={url}
              placeholder="https://…"
              onChange={(e) => address(e.target.value)}
              autoComplete="off"
            />
          </label>
          <label className="field">
            匹配方式与格式
            <select value={format} onChange={(e) => select(e.target.value)}>
              {Object.entries(formats).map(([id, text]) => (
                <option key={id} value={id}>
                  {text}
                </option>
              ))}
            </select>
          </label>
          {data.refresh.localRulesOnly && <Notice>远程规则已停用。保存后可在规则集页启用。</Notice>}
          {current?.snapshot && (
            <details>
              <summary>当前快照 · {current.count} 条</summary>
              <textarea
                readOnly
                value={current.snapshot}
                aria-label="当前规则快照"
                className="input-code"
                rows={9}
              />
            </details>
          )}
        </>
      ) : (
        <>
          <label className="field">
            匹配条件
            <textarea
              required
              className="input-code"
              spellCheck={false}
              rows={10}
              placeholder={'DOMAIN-SUFFIX,example.com\nIP-CIDR,192.0.2.0/24'}
              value={rules}
              onChange={(e) => write(e.target.value)}
            />
            <small>每行一条，不含出口。</small>
          </label>
          {current?.format && <Notice>保存后改为本地规则，不再更新上游。</Notice>}
        </>
      )}
      {current ? (
        <small>{refs.length ? '影响 ' + refs.join('、') : '未被引用'}</small>
      ) : (
        <>
          <label className="flex">
            <input type="checkbox" checked={link} onChange={(e) => attach(e.target.checked)} />
            同时添加分流
          </label>
          {link && (
            <div className="columns">
              <label className="field">
                分组首位
                <select value={section} onChange={(e) => layer(e.target.value)}>
                  {sections(data)}
                </select>
              </label>
              <label className="field">
                目标出口
                <select value={target} onChange={(e) => choose(e.target.value)}>
                  {targets(data)}
                </select>
              </label>
            </div>
          )}
        </>
      )}
    </Edit>
  )
}
