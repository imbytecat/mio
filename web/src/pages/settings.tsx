import { History, LogOut, SlidersHorizontal } from 'lucide-react'
import { useState } from 'react'

import { api, type Panel } from '../api.ts'
import { Bots } from '../components/bots.tsx'
import { Edit } from '../components/edit.tsx'
import { Security } from '../components/security.tsx'
import { Header, Identity, Notice, Section, useAction } from '../components/ui.tsx'

function RefreshSettings({ panel }: { panel: Panel }) {
  const [draft, setDraft] = useState<typeof panel.data.refresh>()
  const { refresh } = panel.data
  return (
    <>
      <div className="row">
        <Identity
          icon={History}
          title={refresh.localRulesOnly ? '只使用本地规则' : '本地与远程规则'}
          detail={
            '节点 ' +
            refresh.nodes +
            ' 分钟' +
            (refresh.localRulesOnly ? '' : ' · 规则 ' + refresh.rules + ' 分钟')
          }
        />
        <button className="btn" onClick={() => setDraft(refresh)}>
          调整刷新设置
        </button>
      </div>
      {draft && (
        <Edit
          panel={panel}
          heading="规则与刷新"
          close={() => setDraft(undefined)}
          change={() => ({ refresh: draft })}
        >
          <label className="flex">
            <input
              type="checkbox"
              checked={!draft.localRulesOnly}
              onChange={(e) => setDraft({ ...draft, localRulesOnly: !e.target.checked })}
            />
            启用远程规则列表
          </label>
          <small>
            启用后，手动刷新或下载订阅时会从第三方获取规则。打开面板和查询域名不会触发请求。
          </small>
          <label className="field">
            来源刷新间隔（分钟）
            <input
              type="number"
              min={1}
              max={10080}
              required
              defaultValue={draft.nodes}
              onChange={(e) => setDraft({ ...draft, nodes: e.target.valueAsNumber })}
            />
          </label>
          {!draft.localRulesOnly && (
            <label className="field">
              规则刷新间隔（分钟）
              <input
                type="number"
                min={1}
                max={10080}
                required
                defaultValue={draft.rules}
                onChange={(e) => setDraft({ ...draft, rules: e.target.valueAsNumber })}
              />
            </label>
          )}
        </Edit>
      )}
    </>
  )
}

export function Settings({ panel }: { panel: Panel }) {
  const [content, set] = useState<string>()
  const action = useAction()
  const { data } = panel
  return (
    <>
      <Header title="设置">
        <button
          className="btn"
          onClick={() =>
            void action.run(async () => {
              await api('session', undefined, 'DELETE')
              window.dispatchEvent(new CustomEvent('logout', { detail: '已退出登录。' }))
            })
          }
        >
          <LogOut size={16} />
          退出登录
        </button>
      </Header>
      {action.failure}
      <div className="table">
        <div className="row">
          <Identity
            icon={SlidersHorizontal}
            title="配置校验"
            detail={
              data.kernel ? 'Mihomo ' + data.kernel : '仅结构检查，启动时指定 -mihomo 启用完整校验'
            }
          />
        </div>
        <RefreshSettings panel={panel} />
      </div>
      <Security />
      <Bots />
      <Section title="配置文档">
        <div className="stack">
          <p>
            在 YAML 中管理规则集、代理组、策略、DNS
            和刷新间隔。保存后立即生效，下一次下载使用新配置。
          </p>
          <Notice>配置包含来源地址和凭据，请妥善保管。导出不含设备链接、快照或版本历史。</Notice>
          <div className="actions">
            <button
              className="primary"
              onClick={() => void action.run(async () => set(await api<string>('document')))}
            >
              编辑配置
            </button>
            <button
              className="btn"
              onClick={() =>
                void action.run(async () => {
                  const text = await api<string>('document')
                  const url = URL.createObjectURL(new Blob([text], { type: 'application/yaml' }))
                  const a = document.createElement('a')
                  a.href = url
                  a.download = 'mio-' + data.version + '.private.yaml'
                  a.click()
                  setTimeout(() => URL.revokeObjectURL(url), 1000)
                })
              }
            >
              导出 YAML
            </button>
            <label className="btn file">
              导入 YAML
              <input
                type="file"
                accept=".yaml,.yml"
                onChange={(e) => {
                  const file = e.target.files?.[0]
                  if (file) void action.run(async () => set(await file.text()))
                  e.target.value = ''
                }}
              />
            </label>
          </div>
        </div>
      </Section>
      {content !== undefined && (
        <Edit
          wide
          panel={panel}
          heading="编辑配置文档"
          close={() => set(undefined)}
          change={() => ({ document: content })}
        >
          <Notice>此处包含凭据。保存将替换整份配置，远程来源需单独刷新。</Notice>
          <textarea
            aria-label="配置文档"
            required
            className="input-code"
            spellCheck={false}
            rows={19}
            value={content}
            onChange={(e) => set(e.target.value)}
          />
        </Edit>
      )}
    </>
  )
}
