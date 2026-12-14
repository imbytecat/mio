import { Link2, RefreshCw, Server } from 'lucide-react'
import { useState } from 'react'

import { api, title, type Panel, type Status, type Source, type Subscription } from '../api.ts'
import { ShareButton } from './devices.tsx'
import { Edit } from './edit.tsx'
import { CopyValue, NodeButton, ProviderDownload } from './node-list.tsx'
import { SourceFields, trialLabel } from './source-fields.tsx'
import { StatusBadge } from './source-status.tsx'
import { Editor } from './subscription-editor.tsx'
import { Dialog, Identity, Notice, timestamp, useAction } from './ui.tsx'

export function UpstreamLink({
  name,
  label,
  kind,
}: {
  name: string
  label: string
  kind: 'source' | 'rules'
}) {
  const [url, reveal] = useState('')
  const action = useAction()
  const caption = kind === 'source' ? '上游订阅地址' : '上游规则集地址'
  return (
    <>
      <button
        type="button"
        className="upstream-link"
        title={caption}
        aria-label={caption + ' · ' + label}
        disabled={action.busy}
        onClick={() =>
          void action.run(async () => {
            reveal(
              kind === 'source'
                ? await api<string>(`source/${name}/url`)
                : (await api<{ url: string }>(`rules/${name}`)).url,
            )
          })
        }
      >
        <Link2 size={16} />
      </button>
      {(url || action.failure) && (
        <Dialog
          title={label + ' · ' + caption}
          close={() => {
            reveal('')
            action.clear()
          }}
        >
          <div className="stack">
            {action.failure}
            {url && (
              <>
                <Notice>地址可能含访问令牌，请勿转发。</Notice>
                <CopyValue text={url} label="地址" />
              </>
            )}
          </div>
        </Dialog>
      )}
    </>
  )
}

export function Refresh({
  panel,
  name,
  kind,
}: {
  panel: Panel
  name?: string
  kind: 'rules' | 'providers'
}) {
  const action = useAction()
  const [done, mark] = useState(false)
  return (
    <>
      <button
        className="btn"
        disabled={action.busy}
        onClick={() =>
          void action.run(async () => {
            mark(false)
            await api('refresh', name ? { name } : { kind })
            const s = await panel.reload()
            const failed = (kind === 'rules' ? s.rules : s.sources).filter(
              (r) => (!name || r.name === name) && r.failure,
            )
            if (!failed.length) mark(true)
          })
        }
      >
        <RefreshCw size={14} />
        {action.busy ? '刷新中…' : done ? '已刷新' : name ? '刷新' : '全部刷新'}
      </button>
      {action.failure}
    </>
  )
}

export function SourceRow({
  panel,
  item: s,
  compact = false,
}: {
  panel: Panel
  item: Status
  compact?: boolean
}) {
  const { data } = panel
  const [draft, set] = useState<Source>()
  const [del, remove] = useState(false)
  const [sub, compose] = useState<Subscription>()
  const [attach, select] = useState(false)
  const action = useAction()
  const deps = data.subscriptions.filter((x) => x.sources.includes(s.name))
  const label = title(s)
  const local = s.adapter === 'nodes'
  const adapter = data.adapters.find((a) => a.name === s.adapter)
  const role = data.roles.find((r) => r.name === s.role)
  const duplicate = data.sources.some((other) => other.name !== s.name && title(other) === label)
  const choices = data.subscriptions.filter((x) => !x.sources.includes(s.name))
  const edit = () => void action.run(async () => set(await api<Source>('source/' + s.name)))
  return (
    <article className="resource" aria-label={label}>
      <div className="split wrap">
        <Identity
          icon={Server}
          tone="mint"
          title={
            <>
              {label}
              {adapter?.kind === 'url' && (
                <UpstreamLink label={label} name={s.name} kind="source" />
              )}
            </>
          }
          detail={[
            s.preset === 'justmysocks' ? 'JMS' : adapter?.title,
            role && title(role),
            `${s.count} 个节点`,
            duplicate && s.name,
          ]
            .filter(Boolean)
            .join(' · ')}
        />
        <div className="actions">
          {s.saved > 0 && <small>{timestamp(s.saved)}</small>}
          <StatusBadge s={s} />
        </div>
      </div>
      {!compact && (
        <div className="usage">
          <small>{deps.length ? `${deps.length} 份订阅在用` : '未加入订阅'}</small>
          {deps.map((d) => (
            <button
              type="button"
              className="text"
              key={d.name}
              onClick={() => panel.openSubscription(d.name)}
            >
              {title(d)}
            </button>
          ))}
          <button className="text" type="button" onClick={() => select(true)}>
            加入订阅
          </button>
        </div>
      )}
      {s.failure && <Notice>{s.failure}</Notice>}
      <div className="actions">
        <NodeButton item={s} kind="providers" />
        <button type="button" className="btn" disabled={action.busy} onClick={edit}>
          编辑来源
        </button>
        {!local && <Refresh panel={panel} name={s.name} kind="providers" />}
        {!compact && (
          <>
            <ShareButton panel={panel} kind="providers" name={s.name} label={label} />
            <ProviderDownload item={s} />
            <button className="text bad" type="button" onClick={() => remove(true)}>
              删除来源
            </button>
          </>
        )}
      </div>
      {action.failure}
      {draft && (
        <Edit
          panel={panel}
          heading={'编辑来源 · ' + label}
          close={() => set(undefined)}
          label={trialLabel(draft)}
          change={() => ({ source: draft })}
          wide
        >
          <SourceFields panel={panel} source={draft} set={set} />
          {!!deps.length && <small>影响订阅 · {deps.map(title).join('、')}</small>}
        </Edit>
      )}
      {del && deps.length > 0 && (
        <Dialog title={'无法删除 · ' + label} close={() => remove(false)}>
          <div className="stack">
            <p>请先在以下订阅中移除或替换此来源。</p>
            {deps.map((d) => (
              <button
                key={d.name}
                className="btn"
                onClick={() => {
                  remove(false)
                  compose(d)
                }}
              >
                编辑订阅 · {title(d)}
              </button>
            ))}
          </div>
        </Dialog>
      )}
      {del && !deps.length && (
        <Edit
          panel={panel}
          heading="删除来源"
          close={() => remove(false)}
          change={() => ({ removeSource: s.name })}
        >
          <Notice>将删除「{label}」及其分享链接。</Notice>
        </Edit>
      )}
      {attach && (
        <Dialog title={label + ' · 加入订阅'} close={() => select(false)}>
          <div className="stack">
            <button
              className="primary"
              onClick={() => {
                select(false)
                compose({
                  name: '',
                  title: label,
                  sources: [s.name],
                  policy: data.policies[0]?.name ?? '',
                })
              }}
            >
              创建新订阅
            </button>
            {choices.map((d) => (
              <button
                key={d.name}
                className="choice"
                onClick={() => {
                  select(false)
                  compose({ ...d, sources: [...d.sources, s.name] })
                }}
              >
                {title(d)}
                <small>{d.name}</small>
              </button>
            ))}
          </div>
        </Dialog>
      )}
      {sub && <Editor panel={panel} sub={sub} close={() => compose(undefined)} />}
    </article>
  )
}
