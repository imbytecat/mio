import { Copy, Plus, Smartphone, Trash2, Link2, Download } from 'lucide-react'
import { useState } from 'react'

import { api, type Device, type Panel } from '../api.ts'
import { Dialog, Identity, Notice, Section, Submit, timestamp, useAction } from './ui.tsx'

const descriptions = {
  subscriptions:
    '在 Mihomo 客户端添加远程订阅，粘贴链接。持有链接的人可以下载含节点凭据的完整配置。',
  providers: '作为 Mihomo 的 proxy-provider 使用。链接包含该来源筛选后的节点和连接凭据。',
  rules: '作为 Mihomo 的 rule-provider 使用，格式为 YAML，行为为 classical。只含匹配条件。',
  templates:
    '在另一台 Mio 的分流页导入下载的模板，再添加自己的来源。模板不含来源、节点、分享链接或个人规则。',
}

export function ShareButton({
  panel,
  kind,
  name,
  label,
}: {
  panel: Panel
  kind: Device['kind']
  name: string
  label: string
}) {
  const [open, setOpen] = useState(false)
  const count = panel.data.links.filter((l) => l.kind === kind && l.name === name).length
  return (
    <>
      <button
        className="btn"
        type="button"
        aria-label={'分享 ' + label}
        onClick={() => setOpen(true)}
      >
        <Link2 size={15} />
        分享{count > 0 && ` · ${count}`}
      </button>
      {open && (
        <Dialog title={label} close={() => setOpen(false)} wide>
          <p className="share-note">{descriptions[kind]}</p>
          <Devices panel={panel} kind={kind} name={name} heading="分享链接" />
        </Dialog>
      )}
    </>
  )
}

export function LinkBox({ link }: { link: Device }) {
  const [copied, setCopied] = useState(false)
  const url =
    location.origin + '/' + link.kind + '/' + encodeURIComponent(link.name) + '?token=' + link.token
  const action = useAction()
  return (
    <div className="stack">
      <p>{descriptions[link.kind]}</p>
      <div className="linkbox">
        <input readOnly aria-label="专属链接" value={url} onFocus={(e) => e.target.select()} />
        <button
          className="primary"
          onClick={() =>
            void action.run(async () => {
              try {
                await navigator.clipboard.writeText(url)
                setCopied(true)
              } catch {
                throw new Error('无法自动复制，请点选左侧链接手动复制。')
              }
            })
          }
        >
          <Copy size={16} />
          {copied ? '已复制' : '复制'}
        </button>
      </div>
      {['localhost', '127.0.0.1', '[::1]'].includes(location.hostname) && (
        <small>
          此地址仅限本机使用。分享给其他人时，请从他们能访问的 HTTPS 域名打开面板，再复制链接。
        </small>
      )}
      <div>
        <a className="btn" href={url + '&dl=1'} download>
          <Download size={15} />
          下载 YAML
        </a>
      </div>
      {action.failure}
    </div>
  )
}
export function Devices({
  panel,
  name,
  kind,
  heading,
}: {
  panel: Panel
  name: string
  kind: Device['kind']
  heading: string
}) {
  const [dialog, set] = useState<'add' | 'copy' | 'remove'>()
  const [link, select] = useState<Device>()
  const [label, setLabel] = useState('')
  const action = useAction()
  const links = panel.data.links.filter((l) => l.name === name && l.kind === kind)
  const devices = kind === 'subscriptions'
  const inactive =
    kind === 'rules' &&
    panel.data.refresh.localRulesOnly &&
    !panel.data.sets.find((set) => set.name === name)?.rules
  function close() {
    set(undefined)
    setLabel('')
    select(undefined)
    action.clear()
  }
  const add = !inactive && (
    <button className="btn" onClick={() => set('add')}>
      <Plus size={15} />
      创建链接
    </button>
  )
  return (
    <Section title={heading} count={links.length} actions={add}>
      {inactive && <Notice>此远程规则已停用。请在设置中启用并刷新后再分享。</Notice>}
      <div className="table">
        {!links.length && !inactive && (
          <div className="blank">为每位朋友或设备创建独立链接，随时可以单独删除。</div>
        )}
        {links.map((l) => (
          <div className="row device" key={l.id}>
            <Identity
              icon={devices ? Smartphone : Link2}
              tone="blue"
              title={l.label || name}
              detail={l.used ? '最近拉取 · ' + timestamp(l.used) : '尚未拉取'}
            />
            <span className="when">
              {!!l.version && (
                <span className={l.version === panel.data.version ? '' : 'warn'}>
                  版本 {l.version} · {l.version === panel.data.version ? '已拉取' : '待更新'}
                </span>
              )}
            </span>
            <button
              aria-label="复制链接"
              className="btn"
              disabled={action.busy}
              onClick={() =>
                void action.run(async () => {
                  select(await api<Device>('links/' + l.id))
                  set('copy')
                })
              }
            >
              <Copy size={15} />
              <span>复制链接</span>
            </button>
            <button
              aria-label={'删除链接 ' + (l.label || l.name)}
              className="icon"
              onClick={() => {
                select(l)
                set('remove')
              }}
            >
              <Trash2 size={16} />
            </button>
          </div>
        ))}
      </div>
      {!dialog && action.failure}
      {dialog === 'add' && (
        <Dialog title="创建分享链接" close={close} locked={action.busy}>
          <p className="share-note">{descriptions[kind]}</p>
          <form
            className="stack"
            onSubmit={(e) => {
              e.preventDefault()
              void action.run(async () => {
                const item = await api<Device>('links', {
                  base: panel.data.version,
                  kind,
                  name,
                  label,
                })
                select(item)
                set('copy')
                await panel.reload()
              })
            }}
          >
            <label className="field">
              备注
              <input
                required
                data-focus
                value={label}
                onChange={(e) => setLabel(e.target.value)}
                placeholder="例如 我的手机或朋友的名字"
              />
            </label>
            {action.failure}
            <Submit busy={action.busy} label="创建链接" />
          </form>
        </Dialog>
      )}
      {dialog === 'copy' && link && (
        <Dialog title={link.label || name} close={close}>
          <LinkBox link={link} />
        </Dialog>
      )}
      {dialog === 'remove' && link && (
        <Dialog title="删除分享链接" close={close} locked={action.busy}>
          <form
            className="stack"
            onSubmit={(e) => {
              e.preventDefault()
              void action.run(async () => {
                await api('links/' + link.id, undefined, 'DELETE')
                close()
                await panel.reload()
              })
            }}
          >
            <Notice>
              「{link.label || link.name}」的链接将立即失效。其他人的链接和已经下载的内容不受影响。
            </Notice>
            {action.failure}
            <Submit busy={action.busy} label="确认删除" danger back={close} />
          </form>
        </Dialog>
      )}
    </Section>
  )
}
