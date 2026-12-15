import { useMutation, useQuery } from '@tanstack/react-query'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { SheetContent, SheetLayout } from '@/components/ui/dialog'
import { Field, Input, Textarea } from '@/components/ui/input'
import { Segmented, Select } from '@/components/ui/menu'
import { api, ApiError, errorMessage } from '@/lib/api'
import { queryClient } from '@/lib/query'
import type { Behavior, RuleSet } from '@/lib/types'
import { uniqueName } from '@/lib/yaml'
import { refreshInspection, useEditor } from '@/store/editor'

import {
  BEHAVIOR,
  BEHAVIORS,
  formOf,
  INTERVALS,
  KIND,
  nameFromURL,
  ruleLines,
  specOf,
  validateForm,
  type RuleSetForm,
} from './model'
import { RuleSetPreview } from './preview'

/** Library editing invalidates what pages show about rule sets. */
export function ruleSetsChanged() {
  void queryClient.invalidateQueries({ queryKey: ['rulesets'] })
  if (useEditor.getState().profileId) void refreshInspection()
}

/** What the sheet edits. */
export interface RuleSetTarget {
  /** The set of the library; null to add one. */
  set: RuleSet | null
  /** Prefills a new set. */
  start?: Partial<RuleSetForm>
  /** Opens on what the set holds rather than its settings. */
  preview?: boolean
}

function announce(saved: RuleSet, edited: boolean) {
  const done = edited ? '已保存' : `已添加规则集合「${saved.name}」`
  const st = saved.state
  if (st.status === 'error') toast.warning(`${done}，但没下载下来：${st.error || '原因不明'}`)
  else if (st.status === 'pending' || st.refreshing) toast.success(`${done}，正在下载…`)
  else if (edited) toast.success(done)
  else toast.success(`${done}，${st.count.toLocaleString('zh-CN')} 条规则`)
}

/**
 * Adds or edits a set of the rule library, with what Mio reads from it
 * next to the form. Every profile using the set sees the change.
 */
