import { useMutation, useQuery } from '@tanstack/react-query'
import {
  ChevronRightIcon,
  PencilIcon,
  PencilLineIcon,
  PlusIcon,
  Trash2Icon,
  XIcon,
} from 'lucide-react'
import { useMemo, useRef, useState, type ReactNode } from 'react'
import { toast } from 'sonner'

import { OutboundPicker } from '@/components/outbound-picker'
import { GroupChecklist } from '@/components/proxies/group-checklist'
import { address, groupInfos, nameFromURL, typeLabel } from '@/components/proxies/helpers'
import { RegionChips } from '@/components/region-chips'
import { Button } from '@/components/ui/button'
import { SheetContent, SheetLayout } from '@/components/ui/dialog'
import { Field, Input, Textarea } from '@/components/ui/input'
import { Select, Switch, Tooltip } from '@/components/ui/menu'
import { Mono } from '@/components/ui/misc'
import { api, ApiError, errorMessage } from '@/lib/api'
import { queryClient } from '@/lib/query'
import type { Source, SourceKind } from '@/lib/types'
import { cn } from '@/lib/utils'
import { keyedItems, outboundNames, uniqueName } from '@/lib/yaml'
import { apply, refreshInspection, useDoc, useEditor } from '@/store/editor'

import {
  changed,
  checkDraft,
  customDownload,
  formOf,
  INTERVALS,
  newKey,
  newNodeText,
  processes,
  readUse,
  sameSpec,
  SETTABLE,
  specOf,
  validateForm,
  validateUse,
  validURL,
  withDraft,
  writeRef,
  type Draft,
  type SetNode,
  type SourceForm,
  type UseForm,
} from './model'
import { NODE_EDITOR, NodeEditor, PasteBox } from './node-editor'
import { NodesPreview } from './preview'

/** Where a new set starts: the box to paste into, or a node to write. */
export type Start = 'paste' | 'write'

/** What the sheet edits. */
export interface SheetTarget {
  /** The source of the library; null to add one. */
  source: Source | null
  kind: SourceKind
  /** Prefills the link of a new subscription. */
  url?: string
  start?: Start
  /**
   * Opened from a profile: the provider that uses the source there, or that
   * waits for a new one; null when the profile does not use it yet.
   * Undefined on the library page.
   */
  provider?: string | null
}

function Collapsible({
  open,
  onToggle,
  title,
  summary,
  children,
}: {
  open: boolean
  onToggle: () => void
  title: string
  summary: string
  children: ReactNode
}) {
  return (
    <div className="grid gap-4 border-t pt-4">
      <button
        type="button"
        onClick={onToggle}
        className="flex items-center gap-1.5 text-left text-sm font-medium"
        aria-expanded={open}
      >
        <ChevronRightIcon
          className={cn(
            'size-4 shrink-0 text-muted-foreground transition-transform',
            open && 'rotate-90',
          )}
        />
        {title}
        <span className="truncate text-xs font-normal text-muted-foreground">{summary}</span>
      </button>
      {open && <div className="grid gap-5">{children}</div>}
    </div>
  )
}

const SET_OPTIONS = [
  { value: 'keep', label: '保持原样' },
  { value: 'on', label: '全部开启' },
  { value: 'off', label: '全部关闭' },
] as const

const FLAG_OPTIONS = [
  { value: 'keep', label: '保持原样' },
  { value: 'add', label: '加上', hint: '按名称里的地区加上，原来的旗帜不对就换掉' },
  { value: 'remove', label: '去掉' },
] as const

/**
 * Says what saving did. The preview downloads with the same request as the
 * saved subscription, so its nodes are usually there already.
 */
function announce(saved: Source, edited: boolean) {
  const subscription = saved.kind === 'subscription'
  const done = edited
    ? '已保存'
    : subscription
      ? `已添加订阅「${saved.name}」`
      : `已添加「${saved.name}」`
  const st = saved.state
  if (!subscription) toast.success(done)
  else if (st.status === 'error')
    toast.warning(`${done}，但节点没下载下来：${st.error || '原因不明'}`)
  else if (st.status === 'pending' || st.refreshing) toast.success(`${done}，正在下载节点…`)
  else if (edited) toast.success(done)
  else toast.success(`${done}，${st.count.toLocaleString('zh-CN')} 个节点`)
}

