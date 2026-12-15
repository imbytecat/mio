import { useQuery } from '@tanstack/react-query'
import {
  ArrowRightIcon,
  ClipboardPasteIcon,
  CornerDownRightIcon,
  ExternalLinkIcon,
  MoreHorizontalIcon,
  PencilIcon,
  PlusIcon,
  SquareCodeIcon,
  Trash2Icon,
  XIcon,
} from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'
import { isMap, parseDocument, type YAMLMap } from 'yaml'

import { CodeEditor } from '@/components/code-editor'
import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import { SheetContent, SheetLayout } from '@/components/ui/dialog'
import { Field, Textarea } from '@/components/ui/input'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Tooltip,
} from '@/components/ui/menu'
import { Card, Mono, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { request } from '@/lib/intent'
import { referencesTo, removeMember, renameOutbound } from '@/lib/refs'
import { cn } from '@/lib/utils'
import {
  BUILTINS,
  ensureSeq,
  findNamed,
  lineOf,
  namedItems,
  outboundNames,
  seqOf,
  setValue,
  str,
  uniqueName,
  type Doc,
} from '@/lib/yaml'
import { apply, diagnosticsAt, docOf, useDiagnostics, useDoc, useEditor } from '@/store/editor'

import { GroupChecklist } from './group-checklist'
import {
  address,
  checkProxyYAML,
  defaultNodeGroups,
  groupInfos,
  itemText,
  looksLikeSubscription,
  NEW_PROXY,
  readProxy,
  setListMember,
  typeLabel,
  type GroupInfo,
  type ProxyEntry,
} from './helpers'
import { Problems, SectionHeader } from './section'

const SYNTAX = 'YAML 有语法错误，请先在 YAML 页修复'

/** The list item for an entry, by position first since names can repeat. */
function itemOf(doc: Doc, index: number, name: string): YAMLMap | null {
  const item = seqOf(doc, 'proxies')?.items[index]
  if (isMap(item) && str(item.get('name')) === name) return item
  return findNamed(doc, 'proxies', name)?.node ?? null
}

/** Groups left with nothing to choose from once `name` leaves their `proxies`. */
function emptiedBy(groups: GroupInfo[], name: string): string[] {
  return groups
    .filter(
      (g) =>
        !g.allProviders &&
        !g.allProxies &&
        g.use.length === 0 &&
        g.proxies.length > 0 &&
        g.proxies.every((p) => p === name),
    )
    .map((g) => g.name)
}

/** New items follow the list's style; one-line flow items when it is empty. */
function flowFor(doc: Doc): boolean {
  return (seqOf(doc, 'proxies')?.items ?? []).every((i) => isMap(i) && i.flow)
}

function applyMembership(doc: Doc, groups: GroupInfo[], members: string[], names: string[]) {
  for (const g of namedItems(doc, 'proxy-groups')) {
    if (groups.find((x) => x.name === g.name)?.allProxies) continue
    for (const name of names) setListMember(doc, g.node, 'proxies', name, members.includes(g.name))
  }
}

// ---------------------------------------------------------------------------
// List

function DialerControl({ entry }: { entry: ProxyEntry }) {
  const set = (dialer: string) => {
    const ok = apply(
      (d) => {
        const node = itemOf(d, entry.index, entry.name)
        if (node) setValue(d, node, 'dialer-proxy', dialer || undefined)
      },
      dialer ? `设置 ${entry.name} 的前置代理` : `取消 ${entry.name} 的前置代理`,
    )
    if (!ok) toast.error(SYNTAX)
  }
  if (!entry.dialer) {
    return (
      <OutboundPicker
        value=""
        onChange={set}
        include={['groups', 'proxies']}
        exclude={[entry.name]}
        align="end"
        trigger={
          <Button
            variant="ghost"
            size="xs"
            className="text-muted-foreground md:opacity-0 md:group-hover:opacity-100 md:group-focus-within:opacity-100 md:data-[state=open]:opacity-100"
          >
            <CornerDownRightIcon />
            前置代理
          </Button>
        }
      />
    )
  }
  return (
    <span className="flex min-w-0 items-center">
      <OutboundPicker
        value={entry.dialer}
        onChange={set}
        include={['groups', 'proxies']}
        exclude={[entry.name]}
        align="end"
        trigger={
          <Button variant="outline" size="xs" className="max-w-44 min-w-0 font-normal">
            <CornerDownRightIcon className="text-muted-foreground" />
            <span className="truncate">经由 {entry.dialer}</span>
          </Button>
        }
      />
      <Tooltip content="不使用前置代理">
        <Button
          variant="ghost"
          size="icon-xs"
          className="text-muted-foreground"
          aria-label="不使用前置代理"
          onClick={() => set('')}
        >
          <XIcon />
        </Button>
      </Tooltip>
    </span>
  )
}

export function ManualProxies({
  onAdd,
  onImport,
  onEdit,
}: {
  onAdd: () => void
  onImport: () => void
  onEdit: (name: string) => void
}) {
  const doc = useDoc()
  const diagnostics = useDiagnostics()
  const profileId = useEditor((s) => s.profileId)
  const entries = useMemo(() => namedItems(doc, 'proxies').map(readProxy), [doc])

  const remove = async (e: ProxyEntry) => {
    const current = docOf(useEditor.getState().text)
    const groups = groupInfos(current)
    const members = groups.filter((g) => g.proxies.includes(e.name)).map((g) => g.name)
    const others = referencesTo(current, e.name).filter(
      (r) => !(r.path[0] === 'proxy-groups' && r.path[2] === 'proxies'),
    )
    const emptied = emptiedBy(groups, e.name)
    const ok = await confirm({
      title: `删除节点「${e.name}」？`,
      description: (
        <>
          {members.length > 0
            ? `它会从策略组 ${members.map((m) => `「${m}」`).join('、')} 中移除。`
            : '没有策略组直接包含它。'}
          {emptied.length > 0 && (
            <span className="mt-2 block text-warning">
              {emptied.map((g) => `「${g}」`).join('、')} 之后就没有成员了。
            </span>
          )}
          {others.length > 0 && (
            <span className="mt-2 block">
              还有 {others.length} 处引用它（
              {others
                .slice(0, 3)
                .map((r) => r.where)
                .join('、')}
              {others.length > 3 ? ' 等' : ''}），删除后需要你手动改掉。
            </span>
          )}
        </>
      ),
      confirm: '删除',
      destructive: true,
    })
    if (!ok) return
    const done = apply((d) => {
      const seq = seqOf(d, 'proxies')
      const node = itemOf(d, e.index, e.name)
      if (!seq || !node) return
      removeMember(d, e.name)
      seq.items = seq.items.filter((i) => i !== node)
    }, `删除节点 ${e.name}`)
    if (!done) toast.error(SYNTAX)
  }

  return (
    <section className="grid gap-4">
      <SectionHeader
        title="手动节点"
        count={entries.length}
        description="直接写在配置里的节点，不随订阅更新。适合自建的服务器或单独购买的线路。"
        actions={
          <>
            <Button variant="outline" size="sm" onClick={onImport}>
              <ClipboardPasteIcon />
              导入节点
            </Button>
            <Button variant="outline" size="sm" onClick={onAdd}>
              <PlusIcon />
              新建
            </Button>
          </>
        }
      />
      {entries.length === 0 ? (
        <div className="rounded-xl border border-dashed px-4 py-3.5 text-sm text-muted-foreground">
          没有手动节点。有 vmess://、ss://、trojan:// 这类分享链接时，用「导入节点」一次加进来。
        </div>
      ) : (
        <Card className="divide-y overflow-hidden">
          {entries.map((e) => {
            const problems = diagnosticsAt(diagnostics, 'proxies', e.index)
            return (
              <div
                key={`${e.index}:${e.name}`}
                data-proxy={e.name}
                className="group grid gap-2 px-4 py-3"
              >
                <div className="flex min-w-0 items-center gap-3">
                  <button
                    type="button"
                    className="grid min-w-0 flex-1 gap-0.5 text-left"
                    onClick={() => onEdit(e.name)}
                  >
                    <span className="truncate font-medium">{e.name || '（未命名）'}</span>
                    <span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
                      <span className="shrink-0">{typeLabel(e.type || '未知类型')}</span>
                      {e.server && (
                        <>
                          <span aria-hidden>·</span>
                          <Mono className="truncate text-xs">{address(e.server, e.port)}</Mono>
                        </>
                      )}
                      {e.udp && (
                        <>
                          <span aria-hidden>·</span>
                          <span className="shrink-0">UDP</span>
                        </>
                      )}
                    </span>
                  </button>
                  <DialerControl entry={e} />
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button variant="ghost" size="icon-xs" aria-label="更多操作">
                        <MoreHorizontalIcon />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent>
                      <DropdownMenuItem onSelect={() => onEdit(e.name)}>
                        <PencilIcon />
                        编辑
                      </DropdownMenuItem>
                      <DropdownMenuItem
                        onSelect={() => {
                          const line = lineOf(useEditor.getState().text, e.node)
                          navigate(`/p/${profileId}/yaml`)
                          if (line) request({ kind: 'line', line })
                        }}
                      >
                        <SquareCodeIcon />
                        在 YAML 中查看
                      </DropdownMenuItem>
                      <DropdownMenuSeparator />
                      <DropdownMenuItem destructive onSelect={() => void remove(e)}>
                        <Trash2Icon />
                        删除
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                </div>
                <Problems items={problems} />
              </div>
            )
          })}
        </Card>
      )}
    </section>
  )
}

// ---------------------------------------------------------------------------
// Editing one node as YAML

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

type Start = { text: string } | { problem: string; line: number | null }

function startText(doc: Doc, name: string | null): Start {
  if (!name) return { text: NEW_PROXY }
  const found = findNamed(doc, 'proxies', name)
  if (!found) return { problem: '这个节点已经不在配置里了。', line: null }
  const text = useEditor.getState().text
  try {
    return { text: itemText(found.node, text) }
  } catch {
    // Aliases point at anchors elsewhere in the file and cannot stand alone.
    return {
      problem: '这个节点引用了 YAML 锚点（*名称），只能在 YAML 页里编辑。',
      line: lineOf(text, found.node),
    }
  }
}

export function NodeSheet({ name, onDone }: { name: string | null; onDone: () => void }) {
  const doc = useDoc()
  const profileId = useEditor((s) => s.profileId)
  const [start] = useState(() => startText(doc, name))
  if ('text' in start) return <NodeEditor name={name} initial={start.text} onDone={onDone} />
  const { line } = start
  return (
    <SheetContent>
      <SheetLayout
        title={`编辑节点「${name}」`}
        footer={
          <>
            <Button variant="outline" onClick={onDone}>
              关闭
            </Button>
            {line !== null && (
              <Button
                onClick={() => {
                  onDone()
                  navigate(`/p/${profileId}/yaml`)
                  request({ kind: 'line', line })
                }}
              >
                <SquareCodeIcon />
                在 YAML 中编辑
              </Button>
            )}
          </>
        }
      >
        <p className="text-sm text-muted-foreground">{start.problem}</p>
      </SheetLayout>
    </SheetContent>
  )
}

function NodeEditor({
  name,
  initial,
  onDone,
}: {
  name: string | null
  initial: string
  onDone: () => void
}) {
  const doc = useDoc()
  const groups = useMemo(() => groupInfos(doc), [doc])
  const editor = useLocalHistory(initial)
  const [members, setMembers] = useState<string[]>(() =>
    name
      ? groups.filter((g) => g.proxies.includes(name)).map((g) => g.name)
      : defaultNodeGroups(groups, outboundNames(doc).proxies),
  )
  const [touched, setTouched] = useState(false)

  const taken = useMemo(() => {
    const { groups: g, proxies } = outboundNames(doc)
    return new Set<string>([...g, ...proxies.filter((p) => p !== name), ...BUILTINS])
  }, [doc, name])
  const check = checkProxyYAML(editor.text)
  const nameError =
    'name' in check && taken.has(check.name)
      ? (BUILTINS as readonly string[]).includes(check.name)
        ? `${check.name} 是内置出口，换个名称`
        : `已有叫「${check.name}」的节点或策略组`
      : null
  const error = 'error' in check ? check.error : nameError
  const renamed = name !== null && 'name' in check && check.name !== name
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
    const fresh = checkProxyYAML(editor.text)
    if ('error' in fresh || nameError) return
    const { node, name: finalName } = fresh
    if (name && !findNamed(docOf(useEditor.getState().text), 'proxies', name)) {
      toast.error('这个节点已经不在配置里了')
      onDone()
      return
    }
    const ok = apply(
      (d) => {
        if (name) {
          const old = findNamed(d, 'proxies', name)
          const seq = seqOf(d, 'proxies')
          if (!old || !seq) return
          renameOutbound(d, name, finalName)
          node.flow = Boolean(old.node.flow)
          if (old.node.commentBefore) node.commentBefore = old.node.commentBefore
          if (old.node.spaceBefore) node.spaceBefore = true
          seq.items[old.index] = node
        } else {
          node.flow = flowFor(d)
          ensureSeq(d, 'proxies').items.push(node)
        }
        applyMembership(d, groups, members, [finalName])
      },
      name ? `编辑节点 ${finalName}` : `新建节点 ${finalName}`,
    )
    if (!ok) {
      toast.error(SYNTAX)
      return
    }
    toast.success(name ? '已保存' : `已添加节点 ${finalName}`)
    onDone()
  }

  return (
    <SheetContent>
      <SheetLayout
        title={name ? `编辑节点「${name}」` : '新建节点'}
        description={
          <>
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
            。有分享链接时用「导入节点」更省事。
          </>
        }
        footer={
          <>
            <Button variant="outline" onClick={onDone}>
              取消
            </Button>
            <Button onClick={save} disabled={touched && error !== null}>
              {name ? '保存' : '添加'}
            </Button>
          </>
        }
      >
        <div className="grid gap-5">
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
            {renamed && (
              <p className="text-xs text-muted-foreground">
                改名会同步更新策略组、规则和前置代理里对它的引用。
              </p>
            )}
          </div>

          <Field label="加入策略组" hint="勾选的策略组会在 proxies 里列出这个节点。">
            <GroupChecklist groups={groups} value={members} onChange={setMembers} mode="proxies" />
          </Field>
        </div>
      </SheetLayout>
    </SheetContent>
  )
}

