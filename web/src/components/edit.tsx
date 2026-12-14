import { useRef, useState, type ReactNode } from 'react'

import { api, VersionConflict, type Change, type Panel, type Preview } from '../api.ts'
import { NodeList, ConfigButton } from './node-list.tsx'
import { Dialog, Notice, Submit, useAction } from './ui.tsx'

export function Summary({ preview: p }: { preview: Preview }) {
  return (
    <div className="stack">
      <h3>{p.note}</h3>
      {p.subscriptionId && (
        <div className="actions">
          <ConfigButton sub={{ name: p.subscriptionId, title: '待生成的配置' }} draftKey={p.key} />
        </div>
      )}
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
  preserveNew = false,
}: {
  panel: Panel
  heading: string
  close: () => void
  change: () => Change
  children: ReactNode
  label?: string
  wide?: boolean
  preserveNew?: boolean
}) {
  const [result, setResult] = useState<{ preview: Preview; draft: Change }>()
  const [base, setBase] = useState(panel.data.version)
  const [stale, setStale] = useState(false)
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
          if (stale) {
            setBase((await panel.reload()).version)
            setStale(false)
            back()
            if (!preserveNew) close()
            return
          }
          try {
            if (result) {
              const version = await api<number>('apply', { key: result.preview.key })
              close()
              await panel.saved(result.draft, version, result.preview)
            } else {
              const draft = change()
              const preview = await api<Preview>('preview', { base, ...draft })
              setResult({ preview, draft })
              form.current?.closest('[role=dialog]')?.scrollTo(0, 0)
            }
          } catch (error) {
            if (error instanceof VersionConflict) setStale(true)
            throw error
          }
        })
      }}
    >
      <fieldset disabled={busy || !!result || stale} hidden={!!result}>
        <div className="stack">{children}</div>
      </fieldset>
      {result && <Summary preview={result.preview} />}
      {failure}
      <Submit
        busy={busy}
        label={stale ? (preserveNew ? '保留输入并刷新' : '重新加载') : result ? '确认保存' : label}
        {...(stale ? {} : result ? { back } : { back: close })}
        cancel={result ? '返回修改' : '取消'}
      />
    </form>
  )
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
