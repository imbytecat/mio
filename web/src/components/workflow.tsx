import { ArrowRight, ChevronRight, FileUp, Layers, Link2, Route, Server } from 'lucide-react'
import { useState } from 'react'

import { type Panel, type Subscription, title } from '../api.ts'
import { navigate } from '../navigation.tsx'
import { Edit } from './edit.tsx'
import { useAction } from './ui.tsx'

export function QuickStart({ panel, advanced }: { panel: Panel; advanced: () => void }) {
  const [input, setInput] = useState('')
  const [name, setName] = useState('我的订阅')
  const [device, setDevice] = useState('我的设备')
  const text = input.trim()
  const remote = /^https?:\/\/\S+$/i.test(text)
  const { data } = panel
  const action = useAction()
  const policy = data.policies[0]
  const role = data.roles[0]
  return (
    <>
      <div className="hero welcome">
        <h2>生成第一份 Mihomo 订阅</h2>
        <p>粘贴来源，检查节点，再把专属链接导入客户端。</p>
        <button className="btn" onClick={advanced}>
          {data.sources.length ? '使用已有来源' : '手动选择来源和策略'}
          <ChevronRight size={16} />
        </button>
      </div>
      <section className="first-run">
        <Edit
          inline
          panel={panel}
          heading="快速创建"
          label="试读并预览"
          close={() => setInput('')}
          change={() => {
            if (!text) throw new Error('请先粘贴订阅地址或节点内容。')
            if (!role || !policy) throw new Error('请先在设置中配置角色和策略。')
            if (!name.trim() || !device.trim()) throw new Error('请填写订阅名称和设备备注。')
            return {
              source: {
                name: '',
                title: name.trim(),
                role: role.name,
                adapter: remote ? 'clash' : 'nodes',
                params: remote ? { url: text } : { text },
              },
              subscription: { name: '', title: name.trim(), policy: policy.name, sources: [] },
              device: device.trim(),
            }
          }}
        >
          <div className="split">
            <h2>添加来源</h2>
            <label className="btn file">
              <FileUp size={15} />
              选择文件
              <input
                type="file"
                accept=".yaml,.yml,.txt"
                onChange={(e) => {
                  const file = e.target.files?.[0]
                  if (file) void action.run(async () => setInput(await file.text()))
                  e.target.value = ''
                }}
              />
            </label>
          </div>
          <textarea
            required
            aria-label="订阅地址或节点"
            rows={5}
            autoComplete="off"
            spellCheck={false}
            className="input-code"
            value={input}
            onChange={(e) => setInput(e.target.value)}
            placeholder="粘贴一个订阅地址，或输入分享链接、Clash YAML、Base64 内容"
          />
          {action.failure}
          <small>
            {text
              ? remote
                ? '已识别为订阅地址，试读时由你的服务器下载。'
                : '按本地节点解析，分享链接请每行一条。'
              : '内容只提交给当前实例。确认保存前不会写入数据库。'}
          </small>
          <div className="columns">
            <label className="field">
              订阅名称
              <input required value={name} onChange={(e) => setName(e.target.value)} />
            </label>
            <label className="field">
              设备或朋友备注
              <input required value={device} onChange={(e) => setDevice(e.target.value)} />
            </label>
          </div>
          <small>
            采用{policy && title(policy)}策略，
            {data.refresh.localRulesOnly ? '仅用本地规则' : '已启用远程规则'}。保存后可随时调整。
          </small>
        </Edit>
      </section>
    </>
  )
}

export function Workflow({
  panel,
  sub,
  edit,
  links,
}: {
  panel: Panel
  sub: Subscription
  edit: () => void
  links: number
}) {
  const { data } = panel
  const policy = data.policies.find((p) => p.name === sub.policy)
  const unavailable = data.sources.filter(
    (s) => sub.sources.includes(s.name) && (s.failure || !s.count),
  ).length
  const rules = data.refresh.localRulesOnly
    ? data.sets.filter((set) => set.rules).length
    : data.sets.length
  const steps = [
    {
      icon: Server,
      label: '来源',
      detail: unavailable ? `${unavailable} 份待处理` : `${sub.sources.length} 份来源`,
      warning: !!unavailable,
      open: () => navigate('sources'),
    },
    { icon: Layers, label: '策略', detail: policy ? title(policy) : sub.policy, open: edit },
    { icon: Route, label: '分流', detail: `${rules} 个规则集`, open: () => navigate('routing') },
    {
      icon: Link2,
      label: '分享',
      detail: `${links} 条链接`,
      open: () => {
        const section = document.getElementById('share')
        section?.scrollIntoView({ block: 'center' })
        section?.querySelector('button')?.focus({ preventScroll: true })
      },
    },
  ]
  return (
    <ol className="workflow" aria-label="订阅生成流程">
      {steps.map(({ icon: Icon, label, detail, warning, open }, i) => (
        <li key={label}>
          <button onClick={open}>
            <Icon size={19} />
            <span>
              <b>{label}</b>
              <small className={warning ? 'warn' : ''}>{detail}</small>
            </span>
          </button>
          {i < steps.length - 1 && <ArrowRight aria-hidden size={15} />}
        </li>
      ))}
    </ol>
  )
}
