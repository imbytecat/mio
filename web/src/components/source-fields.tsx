import {
  CloudDownloadOutlined,
  CodeOutlined,
  FilterOutlined,
  UserOutlined,
} from '@ant-design/icons'
import { Collapse, Flex, Form, Input, Segmented, Select, Typography } from 'antd'
import { useState } from 'react'

import { title, type Panel, type Source, type State } from '../api.ts'
import { ManualNodes } from './manual-nodes.tsx'
import { initialYaml } from './node-document.ts'

type Adapter = State['adapters'][number]
export const fresh = (panel: Panel): Source => ({
  name: '',
  title: '',
  role: panel.data.roles[0]?.name ?? '',
  adapter: panel.data.adapters.find((a) => a.kind === 'url')?.name ?? '',
  params: {},
})
export const trialLabel = (source: Source) => (source.adapter === 'nodes' ? '解析节点' : '拉取节点')

// A label is optional for a first trial. Never derive public titles from private URLs.
export function namedSource(source: Source, panel: Panel): Source {
  if (source.title?.trim() || source.name) return source
  const adapter = panel.data.adapters.find((a) => a.name === source.adapter)
  const base = adapter?.kind === 'url' ? '订阅来源' : (adapter?.title ?? '节点来源')
  const taken = new Set(panel.data.sources.map(title))
  let label = base
  for (let i = 2; taken.has(label); i++) label = `${base} ${i}`
  return { ...source, title: label }
}

