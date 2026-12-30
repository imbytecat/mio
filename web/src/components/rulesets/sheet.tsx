import { Code } from '@connectrpc/connect'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'

import { IDField } from '@/components/library/id-field'
import { libraryChanged, saveEntry, savingID, takenPart } from '@/components/library/use-library'
import { Button } from '@/components/ui/button'
import { guarded } from '@/components/ui/confirm'
import { Cancel, SheetContent, SheetLayout, useHold } from '@/components/ui/dialog'
import { Field, useRefusal } from '@/components/ui/field'
import { Input, Textarea } from '@/components/ui/input'
import { Segmented, Select, type Option } from '@/components/ui/menu'
import { Panes, WIDE } from '@/components/ui/panes'
import { api, isCode, errorMessage } from '@/lib/api'
import { complain } from '@/lib/complain'
import { downloading, usedBy, withInterval } from '@/lib/library'
import { queries } from '@/lib/query'
import type { RuleSet, RuleSetKind } from '@/lib/types'
import { formatCount, uniqueName } from '@/lib/utils'

import {
  formOf,
  idFor,
  INTERVALS,
  nameFromURL,
  ruleLines,
  specOf,
  validateForm,
  type FormErrors,
  type RuleSetForm,
} from './model'
import { RuleSetPreview } from './preview'

/** What to do with a set that no rule uses yet. */
export const USE = '添加分流规则'

/** How to add a set. */
const WAYS: Option<RuleSetKind>[] = [
  { value: 'remote', label: '链接' },
  { value: 'manual', label: '手动填写' },
]

/** What the sheet edits. */
export interface RuleSetTarget {
  /** The set of the library; null to add one. */
  set: RuleSet | null
  /** Prefills a new set. */
  start?: Partial<RuleSetForm>
}

function announce({ name, state }: RuleSet, edited: boolean, onUse?: () => void) {
  const done = edited ? '已保存' : `已添加规则集“${name}”`
  const next = !edited && onUse ? { action: { label: USE, onClick: onUse } } : {}
  if (state.status === 'error')
    toast.warning(`${done}，下载失败：${state.error || '未知错误'}`, next)
  else if (downloading(state)) toast.success(`${done}，正在下载…`, next)
  else toast.success(edited ? done : `${done}，${formatCount(state.count)} 条规则`, next)
}

/**
 * Adds or edits a set of the rule library, with what Mio reads from it
 * next to the form. Every profile using the set sees the change.
 */
