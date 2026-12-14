import { useState } from 'react'

import { type Panel, title } from '../api.ts'
import { Edit } from '../components/edit.tsx'
import { Notice } from '../components/ui.tsx'

export function RuleSetEditor({
  panel,
  remove,
  close,
}: {
  panel: Panel
  remove?: string
  close: () => void
}) {
  const { data } = panel
  const [draft, set] = useState({ title: '', note: '', section: '', target: '' })
  const [remote, setRemote] = useState(false)
  const [rules, setRules] = useState('')
  const [url, setURL] = useState('')
  const [format, setFormat] = useState('')

  if (remove) {
    const item = data.sets.find((s) => s.name === remove)
    const routes = data.sections.flatMap((section) =>
      (section.routes ?? []).flatMap((route, index) =>
        route.set === remove ? (
          <div className="row" key={section.name + ':' + index}>
            <span className="grow">
              {title(section)} · 第 {index + 1} 条
            </span>
            <b>{route.target}</b>
          </div>
        ) : (
          []
        ),
      ),
    )
    return (
      <Edit
        heading="删除规则集"
        panel={panel}
        close={close}
        change={() => ({ removeRuleSet: remove })}
        label="预览删除"
      >
        <Notice>
          将删除「{item?.title || remove}」和全部关联分流。
          {item && !item.rules && '已下载的规则快照也会清除。'}
          这份规则集的分享链接会一起删除。订阅链接保留，设备下次更新时会使用新的规则。
        </Notice>
        {routes.length ? (
          <>
            <b>受影响的分流 · {routes.length}</b>
            <div className="table">{routes}</div>
          </>
        ) : (
          <p>当前没有分流引用这份规则集。</p>
        )}
      </Edit>
    )
  }

  const section = data.sections.find((s) => s.name === draft.section)
  return (
    <Edit
      heading="添加规则集"
      panel={panel}
      close={close}
      wide
      change={() => {
        const label = draft.title.trim()
        if (!label) throw new Error('请填写规则集名称。')
        return {
          ruleSet: { ...draft, name: '', title: label, ...(remote ? { url, format } : { rules }) },
        }
      }}
    >
      <div className="columns">
        <label className="field">
          规则集名称
          <input
            data-focus
            required
            placeholder="如 办公网站"
            value={draft.title}
            onChange={(e) => set({ ...draft, title: e.target.value })}
          />
        </label>
        <label className="field">
          备注
          <input
            placeholder="可选，说明这份规则的用途"
            value={draft.note}
            onChange={(e) => set({ ...draft, note: e.target.value })}
          />
        </label>
      </div>
      <div className="columns">
        <label className="field">
          分流层
          <select
            required
            value={draft.section}
            onChange={(e) => set({ ...draft, section: e.target.value })}
          >
            <option value="">选择插入位置</option>
            {data.sections.map((s) => (
              <option key={s.name} value={s.name}>
                {title(s)}
                {s.beforeOverrides && ' · 优先于个人规则'}
              </option>
            ))}
          </select>
        </label>
        <label className="field">
          目标出口
          <select
            required
            value={draft.target}
            onChange={(e) => set({ ...draft, target: e.target.value })}
          >
            <option value="">选择出口</option>
            {data.targets.map((target) => (
              <option key={target}>{target}</option>
            ))}
          </select>
        </label>
      </div>
      {data.sections.length ? (
        <small>新规则会放在所选分流层的第一条。{section?.note}</small>
      ) : (
        <Notice>当前没有分流层，请先在设置的配置文档中添加分流层。</Notice>
      )}
      <label className="field">
        规则来源
        <select
          value={remote ? 'remote' : 'local'}
          onChange={(e) => setRemote(e.target.value === 'remote')}
        >
          <option value="local">本地规则</option>
          <option value="remote">远程列表</option>
        </select>
      </label>
      {remote ? (
        <>
          <label className="field">
            列表地址
            <input
              type="url"
              required
              autoComplete="off"
              spellCheck={false}
              placeholder="https://rules.example/work.list"
              value={url}
              onChange={(e) => setURL(e.target.value)}
            />
          </label>
          <label className="field">
            列表格式
            <select required value={format} onChange={(e) => setFormat(e.target.value)}>
              <option value="">按上游提供的格式选择</option>
              <option value="surge">Surge 规则（文本）</option>
              <option value="domain">域名（文本）</option>
              <option value="ipcidr">IP 网段（文本）</option>
              <option value="clash-classical">Clash 通用规则（YAML · classical）</option>
              <option value="clash-domain">Clash 域名（YAML · domain）</option>
              <option value="clash-ipcidr">Clash IP 网段（YAML · ipcidr）</option>
            </select>
          </label>
          {data.refresh.localRulesOnly ? (
            <Notice>当前只使用本地规则。保存后需启用远程规则并刷新列表才能生效。</Notice>
          ) : (
            <small>预览时不会下载列表。保存后可在来源页刷新，首次下载成功后生效。</small>
          )}
        </>
      ) : (
        <label className="field">
          匹配条件
          <small>每行一条，出口在上方选择。</small>
          <textarea
            required
            className="input-code"
            spellCheck={false}
            rows={6}
            placeholder={'DOMAIN,work.example\nDOMAIN-SUFFIX,docs.example'}
            value={rules}
            onChange={(e) => setRules(e.target.value)}
          />
        </label>
      )}
    </Edit>
  )
}
