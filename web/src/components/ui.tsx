import { Alert, Avatar, Badge as AntBadge, Button, Flex, Modal, Tag, Typography } from 'antd'
import { useRef, useState, type ElementType, type ReactNode } from 'react'

import logo from '../assets/mio.svg'

export function Brand() {
  return (
    <Flex className="brand" align="center" gap={10}>
      <img alt="" width={33} height={33} src={logo} />
      Mio
    </Flex>
  )
}

export function Header({
  title,
  caption,
  children,
}: {
  title: string
  caption?: ReactNode
  children?: ReactNode
}) {
  return (
    <Flex className="page" align="center" wrap gap={16} justify="space-between">
      <div>
        <Typography.Title level={1}>{title}</Typography.Title>
        {caption && <Typography.Text type="secondary">{caption}</Typography.Text>}
      </div>
      {children}
    </Flex>
  )
}

export function Section({
  title,
  count,
  actions,
  children,
}: {
  title: string
  count?: number
  actions?: ReactNode
  children: ReactNode
}) {
  return (
    <section className="section">
      <Flex className="section-header" justify="space-between" align="center" wrap gap={10}>
        <Flex align="center" gap={9}>
          <Typography.Title level={2}>{title}</Typography.Title>
          {count !== undefined && <Tag variant="filled">{count}</Tag>}
        </Flex>
        {actions}
      </Flex>
      {children}
    </section>
  )
}

export function Identity({
  icon: Icon,
  title,
  detail,
  tone = '',
}: {
  icon: ElementType
  title: ReactNode
  detail?: ReactNode
  tone?: 'mint' | 'blue' | 'sand' | ''
}) {
  return (
    <span className="identity">
      <Avatar className={'tile ' + tone} shape="square" size={36} icon={<Icon />} />
      <span className="identity-text">
        <strong>{title}</strong>
        {detail && <small>{detail}</small>}
      </span>
    </span>
  )
}

export function Badge({ warn, children }: { warn?: boolean; children: ReactNode }) {
  return <AntBadge className="status" status={warn ? 'warning' : 'success'} text={children} />
}

export function Notice({ children }: { children: ReactNode }) {
  return <Alert type="warning" showIcon title={children} />
}

export function Dialog({
  title,
  close,
  children,
  locked = false,
  wide = false,
}: {
  title: string
  close: () => void
  children: ReactNode
  locked?: boolean
  wide?: boolean
}) {
  const content = useRef<HTMLDivElement>(null)
  return (
    <Modal
      open
      title={title}
      onCancel={close}
      footer={null}
      centered
      className={'modal' + (wide ? ' wide' : '')}
      width={wide ? 820 : 500}
      scrollLock={false}
      mask={{ closable: false }}
      closable={!locked}
      keyboard={!locked}
      afterOpenChange={(open) => {
        if (open) content.current?.querySelector<HTMLElement>('[data-focus]')?.focus()
      }}
    >
      <div ref={content} className="modal-content">
        {children}
      </div>
    </Modal>
  )
}

export function reason(error: unknown) {
  return error instanceof Error ? error.message : '操作失败，请稍后再试。'
}

export function useAction() {
  const pending = useRef(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function run(task: () => Promise<void>) {
    if (pending.current) return
    pending.current = true
    setBusy(true)
    setError('')
    try {
      await task()
    } catch (err) {
      setError(reason(err))
    } finally {
      pending.current = false
      setBusy(false)
    }
  }
  return {
    busy,
    run,
    clear: () => setError(''),
    failure: error ? <Alert type="error" showIcon title={error} /> : null,
  }
}

export function Submit({
  busy,
  label,
  back,
  cancel = '取消',
  danger = false,
}: {
  busy: boolean
  label: string
  back?: () => void
  cancel?: string
  danger?: boolean
}) {
  return (
    <Flex justify="end" align="center" gap={10} className="submit-actions">
      {back && (
        <Button onClick={back} disabled={busy}>
          {cancel}
        </Button>
      )}
      <Button htmlType="submit" type="primary" loading={busy} danger={danger}>
        {label}
      </Button>
    </Flex>
  )
}

export function timestamp(seconds: number) {
  return new Date(seconds * 1000).toLocaleString('zh-CN', {
    month: 'numeric',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
}
