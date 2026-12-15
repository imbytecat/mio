import {
  CheckCircleOutlined,
  CodeOutlined,
  CopyOutlined,
  DeleteOutlined,
  FormOutlined,
  PlusOutlined,
  UploadOutlined,
} from '@ant-design/icons'
import {
  Alert,
  Button,
  Card,
  Checkbox,
  ConfigProvider,
  Empty,
  Flex,
  Form,
  Input,
  InputNumber,
  Select,
  Tag,
  Tooltip,
  Typography,
  Upload,
} from 'antd'
import { useMemo, useRef, useState } from 'react'

import type { State } from '../api.ts'
import {
  defaults,
  protocols,
  readNodes,
  updateNodes,
  type Fields,
  type ProxyNode,
} from './node-document.ts'
import { DialerSlot } from './references.tsx'
import { Dialog, useAction } from './ui.tsx'
import { YamlEditor } from './yaml-editor.tsx'

import '../styles/node-editor.css'

const choices = Object.entries(protocols).map(([value, label]) => ({ value, label }))
const str = (v: unknown) => (typeof v === 'string' || typeof v === 'number' ? String(v) : '')
const number = (v: unknown) => (str(v) && Number.isFinite(Number(v)) ? Number(v) : null)

function NodeFields({ node, save }: { node: ProxyNode; save: (fields: Fields) => void }) {
  const t = node.type
  const vm = t === 'vless' || t === 'vmess'
  const web = t === 'http' || t === 'socks5'
  const transport = str(node.network) || 'tcp'
  const tls = !!node.tls || ['trojan', 'hysteria2', 'tuic'].includes(t)
  const one = (key: string, value: Fields[string]) =>
    save({ [key]: value === '' ? undefined : value })
  function input(
    key: string,
    label: string,
    required = false,
    secret = false,
    placeholder = '',
    current: unknown = node[key],
  ) {
    const props = {
      'aria-label': label,
      required,
      autoComplete: 'off',
      spellCheck: false,
      placeholder,
      value: str(current),
      onChange: (e: React.ChangeEvent<HTMLInputElement>) => one(key, e.target.value),
    }
    return (
      <Form.Item label={label} required={required}>
        {secret ? <Input.Password {...props} /> : <Input {...props} />}
      </Form.Item>
    )
  }
  function flag(key: string, label: string) {
    return (
      <Checkbox checked={node[key] === true} onChange={(e) => one(key, e.target.checked)}>
        {label}
      </Checkbox>
    )
  }
  function changeProtocol(type: string) {
    const fields: Fields = {}
    for (const key of Object.keys(node))
      if (
        !['name', 'server', 'port', 'udp', 'dialer-proxy', 'ip-version', 'interface-name'].includes(
          key,
        )
      )
        fields[key] = undefined
    save({ ...fields, ...defaults(type) })
  }
  const ws = node['ws-opts']
  return (
    <>
      <div className="node-pair">
        <Form.Item label="协议">
          <Select aria-label="协议" value={t} options={choices} onChange={changeProtocol} />
        </Form.Item>
        {input('name', '节点名称', true, false, '例如 香港 01')}
      </div>
      <div className="node-pair endpoint">
        {input('server', '服务器', true, false, '域名或 IP')}
        <Form.Item label="端口" required>
          <InputNumber
            aria-label="端口"
            required
            min={1}
            max={65535}
            precision={0}
            controls={false}
            value={number(node.port)}
            onChange={(v) => one('port', v ?? undefined)}
          />
        </Form.Item>
      </div>
      {web && input('username', '用户名', false, false, '可选')}
      {(vm || (t === 'tuic' && !node.token)) && input('uuid', 'UUID', true, true)}
      {t === 'tuic' && !!node.token && input('token', 'Token', true, true)}
      {t === 'ss' && input('cipher', '加密方式', true)}
      {!vm &&
        !(t === 'tuic' && node.token) &&
        input('password', '密码', !web, true, web ? '可选' : '')}
      {t === 'vmess' && (
        <div className="node-pair">
          {input('cipher', '加密方式', true)}
          <Form.Item label="Alter ID" required>
            <InputNumber
              aria-label="Alter ID"
              required
              min={0}
              precision={0}
              value={number(node.alterId)}
              onChange={(v) => one('alterId', v ?? undefined)}
            />
          </Form.Item>
        </div>
      )}
      {(vm || t === 'trojan') && (
        <div className={t === 'vless' ? 'node-pair' : undefined}>
          {t === 'vless' && (
            <Form.Item label="Flow">
              <Select
                aria-label="Flow"
                value={str(node.flow)}
                onChange={(v) => one('flow', v)}
                options={[
                  { value: '', label: '无' },
                  { value: 'xtls-rprx-vision', label: 'xtls-rprx-vision' },
                ]}
              />
            </Form.Item>
          )}
          <Form.Item label="传输方式">
            <Select
              aria-label="传输方式"
              value={transport}
              onChange={(v) => save({ network: v, [transport + '-opts']: undefined })}
              options={[...new Set(['tcp', 'ws', 'grpc', transport])].map((value) => ({
                value,
                label:
                  value === 'ws' ? 'WebSocket' : value === 'grpc' ? 'gRPC' : value.toUpperCase(),
              }))}
            />
          </Form.Item>
        </div>
      )}
      {transport === 'ws' && (
        <div className="node-pair">
          {input('ws-opts.path', 'WebSocket 路径', false, false, '/', ws?.path)}
          {input('ws-opts.headers.Host', 'Host', false, false, '', ws?.headers?.Host)}
        </div>
      )}
      {transport === 'grpc' &&
        input(
          'grpc-opts.grpc-service-name',
          'gRPC 服务名',
          false,
          false,
          '',
          node['grpc-opts']?.['grpc-service-name'],
        )}
      <Flex wrap gap={12}>
        {(vm || web) && flag('tls', 'TLS')}
        {!['http', 'tuic', 'hysteria2'].includes(t) && flag('udp', 'UDP')}
        {tls && flag('skip-cert-verify', '跳过证书验证')}
      </Flex>
      {tls && input(vm ? 'servername' : 'sni', 'SNI', false, false, '默认使用服务器域名')}
      {tls && (vm || t === 'trojan') && (
        <div className="node-advanced">
          {input('client-fingerprint', '客户端指纹', false, false, 'chrome')}
          <div className="node-pair">
            {input(
              'reality-opts.public-key',
              'Reality 公钥',
              false,
              false,
              '',
              node['reality-opts']?.['public-key'],
            )}
            {input(
              'reality-opts.short-id',
              'Short ID',
              false,
              false,
              '',
              node['reality-opts']?.['short-id'],
            )}
          </div>
        </div>
      )}
    </>
  )
}

