import { Code } from '@connectrpc/connect'
import { useMutation, useQuery } from '@tanstack/react-query'
import { PencilIcon, PencilLineIcon, Trash2Icon } from 'lucide-react'
import { useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { SheetContent, SheetLayout } from '@/components/ui/dialog'
import { Field, Input } from '@/components/ui/input'
import { Segmented, Select, Tooltip } from '@/components/ui/menu'
import { api, isCode, errorMessage } from '@/lib/api'
import { downloading, isHTTP, withInterval } from '@/lib/library'
import { queries } from '@/lib/query'
import type { Source } from '@/lib/types'
import { cn, formatCount, quoted } from '@/lib/utils'
import { uniqueName } from '@/lib/yaml'

import {
  changed,
  checkDraft,
  distinct,
  draftOf,
  formOf,
  INTERVALS,
  newDraft,
  newForm,
  newNodeText,
  specOf,
  validateForm,
  withDraft,
  type Draft,
  type SetNode,
  type SourceForm,
} from './model'
import { blankNode } from './node'
import { NODE_EDITOR, NodeEditor, NodeLine, PasteBox } from './node-editor'
import { NodeFields } from './node-fields'
import { NodesPreview } from './preview'
import { QuickImport } from './quick-import'
import { DownloadFields, ProcessingFields } from './source-fields'
import { libraryChanged } from './use-library'

/**
 * Says what adding a source did, with what the page did about it. The
 * preview downloads with the same request as the saved subscription, so its
 * nodes are usually there already.
 */
function announce({ name, kind, state }: Source, description: string | undefined) {
  if (kind !== 'subscription') toast.success(`已添加「${name}」`, { description })
  else if (state.status === 'error')
    toast.warning(`已添加订阅「${name}」，节点下载失败：${state.error || '未知错误'}`, {
      description,
    })
  else
    toast.success(
      downloading(state)
        ? `已添加订阅「${name}」，正在下载节点…`
        : `已添加订阅「${name}」，${formatCount(state.count)} 个节点`,
      { description },
    )
}

export type AddMode = 'subscription' | 'manual' | 'import'

/** What is filled in. */
interface Entry {
  form: SourceForm
  /** The name was typed: it no longer follows what is added. */
  named: boolean
  /** The node being written, all there is to a sheet for a single one. */
  draft: Draft | null
}

const blank = (mode: AddMode, taken: string[], url = ''): Entry => ({
  form: newForm(mode === 'subscription' ? 'subscription' : 'nodes', taken, url),
  named: false,
  draft: mode === 'manual' ? newDraft(blankNode('ss')) : null,
})

const namesOf = (nodes: SetNode[]) => nodes.map((n) => n.summary.name)

function NodeRow({
  node,
  added,
  onEdit,
  onRemove,
}: {
  node: SetNode
  /** It joins a set of the library. */
  added: boolean
  onEdit: () => void
  onRemove: () => void
}) {
  const { name } = node.summary
  return (
    <div className="flex min-w-0 items-center gap-1 py-1.5 pr-1.5 pl-3">
      <button
        type="button"
        data-node-key={node.key}
        className="grid min-w-0 flex-1 gap-0.5 rounded-sm text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
        onClick={onEdit}
      >
        <span className="flex min-w-0 items-center gap-2 text-sm">
          <span className="truncate">{name || '（未命名）'}</span>
          {added && (
            <span className="tone tone-green shrink-0 rounded-full px-1.5 text-[11px] leading-4">
              新增
            </span>
          )}
        </span>
        <NodeLine node={node} />
      </button>
      <Tooltip content="编辑">
        <Button
          variant="ghost"
          size="icon-xs"
          aria-label={`编辑 ${name}`}
          className="text-muted-foreground"
          onClick={onEdit}
        >
          <PencilIcon />
        </Button>
      </Tooltip>
      <Tooltip content="移除">
        <Button
          variant="ghost"
          size="icon-xs"
          aria-label={`移除 ${name}`}
          className="text-muted-foreground"
          onClick={onRemove}
        >
          <Trash2Icon />
        </Button>
      </Tooltip>
    </div>
  )
}

export function SourceSheet({
  initialMode = 'subscription',
  useAfter = false,
  editIndex,
  source: editing,
  onDone,
  onSaved,
}: {
  initialMode?: AddMode
  /** The profile the sheet was opened from uses what is added. */
  useAfter?: boolean
  /** Edits this node of the set alone. */
  editIndex?: number | undefined
  /** The source to edit; null to add one. */
  source: Source | null
  onDone: () => void
  /** Optionally report how the new source is used in this profile. */
  onSaved?: (saved: Source) => string | undefined
}) {
  const library = useQuery(queries.sources)
  // The set of the library the nodes being added go into, instead of a new one.
  const [joined, setJoined] = useState<{
    id: string
    /** What a new one would be. */
    fresh: SourceForm
    /** The nodes it has already. */
    had: ReadonlySet<number>
  } | null>(null)
  const target = editing ?? library.data?.find((s) => s.id === joined?.id) ?? null
  const others = useMemo(
    () => (library.data ?? []).filter((s) => s.id !== target?.id).map((s) => s.name),
    [library.data, target],
  )
  const sets = (library.data ?? []).filter((s) => s.kind === 'nodes')

  const [mode, setMode] = useState<AddMode>(initialMode)
  const [initial] = useState<Entry>(() => {
    if (!editing) return blank(initialMode, others)
    const form = formOf(editing)
    const node = form.nodes[editIndex ?? -1]
    return { form, named: true, draft: node ? draftOf(node) : null }
  })
  const [entry, setEntry] = useState(initial)
  const { form, named, draft } = entry
  // What was filled in for the other ways to add nodes.
  const stash = useRef<Partial<Record<AddMode, Entry>>>({})
  /** Pasted where a subscription link goes, and is none. */
  const [pasted, setPasted] = useState('')
  const [panel, setPanel] = useState<'settings' | 'preview'>('settings')
  const [touched, setTouched] = useState(false)
  // What the server says about the name.
  const [taken, setTaken] = useState('')
  const nodeList = useRef<HTMLDivElement>(null)
  const writeButton = useRef<HTMLButtonElement>(null)

  // A single node: a new one, or one of a set.
  const existing = editing && initial.draft
  const single = editing ? existing !== null : mode === 'manual'
  const subscription = form.kind === 'subscription'
  // What is pasted has to be recognised before there is anything to save.
  const chosen = mode !== 'import' || form.nodes.length > 0 || draft !== null

  // What is typed in the editor counts without 完成, as the preview shows.
  const check = useMemo(() => draft && checkDraft(draft, form.nodes), [draft, form.nodes])
  const mistake = check && 'error' in check ? check.error : null
  const broken = changed(draft) && mistake !== null
  const nodes = useMemo(() => withDraft(form.nodes, draft, check), [form.nodes, draft, check])
  // A node on its own shares its name with the source.
  const alone =
    single &&
    (!editing || (form.nodes.length === 1 && namesOf(initial.form.nodes)[0] === form.name))
  const name =
    alone && check && 'node' in check ? uniqueName(check.node.summary.name, others) : form.name
  const current = useMemo(() => ({ ...form, name, nodes }), [form, name, nodes])
  const spec = useMemo(() => specOf(current), [current])

  const errors = validateForm(current, others)
  if (single && mistake) errors.nodes = mistake
  else if (broken) errors.nodes = '节点信息有误，请修正后再保存'
  if (taken) errors.name ??= taken
  const valid = chosen && Object.keys(errors).length === 0
  const shown = touched ? errors : {}

  const setForm = (fn: (form: SourceForm) => SourceForm) =>
    setEntry((e) => ({ ...e, form: fn(e.form) }))
  const setDraft = (next: Draft | null) => setEntry((e) => ({ ...e, draft: next }))
  const put = <K extends keyof SourceForm>(key: K, v: SourceForm[K]) =>
    setForm((f) => ({ ...f, [key]: v }))

  const openMode = (next: AddMode, { url = '', text = '' } = {}) => {
    stash.current[mode] = entry
    setEntry((!url && stash.current[next]) || blank(next, others, url))
    setMode(next)
    setPasted(text)
    setPanel('settings')
    setTouched(false)
    setTaken('')
  }

  const setURL = (url: string) => {
    setTaken('')
    setForm((f) => ({
      ...f,
      url,
      name: named ? f.name : newForm('subscription', others, url).name,
    }))
  }
  const importText = (text: string) => (isHTTP(text) ? setURL(text) : openMode('import', { text }))

  /** Puts what is being written into the set. With mistakes in it, it stays open. */
  const settle = (): boolean => {
    if (!broken) {
      setEntry((e) => ({ ...e, form: { ...e.form, nodes }, draft: null }))
      return true
    }
    setDraft({ ...draft, touched: true })
    nodeList.current?.querySelector<HTMLElement>(`${NODE_EDITOR} .cm-content`)?.focus()
    return false
  }

  const openDraft = (next: Draft) => {
    if (settle()) setDraft(next)
  }

  // Focus goes back where the editor was opened from.
  const refocus = (key: number) =>
    requestAnimationFrame(() =>
      (
        nodeList.current?.querySelector<HTMLElement>(`[data-node-key="${key}"]`) ??
        writeButton.current
      )?.focus(),
    )
  const saveDraft = (d: Draft) => {
    if (mistake) setDraft({ ...d, touched: true })
    else if (settle()) refocus(d.key)
  }
  const cancelDraft = (d: Draft) => {
    setDraft(null)
    refocus(d.key)
  }

  /** Puts the nodes being added into a set of the library, or a new one. */
  const pickInto = (id: string) => {
    if (!settle()) return
    const added = nodes.filter((n) => !joined?.had.has(n.key))
    const fresh = joined?.fresh ?? form
    const set = sets.find((s) => s.id === id)
    const base = set && formOf(set)
    setForm(() =>
      base
        ? { ...base, nodes: [...base.nodes, ...distinct(added, namesOf(base.nodes))] }
        : { ...fresh, nodes: added },
    )
    setJoined(base ? { id, fresh, had: new Set(base.nodes.map((n) => n.key)) } : null)
    setTouched(false)
    setTaken('')
  }

  const save = useMutation({
    mutationFn: async (): Promise<Source> => {
      if (!target) return api.createSource(spec)
      if (editing && JSON.stringify(spec) === JSON.stringify(specOf(initial.form))) return editing
      return api.updateSource(target.id, spec)
    },
    onSuccess: (saved) => {
      libraryChanged('sources')
      const description = onSaved?.(saved)
      if (editing) toast.success('已保存', { description })
      else if (target) toast.success(`已加入「${saved.name}」`, { description })
      else announce(saved, description)
      onDone()
    },
    onError: (err) => {
      if (isCode(err, Code.AlreadyExists)) setTaken(errorMessage(err))
      else toast.error(errorMessage(err))
    },
  })

  const submit = () => {
    if (!chosen || save.isPending) return
    setTouched(true)
    if (broken) setDraft({ ...draft, touched: true })
    if (valid) save.mutate()
  }

  const title = existing
    ? '编辑节点'
    : editing
      ? '编辑 · ' + editing.name
      : target
        ? '添加到「' + target.name + '」'
        : '添加节点'
  // Other profiles see what changes here.
  const users = target?.users ?? []
  const description = users.length
    ? '同步至 ' + quoted(users)
    : useAfter
      ? '保存至节点库并添加到当前草稿。'
      : undefined
  const action = editing
    ? '保存'
    : target
      ? '加入'
      : useAfter
        ? '添加并选用'
        : subscription
          ? '添加订阅'
          : single
            ? '添加节点'
            : '导入节点'
  const wide = !single && (editing !== null || (chosen && !subscription))

  const editor = draft && check && (
    <NodeEditor
      key={draft.key}
      draft={draft}
      check={check}
      onChange={(text) => setDraft({ ...draft, text })}
      onSave={() => saveDraft(draft)}
      onCancel={() => cancelDraft(draft)}
    />
  )
  return (
    <SheetContent
      className={wide ? 'md:max-w-[min(72rem,calc(100vw-1rem))]' : ''}
      onEscapeKeyDown={(e) => {
        // Escape leaves the node being edited, then the sheet.
        const at = e.target instanceof Element ? e.target : null
        if (!draft || !at?.closest(NODE_EDITOR)) return
        e.preventDefault()
        // CodeMirror's search panel closes itself.
        if (!at.closest('.cm-panels')) cancelDraft(draft)
      }}
    >
      <SheetLayout
        bodyClassName={wide ? 'flex min-h-0 flex-col overflow-hidden' : ''}
        title={title}
        description={description}
        footer={
          <>
            <Button variant="outline" onClick={onDone}>
              取消
            </Button>
            <Button onClick={submit} disabled={!chosen || (touched && !valid) || save.isPending}>
              {action}
            </Button>
          </>
        }
      >
        {!target && (single || !draft) && (
          <Segmented
            value={mode}
            onChange={(m) => openMode(m)}
            className="mb-5 flex w-full [&>button]:h-9 [&>button]:flex-1"
            options={[
              { value: 'subscription', label: '订阅' },
              { value: 'manual', label: '单个节点' },
              { value: 'import', label: '快捷导入' },
            ]}
          />
        )}
        {wide && (
          <Segmented
            className="mb-3 flex w-full shrink-0 md:hidden [&>button]:h-9 [&>button]:flex-1"
            value={panel}
            onChange={setPanel}
            options={[
              { value: 'settings', label: '来源设置' },
              { value: 'preview', label: '节点预览' },
            ]}
          />
        )}
        {single && draft ? (
          <div className="grid gap-3">
            <NodeFields
              text={draft.text}
              creating={draft.creating}
              onChange={(text) => {
                setDraft({ ...draft, text })
                setTaken('')
              }}
            />
            {touched && <p className="text-sm text-destructive">{errors.nodes ?? errors.name}</p>}
          </div>
        ) : (
          <div
            className={cn(
              'grid gap-5 grid-cols-1',
              wide &&
                'min-h-0 flex-1 grid-rows-[minmax(0,1fr)] md:grid-cols-[minmax(0,0.92fr)_minmax(0,1.08fr)]',
            )}
          >
            <form
              className={cn(
                'grid min-w-0 content-start gap-5',
                wide &&
                  'overflow-y-auto overscroll-contain max-md:col-start-1 max-md:row-start-1 p-1',
                wide && panel !== 'settings' && 'max-md:invisible',
              )}
              onSubmit={(e) => {
                e.preventDefault()
                submit()
              }}
            >
              {!editing && !useAfter && chosen && !subscription && sets.length > 0 && (
                <Field label="目标分组">
                  <div className="flex flex-wrap items-center gap-2">
                    <Segmented
                      value={joined ? 'set' : 'new'}
                      onChange={(v) => pickInto(v === 'new' ? '' : sets[0]!.id)}
                      options={[
                        { value: 'new', label: '新建分组' },
                        { value: 'set', label: '现有分组' },
                      ]}
                    />
                    {joined && (
                      <Select
                        size="sm"
                        className="w-auto min-w-36"
                        aria-label="选择分组"
                        value={joined.id}
                        onChange={pickInto}
                        options={sets.map((s) => ({ value: s.id, label: s.name }))}
                      />
                    )}
                  </div>
                </Field>
              )}

              {subscription && (
                <Field label="订阅链接" htmlFor="source-url" error={shown.url}>
                  <Input
                    id="source-url"
                    onPaste={(e) => {
                      const text = e.clipboardData.getData('text').trim()
                      if (!editing && text && !isHTTP(text)) {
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
                <Field label="名称" htmlFor="source-name" error={shown.name}>
                  <Input
                    id="source-name"
                    value={form.name}
                    onChange={(e) => {
                      setTaken('')
                      put('name', e.target.value)
                      setEntry((entry) => ({ ...entry, named: true }))
                    }}
                    placeholder={subscription ? '例如 主订阅' : '例如 家庭网络'}
                  />
                </Field>
              )}

              {subscription ? (
                <Field label="自动更新">
                  <Select
                    aria-label="自动更新"
                    value={form.interval}
                    onChange={(v) => put('interval', v)}
                    options={withInterval(INTERVALS, form.interval)}
                  />
                </Field>
              ) : (
                <Field
                  label={chosen ? `节点 ${form.nodes.length}` : '订阅链接或节点'}
                  error={shown.nodes}
                >
                  <div className="grid gap-2">
                    {(form.nodes.length > 0 || draft) && (
                      <div ref={nodeList} className="divide-y overflow-hidden rounded-lg border">
                        {form.nodes.map((n) =>
                          n.key === draft?.key ? (
                            editor
                          ) : (
                            <NodeRow
                              key={n.key}
                              node={n}
                              added={joined !== null && !joined.had.has(n.key)}
                              onEdit={() => openDraft(draftOf(n))}
                              onRemove={() =>
                                setForm((f) => ({
                                  ...f,
                                  nodes: f.nodes.filter((x) => x.key !== n.key),
                                }))
                              }
                            />
                          ),
                        )}
                        {draft?.creating && editor}
                      </div>
                    )}
                    <PasteBox
                      initialText={pasted}
                      taken={namesOf(nodes)}
                      autoFocus={!editing}
                      placeholder={
                        chosen
                          ? '粘贴更多分享链接，每行一个'
                          : '粘贴分享链接或节点配置，自动识别格式'
                      }
                      action={chosen ? '添加到分组' : '导入已识别节点'}
                      onAdd={(added) =>
                        setForm((f) => ({
                          ...f,
                          nodes: [...f.nodes, ...added],
                          name:
                            !target && !named && f.nodes.length === 0 && added.length === 1
                              ? uniqueName(added[0]!.summary.name, others)
                              : f.name,
                        }))
                      }
                      onRemove={(keys) =>
                        setEntry((e) => ({
                          ...e,
                          form: {
                            ...e.form,
                            nodes: e.form.nodes.filter((n) => !keys.includes(n.key)),
                          },
                          draft: e.draft && keys.includes(e.draft.key) ? null : e.draft,
                        }))
                      }
                      onSubscribe={
                        !target && !draft && form.nodes.length === 0
                          ? (url) => openMode('subscription', { url })
                          : undefined
                      }
                      aside={
                        !draft?.creating && (
                          <Button
                            ref={writeButton}
                            size="xs"
                            variant="ghost"
                            className="text-muted-foreground"
                            onClick={() => openDraft(newDraft(newNodeText(namesOf(nodes))))}
                          >
                            <PencilLineIcon />
                            手动添加
                          </Button>
                        )
                      }
                    />
                  </div>
                </Field>
              )}

              {chosen && !useAfter && (
                <ProcessingFields key={joined?.id ?? mode} form={form} errors={shown} put={put} />
              )}
              {subscription && <DownloadFields form={form} errors={shown} put={put} />}

              <button type="submit" hidden />
            </form>

            {(wide || (subscription && isHTTP(form.url))) && (
              <aside
                className={cn(
                  wide ? 'min-w-0 min-h-0 max-md:col-start-1 max-md:row-start-1' : 'h-80',
                  wide && panel !== 'preview' && 'max-md:invisible',
                )}
              >
                <NodesPreview
                  spec={spec}
                  ready={subscription ? isHTTP(form.url) : nodes.length > 0}
                  waiting={subscription ? '请输入订阅链接以预览节点。' : '请添加节点以预览名称。'}
                />
              </aside>
            )}
          </div>
        )}
      </SheetLayout>
    </SheetContent>
  )
}