/** Library editing invalidates what pages show about sources. */
export function sourcesChanged() {
  void queryClient.invalidateQueries({ queryKey: ['sources'] })
  if (useEditor.getState().profileId) void refreshInspection()
}

/**
 * Adds or edits a source of the library, with what devices get previewed
 * next to the form. Opened from a profile, it also sets how the profile
 * uses the source.
 */
export function SourceSheet({
  target,
  onDone,
  onSubscribe,
}: {
  target: SheetTarget
  onDone: () => void
  /** A subscription link was pasted where nodes were expected. */
  onSubscribe: (url: string) => void
}) {
  const { source, kind, provider } = target
  const inProfile = provider !== undefined
  const doc = useDoc()
  const profileName = useEditor((s) => s.name)
  const library = useQuery({ queryKey: ['sources'], queryFn: api.sources })
  const groups = useMemo(() => (inProfile ? groupInfos(doc) : []), [doc, inProfile])
  const others = useMemo(
    () => (library.data ?? []).filter((s) => s.id !== source?.id).map((s) => s.name),
    [library.data, source],
  )
  const profile = useMemo(
    () =>
      inProfile
        ? {
            providers: keyedItems(doc, 'proxy-providers')
              .map((p) => p.name)
              .filter((n) => n !== provider),
            groups: outboundNames(doc).groups,
          }
        : null,
    [doc, inProfile, provider],
  )
  const taken = useMemo(
    () => [...others, ...(profile ? [...profile.providers, ...profile.groups] : [])],
    [others, profile],
  )

  const [initial] = useState<SourceForm>(() => {
    const f = formOf(source, kind, target.url ?? '', taken)
    // A provider waiting for a source keeps its name, as its groups and rules use it.
    return !source && provider && !taken.includes(provider) ? { ...f, name: provider } : f
  })
  const [form, setForm] = useState<SourceForm>(initial)
  const [initialUse] = useState<UseForm>(() => readUse(doc, provider ?? null, groups))
  const [use, setUseForm] = useState<UseForm>(initialUse)
  const [nameTouched, setNameTouched] = useState(Boolean(source) || initial.name === provider)
  const [touched, setTouched] = useState(false)
  const [processing, setProcessing] = useState(() => processes(initial))
  const [downloading, setDownloading] = useState(() => customDownload(initial))
  const [advanced, setAdvanced] = useState(() => Boolean(initialUse.dialer) || initialUse.hcEnable)
  const [nameError, setNameError] = useState<string | null>(null)
  const [draft, setDraft] = useState<Draft | null>(() => {
    if (target.start !== 'write') return null
    const text = newNodeText(initial.nodes.map((n) => n.summary.name))
    return { key: null, text, original: text, touched: false }
  })
  const nodeList = useRef<HTMLDivElement>(null)
  const writeButton = useRef<HTMLButtonElement>(null)

  // What is typed in the editor counts without 完成, as the preview shows.
  const draftCheck = useMemo(() => draft && checkDraft(draft, form.nodes), [draft, form.nodes])
  const nodes = useMemo(
    () => withDraft(form.nodes, draft, draftCheck),
    [form.nodes, draft, draftCheck],
  )
  const current = useMemo(() => (nodes === form.nodes ? form : { ...form, nodes }), [form, nodes])
  const draftBroken = changed(draft) && draftCheck !== null && 'error' in draftCheck

  const errors = {
    ...validateForm(current, others, profile),
    ...(inProfile ? validateUse(use) : {}),
  }
  if (draftBroken) errors.nodes = '正在编辑的节点还有错误，改好或者取消编辑后再保存'
  if (nameError && !errors.name) errors.name = nameError
  const valid = Object.keys(errors).length === 0
  const set = <K extends keyof SourceForm>(key: K, v: SourceForm[K]) =>
    setForm((f) => ({ ...f, [key]: v }))
  const setUse = <K extends keyof UseForm>(key: K, v: UseForm[K]) =>
    setUseForm((u) => ({ ...u, [key]: v }))
  const show = (key: keyof typeof errors) => (touched ? errors[key] : undefined)
  const subscription = form.kind === 'subscription'
  const spec = useMemo(() => specOf(current), [current])
  const names = nodes.map((n) => n.summary.name)
  // Other profiles see what changes here.
  const sharedWith = (source?.users ?? []).filter((u) => !inProfile || u !== profileName)

  const setURL = (url: string) => {
    setNameError(null)
    setForm((f) => {
      const next = { ...f, url }
      if (!nameTouched) {
        const base = nameFromURL(url)
        next.name = base ? uniqueName(base, taken) : ''
      }
      return next
    })
  }

  // Focus goes back where the editor was opened from.
  const refocus = (key: number | null) =>
    requestAnimationFrame(() =>
      (key === null
        ? writeButton.current
        : nodeList.current?.querySelector<HTMLElement>(`[data-node-key="${key}"]`)
      )?.focus(),
    )

  /** Puts the draft into the set; returns the key it has there. */
  const commit = (d: Draft, node: SetNode) => {
    const key = d.key ?? newKey()
    setForm((f) => ({
      ...f,
      nodes:
        d.key === null
          ? [...f.nodes, { ...node, key }]
          : f.nodes.map((n) => (n.key === key ? { ...node, key } : n)),
    }))
    return key
  }

  // A draft with mistakes stays open until it is fixed or cancelled.
  const settle = (): boolean => {
    if (!changed(draft)) return true
    if (draftCheck && 'node' in draftCheck) {
      commit(draft, draftCheck.node)
      return true
    }
    setDraft({ ...draft, touched: true })
    nodeList.current?.querySelector<HTMLElement>(`${NODE_EDITOR} .cm-content`)?.focus()
    return false
  }

  const openDraft = (key: number | null) => {
    if (draft?.key === key || !settle()) return
    const text = form.nodes.find((n) => n.key === key)?.text ?? newNodeText(names)
    setDraft({ key, text, original: text, touched: false })
  }

  const saveDraft = () => {
    if (!draft) return
    if (!draftCheck || !('node' in draftCheck)) {
      setDraft({ ...draft, touched: true })
      return
    }
    const key = commit(draft, draftCheck.node)
    setDraft(null)
    refocus(key)
  }

  const cancelDraft = () => {
    if (!draft) return
    setDraft(null)
    refocus(draft.key)
  }

  const what = subscription ? '订阅' : '手动节点'
  const save = useMutation({
    mutationFn: async (): Promise<Source> => {
      if (!source) return api.createSource(spec)
      if (sameSpec(spec, specOf(initial))) return source
      return api.updateSource(source.id, spec)
    },
    onSuccess: (saved) => {
      const name = saved.name
      if (inProfile) {
        const label = source ? `编辑${what} ${name}` : `添加${what} ${name}`
        // The source exists either way; only this profile's use of it can fail.
        if (!apply((d) => writeRef(d, provider ?? null, name, saved.id, use, groups), label)) {
          toast.error('已存进订阅库，但 YAML 有语法错误，没能加进这份配置')
        }
      }
      sourcesChanged()
      announce(saved, Boolean(source))
      onDone()
    },
    onError: (err) => {
      if (err instanceof ApiError && err.status === 409) {
        setNameError(err.message)
        return
      }
      toast.error(errorMessage(err))
    },
  })

  const submit = () => {
    setTouched(true)
    if (draftBroken) setDraft({ ...draft, touched: true })
    if (!valid) {
      if (errors.headers) setProcessing(true)
      if (errors.hcInterval || errors.hcTimeout) setAdvanced(true)
      return
    }
    save.mutate()
  }

  const intervalOptions =
    form.interval === '' || INTERVALS.some((i) => i.value === form.interval)
      ? INTERVALS
      : [...INTERVALS, { value: form.interval, label: `每 ${form.interval} 秒` }]

  const renameRows = form.renames
  const editor = draft && draftCheck && (
    <NodeEditor
      key={draft.key ?? 'new'}
      draft={draft}
      check={draftCheck}
      onChange={(text) => setDraft((d) => d && { ...d, text })}
      onSave={saveDraft}
      onCancel={cancelDraft}
    />
  )

  return (
    <SheetContent
      className="lg:max-w-4xl"
      onEscapeKeyDown={(e) => {
        // Escape leaves the node being edited, then the sheet.
        const at = e.target instanceof Element ? e.target : null
        if (!at?.closest(NODE_EDITOR)) return
        e.preventDefault()
        // CodeMirror's search panel closes itself.
        if (!at.closest('.cm-panels')) cancelDraft()
      }}
    >
      <SheetLayout
        title={
          source
            ? subscription
              ? `编辑订阅「${source.name}」`
              : `编辑「${source.name}」`
            : provider
              ? subscription
                ? `为「${provider}」添加订阅`
                : `为「${provider}」新建一组手动节点`
              : subscription
                ? '添加订阅'
                : '新建一组手动节点'
        }
        description={
          source
            ? inProfile
              ? '订阅链接、筛选和改名存在订阅库里，所有用到它的配置共用。'
              : '所有用到它的配置都跟着变，设备下次更新时拿到，不需要重新发布。'
            : subscription
              ? '粘贴机场给的订阅链接，右边会显示下载到的节点。订阅存进订阅库，其他配置也能直接选用。'
              : '自建的服务器或单独买的线路放在一组里，存进订阅库，策略组像使用订阅一样使用整组。'
        }
        footer={
          <>
            <Button variant="outline" onClick={onDone}>
              取消
            </Button>
            <Button onClick={submit} disabled={(touched && !valid) || save.isPending}>
              {source ? '保存' : '添加'}
            </Button>
          </>
        }
      >
        <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,19rem)]">
          <form
            className="grid content-start gap-5"
            onSubmit={(e) => {
              e.preventDefault()
              submit()
            }}
          >
            {sharedWith.length > 0 && (
              <p className="rounded-lg border bg-muted/40 px-3 py-2 text-sm text-muted-foreground">
                <span className="text-foreground">
                  {sharedWith.map((u) => `「${u}」`).join('')}
                </span>
                {inProfile
                  ? `也在用这${subscription ? '个订阅' : '组节点'}，这里改的链接、筛选和改名对${sharedWith.length > 1 ? '它们' : '它'}同样生效。`
                  : `在用这${subscription ? '个订阅' : '组节点'}，保存后${sharedWith.length > 1 ? '它们' : '它'}的设备下次更新时拿到新的节点。`}
              </p>
            )}

            {subscription && (
              <Field
                label="订阅链接"
                htmlFor="source-url"
                error={show('url')}
                hint="链接里通常带着账号令牌，不要外传。设备拿到的配置里只有节点，不含这个链接。"
              >
                <Input
                  id="source-url"
                  value={form.url}
                  onChange={(e) => setURL(e.target.value)}
                  placeholder="https://…"
                  autoFocus={!source}
                  autoComplete="off"
                />
              </Field>
            )}

            <Field
              label="名称"
              htmlFor="source-name"
              error={show('name') ?? nameError ?? undefined}
              hint={inProfile ? '策略组用这个名称引用它。' : '在订阅库和各个配置里显示的名称。'}
            >
              <Input
                id="source-name"
                value={form.name}
                onChange={(e) => {
                  setNameTouched(true)
                  setNameError(null)
                  set('name', e.target.value)
                }}
                placeholder={subscription ? '例如 机场A' : '例如 家宽'}
              />
            </Field>

            {subscription ? (
              <Field label="Mio 多久更新一次" hint="设备下次更新配置时拿到新的节点。">
                <Select
                  value={form.interval}
                  onChange={(v) => set('interval', v)}
                  options={intervalOptions}
                  placeholder="每小时"
                />
              </Field>
            ) : (
              <Field label={`节点 ${form.nodes.length}`} error={show('nodes')}>
                <div className="grid gap-2">
                  {(form.nodes.length > 0 || draft?.key === null) && (
                    <div ref={nodeList} className="divide-y overflow-hidden rounded-lg border">
                      {form.nodes.map((n) =>
                        n.key === draft?.key ? (
                          editor
                        ) : (
                          <div
                            key={n.key}
                            className="flex min-w-0 items-center gap-1 py-1.5 pr-1.5 pl-3"
                          >
                            <button
                              type="button"
                              data-node-key={n.key}
                              className="grid min-w-0 flex-1 gap-0.5 rounded-sm text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
                              onClick={() => openDraft(n.key)}
                            >
                              <span className="truncate text-sm">
                                {n.summary.name || '（未命名）'}
                              </span>
                              <span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
                                <span className="shrink-0">
                                  {typeLabel(n.summary.type || '未知类型')}
                                </span>
                                {n.summary.server && (
                                  <>
                                    <span aria-hidden>·</span>
                                    <Mono className="truncate text-xs">
                                      {address(n.summary.server, n.summary.port)}
                                    </Mono>
                                  </>
                                )}
                              </span>
                            </button>
                            <Tooltip content="编辑">
                              <Button
                                type="button"
                                variant="ghost"
                                size="icon-xs"
                                aria-label={`编辑 ${n.summary.name}`}
                                className="text-muted-foreground"
                                onClick={() => openDraft(n.key)}
                              >
                                <PencilIcon />
                              </Button>
                            </Tooltip>
                            <Tooltip content="移除">
                              <Button
                                type="button"
                                variant="ghost"
                                size="icon-xs"
                                aria-label={`移除 ${n.summary.name}`}
                                className="text-muted-foreground"
                                onClick={() =>
                                  setForm((f) => ({
                                    ...f,
                                    nodes: f.nodes.filter((x) => x.key !== n.key),
                                  }))
                                }
                              >
                                <Trash2Icon />
                              </Button>
                            </Tooltip>
                          </div>
                        ),
                      )}
                      {draft?.key === null && editor}
                    </div>
                  )}
                  <PasteBox
                    taken={names}
                    autoFocus={target.start === 'paste'}
                    onAdd={(added) => setForm((f) => ({ ...f, nodes: [...f.nodes, ...added] }))}
                    onRemove={(keys) => {
                      if (draft?.key != null && keys.includes(draft.key)) setDraft(null)
                      setForm((f) => ({
                        ...f,
                        nodes: f.nodes.filter((n) => !keys.includes(n.key)),
                      }))
                    }}
                    onSubscribe={onSubscribe}
                    aside={
                      draft?.key !== null && (
                        <Button
                          ref={writeButton}
                          type="button"
                          size="xs"
                          variant="ghost"
                          className="text-muted-foreground"
                          onClick={() => openDraft(null)}
                        >
                          <PencilLineIcon />
                          手动填写
                        </Button>
                      )
                    }
                  />
                </div>
              </Field>
            )}

            {inProfile && (
              <Field
                label="加入策略组"
                hint={`勾选的策略组会通过 use 引用这${subscription ? '个订阅' : '组'}里的全部节点。`}
              >
                <GroupChecklist
                  groups={groups}
                  value={use.groups}
                  onChange={(v) => setUse('groups', v)}
                />
              </Field>
            )}

            <Collapsible
              open={processing}
              onToggle={() => setProcessing((o) => !o)}
              title="筛选和改名"
              summary="保留、排除、改名、国旗、统一设置 · 所有配置共用"
            >
              <Field
                htmlFor="source-filter"
                label="只保留名称匹配的节点"
                hint="点地区自动填写，也可以直接写正则；多个用 ` 分隔，按顺序排列"
              >
                <div className="grid gap-2">
                  <Input
                    id="source-filter"
                    value={form.filter}
                    onChange={(e) => set('filter', e.target.value)}
                    className="font-mono"
                  />
                  <RegionChips value={form.filter} onChange={(v) => set('filter', v)} />
                </div>
              </Field>
              <Field
                htmlFor="source-exclude"
                label="排除名称匹配的节点"
                hint="正则，例如 到期|剩余|官网"
              >
                <div className="grid gap-2">
                  <Input
                    id="source-exclude"
                    value={form.excludeFilter}
                    onChange={(e) => set('excludeFilter', e.target.value)}
                    className="font-mono"
                  />
                  <RegionChips
                    exclude
                    value={form.excludeFilter}
                    onChange={(v) => set('excludeFilter', v)}
                  />
                </div>
              </Field>
              <div className="grid gap-5 sm:grid-cols-2">
                <Field
                  htmlFor="source-exclude-type"
                  label="排除协议"
                  hint="用 | 分隔，例如 ss|http"
                >
                  <Input
                    id="source-exclude-type"
                    value={form.excludeType}
                    onChange={(e) => set('excludeType', e.target.value)}
                    className="font-mono"
                  />
                </Field>
                <Field label="国旗" hint="加上的国旗放在名称最前面">
                  <Select
                    aria-label="国旗"
                    value={form.flag || 'keep'}
                    onChange={(v) => set('flag', v === 'keep' ? '' : v)}
                    options={[...FLAG_OPTIONS]}
                  />
                </Field>
                <div className="grid grid-cols-2 gap-3 sm:col-span-2">
                  <Field htmlFor="source-prefix" label="名称前缀">
                    <Input
                      id="source-prefix"
                      value={form.prefix}
                      onChange={(e) => set('prefix', e.target.value)}
                      placeholder="例如 A | "
                    />
                  </Field>
                  <Field htmlFor="source-suffix" label="名称后缀">
                    <Input
                      id="source-suffix"
                      value={form.suffix}
                      onChange={(e) => set('suffix', e.target.value)}
                    />
                  </Field>
                </div>
              </div>

              <Field
                label="改名"
                hint="按顺序把名称里匹配正则的部分换掉，可以用 $1 引用括号里的内容；替换为空就是删掉。国旗、前缀和后缀在改名之后加。"
              >
                <div className="grid gap-2">
                  {renameRows.map((r, i) => (
                    <div key={r.key} className="flex items-center gap-1.5">
                      <Input
                        value={r.pattern}
                        onChange={(e) =>
                          set(
                            'renames',
                            renameRows.map((x) =>
                              x.key === r.key ? { ...x, pattern: e.target.value } : x,
                            ),
                          )
                        }
                        placeholder="正则，例如 \s*\[.*?\]"
                        aria-label={`第 ${i + 1} 条改名的正则`}
                        className="font-mono"
                      />
                      <span className="shrink-0 text-xs text-muted-foreground">换成</span>
                      <Input
                        value={r.target}
                        onChange={(e) =>
                          set(
                            'renames',
                            renameRows.map((x) =>
                              x.key === r.key ? { ...x, target: e.target.value } : x,
                            ),
                          )
                        }
                        placeholder="留空即删掉"
                        aria-label={`第 ${i + 1} 条改名替换成`}
                        className="font-mono"
                      />
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        aria-label={`删除第 ${i + 1} 条改名`}
                        className="shrink-0 text-muted-foreground"
                        onClick={() =>
                          set(
                            'renames',
                            renameRows.filter((x) => x.key !== r.key),
                          )
                        }
                      >
                        <XIcon />
                      </Button>
                    </div>
                  ))}
                  <div>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() =>
                        set('renames', [...renameRows, { key: newKey(), pattern: '', target: '' }])
                      }
                    >
                      <PlusIcon />
                      添加一条改名
                    </Button>
                  </div>
                </div>
              </Field>

              <Field label="统一设置" hint="覆盖每个节点自己的设置，留在「保持原样」就不改。">
                <div className="grid gap-px overflow-hidden rounded-lg border">
                  {SETTABLE.map(({ key, label, hint }) => (
                    <div key={key} className="flex items-center gap-3 px-3 py-2">
                      <span className="grid min-w-0 flex-1 gap-0.5">
                        <span className="text-sm">{label}</span>
                        <span className="text-xs text-muted-foreground">{hint}</span>
                      </span>
                      <Select
                        size="sm"
                        className="w-28 shrink-0"
                        aria-label={label}
                        value={form.set[key] === undefined ? 'keep' : form.set[key] ? 'on' : 'off'}
                        onChange={(v) =>
                          set('set', {
                            ...form.set,
                            [key]: v === 'keep' ? undefined : v === 'on',
                          })
                        }
                        options={[...SET_OPTIONS]}
                      />
                    </div>
                  ))}
                </div>
              </Field>
            </Collapsible>

            {subscription && (
              <Collapsible
                open={downloading || Boolean(show('proxy') ?? show('headers'))}
                onToggle={() => setDownloading((o) => !o)}
                title="下载设置"
                summary="代理、请求头 · 所有配置共用"
              >
                <Field
                  htmlFor="source-proxy"
                  label="下载代理"
                  error={show('proxy')}
                  hint="Mio 下载这个订阅时经过的代理，例如局域网里 Mihomo 的 7890 端口；只写「主机:端口」就是 HTTP 代理。设备不受影响。"
                >
                  <Input
                    id="source-proxy"
                    value={form.proxy}
                    onChange={(e) => set('proxy', e.target.value)}
                    placeholder="不填就直接下载，例如 192.168.1.2:7890、socks5://127.0.0.1:1080"
                    className="font-mono"
                    autoComplete="off"
                  />
                </Field>
                <Field
                  htmlFor="source-headers"
                  label="请求头"
                  error={show('headers')}
                  hint="每行一个「名称: 值」。有些机场按 User-Agent 返回不同格式，可以写 User-Agent: clash.meta"
                >
                  <Textarea
                    id="source-headers"
                    value={form.headers}
                    onChange={(e) => set('headers', e.target.value)}
                    className="min-h-16 font-mono text-[12.5px]"
                    placeholder="User-Agent: clash.meta"
                  />
                </Field>
              </Collapsible>
            )}

            {inProfile && (
              <Collapsible
                open={advanced}
                onToggle={() => setAdvanced((a) => !a)}
                title="前置代理和健康检查"
                summary="只影响这份配置"
              >
                <Field label="所有节点的前置代理" hint="dialer-proxy：先连到它，再连节点。">
                  <div className="flex items-center gap-1">
                    <OutboundPicker
                      value={use.dialer}
                      onChange={(v) => setUse('dialer', v)}
                      include={['groups', 'proxies']}
                      placeholder="不使用"
                    />
                    {use.dialer && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        onClick={() => setUse('dialer', '')}
                        aria-label="不使用前置代理"
                        className="shrink-0 text-muted-foreground"
                      >
                        <XIcon />
                      </Button>
                    )}
                  </div>
                </Field>

                <div className="grid gap-4 rounded-lg border p-3">
                  <label className="flex items-center justify-between gap-3">
                    <span className="grid gap-0.5">
                      <span className="text-sm font-medium">健康检查</span>
                      <span className="text-xs text-muted-foreground">
                        定期测试节点是否可用，客户端里能看到延迟。
                      </span>
                    </span>
                    <Switch checked={use.hcEnable} onCheckedChange={(v) => setUse('hcEnable', v)} />
                  </label>
                  {use.hcEnable && (
                    <div className="grid gap-4 sm:grid-cols-2">
                      <Field htmlFor="source-hc-url" label="测试地址" className="sm:col-span-2">
                        <Input
                          id="source-hc-url"
                          value={use.hcURL}
                          onChange={(e) => setUse('hcURL', e.target.value)}
                          placeholder="https://www.gstatic.com/generate_204"
                        />
                      </Field>
                      <Field
                        htmlFor="source-hc-interval"
                        label="间隔（秒）"
                        error={show('hcInterval')}
                      >
                        <Input
                          id="source-hc-interval"
                          value={use.hcInterval}
                          onChange={(e) => setUse('hcInterval', e.target.value)}
                          placeholder="300"
                          inputMode="numeric"
                        />
                      </Field>
                      <Field
                        htmlFor="source-hc-timeout"
                        label="超时（毫秒）"
                        error={show('hcTimeout')}
                      >
                        <Input
                          id="source-hc-timeout"
                          value={use.hcTimeout}
                          onChange={(e) => setUse('hcTimeout', e.target.value)}
                          placeholder="5000"
                          inputMode="numeric"
                        />
                      </Field>
                      <Field
                        htmlFor="source-hc-expected"
                        label="期望的状态码"
                        hint="例如 204 或 200/204"
                      >
                        <Input
                          id="source-hc-expected"
                          value={use.hcExpected}
                          onChange={(e) => setUse('hcExpected', e.target.value)}
                          placeholder="任意"
                        />
                      </Field>
                      <label className="flex items-center justify-between gap-3 self-end pb-2">
                        <span className="text-sm">只在使用时检查</span>
                        <Switch checked={use.hcLazy} onCheckedChange={(v) => setUse('hcLazy', v)} />
                      </label>
                    </div>
                  )}
                </div>
              </Collapsible>
            )}
            <button type="submit" hidden />
          </form>

          <aside className="lg:sticky lg:top-0 lg:h-[calc(100dvh-12.5rem)] lg:self-start">
            <NodesPreview
              spec={spec}
              ready={subscription ? validURL(form.url) : form.nodes.length > 0}
              waiting={
                subscription
                  ? '填好订阅链接后，这里会显示下载到的节点。'
                  : '加了节点后，这里会显示设备上的名称。'
              }
            />
          </aside>
        </div>
      </SheetLayout>
    </SheetContent>
  )
}
