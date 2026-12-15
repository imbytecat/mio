import { useMutation, useQuery } from '@tanstack/react-query'
import {
  AlertCircleIcon,
  FileIcon,
  GlobeIcon,
  LibraryIcon,
  ListIcon,
  MoreHorizontalIcon,
  PencilIcon,
  PlusIcon,
  RefreshCwIcon,
  SquareCodeIcon,
  Trash2Icon,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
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
import { readRows, writeRows, type RuleRow } from '@/lib/rules'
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
  seqOf,
  setValue,
  str,
  strList,
  uniqueName,
  type Doc,
} from '@/lib/yaml'
import { apply, docOf, setInspection, useDoc, useEditor } from '@/store/editor'

import { insertAt, usePosition } from './quick-add'

type Kind = 'http' | 'file' | 'inline'
type Behavior = 'domain' | 'ipcidr' | 'classical'
type Format = 'yaml' | 'text' | 'mrs'

const BEHAVIOR: Record<Behavior, { label: string; hint: string }> = {
  domain: { label: '域名', hint: '每行一个域名，+.example.com 同时包含子域名' },
  ipcidr: { label: 'IP 段', hint: '每行一个 IP 段，例如 1.1.1.0/24' },
  classical: { label: '完整规则', hint: '每行一条不带出口的规则，例如 DOMAIN-SUFFIX,example.com' },
}

const FORMAT_LABEL: Record<Format, string> = { yaml: 'YAML', text: '文本', mrs: 'MRS' }

const INTERVALS = [
  { value: '3600', label: '每小时' },
  { value: '43200', label: '每 12 小时' },
  { value: '86400', label: '每天' },
  { value: '604800', label: '每周' },
  { value: '0', label: '不自动更新' },
]

const LIBRARY = 'https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@meta/geo'
const GEOIP_CODES = [
  'cn',
  'private',
  'telegram',
  'google',
  'netflix',
  'facebook',
  'twitter',
  'cloudflare',
  'cloudfront',
  'fastly',
]

