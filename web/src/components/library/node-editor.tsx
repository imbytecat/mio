import { useQuery } from '@tanstack/react-query'
import { ArrowRightIcon, ExternalLinkIcon } from 'lucide-react'
import { useEffect, useEffectEvent, useRef, useState, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/input'
import { Mono, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { isHTTP } from '@/lib/library'
import type { Skipped } from '@/lib/types'
import { useDebounced } from '@/lib/use-debounced'
import { cn } from '@/lib/utils'

import { nodesFromYAML, type Draft, type DraftCheck, type SetNode } from './model'
import { address, typeLabel } from './node'
import { NodeFields } from './node-fields'
import { QuickImport } from './quick-import'
import { SkippedNodes } from './skipped'

const DOCS = 'https://wiki.metacubex.one/config/proxies/'

/** Where Escape belongs to the node being edited, not the sheet. */
export const NODE_EDITOR = '[data-node-editor]'

/** The type and the address of a node. */
export function NodeLine({
  node: {
    summary: { type, server, port },
  },
  className,
}: {
  node: SetNode
  className?: string
}) {
  return (
    <span
      className={cn('flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground', className)}
    >
      <span className="shrink-0">{typeLabel(type || '未知类型')}</span>
      {server && (
        <>
          <span aria-hidden>·</span>
          <Mono className="truncate text-xs">{address(server, port)}</Mono>
        </>
      )}
    </span>
  )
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
  const box = useRef<HTMLDivElement>(null)
  // Opened by a click or a key: typing goes here.
  useEffect(() => {
    box.current?.scrollIntoView({ block: 'nearest' })
    box.current?.querySelector<HTMLElement>('input,.cm-content')?.focus()
  }, [])

  return (
    <div ref={box} data-node-editor className="grid gap-2 bg-muted/40 p-3">
      <div className="flex items-baseline justify-between gap-3">
        <span className="text-[13px] font-medium">
          {draft.creating ? '手动添加节点' : '编辑节点'}
        </span>
        <a
          href={DOCS}
          target="_blank"
          rel="noreferrer"
          className="inline-flex shrink-0 items-center gap-0.5 text-xs text-muted-foreground underline decoration-border underline-offset-4 hover:text-foreground hover:decoration-foreground"
        >
          协议文档
          <ExternalLinkIcon className="size-3" />
        </a>
      </div>
      <NodeFields text={draft.text} onChange={onChange} creating={draft.creating} />
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        {'error' in check ? (
          <p
            className={cn(
              'min-w-0 flex-1 text-xs',
              draft.touched ? 'text-destructive' : 'text-muted-foreground',
            )}
          >
            {check.error}
          </p>
        ) : (
          <NodeLine node={check.node} className="flex-1" />
        )}
        <div className="ml-auto flex gap-2">
          <Button size="sm" variant="ghost" onClick={onCancel}>
            取消
          </Button>
          <Button size="sm" onClick={onSave} disabled={draft.touched && 'error' in check}>
            {draft.creating ? '添加到分组' : '完成'}
          </Button>
        </div>
      </div>
    </div>
  )
}

/** Inputs that put text in at once: what they bring is added right away. */
const PASTED = new Set(['insertFromPaste', 'insertFromPasteAsQuotation', 'insertFromDrop'])

/**
 * Takes share links, Base64 subscriptions or Clash nodes. What is pasted
 * joins the set as soon as it is recognised, with a way back; what is
 * typed waits for the button.
 */
export function PasteBox({
  initialText,
  taken,
  autoFocus,
  placeholder,
  action,
  aside,
  onAdd,
  onRemove,
  onSubscribe,
}: {
  /** Pasted elsewhere, and to be recognised here. */
  initialText: string
  /** Names already in the set. */
  taken: string[]
  autoFocus: boolean
  placeholder: string
  /** What the button that takes recognised nodes says. */
  action: string
  /** Shown at the end of the line under the box. */
  aside: ReactNode
  onAdd: (nodes: SetNode[]) => void
  /** Takes back what the last paste added. */
  onRemove: (keys: number[]) => void
  /**
   * A single subscription link was given: pasted, it goes here right away.
   * Without it, the box says a set holds nodes only.
   */
  onSubscribe: ((url: string) => void) | undefined
}) {
  const [input, setInput] = useState(initialText)
  // A paste is recognised at once and added without asking.
  const [pasted, setPasted] = useState(Boolean(initialText))
  const [added, setAdded] = useState<{
    keys: number[]
    skipped: Skipped[]
    text: string
    format: string
  } | null>(null)
  const trimmed = input.trim()
  const debounced = useDebounced(trimmed, 350)
  const text = pasted ? trimmed : debounced
  const subscription = isHTTP(trimmed)
  const converted = useQuery({
    queryKey: ['convert', text],
    queryFn: ({ signal }) => api.convert(text, signal),
    enabled: text !== '' && !isHTTP(text),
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
    setAdded({
      keys: nodes.map((n) => n.key),
      skipped: data.skipped,
      text: input,
      format: data.format,
    })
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
  const subscribe = useEffectEvent(() => onSubscribe?.(trimmed))
  useEffect(() => {
    if (pasted && subscription) subscribe()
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
        <span>已识别订阅链接，可定期更新节点。</span>
        <Button size="xs" onClick={() => onSubscribe(trimmed)}>
          添加为订阅
          <ArrowRightIcon />
        </Button>
      </div>
    ) : (
      <p className="rounded-md bg-muted/60 px-3 py-2 text-[13px]">
        当前分组仅支持独立节点。请通过「添加订阅」导入订阅链接。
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
            {data.format && data.format + ' · '}已识别{' '}
            <span className="text-foreground tabular-nums">{data.proxies.length}</span> 个节点
          </span>
          {data.proxies.length > 0 && (
            <Button size="xs" onClick={add}>
              {action}
            </Button>
          )}
        </div>
        <SkippedNodes skipped={data.skipped} intro="以下内容无法添加：" />
      </div>
    )
  } else if (added && !trimmed) {
    status = (
      <div className="grid gap-2">
        <p className="text-xs text-muted-foreground">
          {added.format && added.format + ' · '}已添加{' '}
          <span className="text-foreground tabular-nums">{added.keys.length}</span> 个节点
          <span aria-hidden> · </span>
          <button
            type="button"
            onClick={undo}
            className="text-foreground underline decoration-border underline-offset-4 hover:decoration-foreground"
          >
            撤销
          </button>
        </p>
        <SkippedNodes skipped={added.skipped} intro="以下内容未添加：" />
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
      <QuickImport
        onText={(text) => {
          setInput(text)
          setPasted(true)
          setAdded(null)
        }}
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
