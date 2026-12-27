import { CodeIcon, EyeIcon, EyeOffIcon } from 'lucide-react'
import { useMemo, useState } from 'react'
import { isMap, isSeq } from 'yaml'

import { CodeEditor } from '@/components/code-editor'
import { optionOf, writeAt } from '@/components/form/model'
import { Button } from '@/components/ui/button'
import { Field, PROBLEM } from '@/components/ui/field'
import { Fold } from '@/components/ui/fold'
import { Input } from '@/components/ui/input'
import { Select, Switch } from '@/components/ui/menu'
import { edit, parseDoc } from '@/lib/yaml/doc'
import { bool, str } from '@/lib/yaml/values'

import {
  CIPHERS,
  MLKEM,
  needsPassword,
  nodeType,
  placeIn,
  PROTOCOLS,
  settingIn,
  switchesUDP,
  typeLabel,
  usesLogin,
  usesPassword,
  usesUUID,
  usualPort,
  withType,
  type Mistake,
} from './node'

/** What a node cannot do without keeps its place while it is empty. */
const REQUIRED = new Set([
  'name',
  'server',
  'port',
  'uuid',
  'password',
  'private-key',
  'public-key',
  'ip',
])
/** What is a number, as long as it reads as one. */
const NUMBERS = new Set(['port', 'mtu', 'persistent-keepalive'])
const supportsTLS = (type: string) => ['socks5', 'http', 'vmess', 'vless'].includes(type)
const serverName = (type: string) => (type === 'vmess' || type === 'vless' ? 'servername' : 'sni')

interface Option {
  value: string
  label: string
}

const TRANSPORTS: Option[] = [
  { value: 'tcp', label: 'TCP' },
  { value: 'ws', label: 'WebSocket' },
  { value: 'grpc', label: 'gRPC' },
]
/** What NaiveProxy looks like from the outside. */
const DISGUISES: Option[] = [
  { value: 'https', label: 'HTTP/2' },
  { value: 'quic', label: 'HTTP/3（QUIC）' },
]
const ENCRYPTIONS: Option[] = CIPHERS.map((value) => ({ value, label: value }))

/** Which types have a field for the name in TLS, and for how they are carried. */
const hasServerName = (type: string) => !['ss', 'socks5', 'wireguard'].includes(type)
const hasTransport = (type: string) => ['trojan', 'vmess', 'vless'].includes(type)

/** What is in the fold of a type. */
const inFold = (type: string): string =>
  type === 'wireguard'
    ? 'IPv6、预共享密钥、MTU'
    : [
        supportsTLS(type) ? 'TLS' : hasServerName(type) && 'SNI',
        switchesUDP(type) && 'UDP',
        type === 'naive' && 'UDP over TCP',
        (hasTransport(type) || type === 'naive') && '传输方式',
      ]
        .filter(Boolean)
        .join('、')

/** A value as it is typed. The bytes of WireGuard may be a list. */
const typed = (value: unknown): string =>
  isSeq(value) ? value.items.map(str).join(',') : str(value)

/** The options, with the value in use when it is none of them. */
const withValue = (options: Option[], value: string) =>
  !value || options.some((o) => o.value === value) ? options : [...options, { value, label: value }]

