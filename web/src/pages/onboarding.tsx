import { useMutation, useQuery } from '@tanstack/react-query'
import {
  ArrowLeftIcon,
  ChevronRightIcon,
  GlobeIcon,
  ServerIcon,
  CheckIcon,
  ClipboardPasteIcon,
  CopyIcon,
  DownloadIcon,
  FileUpIcon,
  LayoutTemplateIcon,
} from 'lucide-react'
import { useRef, useState, type ReactNode } from 'react'
import { navigate } from 'wouter/use-browser-location'

import logo from '@/assets/mio.svg'
import { providersOf } from '@/components/library/model'
import { SourceSheet, type AddMode } from '@/components/library/source-sheet'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Field, Input, Textarea } from '@/components/ui/input'
import { Segmented, Select } from '@/components/ui/menu'
import { Glow } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { queryClient } from '@/lib/query'
import { cn } from '@/lib/utils'
import { parseDoc } from '@/lib/yaml'
import { flush } from '@/store/editor'

type Source = 'template' | 'yaml' | 'url' | 'copy'

/** Whether a config shared from another Mio waits for subscriptions of this one. */
const hasSlots = (text: string) => providersOf(parseDoc(text)).some((p) => p.id === '')

/** A profile name from a file's, without what sharing added to it. */
const nameOfFile = (file: string) =>
  file
    .replace(/\.ya?ml$/i, '')
    .replace(/\s*分享$/, '')
    .trim()

function Choice({
  active,
  onClick,
  title,
  children,
}: {
  active: boolean
  onClick: () => void
  title: ReactNode
  children: ReactNode
}) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={active}
      onClick={onClick}
      className={cn(
        'flex flex-col items-start gap-1.5 rounded-lg border bg-card p-3.5 text-left shadow-xs transition-[border-color,box-shadow] outline-none hover:border-foreground/20 focus-visible:ring-[3px] focus-visible:ring-ring/30',
        active && 'border-brand/60 ring-[3px] ring-brand/12 hover:border-brand/60',
      )}
    >
      <span className="flex w-full items-center justify-between gap-2 text-sm font-medium">
        {title}
        <span
          className={cn(
            'flex size-4 shrink-0 items-center justify-center rounded-full border transition-colors',
            active ? 'border-brand bg-brand text-brand-foreground' : 'border-input bg-background',
          )}
        >
          {active && <CheckIcon className="size-2.5" strokeWidth={3.5} />}
        </span>
      </span>
      <span className="text-xs leading-relaxed text-muted-foreground">{children}</span>
    </button>
  )
}

