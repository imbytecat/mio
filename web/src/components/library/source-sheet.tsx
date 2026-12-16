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

import {
  address,
  nameFromURL,
  typeLabel,
  looksLikeSubscription,
} from '@/components/proxies/helpers'
import { RegionChips } from '@/components/region-chips'
import { Button } from '@/components/ui/button'
import { SheetContent, SheetLayout } from '@/components/ui/dialog'
import { Field, Input, Textarea } from '@/components/ui/input'
import { Segmented, Select, Tooltip } from '@/components/ui/menu'
import { Mono } from '@/components/ui/misc'
import { api, ApiError, errorMessage } from '@/lib/api'
import { queryClient } from '@/lib/query'
import type { Source } from '@/lib/types'
import { cn } from '@/lib/utils'
import { uniqueName, edit, str, parseDoc } from '@/lib/yaml'
import { refreshInspection, useEditor } from '@/store/editor'

import {
  changed,
  checkDraft,
  customDownload,
  distinct,
  formOf,
  INTERVALS,
  newKey,
  newNodeText,
  processes,
  sameSpec,
  SETTABLE,
  specOf,
  validateForm,
  validURL,
  withDraft,
  type Draft,
  type SetNode,
  type SourceForm,
} from './model'
import { NODE_EDITOR, NodeEditor, PasteBox } from './node-editor'
import { NodeFields, blankNode, manualError } from './node-fields'
import { NodesPreview } from './preview'
import { QuickImport } from './quick-import'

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
 * Says what saving did, with what the page did about it. The preview
 * downloads with the same request as the saved subscription, so its nodes
 * are usually there already.
 */
function announce(saved: Source, done: string, extra: string | undefined) {
  const st = saved.state
  const description = extra ? { description: extra } : {}
  if (saved.kind !== 'subscription') toast.success(done, description)
  else if (st.status === 'error')
    toast.warning(`${done}，但节点没下载下来：${st.error || '原因不明'}`, description)
  else if (st.status === 'pending' || st.refreshing)
    toast.success(`${done}，正在下载节点…`, description)
  else toast.success(`${done}，${st.count.toLocaleString('zh-CN')} 个节点`, description)
}

/** Library editing invalidates what pages show about sources. */
export function sourcesChanged() {
  for (const key of [
    'sources',
    'compiled',
    'resolve',
    'inspect-live',
    'preview-source',
    'refinement-options',
  ])
    void queryClient.invalidateQueries({ queryKey: [key] })
  if (useEditor.getState().profileId) void refreshInspection()
}

export type AddMode = 'subscription' | 'manual' | 'import'

