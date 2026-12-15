import { useQuery } from '@tanstack/react-query'
import { ArrowRightIcon, ExternalLinkIcon } from 'lucide-react'
import { useMemo, useRef, useState } from 'react'

import { CodeEditor } from '@/components/code-editor'
import {
  address,
  checkProxyYAML,
  looksLikeSubscription,
  typeLabel,
  useDebounced,
} from '@/components/proxies/helpers'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Textarea } from '@/components/ui/input'
import { Mono, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { cn } from '@/lib/utils'
import { str, uniqueName } from '@/lib/yaml'

import { nodesFromYAML, type SetNode } from './model'

const DOCS = 'https://wiki.metacubex.one/config/proxies/'

/** Undo for a standalone editor: bursts of typing are one step. */
function useLocalHistory(initial: string) {
  const [text, setText] = useState(initial)
  const h = useRef({ stack: [initial], index: 0, at: 0 })
  return {
    text,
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
      setText(next)
    },
    undo: () => {
      const s = h.current
      if (s.index === 0) return
      s.index--
      s.at = 0
      setText(s.stack[s.index] ?? '')
    },
    redo: () => {
      const s = h.current
      if (s.index >= s.stack.length - 1) return
      s.index++
      s.at = 0
      setText(s.stack[s.index] ?? '')
    },
  }
}