/** First run and "新建配置": start from a template, pasted YAML, a URL or a copy. */
export function Onboarding() {
  const templates = useQuery({ queryKey: ['templates'], queryFn: api.templates })
  const profiles = useQuery({ queryKey: ['profiles'], queryFn: api.profiles })
  const library = useQuery({ queryKey: ['sources'], queryFn: api.sources })
  const [selected, setSelected] = useState<string[]>([])
  const [start, setStart] = useState(true)
  const [mode, setMode] = useState<AddMode | null>(null)
  const first = (profiles.data?.length ?? 0) === 0
  const [source, setSource] = useState<Source>('template')
  const [template, setTemplate] = useState('minimal')
  const [name, setName] = useState('')
  const [yaml, setYaml] = useState('')
  const [url, setUrl] = useState('')
  const [from, setFrom] = useState('')
  const fileInput = useRef<HTMLInputElement>(null)

  const create = useMutation({
    mutationFn: async (quick?: string) => {
      if (!(await flush())) throw new Error('请先保存当前配置')
      if (quick)
        return api.createProfile('我的配置', {
          case: 'template',
          value: { id: 'minimal', sourceIds: [quick] },
        })
      const title = name.trim() || defaultName()
      switch (source) {
        case 'template':
          return api.createProfile(title, {
            case: 'template',
            value: { id: template, sourceIds: selected },
          })
        case 'yaml':
          return api.createProfile(title, { case: 'yaml', value: yaml })
        case 'url':
          return api.createProfile(title, { case: 'url', value: url.trim() })
        case 'copy':
          return api.createProfile(title, { case: 'copyFrom', value: from })
      }
    },
    onSuccess: (p) => {
      void queryClient.invalidateQueries({ queryKey: ['profiles'] })
      void queryClient.invalidateQueries({ queryKey: ['sources'] })
      void queryClient.invalidateQueries({ queryKey: ['rulesets'] })
      // A shared config wants its subscriptions first.
      navigate(source === 'yaml' && hasSlots(yaml) ? `/p/${p.id}/proxies` : `/p/${p.id}`)
    },
  })

  const readFile = async (file: File) => {
    setYaml(await file.text())
    if (!name.trim()) setName(nameOfFile(file.name))
  }

  const defaultName = () => {
    if (source === 'copy')
      return `${profiles.data?.find((p) => p.id === from)?.name ?? '配置'} 副本`
    return first ? '我的配置' : '新配置'
  }

  const valid =
    (source === 'template' && template) ||
    (source === 'yaml' && yaml.trim()) ||
    (source === 'url' && /^https?:\/\/\S+$/.test(url.trim())) ||
    (source === 'copy' && from)

  if (profiles.isPending) return null
  if (first && start)
    return (
      <div className="relative isolate flex min-h-dvh flex-col items-center justify-center bg-app px-5 py-12">
        <Glow />
        <div className="grid w-full max-w-md gap-7">
          <div className="text-center">
            <img src={logo} alt="" className="mx-auto mb-4 size-12 drop-shadow-sm" />
            <h1 className="text-2xl font-semibold tracking-tight">欢迎使用 Mio</h1>
          </div>
          <div className="divide-y overflow-hidden rounded-2xl bg-card shadow-panel">
            {[
              {
                icon: GlobeIcon,
                title: '添加订阅',
                hint: '通过订阅链接导入节点',
                run: () => setMode('subscription'),
              },
              {
                icon: ServerIcon,
                title: '添加节点',
                hint: '手动添加、链接导入或二维码识别',
                run: () => setMode('manual'),
              },
              {
                icon: FileUpIcon,
                title: '导入配置',
                hint: '文件、网址或 YAML',
                run: () => {
                  setSource('yaml')
                  setStart(false)
                },
              },
              {
                icon: LayoutTemplateIcon,
                title: '从模板创建',
                hint: library.data?.length ? '从节点库选择来源' : '简洁、精细分流或空白配置',
                run: () => {
                  setSource('template')
                  setStart(false)
                },
              },
            ].map(({ icon: Icon, title, hint, run }) => (
              <button
                type="button"
                disabled={create.isPending}
                className="flex w-full items-center gap-4 p-5 text-left transition hover:bg-muted/60"
                key={title}
                onClick={run}
              >
                <span className="grid size-10 place-items-center rounded-xl bg-brand/10 text-brand">
                  <Icon className="size-5" />
                </span>
                <span className="grid flex-1 gap-1">
                  <span className="text-[15px] font-medium">{title}</span>
                  <span className="text-[13px] text-muted-foreground">{hint}</span>
                </span>
                <ChevronRightIcon className="size-4 text-muted-foreground" />
              </button>
            ))}
          </div>
          {create.isPending && (
            <p className="text-center text-sm text-muted-foreground">正在创建配置…</p>
          )}
        </div>
        <Dialog open={mode !== null} onOpenChange={(o) => !o && setMode(null)}>
          {mode && (
            <SourceSheet
              initialMode={mode}
              source={null}
              onDone={() => setMode(null)}
              onSaved={(s) => {
                setSelected([s.id])
                create.mutate(s.id, {
                  onError: () => {
                    setStart(false)
                    setSource('template')
                  },
                })
                return undefined
              }}
            />
          )}
        </Dialog>
      </div>
    )
  return (
    <div className="relative isolate min-h-full overflow-hidden bg-app px-4 py-12 sm:py-16">
      <Glow />
      {
        <Button
          variant="ghost"
          size="sm"
          className="absolute top-4 left-4 text-muted-foreground"
          onClick={() => (first ? setStart(true) : history.back())}
        >
          <ArrowLeftIcon />
          返回
        </Button>
      }
      <div className="mx-auto grid max-w-2xl gap-7">
        <div className="flex flex-col items-center text-center">
          <img src={logo} alt="" className="mb-5 size-11 drop-shadow-sm" />
          <h1 className="text-xl font-semibold tracking-tight">
            {first ? '创建首个配置' : '新建配置'}
          </h1>
        </div>
        <div className="grid gap-5 rounded-xl bg-card p-5 shadow-panel sm:p-6">
          <Segmented
            className="max-sm:grid max-sm:grid-cols-2"
            value={source}
            onChange={setSource}
            options={[
              {
                value: 'template',
                label: (
                  <>
                    <LayoutTemplateIcon />
                    模板
                  </>
                ),
              },
              {
                value: 'yaml',
                label: (
                  <>
                    <ClipboardPasteIcon />
                    粘贴 YAML
                  </>
                ),
              },
              {
                value: 'url',
                label: (
                  <>
                    <DownloadIcon />
                    通过链接导入
                  </>
                ),
              },
              ...(first
                ? []
                : [
                    {
                      value: 'copy' as const,
                      label: (
                        <>
                          <CopyIcon />
                          复制配置
                        </>
                      ),
                    },
                  ]),
            ]}
          />
          {source === 'template' && (
            <div role="radiogroup" aria-label="模板" className="grid gap-2.5 sm:grid-cols-3">
              {templates.data?.map((t) => (
                <Choice
                  key={t.id}
                  active={template === t.id}
                  onClick={() => setTemplate(t.id)}
                  title={t.name}
                >
                  {t.description}
                </Choice>
              ))}
            </div>
          )}
          {source === 'template' && !!library.data?.length && (
            <Field
              label="节点来源"
              aside={
                <button
                  className="text-xs text-brand"
                  onClick={() =>
                    setSelected(
                      selected.length === library.data.length ? [] : library.data.map((s) => s.id),
                    )
                  }
                >
                  {selected.length === library.data.length ? '清空' : '全选'}
                </button>
              }
            >
              <div className="max-h-48 divide-y overflow-auto rounded-lg border">
                {library.data.map((s) => (
                  <label key={s.id} className="flex items-center gap-3 p-3 text-sm hover:bg-muted">
                    <input
                      type="checkbox"
                      className="size-4 accent-brand"
                      checked={selected.includes(s.id)}
                      onChange={(e) =>
                        setSelected(
                          e.target.checked
                            ? [...selected, s.id]
                            : selected.filter((id) => id !== s.id),
                        )
                      }
                    />
                    <span className="flex-1 truncate">{s.name}</span>
                    <span className="text-xs text-muted-foreground">{s.state.count} 个节点</span>
                  </label>
                ))}
              </div>
            </Field>
          )}
          {source === 'yaml' && (
            <Field
              label="Mihomo 配置"
              hint="节点和远程规则集将保存到共享库。"
              aside={
                <Button
                  variant="ghost"
                  size="xs"
                  className="text-muted-foreground"
                  onClick={() => fileInput.current?.click()}
                >
                  <FileUpIcon />
                  选择文件
                </Button>
              }
            >
              <Textarea
                value={yaml}
                onChange={(e) => setYaml(e.target.value)}
                onDragOver={(e) => {
                  if (e.dataTransfer.types.includes('Files')) e.preventDefault()
                }}
                onDrop={(e) => {
                  const file = e.dataTransfer.files[0]
                  if (!file) return
                  e.preventDefault()
                  void readFile(file)
                }}
                className="h-64 font-mono text-xs"
                placeholder={'mixed-port: 7890\nproxies:\n  - …'}
              />
              <input
                ref={fileInput}
                type="file"
                accept=".yaml,.yml,application/yaml,text/yaml"
                hidden
                onChange={(e) => {
                  const file = e.target.files?.[0]
                  e.target.value = ''
                  if (file) void readFile(file)
                }}
              />
            </Field>
          )}
          {source === 'url' && (
            <Field
              label="配置文件地址"
              hint="仅导入当前版本。如需定期更新节点，请使用「添加订阅」。"
            >
              <Input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://…" />
            </Field>
          )}
          {source === 'copy' && (
            <Field label="源配置" hint="复制草稿及共享资源引用，不包含设备订阅链接和历史版本。">
              <Select
                value={from}
                onChange={setFrom}
                placeholder="选择配置"
                options={(profiles.data ?? []).map((p) => ({ value: p.id, label: p.name }))}
              />
            </Field>
          )}
          <Field label="名称" error={create.error ? errorMessage(create.error) : undefined}>
            <Input
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder={defaultName()}
              maxLength={60}
            />
          </Field>
          <div className="flex justify-end">
            <Button disabled={!valid || create.isPending} onClick={() => create.mutate(undefined)}>
              {create.isPending ? '正在创建…' : '创建并打开'}
            </Button>
          </div>
        </div>
      </div>
    </div>
  )
}
