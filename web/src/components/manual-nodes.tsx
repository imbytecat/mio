import { FileUp, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { parse, stringify } from 'yaml'
import * as z from 'zod/mini'

import { Notice, useAction } from './ui.tsx'

const protocols: Record<string, string> = {
  vless: 'VLESS',
  vmess: 'VMess',
  trojan: 'Trojan',
  ss: 'Shadowsocks',
  hysteria2: 'Hysteria 2',
  tuic: 'TUIC',
  socks5: 'SOCKS5',
  http: 'HTTP',
}
const options = z.record(z.string(), z.unknown())
const nodeSchema = z.looseObject({
  type: z.enum(Object.keys(protocols)),
  name: z.optional(z.union([z.string(), z.number()])),
  server: z.optional(z.string()),
  port: z.optional(z.union([z.string(), z.number()])),
  'ws-opts': z.optional(z.looseObject({ headers: z.optional(options) })),
  'grpc-opts': z.optional(options),
  'reality-opts': z.optional(options),
})
const nodeList = z.array(nodeSchema).check(z.minLength(1), z.maxLength(50))
const documentSchema = z.union([z.object({ proxies: nodeList }), nodeList, nodeSchema])
type Proxy = z.infer<typeof nodeSchema>
const str = (v: unknown) => (typeof v === 'string' || typeof v === 'number' ? String(v) : '')
const freshNode = (type = 'vless'): Proxy => ({
  type,
  server: '',
  port: 443,
  name: '',
  ...(type === 'vmess'
    ? { cipher: 'auto', alterId: 0 }
    : type === 'ss'
      ? { cipher: 'aes-128-gcm' }
      : {}),
})

function editable(text: string): Proxy[] | null {
  if (!text.trim()) return [freshNode()]
  try {
    const parsed: unknown = parse(text, { maxAliasCount: 50, logLevel: 'silent' })
    const result = documentSchema.safeParse(parsed)
    if (!result.success) return null
    const entries = result.data
    if (Array.isArray(entries)) return entries
    if ('type' in entries) return [entries]
    return entries.proxies
  } catch {
    // Share links and incomplete YAML can still be edited as text.
    return null
  }
}

function NodeFields({ node, save }: { node: Proxy; save: (n: Proxy) => void }) {
  const t = str(node.type)
  const vm = t === 'vless' || t === 'vmess'
  const web = t === 'http' || t === 'socks5'
  const password = !vm && !(t === 'tuic' && node.token)
  const transport = str(node.network) || 'tcp'
  const tls = !!node.tls || ['trojan', 'hysteria2', 'tuic'].includes(t)
  function patch(key: string, v: unknown) {
    const result = { ...node }
    if (v === '' || v === undefined) delete result[key]
    else result[key] = v
    save(result)
  }
  function field(key: string, label: string, required = false, secret = false, placeholder = '') {
    return (
      <label className="field">
        {label}
        <input
          type={secret ? 'password' : 'text'}
          required={required}
          autoComplete="off"
          spellCheck={false}
          placeholder={placeholder}
          value={str(node[key])}
          onChange={(e) => patch(key, e.target.value)}
        />
      </label>
    )
  }
  function nested(group: 'ws-opts' | 'grpc-opts' | 'reality-opts', key: string, label: string) {
    const config: Record<string, unknown> = node[group] ?? {}
    return (
      <label className="field">
        {label}
        <input
          autoComplete="off"
          value={str(config[key])}
          onChange={(e) => {
            const next = { ...config }
            if (e.target.value) next[key] = e.target.value
            else delete next[key]
            patch(group, Object.keys(next).length ? next : undefined)
          }}
        />
      </label>
    )
  }
  function check(key: string, label: string) {
    return (
      <label className="flex">
        <input
          type="checkbox"
          checked={node[key] === true}
          onChange={(e) => patch(key, e.target.checked)}
        />
        {label}
      </label>
    )
  }
  const ws = node['ws-opts'] ?? {}
  const headers = ws.headers ?? {}
  return (
    <>
      <div className="columns">
        <label className="field">
          协议
          <select
            value={t}
            onChange={(e) =>
              save({
                ...freshNode(e.target.value),
                name: node.name,
                server: node.server,
                port: node.port,
              })
            }
          >
            {Object.entries(protocols).map(([key, label]) => (
              <option key={key} value={key}>
                {label}
              </option>
            ))}
          </select>
        </label>
        {field('name', '节点名称', true, false, '例如 香港 01')}
      </div>
      <div className="endpoint-pair">
        {field('server', '服务器', true, false, '域名或 IP')}
        <label className="field">
          端口
          <input
            type="number"
            required
            min={1}
            max={65535}
            inputMode="numeric"
            value={str(node.port)}
            onChange={(e) => patch('port', e.target.value === '' ? '' : e.target.valueAsNumber)}
          />
        </label>
      </div>
      {web && field('username', '用户名', false, false, '可选')}
      {(vm || (t === 'tuic' && !node.token)) && field('uuid', 'UUID', true, true)}
      {t === 'tuic' && !!node.token && field('token', 'Token', true, true)}
      {t === 'ss' && field('cipher', '加密方式', true)}
      {password && field('password', '密码', !web, true, web ? '可选' : '')}
      {t === 'vmess' && (
        <div className="columns">
          {field('cipher', '加密方式', true)}
          <label className="field">
            Alter ID
            <input
              type="number"
              min={0}
              required
              value={str(node.alterId)}
              onChange={(e) =>
                patch('alterId', e.target.value === '' ? '' : e.target.valueAsNumber)
              }
            />
          </label>
        </div>
      )}
      {t === 'vless' && (
        <label className="field">
          Flow
          <select value={str(node.flow)} onChange={(e) => patch('flow', e.target.value)}>
            <option value="">无</option>
            <option>xtls-rprx-vision</option>
          </select>
        </label>
      )}
      {(vm || t === 'trojan') && (
        <label className="field">
          传输方式
          <select
            value={transport}
            onChange={(e) => {
              const next = { ...node, network: e.target.value } as Proxy
              delete next[transport + '-opts']
              save(next)
            }}
          >
            {[...new Set(['tcp', 'ws', 'grpc', transport])].map((n) => (
              <option key={n} value={n}>
                {n === 'ws' ? 'WebSocket' : n === 'grpc' ? 'gRPC' : n.toUpperCase()}
              </option>
            ))}
          </select>
        </label>
      )}
      {transport === 'ws' && (
        <div className="columns">
          {nested('ws-opts', 'path', 'WebSocket 路径')}
          <label className="field">
            Host
            <input
              value={str(headers.Host)}
              onChange={(e) => {
                const next = { ...headers }
                if (e.target.value) next.Host = e.target.value
                else delete next.Host
                patch('ws-opts', { ...ws, headers: next })
              }}
            />
          </label>
        </div>
      )}
      {transport === 'grpc' && nested('grpc-opts', 'grpc-service-name', 'gRPC 服务名')}
      <div className="actions">
        {(vm || web) && check('tls', 'TLS')}
        {t !== 'http' && t !== 'tuic' && t !== 'hysteria2' && check('udp', 'UDP')}
        {tls && check('skip-cert-verify', '跳过证书验证')}
      </div>
      {tls && field(vm ? 'servername' : 'sni', 'SNI', false, false, '默认使用服务器域名')}
      {tls && (vm || t === 'trojan') && (
        <details>
          <summary>客户端指纹与 Reality</summary>
          <div className="stack inset">
            {field('client-fingerprint', '客户端指纹', false, false, 'chrome')}
            {nested('reality-opts', 'public-key', 'Reality 公钥')}
            {nested('reality-opts', 'short-id', 'Short ID')}
          </div>
        </details>
      )}
    </>
  )
}

export function ManualNodes({ value, onChange }: { value: string; onChange: (s: string) => void }) {
  const [nodes, set] = useState(() => editable(value))
  const [mode, pick] = useState<'form' | 'yaml' | 'import'>(() => (nodes ? 'form' : 'import'))
  const [message, report] = useState('')
  const [filename, fileName] = useState('')
  const action = useAction()
  function write(items: Proxy[]) {
    set(items)
    onChange(stringify({ proxies: items }, { lineWidth: 0 }))
  }
  function switchTo(to: typeof mode) {
    if (mode === to) return
    report('')
    if (to === 'form') {
      const items = editable(value)
      if (!items) {
        report('表单支持最多 50 个常用协议节点。分享链接或其他协议请用批量导入。')
        return
      }
      set(items)
    }
    pick(to)
  }
  return (
    <div className="stack">
      <div className="node-mode">
        {(
          [
            ['form', '手动填写'],
            ['yaml', 'Clash YAML'],
            ['import', '批量导入'],
          ] as const
        ).map(([key, name]) => (
          <button
            key={key}
            className="btn"
            type="button"
            aria-pressed={mode === key}
            onClick={() => switchTo(key)}
          >
            {name}
          </button>
        ))}
      </div>
      {message && <Notice>{message}</Notice>}
      {mode === 'form' && nodes ? (
        <>
          {nodes.map((node, index) => (
            <div className="stack manual-node" key={index}>
              {nodes.length > 1 && (
                <div className="split">
                  <b>节点 {index + 1}</b>
                  <button
                    className="icon bad"
                    aria-label={'删除节点 ' + (index + 1)}
                    type="button"
                    onClick={() => write(nodes.filter((_, i) => i !== index))}
                  >
                    <Trash2 size={15} />
                  </button>
                </div>
              )}
              <NodeFields
                node={node}
                save={(next) => write(nodes.map((n, i) => (i === index ? next : n)))}
              />
            </div>
          ))}
          {nodes.length < 50 && (
            <button className="btn" type="button" onClick={() => write([...nodes, freshNode()])}>
              <Plus size={16} />
              再加一个节点
            </button>
          )}
        </>
      ) : (
        <>
          {mode === 'import' && (
            <label className="file file-input">
              <FileUp size={17} />
              {filename || '选择 YAML 或 TXT 文件'}
              <input
                type="file"
                accept=".txt,.yaml,.yml"
                onChange={(e) => {
                  const file = e.target.files?.[0]
                  if (file)
                    void action.run(async () => {
                      const text = await file.text()
                      onChange(text)
                      fileName(file.name)
                      report('')
                    })
                  e.target.value = ''
                }}
              />
            </label>
          )}
          <label className="field">
            {mode === 'yaml' ? 'Clash 节点' : '分享链接或订阅内容'}
            <textarea
              required
              autoComplete="off"
              rows={mode === 'yaml' ? 9 : 6}
              spellCheck={false}
              className="input-code"
              value={value}
              placeholder={
                mode === 'yaml'
                  ? 'name: 示例节点\ntype: trojan\nserver: node.example\nport: 443\npassword: ...'
                  : '每行一个分享链接，支持 Base64 和 Clash YAML'
              }
              onChange={(e) => {
                onChange(e.target.value)
                report('')
                fileName('')
              }}
            />
          </label>
          {action.failure}
        </>
      )}
    </div>
  )
}
