import {
  ChevronRightIcon,
  ClipboardPasteIcon,
  PencilIcon,
  PencilLineIcon,
  Trash2Icon,
  XIcon,
} from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { toast } from 'sonner'

import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { SheetContent, SheetLayout } from '@/components/ui/dialog'
import { Field, Input, Textarea } from '@/components/ui/input'
import { Select, Switch, Tooltip } from '@/components/ui/menu'
import { Mono } from '@/components/ui/misc'
import { cn } from '@/lib/utils'
import { keyedItems, outboundNames, uniqueName } from '@/lib/yaml'
import { apply, useDoc, useEditor } from '@/store/editor'

import { GroupChecklist } from './group-checklist'
import {
  address,
  checkProxyYAML,
  groupInfos,
  nameFromURL,
  NEW_PROXY,
  summarize,
  typeLabel,
} from './helpers'
import { NodeDialog, PasteDialog } from './node-dialogs'
import { ProxyPreview } from './preview'
import {
  hasAdvanced,
  newKey,
  previewSpec,
  readForm,
  saveSource,
  validate,
  validURL,
  type Form,
  type Kind,
} from './source'

const INTERVALS = [
  { value: '3600', label: '每小时' },
  { value: '21600', label: '每 6 小时' },
  { value: '43200', label: '每 12 小时' },
  { value: '86400', label: '每天' },
]

/** What to open on top of a new set right away. */
export type Start = 'paste' | 'write'

type NodeDialogState = { kind: 'paste' } | { kind: 'node'; key: number | null }

function ClearButton({ onClick, label }: { onClick: () => void; label: string }) {
  return (
    <Button
      variant="ghost"
      size="icon-sm"
      onClick={onClick}
      aria-label={label}
      className="shrink-0 text-muted-foreground"
    >
      <XIcon />
    </Button>
  )
}

function Advanced({
  open,
  onToggle,
  summary,
  children,
}: {
  open: boolean
  onToggle: () => void
  summary: string
  children: ReactNode
}) {
  return (
    <div className="grid gap-4 border-t pt-4">
      <button
        type="button"
        onClick={onToggle}
        className="flex items-center gap-1.5 text-sm font-medium"
        aria-expanded={open}
      >
        <ChevronRightIcon
          className={cn('size-4 text-muted-foreground transition-transform', open && 'rotate-90')}
        />
        高级选项
        <span className="text-xs font-normal text-muted-foreground">{summary}</span>
      </button>
      {open && <div className="grid gap-5">{children}</div>}
    </div>
  )
}

/**
 * Adds or edits a subscription or a set of nodes written into the config,
 * with what devices get previewed next to the form.
 */