function BulkImport({ apply, close }: { apply: (s: string) => void; close: () => void }) {
  const [input, set] = useState('')
  const [filename, name] = useState('')
  const action = useAction()
  return (
    <Dialog title="批量导入" close={close} locked={action.busy}>
      <Flex vertical gap={14}>
        <Upload.Dragger
          accept=".txt,.yaml,.yml"
          disabled={action.busy}
          showUploadList={false}
          beforeUpload={(file) => {
            void action.run(async () => {
              const text = await file.text()
              set(text)
              name(file.name)
            })
            return Upload.LIST_IGNORE
          }}
        >
          <UploadOutlined /> {filename || '拖入或选择 YAML、TXT 文件'}
        </Upload.Dragger>
        <Input.TextArea
          aria-label="分享链接或订阅内容"
          className="input-code"
          autoComplete="off"
          rows={7}
          spellCheck={false}
          placeholder="每行一个分享链接，也支持 Base64 和 Clash YAML"
          value={input}
          onChange={(e) => {
            set(e.target.value)
            name('')
          }}
        />
        {action.failure}
        <Flex gap={8} justify="end">
          <Button onClick={close}>取消</Button>
          <Button
            loading={action.busy}
            disabled={!input.trim()}
            type="primary"
            onClick={() => {
              apply(input)
              close()
            }}
          >
            替换当前内容
          </Button>
        </Flex>
      </Flex>
    </Dialog>
  )
}

