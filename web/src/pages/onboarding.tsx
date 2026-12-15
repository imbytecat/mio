import { useMutation, useQuery } from '@tanstack/react-query'
import {
  ArrowLeftIcon,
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
import { Button } from '@/components/ui/button'
import { Field, Input, Textarea } from '@/components/ui/input'
import { Segmented, Select } from '@/components/ui/menu'
import { Glow } from '@/components/ui/misc'
import { api, errorMessage, type CreateProfile } from '@/lib/api'
import { queryClient } from '@/lib/query'
import { cn } from '@/lib/utils'
import { parseDoc } from '@/lib/yaml'
import { flush } from '@/store/editor'

type Source = 'template' | 'yaml' | 'url' | 'copy'

/** Whether a config shared from another Mio waits for subscriptions of this one. */
const hasSlots = (text: string) =>
  providersOf(parseDoc(text)).some((p) => p.kind === 'library' && p.id === '')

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
  const first = (profiles.data?.length ?? 0) === 0
  const [source, setSource] = useState<Source>('template')
  const [template, setTemplate] = useState('minimal')
  const [name, setName] = useState('')
  const [yaml, setYaml] = useState('')
  const [url, setUrl] = useState('')
  const [from, setFrom] = useState('')
  const fileInput = useRef<HTMLInputElement>(null)

  const create = useMutation({
    mutationFn: async () => {
      await flush()
      const body: CreateProfile = { name: name.trim() || defaultName() }
      if (source === 'template') body.template = template
      if (source === 'yaml') body.yaml = yaml
      if (source === 'url') body.url = url.trim()
      if (source === 'copy') body.from = from
      return api.createProfile(body)
    },
    onSuccess: (p) => {
      void queryClient.invalidateQueries({ queryKey: ['profiles'] })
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

  return (
    <div className="relative isolate min-h-full overflow-hidden bg-app px-4 py-12 sm:py-16">
      <Glow />
      {!first && (
        <Button
          variant="ghost"
          size="sm"
          className="absolute top-4 left-4 text-muted-foreground"
          onClick={() => history.back()}
        >
          <ArrowLeftIcon />
          返回
        </Button>
      )}
      <div className="mx-auto grid max-w-2xl gap-7">
        <div className="flex flex-col items-center text-center">
          <img src={logo} alt="" className="mb-5 size-11 drop-shadow-sm" />
          <h1 className="text-xl font-semibold tracking-tight">
            {first ? '创建第一份配置' : '新建配置'}
          </h1>
          <p className="mt-1.5 max-w-md text-sm leading-relaxed text-balance text-muted-foreground">
            一份配置就是一个 Mihomo
            配置文件：节点、策略组和规则。之后可以在面板里逐项修改，也可以直接编辑 YAML。
          </p>
        </div>
        <div className="grid gap-5 rounded-xl bg-card p-5 shadow-panel sm:p-6">
          <Segmented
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
                    从网址导入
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
                          复制现有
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
          {source === 'yaml' && (
            <Field
              label="Mihomo 配置"
              hint="原样保存，注释和顺序都会保留。朋友分享的配置也粘贴在这里，或者读取发来的文件，创建后在「节点」页给每个订阅选一个你自己的。"
              aside={
                <Button
                  variant="ghost"
                  size="xs"
                  className="text-muted-foreground"
                  onClick={() => fileInput.current?.click()}
                >
                  <FileUpIcon />
                  读取文件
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
              hint="下载一次完整的 Mihomo / Clash 配置作为起点。只想添加机场节点的话，用模板创建后在「节点」里添加订阅更合适。"
            >
              <Input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://…" />
            </Field>
          )}
          {source === 'copy' && (
            <Field label="复制哪一份" hint="复制当前草稿，不包括订阅链接和历史版本。">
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
            <Button disabled={!valid || create.isPending} onClick={() => create.mutate()}>
              {create.isPending ? '正在创建…' : '创建并打开'}
            </Button>
          </div>
        </div>
      </div>
    </div>
  )
}