// ---------------------------------------------------------------------------
// Importing share links, Base64 subscriptions or Clash YAML

function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value)
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms)
    return () => clearTimeout(t)
  }, [value, ms])
  return v
}

export function ImportSheet({
  onDone,
  onSubscribe,
}: {
  onDone: () => void
  onSubscribe: (url: string) => void
}) {
  const doc = useDoc()
  const groups = useMemo(() => groupInfos(doc), [doc])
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
  const [members, setMembers] = useState(() =>
    defaultNodeGroups(groups, outboundNames(doc).proxies),
  )

  // Every recognised node starts selected.
  const [picked, setPicked] = useState<Set<number>>(new Set())
  const [seen, setSeen] = useState(data)
  if (data !== seen) {
    setSeen(data)
    setPicked(new Set(data?.proxies.map((_, i) => i) ?? []))
  }

  // Final names: existing names win, imported ones get " 2", " 3" …
  const names = useMemo(() => {
    const { groups: g, proxies } = outboundNames(doc)
    const taken = new Set<string>([...g, ...proxies, ...BUILTINS])
    return (data?.proxies ?? []).map((p, i) => {
      const base = p.name.trim() || typeLabel(p.type) || '节点'
      if (!picked.has(i)) return base
      const n = uniqueName(base, taken)
      taken.add(n)
      return n
    })
  }, [data, picked, doc])

  const count = picked.size
  const all = data !== undefined && count === data.proxies.length

  const save = () => {
    if (!data || count === 0) return
    const chosen = data.proxies.flatMap((p, i) => (picked.has(i) ? [{ p, name: names[i]! }] : []))
    const ok = apply((d) => {
      const flow = flowFor(d)
      const seq = ensureSeq(d, 'proxies')
      const added: string[] = []
      for (const { p, name } of chosen) {
        const parsed = parseDocument(p.yaml)
        if (parsed.errors.length > 0 || !isMap(parsed.contents)) continue
        const node = parsed.contents as YAMLMap
        node.set('name', name)
        node.flow = flow
        seq.items.push(node)
        added.push(name)
      }
      applyMembership(d, groups, members, added)
    }, `导入 ${count} 个节点`)
    if (!ok) {
      toast.error(SYNTAX)
      return
    }
    toast.success(`已导入 ${count} 个节点`)
    onDone()
  }

  return (
    <SheetContent>
      <SheetLayout
        title="导入节点"
        description="粘贴分享链接（vmess://、vless://、ss://、trojan://、hysteria2:// 等）、Base64 订阅内容，或 Clash 格式的节点。"
        footer={
          <>
            <Button variant="outline" onClick={onDone}>
              取消
            </Button>
            <Button onClick={save} disabled={count === 0}>
              {count > 0 ? `导入 ${count} 个节点` : '导入'}
            </Button>
          </>
        }
      >
        <div className="grid gap-5">
          <Textarea
            value={input}
            onChange={(e) => setInput(e.target.value)}
            autoFocus
            placeholder={'vless://…\nss://…\n\n一行一个，或整段粘贴'}
            className="min-h-36 font-mono text-[12.5px] break-all"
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
                  onClick={() =>
                    setPicked(all ? new Set() : new Set(data.proxies.map((_, i) => i)))
                  }
                >
                  {all ? '全不选' : '全选'}
                </Button>
              </div>
              <div className="max-h-72 divide-y overflow-y-auto rounded-lg border">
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

          {data && data.proxies.length > 0 && (
            <Field label="加入策略组" hint="勾选的策略组会在 proxies 里列出导入的节点。">
              <GroupChecklist
                groups={groups}
                value={members}
                onChange={setMembers}
                mode="proxies"
              />
            </Field>
          )}
        </div>
      </SheetLayout>
    </SheetContent>
  )
}