export function RuleSetSheet({
  target,
  onDone,
  onSaved,
  onUse,
}: {
  target: RuleSetTarget
  onDone: () => void
  /** Called with the saved set, before the sheet closes. */
  onSaved?: (set: RuleSet) => void
  /** Makes a rule of a new set, where that does not come next anyway. */
  onUse?: ((set: RuleSet) => void) | undefined
}) {
  // The form is about the set as it was then.
  const [set] = useState(target.set)
  const library = useQuery(queries.ruleSets)
  const others = useMemo(
    () => (library.data ?? []).filter((s) => s.id !== set?.id),
    [library.data, set],
  )
  const taken = others.map((s) => s.name)
  const [initial] = useState(() => {
    const f = formOf(set, target.start)
    // A list added by its address is named after it, as typing one does.
    if (!set && f.kind === 'remote' && f.url && !f.name)
      f.name = uniqueName(nameFromURL(f.url), taken)
    return f
  })
  const [form, setForm] = useState<RuleSetForm>(initial)
  const [touched, setTouched] = useState(false)
  const { around, refuse } = useRefusal<HTMLFormElement>()
  const [nameTouched, setNameTouched] = useState(Boolean(set || target.start?.name))
  const [idTouched, setIDTouched] = useState(Boolean(set))
  // What the server did not save it for.
  const [refused, setRefused] = useState<FormErrors>({})

  const problems = validateForm(form, others)
  const errors = { ...refused, ...problems }
  const valid = Object.keys(errors).length === 0
  const show = (key: keyof RuleSetForm) => (touched ? errors[key] : undefined)
  const change = (edit: (f: RuleSetForm) => RuleSetForm) => {
    setRefused({})
    setForm(edit)
  }
  const put = <K extends keyof RuleSetForm>(key: K, v: RuleSetForm[K]) =>
    change((f) => ({ ...f, [key]: v }))
  const remote = form.kind === 'remote'

  const setURL = (url: string) =>
    change((f) => {
      const next = { ...f, url }
      if (!nameTouched) {
        const base = nameFromURL(url)
        next.name = base ? uniqueName(base, taken) : ''
      }
      return next
    })

  const ready = remote ? !problems.url : ruleLines(form.text).length > 0
  const twin = !set && ready && library.data?.find((s) => s.url === form.url.trim())
  const spec = ready ? specOf(form) : null

  const save = useMutation({
    mutationFn: async (): Promise<RuleSet | null> => {
      const next = specOf(form)
      if (!set) return api.createRuleSet(next)
      if (JSON.stringify(next) === JSON.stringify(specOf(initial))) return set
      const save = () =>
        saveEntry(queries.ruleSets, set, (now) => api.updateRuleSet(now.id, now.rev, next))
      return next.key && next.key !== set.key ? savingID(save) : save()
    },
    onSuccess: (saved) => {
      if (saved) libraryChanged('rulesets')
    },
    onError: async (err) => {
      const at = isCode(err, Code.AlreadyExists)
        ? await takenPart(queries.ruleSets, set?.id, form.key.trim())
        : isCode(err, Code.InvalidArgument) && (remote ? 'url' : 'text')
      if (at) {
        setRefused({ [at]: errorMessage(err) })
        refuse()
      } else complain(err)
    },
  })
  useHold(save.isPending)

  const finish = (saved: RuleSet | null) => {
    if (!saved) return
    announce(saved, Boolean(set), onUse && (() => onUse(saved)))
    onSaved?.(saved)
    onDone()
  }
  const submit = () => {
    if (save.isPending) return
    setTouched(true)
    if (valid) save.mutate(undefined, { onSuccess: finish })
    else refuse()
  }
  const unsaved = () => JSON.stringify(form) !== JSON.stringify(initial)

  return (
    <SheetContent className={WIDE} {...guarded(unsaved, onDone)}>
      <SheetLayout
        bodyClassName="flex flex-col overflow-hidden p-0"
        title={set ? `编辑规则集“${set.name}”` : '添加规则集'}
        description={usedBy(set)}
        aside={
          !set && (
            <Segmented
              aria-label="添加方式"
              value={form.kind}
              onChange={(kind) => put('kind', kind)}
              options={WAYS}
            />
          )
        }
        footer={
          <>
            <Cancel />
            <Button onClick={submit} pending={save.isPending} disabled={touched && !valid}>
              {set ? '保存' : '添加'}
            </Button>
          </>
        }
      >
        <Panes
          labels={{ settings: '设置', result: '规则预览' }}
          result={<RuleSetPreview id={set?.id ?? ''} spec={spec} />}
        >
          <form
            ref={around}
            className="grid grid-cols-1 content-start gap-5"
            onSubmit={(e) => {
              e.preventDefault()
              submit()
            }}
          >
            {remote ? (
              <Field
                label="规则集链接"
                error={show('url')}
                hint={
                  twin && <span className="text-warning">规则库中已有此规则集：“{twin.name}”</span>
                }
              >
                <Input
                  value={form.url}
                  onChange={(e) => setURL(e.target.value)}
                  placeholder="https://…"
                  autoFocus={!set}
                  autoComplete="off"
                  spellCheck={false}
                />
              </Field>
            ) : (
              <Field
                label="规则"
                error={show('text')}
                hint="每行一条域名、IP 段或规则，支持粘贴完整的规则文件"
              >
                <Textarea
                  value={form.text}
                  onChange={(e) => put('text', e.target.value)}
                  className="min-h-48 font-mono text-[12.5px]"
                  spellCheck={false}
                  placeholder={'# 公司内网\n+.example.com\n10.8.0.0/16\nPROCESS-NAME,ssh'}
                />
              </Field>
            )}

            <div className="grid grid-cols-1 gap-5 sm:grid-cols-2 sm:gap-4">
              <Field label="名称" error={show('name')}>
                <Input
                  value={form.name}
                  onChange={(e) => {
                    setNameTouched(true)
                    put('name', e.target.value)
                  }}
                  placeholder={remote ? '例如 Netflix' : '例如 公司内网'}
                />
              </Field>
              <IDField
                value={idTouched ? form.key : undefined}
                usual={
                  set?.key ??
                  idFor(
                    form,
                    others.map((s) => s.key),
                  )
                }
                error={errors.key}
                used={set !== null && set.users.length > 0}
                onChange={(key) => {
                  setIDTouched(true)
                  put('key', key)
                }}
              />
            </div>

            <Field label="备注">
              <Input
                value={form.note}
                onChange={(e) => put('note', e.target.value)}
                placeholder="可选"
              />
            </Field>

            {remote && (
              <Field label="更新间隔">
                <Select
                  value={form.interval}
                  onChange={(v) => put('interval', v)}
                  options={withInterval(INTERVALS, form.interval)}
                />
              </Field>
            )}
            <button type="submit" hidden />
          </form>
        </Panes>
      </SheetLayout>
    </SheetContent>
  )
}