export function RuleSetSheet({
  target,
  onDone,
  onSaved,
}: {
  target: RuleSetTarget
  onDone: () => void
  /** Called with the saved set, before the sheet closes. */
  onSaved?: (set: RuleSet) => void
}) {
  const { set } = target
  const library = useQuery({ queryKey: ['rulesets'], queryFn: api.ruleSets })
  const taken = useMemo(
    () => (library.data ?? []).filter((s) => s.id !== set?.id).map((s) => s.name),
    [library.data, set],
  )
  const [initial] = useState(() => {
    const f = formOf(set, target.start)
    // A list added by its address is named after it, as typing one does.
    if (!set && f.kind === 'remote' && f.url && !f.name)
      f.name = uniqueName(nameFromURL(f.url), taken)
    return f
  })
  const [form, setForm] = useState<RuleSetForm>(initial)
  const [touched, setTouched] = useState(false)
  const [nameTouched, setNameTouched] = useState(Boolean(set || target.start?.name))
  const [nameError, setNameError] = useState<string | null>(null)
  // A new set takes the behavior that suits its content until one is picked.
  const [picked, setPicked] = useState(Boolean(set) || target.start?.behavior !== undefined)

  const errors = validateForm(form, taken)
  if (nameError && !errors.name) errors.name = nameError
  const valid = Object.keys(errors).length === 0
  const show = (key: keyof RuleSetForm) => (touched ? errors[key] : undefined)
  const put = <K extends keyof RuleSetForm>(key: K, v: RuleSetForm[K]) =>
    setForm((f) => ({ ...f, [key]: v }))
  const remote = form.kind === 'remote'

  const setURL = (url: string) =>
    setForm((f) => {
      const next = { ...f, url }
      if (!nameTouched) {
        const base = nameFromURL(url)
        next.name = base ? uniqueName(base, taken) : ''
      }
      return next
    })
  const pickBehavior = (behavior: Behavior) => {
    setPicked(true)
    put('behavior', behavior)
  }
  const fitBehavior = useCallback((behavior: Behavior) => setForm((f) => ({ ...f, behavior })), [])

  const ready = remote ? !errors.url : ruleLines(form.text).length > 0
  const spec = ready ? specOf(form) : null

  const previewRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (target.preview) previewRef.current?.scrollIntoView({ block: 'start' })
  }, [target.preview])

  const save = useMutation({
    mutationFn: async (): Promise<RuleSet> => {
      const next = specOf(form)
      if (!set) return api.createRuleSet(next)
      if (JSON.stringify(next) === JSON.stringify(specOf(initial))) return set
      return api.updateRuleSet(set.id, next)
    },
    onSuccess: (saved) => {
      ruleSetsChanged()
      announce(saved, Boolean(set))
      onSaved?.(saved)
      onDone()
    },
    onError: (err) => {
      if (err instanceof ApiError && err.status === 409) setNameError(err.message)
      else toast.error(errorMessage(err))
    },
  })

  const submit = () => {
    setTouched(true)
    if (valid) save.mutate()
  }

  const intervals =
    form.interval === '' || INTERVALS.some((i) => i.value === form.interval)
      ? INTERVALS
      : [...INTERVALS, { value: form.interval, label: `每 ${form.interval} 秒` }]
  const users = set?.users ?? []

  return (
    <SheetContent className="lg:max-w-5xl">
      <SheetLayout
        title={set ? `编辑规则集合「${set.name}」` : '添加规则集合'}
        description={
          set
            ? '所有用到它的配置都跟着变，设备下次更新时拿到，不需要重新发布。'
            : '存进规则库，每份配置的规则都能直接选用。'
        }
        footer={
          <>
            <Button variant="outline" onClick={onDone}>
              取消
            </Button>
            <Button onClick={submit} disabled={(touched && !valid) || save.isPending}>
              {set ? '保存' : '添加'}
            </Button>
          </>
        }
      >
        <div className="grid gap-6 lg:grid-cols-[minmax(0,22rem)_minmax(0,1fr)]">
          <form
            className="grid content-start gap-5"
            onSubmit={(e) => {
              e.preventDefault()
              submit()
            }}
          >
            {users.length > 0 && (
              <p className="rounded-lg border bg-muted/40 px-3 py-2 text-sm text-muted-foreground">
                <span className="text-foreground">{users.map((u) => `「${u}」`).join('')}</span>
                在用这个规则集合，保存后{users.length > 1 ? '它们' : '它'}
                的设备下次更新时拿到新的规则。
              </p>
            )}

            <Field label="来源">
              <Segmented
                value={form.kind}
                onChange={(v) => put('kind', v)}
                options={[
                  { value: 'remote', label: KIND.remote },
                  { value: 'manual', label: KIND.manual },
                ]}
              />
            </Field>

            {remote ? (
              <Field
                label="地址"
                htmlFor="ruleset-url"
                error={show('url')}
                hint="Surge、Quantumult X、Clash 等格式的规则列表都可以。Mio 定时下载并转换成 Mihomo 的写法交给设备，设备不用访问这个地址。"
              >
                <Input
                  id="ruleset-url"
                  value={form.url}
                  onChange={(e) => setURL(e.target.value)}
                  placeholder="https://…"
                  autoFocus={!set && !target.preview}
                  autoComplete="off"
                  spellCheck={false}
                />
              </Field>
            ) : (
              <Field
                label="规则"
                htmlFor="ruleset-text"
                error={show('text')}
                hint="每行一条，# 开头的行是注释。Surge、Quantumult X、Clash 等格式的规则可以直接粘贴，Mio 会转换成 Mihomo 的写法。"
              >
                <Textarea
                  id="ruleset-text"
                  value={form.text}
                  onChange={(e) => put('text', e.target.value)}
                  className="min-h-48 font-mono text-[12.5px]"
                  spellCheck={false}
                  placeholder={
                    form.behavior === 'domain'
                      ? '# 公司内网\n+.example.com\nexample.org'
                      : form.behavior === 'ipcidr'
                        ? '10.0.0.0/8\n192.168.1.0/24'
                        : 'DOMAIN-SUFFIX,example.com\nPROCESS-NAME,ssh'
                  }
                />
              </Field>
            )}

            <Field
              label="名称"
              htmlFor="ruleset-name"
              error={show('name')}
              hint="在规则库和各个配置的规则里显示的名称。"
            >
              <Input
                id="ruleset-name"
                value={form.name}
                onChange={(e) => {
                  setNameTouched(true)
                  setNameError(null)
                  put('name', e.target.value)
                }}
                placeholder={remote ? '例如 Netflix' : '例如 公司内网'}
              />
            </Field>

            <Field
              label="说明"
              htmlFor="ruleset-note"
              hint="可以不填。写下它管哪些网站，以后好找。"
            >
              <Input
                id="ruleset-note"
                value={form.note}
                onChange={(e) => put('note', e.target.value)}
                placeholder="例如 流媒体解锁"
              />
            </Field>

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

            {remote && (
              <Field label="Mio 多久更新一次" hint="设备下次更新配置时拿到新的内容。">
                <Select
                  value={form.interval}
                  onChange={(v) => put('interval', v)}
                  options={intervals}
                  placeholder="每天"
                />
              </Field>
            )}
            <button type="submit" hidden />
          </form>

          <div ref={previewRef} className="min-w-0 scroll-mt-4 lg:sticky lg:top-0 lg:self-start">
            <RuleSetPreview
              spec={spec}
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
