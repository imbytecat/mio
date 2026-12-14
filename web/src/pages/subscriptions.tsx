import { ChevronDown, Download, Layers, Plus, Server } from 'lucide-react'
import { useState } from 'react'

import { title, type Panel, type Subscription } from '../api.ts'
import { Devices } from '../components/devices.tsx'
import { Edit } from '../components/edit.tsx'
import { StatusBadge } from '../components/source-status.tsx'
import { Editor } from '../components/subscription-editor.tsx'
import { Badge, Dialog, Header, Identity, Notice, Section } from '../components/ui.tsx'
import { QuickStart, Workflow } from '../components/workflow.tsx'
import { navigate } from '../navigation.tsx'

export function Subscriptions({
  panel,
  selected,
  choose,
}: {
  panel: Panel
  selected: string
  choose: (s: string) => void
}) {
  const { data } = panel
  const [edit, set] = useState<Subscription>()
  const [switching, toggle] = useState(false)
  const [remove, del] = useState('')
  const sub = data.subscriptions.find((s) => s.name === selected) ?? data.subscriptions[0]
  const create = () => set({ name: '', policy: data.policies[0]?.name ?? '', sources: [] })
  const sources = sub?.sources.flatMap((n) => data.sources.filter((s) => s.name === n)) ?? []
  const count = sources.reduce((a, s) => a + s.count, 0)
  const failures = sources.filter((s) => s.failure)
  const pulled = data.links.filter((l) => l.kind === 'subscriptions' && l.name === sub?.name)
  return (
    <>
      <Header
        title="订阅"
        caption={'配置版本 ' + data.version + ' · ' + data.subscriptions.length + ' 份订阅'}
      >
        {sub && (
          <button className="btn" onClick={create}>
            <Plus size={16} />
            创建订阅
          </button>
        )}
      </Header>
      {!sub ? (
        <QuickStart panel={panel} advanced={create} />
      ) : (
        <>
          <div className="hero">
            <h2>
              <button onClick={() => toggle(true)}>
                <span>{title(sub)}</span>
                <ChevronDown size={18} />
              </button>
              <Badge warn={!count || !!failures.length}>
                {!count ? '暂无节点' : failures.length ? '部分异常' : '可用'}
              </Badge>
            </h2>
            <p>
              {count} 个节点 · {sources.length} 个来源 · {sub.name}
            </p>
            <div className="actions">
              <button className="primary" onClick={() => set(sub)}>
                修改订阅
              </button>
              <a className="btn" href={'/subscriptions/' + sub.name + '?dl=1'}>
                <Download size={15} />
                下载配置
              </a>
            </div>
          </div>
          {!!failures.length && (
            <Notice>
              {failures.map(title).join('、')} 更新失败。
              {count ? '仍可下载现有节点。' : '请先检查来源。'}
              <button onClick={() => navigate('sources')}>处理异常</button>
            </Notice>
          )}
          <Workflow panel={panel} sub={sub} edit={() => set(sub)} links={pulled.length} />
          <div id="share">
            <Devices
              key={sub.name}
              panel={panel}
              name={sub.name}
              kind="subscriptions"
              heading="分享链接"
            />
          </div>
          {pulled.length > 0 && (
            <p className="inset">
              {pulled.filter((l) => l.version === data.version).length} / {pulled.length}{' '}
              台已拉取当前版本。请在客户端更新订阅以应用修改。
            </p>
          )}
          <Section
            title="使用的来源"
            count={sources.length}
            actions={
              <button className="text" onClick={() => navigate('sources')}>
                管理来源
              </button>
            }
          >
            <div className="table">
              {sources.map((s) => (
                <div className="row source" key={s.name}>
                  <Identity
                    icon={Server}
                    title={title(s)}
                    tone="mint"
                    detail={s.count + ' 个节点 · ' + s.name}
                  />
                  <span className="metric">{data.roles.find((r) => r.name === s.role)?.title}</span>
                  <StatusBadge s={s} />
                </div>
              ))}
            </div>
          </Section>
        </>
      )}
      {switching && (
        <Dialog title="切换订阅" close={() => toggle(false)}>
          <div className="choices">
            {data.subscriptions.map((s) => (
              <button
                key={s.name}
                className="choice"
                aria-pressed={s.name === sub?.name}
                onClick={() => {
                  choose(s.name)
                  toggle(false)
                }}
              >
                <Identity
                  icon={Layers}
                  title={title(s)}
                  detail={s.sources.length + ' 个来源 · ' + s.name}
                />
              </button>
            ))}
          </div>
        </Dialog>
      )}
      {edit && (
        <Editor
          panel={panel}
          sub={edit}
          close={() => set(undefined)}
          remove={() => {
            del(edit.name)
            set(undefined)
          }}
        />
      )}
      {remove && (
        <Edit
          panel={panel}
          heading="删除订阅"
          close={() => del('')}
          change={() => ({ removeSubscription: remove })}
        >
          <Notice>将删除 {remove} 和所有关联设备链接，保留节点来源。</Notice>
        </Edit>
      )}
    </>
  )
}
