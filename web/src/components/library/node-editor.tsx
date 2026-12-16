import { useQuery } from '@tanstack/react-query'
import { ArrowRightIcon, ExternalLinkIcon } from 'lucide-react'
import { useEffect, useEffectEvent, useMemo, useRef, useState, type ReactNode } from 'react'

import { CodeEditor } from '@/components/code-editor'
import {
  address,
  looksLikeSubscription,
  typeLabel,
  useDebounced,
} from '@/components/proxies/helpers'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/input'
import { Mono, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import type { Skipped } from '@/lib/types'
import { cn } from '@/lib/utils'

import { nodesFromYAML, type Draft, type DraftCheck, type SetNode } from './model'

const DOCS = 'https://wiki.metacubex.one/config/proxies/'

/** Where Escape belongs to the node being edited, not the sheet. */
export const NODE_EDITOR = '[data-node-editor]'

/** Undo for a standalone editor: bursts of typing are one step. */
function useHistory(value: string, onChange: (text: string) => void) {
  const h = useRef({ stack: [value], index: 0, at: 0 })
  const go = (index: number) => {
    const s = h.current
    s.index = index
    s.at = 0
    onChange(s.stack[index] ?? '')
  }
  return {
    change: (next: string) => {
      const s = h.current
      const now = Date.now()
      if (s.index > 0 && s.index === s.stack.length - 1 && now - s.at < 800) {
        s.stack[s.index] = next
      } else {
        s.stack = [...s.stack.slice(0, s.index + 1), next]
        s.index = s.stack.length - 1
      }
      s.at = now
      onChange(next)
    },
    undo: () => h.current.index > 0 && go(h.current.index - 1),
    redo: () => h.current.index < h.current.stack.length - 1 && go(h.current.index + 1),
  }
}

/** Writes a node of a set as YAML, in the list or in place of its row. */
export function NodeEditor({
  draft,
  check,
  onChange,
  onSave,
  onCancel,
}: {
  draft: Draft
  check: DraftCheck
  onChange: (text: string) => void
  onSave: () => void
  onCancel: () => void
}) {
  const history = useHistory(draft.text, onChange)
  const box = useRef<HTMLDivElement>(null)
  const error = 'error' in check ? check : null
  const diagnostics = useMemo(
    () =>
      error?.line === undefined
        ? []
        : [{ line: error.line, level: 'error' as const, message: error.error }],
    [error?.line, error?.error],
  )

  // Opened by a click or a key: typing goes here.
  useEffect(() => {
    box.current?.scrollIntoView({ block: 'nearest' })
    box.current?.querySelector<HTMLElement>('.cm-content')?.focus()
  }, [])

  return (
    <div ref={box} data-node-editor className="grid gap-2 bg-muted/40 p-3">
      <div className="flex items-baseline justify-between gap-3">
        <span className="text-[13px] font-medium">
          {draft.key === null ? '手动填写节点' : '编辑节点'}
        </span>
        <a
          href={DOCS}
          target="_blank"
          rel="noreferrer"
          className="inline-flex shrink-0 items-center gap-0.5 text-xs text-muted-foreground underline decoration-border underline-offset-4 hover:text-foreground hover:decoration-foreground"
        >
          各协议的写法
          <ExternalLinkIcon className="size-3" />
        </a>
      </div>
      <div className="h-56 overflow-hidden rounded-md border">
        <CodeEditor
          value={draft.text}
          onChange={history.change}
          onUndo={history.undo}
          onRedo={history.redo}
          diagnostics={diagnostics}
        />
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        {error ? (
          <p
            className={cn(
              'min-w-0 flex-1 text-xs',
              draft.touched ? 'text-destructive' : 'text-muted-foreground',
            )}
          >
            {error.error}
          </p>
        ) : 'node' in check ? (
          <p className="flex min-w-0 flex-1 items-center gap-1.5 text-xs text-muted-foreground">
            <span className="shrink-0">{typeLabel(check.node.summary.type)}</span>
            {check.node.summary.server && (
              <>
                <span aria-hidden>·</span>
                <Mono className="truncate text-xs">
                  {address(check.node.summary.server, check.node.summary.port)}
                </Mono>
              </>
            )}
          </p>
        ) : null}
        <div className="ml-auto flex gap-2">
          <Button type="button" size="sm" variant="ghost" onClick={onCancel}>
            取消
          </Button>
          <Button type="button" size="sm" onClick={onSave} disabled={draft.touched && !!error}>
            {draft.key === null ? '加入这组' : '完成'}
          </Button>
        </div>
      </div>
    </div>
  )
}

/** What a recognition left out, and why. */
function SkippedLines({ skipped, intro }: { skipped: Skipped[]; intro: string }) {
  if (skipped.length === 0) return null
  return (
    <div className="grid gap-1 text-xs text-muted-foreground">
      <span>{intro}</span>
      <ul className="grid gap-0.5">
        {skipped.slice(0, 3).map((s, i) => (
          <li key={i} className="flex min-w-0 items-baseline gap-2">
            <Mono className="min-w-0 truncate text-xs text-foreground" title={s.text}>
              {s.text}
            </Mono>
            <span className="shrink-0">{s.reason}</span>
          </li>
        ))}
        {skipped.length > 3 && <li>还有 {skipped.length - 3} 行</li>}
      </ul>
    </div>
  )
}

/** Inputs that put text in at once: what they bring is added right away. */
const PASTED = new Set(['insertFromPaste', 'insertFromPasteAsQuotation', 'insertFromDrop'])

/**
 * Takes share links, Base64 subscriptions or Clash nodes. What is pasted
 * joins the set as soon as it is recognised, with a way back; what is
 * typed waits for 加入.
 */
export function PasteBox({
  taken,
  autoFocus = false,
  placeholder,
  action = '加入这组',
  aside,
  onAdd,
  onRemove,
  onSubscribe,
}: {
  /** Names already in the set. */
  taken: string[]
  autoFocus?: boolean
  placeholder: string
  /** What the button that takes recognised nodes says. */
  action?: string
  /** Shown at the end of the line under the box. */
  aside?: ReactNode
  onAdd: (nodes: SetNode[]) => void
  /** Takes back what the last paste added. */
  onRemove: (keys: number[]) => void
  /**
   * A single subscription link was given: pasted, it goes here right away.
   * Without it, the box says a set holds nodes only.
   */
  onSubscribe?: ((url: string) => void) | undefined
}) {
  const [input, setInput] = useState('')
  // A paste is recognised at once and added without asking.
  const [pasted, setPasted] = useState(false)
  const [added, setAdded] = useState<{ keys: number[]; skipped: Skipped[]; text: string } | null>(
    null,
  )
  const trimmed = input.trim()
  const debounced = useDebounced(trimmed, 350)
  const text = pasted ? trimmed : debounced
  const subscription = looksLikeSubscription(input)
  const converted = useQuery({
    queryKey: ['convert', text],
    queryFn: () => api.convert(text),
    enabled: text !== '' && !looksLikeSubscription(text),
    retry: false,
    staleTime: Infinity,
    gcTime: 60_000,
  })
  // Only what the box holds now counts.
  const current = text !== '' && text === trimmed && !subscription
  const data = current ? converted.data : undefined
  const error = current ? converted.error : null

  const add = () => {
    if (!data || data.proxies.length === 0) return
    const nodes = nodesFromYAML(
      data.proxies.map((p) => ({ yaml: p.yaml, name: p.name.trim() || typeLabel(p.type) })),
      taken,
    )
    onAdd(nodes)
    setAdded({ keys: nodes.map((n) => n.key), skipped: data.skipped, text: input })
    setInput('')
    setPasted(false)
  }
  const recognised = useEffectEvent(() => {
    if (data && data.proxies.length > 0) add()
    else setPasted(false)
  })
  useEffect(() => {
    if (pasted && data) recognised()
  }, [pasted, data])
  // A pasted subscription link is one.
  const subscribed = useEffectEvent((url: string) => onSubscribe?.(url))
  useEffect(() => {
    if (pasted && subscription) subscribed(subscription)
  }, [pasted, subscription])

  const undo = () => {
    if (!added) return
    onRemove(added.keys)
    setInput(added.text)
    setAdded(null)
  }

  let status: ReactNode = null
  if (subscription) {
    status = onSubscribe ? (
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-md bg-muted/60 px-3 py-2 text-[13px]">
        <span>这是一个订阅链接。添加为订阅后，节点会跟着机场自动更新。</span>
        <Button type="button" size="xs" onClick={() => onSubscribe(subscription)}>
          添加为订阅
          <ArrowRightIcon />
        </Button>
      </div>
    ) : (
      <p className="rounded-md bg-muted/60 px-3 py-2 text-[13px]">
        这是一个订阅链接，一组节点里只能放节点。订阅请在「添加节点」里单独添加。
      </p>
    )
  } else if (trimmed && ((converted.isFetching && current) || (pasted && data))) {
    status = (
      <p className="flex items-center gap-2 text-xs text-muted-foreground">
        <Spinner className="size-3" />
        正在识别…
      </p>
    )
  } else if (error) {
    status = <p className="text-xs text-destructive">{errorMessage(error)}</p>
  } else if (data) {
    status = (
      <div className="grid gap-2">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <span className="text-xs text-muted-foreground">
            识别出 <span className="text-foreground tabular">{data.proxies.length}</span> 个节点
          </span>
          {data.proxies.length > 0 && (
            <Button type="button" size="xs" onClick={add}>
              {action}
            </Button>
          )}
        </div>
        <SkippedLines skipped={data.skipped} intro="这些行没认出来：" />
      </div>
    )
  } else if (added && !trimmed) {
    status = (
      <div className="grid gap-2">
        <p className="text-xs text-muted-foreground">
          已加入 <span className="text-foreground tabular">{added.keys.length}</span> 个节点
          <span aria-hidden> · </span>
          <button
            type="button"
            onClick={undo}
            className="text-foreground underline decoration-border underline-offset-4 hover:decoration-foreground"
          >
            撤销
          </button>
        </p>
        <SkippedLines skipped={added.skipped} intro="这些行没认出来，没有加入：" />
      </div>
    )
  }

  return (
    <div className="grid gap-2">
      <Textarea
        value={input}
        autoFocus={autoFocus}
        aria-label="粘贴分享链接或节点"
        onPaste={() => setPasted(true)}
        onDrop={() => setPasted(true)}
        onChange={(e) => {
          if (!PASTED.has((e.nativeEvent as InputEvent).inputType)) setPasted(false)
          setAdded(null)
          setInput(e.target.value)
        }}
        placeholder={placeholder}
        className="min-h-[4.5rem] font-mono text-[12.5px] break-all"
      />
      {(status || aside) && (
        <div className="flex flex-wrap items-start gap-x-3 gap-y-2">
          <div className="min-w-0 flex-1">{status}</div>
          {aside && <div className="ml-auto">{aside}</div>}
        </div>
      )}
    </div>
  )
}
