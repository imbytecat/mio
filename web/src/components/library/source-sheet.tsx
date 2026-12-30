import { useMutation, useQuery } from '@tanstack/react-query'
import { ChevronDownIcon } from 'lucide-react'
import { useEffect, useEffectEvent, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { guarded } from '@/components/ui/confirm'
import { Cancel, SheetContent, SheetLayout, useHold } from '@/components/ui/dialog'
import { Field, useRefusal } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Segmented, Select, type Option } from '@/components/ui/menu'
import { Panes, WIDE } from '@/components/ui/panes'
import { api, invalidNode, invalidRule, invalidScript } from '@/lib/api'
import { complain } from '@/lib/complain'
import { composing } from '@/lib/keys'
import { isHTTP, isRemote, usedBy, withInterval } from '@/lib/library'
import { queries } from '@/lib/query'
import type { Source } from '@/lib/types'
import { formatCount } from '@/lib/utils'

import { IDField } from './id-field'
import { LinkList, LinkStatus, useLinks } from './links'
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
  specOf,
  validateForm,
  withDraft,
  type Draft,
  type Errors,
  type SourceForm,
} from './model'
import { blankNode, type Mistake } from './node'
import { NodeFields } from './node-fields'
import { NODE_EDITOR, NodeList } from './node-list'
import { EMPTY, useNodesIn, type Box } from './paste-box'
import { NodesPreview } from './preview'
import { announce, refusal, unreadable } from './saving'
import { addressIn, exampleFor, isExample, lacksAddress } from './script'
import { ScriptFields } from './script-fields'
import { ScriptPreview } from './script-preview'
import { DownloadFold, ProcessingFolds } from './source-fields'
import { subscriptionsIn } from './subscription'
import { libraryChanged, saveEntry, savingID } from './use-library'
import { errorOf, usePreview } from './use-preview'
import { stateOf, useFitting, useRuns } from './use-script'
import { useSwitches } from './use-switches'

/** How nodes get here: by links and texts that have them, by hand, or by a script that gets them. */
type Way = 'link' | 'manual' | 'script'

const LINK: Option<Way> = { value: 'link', label: '链接' }
const SCRIPT: Option<Way> = { value: 'script', label: '脚本' }
const WAYS: Option<Way>[] = [LINK, { value: 'manual', label: '手动填写' }, SCRIPT]

/** What there is to fill in a form for: nodes from elsewhere, a set of them, or a node on its own. */
const PARTS = ['remote', 'nodes', 'node'] as const
type Part = (typeof PARTS)[number]

const partOf = (form: SourceForm): Part =>
  isRemote(form.kind) ? 'remote' : alone(form) ? 'node' : 'nodes'

/** What is filled in, on top of what the form starts from. */
interface Entry {
  edits: Partial<SourceForm>
  /** The node being written. */
  draft: Draft | null
}

/**
 * Adds sources to the node library or edits one: a subscription, a script, a
 * set of nodes, or a node on its own, which is edited as the one thing it is.
 */
