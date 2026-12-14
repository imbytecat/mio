import { Dialog as BaseDialog } from '@base-ui/react/dialog'
import { TriangleAlert, X, type LucideIcon } from 'lucide-react'
import { useRef, useState, type ReactNode } from 'react'

import logo from '../assets/mio.svg'

export function Brand() {
  return (
    <div className="brand">
      <img alt="" width={35} height={35} src={logo} />
      Mio
    </div>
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
    <div className="bar page">
      <div>
        <h1>{title}</h1>
        {caption && <p>{caption}</p>}
      </div>
      {children}
    </div>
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
      <div className="bar">
        <div className="flex">
          <h2>{title}</h2>
          {count !== undefined && <span className="chip">{count}</span>}
        </div>
        {actions}
      </div>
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
  icon: LucideIcon
  title: ReactNode
  detail?: ReactNode
  tone?: 'mint' | 'blue' | 'sand' | ''
}) {
  return (
    <span className="identity">
      <span className={'tile ' + tone}>
        <Icon size={21} />
      </span>
      <span>
        <b>{title}</b>
        {detail && <small>{detail}</small>}
      </span>
    </span>
  )
}

export function Badge({ warn, children }: { warn?: boolean; children: ReactNode }) {
  return (
    <span className={warn ? 'status warn' : 'status'}>
      <i className="dot" />
      {children}
    </span>
  )
}

export function Notice({ children }: { children: ReactNode }) {
  return (
    <div className="notice" role="alert">
      <TriangleAlert size={17} />
      <div>{children}</div>
    </div>
  )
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
  const ref = useRef<HTMLDivElement>(null)
  return (
    <BaseDialog.Root
      open
      onOpenChange={(open) => {
        if (!open && !locked) close()
      }}
    >
      <BaseDialog.Portal>
        <BaseDialog.Backdrop className="backdrop" />
        <BaseDialog.Popup
          ref={ref}
          className={wide ? 'modal wide' : 'modal'}
          initialFocus={() =>
            ref.current?.querySelector<HTMLElement>('[data-focus]') ?? ref.current
          }
        >
          <div className="bar modal-header">
            <BaseDialog.Title>{title}</BaseDialog.Title>
            <BaseDialog.Close className="icon" aria-label="关闭" disabled={locked}>
              <X size={18} />
            </BaseDialog.Close>
          </div>
          {children}
        </BaseDialog.Popup>
      </BaseDialog.Portal>
    </BaseDialog.Root>
  )
}

export function reason(error: unknown) {
  return error instanceof Error ? error.message : '操作失败，请稍后再试。'
}

// Keep the form and its draft mounted while a slow trial or save is in progress.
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
  return { busy, run, clear: () => setError(''), failure: error ? <Notice>{error}</Notice> : null }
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
    <div className="actions end">
      {back && (
        <button type="button" className="btn" onClick={back} disabled={busy}>
          {cancel}
        </button>
      )}
      <button type="submit" className={danger ? 'danger' : 'primary'} disabled={busy}>
        {busy ? '处理中…' : label}
      </button>
    </div>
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