export function ManualNodes({
  value,
  onChange,
  data,
  inherited,
}: {
  value: string
  onChange: (s: string) => void
  data: State
  inherited: string
}) {
  const editor = useMemo(() => readNodes(value), [value])
  const { componentDisabled } = ConfigProvider.useConfig()
  const [previous, remember] = useState<ProxyNode[]>([])
  const [importing, showImport] = useState(false)
  const [copied, setCopied] = useState(false)
  const action = useAction()
  const card = useRef<HTMLDivElement>(null)
  const error = editor.kind === 'invalid' ? editor.message : ''
  const label = editor.kind === 'raw' ? '分享链接 / Base64' : 'Clash YAML'
  const nodes = editor.kind === 'editable' ? editor.nodes : previous
  const raw = editor.kind === 'raw'
  function write(text: string) {
    if (editor.kind === 'editable') remember(editor.nodes)
    action.clear()
    setCopied(false)
    onChange(text)
  }
  function update(edit: Parameters<typeof updateNodes>[1]) {
    if (editor.kind !== 'editable') return
    void action.run(async () => {
      let text: string
      try {
        text = updateNodes(editor, edit)
      } catch {
        throw new Error('此字段包含复杂的 YAML 引用，请直接编辑 YAML。')
      }
      write(text)
      if ('add' in edit)
        requestAnimationFrame(() =>
          card.current?.lastElementChild?.scrollIntoView({ block: 'nearest' }),
        )
    })
  }
  return (
    <div className="manual-workspace">
      <Flex gap={10} align="center" justify="space-between" wrap className="node-tools">
        <Flex gap={8} align="center">
          <FormOutlined />
          <Typography.Text strong>节点参数</Typography.Text>
          {editor.kind === 'editable' && <Tag>{nodes.length} 个节点</Tag>}
        </Flex>
        <Flex gap={8}>
          <Button icon={<UploadOutlined />} onClick={() => showImport(true)}>
            批量导入
          </Button>
          {editor.kind === 'editable' && nodes.length < 50 && (
            <Button icon={<PlusOutlined />} onClick={() => update({ add: true })}>
              添加节点
            </Button>
          )}
        </Flex>
      </Flex>
      <div className="node-workbench">
        <div className="node-fields" ref={card}>
          {raw || editor.kind === 'yaml' ? (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description={raw ? '分享链接或 Base64 将在解析后列出节点' : editor.message}
            />
          ) : (
            <ConfigProvider componentDisabled={!!error || componentDisabled}>
              {nodes.map((node, index) => (
                <Card
                  size="small"
                  className="manual-node"
                  key={index}
                  title={nodes.length > 1 ? `节点 ${index + 1}` : undefined}
                  extra={
                    nodes.length > 1 ? (
                      <Button
                        type="text"
                        danger
                        size="small"
                        icon={<DeleteOutlined />}
                        aria-label={`删除节点 ${index + 1}`}
                        onClick={() => {
                          const dependent = nodes.find(
                            (item) =>
                              node.name &&
                              item !== node &&
                              item['dialer-proxy'] === String(node.name),
                          )
                          if (dependent)
                            void action.run(async () => {
                              throw new Error(
                                `请先更改「${String(dependent.name || '未命名节点')}」的前置代理。`,
                              )
                            })
                          else update({ remove: index })
                        }}
                      />
                    ) : undefined
                  }
                >
                  <Form layout="vertical" component={false}>
                    <NodeFields node={node} save={(fields) => update({ index, fields })} />
                    <DialerSlot
                      nodes={nodes}
                      index={index}
                      data={data}
                      inherited={inherited}
                      assign={(v) => update({ index, fields: { 'dialer-proxy': v } })}
                    />
                  </Form>
                </Card>
              ))}
              {!nodes.length && (
                <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="等待有效的节点配置" />
              )}
            </ConfigProvider>
          )}
        </div>
        <div className="yaml-panel">
          <Flex align="center" gap={8} className="yaml-toolbar">
            <CodeOutlined />
            <span>{label}</span>
            {!raw && editor.kind === 'editable' && (
              <Tag color="success" icon={<CheckCircleOutlined />}>
                已同步
              </Tag>
            )}
            <Tooltip title={copied ? '已复制' : '复制内容'}>
              <Button
                disabled={!value}
                className="push"
                type="text"
                aria-label="复制 YAML"
                icon={copied ? <CheckCircleOutlined /> : <CopyOutlined />}
                onClick={() =>
                  void action.run(async () => {
                    try {
                      await navigator.clipboard.writeText(value)
                      setCopied(true)
                    } catch {
                      throw new Error('请选中内容手动复制。')
                    }
                  })
                }
              />
            </Tooltip>
          </Flex>
          <YamlEditor value={value} label={label} plain={raw} onChange={write} invalid={!!error} />
          {error && <Alert type="error" showIcon title={error} />}
        </div>
      </div>
      {action.failure}
      {importing && <BulkImport apply={write} close={() => showImport(false)} />}
    </div>
  )
}