function guessFormat(url: string): Format | null {
  const path = (url.split(/[?#]/)[0] ?? '').toLowerCase()
  if (path.endsWith('.mrs')) return 'mrs'
  if (path.endsWith('.yaml') || path.endsWith('.yml')) return 'yaml'
  if (/\.(txt|list|conf)$/.test(path)) return 'text'
  return null
}

function guessBehavior(url: string): Behavior | null {
  const path = (url.split(/[?#]/)[0] ?? '').toLowerCase()
  if (/geoip|cidr|\/ip\//.test(path)) return 'ipcidr'
  if (/geosite|domain/.test(path)) return 'domain'
  if (path.endsWith('.list')) return 'classical'
  return null
}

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
  format: Format
  url: string
  path: string
  interval: number | null
  proxy: string
  payload: string[]
  node: YAMLMap
}

function readEntry(name: string, node: YAMLMap): Entry {
  const kind = str(node.get('type'))
  return {
    name,
    kind: kind === 'file' || kind === 'inline' ? kind : 'http',
    behavior: str(node.get('behavior')),
    format: (['yaml', 'text', 'mrs'] as const).find((f) => f === str(node.get('format'))) ?? 'yaml',
    url: str(node.get('url')),
    path: str(node.get('path')),
    interval: num(node.get('interval')),
    proxy: str(node.get('proxy')),
    payload: strList(node.get('payload', true)),
    node,
  }
}

function StatusLine({ entry, state }: { entry: Entry; state: SourceState | undefined }) {
  if (entry.kind === 'inline') {
    return <span className="text-muted-foreground">内联 {entry.payload.length} 条</span>
  }
  if (!state) return <span className="text-muted-foreground">等待检查…</span>
  const count = `${state.count.toLocaleString('zh-CN')} 条`
  switch (state.status) {
    case 'pending':
      return (
        <span className="flex items-center gap-1.5 text-muted-foreground">
          <Spinner className="size-3" />
          正在下载
        </span>
      )
    case 'file':
      return <span className="text-muted-foreground">设备上的本地文件，面板里看不到内容</span>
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
          {state.skipped ? ` · ${state.skipped} 条无法识别` : ''}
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
  const [editing, setEditing] = useState<{ name: string | null } | null>(null)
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
          规则集合是一组域名、IP 或规则，单独下载和更新。规则列表里用{' '}
          <Mono>RULE-SET,名称,出口</Mono> 来引用它。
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
            可以直接从 MetaCubeX 规则库选一个分类，比如 netflix、openai 或 cn。
          </Empty>
        </Card>
      ) : (
        <Card className="divide-y overflow-hidden">
          {entries.map((e) => {
            const used = users.get(e.name) ?? 0
            return (
              <div key={e.name} className="group flex items-center gap-3 px-4 py-3">
                <div className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground [&_svg]:size-4">
                  {e.kind === 'http' ? (
                    <GlobeIcon />
                  ) : e.kind === 'file' ? (
                    <FileIcon />
                  ) : (
                    <ListIcon />
                  )}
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
                    {e.kind !== 'inline' && (
                      <Badge variant="outline">{FORMAT_LABEL[e.format]}</Badge>
                    )}
                    {used === 0 && <Badge variant="warning">没有规则在用</Badge>}
                  </div>
                  <div className="flex min-w-0 items-center gap-2 text-xs">
                    {e.kind === 'http' && (
                      <span className="truncate text-muted-foreground">{urlLabel(e.url)}</span>
                    )}
                    {e.kind === 'file' && (
                      <Mono className="truncate text-xs text-muted-foreground">{e.path}</Mono>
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
  path: string
  behavior: Behavior
  format: Format
  interval: string
  proxy: string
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
      path: '',
      behavior: 'domain',
      format: 'yaml',
      interval: '86400',
      proxy: '',
      payload: '',
      target: '',
    }
  }
  const e = readEntry(found.name, found.node)
  return {
    name: e.name,
    kind: e.kind,
    url: e.url,
    path: e.path,
    behavior:
      (['domain', 'ipcidr', 'classical'] as const).find((b) => b === e.behavior) ?? 'domain',
    format: e.format,
    interval: e.interval === null ? '' : String(e.interval),
    proxy: e.proxy,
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
  if (f.kind === 'file' && !f.path.trim()) errors.path = '请填写设备上的文件路径'
  if (f.kind === 'inline' && !f.payload.trim()) errors.payload = '至少写一行'
  if (f.kind !== 'inline' && f.format === 'mrs' && f.behavior === 'classical')
    errors.format = 'MRS 格式只支持域名或 IP 段'
  return errors
}

function RuleSetSheet({ name, onDone }: { name: string | null; onDone: () => void }) {
  const doc = useDoc()
  const [form, setForm] = useState<Form>(() => initialForm(doc, name))
  const [touched, setTouched] = useState(false)
  const rows = useMemo(() => readRows(seqOf(doc, 'rules')), [doc])
  const { position, setPosition, options: positions } = usePosition(rows)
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

  const setURL = (url: string) => {
    setForm((f) => ({
      ...f,
      url,
      format: guessFormat(url) ?? f.format,
      behavior: guessBehavior(url) ?? f.behavior,
    }))
  }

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
        setValue(
          d,
          node,
          'format',
          form.kind === 'inline' || form.format === 'yaml' ? undefined : form.format,
        )
        setValue(d, node, 'url', form.kind === 'http' ? form.url.trim() : undefined)
        setValue(
          d,
          node,
          'path',
          form.kind === 'inline' ? undefined : form.path.trim() || undefined,
        )
        setValue(
          d,
          node,
          'interval',
          form.kind === 'http' && form.interval !== '' ? Number(form.interval) : undefined,
        )
        setValue(d, node, 'proxy', form.kind === 'http' ? form.proxy || undefined : undefined)
        setValue(
          d,
          node,
          'payload',
          form.kind === 'inline'
            ? form.payload
                .split('\n')
                .map((l) => l.trim())
                .filter(Boolean)
            : undefined,
        )
        if (!name && form.target) {
          const seq = ensureSeq(d, 'rules')
          const current = readRows(seq)
          const raw = `RULE-SET,${finalName},${form.target}${form.behavior === 'ipcidr' ? ',no-resolve' : ''}`
          const added: RuleRow = { kind: 'rule', id: 'new', raw, note: '', index: -1, node: null }
          current.splice(insertAt(current, position), 0, added)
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
    <SheetContent>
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
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            save()
          }}
        >
          {!name && (
            <Library
              onPick={(f) => setForm((cur) => ({ ...cur, ...f, name: uniqueName(f.name, taken) }))}
            />
          )}

          <Field label="名称" error={touched && errors.name}>
            <Input
              value={form.name}
              onChange={(e) => set('name', e.target.value)}
              placeholder="例如 netflix"
              autoFocus={Boolean(name)}
            />
          </Field>

          <Field label="来源">
            <Segmented
              value={form.kind}
              onChange={(v) => set('kind', v)}
              options={[
                { value: 'http', label: '网络地址' },
                { value: 'inline', label: '直接填写' },
                { value: 'file', label: '设备上的文件' },
              ]}
            />
          </Field>

          {form.kind === 'http' && (
            <Field
              label="地址"
              error={touched && errors.url}
              hint="设备会自己下载这个地址；Mio 也会下载一份，用来显示条数和测试规则。"
            >
              <Input
                value={form.url}
                onChange={(e) => setURL(e.target.value)}
                placeholder="https://…"
              />
            </Field>
          )}
          {form.kind === 'file' && (
            <Field label="文件路径" error={touched && errors.path} hint="相对 Mihomo 的工作目录。">
              <Input
                value={form.path}
                onChange={(e) => set('path', e.target.value)}
                placeholder="./rules/my.yaml"
              />
            </Field>
          )}

          <Field label="内容类型" hint={BEHAVIOR[form.behavior].hint}>
            <Segmented
              value={form.behavior}
              onChange={(v) => set('behavior', v)}
              options={(Object.keys(BEHAVIOR) as Behavior[]).map((b) => ({
                value: b,
                label: BEHAVIOR[b].label,
              }))}
            />
          </Field>

          {form.kind === 'inline' ? (
            <Field label="内容" error={touched && errors.payload}>
              <Textarea
                value={form.payload}
                onChange={(e) => set('payload', e.target.value)}
                className="min-h-40 font-mono text-[12.5px]"
                placeholder={
                  form.behavior === 'domain'
                    ? '+.example.com\nexample.org'
                    : form.behavior === 'ipcidr'
                      ? '1.1.1.0/24'
                      : 'DOMAIN-SUFFIX,example.com'
                }
              />
            </Field>
          ) : (
            <Field label="文件格式" error={touched && errors.format}>
              <Segmented
                value={form.format}
                onChange={(v) => set('format', v)}
                options={(Object.keys(FORMAT_LABEL) as Format[]).map((f) => ({
                  value: f,
                  label: FORMAT_LABEL[f],
                }))}
              />
            </Field>
          )}

          {form.kind === 'http' && (
            <div className="grid items-start gap-5 sm:grid-cols-2">
              <Field label="自动更新">
                <Select
                  value={form.interval}
                  onChange={(v) => set('interval', v)}
                  options={
                    INTERVALS.some((i) => i.value === form.interval) || form.interval === ''
                      ? INTERVALS
                      : [...INTERVALS, { value: form.interval, label: `每 ${form.interval} 秒` }]
                  }
                  placeholder="不自动更新"
                />
              </Field>
              <Field label="通过哪个出口下载" hint="留空即直连。">
                <OutboundPicker
                  value={form.proxy}
                  onChange={(v) => set('proxy', v)}
                  include={['groups', 'builtins']}
                  placeholder="直连"
                />
              </Field>
            </div>
          )}

          {!name && (
            <div className="grid gap-3 rounded-lg border p-3">
              <p className="text-sm font-medium">同时添加一条规则</p>
              <div className="flex flex-wrap items-center gap-2 text-sm">
                <span className="text-muted-foreground">命中后走</span>
                <OutboundPicker
                  value={form.target}
                  onChange={(v) => set('target', v)}
                  className="w-44"
                  placeholder="不添加"
                />
                {form.target && (
                  <Select
                    value={position}
                    onChange={setPosition}
                    options={positions}
                    className="w-48"
                  />
                )}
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
      </SheetLayout>
    </SheetContent>
  )
}

/** Fills the form from the MetaCubeX rule library. */
function Library({ onPick }: { onPick: (f: Partial<Form> & { name: string }) => void }) {
  const [lib, setLib] = useState<'geosite' | 'geoip'>('geosite')
  const [code, setCode] = useState('')
  const codes = useQuery({
    queryKey: ['geosite-codes'],
    queryFn: () => api.geosite(),
    enabled: lib === 'geosite',
    staleTime: Infinity,
    refetchInterval: (q) => (q.state.data?.error ? 3000 : false),
  })
  const suggestions = lib === 'geosite' ? (codes.data?.codes ?? []) : GEOIP_CODES
  const pick = () => {
    const c = code.trim().toLowerCase()
    if (!c) return
    onPick({
      name: c,
      kind: 'http',
      url: `${LIBRARY}/${lib}/${c}.mrs`,
      behavior: lib === 'geosite' ? 'domain' : 'ipcidr',
      format: 'mrs',
      interval: '86400',
    })
    setCode('')
  }
  return (
    <div className="grid gap-2 rounded-lg border bg-muted/40 p-3">
      <div className="flex items-center justify-between gap-2">
        <span className="text-sm font-medium">从 MetaCubeX 规则库选择</span>
        <Segmented
          size="sm"
          value={lib}
          onChange={setLib}
          options={[
            { value: 'geosite', label: '域名分类' },
            { value: 'geoip', label: 'IP 分类' },
          ]}
        />
      </div>
      <div className="flex gap-2">
        <Input
          list="mio-rule-library"
          value={code}
          onChange={(e) => setCode(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              pick()
            }
          }}
          placeholder={lib === 'geosite' ? '例如 netflix、openai、github' : '例如 telegram、cn'}
          className="bg-card"
        />
        <Button variant="secondary" onClick={pick} disabled={!code.trim()}>
          填入
        </Button>
      </div>
      <datalist id="mio-rule-library">
        {suggestions.map((c) => (
          <option key={c} value={c} />
        ))}
      </datalist>
      {lib === 'geosite' && codes.data?.error && (
        <p className="text-xs text-muted-foreground">{codes.data.error}</p>
      )}
    </div>
  )
}
