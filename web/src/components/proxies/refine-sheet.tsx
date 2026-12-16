import { useQuery } from '@tanstack/react-query'
import { PlusIcon, RotateCcwIcon, Trash2Icon } from 'lucide-react'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'

import { SETTABLE, sourceSpec, type Provider } from '@/components/library/model'
import { RegionChips, patternParts, togglePattern } from '@/components/region-chips'
import { Button } from '@/components/ui/button'
import { SheetContent, SheetLayout } from '@/components/ui/dialog'
import { Field, Input } from '@/components/ui/input'
import { Select } from '@/components/ui/menu'
import { Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import type { Source } from '@/lib/types'
import { edit } from '@/lib/yaml'
import { apply, useEditor } from '@/store/editor'

import { useDebounced, typeLabel } from './helpers'
import { exactPattern, refinement, setRefinement, type Refinement } from './refinement'
import { Problems } from './section'

export function RefineSheet({
  provider,
  source,
  onDone,
}: {
  provider: Provider
  source: Source | undefined
  onDone: () => void
}) {
  const name = provider.name
  const text = useEditor((s) => s.text)
  const profile = useEditor((s) => s.name)
  const [form, setForm] = useState(() => refinement(provider))
  const change = (v: Partial<Refinement>) => setForm((f) => ({ ...f, ...v }))
  const next = useMemo(() => edit(text, (d) => setRefinement(d, name, form)), [text, name, form])
  const draft = useDebounced(next, 220)
  const preview = useQuery({
    queryKey: ['refine', draft],
    queryFn: () => api.inspect(draft!),
    enabled: !!draft,
    gcTime: 0,
    retry: false,
    refetchInterval: (q) => (q.state.data?.providers[name]?.status === 'pending' ? 1800 : false),
  })
  const [individual, setIndividual] = useState(false)
  const [query, setQuery] = useState('')
  const library = useQuery({
    queryKey: ['refinement-options', source?.id, source?.updated, source?.state.fetched],
    queryFn: () => api.previewSource(sourceSpec(source!)),
    enabled: individual && !!source,
    refetchInterval: (q) => (q.state.data?.state.status === 'pending' ? 1500 : false),
  })
  const names = useMemo(
    () => [...new Set(library.data?.nodes.filter((n) => !n.dropped).map((n) => n.name))],
    [library.data],
  )
  const matches = names.filter((n) => n.toLowerCase().includes(query.trim().toLowerCase()))
  const excluded = new Set(patternParts(form.exclude))
  const state = preview.data?.providers[name]
  const busy = next !== draft || preview.isFetching
  const problems =
    preview.data?.diagnostics.filter(
      (d) => d.path[0] === 'proxy-providers' && d.path[1] === name,
    ) ?? []
  const nodes = preview.data?.nodes.filter((n) => n.source === name) ?? []
  const error = preview.error ? errorMessage(preview.error) : preview.data?.error
  const incomplete = form.rename.some((r) => !r.pattern && r.target)
  const save = () => {
    if (!apply((d) => setRefinement(d, name, form), '调整 ' + name + ' 的节点')) return
    toast.success('已写入「' + profile + '」草稿')
    onDone()
  }
  return (
    <SheetContent>
      <SheetLayout
        title={'精修 · ' + name}
        description={'仅影响「' + profile + '」。'}
        footer={
          <>
            <Button variant="ghost" className="mr-auto" onClick={() => setForm(refinement())}>
              <RotateCcwIcon />
              恢复继承
            </Button>
            <Button variant="outline" onClick={onDone}>
              取消
            </Button>
            <Button
              disabled={
                busy || !next || !!error || incomplete || problems.some((p) => p.level === 'error')
              }
              onClick={save}
            >
              写入草稿
            </Button>
          </>
        }
      >
        <div className="grid min-w-0 gap-6">
          <div className="rounded-xl border bg-muted/30 p-3">
            <div className="flex items-center gap-2 text-sm font-medium" aria-live="polite">
              生效预览{' '}
              {busy ? (
                <Spinner />
              ) : (
                <span className="text-brand tabular">
                  {nodes.length} / {state?.total ?? state?.count ?? 0} 个节点
                </span>
              )}
            </div>
            {error && <p className="text-sm text-destructive">{error}</p>}
            {state?.error && <p className="text-xs text-warning">{state.error}</p>}
            <Problems items={problems} className="mt-2" />
            {nodes.length > 0 && (
              <div className="mt-2 max-h-28 overflow-auto text-xs leading-6 text-muted-foreground">
                {nodes.slice(0, 100).map((n) => (
                  <div key={n.name} className="truncate">
                    {n.name} · {typeLabel(n.type)}
                    {n.udp ? ' · UDP' : ''}
                  </div>
                ))}
                {nodes.length > 100 ? '仅预览前 100 个节点' : ''}
              </div>
            )}
          </div>
          <Field label="保留地区">
            <RegionChips value={form.filter} onChange={(filter) => change({ filter })} />
          </Field>
          <div className="grid gap-3">
            <Field label="排除">
              <RegionChips
                exclude
                value={form.exclude}
                onChange={(exclude) => change({ exclude })}
              />
            </Field>
            {source && (
              <details onToggle={(e) => setIndividual(e.currentTarget.open)}>
                <summary className="cursor-pointer text-sm font-medium">排除指定节点</summary>
                {individual && (
                  <div className="mt-3 grid gap-2">
                    <Input
                      aria-label="查找要排除的节点"
                      placeholder="搜索节点名称"
                      value={query}
                      onChange={(e) => setQuery(e.target.value)}
                    />
                    <div className="max-h-48 divide-y overflow-auto rounded-lg border">
                      {library.isPending ? (
                        <Spinner />
                      ) : library.error ? (
                        <p className="p-3 text-sm text-destructive">
                          {errorMessage(library.error)}
                        </p>
                      ) : !matches.length ? (
                        <p className="p-3 text-xs text-muted-foreground">没有匹配的节点</p>
                      ) : (
                        matches.slice(0, 150).map((n) => {
                          const pattern = exactPattern(n)
                          return (
                            <label
                              className="flex cursor-pointer items-center gap-3 p-2.5 text-sm hover:bg-muted"
                              key={n}
                            >
                              <input
                                type="checkbox"
                                className="size-4 accent-brand"
                                checked={excluded.has(pattern)}
                                onChange={() =>
                                  change({ exclude: togglePattern(form.exclude, pattern) })
                                }
                              />
                              <span className="truncate">{n}</span>
                            </label>
                          )
                        })
                      )}
                      {matches.length > 150 && (
                        <p className="p-2 text-xs text-muted-foreground">
                          仅显示前 150 个，请搜索名称
                        </p>
                      )}
                    </div>
                  </div>
                )}
              </details>
            )}
            <details>
              <summary className="cursor-pointer text-sm font-medium">高级筛选</summary>
              <div className="mt-4 grid gap-4">
                <Field label="保留名称（正则）">
                  <Input
                    aria-label="只保留"
                    value={form.filter}
                    placeholder="全部地区"
                    onChange={(e) => change({ filter: e.target.value })}
                  />
                </Field>
                <Field label="排除名称（正则）">
                  <Input
                    aria-label="排除"
                    value={form.exclude}
                    placeholder="例如 试用|过期"
                    onChange={(e) => change({ exclude: e.target.value })}
                  />
                </Field>
                <Field label="排除协议">
                  <Input
                    aria-label="排除协议"
                    value={form.types}
                    placeholder="例如 http|socks5"
                    onChange={(e) => change({ types: e.target.value })}
                  />
                </Field>
              </div>
            </details>
          </div>
          <section className="grid gap-3 border-t pt-4">
            <div className="grid grid-cols-2 gap-3">
              {(['prefix', 'suffix'] as const).map((k) => (
                <Field key={k} label={k === 'prefix' ? '名称前缀' : '名称后缀'} htmlFor={k}>
                  <Input id={k} value={form[k]} onChange={(e) => change({ [k]: e.target.value })} />
                </Field>
              ))}
            </div>
            {form.rename.map((r, i) => (
              <div key={i} className="flex items-center gap-2">
                {(['pattern', 'target'] as const).map((k) => (
                  <Input
                    key={k}
                    aria-label={k === 'pattern' ? '查找' : '替换为'}
                    placeholder={k === 'pattern' ? '查找（正则）' : '替换为，留空删除'}
                    value={r[k]}
                    onChange={(e) =>
                      change({
                        rename: form.rename.map((old, at) =>
                          at === i ? { ...old, [k]: e.target.value } : old,
                        ),
                      })
                    }
                  />
                ))}
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label="删除改名规则"
                  onClick={() => change({ rename: form.rename.filter((_, at) => at !== i) })}
                >
                  <Trash2Icon />
                </Button>
              </div>
            ))}
            {incomplete && <p className="text-xs text-destructive">请填写查找表达式</p>}
            <Button
              size="sm"
              variant="outline"
              className="justify-self-start"
              onClick={() => change({ rename: [...form.rename, { pattern: '', target: '' }] })}
            >
              <PlusIcon />
              添加改名规则
            </Button>
          </section>
          <details className="border-t pt-4">
            <summary className="cursor-pointer text-sm font-medium">节点参数</summary>
            <section className="mt-4 grid gap-4">
              {SETTABLE.map(({ key, label, hint }) => (
                <div key={key} className="flex items-center justify-between gap-4">
                  <div className="grid gap-1 text-sm">
                    {label}
                    <span className="text-xs text-muted-foreground">{hint}</span>
                  </div>
                  <Select
                    className="w-28 shrink-0"
                    size="sm"
                    aria-label={label}
                    options={[
                      { value: 'keep', label: '继承' },
                      { value: 'on', label: '开启' },
                      { value: 'off', label: '关闭' },
                    ]}
                    value={form.set[key] === undefined ? 'keep' : form.set[key] ? 'on' : 'off'}
                    onChange={(v) => {
                      const set = { ...form.set }
                      if (v === 'keep') delete set[key]
                      else set[key] = v === 'on'
                      change({ set })
                    }}
                  />
                </div>
              ))}
            </section>
          </details>
        </div>
      </SheetLayout>
    </SheetContent>
  )
}
