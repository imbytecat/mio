import { useRef, useState, type ReactNode } from 'react'

import { api, type Change, type Panel, type Preview } from '../api.ts'
import { Dialog, Notice, Submit, useAction } from './ui.tsx'

export function Summary({ preview: p }: { preview: Preview }) {
  return (
    <div className="stack">
      <h3>{p.note}</h3>
      {p.nodes > 0 && (
        <div>
          <b>保留 {p.nodes} 个节点</b>
          <p>
            {p.samples.join(' · ')}
            {p.nodes > p.samples.length ? ' …' : ''}
          </p>
        </div>
      )}
      {p.skipped > 0 && <Notice>有 {p.skipped} 行无法识别，保存时会跳过。</Notice>}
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
      {Object.keys(p.counts).length > 0 && (
        <p>
          保存后各订阅的节点数
          <br />
          {Object.entries(p.counts)
            .map(([name, count]) => name + ' · ' + count)
            .join('　')}
        </p>
      )}
      {p.warnings.map((w) => (
        <Notice key={w}>{w}</Notice>
      ))}
      <small>
        {p.checked
          ? 'Mihomo 已校验 ' + p.checked + ' 份配置'
          : '已通过结构检查，未运行完整内核校验'}
      </small>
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
            form.current?.closest('dialog')?.scrollTo(0, 0)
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
    <Dialog title={result ? '确认改动' : heading} close={close} locked={busy} wide={wide}>
      {content}
    </Dialog>
  )
}
