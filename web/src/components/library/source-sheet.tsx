import { Code } from '@connectrpc/connect'
import { useMutation, useQuery } from '@tanstack/react-query'
import { ChevronDownIcon } from 'lucide-react'
import { useEffect, useEffectEvent, useMemo, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { guarded } from '@/components/ui/confirm'
import { Cancel, SheetContent, SheetLayout, useHold } from '@/components/ui/dialog'
import { Field, useRefusal } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Segmented, Select, type Option } from '@/components/ui/menu'
import { Panes, WIDE } from '@/components/ui/panes'
import { api, errorMessage, invalidNode, invalidRule, invalidScript, isCode } from '@/lib/api'
import { complain } from '@/lib/complain'
import { downloading, isHTTP, usedBy, withInterval } from '@/lib/library'
import { isPasted, takeLines } from '@/lib/pasted'
import { queries } from '@/lib/query'
import type { Source, SourceSpec } from '@/lib/types'
import { formatCount } from '@/lib/utils'

import { IDField } from './id-field'
import {
  alone,
  alters,
  blankForm,
  changed,
  checkDraft,
  distinct,
  draftOf,
  edited,
  formOf,
  idFor,
  INTERVALS,
  named,
  newDraft,
  processed,
  readNodes,
  refused,
  RULE_FIELDS,
  specOf,
  validateForm,
  withDraft,
  type AddMode,
  type Draft,
  type Errors,
  type RuleErrors,
  type SourceForm,
} from './model'
import { blankNode, type Mistake } from './node'
import { NodeFields } from './node-fields'
import { NODE_EDITOR, NodeList } from './node-list'
import { EMPTY, type Box } from './paste-box'
import { NodesPreview, PreviewLine, usePreview } from './preview'
import { QuickImport } from './quick-import'
import { ScriptFold } from './script-fold'
import { DownloadFold, ProcessingFolds } from './source-fields'
import { downloadHint, isPage } from './subscription'
import { libraryChanged, saveEntry, savingID, takenPart } from './use-library'
import { useSwitches } from './use-switches'

/**
 * Says what adding a source did, with what the page did about it. The
 * preview downloads with the same request as the saved subscription, so its
 * nodes are usually there already, or its `failure`, which Mio is about to
 * try again.
 */
function announce(
  { name, kind, state }: Source,
  failure: string | undefined,
  description: string | undefined,
) {
  const done = `已添加“${name}”`
  if (kind !== 'subscription') toast.success(done, { description })
  else if (failure || state.status === 'error')
    toast.warning(`${done}，节点下载失败：${failure || state.error || '未知错误'}`, { description })
  else if (downloading(state)) toast.success(`${done}，正在下载节点…`, { description })
  else toast.success(`${done}，${formatCount(state.count)} 个节点`, { description })
}

/** What there is to add nodes from. */
const MODES: Option<AddMode>[] = [
  { value: 'subscription', label: '订阅链接' },
  { value: 'import', label: '分享链接' },
  { value: 'manual', label: '手动填写' },
]

/** What the server cannot read, for the field that has it; nothing when it refused something else. */
function unreadable(err: unknown): RuleErrors {
  const key = invalidRule(err)
  return key && key in RULE_FIELDS
    ? { [RULE_FIELDS[key as keyof typeof RULE_FIELDS]]: errorMessage(err) }
    : {}
}

/** Why the server did not save a spec, for the field to put right; nothing when that is no fault of it. */
async function refusal(err: unknown, id: string | undefined, spec: SourceSpec): Promise<Errors> {
  if (isCode(err, Code.AlreadyExists))
    return { [await takenPart(queries.sources, id, spec.key)]: errorMessage(err) }
  const line = invalidScript(err)
  if (line !== undefined) return { script: { error: errorMessage(err), line } }
  if (!isCode(err, Code.InvalidArgument) || invalidRule(err)) return unreadable(err)
  // The form checks everything else itself.
  return { [spec.kind === 'subscription' ? 'url' : 'nodes']: errorMessage(err) }
}

/** What is filled in, on top of what the form starts from. */
interface Entry {
  edits: Partial<SourceForm>
  /** The node being written. */
  draft: Draft | null
}

