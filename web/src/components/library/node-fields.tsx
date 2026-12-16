import { CodeIcon, EyeIcon, EyeOffIcon } from 'lucide-react'
import { useMemo, useState } from 'react'
import { isMap, parseDocument, stringify } from 'yaml'

import { CodeEditor } from '@/components/code-editor'
import { typeLabel } from '@/components/proxies/helpers'
import { Button } from '@/components/ui/button'
import { Field, Input } from '@/components/ui/input'
import { Select, Switch } from '@/components/ui/menu'
import { bool, edit, str } from '@/lib/yaml'

const protocols = [
  'ss',
  'vmess',
  'vless',
  'trojan',
  'hysteria2',
  'tuic',
  'anytls',
  'socks5',
  'http',
]
const ciphers = [
  'aes-128-gcm',
  'aes-256-gcm',
  'chacha20-ietf-poly1305',
  '2022-blake3-aes-128-gcm',
  '2022-blake3-aes-256-gcm',
  '2022-blake3-chacha20-poly1305',
]
const usesUUID = (type: string) => ['vmess', 'vless', 'tuic'].includes(type)
const usesAuth = (type: string) => type === 'socks5' || type === 'http'
const usesPassword = (type: string) => !['vmess', 'vless'].includes(type)
const supportsTLS = (type: string) => usesAuth(type) || type === 'vmess' || type === 'vless'
const serverName = (type: string) => (type === 'vmess' || type === 'vless' ? 'servername' : 'sni')

export function blankNode(type: string, name = '', server = '', port = 443) {
  return stringify({
    name,
    type,
    server,
    port,
    ...(type === 'ss' ? { cipher: ciphers[0] } : {}),
    ...(type === 'vmess' ? { cipher: 'auto', alterId: 0 } : {}),
    ...(usesUUID(type) ? { uuid: '' } : {}),
    ...(usesPassword(type) ? { password: '' } : {}),
    ...(type === 'vless' ? { tls: true } : {}),
    ...(type === 'tuic' ? { alpn: ['h3'], 'congestion-controller': 'bbr' } : {}),
    ...(type !== 'http' ? { udp: true } : {}),
  })
}

export function manualError(text: string) {
  const doc = parseDocument(text)
  if (doc.errors.length || !isMap(doc.contents)) return '请检查 YAML 格式'
  const get = (k: string) => str(doc.get(k)).trim()
  const kind = get('type')
  if (!protocols.includes(kind)) return ''
  if (!get('server') || /[\s/]/.test(get('server'))) return '请填写服务器域名或 IP'
  if (!/^\d+$/.test(get('port')) || Number(get('port')) < 1 || Number(get('port')) > 65535)
    return '端口范围为 1 到 65535'
  if (usesUUID(kind) && !get('uuid') && !(kind === 'tuic' && get('token'))) return '请填写 UUID'
  if (
    usesPassword(kind) &&
    !usesAuth(kind) &&
    !get('password') &&
    !(kind === 'tuic' && get('token'))
  )
    return '请填写密码'
  return ''
}

/** Edits individual scalars in place. More advanced YAML keys survive a form edit. */
export function NodeFields({
  text,
  onChange,
  creating = false,
}: {
  text: string
  onChange: (text: string) => void
  creating?: boolean
}) {
  const [yaml, setYaml] = useState(false)
  const [show, setShow] = useState(false)
  const [drafts, setDrafts] = useState<Record<string, string>>({})
  const doc = useMemo(() => parseDocument(text), [text])
  const type = str(doc.get('type'))
  const canEdit = doc.errors.length === 0 && isMap(doc.contents) && protocols.includes(type)
  const raw = yaml || !canEdit
  const set = (key: string, value: unknown) => {
    const out = edit(text, (d) => {
      const path = key.split('.')
      if (value === undefined) {
        d.deleteIn(path)
        for (let i = path.length - 1; i > 0; i--) {
          const parent = path.slice(0, i)
          const item = d.getIn(parent)
          if (isMap(item) && !item.items.length) d.deleteIn(parent)
        }
      } else d.setIn(path, value)
    })
    if (out) onChange(out)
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
            set(k, k === 'port' && /^\d+$/.test(v) ? Number(v) : v === '' ? undefined : v)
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
  const transports = [
    { value: 'tcp', label: 'TCP' },
    { value: 'ws', label: 'WebSocket' },
    { value: 'grpc', label: 'gRPC' },
  ]
  if (!transports.some((o) => o.value === network))
    transports.push({ value: network, label: network })
  const tls = !supportsTLS(type) || bool(doc.get('tls'))
  const cipher = str(doc.get('cipher'))
  const options = ciphers.includes(cipher) || !cipher ? ciphers : [cipher, ...ciphers]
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
                options={protocols.map((value) => ({ value, label: typeLabel(value) }))}
                onChange={(v) => {
                  setDrafts((prev) => ({ ...prev, [type]: text }))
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
          {usesAuth(type) && control('username', '用户名', '可选')}
          {usesUUID(type) && control('uuid', 'UUID')}
          {usesPassword(type) && control('password', '密码', usesAuth(type) ? '可选' : '', true)}
          {type === 'ss' && (
            <Field label="加密方式">
              <Select
                aria-label="加密方式"
                value={cipher}
                options={options.map((value) => ({ value, label: value }))}
                onChange={(v) => set('cipher', v)}
              />
            </Field>
          )}
          {control('name', '备注', creating ? '默认使用服务器地址' : '节点名称')}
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
                      options={transports}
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