export function SourceSheet({
  kind,
  name,
  url = '',
  start,
  onDone,
  onSubscribe,
}: {
  kind: Kind
  name: string | null
  /** Prefills the link of a new subscription. */
  url?: string | undefined
  start?: Start | undefined
  onDone: () => void
  /** A subscription link was pasted where nodes were expected. */
  onSubscribe: (url: string) => void
}) {
  const doc = useDoc()
  const groups = useMemo(() => groupInfos(doc), [doc])
  const [initial] = useState<Form>(() =>
    readForm(doc, kind, name, groups, url, useEditor.getState().text),
  )
  const [form, setForm] = useState<Form>(initial)
  const [nameTouched, setNameTouched] = useState(Boolean(name))
  const [touched, setTouched] = useState(false)
  const [advanced, setAdvanced] = useState(() => hasAdvanced(initial))
  const [dialog, setDialog] = useState<NodeDialogState | null>(() =>
    start === 'paste' ? { kind: 'paste' } : start === 'write' ? { kind: 'node', key: null } : null,
  )
  const providers = useMemo(
    () =>
      keyedItems(doc, 'proxy-providers')
        .map((p) => p.name)
        .filter((n) => n !== name),
    [doc, name],
  )
  const groupNames = useMemo(() => outboundNames(doc).groups, [doc])
  const errors = validate(form, providers, groupNames)
  const valid = Object.keys(errors).length === 0
  const set = <K extends keyof Form>(key: K, v: Form[K]) => setForm((f) => ({ ...f, [key]: v }))
  const show = (key: keyof Form) => (touched ? errors[key] : undefined)
  const http = form.kind === 'http'
  const spec = useMemo(() => previewSpec(doc, name, form, initial), [doc, name, form, initial])
  const names = form.nodes.map((n) => n.summary.name)

  const setURL = (url: string) => {
    setForm((f) => {
      const next = { ...f, url }
      if (!nameTouched) {
        const base = nameFromURL(url)
        next.name = base ? uniqueName(base, [...providers, ...groupNames]) : ''
      }
      return next
    })
  }

  const saveNode = (key: number | null, text: string) => {
    const checked = checkProxyYAML(text)
    if (!('node' in checked)) return
    const summary = summarize(checked.node)
    setForm((f) => ({
      ...f,
      nodes:
        key === null
          ? [...f.nodes, { key: newKey(), text, summary }]
          : f.nodes.map((n) => (n.key === key ? { ...n, text, summary } : n)),
    }))
    setDialog(null)
  }

  const save = () => {
    setTouched(true)
    if (!valid) {
      if (errors.headers || errors.hcInterval || errors.hcTimeout) setAdvanced(true)
      return
    }
    const finalName = form.name.trim()
    const what = http ? '订阅' : '节点组'
    const ok = apply(
      (d) => saveSource(d, name, form, initial, groups, useEditor.getState().text),
      name ? `编辑${what} ${finalName}` : `添加${what} ${finalName}`,
    )
    if (!ok) {
      toast.error('YAML 有语法错误，请先在 YAML 页修复')
      return
    }
    toast.success(name ? '已保存' : http ? '已添加订阅，正在下载节点…' : `已添加「${finalName}」`)
    onDone()
  }

  const intervalOptions =
    form.interval === '' || INTERVALS.some((i) => i.value === form.interval)
      ? INTERVALS
      : [...INTERVALS, { value: form.interval, label: `每 ${form.interval} 秒` }]

  const editing = dialog?.kind === 'node' ? form.nodes.find((n) => n.key === dialog.key) : undefined

  return (
    <SheetContent className="lg:max-w-4xl">
      <SheetLayout
        title={
          name
            ? http
              ? `编辑订阅「${name}」`
              : `编辑「${name}」`
            : http
              ? '添加订阅'
              : '新建一组手动节点'
        }
        description={
          name
            ? '改名会同步更新策略组里的引用。'
            : http
              ? '粘贴机场给的 Clash / Mihomo 订阅链接，右边会显示下载到的节点。'
              : '自建的服务器或单独买的线路放在一组里，策略组像使用订阅一样使用整组。'
        }
        footer={
          <>
            <Button variant="outline" onClick={onDone}>
              取消
            </Button>
            <Button onClick={save} disabled={touched && !valid}>
              {name ? '保存' : '添加'}
            </Button>
          </>
        }
      >
        <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,19rem)]">
          <form
            className="grid content-start gap-5"
            onSubmit={(e) => {
              e.preventDefault()
              save()
            }}
          >
            {http && (
              <Field
                label="订阅链接"
                htmlFor="provider-url"
                error={show('url')}
                hint="链接里通常带着账号令牌，不要外传。设备拿到的配置里只有节点，不含这个链接。"
              >
                <Input
                  id="provider-url"
                  value={form.url}
                  onChange={(e) => setURL(e.target.value)}
                  placeholder="https://…"
                  autoFocus={!name}
                  autoComplete="off"
                />
              </Field>
            )}

            <Field
              label="名称"
              htmlFor="provider-name"
              error={show('name')}
              hint="策略组用这个名称引用它。"
            >
              <Input
                id="provider-name"
                value={form.name}
                onChange={(e) => {
                  setNameTouched(true)
                  set('name', e.target.value)
                }}
                placeholder={http ? '例如 机场A' : '例如 家宽'}
              />
            </Field>

            {http ? (
              <Field label="Mio 多久更新一次" hint="设备下次更新配置时拿到新的节点。">
                <Select
                  value={form.interval}
                  onChange={(v) => set('interval', v)}
                  options={intervalOptions}
                  placeholder="每小时"
                />
              </Field>
            ) : (
              <Field label={`节点 ${form.nodes.length}`} error={show('nodes')}>
                <div className="grid gap-2">
                  {form.nodes.length === 0 ? (
                    <p className="rounded-lg border border-dashed px-3 py-2.5 text-sm text-muted-foreground">
                      还没有节点。粘贴 vmess://、ss:// 这类分享链接，或者手动填写。
                    </p>
                  ) : (
                    <div className="divide-y overflow-hidden rounded-lg border">
                      {form.nodes.map((n) => (
                        <div
                          key={n.key}
                          className="flex min-w-0 items-center gap-1 py-1.5 pr-1.5 pl-3"
                        >
                          <button
                            type="button"
                            className="grid min-w-0 flex-1 gap-0.5 text-left disabled:cursor-default"
                            onClick={() => setDialog({ kind: 'node', key: n.key })}
                            disabled={!n.text}
                          >
                            <span className="truncate text-sm">
                              {n.summary.name || '（未命名）'}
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
                              {!n.text && (
                                <span className="truncate">
                                  · 用到了 YAML 锚点，请在 YAML 页编辑
                                </span>
                              )}
                            </span>
                          </button>
                          {n.text && (
                            <Tooltip content="编辑">
                              <Button
                                type="button"
                                variant="ghost"
                                size="icon-xs"
                                aria-label={`编辑 ${n.summary.name}`}
                                className="text-muted-foreground"
                                onClick={() => setDialog({ kind: 'node', key: n.key })}
                              >
                                <PencilIcon />
                              </Button>
                            </Tooltip>
                          )}
                          <Tooltip content="移除">
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-xs"
                              aria-label={`移除 ${n.summary.name}`}
                              className="text-muted-foreground"
                              onClick={() =>
                                set(
                                  'nodes',
                                  form.nodes.filter((x) => x.key !== n.key),
                                )
                              }
                            >
                              <Trash2Icon />
                            </Button>
                          </Tooltip>
                        </div>
                      ))}
                    </div>
                  )}
                  <div className="flex flex-wrap gap-2">
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => setDialog({ kind: 'paste' })}
                    >
                      <ClipboardPasteIcon />
                      粘贴分享链接
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => setDialog({ kind: 'node', key: null })}
                    >
                      <PencilLineIcon />
                      手动填写
                    </Button>
                  </div>
                </div>
              </Field>
            )}

            <Field
              label="加入策略组"
              hint={`勾选的策略组会通过 use 引用这${http ? '个订阅' : '组'}里的全部节点。`}
            >
              <GroupChecklist
                groups={groups}
                value={form.groups}
                onChange={(v) => set('groups', v)}
              />
            </Field>

            <Advanced
              open={advanced}
              onToggle={() => setAdvanced((a) => !a)}
              summary={
                http ? '筛选、改名、前置代理、健康检查、请求头' : '前置代理、筛选、改名、健康检查'
              }
            >
              <div className="grid gap-5 sm:grid-cols-2">
                <Field
                  htmlFor="provider-filter"
                  label="只保留名称匹配的节点"
                  hint="正则，多个用 ` 分隔，例如 (?i)港|hk"
                >
                  <Input
                    id="provider-filter"
                    value={form.filter}
                    onChange={(e) => set('filter', e.target.value)}
                    className="font-mono"
                  />
                </Field>
                <Field
                  htmlFor="provider-exclude"
                  label="排除名称匹配的节点"
                  hint="正则，例如 到期|剩余|官网"
                >
                  <Input
                    id="provider-exclude"
                    value={form.excludeFilter}
                    onChange={(e) => set('excludeFilter', e.target.value)}
                    className="font-mono"
                  />
                </Field>
                <Field
                  htmlFor="provider-exclude-type"
                  label="排除协议"
                  hint="用 | 分隔，例如 ss|http"
                >
                  <Input
                    id="provider-exclude-type"
                    value={form.excludeType}
                    onChange={(e) => set('excludeType', e.target.value)}
                    className="font-mono"
                  />
                </Field>
                <Field label="所有节点的前置代理" hint="dialer-proxy：先连到它，再连节点。">
                  <div className="flex items-center gap-1">
                    <OutboundPicker
                      value={form.dialer}
                      onChange={(v) => set('dialer', v)}
                      include={['groups', 'proxies']}
                      placeholder="不使用"
                    />
                    {form.dialer && (
                      <ClearButton onClick={() => set('dialer', '')} label="不使用前置代理" />
                    )}
                  </div>
                </Field>
                <Field
                  htmlFor="provider-prefix"
                  label="名称前缀"
                  hint="加在每个节点名前面，用来区分来源。"
                >
                  <Input
                    id="provider-prefix"
                    value={form.prefix}
                    onChange={(e) => set('prefix', e.target.value)}
                    placeholder="例如 A | "
                  />
                </Field>
                <Field htmlFor="provider-suffix" label="名称后缀">
                  <Input
                    id="provider-suffix"
                    value={form.suffix}
                    onChange={(e) => set('suffix', e.target.value)}
                  />
                </Field>
              </div>

              <div className="grid gap-4 rounded-lg border p-3">
                <label className="flex items-center justify-between gap-3">
                  <span className="grid gap-0.5">
                    <span className="text-sm font-medium">健康检查</span>
                    <span className="text-xs text-muted-foreground">
                      定期测试节点是否可用，客户端里能看到延迟。
                    </span>
                  </span>
                  <Switch checked={form.hcEnable} onCheckedChange={(v) => set('hcEnable', v)} />
                </label>
                {form.hcEnable && (
                  <div className="grid gap-4 sm:grid-cols-2">
                    <Field htmlFor="provider-hc-url" label="测试地址" className="sm:col-span-2">
                      <Input
                        id="provider-hc-url"
                        value={form.hcURL}
                        onChange={(e) => set('hcURL', e.target.value)}
                        placeholder="https://www.gstatic.com/generate_204"
                      />
                    </Field>
                    <Field
                      htmlFor="provider-hc-interval"
                      label="间隔（秒）"
                      error={show('hcInterval')}
                    >
                      <Input
                        id="provider-hc-interval"
                        value={form.hcInterval}
                        onChange={(e) => set('hcInterval', e.target.value)}
                        placeholder="300"
                        inputMode="numeric"
                      />
                    </Field>
                    <Field
                      htmlFor="provider-hc-timeout"
                      label="超时（毫秒）"
                      error={show('hcTimeout')}
                    >
                      <Input
                        id="provider-hc-timeout"
                        value={form.hcTimeout}
                        onChange={(e) => set('hcTimeout', e.target.value)}
                        placeholder="5000"
                        inputMode="numeric"
                      />
                    </Field>
                    <Field
                      htmlFor="provider-hc-expected"
                      label="期望的状态码"
                      hint="例如 204 或 200/204"
                    >
                      <Input
                        id="provider-hc-expected"
                        value={form.hcExpected}
                        onChange={(e) => set('hcExpected', e.target.value)}
                        placeholder="任意"
                      />
                    </Field>
                    <label className="flex items-center justify-between gap-3 self-end pb-2">
                      <span className="text-sm">只在使用时检查</span>
                      <Switch checked={form.hcLazy} onCheckedChange={(v) => set('hcLazy', v)} />
                    </label>
                  </div>
                )}
              </div>

              {http && (
                <Field
                  htmlFor="provider-headers"
                  label="请求头"
                  error={show('headers')}
                  hint="每行一个「名称: 值」。有些机场按 User-Agent 返回不同格式，可以写 User-Agent: clash.meta"
                >
                  <Textarea
                    id="provider-headers"
                    value={form.headers}
                    onChange={(e) => set('headers', e.target.value)}
                    className="min-h-16 font-mono text-[12.5px]"
                    placeholder="User-Agent: clash.meta"
                  />
                </Field>
              )}
            </Advanced>
            <button type="submit" hidden />
          </form>

          <aside className="lg:sticky lg:top-0 lg:h-[calc(100dvh-12.5rem)] lg:self-start">
            <ProxyPreview
              spec={spec}
              ready={!http || validURL(form.url)}
              waiting="填好订阅链接后，这里会显示下载到的节点。"
            />
          </aside>
        </div>
      </SheetLayout>

      {dialog?.kind === 'paste' && (
        <PasteDialog
          taken={names}
          onAdd={(nodes) => {
            set('nodes', [...form.nodes, ...nodes])
            setDialog(null)
          }}
          onSubscribe={(link) => {
            setDialog(null)
            onSubscribe(link)
          }}
          onClose={() => setDialog(null)}
        />
      )}
      {dialog?.kind === 'node' && (
        <NodeDialog
          key={dialog.key ?? 'new'}
          initial={
            editing?.text ??
            NEW_PROXY.replace('name: 新节点', `name: ${uniqueName('新节点', names)}`)
          }
          editing={editing !== undefined}
          taken={form.nodes.filter((n) => n.key !== dialog.key).map((n) => n.summary.name)}
          onSave={(text) => saveNode(dialog.key, text)}
          onClose={() => setDialog(null)}
        />
      )}
    </SheetContent>
  )
}