/**
 * Adds a source to the node library or edits one: a subscription, a set of
 * nodes, or a node on its own, which is edited as the one thing it is.
 */
export function SourceSheet({
  source: opened,
  node,
  initialMode = 'subscription',
  start = '',
  onDone,
  onSaved,
}: {
  /** The source to edit; null to add one. */
  source: Source | null
  /** The place of the node to open in a set. */
  node?: number | undefined
  initialMode?: AddMode
  /** What to add when that is known already: a subscription link, or nodes in any format. */
  start?: string
  onDone: () => void
  /** Hears of what was saved; what it did about it is told to the user. */
  onSaved?: (saved: Source) => string | undefined
}) {
  const library = useQuery(queries.sources)
  const { data: known } = useQuery(queries.regions)
  const notices = known?.notices ?? ''
  // The form is about the source as it was then.
  const [source] = useState(opened)
  const [saved] = useState(() => source && formOf(source))
  const [mode, setMode] = useState<AddMode>(() => {
    if (!saved) return start && !isHTTP(start) ? 'import' : initialMode
    return saved.kind === 'subscription' ? 'subscription' : alone(saved) ? 'manual' : 'import'
  })
  // One for every way to add nodes, so that nothing is lost by looking at another.
  const [entries, setEntries] = useState<Record<AddMode, Entry>>(() => {
    const all: Record<AddMode, Entry> = {
      subscription: { edits: isHTTP(start) ? { url: start } : {}, draft: null },
      import: { edits: {}, draft: null },
      manual: { edits: {}, draft: newDraft(blankNode('ss')) },
    }
    const editing = saved?.nodes[mode === 'manual' ? 0 : (node ?? -1)]
    if (saved) all[mode].draft = editing ? draftOf(editing) : null
    return all
  })
  // Nodes that are still to be recognised, or to be added.
  const [box, setBox] = useState<Box>(() => (isHTTP(start) ? EMPTY : { text: start, pasted: true }))
  // The set of the library the nodes go into, instead of a new one.
  const [into, setInto] = useState('')
  // What few need for a new one: how often it is downloaded, and what happens to its nodes.
  const [more, setMore] = useState(false)
  const [touched, setTouched] = useState(false)
  const { around, refuse } = useRefusal<HTMLFormElement>()
  // What the server did not save it for, until something is changed.
  const [denied, setDenied] = useState<Errors>({})
  // What it has against a node, as long as that is written the same.
  const [unfit, setUnfit] = useState<{ text: string; mistake: Mistake } | null>(null)
  // A new subscription is added once it is downloaded: only then it is known
  // what it is called, and whether it works.
  const [waiting, setWaiting] = useState(false)

  const subscription = mode === 'subscription'
  const { edits, draft } = entries[mode]
  const setEntry = (next: (entry: Entry) => Partial<Entry>) => {
    setDenied({})
    setWaiting(false)
    setEntries((all) => ({ ...all, [mode]: { ...all[mode], ...next(all[mode]) } }))
  }
  const change = (edit: Partial<SourceForm>) => setEntry((e) => ({ edits: edited(e.edits, edit) }))
  const setDraft = (draft: Draft | null) => setEntry(() => ({ draft }))

  const initial = useMemo(() => saved ?? blankForm(mode, notices), [saved, mode, notices])
  const listed = edits.nodes ?? initial.nodes
  const setNodes = (next: (nodes: SourceForm['nodes']) => SourceForm['nodes']) =>
    setEntry((e) => ({ edits: { ...e.edits, nodes: next(e.edits.nodes ?? initial.nodes) } }))

  const others = useMemo(
    () => (library.data ?? []).filter((s) => s.id !== source?.id),
    [library.data, source],
  )
  const names = useMemo(() => others.map((s) => s.name), [others])
  const sets = (library.data ?? []).filter((s) => s.kind === 'nodes')
  const set = source || subscription ? undefined : sets.find((s) => s.id === into)
  // A node on its own shares its name with the source it becomes, unless it goes into a set.
  const single = mode === 'manual'
  const beside = useMemo(
    () => (single && set ? readNodes(set.nodes ?? '') : listed),
    [single, set, listed],
  )

  // What is typed in the editor counts without 完成, as the preview shows.
  const check = useMemo(
    () =>
      draft &&
      (draft.text === unfit?.text
        ? unfit.mistake
        : checkDraft(draft, beside, single && !set ? names : [])),
    [draft, unfit, beside, single, set, names],
  )
  const nodes = useMemo(() => withDraft(listed, draft, check), [listed, draft, check])
  const unnamed = edits.name === undefined && (!saved || alone(saved))
  const filled = useMemo(() => {
    const form = { ...edited(initial, edits), nodes }
    if (!unnamed) return form
    // What was typed for a node on its own stays, also when it is taken.
    if (single) return { ...form, name: nodes[0]?.summary.name ?? '' }
    // In a set, a node keeps its name whatever sources there are.
    return named(form, set ? [] : names)
  }, [initial, edits, nodes, unnamed, single, set, names])

  // Share links have to be recognised before there is anything to save.
  const chosen = saved !== null || mode !== 'import' || listed.length > 0 || draft !== null

  const ready = subscription ? isHTTP(filled.url) : filled.nodes.length > 0
  const twin = library.data?.find((s) => s.url === filled.url.trim())
  // Nodes that stay as they are need no preview.
  const previewed = ready && (subscription || (!set && processed(filled)))
  const preview = usePreview(source?.id ?? '', specOf(filled), previewed)

  // A subscription says what it is called once it is there.
  const title = subscription && unnamed ? preview.data?.title : undefined
  const form = useMemo(() => (title ? named(filled, names, title) : filled), [filled, names, title])
  const spec = specOf(form)
  // Nodes that are written here are switched off where they are.
  const { switches, byName } = useSwitches(preview.nodes, form.excludeFilter, (excludeFilter) =>
    change({ excludeFilter }),
  )
  const state = preview.data?.state
  const failed = state?.status === 'error'
  const advice = failed && downloadHint(state.error, { proxy: Boolean(form.proxy), saved: false })
  // The settings the advice is about are among the further options.
  if (!more && advice && /下载设置|解析脚本/.test(advice)) setMore(true)
  const ran = form.script.trim() ? preview.data?.script : undefined

  const problems = validateForm(form, others)
  // A set of the library has a name, an ID and settings of its own.
  const errors: Errors = set ? (problems.nodes ? { nodes: problems.nodes } : {}) : problems
  const mistake = check && 'error' in check ? check : undefined
  if (mistake) {
    if (mode === 'manual') errors.nodes = mistake.error
    else if (changed(draft) || mistake === unfit?.mistake)
      errors.nodes = '正在编辑的节点有误，请先修正'
  }
  if (mode === 'import' && box.text.trim())
    errors.nodes ??= '输入框中的内容尚未添加到列表，请先添加或清空'
  const broken: Errors = set ? {} : unreadable(preview.error)
  if (ran?.error) broken.script = { error: ran.error, line: ran.line }
  Object.assign(errors, broken, denied)
  // While it runs again, it may be right by now.
  if (preview.busy && !denied.script) delete errors.script
  // A node on its own has a field for its name, and is all there is to be wrong.
  const flaw =
    mistake ??
    (errors.name
      ? { error: errors.name, at: 'name' }
      : errors.nodes
        ? { error: errors.nodes }
        : undefined)
  const valid = chosen && Object.keys(errors).length === 0
  const shown: Errors = touched ? { ...broken, ...errors } : broken

  const open = (next: AddMode) => {
    setMode(next)
    setTouched(false)
    setDenied({})
    setWaiting(false)
  }
  /** A link goes where links go, anything else is taken for nodes. */
  const take = (text: string) => {
    if (isHTTP(text)) return change({ url: text })
    setBox({ text, pasted: true })
    open('import')
  }

  /** Opens the node the server does not take, at what is wrong with it; false when it is none of these. */
  const reopen = (err: unknown): boolean => {
    const bad = invalidNode(err)
    const node = bad && form.nodes.find((n) => n.summary.name === bad.name)
    if (!node) return false
    const open = draft?.key === node.key
    const writing = open ? draft : draftOf(node)
    setUnfit({
      text: writing.text,
      mistake: { error: bad.reason, ...(bad.key && { at: bad.key }) },
    })
    // Another one being written makes room, and goes into the list as it is.
    if (!open) setNodes(() => nodes)
    setDraft(refused(writing))
    return true
  }
  const save = useMutation({
    mutationFn: async (): Promise<Source | null> => {
      if (set) {
        const append = (now: Source) => {
          const base = formOf(now)
          const names = base.nodes.map((n) => n.summary.name)
          base.nodes = [...base.nodes, ...distinct(form.nodes, names)]
          return api.updateSource(now.id, now.rev, specOf(base))
        }
        return saveEntry(queries.sources, set, append, () => Promise.resolve(true))
      }
      if (!source || !saved) return api.createSource(spec)
      if (JSON.stringify(spec) === JSON.stringify(specOf(saved))) return source
      const save = () =>
        saveEntry(queries.sources, source, (now) => api.updateSource(now.id, now.rev, spec))
      return spec.key && spec.key !== saved.key ? savingID(save) : save()
    },
    onSuccess: (result) => {
      if (result) libraryChanged('sources')
    },
    onError: async (err) => {
      const at = reopen(err) ? {} : await refusal(err, source?.id, spec)
      setDenied(at)
      if (invalidNode(err) || Object.keys(at).length > 0) refuse()
      else complain(err)
    },
  })
  useHold(save.isPending)
  const finish = (result: Source | null) => {
    if (!result) return
    const description = onSaved?.(result)
    if (source) toast.success('已保存', { description })
    else if (set) toast.success(`已添加到“${result.name}”`, { description })
    else announce(result, failed ? state.error : undefined, description)
    onDone()
  }
  const submit = () => {
    if (save.isPending) return
    setTouched(true)
    if (changed(draft)) setDraft(refused(draft))
    if (!valid) refuse()
    else if (!saved && subscription && preview.busy) setWaiting(true)
    else save.mutate(undefined, { onSuccess: finish })
  }
  const downloaded = useEffectEvent(() => {
    setWaiting(false)
    // What is wrong is shown at the link. It can be added all the same, unless it is the script.
    if (!failed || ran?.error) submit()
  })
  const waited = waiting && !preview.busy
  useEffect(() => {
    if (waited) downloaded()
  }, [waited])

  const unsaved = () =>
    box.text.trim() !== '' ||
    MODES.some(({ value: mode }) => {
      const { edits, draft } = entries[mode]
      return changed(draft) || alters(saved ?? blankForm(mode, notices), edits)
    })
  const guard = guarded(unsaved, onDone)

  const wide = saved?.kind === 'subscription'
  const result = (
    <NodesPreview
      spec={spec}
      ready={ready}
      preview={preview}
      switches={subscription ? switches : undefined}
    />
  )
  // A new subscription needs its address first.
  const described = mode !== 'manual' && !set && (saved || (subscription ? ready : chosen))
  const all = saved !== null || more
  const id = !set && (
    <IDField
      value={edits.key}
      usual={
        saved?.key ??
        idFor(
          form,
          others.map((s) => s.key),
        )
      }
      error={errors.key}
      used={source !== null && source.users.length > 0}
      onChange={(key) => change({ key })}
    />
  )
  const fields = (
    <form
      ref={around}
      className="grid grid-cols-1 content-start gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      {subscription ? (
        <Field
          label="订阅链接"
          error={shown.url}
          hint={
            !saved &&
            ready && (
              <>
                <PreviewLine spec={spec} preview={preview} />
                {twin && (
                  <span className="block text-warning">节点库中已有此订阅：“{twin.name}”</span>
                )}
              </>
            )
          }
        >
          <Input
            value={form.url}
            onPaste={saved ? undefined : (e) => takeLines(e, take)}
            onChange={(e) => {
              const url = e.target.value
              if (!saved && !isHTTP(url) && isPasted(e, form.url)) take(url)
              else change({ url })
            }}
            placeholder="https://…"
            autoFocus={!saved}
            autoComplete="off"
          />
          {!saved && <QuickImport onText={take} />}
        </Field>
      ) : mode === 'import' ? (
        <Field
          group
          label={
            form.nodes.length > 0
              ? `节点 · ${formatCount(form.nodes.length)}`
              : '分享链接或节点配置'
          }
          error={shown.nodes}
        >
          <NodeList
            nodes={listed}
            draft={draft}
            check={check}
            box={box}
            invalid={Boolean(shown.nodes) && !mistake}
            adding={!saved}
            onNodes={setNodes}
            onDraft={setDraft}
            onBox={setBox}
            onSubscribe={
              saved || chosen
                ? undefined
                : (url) => {
                    setEntries((all) => ({
                      ...all,
                      subscription: { edits: { ...all.subscription.edits, url }, draft: null },
                    }))
                    setBox(EMPTY)
                    open('subscription')
                  }
            }
          />
        </Field>
      ) : (
        draft && (
          <NodeFields
            text={draft.text}
            mistake={touched ? flaw : undefined}
            creating={draft.creating}
            onChange={(text) => setDraft({ ...draft, text })}
          />
        )
      )}

      {!saved && !subscription && chosen && sets.length > 0 && (
        <Field label="保存到" hint={set && usedBy(set.users)}>
          <Select
            value={set?.id ?? ''}
            onChange={(id) => {
              setDenied({})
              setInto(id)
            }}
            options={[
              { value: '', label: '新建来源' },
              ...sets.map((s) => ({
                value: s.id,
                label: s.disabled ? `${s.name}（已停用）` : s.name,
              })),
            ]}
          />
        </Field>
      )}
      {single && id}
      {described && (
        <div className="grid grid-cols-1 gap-5 sm:grid-cols-2 sm:gap-4">
          <Field label="名称" error={shown.name}>
            <Input value={form.name} onChange={(e) => change({ name: e.target.value })} />
          </Field>
          {id}
        </div>
      )}
      {described && !all && (
        <Button
          variant="ghost"
          size="sm"
          className="-ml-2.5 justify-self-start text-muted-foreground"
          onClick={() => setMore(true)}
        >
          更多选项
          <ChevronDownIcon />
        </Button>
      )}
      {described && all && subscription && (
        <Field label="更新间隔">
          <Select
            value={form.interval}
            onChange={(interval) => change({ interval })}
            options={withInterval(INTERVALS, form.interval)}
          />
        </Field>
      )}
      {described && all && (
        <div className="grid grid-cols-1 gap-4">
          <ProcessingFolds
            form={form}
            errors={shown}
            types={
              subscription
                ? preview.nodes.map((n) => n.type)
                : form.nodes.map((n) => n.summary.type)
            }
            byName={subscription ? byName : undefined}
            onChange={change}
          />
          {subscription && (
            <>
              <DownloadFold form={form} errors={shown} onChange={change} />
              <ScriptFold
                form={form}
                errors={shown}
                ran={ran}
                page={isPage(state?.error)}
                onChange={change}
              />
            </>
          )}
        </div>
      )}
      <button type="submit" hidden />
    </form>
  )

  return (
    <SheetContent
      className={wide ? WIDE : ''}
      {...guard}
      onEscapeKeyDown={(e) => {
        // Escape leaves the node being edited first.
        if (e.target instanceof Element && e.target.closest(NODE_EDITOR)) e.preventDefault()
        else guard.onEscapeKeyDown(e)
      }}
    >
      <SheetLayout
        bodyClassName={wide ? 'flex flex-col overflow-hidden p-0' : 'grid content-start gap-5'}
        title={saved ? `编辑“${saved.name}”` : subscription ? '添加订阅' : '添加节点'}
        description={source?.disabled ? '已停用，重新启用后生效。' : usedBy(source?.users ?? [])}
        footer={
          <>
            <Cancel />
            <Button
              onClick={submit}
              pending={save.isPending || waiting}
              disabled={touched && !valid}
            >
              {saved ? '保存' : failed && !ran?.error && !preview.busy ? '仍要添加' : '添加'}
            </Button>
          </>
        }
      >
        {!saved && (
          <Segmented
            full
            aria-label="添加方式"
            value={mode}
            onChange={(next) => open(next)}
            options={MODES}
          />
        )}
        {wide ? (
          <Panes labels={{ settings: '来源设置', result: '节点预览' }} result={result}>
            {fields}
          </Panes>
        ) : (
          <>
            {fields}
            {previewed && all && (!failed || ran) && <div className="h-96">{result}</div>}
          </>
        )}
      </SheetLayout>
    </SheetContent>
  )
}
