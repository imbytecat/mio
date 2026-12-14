import { Copy, Download, FileText, List, Search } from 'lucide-react'
import { useState } from 'react'

import { api, title, type NodeInspection, type Status, type Subscription } from '../api.ts'
import { Dialog, Notice, timestamp, useAction } from './ui.tsx'

export function CopyValue({
  text,
  label,
  multiline = false,
}: {
  text: string
  label: string
  multiline?: boolean
}) {
  const action = useAction()
  const [copied, mark] = useState(false)
  const props = { readOnly: true, value: text, 'aria-label': label, spellCheck: false }
  return (
    <div className="stack">
      {multiline ? (
        <textarea {...props} className="input-code" rows={18} />
      ) : (
        <textarea {...props} className="secret-url" rows={3} onFocus={(e) => e.target.select()} />
      )}
      <div className="actions">
        <button
          type="button"
          className="btn"
          disabled={action.busy}
          onClick={() =>
            void action.run(async () => {
              try {
                await navigator.clipboard.writeText(text)
                mark(true)
              } catch {
                throw new Error('浏览器未允许复制。请选中上面的文字手动复制。')
              }
            })
          }
        >
          <Copy size={15} />
          {copied ? '已复制' : '复制' + label}
        </button>
      </div>
      {action.failure}
    </div>
  )
}

export function NodeList({ data }: { data: NodeInspection }) {
  const [query, search] = useState('')
  const [source, filter] = useState('')
  const [protocol, select] = useState('')
  const [page, setPage] = useState(0)
  const names = new Map(data.sources.map((s) => [s.name, title(s)]))
  const types = [...new Set(data.nodes.map((n) => n.type))].sort()
  const q = query.trim().toLowerCase()
  const rows = data.nodes.filter(
    (n) =>
      (!source || n.source === source) &&
      (!protocol || n.type === protocol) &&
      (!q ||
        [n.name, n.server, n.port, n.type, n.via, names.get(n.source)].some((t) =>
          t?.toLowerCase().includes(q),
        )),
  )
  const offset = page * 50
  return (
    <div className="stack node-list">
      <div className="split wrap">
        <h3>
          {rows.length === data.nodes.length
            ? `${rows.length} 个节点`
            : `匹配 ${rows.length} / ${data.nodes.length} 个节点`}
        </h3>
      </div>
      {data.sources.map((s) => (
        <div key={s.name} className="node-caption">
          <b>{title(s)}</b> · {s.count} 个节点{s.saved > 0 && ` · ${timestamp(s.saved)}`}
          {s.skipped > 0 && ` · ${s.skipped} 行无法识别`}
          {s.failure && (
            <Notice>
              {s.failure}
              {s.count > 0 ? '，正在使用上次成功的结果。' : ''}
            </Notice>
          )}
        </div>
      ))}
      {!!data.nodes.length && (
        <>
          <div className="filters">
            <label className="find">
              <Search size={16} />
              <input
                type="search"
                placeholder="搜索名称、服务器、端口"
                aria-label="搜索节点"
                onKeyDown={(event) => {
                  if (event.key === 'Enter') event.preventDefault()
                }}
                value={query}
                onChange={(e) => {
                  search(e.target.value)
                  setPage(0)
                }}
              />
            </label>
            {data.sources.length > 1 && (
              <select
                aria-label="按来源筛选"
                value={source}
                onChange={(e) => {
                  filter(e.target.value)
                  setPage(0)
                }}
              >
                <option value="">所有来源</option>
                {data.sources.map((s) => (
                  <option key={s.name} value={s.name}>
                    {title(s)} · {s.name}
                  </option>
                ))}
              </select>
            )}
            <select
              aria-label="按协议筛选"
              value={protocol}
              onChange={(e) => {
                select(e.target.value)
                setPage(0)
              }}
            >
              <option value="">所有协议</option>
              {types.map((x) => (
                <option key={x}>{x}</option>
              ))}
            </select>
          </div>
          <div className="table node-table" key={page}>
            {rows.slice(offset, offset + 50).map((n, i) => (
              <div className="node-line" key={n.name}>
                <span className="ordinal">{offset + i + 1}</span>
                <div className="break">
                  <b>{n.name}</b>
                  <small className="block">
                    {n.server || '无固定服务器'}
                    {n.port && ` · ${n.port}`}
                    {n.via && ` · 经 ${n.via}`}
                  </small>
                </div>
                <span className="chip">{n.type}</span>
                {data.sources.length > 1 && <small className="break">{names.get(n.source)}</small>}
              </div>
            ))}
            {!rows.length && <div className="blank">没有匹配的节点，试试其他筛选条件。</div>}
          </div>
          {rows.length > 50 && (
            <div className="actions end">
              <button
                type="button"
                className="btn"
                disabled={!page}
                onClick={() => setPage(page - 1)}
              >
                上一页
              </button>
              <small>
                {page + 1} / {Math.ceil(rows.length / 50)}
              </small>
              <button
                type="button"
                className="btn"
                disabled={offset + 50 >= rows.length}
                onClick={() => setPage(page + 1)}
              >
                下一页
              </button>
            </div>
          )}
        </>
      )}
      {!!data.groups.length && (
        <details>
          <summary>代理组 · {data.groups.length}</summary>
          <div className="table inset">
            {data.groups.map((g) => (
              <details className="group-preview" key={g.name}>
                <summary>
                  {g.name} · {g.type} · {g.proxies.length} 项
                </summary>
                <p className="break">{g.proxies.join(' · ')}</p>
              </details>
            ))}
          </div>
        </details>
      )}
    </div>
  )
}

export function NodeButton({
  item,
  kind,
}: {
  item: Status | Subscription
  kind: 'providers' | 'subscriptions'
}) {
  const [data, set] = useState<NodeInspection>()
  const action = useAction()
  return (
    <>
      <button
        type="button"
        className="btn"
        disabled={action.busy}
        onClick={() =>
          void action.run(async () => set(await api<NodeInspection>(`nodes/${kind}/${item.name}`)))
        }
      >
        <List size={16} />
        {action.busy ? '读取中…' : '查看节点'}
      </button>
      {action.failure}
      {data && (
        <Dialog
          wide
          title={`${title(item)} · ${kind === 'providers' ? '来源节点' : '订阅节点'}`}
          close={() => set(undefined)}
        >
          <NodeList data={data} />
        </Dialog>
      )}
    </>
  )
}

export function ConfigButton({
  sub,
  draftKey,
}: {
  sub: Pick<Subscription, 'name' | 'title'>
  draftKey?: string
}) {
  const action = useAction()
  const [config, set] = useState<string>()
  return (
    <>
      <button
        className="btn"
        type="button"
        disabled={action.busy}
        onClick={() =>
          void action.run(async () =>
            set(
              draftKey
                ? await api<string>('preview/config', { key: draftKey, name: sub.name })
                : await api<string>(`subscription/${sub.name}/config`),
            ),
          )
        }
      >
        <FileText size={16} />
        预览配置
      </button>
      {action.failure}
      {config && (
        <Dialog title={title(sub) + ' · Mihomo YAML'} close={() => set(undefined)} wide>
          <div className="stack">
            <Notice>含节点凭据，请勿公开。</Notice>
            <CopyValue text={config} label="配置" multiline />
          </div>
        </Dialog>
      )}
    </>
  )
}

export function ProviderDownload({ item }: { item: Status }) {
  return (
    <a className="btn" href={`/providers/${item.name}?dl=1`}>
      <Download size={15} />
      下载节点
    </a>
  )
}
