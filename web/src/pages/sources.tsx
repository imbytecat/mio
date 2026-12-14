import { ChevronRight, Plus, RefreshCw, Server, FileText } from 'lucide-react'
import { useState } from 'react'

import { api, title, type Source, type Panel } from '../api.ts'
import { ShareButton } from '../components/devices.tsx'
import { Edit } from '../components/edit.tsx'
import { fresh, SourceFields } from '../components/source-fields.tsx'
import { StatusBadge } from '../components/source-status.tsx'
import { Header, Identity, Notice, Section, timestamp, useAction } from '../components/ui.tsx'
import { navigate } from '../navigation.tsx'

function Refresh({ panel, name = '' }: { panel: Panel; name?: string }) {
  const failure = [...panel.data.rules, ...panel.data.sources].find((x) => x.name === name)?.failure
  const action = useAction()
  return (
    <div>
      {action.failure}
      <button
        className="btn"
        disabled={action.busy}
        onClick={() =>
          void action.run(async () => {
            await api('refresh', { name })
            await panel.reload()
          })
        }
      >
        <RefreshCw size={15} />
        {action.busy ? '更新中…' : name ? (failure ? '重试' : '刷新') : '全部更新'}
      </button>
    </div>
  )
}
export function Sources({ panel }: { panel: Panel }) {
  const { data } = panel
  const [source, set] = useState<Source>()
  const [editing, setEditing] = useState(false)
  const [remove, setRemove] = useState('')
  const action = useAction()
  const close = () => set(undefined)
  return (
    <>
      <Header title="来源" caption="修改地址后先试读，再决定是否保存。">
        <button
          className="primary"
          onClick={() => {
            setEditing(false)
            set(fresh(panel))
          }}
        >
          <Plus size={16} />
          添加来源
        </button>
      </Header>
      {action.failure}
      <Section title="节点来源" count={data.sources.length} actions={<Refresh panel={panel} />}>
        <div className="table">
          {!data.sources.length && (
            <div className="blank">还没有来源。可以添加订阅地址或直接粘贴节点。</div>
          )}
          {data.sources.map((s) => {
            const deps = data.subscriptions.filter((sub) => sub.sources.includes(s.name)).map(title)
            return (
              <div key={s.name} className="entry">
                <button
                  className="row source"
                  disabled={action.busy}
                  onClick={() =>
                    void action.run(async () => {
                      const full = await api<Source>('source/' + s.name)
                      setEditing(true)
                      set(full)
                    })
                  }
                >
                  <Identity
                    icon={Server}
                    tone="mint"
                    title={title(s)}
                    detail={
                      s.count + ' 个节点 · ' + (deps.join('、') || '暂未使用') + ' · ' + s.name
                    }
                  />
                  <span className="metric">
                    {s.saved
                      ? timestamp(s.saved)
                      : data.adapters.find((a) => a.name === s.adapter)?.title}
                  </span>
                  <StatusBadge s={s} />
                  <ChevronRight className="caret" size={17} />
                </button>
                <div className="split under">
                  <small>
                    {s.failure ||
                      (s.saved
                        ? '上次更新 · ' + timestamp(s.saved)
                        : s.adapter === 'nodes'
                          ? '本地节点'
                          : '暂无快照')}
                  </small>
                  <div className="actions">
                    {s.adapter !== 'nodes' && <Refresh panel={panel} name={s.name} />}
                    <ShareButton panel={panel} name={s.name} label={title(s)} kind="providers" />
                  </div>
                </div>
              </div>
            )
          })}
        </div>
      </Section>
      {data.refresh.localRulesOnly ? (
        <Section title="远程规则">
          <p>
            仅使用本地规则。
            <button className="text" onClick={() => navigate('settings')}>
              前往设置启用远程规则
            </button>
          </p>
        </Section>
      ) : (
        <Section title="远程规则" count={data.rules.length}>
          <details className="table">
            <summary className="row">
              <Identity
                icon={FileText}
                title="查看规则快照"
                detail={
                  data.rules.filter((s) => s.failure).length +
                  ' 份失败 · ' +
                  data.rules.filter((s) => !s.saved).length +
                  ' 份待更新'
                }
              />
              <ChevronRight size={17} />
            </summary>
            {data.rules.map((r) => (
              <div className="row" key={r.name}>
                <Identity
                  icon={FileText}
                  title={title(r)}
                  detail={r.failure || r.count + ' 条规则'}
                />
                <StatusBadge s={r} />
                <Refresh panel={panel} name={r.name} />
              </div>
            ))}
          </details>
        </Section>
      )}
      {source && (
        <Edit
          panel={panel}
          heading={editing ? '修改来源' : '添加来源'}
          close={close}
          change={() => ({ source })}
          label="试读并预览"
        >
          <SourceFields source={source} set={set} panel={panel} editing={editing} />
          {editing && (
            <button
              type="button"
              className="text bad"
              onClick={() => {
                setRemove(source.name)
                close()
              }}
            >
              删除来源
            </button>
          )}
        </Edit>
      )}
      {remove && (
        <Edit
          panel={panel}
          heading="删除来源"
          close={() => setRemove('')}
          change={() => ({ removeSource: remove })}
        >
          <Notice>将删除 {remove} 和它的快照、链接。请先从关联订阅中移除。</Notice>
        </Edit>
      )}
    </>
  )
}