/** Writes or edits one node of a set as YAML. */
export function NodeDialog({
  initial,
  editing,
  taken,
  onSave,
  onClose,
}: {
  initial: string
  /** Editing an existing node rather than adding one. */
  editing: boolean
  /** Names of the other nodes in the set. */
  taken: string[]
  onSave: (text: string) => void
  onClose: () => void
}) {
  const editor = useLocalHistory(initial)
  const [touched, setTouched] = useState(false)
  const check = checkProxyYAML(editor.text)
  const error =
    'error' in check
      ? check.error
      : taken.includes(check.name)
        ? `这组里已经有叫「${check.name}」的节点了`
        : null
  const errorLine = 'line' in check ? check.line : undefined
  const lineDiagnostics = useMemo(
    () =>
      errorLine === undefined || error === null
        ? []
        : [{ line: errorLine, level: 'error' as const, message: error }],
    [errorLine, error],
  )

  const save = () => {
    setTouched(true)
    if (error === null) onSave(editor.text)
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{editing ? '编辑节点' : '手动填写节点'}</DialogTitle>
          <DialogDescription>
            不同协议的字段不同，写法见{' '}
            <a
              href={DOCS}
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-0.5 text-foreground underline decoration-border underline-offset-4 hover:decoration-foreground"
            >
              Mihomo 文档
              <ExternalLinkIcon className="size-3" />
            </a>
            。有分享链接时用「粘贴分享链接」更省事。
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-1.5">
          <div className="h-72 overflow-hidden rounded-lg border">
            <CodeEditor
              value={editor.text}
              onChange={editor.change}
              onUndo={editor.undo}
              onRedo={editor.redo}
              diagnostics={lineDiagnostics}
            />
          </div>
          {error ? (
            <p className={cn('text-xs', touched ? 'text-destructive' : 'text-muted-foreground')}>
              {error}
            </p>
          ) : 'node' in check ? (
            <p className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
              <span className="shrink-0">{typeLabel(str(check.node.get('type')))}</span>
              {str(check.node.get('server')) && (
                <>
                  <span aria-hidden>·</span>
                  <Mono className="truncate text-xs">
                    {address(str(check.node.get('server')), str(check.node.get('port')))}
                  </Mono>
                </>
              )}
            </p>
          ) : null}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            取消
          </Button>
          <Button onClick={save} disabled={touched && error !== null}>
            {editing ? '完成' : '加入这组'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

/** Turns pasted share links, Base64 subscriptions or Clash YAML into nodes. */
export function PasteDialog({
  taken,
  onAdd,
  onSubscribe,
  onClose,
}: {
  /** Names already in the set. */
  taken: string[]
  onAdd: (nodes: SetNode[]) => void
  /** A single subscription link was pasted. */
  onSubscribe: (url: string) => void
  onClose: () => void
}) {
  const [input, setInput] = useState('')
  const text = useDebounced(input.trim(), 350)
  const subscription = looksLikeSubscription(input)
  const converted = useQuery({
    queryKey: ['convert', text],
    queryFn: () => api.convert(text),
    enabled: text !== '' && !looksLikeSubscription(text),
    retry: false,
    staleTime: Infinity,
    gcTime: 60_000,
  })
  const data = text && !subscription ? converted.data : undefined

  // Every recognised node starts selected.
  const [picked, setPicked] = useState<Set<number>>(new Set())
  const [seen, setSeen] = useState(data)
  if (data !== seen) {
    setSeen(data)
    setPicked(new Set(data?.proxies.map((_, i) => i) ?? []))
  }

  // Final names: names in the set win, pasted ones get " 2", " 3" …
  const names = useMemo(() => {
    const used = new Set(taken)
    return (data?.proxies ?? []).map((p, i) => {
      const base = p.name.trim() || typeLabel(p.type) || '节点'
      if (!picked.has(i)) return base
      const n = uniqueName(base, used)
      used.add(n)
      return n
    })
  }, [data, picked, taken])

  const count = picked.size
  const all = data !== undefined && count === data.proxies.length

  const add = () => {
    if (!data || count === 0) return
    const chosen = data.proxies.flatMap((p, i) =>
      picked.has(i) ? [{ yaml: p.yaml, name: names[i] ?? p.name }] : [],
    )
    onAdd(nodesFromYAML(chosen, taken))
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>粘贴分享链接</DialogTitle>
          <DialogDescription>
            vmess://、vless://、ss://、trojan://、hysteria2:// 等分享链接，Base64 订阅内容，或 Clash
            格式的节点都可以。
          </DialogDescription>
        </DialogHeader>
        <Textarea
          value={input}
          onChange={(e) => setInput(e.target.value)}
          autoFocus
          placeholder={'vless://…\nss://…\n\n一行一个，或整段粘贴'}
          className="min-h-32 font-mono text-[12.5px] break-all"
        />

        {subscription ? (
          <div className="grid gap-3 rounded-lg border p-3">
            <p className="text-sm">这是一个订阅链接。添加为订阅后，节点会跟着机场自动更新。</p>
            <div>
              <Button size="sm" onClick={() => onSubscribe(subscription)}>
                添加为订阅
                <ArrowRightIcon />
              </Button>
            </div>
          </div>
        ) : converted.isFetching && !data ? (
          <p className="flex items-center gap-2 text-sm text-muted-foreground">
            <Spinner className="size-3.5" />
            正在识别…
          </p>
        ) : converted.error && text ? (
          <p className="text-sm text-destructive">{errorMessage(converted.error)}</p>
        ) : data ? (
          <div className="grid gap-2">
            <div className="flex items-center justify-between gap-2 text-sm">
              <span>
                识别出 <span className="tabular">{data.proxies.length}</span> 个节点
                {data.skipped > 0 && (
                  <span className="text-muted-foreground">
                    ，另有 {data.skipped} 行无法识别，已跳过
                  </span>
                )}
              </span>
              <Button
                variant="link"
                size="xs"
                className="h-auto px-0"
                onClick={() => setPicked(all ? new Set() : new Set(data.proxies.map((_, i) => i)))}
              >
                {all ? '全不选' : '全选'}
              </Button>
            </div>
            <div className="max-h-64 divide-y overflow-y-auto rounded-lg border">
              {data.proxies.map((p, i) => {
                const on = picked.has(i)
                const name = names[i] ?? p.name
                return (
                  <label
                    key={i}
                    className="flex min-w-0 cursor-pointer items-center gap-3 px-3 py-2 hover:bg-accent/60"
                  >
                    <input
                      type="checkbox"
                      className="size-4 shrink-0 accent-primary"
                      checked={on}
                      onChange={(e) => {
                        const next = new Set(picked)
                        if (e.target.checked) next.add(i)
                        else next.delete(i)
                        setPicked(next)
                      }}
                    />
                    <span className="grid min-w-0 flex-1 gap-0.5">
                      <span className="truncate text-sm">
                        {name}
                        {on && name !== p.name && (
                          <span className="text-xs text-muted-foreground">
                            {'  '}（重名，原名 {p.name}）
                          </span>
                        )}
                      </span>
                      <span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
                        <span className="shrink-0">{typeLabel(p.type)}</span>
                        {p.server && (
                          <>
                            <span aria-hidden>·</span>
                            <Mono className="truncate text-xs">{address(p.server, p.port)}</Mono>
                          </>
                        )}
                      </span>
                    </span>
                  </label>
                )
              })}
            </div>
          </div>
        ) : null}

        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            取消
          </Button>
          <Button onClick={add} disabled={count === 0}>
            {count > 0 ? `加入 ${count} 个节点` : '加入'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
