import { useRef, useState, type ReactNode } from 'react'

import { api, type Change, type Panel, type Preview } from '../api.ts'
import { NodeList } from './node-list.tsx'
import { Dialog, Notice, Submit, useAction } from './ui.tsx'

export function Summary({ preview: p }: { preview: Preview }) {
  return (
    <div className="stack">
      <h3>{p.note}</h3>
      {p.inspection && <NodeList data={p.inspection} />}
      {p.ruleCount !== undefined && <b>已读取 {p.ruleCount} 条有效规则</b>}
      {p.effects.length > 0 && (
        <div className="table">
          {p.effects.map((e) => (
            <div className="row" key={e.host}>
              <b>{e.host}</b>
              <span>
                {e.before || '兜底'} → {e.after || '兜底'}
              </span>
            </div>
          ))}
        </div>
      )}
      {p.warnings.map((w) => (
        <Notice key={w}>{w}</Notice>
      ))}
      {p.checked > 0 && <small>Mihomo 已校验 {p.checked} 份配置</small>}
    </div>
  )
}

export function Edit({
  panel,
  heading,
  close,
  change,
  children,
  label = '预览改动',
  wide = false,
  inline = false,
}: {
  panel: Panel
  heading: string
  close: () => void
  change: () => Change
  children: ReactNode
  label?: string
  wide?: boolean
  inline?: boolean
}) {
  const [result, setResult] = useState<{ preview: Preview; draft: Change }>()
  const [base, setBase] = useState(panel.data.version)
  const { busy, run, failure, clear } = useAction()
  const form = useRef<HTMLFormElement>(null)
  function back() {
    setResult(undefined)
    clear()
  }
  const content = (
    <form
      ref={form}
      className="stack"
      onSubmit={(event) => {
        event.preventDefault()
        void run(async () => {
          if (result) {
            const version = await api<number>('apply', { key: result.preview.key })
            close()
            await panel.saved(result.draft, version, result.preview)
          } else {
            const draft = change()
            const preview = await api<Preview>('preview', { base, ...draft })
            setResult({ preview, draft })
            const dialog = form.current?.closest('[role=dialog]')
            if (dialog) dialog.scrollTo(0, 0)
            else form.current?.scrollIntoView({ block: 'start' })
          }
        })
      }}
    >
      <fieldset disabled={busy || !!result} hidden={!!result}>
        <div className="stack">{children}</div>
      </fieldset>
      {result && <Summary preview={result.preview} />}
      {failure}
      {failure && (
        <button
          type="button"
          className="text"
          onClick={() =>
            void run(async () => {
              setBase((await panel.reload()).version)
              back()
            })
          }
        >
          保留输入，重新读取当前版本
        </button>
      )}
      <Submit
        busy={busy}
        label={result ? '确认保存' : label}
        {...(result ? { back } : inline ? {} : { back: close })}
        cancel={result ? '返回修改' : '取消'}
      />
    </form>
  )
  if (inline) return content
  return (
    <Dialog
      title={result ? (result.preview.inspection ? '检查节点并确认保存' : '确认改动') : heading}
      close={close}
      locked={busy}
      wide={wide || !!result?.preview.inspection}
    >
      {content}
    </Dialog>
  )
}
