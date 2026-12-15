import { Checkbox, Collapse, Input, Radio, Segmented, Select } from 'antd'
import { useState } from 'react'

import { type Panel, type RuleDetails, type RouteEdit, title } from '../api.ts'
import { Edit } from '../components/edit.tsx'
import { Notice } from '../components/ui.tsx'
import { Conditions } from './condition.tsx'
import { defaultSection, targets } from './routes.tsx'
import { RulePlacement } from './rule-placement.tsx'

export const formats: Record<string, string> = {
  'clash-classical': '混合规则 · YAML',
  surge: '混合规则 · 纯文本',
  'clash-domain': '域名列表 · YAML',
  domain: '域名列表 · 纯文本',
  'mrs-domain': '域名列表 · MRS',
  'clash-ipcidr': 'IP 网段 · YAML',
  ipcidr: 'IP 网段 · 纯文本',
  'mrs-ipcidr': 'IP 网段 · MRS',
}

export function RuleSetEditor({
  panel,
  standalone = false,
  current,
  remove,
  reference,
  close,
}: {
  panel: Panel
  standalone?: boolean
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
  const [link, attach] = useState(!standalone)
  const [entire, all] = useState(!reference)
  const [position, place] = useState({ section: defaultSection(data), index: 0 })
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
          <Radio.Group
            name="remove"
            aria-label="删除范围"
            value={entire}
            onChange={(e) => all(e.target.value)}
          >
            <div className="stack">
              <Radio value={false}>只移除这条分流</Radio>
              <Radio value={true}>删除整个规则集</Radio>
            </div>
          </Radio.Group>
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
      heading={current ? '编辑规则集合' : '添加规则集合'}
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
            ...(!current && link ? { ...position, target } : {}),
          },
        }
      }}
    >
      <div className={!current && link ? 'rule-composer' : undefined}>
        <div className="stack">
          <div className="columns">
            <label className="field">
              规则集名称
              <Input required data-focus value={label} onChange={(e) => rename(e.target.value)} />
            </label>
            <label className="field">
              备注
              <Input value={note} placeholder="可选" onChange={(e) => describe(e.target.value)} />
            </label>
          </div>
          <Segmented
            block
            aria-label="规则集来源"
            value={remote ? 'remote' : 'local'}
            onChange={(next) => toggle(next === 'remote')}
            options={[
              { value: 'local', label: '本地规则' },
              { value: 'remote', label: '远程规则' },
            ]}
          />
          {remote ? (
            <>
              <label className="field">
                规则集地址
                <Input
                  type="url"
                  spellCheck={false}
                  required
                  value={url}
                  placeholder="https://…"
                  onChange={(e) => address(e.target.value)}
                  autoComplete="off"
                />
              </label>
              <div className="field">
                匹配方式与格式
                <Select
                  aria-label="匹配方式与格式"
                  value={format}
                  onChange={select}
                  options={Object.entries(formats).map(([value, label]) => ({ value, label }))}
                />
              </div>
              {data.refresh.localRulesOnly && (
                <Notice>远程规则已停用。保存后可在分流规则页启用。</Notice>
              )}
              {current?.snapshot && (
                <Collapse
                  size="small"
                  items={[
                    {
                      key: 'snapshot',
                      label: `当前快照 · ${current.count} 条`,
                      children: (
                        <Input.TextArea
                          readOnly
                          value={current.snapshot}
                          aria-label="当前规则快照"
                          className="input-code"
                          rows={9}
                        />
                      ),
                    },
                  ]}
                />
              )}
            </>
          ) : (
            <>
              <Conditions value={rules} onChange={write} />
              {current?.format && <Notice>保存后改为本地规则，不再更新上游。</Notice>}
            </>
          )}
          {current ? (
            <small>{refs.length ? '影响 ' + refs.join('、') : '未被引用'}</small>
          ) : (
            <>
              <Checkbox checked={link} onChange={(e) => attach(e.target.checked)}>
                同时添加路由规则（RULE-SET）
              </Checkbox>
              {link && (
                <div className="field">
                  目标出口
                  <Select
                    aria-label="目标出口"
                    showSearch
                    value={target}
                    options={targets(data)}
                    onChange={choose}
                  />
                </div>
              )}
            </>
          )}
        </div>
        {!current && link && (
          <RulePlacement
            data={data}
            position={position}
            move={place}
            label={label.trim() || '新规则集'}
            target={target}
          />
        )}
      </div>
    </Edit>
  )
}
