import { useQuery } from '@tanstack/react-query'
import { ArrowRightIcon } from 'lucide-react'
import { useEffect, useEffectEvent, useState, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/input'
import { Spinner } from '@/components/ui/misc'
import { errorMessage } from '@/lib/api'
import { isHTTP } from '@/lib/library'
import { isPasted } from '@/lib/pasted'
import { queries } from '@/lib/query'
import type { Skipped } from '@/lib/types'
import { useDebounced } from '@/lib/use-debounced'
import { formatCount } from '@/lib/utils'

import { nodesFromYAML, type SetNode } from './model'
import { typeLabel } from './node'
import { QuickImport } from './quick-import'
import { SkippedNodes } from './skipped'

/** What is in the box, and in no list yet. */
export interface Box {
  text: string
  /** It is recognised at once and added without asking. */
  pasted: boolean
}

export const EMPTY: Box = { text: '', pasted: false }

/**
 * Takes share links, Base64 subscriptions or Clash nodes. What is pasted
 * is added as soon as it is recognised, with a way back; what is typed
 * waits for the button.
 */
export function PasteBox({
  box,
  invalid,
  onBox,
  taken,
  autoFocus,
  placeholder,
  aside,
  onAdd,
  onRemove,
  onSubscribe,
}: {
  box: Box
  invalid: boolean
  onBox: (box: Box) => void
  /** Names the nodes added must not have. */
  taken: string[]
  autoFocus: boolean
  placeholder: string
  /** Shown next to the buttons under the box. */
  aside: ReactNode
  onAdd: (nodes: SetNode[]) => void
  /** Takes back what the last paste added. */
  onRemove: (keys: number[]) => void
  /**
   * A subscription link was given: pasted, it goes here right away.
   * Without it, the box says that it takes nodes only.
   */
  onSubscribe: ((url: string) => void) | undefined
}) {
  const { text: input, pasted } = box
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
    ...queries.convertedNodes(text),
    enabled: text !== '' && !isHTTP(text),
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
    onBox(EMPTY)
  }
  const recognised = useEffectEvent(() => {
    if (data && data.proxies.length > 0) add()
    else onBox({ text: input, pasted: false })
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
    onBox({ text: added.text, pasted: false })
    setAdded(null)
  }

  const from = (format: string) => format && `${format} · `
  let status: ReactNode = null
  if (subscription) {
    status = onSubscribe ? (
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-md bg-muted/60 px-3 py-2 text-[13px]">
        <span>这是订阅链接，Mio 将定期更新其中的节点。</span>
        <Button size="xs" onClick={() => onSubscribe(trimmed)}>
          添加为订阅
          <ArrowRightIcon />
        </Button>
      </div>
    ) : (
      <p className="rounded-md bg-muted/60 px-3 py-2 text-[13px]">
        这是订阅链接，请通过“订阅链接”单独添加。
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
      <div className="grid grid-cols-1 gap-2">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <span className="text-xs text-muted-foreground">
            {from(data.format)}识别到{' '}
            <span className="text-foreground tabular-nums">{formatCount(data.proxies.length)}</span>{' '}
            个节点
          </span>
          {data.proxies.length > 0 && (
            <Button size="xs" onClick={add}>
              添加到列表
            </Button>
          )}
        </div>
        <SkippedNodes skipped={data.skipped} intro="以下内容无法添加：" />
      </div>
    )
  } else if (added && !trimmed) {
    status = (
      <div className="grid grid-cols-1 gap-2">
        <p className="text-xs text-muted-foreground">
          {from(added.format)}已添加{' '}
          <span className="text-foreground tabular-nums">{formatCount(added.keys.length)}</span>{' '}
          个节点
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
    <div className="grid grid-cols-1 gap-2">
      <Textarea
        value={input}
        autoFocus={autoFocus}
        aria-label="分享链接或节点配置"
        aria-invalid={invalid || undefined}
        onPaste={() => onBox({ text: input, pasted: true })}
        onDrop={() => onBox({ text: input, pasted: true })}
        onChange={(e) => {
          onBox({ text: e.target.value, pasted: isPasted(e, input) })
          setAdded(null)
        }}
        placeholder={placeholder}
        className="min-h-[4.5rem] font-mono text-[12.5px] break-all"
      />
      {status}
      <QuickImport
        onText={(text) => {
          onBox({ text, pasted: true })
          setAdded(null)
        }}
      >
        {aside}
      </QuickImport>
    </div>
  )
}