export function SourceSheet({
  initialMode = 'subscription',
  useAfter = false,
  editIndex,
  source: editing,
  onDone,
  onSaved,
}: {
  initialMode?: AddMode
  useAfter?: boolean
  editIndex?: number | undefined
  /** The source to edit; null to add one. */
  source: Source | null
  onDone: () => void
  /**
   * After saving: `created` when the library did not have it. What it
   * returns is said along with the result.
   */
  onSaved?: (saved: Source, created: boolean) => string | undefined
}) {
  const [mode, setMode] = useState<AddMode>(initialMode)
  const [pasted, setPasted] = useState('')
  const stash = useRef<Partial<Record<AddMode, { form: SourceForm; nameTouched: boolean }>>>({})
  const library = useQuery({ queryKey: ['sources'], queryFn: api.sources })
  // A set the nodes being added go into; '' for a new one.
  const [into, setInto] = useState('')
  const target = editing ?? library.data?.find((s) => s.id === into) ?? null
  const others = useMemo(
    () => (library.data ?? []).filter((s) => s.id !== target?.id).map((s) => s.name),
    [library.data, target],
  )
  const sets = (library.data ?? []).filter((s) => s.kind === 'nodes')

  const [initial] = useState<SourceForm>(() =>
    editing
      ? formOf(editing, editing.kind)
      : formOf(null, mode === 'subscription' ? 'subscription' : 'nodes', '', others),
  )
  const existing = editIndex !== undefined ? initial.nodes[editIndex] : undefined
  const single = !!existing || (!editing && mode === 'manual')
  const [manual, setManual] = useState(() => existing?.text ?? blankNode('ss'))
  const [form, setForm] = useState<SourceForm>(initial)
  // Imported text must be identified before it can be saved.
  const [chosen, setChosen] = useState(Boolean(editing) || initialMode !== 'import')
  // The new set's form, kept while the nodes go into another.
  const [fresh, setFresh] = useState<SourceForm | null>(null)
  // Nodes the set had before this sheet added to it.
  const [had, setHad] = useState<ReadonlySet<number>>(() => new Set())
  const [nameTouched, setNameTouched] = useState(Boolean(editing))
  const [touched, setTouched] = useState(false)
  const [processing, setProcessing] = useState(() => processes(initial))
  const [downloading, setDownloading] = useState(() => customDownload(initial))
  const [nameError, setNameError] = useState<string | null>(null)
  const [draft, setDraft] = useState<Draft | null>(null)
  const nodeList = useRef<HTMLDivElement>(null)
  const writeButton = useRef<HTMLButtonElement>(null)

  // What is typed in the editor counts without 完成, as the preview shows.
  const draftCheck = useMemo(() => {
    if (!draft) return null
    const error = manualError(draft.text)
    return error ? { error } : checkDraft(draft, form.nodes)
  }, [draft, form.nodes])
  const nodes = useMemo(
    () => withDraft(form.nodes, draft, draftCheck),
    [form.nodes, draft, draftCheck],
  )
  const standalone = useMemo(() => {
    if (!single) return null
    const input = parseDoc(manual)
    const name = str(input.get('name')).trim() || str(input.get('server')).trim()
    const text = edit(manual, (d) => d.set('name', name)) ?? manual
    const result = checkDraft(
      { text, original: '', touched: true, key: existing?.key ?? null },
      initial.nodes,
    )
    const error = manualError(manual) || ('error' in result ? result.error : '')
    const rename =
      !existing || (initial.nodes.length === 1 && initial.name === existing.summary.name)
    const sourceName = rename ? uniqueName(name, others) : initial.name
    const items =
      'error' in result
        ? []
        : existing
          ? initial.nodes.map((n) => (n.key === existing.key ? result.node : n))
          : [result.node]
    return { name: sourceName, error, nodes: items }
  }, [single, manual, others, existing, initial])
  const current = useMemo(
    () =>
      standalone
        ? { ...form, name: standalone.name, nodes: standalone.nodes }
        : nodes === form.nodes
          ? form
          : { ...form, nodes },
    [form, nodes, standalone],
  )
  const draftBroken = changed(draft) && draftCheck !== null && 'error' in draftCheck

  const errors = validateForm(current, others)
  if (standalone?.error) errors.nodes = standalone.error
  if (draftBroken) errors.nodes = '正在编辑的节点还有错误，改好或者取消编辑后再保存'
  if (nameError && !errors.name) errors.name = nameError
  const valid = chosen && Object.keys(errors).length === 0
  const set = <K extends keyof SourceForm>(key: K, v: SourceForm[K]) =>
    setForm((f) => ({ ...f, [key]: v }))
  const show = (key: keyof typeof errors) => (touched ? errors[key] : undefined)
  const subscription = chosen && form.kind === 'subscription'
  const spec = useMemo(() => specOf(current), [current])
  const names = nodes.map((n) => n.summary.name)
  // Other profiles see what changes here.
  const sharedWith = target?.users ?? []
  const switchMode = (m: AddMode, text = '') => {
    if (editing || target || draft || m === mode) return
    stash.current[mode] = { form, nameTouched }
    const next =
      stash.current[m]?.form ??
      formOf(null, m === 'subscription' ? 'subscription' : 'nodes', '', others)
    setForm(next)
    setMode(m)
    setChosen(m !== 'import' || next.nodes.length > 0)
    setNameTouched(stash.current[m]?.nameTouched ?? false)
    setNameError(null)
    setTouched(false)
    setProcessing(processes(next))
    setDownloading(customDownload(next))
    setPasted(text)
  }
  const importText = (text: string) => {
    if (looksLikeSubscription(text)) setURL(text)
    else switchMode('import', text)
  }

  const setURL = (url: string) => {
    setNameError(null)
    setForm((f) => {
      const next = { ...f, url }
      if (!nameTouched) {
        const base = nameFromURL(url)
        next.name = base ? uniqueName(base, others) : ''
      }
      return next
    })
  }

  /** A subscription link was given where adding starts. */
  const subscribe = (url: string) => {
    stash.current.import = { form, nameTouched }
    setPasted('')
    setMode('subscription')
    setForm(formOf(null, 'subscription', url, others))
    setNameTouched(false)
    setChosen(true)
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
    setChosen(true)
  }

  /** Puts the nodes this sheet adds into a set of the library, or a new one. */
  const pickInto = (id: string) => {
    if (id === into || !settle()) return
    const next = id ? library.data?.find((s) => s.id === id) : undefined
    if (id && !next) return
    const base = next ? formOf(next, 'nodes') : null
    if (!into) setFresh(form)
    setForm((f) => {
      const added = f.nodes.filter((n) => !had.has(n.key))
      if (!base) return { ...(fresh ?? f), nodes: added }
      const taken = base.nodes.map((n) => n.summary.name)
      return { ...base, nodes: [...base.nodes, ...distinct(added, taken)] }
    })
    setHad(new Set(base?.nodes.map((n) => n.key)))
    setInto(id)
    setTouched(false)
    setNameError(null)
    setProcessing(base ? processes(base) : false)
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

  const save = useMutation({
    mutationFn: async (): Promise<{ saved: Source; created: boolean }> => {
      if (!target) return { saved: await api.createSource(spec), created: true }
      if (editing && sameSpec(spec, specOf(initial))) return { saved: editing, created: false }
      return { saved: await api.updateSource(target.id, spec), created: false }
    },
    onSuccess: ({ saved, created }) => {
      sourcesChanged()
      const extra = onSaved?.(saved, created)
      if (editing) toast.success('已保存', extra ? { description: extra } : {})
      else if (!created)
        toast.success(`已加入「${saved.name}」`, extra ? { description: extra } : {})
      else
        announce(
          saved,
          saved.kind === 'subscription' ? `已添加订阅「${saved.name}」` : `已添加「${saved.name}」`,
          extra,
        )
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
    if (!chosen || save.isPending) return
    setTouched(true)
    if (draftBroken) setDraft({ ...draft, touched: true })
    if (valid) save.mutate()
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

  const title = existing
    ? '编辑节点'
    : editing
      ? '编辑 · ' + editing.name
      : target
        ? '添加到「' + target.name + '」'
        : '添加节点'
  const description = sharedWith.length
    ? '同步到 ' + sharedWith.map((s) => '「' + s + '」').join('、')
    : useAfter
      ? '存入节点库并选入当前草稿。'
      : undefined
  const wide = !single && (!!editing || (chosen && !subscription))
  return (
    <SheetContent
      className={wide ? 'lg:max-w-4xl' : ''}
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
        title={title}
        description={description}
        footer={
          <>
            <Button variant="outline" onClick={onDone}>
              取消
            </Button>
            <Button onClick={submit} disabled={!chosen || (touched && !valid) || save.isPending}>
              {editing
                ? '保存'
                : target
                  ? '加入'
                  : useAfter
                    ? '添加并选用'
                    : subscription
                      ? '添加订阅'
                      : single
                        ? '添加节点'
                        : '导入节点'}
            </Button>
          </>
        }
      >
        {!editing && !target && !draft && (
          <Segmented
            value={mode}
            onChange={(m) => switchMode(m)}
            className="mb-5 flex w-full [&>button]:h-9 [&>button]:flex-1"
            options={[
              { value: 'subscription', label: '订阅' },
              { value: 'manual', label: '单个节点' },
              { value: 'import', label: '快捷导入' },
            ]}
          />
        )}
        {single ? (
          <div className="grid gap-3">
            <NodeFields
              text={manual}
              creating={!existing}
              onChange={(v) => {
                setManual(v)
                setNameError(null)
              }}
            />
            {(touched || nameError) && (
              <p className="text-sm text-destructive">{errors.nodes ?? errors.name}</p>
            )}
          </div>
        ) : (
          <div className={cn('grid gap-5', wide && 'lg:grid-cols-[minmax(0,1fr)_minmax(0,19rem)]')}>
            <form
              className="grid content-start gap-5"
              onSubmit={(e) => {
                e.preventDefault()
                submit()
              }}
            >
              {!editing && !useAfter && chosen && !subscription && sets.length > 0 && (
                <Field label="放到">
                  <div className="flex flex-wrap items-center gap-2">
                    <Segmented
                      value={into ? 'set' : 'new'}
                      onChange={(v) => pickInto(v === 'new' ? '' : into || sets[0]!.id)}
                      options={[
                        { value: 'new', label: '新的一组' },
                        { value: 'set', label: '已有的一组' },
                      ]}
                    />
                    {into && (
                      <Select
                        size="sm"
                        className="w-auto min-w-36"
                        aria-label="放到哪一组"
                        value={into}
                        onChange={pickInto}
                        options={sets.map((s) => ({ value: s.id, label: s.name }))}
                      />
                    )}
                  </div>
                </Field>
              )}

              {subscription && (
                <Field label="订阅链接" htmlFor="source-url" error={show('url')}>
                  <Input
                    id="source-url"
                    onPaste={(e) => {
                      const text = e.clipboardData.getData('text').trim()
                      if (!editing && text && !looksLikeSubscription(text)) {
                        e.preventDefault()
                        importText(text)
                      }
                    }}
                    value={form.url}
                    onChange={(e) => setURL(e.target.value)}
                    placeholder="粘贴订阅地址"
                    autoFocus={!editing}
                    autoComplete="off"
                  />
                </Field>
              )}

              {!editing && subscription && <QuickImport onText={importText} />}
              {chosen && (
                <Field
                  label="名称"
                  htmlFor="source-name"
                  error={show('name') ?? nameError ?? undefined}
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
              )}

              {subscription ? (
                <Field label="自动更新">
                  <Select
                    value={form.interval}
                    onChange={(v) => set('interval', v)}
                    options={intervalOptions}
                    placeholder="每小时"
                  />
                </Field>
              ) : (
                <Field
                  label={chosen ? `节点 ${form.nodes.length}` : '订阅链接或节点'}
                  error={show('nodes')}
                >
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
                                <span className="flex min-w-0 items-center gap-2 text-sm">
                                  <span className="truncate">{n.summary.name || '（未命名）'}</span>
                                  {into && !had.has(n.key) && (
                                    <span className="tone tone-green shrink-0 rounded-full px-1.5 text-[11px] leading-4">
                                      新加
                                    </span>
                                  )}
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
                      initialText={pasted}
                      taken={names}
                      autoFocus={!editing}
                      placeholder={
                        chosen
                          ? '粘贴更多分享链接，每行一个'
                          : '粘贴分享链接、Base64、Clash 或 sing-box 节点'
                      }
                      action={chosen ? '加入这组' : '添加这些节点'}
                      onAdd={(added) => {
                        setForm((f) => ({
                          ...f,
                          ...(!editing &&
                          !into &&
                          !nameTouched &&
                          !f.nodes.length &&
                          added.length === 1
                            ? { name: uniqueName(added[0]!.summary.name, others) }
                            : {}),
                          nodes: [...f.nodes, ...added],
                        }))
                        setChosen(true)
                      }}
                      onRemove={(keys) => {
                        if (draft?.key != null && keys.includes(draft.key)) setDraft(null)
                        setForm((f) => ({
                          ...f,
                          nodes: f.nodes.filter((n) => !keys.includes(n.key)),
                        }))
                      }}
                      {...(!editing && !target && form.nodes.length === 0
                        ? { onSubscribe: subscribe }
                        : {})}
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

              {chosen && !useAfter && (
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
                            set('renames', [
                              ...renameRows,
                              { key: newKey(), pattern: '', target: '' },
                            ])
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
                            value={
                              form.set[key] === undefined ? 'keep' : form.set[key] ? 'on' : 'off'
                            }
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
              )}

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

              <button type="submit" hidden />
            </form>

            {(wide || (subscription && validURL(form.url))) && (
              <aside
                className={
                  wide ? 'lg:sticky lg:top-0 lg:h-[calc(100dvh-12.5rem)] lg:self-start' : 'h-64'
                }
              >
                <NodesPreview
                  spec={spec}
                  ready={subscription ? validURL(form.url) : nodes.length > 0}
                  waiting={
                    !chosen
                      ? '粘贴之后，这里会显示设备上的节点。'
                      : subscription
                        ? '填好订阅链接后，这里会显示下载到的节点。'
                        : '加了节点后，这里会显示设备上的名称。'
                  }
                />
              </aside>
            )}
          </div>
        )}
      </SheetLayout>
    </SheetContent>
  )
}
