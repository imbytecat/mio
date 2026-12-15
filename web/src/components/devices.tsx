import {
  CopyOutlined,
  DeleteOutlined,
  DownloadOutlined,
  MobileOutlined,
  PlusOutlined,
  UploadOutlined,
} from '@ant-design/icons'
import { App, Badge, Button, Empty, Input, Space, Tag } from 'antd'
import { useState } from 'react'

import { api, type Device, type Panel } from '../api.ts'
import { Dialog, Identity, Notice, Section, Submit, timestamp, useAction } from './ui.tsx'

import '../styles/sources.css'

const descriptions = {
  subscriptions: '完整订阅 · 含节点凭据，仅分享给可信的人。',
  providers: '仅分享节点，包含连接凭据。',
  rules: '仅分享匹配条件 · Classical YAML',
  templates: '分流模板 · 不含节点和个人规则',
}

export function ShareButton({
  panel,
  kind,
  name,
  label,
  compact = false,
}: {
  panel: Panel
  kind: Device['kind']
  name: string
  label: string
  compact?: boolean
}) {
  const [open, setOpen] = useState(false)
  const count = panel.data.links.reduce(
    (n, l) => (l.kind === kind && l.name === name ? n + 1 : n),
    0,
  )
  const text = count ? `分享 · ${count}` : '分享'
  const button = (
    <Button
      type={compact ? 'text' : 'default'}
      title={text}
      aria-label={'分享 ' + label}
      icon={<UploadOutlined />}
      onClick={() => setOpen(true)}
    >
      {!compact && text}
    </Button>
  )
  return (
    <>
      {compact && count && kind === 'providers' ? (
        <Badge count={count} size="small" color="blue">
          {button}
        </Badge>
      ) : (
        button
      )}
      {open && (
        <Dialog title={label} close={() => setOpen(false)} wide>
          <div className="stack">
            <p>{descriptions[kind]}</p>
            <Devices panel={panel} kind={kind} name={name} heading="分享链接" />
          </div>
        </Dialog>
      )}
    </>
  )
}

function deviceURL(link: Device) {
  return (
    location.origin + '/' + link.kind + '/' + encodeURIComponent(link.name) + '?token=' + link.token
  )
}
export function LinkBox({ link }: { link: Device }) {
  const [copied, setCopied] = useState(false)
  const url = deviceURL(link)
  const action = useAction()
  return (
    <div className="stack">
      <p>{descriptions[link.kind]}</p>
      <Space.Compact block>
        <Input
          readOnly
          aria-label="专属链接"
          autoComplete="off"
          spellCheck={false}
          value={url}
          onFocus={(e) => e.target.select()}
        />
        <Button
          type="primary"
          icon={<CopyOutlined />}
          loading={action.busy}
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
          {copied ? '已复制' : '复制'}
        </Button>
      </Space.Compact>
      {action.failure}
      {['localhost', '127.0.0.1', '[::1]'].includes(location.hostname) && (
        <small>
          此地址仅限本机使用。分享给其他人时，请从他们能访问的 HTTPS 域名打开面板，再复制链接。
        </small>
      )}
      <div>
        <Button icon={<DownloadOutlined />} href={url + '&dl=1'} download>
          下载 YAML
        </Button>
      </div>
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
  const { message } = App.useApp()
  const [dialog, set] = useState<'add' | 'copy' | 'remove'>()
  const [link, select] = useState<Device>()
  const [label, setLabel] = useState('')
  const action = useAction()
  const links = panel.data.links.filter((l) => l.name === name && l.kind === kind)
  const inactive =
    kind === 'rules' &&
    panel.data.refresh.localRulesOnly &&
    !!panel.data.sets.find((set) => set.name === name)?.format
  function close() {
    set(undefined)
    setLabel('')
    select(undefined)
    action.clear()
  }
  const add = !inactive && (
    <Button
      type="primary"
      icon={<PlusOutlined />}
      disabled={action.busy}
      onClick={() => set('add')}
    >
      创建链接
    </Button>
  )
  return (
    <Section title={heading} count={links.length} actions={add}>
      {inactive && <Notice>请先在分流页启用远程规则。</Notice>}
      {links.length ? (
        <div className="table">
          {links.map((l) => (
            <div className="row device-entry" key={l.id}>
              <Identity
                icon={kind === 'subscriptions' ? MobileOutlined : UploadOutlined}
                tone="blue"
                title={l.label || name}
                detail={l.used ? '最近拉取 · ' + timestamp(l.used) : '尚未拉取'}
              />
              {!!l.version && (
                <Tag color={l.version === panel.data.version ? 'success' : 'warning'}>
                  版本 {l.version} · {l.version === panel.data.version ? '已拉取' : '待更新'}
                </Tag>
              )}
              <div className="actions">
                <Button
                  aria-label="复制链接"
                  icon={<CopyOutlined />}
                  disabled={action.busy}
                  onClick={() =>
                    void action.run(async () => {
                      const item = await api<Device>('links/' + l.id)
                      try {
                        await navigator.clipboard.writeText(deviceURL(item))
                        void message.success('已复制链接')
                      } catch {
                        select(item)
                        set('copy')
                      }
                    })
                  }
                >
                  复制链接
                </Button>
                <Button
                  type="text"
                  danger
                  title="删除链接"
                  icon={<DeleteOutlined />}
                  disabled={action.busy}
                  aria-label={'删除链接 ' + (l.label || l.name)}
                  onClick={() => {
                    select(l)
                    set('remove')
                  }}
                />
              </div>
            </div>
          ))}
        </div>
      ) : (
        !inactive && <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="尚未创建分享链接" />
      )}
      {!dialog && action.failure}
      {dialog === 'add' && (
        <Dialog title="创建分享链接" close={close} locked={action.busy}>
          <form
            className="stack"
            onSubmit={(e) => {
              e.preventDefault()
              e.stopPropagation()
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
            <p>{descriptions[kind]}</p>
            <label className="field">
              备注
              <Input
                required
                data-focus
                disabled={action.busy}
                value={label}
                onChange={(e) => setLabel(e.target.value)}
                placeholder="例如 我的手机或朋友的名字"
              />
            </label>
            {action.failure}
            <Submit busy={action.busy} label="创建链接" back={close} />
          </form>
        </Dialog>
      )}
      {dialog === 'copy' && link && (
        <Dialog title={link.label || name} close={close}>
          <LinkBox link={link} />
          {action.failure}
        </Dialog>
      )}
      {dialog === 'remove' && link && (
        <Dialog title="删除分享链接" close={close} locked={action.busy}>
          <form
            className="stack"
            onSubmit={(e) => {
              e.preventDefault()
              e.stopPropagation()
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