export function SourceSheet({
  source: opened,
  node,
  start = '',
  onDone,
  onSaved,
}: {
  /** The source to edit; null to add some. */
  source: Source | null
  /** The place of the node to open in a set. */
  node?: number | undefined
  /** What to add when that is known already: links, or nodes in any format. */
  start?: string
  onDone: () => void
  /** Hears of what was saved; what it did about it is told to the user. */
  onSaved?: (saved: Source[]) => string | undefined
}) {
  const library = useQuery(queries.sources)
  const { data: known } = useQuery(queries.regions)
  const notices = known?.notices ?? ''
  // The form is about the source as it was then.
  const [source] = useState(opened)
  const [saved] = useState(() => source && formOf(source))
  const id = source?.id ?? ''
  const [way, setWay] = useState<Way>(saved?.kind === 'script' ? 'script' : 'link')
  // One for everything there is to add, so that nothing is lost by looking at another.
  const [entries, setEntries] = useState<Record<Part, Entry>>(() => {
    const of = saved && partOf(saved)
    const editing = saved?.nodes[of === 'node' ? 0 : (node ?? -1)]
    const draft = editing ? draftOf(editing) : null
    return {
      remote: { edits: {}, draft: null },
      nodes: { edits: {}, draft: of === 'nodes' ? draft : null },
      node: { edits: {}, draft: of === 'node' ? draft : newDraft(blankNode('ss')) },
    }
  })
  // Links, and nodes that are still to be recognised or added.
  const [box, setBox] = useState<Box>({ text: start, pasted: true })
  // The set of the library the nodes go into, instead of a new one.
  const [into, setInto] = useState('')
  // What few need for a new one: how often Mio gets its nodes, and what happens to them.
  const [more, setMore] = useState(false)
  const [sent, setSent] = useState(0)
  const [touched, setTouched] = useState(false)
  const { around, refuse } = useRefusal<HTMLFormElement>()
  // What the server did not save it for, until something is changed.
  const [denied, setDenied] = useState<Errors>({})
  // What it has against a node, as long as that is written the same.
  const [unfit, setUnfit] = useState<{ text: string; mistake: Mistake } | null>(null)
  // Something new is added once it is known what it is: only then it can be
  // said what it is called, and whether it works.
  const [waiting, setWaiting] = useState(false)

  const linked = useMemo(() => subscriptionsIn(box.text), [box.text])
  // Nodes make a source of their own, which links to subscriptions are no part of.
  const collecting = entries.nodes.draft !== null || Boolean(entries.nodes.edits.nodes?.length)
  const urls = useMemo(
    () => (saved || way !== 'link' || collecting ? [] : linked),
    [saved, way, collecting, linked],
  )
  const several = urls.length > 1
  const scripted = way === 'script'
  const part = saved
    ? partOf(saved)
    : way === 'manual'
      ? 'node'
      : scripted || urls.length > 0
        ? 'remote'
        : 'nodes'
  const remote = part === 'remote'
  const { edits, draft } = entries[part]
  const setEntry = (next: (entry: Entry) => Partial<Entry>, of: Part = part) => {
    setDenied({})
    setWaiting(false)
    setEntries((all) => ({ ...all, [of]: { ...all[of], ...next(all[of]) } }))
  }
  const change = (edit: Partial<SourceForm>, of?: Part) =>
    setEntry((e) => ({ edits: edited(e.edits, edit) }), of)
  const setDraft = (draft: Draft | null) => setEntry(() => ({ draft }))

  const blankOf = (part: Part) => blankForm(part === 'remote' ? 'subscription' : 'nodes', notices)
  const initial = useMemo(() => saved ?? blankOf(part), [saved, part, notices])
  const listed = edits.nodes ?? initial.nodes
  const setNodes = (next: (nodes: SourceForm['nodes']) => SourceForm['nodes']) =>
    setEntry((e) => ({ edits: { ...e.edits, nodes: next(e.edits.nodes ?? initial.nodes) } }))

  const others = useMemo(
    () => (library.data ?? []).filter((s) => s.id !== source?.id),
    [library.data, source],
  )
  const names = useMemo(() => others.map((s) => s.name), [others])
  const sets = (library.data ?? []).filter((s) => s.kind === 'nodes')
  const set = source || remote ? undefined : sets.find((s) => s.id === into)
  // A node on its own shares its name with the source it becomes, unless it goes into a set.
  const single = part === 'node'
  const beside = useMemo(
    () => (single && set ? readNodes(set.nodes ?? '') : listed),
    [single, set, listed],
  )

  // What is typed counts without 完成 in the editor, and without 添加到列表 in the box.
  const check = useMemo(
    () =>
      draft &&
      (draft.text === unfit?.text
        ? unfit.mistake
        : checkDraft(draft, beside, single && !set ? names : [])),
    [draft, unfit, beside, single, set, names],
  )
  const written = useMemo(() => withDraft(listed, draft, check), [listed, draft, check])
  const taken = useMemo(() => written.map((n) => n.summary.name), [written])
  const read = useNodesIn(box, taken)
  const found = part === 'nodes' ? read.found : null
  const nodes = useMemo(() => (found ? [...written, ...found.nodes] : written), [written, found])

  const unnamed = edits.name === undefined && (!saved || alone(saved))
  const filled = useMemo(() => {
    const form: SourceForm = {
      ...edited(initial, edits),
      kind: !remote ? 'nodes' : scripted ? 'script' : 'subscription',
      url: urls[0] ?? edits.url ?? (initial.url || addressIn(initial.script)),
      script: edits.script ?? (initial.script || exampleFor('')),
      nodes,
    }
    if (!unnamed) return form
    // What was typed for a node on its own stays, also when it is taken.
    if (single) return { ...form, name: nodes[0]?.summary.name ?? '' }
    // In a set, a node keeps its name whatever sources there are.
    return named(form, set ? [] : names)
  }, [initial, edits, urls, remote, scripted, nodes, unnamed, single, set, names])

  const ready = scripted || (remote ? isHTTP(filled.url) : filled.nodes.length > 0)
  // What there is to see of a script is from when it ran last, with what is to become of its nodes
  // by now. Nodes that stay as they are need no preview.
  const runs = useRuns(id, saved)
  const seen = scripted
    ? runs.ofLast(filled)
    : ready && !several && (remote || (!set && processed(filled)))
      ? filled
      : null
  const preview = usePreview(id, seen && specOf(seen))
  // A subscription says what it is called once it is there.
  const title = remote && unnamed ? preview.data?.title : undefined
  const form = useMemo(() => (title ? named(filled, names, title) : filled), [filled, names, title])
  const spec = specOf(form)
  const twin = spec.url ? library.data?.find((s) => s.url === spec.url) : undefined
  const links = useLinks(several ? urls : [], library.data ?? [], notices)
  const wanted = links.filter(({ twin }) => !twin)
  // Nodes that are written here are switched off where they are.
  const { switches, byName } = useSwitches(preview.nodes, form.excludeFilter, (excludeFilter) =>
    change({ excludeFilter }),
  )

  const script = scripted ? stateOf(id, form, seen, runs, preview) : null
  const { outdated = false, running = false, flaw: wrong } = script ?? {}

  const failures = (several ? wanted.map(({ preview }) => preview) : [preview]).flatMap(
    (preview) => errorOf(preview) ?? [],
  )
  const failed = !saved && failures.length > 0 && !wrong && !outdated

  const problems = validateForm(form, others)
  // A set of the library has a name, an ID and settings of its own.
  const errors: Errors = set ? (problems.nodes ? { nodes: problems.nodes } : {}) : problems
  const mistake = check && 'error' in check ? check : undefined
  if (mistake) {
    if (single) errors.nodes = mistake.error
    else if (changed(draft) || mistake === unfit?.mistake)
      errors.nodes = '正在编辑的节点有误，请先修正'
  } else if (part === 'nodes') {
    if (read.pending) delete errors.nodes
    else if (!saved && !collecting && !found) errors.nodes = '请填写订阅链接、节点链接或节点配置'
    else if (box.text.trim() && !found) errors.nodes = '请填写节点链接或节点配置'
  }
  const broken: Errors = set ? {} : unreadable(preview.error)
  if (wrong && !script?.example) broken.script = wrong
  // While it runs again, there may be nothing wrong with it by now.
  if (wrong && !running) errors.script = wrong
  Object.assign(errors, broken, problems.script && { script: problems.script }, denied)
  if (running && !problems.script && !denied.script) delete errors.script
  // It is called after its address, unless someone calls it something.
  if (unnamed && errors.url) delete errors.name
  if (several) {
    for (const key of Object.keys(errors)) delete errors[key as keyof Errors]
    if (wanted.length === 0) errors.url = '这些订阅均已在节点库中'
  }
  // A node on its own has a field for its name, and is all there is to be wrong.
  const flaw =
    mistake ??
    (errors.name
      ? { error: errors.name, at: 'name' }
      : errors.nodes
        ? { error: errors.nodes }
        : undefined)
  const valid = Object.keys(errors).length === 0
  const shown: Errors = touched ? { ...broken, ...errors } : broken

  /** The script to go on with. Before someone wrote any, that is an example, which goes to the link. */
  const scripting = (): string | undefined => {
    const link = saved ? filled.url : linked.length === 1 ? linked[0]! : ''
    const { script } = entries.remote.edits
    const own = saved?.script || (script && !isExample(script))
    return !own && isHTTP(link) ? exampleFor(link) : script
  }
  const open = (next: Way) => {
    const script = scripting()
    if (next === 'script' && script !== undefined) change({ script }, 'remote')
    setWay(next)
    setTouched(false)
    setDenied({})
    setWaiting(false)
  }

  /** Has the script run, unless there is something to put right before. */
  const run = (next = form) => {
    const { script, proxy } = validateForm(next, [])
    if (script || proxy) {
      setTouched(true)
      refuse()
      return
    }
    setDenied({})
    runs.start(next).catch(async (err: unknown) => {
      setWaiting(false)
      setDenied(unreadable(err))
      if (invalidRule(err)) refuse()
      else complain(err)
    })
  }
  /** Has a script look for the nodes at a link, where there is no subscription. */
  const extract = () => {
    open('script')
    run({ ...form, kind: 'script', script: scripting() ?? '' })
  }
  const fitting = useFitting(form.script, script, (script) => {
    change({ script })
    run({ ...form, script })
  })
  // On phones, whoever had it run wants to see the nodes, or what an example is to be adapted to.
  const [viewed, setViewed] = useState(0)
  const over = script && !script.ran.running && !outdated && !fitting
  if (runs.count !== viewed && over && (!wrong || script.example)) setViewed(runs.count)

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
    // Another one being written makes room, and all go into the list as they are.
    if (!open) {
      setNodes(() => nodes)
      if (found) setBox(EMPTY)
    }
    setDraft(refused(writing))
    return true
  }
  // Of several, those from before one failed.
  const added = useRef<Source[]>([])
  const save = useMutation({
    mutationFn: async (): Promise<Source[] | null> => {
      if (several) {
        for (const { form } of wanted)
          if (added.current.every(({ url }) => url !== form.url))
            added.current.push(await api.createSource(specOf(form)))
        return added.current
      }
      const one = async () => {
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
      }
      const result = await one()
      return result && [result]
    },
    onSuccess: (result) => {
      if (result) libraryChanged('sources')
    },
    onError: async (err) => {
      if (several) {
        libraryChanged('sources')
        complain(err)
        return
      }
      // It was run to see whether it works.
      if (invalidScript(err) !== undefined) runs.add(form)
      const at = reopen(err) ? {} : await refusal(err, source?.id, spec)
      setDenied(at)
      if (invalidNode(err) || Object.keys(at).length > 0) refuse()
      else complain(err)
    },
  })
  useHold(save.isPending)
  const finish = (result: Source[] | null) => {
    if (!result) return
    const description = onSaved?.(result)
    if (source) toast.success('已保存', { description })
    else if (set) toast.success(`已添加到“${set.name}”`, { description })
    else announce(result, failures, description)
    onDone()
  }

  const reading = part === 'nodes' && read.pending
  const loading =
    !saved &&
    remote &&
    (scripted ? running : several ? wanted.some(({ preview }) => preview.busy) : preview.busy)
  const submit = () => {
    if (save.isPending) return
    setTouched(true)
    if (changed(draft)) setDraft(refused(draft))
    if (reading) setWaiting(true)
    else if (!valid) refuse()
    else if (loading) setWaiting(true)
    else if (outdated && !saved) {
      run()
      setWaiting(true)
    } else save.mutate(undefined, { onSuccess: finish })
  }
  const arrived = useEffectEvent(() => {
    setWaiting(false)
    // What is wrong is shown where it is. All of it can be added all the same, but no broken script.
    if (!failed && !outdated && !found?.skipped.length) submit()
  })
  const waited = waiting && !reading && !loading
  useEffect(() => {
    if (waited) arrived()
  }, [waited])

  const unsaved = () =>
    box.text.trim() !== '' ||
    PARTS.some((part) => {
      const { edits, draft } = entries[part]
      return changed(draft) || alters(saved ?? blankOf(part), edits)
    })
  const guard = guarded(unsaved, onDone)

  const all = saved !== null || more
  const wide = remote && !several && (saved !== null || scripted || (more && ready))
  const described =
    !single && !set && !several && (saved !== null || collecting || (remote && ready))
  const result = script ? (
    <ScriptPreview state={script} preview={preview} switches={switches} />
  ) : (
    <NodesPreview
      spec={seen && spec}
      preview={preview}
      switches={remote ? switches : undefined}
      onScript={saved ? extract : undefined}
    />
  )
  const idField = !set && (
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
      onKeyDown={(e) => {
        // Enter alone starts a new line where there are several.
        if (e.key !== 'Enter' || !(e.ctrlKey || e.metaKey)) return
        if (e.defaultPrevented || composing(e)) return
        e.preventDefault()
        submit()
      }}
    >
      {single ? (
        draft && (
          <NodeFields
            text={draft.text}
            mistake={touched ? flaw : undefined}
            creating={draft.creating}
            onChange={(text) => setDraft({ ...draft, text })}
          />
        )
      ) : script ? (
        <ScriptFields
          form={form}
          errors={shown}
          ran={script.did}
          running={running}
          hint={
            saved?.kind === 'subscription' ? (
              <span className="text-warning">保存后将移除订阅链接和请求头</span>
            ) : (
              script.example &&
              (lacksAddress(form.script)
                ? '这是示例，请将网址改为实际网址后运行'
                : preview.nodes.length === 0 && '这是示例，请根据响应内容修改，也可由 Agent 编写')
            )
          }
          onRun={() => run()}
          onChange={change}
        />
      ) : remote && saved ? (
        <Field
          label="订阅链接"
          error={shown.url}
          hint={
            saved.kind === 'script' && <span className="text-warning">保存后将移除脚本和变量</span>
          }
        >
          <Input
            value={form.url}
            onChange={(e) => change({ url: e.target.value })}
            placeholder="https://…"
            autoComplete="off"
          />
        </Field>
      ) : (
        <Field
          group
          label={
            several
              ? `订阅链接 · ${formatCount(urls.length)}`
              : remote
                ? '订阅链接'
                : saved || written.length > 0
                  ? `节点 · ${formatCount(written.length)}`
                  : '链接或节点配置'
          }
          error={mistake && shown.nodes}
        >
          <NodeList
            nodes={listed}
            draft={draft}
            check={check}
            taken={taken}
            box={box}
            read={read}
            links={
              several ? (
                <LinkList
                  links={links}
                  onRemove={(url) =>
                    setBox({ text: urls.filter((u) => u !== url).join('\n'), pasted: true })
                  }
                />
              ) : (
                ready &&
                remote && (
                  <LinkStatus
                    spec={spec}
                    preview={preview}
                    twin={twin}
                    onScript={extract}
                    onDownload={() => {
                      setMore(true)
                      setSent(sent + 1)
                    }}
                  />
                )
              )
            }
            problem={mistake ? undefined : (shown.url ?? shown.nodes)}
            adding={!saved}
            onNodes={setNodes}
            onDraft={setDraft}
            onBox={(box) => {
              setDenied({})
              setWaiting(false)
              setBox(box)
            }}
          />
        </Field>
      )}

      {!saved && (single || (part === 'nodes' && collecting)) && sets.length > 0 && (
        <Field label="保存到" hint={usedBy(set)}>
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
      {single && idField}
      {described && (
        <div className="grid grid-cols-1 gap-5 sm:grid-cols-2 sm:gap-4">
          <Field label="名称" error={shown.name}>
            <Input value={form.name} onChange={(e) => change({ name: e.target.value })} />
          </Field>
          {idField}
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
      {described && all && remote && (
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
              remote ? preview.nodes.map((n) => n.type) : form.nodes.map((n) => n.summary.type)
            }
            byName={remote ? byName : undefined}
            onChange={change}
          />
          {remote && <DownloadFold form={form} errors={shown} asked={sent} onChange={change} />}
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
        bodyClassName="flex flex-col overflow-hidden p-0"
        title={saved ? `编辑“${saved.name}”` : '添加节点'}
        description={source?.disabled ? '已停用，重新启用后生效。' : usedBy(source)}
        aside={
          (!saved || remote) && (
            <Segmented
              aria-label={saved ? '获取方式' : '添加方式'}
              value={way}
              onChange={open}
              options={saved ? [LINK, SCRIPT] : WAYS}
            />
          )
        }
        footer={
          <>
            <Cancel />
            <Button
              onClick={submit}
              pending={save.isPending || waiting}
              disabled={touched && !valid}
            >
              {saved ? '保存' : failed && !loading ? '仍要添加' : '添加'}
              {wanted.length > 0 && ` ${wanted.length} 个订阅`}
            </Button>
          </>
        }
      >
        <Panes
          labels={{ settings: '来源设置', result: scripted ? '运行结果' : '节点预览' }}
          result={wide ? result : undefined}
          asked={viewed}
        >
          {fields}
          {!wide && seen && all && <div className="mt-5 h-96">{result}</div>}
        </Panes>
      </SheetLayout>
    </SheetContent>
  )
}
