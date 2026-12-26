import { Code } from '@connectrpc/connect'
import { useMutation, useQuery } from '@tanstack/react-query'
import {
  ArrowLeftIcon,
  ChevronRightIcon,
  ClipboardPasteIcon,
  CopyIcon,
  DownloadIcon,
  FileUpIcon,
  GlobeIcon,
  LayoutTemplateIcon,
  ServerIcon,
  type LucideIcon,
} from 'lucide-react'
import { useRef, useState } from 'react'
import { navigate } from 'wouter/use-browser-location'

import logo from '@/assets/mio.svg'
import { providersOf } from '@/components/library/model'
import type { AddMode } from '@/components/library/model'
import { SourceChecks } from '@/components/library/source-checks'
import { SourceSheet } from '@/components/library/source-sheet'
import { NAME_TAKEN } from '@/components/profiles/name-editor'
import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import { Choices } from '@/components/ui/choices'
import { DialogFor } from '@/components/ui/dialog'
import { Field, useRefusal } from '@/components/ui/field'
import { Input, Textarea } from '@/components/ui/input'
import { Segmented, Select, type Option } from '@/components/ui/menu'
import { Glow } from '@/components/ui/misc'
import { api, errorMessage, isCode, isOnlyNodes } from '@/lib/api'
import { expired, isHTTP, unavailable } from '@/lib/library'
import { goBack } from '@/lib/pages'
import { isPasted, takeLines } from '@/lib/pasted'
import { queries, queryClient } from '@/lib/query'
import type { Source } from '@/lib/types'
import { useTitle } from '@/lib/use-title'
import { copyName, uniqueName } from '@/lib/utils'
import { parseDoc } from '@/lib/yaml/doc'
import { flush } from '@/store/editor'

/** What a profile is made from. */
type Origin = 'template' | 'yaml' | 'url' | 'copy'

const ORIGINS: Option<Origin>[] = [
  { value: 'template', label: '模板', icon: <LayoutTemplateIcon /> },
  { value: 'yaml', label: '粘贴 YAML', icon: <ClipboardPasteIcon /> },
  { value: 'url', label: '通过链接导入', icon: <DownloadIcon /> },
]
const COPY: Option<Origin> = { value: 'copy', label: '复制配置', icon: <CopyIcon /> }

/** The template with what everyone needs, for those who only add their nodes. */
const PLAIN = 'minimal'

/** Whether a config shared from another Mio waits for subscriptions of this one. */
const hasSlots = (text: string) => providersOf(parseDoc(text)).some((p) => p.id === '')

/** A profile name from a file's, without what sharing added to it. */
const nameOfFile = (file: string) =>
  file
    .replace(/\.ya?ml$/i, '')
    .replace(/\s*分享$/, '')
    .trim()

/** The first page of a new Mio: what there is to start from. */
function Welcome({
  busy,
  library,
  onStart,
  onAdded,
}: {
  busy: boolean
  /** Whether there are nodes already. */
  library: boolean
  onStart: (origin: Origin) => void
  onAdded: (source: Source) => void
}) {
  const [adding, setAdding] = useState<AddMode | null>(null)
  const ways: { icon: LucideIcon; title: string; hint: string; run: () => void }[] = [
    {
      icon: GlobeIcon,
      title: '添加订阅',
      hint: '粘贴订阅链接，节点会定时更新',
      run: () => setAdding('subscription'),
    },
    {
      icon: ServerIcon,
      title: '添加节点',
      hint: '分享链接、二维码或手动填写',
      run: () => setAdding('import'),
    },
    {
      icon: FileUpIcon,
      title: '导入配置',
      hint: '已有的 Clash 或 Mihomo 配置',
      run: () => onStart('yaml'),
    },
    {
      icon: LayoutTemplateIcon,
      title: '从模板创建',
      hint: library ? '选择模板和节点库中的来源' : '精细分流或空白配置，之后再添加节点',
      run: () => onStart('template'),
    },
  ]
  return (
    <main className="relative isolate flex min-h-dvh flex-col items-center justify-center bg-app px-5 py-12">
      <Glow />
      <div className="grid w-full max-w-md gap-7">
        <div className="text-center">
          <img src={logo} alt="" className="mx-auto mb-4 size-12 drop-shadow-sm" />
          <h1 className="text-2xl font-semibold tracking-tight">欢迎使用 Mio</h1>
          <p className="mt-2 text-sm leading-relaxed text-balance text-muted-foreground">
            添加订阅或节点，Mio 会自动生成一份可以直接使用的配置。
          </p>
        </div>
        <div className="divide-y overflow-hidden rounded-2xl bg-card shadow-panel">
          {ways.map(({ icon: Icon, title, hint, run }) => (
            <button
              type="button"
              disabled={busy}
              className="flex w-full items-center gap-4 p-5 text-left transition outline-none hover:bg-muted/60 focus-visible:bg-muted/60"
              key={title}
              onClick={run}
            >
              <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-brand/10 text-brand">
                <Icon className="size-5" />
              </span>
              <span className="grid min-w-0 flex-1 gap-1">
                <span className="text-[15px] font-medium">{title}</span>
                <span className="text-[13px] text-muted-foreground">{hint}</span>
              </span>
              <ChevronRightIcon className="size-4 shrink-0 text-muted-foreground" />
            </button>
          ))}
        </div>
        <p role="status" className="h-5 text-center text-sm text-muted-foreground">
          {busy && '正在创建配置…'}
        </p>
      </div>
      <DialogFor value={adding} onClose={() => setAdding(null)}>
        {(mode) => (
          <SourceSheet
            initialMode={mode}
            source={null}
            onDone={() => setAdding(null)}
            onSaved={(source) => {
              onAdded(source)
              return undefined
            }}
          />
        )}
      </DialogFor>
    </main>
  )
}

