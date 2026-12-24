import { CodeIcon, EyeIcon, EyeOffIcon } from 'lucide-react'
import { useMemo, useState } from 'react'
import { isMap } from 'yaml'

import { CodeEditor } from '@/components/code-editor'
import { writeAt } from '@/components/form/model'
import { Button } from '@/components/ui/button'
import { Field, Input } from '@/components/ui/input'
import { Select, Switch } from '@/components/ui/menu'
import { bool, edit, parseDoc, str } from '@/lib/yaml'

import {
  blankNode,
  CIPHERS,
  needsPassword,
  PROTOCOLS,
  typeLabel,
  usesLogin,
  usesPassword,
  usesUUID,
} from './node'

/** What a node cannot do without keeps its place while it is empty. */
const REQUIRED = new Set(['name', 'server', 'port', 'uuid', 'password'])
const supportsTLS = (type: string) => usesLogin(type) || type === 'vmess' || type === 'vless'
const serverName = (type: string) => (type === 'vmess' || type === 'vless' ? 'servername' : 'sni')

const TRANSPORTS = [
  { value: 'tcp', label: 'TCP' },
  { value: 'ws', label: 'WebSocket' },
  { value: 'grpc', label: 'gRPC' },
]

/** The options, with the value in use when it is none of them. */
const withValue = (options: { value: string; label: string }[], value: string) =>
  !value || options.some((o) => o.value === value) ? options : [...options, { value, label: value }]

/** Edits individual scalars in place. More advanced YAML keys survive a form edit. */
export function NodeFields({
  text,
  onChange,
  creating,
}: {
  text: string
  onChange: (text: string) => void
  creating: boolean
}) {
  const [yaml, setYaml] = useState(false)
  const [show, setShow] = useState(false)
  // What was written for a type, for when it is picked again.
  const [drafts, setDrafts] = useState<Record<string, string>>({})
  const doc = useMemo(() => parseDoc(text), [text])
  const type = str(doc.get('type'))
  const canEdit = doc.errors.length === 0 && isMap(doc.contents) && PROTOCOLS.includes(type)
  const raw = yaml || !canEdit
  const set = (key: string, value: unknown) => {
    const path = key.split('.')
    const out = edit(text, (d) =>
      value === '' && REQUIRED.has(key) ? d.setIn(path, '') : writeAt(d, path, value),
    )
    if (out !== null) onChange(out)
  }
  const control = (k: string, label: string, placeholder = '', password = false) => (
    <Field label={label}>
      <div className="relative">
        <Input
          autoComplete="off"
          aria-label={label}
          className={password ? 'pr-10' : ''}
          inputMode={k === 'port' ? 'numeric' : 'text'}
          type={password && !show ? 'password' : 'text'}
          placeholder={placeholder}
          value={str(doc.getIn(k.split('.')))}
          onChange={(e) => {
            const v = e.target.value
            set(k, k === 'port' && /^\d+$/.test(v) ? Number(v) : v)
          }}
        />
        {password && (
          <Button
            size="icon-sm"
            className="absolute top-0.5 right-1 text-muted-foreground"
            aria-label={show ? '隐藏密码' : '显示密码'}
            variant="ghost"
            onClick={() => setShow(!show)}
          >
            {show ? <EyeOffIcon /> : <EyeIcon />}
          </Button>
        )}
      </div>
    </Field>
  )
  const toggle = (key: string, label: string) => (
    <label className="flex items-center justify-between gap-2 text-sm">
      {label}
      <Switch
        aria-label={label}
        checked={bool(doc.get(key))}
        onCheckedChange={(v) => set(key, v)}
      />
    </label>
  )
  const network = str(doc.get('network')) || 'tcp'
  const tls = !supportsTLS(type) || bool(doc.get('tls'))
  const cipher = str(doc.get('cipher'))
  return (
    <div className="grid min-w-0 gap-4">
      {raw ? (
        <div className="h-72 min-w-0 overflow-hidden rounded-lg border">
          <CodeEditor value={text} onChange={onChange} />
        </div>
      ) : (
        <>
          {creating ? (
            <Field label="类型">
              <Select
                aria-label="类型"
                value={type}
                options={PROTOCOLS.map((value) => ({ value, label: typeLabel(value) }))}
                onChange={(v) => {
                  setDrafts({ ...drafts, [type]: text })
                  setShow(false)
                  onChange(
                    drafts[v] ??
                      blankNode(
                        v,
                        str(doc.get('name')),
                        str(doc.get('server')),
                        Number(doc.get('port')) || 443,
                      ),
                  )
                }}
              />
            </Field>
          ) : (
            <div className="text-xs text-muted-foreground">{typeLabel(type)}</div>
          )}
          <div className="grid grid-cols-[minmax(0,1fr)_6rem] gap-3">
            {control('server', '服务器', '域名或 IP')}
            {control('port', '端口', '443')}
          </div>
          {usesLogin(type) && control('username', '用户名', '可选')}
          {usesUUID(type) && control('uuid', 'UUID')}
          {usesPassword(type) &&
            control('password', '密码', needsPassword(type) ? '' : '可选', true)}
          {type === 'ss' && (
            <Field label="加密方式">
              <Select
                aria-label="加密方式"
                value={cipher}
                options={withValue(
                  CIPHERS.map((value) => ({ value, label: value })),
                  cipher,
                )}
                onChange={(v) => set('cipher', v)}
              />
            </Field>
          )}
          {control('name', '备注', '默认使用服务器地址')}
          <details className="group rounded-lg border px-3 py-2.5">
            <summary className="cursor-pointer text-sm font-medium">高级设置</summary>
            <div className="mt-4 grid gap-4 pb-2">
              {supportsTLS(type) && toggle('tls', 'TLS')}
              {tls &&
                type !== 'ss' &&
                type !== 'socks5' &&
                control(serverName(type), 'SNI', '留空使用服务器域名')}
              {type !== 'http' && toggle('udp', 'UDP')}
              {type === 'vless' && control('flow', 'Flow', '例如 xtls-rprx-vision')}
              {['trojan', 'vmess', 'vless'].includes(type) && (
                <>
                  <Field label="传输方式">
                    <Select
                      aria-label="传输方式"
                      value={network}
                      options={withValue(TRANSPORTS, network)}
                      onChange={(v) => set('network', v === 'tcp' ? undefined : v)}
                    />
                  </Field>
                  {network === 'ws' && (
                    <>
                      {control('ws-opts.path', '路径', '/')}
                      {control('ws-opts.headers.Host', 'Host', '可选')}
                    </>
                  )}
                  {network === 'grpc' &&
                    control('grpc-opts.grpc-service-name', '服务名', 'gRPC Service Name')}
                  {tls && (
                    <details>
                      <summary className="cursor-pointer text-sm">Reality</summary>
                      <div className="mt-3 grid gap-3">
                        {control('reality-opts.public-key', '公钥')}
                        {control('reality-opts.short-id', 'Short ID')}
                        {control('client-fingerprint', '客户端指纹', '例如 chrome')}
                      </div>
                    </details>
                  )}
                </>
              )}
            </div>
          </details>
        </>
      )}
      {canEdit && (
        <Button
          className="justify-self-start text-muted-foreground"
          variant="ghost"
          size="sm"
          onClick={() => setYaml(!yaml)}
        >
          <CodeIcon />
          {raw ? '返回表单' : '编辑 YAML'}
        </Button>
      )}
    </div>
  )
}
