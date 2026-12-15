import { useMutation } from '@tanstack/react-query'
import {
  AlertCircleIcon,
  GlobeIcon,
  LibraryIcon,
  ListChecksIcon,
  ListIcon,
  MoreHorizontalIcon,
  PencilIcon,
  PlusIcon,
  RefreshCwIcon,
  SquareCodeIcon,
  Trash2Icon,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'
import { isMap, type YAMLMap } from 'yaml'

import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import { Dialog, SheetContent, SheetLayout } from '@/components/ui/dialog'
import { Field, Input, Textarea } from '@/components/ui/input'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Segmented,
  Select,
  Tooltip,
} from '@/components/ui/menu'
import { Badge, Card, Empty, Mono, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { request } from '@/lib/intent'
import { removeRuleSetRules, renameRuleSet, ruleSetUsers } from '@/lib/refs'
import { insertRules, readRows, writeRows } from '@/lib/rules'
import type { SourceState } from '@/lib/types'
import { cn, timeAgo } from '@/lib/utils'
import {
  ensureMap,
  ensureSeq,
  findKeyed,
  keyedItems,
  lineOf,
  mapOf,
  num,
  setValue,
  str,
  strList,
  type Doc,
} from '@/lib/yaml'
import { apply, docOf, setInspection, useDoc, useEditor } from '@/store/editor'

import {
  BEHAVIOR,
  BEHAVIORS,
  isBehavior,
  payloadLines,
  previewProvider,
  type Behavior,
  type Kind,
} from './rule-set-model'
import { RuleSetPreview } from './rule-set-preview'

const INTERVALS = [
  { value: '3600', label: '每小时' },
  { value: '43200', label: '每 12 小时' },
  { value: '86400', label: '每天' },
  { value: '604800', label: '每周' },
]

function urlLabel(raw: string): string {
  try {
    const u = new URL(raw)
    const file = decodeURIComponent(u.pathname.split('/').filter(Boolean).pop() ?? '')
    return file ? `${u.host} · ${file}` : u.host
  } catch {
    return raw
  }
}

interface Entry {
  name: string
  kind: Kind
  behavior: string
  url: string
  interval: number | null
  payload: string[]
  node: YAMLMap
}

function readEntry(name: string, node: YAMLMap): Entry {
  return {
    name,
    kind: str(node.get('type')) === 'inline' ? 'inline' : 'http',
    behavior: str(node.get('behavior')),
    url: str(node.get('url')),
    // 0 and no interval both mean Mio's default.
    interval: num(node.get('interval')) || null,
    payload: strList(node.get('payload', true)),
    node,
  }
}

function StatusLine({ entry, state }: { entry: Entry; state: SourceState | undefined }) {
  if (!state) {
    return (
      <span className="text-muted-foreground">
        {entry.kind === 'inline' ? `直接填写 ${entry.payload.length} 行` : '等待检查…'}
      </span>
    )
  }
  const count = `${state.count.toLocaleString('zh-CN')} 条`
  const skipped = state.skipped ? ` · ${state.skipped.toLocaleString('zh-CN')} 行没用上` : ''
  switch (state.status) {
    case 'pending':
      return (
        <span className="flex items-center gap-1.5 text-muted-foreground">
          <Spinner className="size-3" />
          正在下载
        </span>
      )
    case 'error':
      return (
        <span className="flex min-w-0 items-center gap-1 text-destructive">
          <AlertCircleIcon className="size-3.5 shrink-0" />
          <span className="truncate">{state.error ?? '无法读取'}</span>
        </span>
      )
    case 'stale':
      return (
        <Tooltip content={state.error}>
          <span className="text-warning">
            {count} · 最近一次更新失败
            {state.fetched ? `，用的是 ${timeAgo(state.fetched)}的内容` : ''}
          </span>
        </Tooltip>
      )
    default:
      return (
        <span className="text-muted-foreground">
          {count}
          {state.fetched ? ` · ${timeAgo(state.fetched)}更新` : ''}
          {skipped}
        </span>
      )
  }
}

export function RuleSets({
  focus,
  onFocused,
  onShowRules,
}: {
  focus: string | null
  onFocused: () => void
  onShowRules: (filter: string) => void
}) {
  const doc = useDoc()
  const states = useEditor((s) => s.inspection?.ruleSets)
  const profileId = useEditor((s) => s.profileId)
  const [editing, setEditing] = useState<{ name: string | null; preview?: boolean } | null>(null)
  const entries = useMemo(
    () => keyedItems(doc, 'rule-providers').map((p) => readEntry(p.name, p.node)),
    [doc],
  )
  const users = useMemo(
    () => new Map(entries.map((e) => [e.name, ruleSetUsers(doc, e.name).length])),
    [doc, entries],
  )

  useEffect(() => {
    if (!focus) return
    onFocused()
    if (entries.some((e) => e.name === focus)) setEditing({ name: focus })
  }, [focus, entries, onFocused])

  const refresh = useMutation({
    mutationFn: (names: string[]) => api.refresh(useEditor.getState().text, { rules: names }),
    onSuccess: (inspection) => {
      setInspection(inspection)
      toast.success('已更新')
    },
    onError: (err) => toast.error(errorMessage(err)),
  })

  const remove = async (e: Entry) => {
    const used = ruleSetUsers(docOf(useEditor.getState().text), e.name)
    const ok = await confirm({
      title: `删除规则集合「${e.name}」？`,
      description:
        used.length > 0
          ? `有 ${used.length} 条规则在用它（${used
              .slice(0, 3)
              .map((u) => u.where)
              .join(
                '、',
              )}${used.length > 3 ? ' 等' : ''}），直接引用它的规则会一起删除；写在 AND/OR 等组合规则里的需要你再检查一下。`
          : '没有规则在用它。',
      confirm: '删除',
      destructive: true,
    })
    if (!ok) return
    const done = apply((d) => {
      removeRuleSetRules(d, e.name)
      mapOf(d, 'rule-providers')?.delete(e.name)
    }, `删除规则集合 ${e.name}`)
    if (!done) toast.error('YAML 有语法错误，请先在 YAML 页修复')
  }

  const httpNames = entries.filter((e) => e.kind === 'http').map((e) => e.name)

  return (
    <div className="mx-auto grid max-w-5xl gap-4 px-4 py-4 md:px-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="max-w-2xl text-sm text-muted-foreground">
          规则集合是一组域名、IP 或规则，规则列表里用 <Mono>RULE-SET,名称,出口</Mono>{' '}
          引用。网络地址的集合由 Mio 定时下载，编译进设备拿到的配置。
        </p>
        <div className="flex gap-2">
          {httpNames.length > 0 && (
            <Button
              variant="outline"
              size="sm"
              onClick={() => refresh.mutate(httpNames)}
              disabled={refresh.isPending}
            >
              <RefreshCwIcon className={cn(refresh.isPending && 'animate-spin')} />
              全部更新
            </Button>
          )}
          <Button size="sm" onClick={() => setEditing({ name: null })}>
            <PlusIcon />
            添加规则集合
          </Button>
        </div>
      </div>

      {entries.length === 0 ? (
        <Card>
          <Empty
            icon={<LibraryIcon />}
            title="还没有规则集合"
            action={
              <Button size="sm" onClick={() => setEditing({ name: null })}>
                <PlusIcon />
                添加规则集合
              </Button>
            }
          >
            粘贴一个规则列表的地址，或者直接填写域名。geosite、geoip
            分类不用建集合，在规则列表里添加 GEOSITE、GEOIP 规则即可。
          </Empty>
        </Card>
      ) : (
        <Card className="divide-y overflow-hidden">
          {entries.map((e) => {
            const used = users.get(e.name) ?? 0
            return (
              <div key={e.name} className="group flex items-center gap-3 px-4 py-3">
                <div className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground [&_svg]:size-4">
                  {e.kind === 'http' ? <GlobeIcon /> : <ListIcon />}
                </div>
                <button
                  type="button"
                  className="grid min-w-0 flex-1 gap-0.5 text-left"
                  onClick={() => setEditing({ name: e.name })}
                >
                  <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                    <span className="truncate font-medium">{e.name}</span>
                    <Badge variant="secondary">
                      {BEHAVIOR[e.behavior as Behavior]?.label ?? (e.behavior || '未设置类型')}
                    </Badge>
                    {states?.[e.name]?.format && (
                      <Badge variant="outline">{states[e.name]?.format}</Badge>
                    )}
                    {used === 0 && <Badge variant="warning">没有规则在用</Badge>}
                  </div>
                  <div className="flex min-w-0 items-center gap-2 text-xs">
                    {e.kind === 'http' && (
                      <span className="truncate text-muted-foreground">{urlLabel(e.url)}</span>
                    )}
                    <span className="shrink-0">
                      <StatusLine entry={e} state={states?.[e.name]} />
                    </span>
                  </div>
                </button>
                {used > 0 && (
                  <Button
                    variant="ghost"
                    size="xs"
                    className="text-muted-foreground"
                    onClick={() => onShowRules(`RULE-SET,${e.name}`)}
                  >
                    {used} 条规则
                  </Button>
                )}
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button variant="ghost" size="icon-xs" aria-label="更多操作">
                      <MoreHorizontalIcon />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent>
                    <DropdownMenuItem onSelect={() => setEditing({ name: e.name })}>
                      <PencilIcon />
                      编辑
                    </DropdownMenuItem>
                    <DropdownMenuItem onSelect={() => setEditing({ name: e.name, preview: true })}>
                      <ListChecksIcon />
                      查看解析结果
                    </DropdownMenuItem>
                    {e.kind === 'http' && (
                      <DropdownMenuItem onSelect={() => refresh.mutate([e.name])}>
                        <RefreshCwIcon />
                        立即更新
                      </DropdownMenuItem>
                    )}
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
            )
          })}
        </Card>
      )}

      <Dialog open={editing !== null} onOpenChange={(o) => !o && setEditing(null)}>
        {editing && (
          <RuleSetSheet
            key={editing.name ?? '+'}
            name={editing.name}
            showPreview={editing.preview ?? false}
            onDone={() => setEditing(null)}
          />
        )}
      </Dialog>
    </div>
  )
}

// ---------------------------------------------------------------------------

interface Form {
  name: string
  kind: Kind
  url: string
  behavior: Behavior
  interval: string
  payload: string
  /** New sets only: also add "RULE-SET,name,target". */
  target: string
}

function initialForm(doc: Doc, name: string | null): Form {
  const found = name ? findKeyed(doc, 'rule-providers', name) : null
  if (!found) {
    return {
      name: '',
      kind: 'http',
      url: '',
      behavior: 'domain',
      interval: '86400',
      payload: '',
      target: '',
    }
  }
  const e = readEntry(found.name, found.node)
  return {
    name: e.name,
    kind: e.kind,
    url: e.url,
    behavior: isBehavior(e.behavior) ? e.behavior : 'domain',
    interval: e.interval === null ? '' : String(e.interval),
    payload: e.payload.join('\n'),
    target: '',
  }
}

function validate(f: Form, taken: string[]): Partial<Record<keyof Form, string>> {
  const errors: Partial<Record<keyof Form, string>> = {}
  if (!f.name.trim()) errors.name = '请填写名称'
  else if (taken.includes(f.name.trim())) errors.name = '已有同名的规则集合'
  else if (/[,()]/.test(f.name)) errors.name = '名称里不能有逗号或括号，规则会读错'
  if (f.kind === 'http' && !/^https?:\/\/\S+$/.test(f.url.trim()))
    errors.url = '请填写 http(s) 开头的地址'
  if (f.kind === 'inline' && !f.payload.trim()) errors.payload = '至少写一行'
  return errors
}

function RuleSetSheet({
  name,
  showPreview,
  onDone,
}: {
  name: string | null
  showPreview: boolean
  onDone: () => void
}) {
  const doc = useDoc()
  const [form, setForm] = useState<Form>(() => initialForm(doc, name))
  const [touched, setTouched] = useState(false)
  // A new set takes the behavior that suits its content until one is picked.
  const [picked, setPicked] = useState(Boolean(name))
  // The saved settings the form leaves alone, such as a header.
  const [saved] = useState(
    () => findKeyed(doc, 'rule-providers', name ?? '')?.node.toJSON() as Record<string, unknown>,
  )
  const taken = useMemo(
    () =>
      keyedItems(doc, 'rule-providers')
        .map((p) => p.name)
        .filter((n) => n !== name),
    [doc, name],
  )
  const errors = validate(form, taken)
  const valid = Object.keys(errors).length === 0
  const set = <K extends keyof Form>(key: K, v: Form[K]) => setForm((f) => ({ ...f, [key]: v }))

  const pickBehavior = (behavior: Behavior) => {
    setPicked(true)
    set('behavior', behavior)
  }
  const fitBehavior = useCallback((behavior: Behavior) => setForm((f) => ({ ...f, behavior })), [])
  const ready = form.kind === 'http' ? !errors.url : form.payload.trim() !== ''
  const provider = ready ? previewProvider(saved, form) : null

  const previewRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (showPreview) previewRef.current?.scrollIntoView({ block: 'start' })
  }, [showPreview])

  const save = () => {
    setTouched(true)
    if (!valid) return
    const finalName = form.name.trim()
    const ok = apply(
      (d) => {
        const map = ensureMap(d, 'rule-providers')
        if (name && name !== finalName) renameRuleSet(d, name, finalName)
        let node = findKeyed(d, 'rule-providers', finalName)?.node
        if (!node) {
          const flow =
            map.items.length > 0 && map.items.every((p) => isMap(p.value) && p.value.flow)
          node = d.createNode({}, { flow }) as YAMLMap
          map.set(finalName, node)
        }
        setValue(d, node, 'type', form.kind)
        setValue(d, node, 'behavior', form.behavior)
        // Mio recognizes the format of the content itself.
        setValue(d, node, 'format', undefined)
        setValue(d, node, 'url', form.kind === 'http' ? form.url.trim() : undefined)
        // Where a device cached the download; nothing downloads there now.
        setValue(d, node, 'path', undefined)
        setValue(
          d,
          node,
          'interval',
          form.kind === 'http' && form.interval !== '' ? Number(form.interval) : undefined,
        )
        setValue(
          d,
          node,
          'payload',
          form.kind === 'inline' ? payloadLines(form.payload) : undefined,
        )
        if (!name && form.target) {
          const seq = ensureSeq(d, 'rules')
          const current = readRows(seq)
          const raw = `RULE-SET,${finalName},${form.target}${form.behavior === 'ipcidr' ? ',no-resolve' : ''}`
          insertRules(current, [raw])
          writeRows(seq, current)
        }
      },
      name ? `编辑规则集合 ${finalName}` : `添加规则集合 ${finalName}`,
    )
    if (!ok) {
      toast.error('YAML 有语法错误，请先在 YAML 页修复')
      return
    }
    toast.success(name ? '已保存' : form.target ? '已添加规则集合和规则' : '已添加规则集合')
    onDone()
  }

  return (
    <SheetContent className="lg:max-w-5xl">
      <SheetLayout
        title={name ? `编辑规则集合「${name}」` : '添加规则集合'}
        description={name ? '改名会同步更新引用它的规则。' : undefined}
        footer={
          <>
            <Button variant="outline" onClick={onDone}>
              取消
            </Button>
            <Button onClick={save} disabled={touched && !valid}>
              {name ? '保存' : '添加'}
            </Button>
          </>
        }
      >
        <div className="grid gap-6 lg:grid-cols-[minmax(0,22rem)_minmax(0,1fr)]">
          <form
            className="grid content-start gap-5"
            onSubmit={(e) => {
              e.preventDefault()
              save()
            }}
          >
            <Field label="名称" error={touched && errors.name}>
              <Input
                value={form.name}
                onChange={(e) => set('name', e.target.value)}
                placeholder="例如 netflix"
                autoFocus={Boolean(name) && !showPreview}
              />
            </Field>

            <Field label="来源">
              <Segmented
                value={form.kind}
                onChange={(v) => set('kind', v)}
                options={[
                  { value: 'http', label: '网络地址' },
                  { value: 'inline', label: '直接填写' },
                ]}
              />
            </Field>

            {form.kind === 'http' ? (
              <Field
                label="地址"
                error={touched && errors.url}
                hint="Surge、Quantumult X、Clash 等格式的规则列表都可以，Mio 定时下载并转换成 Mihomo 的写法编译进配置，设备不用访问这个地址。"
              >
                <Input
                  value={form.url}
                  onChange={(e) => set('url', e.target.value)}
                  placeholder="https://…"
                />
              </Field>
            ) : (
              <Field
                label="内容"
                error={touched && errors.payload}
                hint="每行一条。可以直接粘贴 Surge、Quantumult X、Clash 等格式的规则，Mio 会转换成 Mihomo 的写法。"
              >
                <Textarea
                  value={form.payload}
                  onChange={(e) => set('payload', e.target.value)}
                  className="min-h-40 font-mono text-[12.5px]"
                  spellCheck={false}
                  placeholder={
                    form.behavior === 'domain'
                      ? '+.example.com\nexample.org'
                      : form.behavior === 'ipcidr'
                        ? '1.1.1.0/24'
                        : 'DOMAIN-SUFFIX,example.com'
                  }
                />
              </Field>
            )}

            <Field
              label="内容类型"
              hint={
                picked
                  ? BEHAVIOR[form.behavior].hint
                  : `${BEHAVIOR[form.behavior].hint}。Mio 会按内容自动选择`
              }
            >
              <Segmented
                value={form.behavior}
                onChange={pickBehavior}
                options={BEHAVIORS.map((b) => ({ value: b, label: BEHAVIOR[b].label }))}
              />
            </Field>

            {form.kind === 'http' && (
              <Field label="Mio 多久更新一次" hint="设备下次更新配置时拿到新的内容。">
                <Select
                  value={form.interval}
                  onChange={(v) => set('interval', v)}
                  options={
                    INTERVALS.some((i) => i.value === form.interval) || form.interval === ''
                      ? INTERVALS
                      : [...INTERVALS, { value: form.interval, label: `每 ${form.interval} 秒` }]
                  }
                  placeholder="每天"
                />
              </Field>
            )}

            {!name && (
              <div className="grid gap-3 rounded-lg border p-3">
                <p className="text-sm font-medium">
                  同时添加一条规则
                  <span className="ml-1.5 font-normal text-muted-foreground">
                    加在规则列表最前面
                  </span>
                </p>
                <div className="flex flex-wrap items-center gap-2 text-sm">
                  <span className="text-muted-foreground">命中后走</span>
                  <OutboundPicker
                    value={form.target}
                    onChange={(v) => set('target', v)}
                    className="w-44"
                    placeholder="不添加"
                  />
                </div>
                {form.target && (
                  <Mono className="text-xs text-muted-foreground">
                    RULE-SET,{form.name || '名称'},{form.target}
                    {form.behavior === 'ipcidr' ? ',no-resolve' : ''}
                  </Mono>
                )}
              </div>
            )}
            <button type="submit" hidden />
          </form>

          <div ref={previewRef} className="min-w-0 scroll-mt-4 lg:sticky lg:top-0 lg:self-start">
            <RuleSetPreview
              provider={provider}
              behavior={form.behavior}
              onBehavior={picked ? pickBehavior : fitBehavior}
              autoFit={!picked}
            />
          </div>
        </div>
      </SheetLayout>
    </SheetContent>
  )
}