/** First run and "新建配置": start from a template, pasted YAML, a URL or a copy. */
export function Onboarding() {
  const templates = useQuery({ queryKey: ['templates'], queryFn: api.templates })
  const profiles = useQuery(queries.profiles)
  const library = useQuery(queries.sources)
  const first = (profiles.data?.length ?? 0) === 0
  const [welcome, setWelcome] = useState(true)
  const [origin, setOrigin] = useState<Origin>('template')
  const [template, setTemplate] = useState(PLAIN)
  // The sources a template gets; all that work unless some are picked.
  const [picked, setPicked] = useState<string[] | null>(null)
  const [name, setName] = useState('')
  const [yaml, setYaml] = useState('')
  const [url, setUrl] = useState('')
  const [from, setFrom] = useState('')
  // What goes into the library instead, being no config.
  const [adding, setAdding] = useState<string | null>(null)
  const fileInput = useRef<HTMLInputElement>(null)

  useTitle(first ? undefined : '新建配置')

  const ready = templates.data !== undefined && library.data !== undefined
  const sources = library.data ?? []
  const everything = sources.map((s) => s.id)
  const works = ({ state }: Source) => !unavailable(state) && !expired(state)
  const selected = picked ?? sources.filter(works).map((s) => s.id)

  const names = (profiles.data ?? []).map((p) => p.name)
  const copied = profiles.data?.find((p) => p.id === from)?.name ?? '配置'
  const defaultName =
    origin === 'copy' ? copyName(copied, names) : uniqueName(first ? '我的配置' : '新配置', names)
  const create = useMutation({
    mutationFn: async (added?: Source) => {
      if (!(await flush())) throw new Error('请先保存当前配置')
      const title = name.trim() || defaultName
      if (added) {
        const value = { id: PLAIN, sourceIds: [added.id] }
        return api.createProfile(title, { case: 'template', value })
      }
      switch (origin) {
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
    onSuccess: () => {
      void queryClient.invalidateQueries(queries.profiles)
      void queryClient.invalidateQueries(queries.sources)
      void queryClient.invalidateQueries(queries.ruleSets)
    },
    // What went wrong is said in the form.
    onError: () => setWelcome(false),
  })
  /** Creates it, with a source that was just added for it, and opens it unless this page is left. */
  const createAndOpen = (added?: Source) =>
    create.mutate(added, {
      onSuccess: (p) =>
        // A shared config wants its subscriptions first.
        navigate(origin === 'yaml' && hasSlots(yaml) ? `/p/${p.id}/proxies` : `/p/${p.id}`),
    })

  const readFile = async (file: File) => {
    setYaml(await file.text())
    create.reset()
    if (!name.trim()) setName(nameOfFile(file.name))
  }

  // A config that cannot be used says so at its field, and so does a name that
  // is taken; anything else is said below.
  const said = create.error && errorMessage(create.error)
  const unfit =
    isCode(create.error, Code.InvalidArgument) && (origin === 'yaml' || origin === 'url')
  const taken = names.includes(name.trim()) || isCode(create.error, Code.AlreadyExists)
  const { around } = useRefusal<HTMLFormElement>((unfit || taken) && create.error)
  const refusal = unfit && (
    <span className="flex flex-wrap items-center justify-between gap-2">
      {said}
      {isOnlyNodes(create.error) && (
        <Button
          type="button"
          size="xs"
          variant="outline"
          className="text-foreground"
          onClick={() => setAdding(origin === 'url' ? url.trim() : yaml)}
        >
          {origin === 'url' ? '添加为订阅' : '添加到节点库'}
        </Button>
      )}
    </span>
  )
  const valid = {
    template: ready,
    yaml: yaml.trim() !== '',
    url: isHTTP(url),
    copy: from !== '',
  }[origin]

  if (!profiles.data) return <Awaiting of={profiles} className="min-h-dvh" />
  if (first && welcome)
    return (
      <Welcome
        busy={create.isPending}
        library={sources.length > 0}
        onStart={(origin) => {
          setOrigin(origin)
          setWelcome(false)
        }}
        onAdded={createAndOpen}
      />
    )
  return (
    <main className="relative isolate min-h-full overflow-hidden bg-app px-4 py-12 sm:py-16">
      <Glow />
      <Button
        variant="ghost"
        size="sm"
        className="absolute top-4 left-4 text-muted-foreground"
        onClick={() => (first ? setWelcome(true) : goBack())}
      >
        <ArrowLeftIcon />
        返回
      </Button>
      <div className="mx-auto grid max-w-2xl grid-cols-1 gap-7">
        <div className="flex flex-col items-center text-center">
          <img src={logo} alt="" className="mb-5 size-11 drop-shadow-sm" />
          <h1 className="text-xl font-semibold tracking-tight">
            {first ? '创建首个配置' : '新建配置'}
          </h1>
        </div>
        <form
          ref={around}
          className="grid grid-cols-1 gap-5 rounded-xl bg-card p-5 shadow-panel sm:p-6"
          onSubmit={(e) => {
            e.preventDefault()
            if (valid && !taken && !create.isPending) createAndOpen()
          }}
        >
          <Segmented
            full
            aria-label="创建方式"
            className="max-sm:grid max-sm:grid-cols-2"
            value={origin}
            onChange={(next) => {
              setOrigin(next)
              create.reset()
            }}
            options={first ? ORIGINS : [...ORIGINS, COPY]}
          />
          {origin === 'template' && !ready && (
            <Awaiting of={[templates, library]} className="py-6" />
          )}
          {origin === 'template' && ready && (
            <Choices
              aria-label="模板"
              value={template}
              onChange={setTemplate}
              options={(templates.data ?? []).map((t) => ({
                value: t.id,
                label: t.name,
                hint: t.description,
              }))}
              className="sm:grid-cols-3"
            />
          )}
          {origin === 'template' && ready && sources.length > 0 && (
            <Field
              group
              label="节点来源"
              aside={
                sources.length > 1 && (
                  <Button
                    variant="ghost"
                    size="xs"
                    className="text-muted-foreground"
                    onClick={() => setPicked(selected.length === sources.length ? [] : everything)}
                  >
                    {selected.length === sources.length ? '清空' : '全选'}
                  </Button>
                )
              }
            >
              <SourceChecks sources={sources} selected={selected} onChange={setPicked} />
            </Field>
          )}
          {origin === 'yaml' && (
            <Field
              label="Clash 或 Mihomo 配置"
              hint="节点会存入节点库，规则集存入规则库，其余设置保留在配置里。"
              error={refusal}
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
                onChange={(e) => {
                  const text = e.target.value
                  if (isHTTP(text) && isPasted(e, yaml)) {
                    setUrl(text.trim())
                    setOrigin('url')
                  } else setYaml(text)
                  create.reset()
                }}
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
          {origin === 'url' && (
            <Field
              label="配置文件地址"
              hint="只导入当前内容，之后不会更新。需要定时更新的节点请作为订阅添加到节点库。"
              error={refusal}
            >
              <Input
                value={url}
                onPaste={(e) =>
                  takeLines(e, (text) => {
                    setYaml(text)
                    setOrigin('yaml')
                    create.reset()
                  })
                }
                onChange={(e) => {
                  setUrl(e.target.value)
                  create.reset()
                }}
                placeholder="https://…"
              />
            </Field>
          )}
          {origin === 'copy' && (
            <Field label="源配置" hint="复制草稿，不包括设备和历史版本。节点库和规则库照常共用。">
              <Select
                value={from}
                onChange={setFrom}
                placeholder="选择配置"
                options={(profiles.data ?? []).map((p) => ({ value: p.id, label: p.name }))}
              />
            </Field>
          )}
          <Field label="名称" error={taken && NAME_TAKEN}>
            <Input
              value={name}
              onChange={(e) => {
                setName(e.target.value)
                create.reset()
              }}
              placeholder={defaultName}
              maxLength={60}
            />
          </Field>
          <div className="flex flex-wrap items-center justify-end gap-x-4 gap-y-2">
            {said && !unfit && !taken && (
              <p role="alert" className="min-w-0 flex-1 text-sm text-destructive wrap-anywhere">
                {said}
              </p>
            )}
            <Button type="submit" disabled={!valid || taken || create.isPending}>
              {create.isPending ? '正在创建…' : '创建并打开'}
            </Button>
          </div>
        </form>
      </div>
      <DialogFor value={adding} onClose={() => setAdding(null)}>
        {(start) => (
          <SourceSheet
            source={null}
            start={start}
            onDone={() => setAdding(null)}
            onSaved={(source) => {
              createAndOpen(source)
              return undefined
            }}
          />
        )}
      </DialogFor>
    </main>
  )
}
