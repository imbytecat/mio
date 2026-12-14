import { Cloud, FileText, Search } from 'lucide-react'
import { useState } from 'react'

import { title, type Panel } from '../api.ts'
import { ShareButton } from '../components/devices.tsx'
import { Edit } from '../components/edit.tsx'
import { Refresh } from '../components/source-row.tsx'
import { Identity, timestamp } from '../components/ui.tsx'
import { formats } from './rule-set-editor.tsx'

export function RuleSets({
  panel,
  edit,
  remove,
  apply,
}: {
  panel: Panel
  edit: (id: string) => void
  remove: (id: string) => void
  apply: (id: string) => void
}) {
  const { data } = panel
  const [query, search] = useState('')
  const [filter, choose] = useState('')
  const [switching, toggle] = useState(false)
  const q = query.trim().toLowerCase()
  const local = data.refresh.localRulesOnly
  const records = data.sets.flatMap((set) => {
    const refs = data.sections.flatMap((s) =>
      (s.routes ?? []).filter((r) => r.set === set.name).map((r) => r.target),
    )
    const status = data.rules.find((r) => r.name === set.name)
    if (
      (filter === 'local' && set.format) ||
      (filter === 'remote' && !set.format) ||
      (filter === 'unused' && refs.length) ||
      (filter === 'failed' && !status?.failure)
    )
      return []
    if (
      q &&
      ![set.name, set.title, set.note, set.rules, ...refs].some((s) => s.toLowerCase().includes(q))
    )
      return []
    const origin = set.format ? formats[set.format] : '本地'
    const meta = set.format
      ? local
        ? '已停用'
        : !status?.saved
          ? '待刷新'
          : `${status.count} 条 · ${timestamp(status.saved)}`
      : `${set.rules.split('\n').filter((x) => x.trim() && !/^\s*(#|\/\/)/.test(x)).length} 条`
    return [
      <div key={set.name} className="resource list-item">
        <Identity
          title={title(set)}
          icon={set.format ? Cloud : FileText}
          detail={[origin, meta, refs.length ? `${refs.length} 处引用` : '未引用'].join(' · ')}
        />
        <div className="actions dense">
          <button className="btn" onClick={() => edit(set.name)}>
            编辑
          </button>
          <button className="btn" onClick={() => apply(set.name)}>
            添加分流
          </button>
          {set.format && !local && <Refresh panel={panel} name={set.name} kind="rules" />}
          <ShareButton kind="rules" name={set.name} label={title(set)} panel={panel} />
          <button className="text bad" onClick={() => remove(set.name)}>
            删除
          </button>
        </div>
        {status?.failure && <small className="bad whole">{status.failure}</small>}
      </div>,
    ]
  })
  return (
    <div className="stack">
      <div className="filters">
        <label className="find">
          <Search size={16} />
          <input
            type="search"
            aria-label="查找规则集"
            placeholder="搜索名称、内容或出口"
            value={query}
            onChange={(e) => search(e.target.value)}
          />
        </label>
        <select value={filter} onChange={(e) => choose(e.target.value)} aria-label="筛选规则集">
          <option value="">全部规则集</option>
          <option value="local">本地</option>
          <option value="remote">远程</option>
          <option value="unused">未引用</option>
          <option value="failed">刷新失败</option>
        </select>
        <button className="btn" onClick={() => toggle(true)}>
          {local ? '启用远程规则' : '停用远程规则'}
        </button>
        {!local && <Refresh panel={panel} kind="rules" />}
      </div>
      <div className="table">
        {records.length ? records : <div className="blank">暂无匹配的规则集</div>}
      </div>
      {switching && (
        <Edit
          heading={local ? '启用远程规则' : '停用远程规则'}
          panel={panel}
          close={() => toggle(false)}
          change={() => ({ refresh: { ...data.refresh, localRulesOnly: !local } })}
        >
          <p>{local ? '刷新或下载订阅时将请求远程列表。' : '将清空远程快照，保留规则集地址。'}</p>
        </Edit>
      )}
    </div>
  )
}