/** Edits individual scalars in place. More advanced YAML keys survive a form edit. */
export function NodeFields({
  text,
  mistake,
  onChange,
  creating,
}: {
  text: string
  /** What is wrong, once that is to be seen. */
  mistake: Mistake | undefined
  onChange: (text: string) => void
  creating: boolean
}) {
  const [yaml, setYaml] = useState(false)
  const [show, setShow] = useState(false)
  // What was written for the types it had, the last one first.
  const [before, setBefore] = useState<string[]>([])
  const doc = useMemo(() => parseDoc(text), [text])
  const read = (key: string) => settingIn(doc.contents, key)
  const type = nodeType(str(read('type')))
  const canEdit =
    doc.errors.length === 0 &&
    isMap(doc.contents) &&
    PROTOCOLS.includes(type) &&
    read('peers') === undefined
  const raw = yaml || !canEdit
  // The settings that say themselves what is wrong with them.
  const fields = new Set<string>()
  const wrong = (key: string) => {
    fields.add(key)
    return mistake?.at === key && mistake.error
  }
  const set = (values: Record<string, unknown>) => {
    const out = edit(text, (d) => {
      for (const [key, value] of Object.entries(values)) {
        const path = placeIn(d.contents, key)
        if (value === '' && REQUIRED.has(key)) d.setIn(path, '')
        else writeAt(d, path, value)
      }
    })
    if (out !== null) onChange(out)
  }
  const control = (k: string, label: string, placeholder = '', password = false) => (
    <Field label={label} error={wrong(k)}>
      <div className="relative">
        <Input
          autoComplete="off"
          className={password ? 'pr-10' : ''}
          inputMode={NUMBERS.has(k) ? 'numeric' : 'text'}
          type={password && !show ? 'password' : 'text'}
          placeholder={placeholder}
          value={typed(read(k))}
          onChange={(e) => {
            const v = e.target.value
            set({ [k]: NUMBERS.has(k) && /^\d+$/.test(v) ? Number(v) : v })
          }}
        />
        {password && (
          <Button
            size="icon-sm"
            className="absolute top-0.5 right-1 text-muted-foreground"
            aria-label={(show ? '隐藏' : '显示') + label}
            variant="ghost"
            onClick={() => setShow(!show)}
          >
            {show ? <EyeOffIcon /> : <EyeIcon />}
          </Button>
        )}
      </div>
    </Field>
  )
  /** A switch for settings that are only of use together. They are off when they are not there. */
  const toggle = (label: string, keys: string[], hint?: string) => (
    <label className="flex items-start justify-between gap-3 text-sm">
      <span className="grid gap-0.5">
        {label}
        {hint && <span className="text-xs leading-relaxed text-muted-foreground">{hint}</span>}
      </span>
      <Switch
        aria-label={label}
        checked={keys.every((key) => bool(read(key)))}
        onCheckedChange={(v) => set(Object.fromEntries(keys.map((key) => [key, v || undefined])))}
      />
    </label>
  )
  /** What a setting says, as the option it stands for. */
  const chosen = (key: string, options: Option[]) =>
    optionOf(options, str(read(key)))?.value ?? str(read(key))
  const network = chosen('network', TRANSPORTS) || 'tcp'
  const tls = !supportsTLS(type) || bool(read('tls'))
  const cipher = chosen('cipher', ENCRYPTIONS)
  // Stash has a switch for it.
  const disguise = chosen('protocol', DISGUISES) || (bool(read('quic')) ? 'quic' : 'https')
  const advanced = !raw && (
    <>
      {type === 'wireguard' && (
        <>
          {control('ipv6', '本机 IPv6 地址', '可选')}
          {control('pre-shared-key', '预共享密钥', '可选', true)}
          {control('reserved', 'Reserved', '可选，例如 1,2,3')}
          {control('mtu', 'MTU', '可选，例如 1420')}
          {control('persistent-keepalive', '保活间隔（秒）', '可选，例如 25')}
        </>
      )}
      {supportsTLS(type) && toggle('TLS', ['tls'])}
      {tls && hasServerName(type) && control(serverName(type), 'SNI', '留空使用服务器域名')}
      {switchesUDP(type) && toggle('UDP', ['udp'])}
      {type === 'naive' && (
        <>
          {toggle('UDP over TCP', ['udp', 'udp-over-tcp'])}
          <Field label="传输方式" error={wrong('protocol')}>
            <Select
              value={disguise}
              options={withValue(DISGUISES, disguise)}
              onChange={(v) => set({ protocol: v === 'https' ? undefined : v, quic: undefined })}
            />
          </Field>
        </>
      )}
      {type === 'vless' && control('flow', 'Flow', '例如 xtls-rprx-vision')}
      {hasTransport(type) && (
        <>
          <Field label="传输方式" error={wrong('network')}>
            <Select
              value={network}
              options={withValue(TRANSPORTS, network)}
              onChange={(v) => set({ network: v === 'tcp' ? undefined : v })}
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
            <>
              {control('client-fingerprint', '客户端指纹', '例如 chrome')}
              {control('reality-opts.public-key', 'REALITY 公钥', '不使用 REALITY 时留空')}
              {control('reality-opts.short-id', 'REALITY Short ID')}
              {isMap(read('reality-opts')) &&
                toggle(MLKEM.label, [`reality-opts.${MLKEM.key}`], MLKEM.hint)}
            </>
          )}
        </>
      )}
    </>
  )
  const folded = mistake?.at !== undefined && fields.has(mistake.at)
  return (
    <div className="grid min-w-0 gap-4">
      {raw ? (
        <div className="h-72 min-w-0 overflow-hidden rounded-lg border">
          <CodeEditor label="节点 YAML" value={text} onChange={onChange} />
        </div>
      ) : (
        <>
          {creating ? (
            <Field label="类型">
              <Select
                value={type}
                options={PROTOCOLS.map((value) => ({ value, label: typeLabel(value) }))}
                onChange={(v) => {
                  const written = [text, ...before]
                  setBefore(written)
                  setShow(false)
                  onChange(withType(written, v))
                }}
              />
            </Field>
          ) : (
            <div className="text-xs text-muted-foreground">{typeLabel(type)}</div>
          )}
          <div className="grid grid-cols-[minmax(0,1fr)_6rem] gap-3">
            {control('server', '服务器', '域名或 IP')}
            {control('port', '端口', String(usualPort(type)))}
          </div>
          {usesLogin(type) && control('username', '用户名', '可选')}
          {usesUUID(type) && control('uuid', 'UUID')}
          {usesPassword(type) &&
            control('password', '密码', needsPassword(type) ? '' : '可选', true)}
          {type === 'ss' && (
            <Field label="加密方式" error={wrong('cipher')}>
              <Select
                value={cipher}
                options={withValue(ENCRYPTIONS, cipher)}
                onChange={(v) => set({ cipher: v })}
              />
            </Field>
          )}
          {type === 'wireguard' && (
            <>
              {control('private-key', '私钥', '', true)}
              {control('public-key', '服务器公钥')}
              {control('ip', '本机地址', '例如 10.0.0.2')}
            </>
          )}
          {control('name', '节点名称', '默认使用服务器地址')}
          <Fold title="高级设置" summary={inFold(type)} forceOpen={folded}>
            {advanced}
          </Fold>
        </>
      )}
      {mistake && !fields.has(mistake.at ?? '') && (
        <p {...PROBLEM} className="text-xs leading-relaxed text-destructive">
          {mistake.error}
        </p>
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