export function SourceFields({
  panel,
  source: s,
  set,
}: {
  panel: Panel
  source: Source
  set: (source: Source) => void
}) {
  const { adapters, roles } = panel.data
  const via = roles.find((role) => role.name === s.role)?.via
  const schema = adapters.find((a) => a.name === s.adapter)
  const accounts = adapters.filter((a) => a.kind === 'account')
  const [visible, reveal] = useState(!s.name)
  function select(a: Adapter | undefined) {
    if (!a || a.name === s.adapter) return
    reveal(true)
    set({
      ...s,
      role: a.fixedRole || fresh(panel).role,
      adapter: a.name,
      params: a.kind === 'nodes' ? { text: initialYaml } : {},
    })
  }
  function renderField({ key, label, input, initial }: Adapter['fields'][number]) {
    const value = s.params[key] ?? initial
    const update = (v: Source['params'][string]) => set({ ...s, params: { ...s.params, [key]: v } })
    const text = typeof value === 'string' ? value : ''
    switch (input) {
      case 'url':
        return (
          <Form.Item key={key} label={label} required>
            <Input.Password
              aria-label={label}
              placeholder="https://"
              required
              autoComplete="off"
              spellCheck={false}
              value={text}
              visibilityToggle={{ visible, onVisibleChange: reveal }}
              onChange={(e) => update(e.target.value.trim())}
            />
          </Form.Item>
        )
      case 'code':
        return (
          <ManualNodes
            key={key}
            value={text}
            onChange={update}
            data={panel.data}
            inherited={via ?? ''}
          />
        )
      case 'preset':
        return (
          <Form.Item key={key} label={label}>
            <Select
              aria-label={label}
              value={text}
              options={[
                { label: '原样导入', value: '' },
                ...Object.entries(initial).map(([id, name]) => ({ value: id, label: name })),
              ]}
              onChange={(preset) => {
                const params = { ...s.params }
                delete params.names
                if (preset) params[key] = preset
                else delete params[key]
                set({ ...s, params })
              }}
            />
          </Form.Item>
        )
      case 'pairs': {
        if (!s.params.preset || typeof value === 'string' || Array.isArray(value)) return null
        return (
          <Collapse
            key={key}
            size="small"
            items={[
              {
                key,
                label,
                children: (
                  <Flex vertical gap={10}>
                    {Object.entries(value).map(([id, name]) => (
                      <Input
                        key={id}
                        prefix={<Typography.Text type="secondary">{id}</Typography.Text>}
                        aria-label={id}
                        required
                        value={name}
                        onChange={(e) => update({ ...value, [id]: e.target.value })}
                      />
                    ))}
                  </Flex>
                ),
              },
            ]}
          />
        )
      }
      case 'list':
        return (
          <Form.Item label={label} key={key}>
            <Select
              aria-label={label}
              mode="tags"
              tokenSeparators={[',', '，', '\n']}
              value={Array.isArray(value) ? value : []}
              onChange={update}
            />
          </Form.Item>
        )
      default: {
        const props = {
          required: true,
          autoComplete: 'off',
          'aria-label': label,
          value: text,
          onChange: (event: React.ChangeEvent<HTMLInputElement>) => update(event.target.value),
        }
        return (
          <Form.Item key={s.adapter + key} label={label} required>
            {input === 'password' ? <Input.Password {...props} /> : <Input {...props} />}
          </Form.Item>
        )
      }
    }
  }
  const adapterModes = [
    { value: 'url', label: '订阅链接', icon: <CloudDownloadOutlined /> },
    { value: 'nodes', label: '自定义节点', icon: <CodeOutlined /> },
    ...(accounts.length ? [{ value: 'account', label: '服务商账号', icon: <UserOutlined /> }] : []),
  ]
  const filters = (['include', 'exclude'] as const).map((key) => {
    const label = key === 'include' ? '保留关键词' : '排除关键词'
    return (
      <Form.Item key={key} label={label}>
        <Select
          mode="tags"
          aria-label={label}
          tokenSeparators={[',', '，', '\n']}
          value={s[key] ?? []}
          placeholder="输入后回车"
          onChange={(v) => set({ ...s, [key]: v })}
        />
      </Form.Item>
    )
  })
  return (
    <Form component={false} layout="vertical">
      <Segmented
        className="source-kinds"
        block
        aria-label="来源类型"
        options={adapterModes}
        value={schema?.kind ?? 'url'}
        onChange={(kind) => {
          if (kind !== schema?.kind) select(adapters.find((a) => a.kind === kind))
        }}
      />
      <div className="source-form stack">
        {schema?.kind === 'account' && (
          <Form.Item label="服务商">
            <Select
              aria-label="选择服务商"
              showSearch={{ optionFilterProp: 'label' }}
              value={s.adapter}
              options={accounts.map((a) => ({ value: a.name, label: a.title }))}
              onChange={(name) => select(accounts.find((a) => a.name === name))}
            />
          </Form.Item>
        )}
        {schema?.fields.map(renderField)}
        {via && (
          <Typography.Text type="secondary">
            前置代理 · 通过 {via} 连接这个来源的节点
          </Typography.Text>
        )}
        <Form.Item label="来源名称">
          <Input
            aria-label="来源名称"
            placeholder={namedSource({ ...s, title: '' }, panel).title || '例如 日常线路'}
            value={s.title ?? s.name}
            onChange={(e) => set({ ...s, title: e.target.value })}
          />
        </Form.Item>
        <Collapse
          size="small"
          items={[
            {
              key: 'filters',
              label: (
                <Flex align="center" gap={8}>
                  <FilterOutlined />
                  筛选、角色与备注
                </Flex>
              ),
              children: (
                <div className="columns">
                  {filters}
                  <Form.Item label="节点角色">
                    <Select
                      aria-label="节点角色"
                      disabled={!!schema?.fixedRole}
                      value={s.role}
                      options={roles.map((r) => ({
                        label: r.via ? `${title(r)} · 经 ${r.via}` : title(r),
                        value: r.name,
                      }))}
                      onChange={(role) => set({ ...s, role })}
                    />
                  </Form.Item>
                  <Form.Item label="名称后缀">
                    <Input
                      aria-label="名称后缀"
                      value={s.label ?? ''}
                      onChange={(e) => set({ ...s, label: e.target.value })}
                    />
                  </Form.Item>
                  <Form.Item label="备注">
                    <Input
                      aria-label="备注"
                      value={s.note ?? ''}
                      onChange={(e) => set({ ...s, note: e.target.value })}
                    />
                  </Form.Item>
                </div>
              ),
            },
          ]}
        />
      </div>
    </Form>
  )
}
