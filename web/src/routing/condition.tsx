import { DeleteOutlined, EditOutlined, PlusOutlined } from '@ant-design/icons'
import { Button, Flex, Input, Segmented, Select, Typography } from 'antd'
import { useState } from 'react'

import { normalizeHost } from './inbox-hosts.ts'

const names: Record<string, string> = {
  'DOMAIN-SUFFIX': '域名及子域名',
  DOMAIN: '仅此域名',
  'DOMAIN-KEYWORD': '域名包含关键词',
  'IP-CIDR': 'IPv4 网段',
  'IP-CIDR6': 'IPv6 网段',
  'PROCESS-NAME': '应用或进程名',
  'DST-PORT': '目标端口',
  NETWORK: '网络协议',
  GEOIP: 'IP 所属地区',
  GEOSITE: '域名分类',
  'DOMAIN-WILDCARD': '域名通配符',
  'DOMAIN-REGEX': '域名正则表达式',
  'IP-ASN': '目标自治系统号',
  'IP-SUFFIX': '目标 IP 后缀',
  'SRC-IP-CIDR': '来源网段',
  'SRC-IP-ASN': '来源自治系统号',
  'SRC-IP-SUFFIX': '来源 IP 后缀',
  'SRC-GEOIP': '来源 IP 地区',
  'PROCESS-PATH': '进程路径',
  'PROCESS-NAME-REGEX': '进程名正则表达式',
  'PROCESS-PATH-REGEX': '进程路径正则表达式',
  'PROCESS-NAME-WILDCARD': '进程名通配符',
  'PROCESS-PATH-WILDCARD': '进程路径通配符',
  'SRC-PORT': '来源端口',
  'IN-PORT': '入站端口',
  'IN-TYPE': '入站类型',
  'IN-USER': '入站用户',
  'IN-NAME': '入站名称',
  'REMATCH-NAME': '重新匹配名称',
  UID: '用户编号',
  DSCP: '服务类别',
  AND: '同时满足',
  OR: '任一满足',
  NOT: '排除条件',
}
const types = Object.entries(names).map(([value, label]) => ({
  value,
  label,
  search: `${value} ${label}`,
}))
const examples: Record<string, string> = {
  'DOMAIN-SUFFIX': 'example.com 或完整网址',
  DOMAIN: 'login.example.com 或完整网址',
  'DOMAIN-KEYWORD': 'example',
  'DOMAIN-WILDCARD': '*.example.com',
  'DOMAIN-REGEX': '^www\\.example\\.com$',
  'IP-CIDR': '192.0.2.0/24',
  'IP-CIDR6': '2001:db8::/32',
  'DST-PORT': '443',
  GEOIP: 'CN',
  GEOSITE: 'gfw',
  'PROCESS-NAME': 'app.exe',
  'PROCESS-PATH': '/usr/bin/app',
  AND: '((DOMAIN,example.com),(NETWORK,UDP))',
}
export const emptyCondition = 'DOMAIN-SUFFIX,'
export function describeRule(rule: string) {
  const separator = rule.indexOf(',')
  const type = rule.slice(0, separator)
  const value = rule.slice(separator + 1)
  return { type, value, label: names[type] ?? type }
}

export function Condition({ rule, onChange }: { rule: string; onChange: (r: string) => void }) {
  const { type, value, label } = describeRule(rule)
  const domain = type === 'DOMAIN' || type === 'DOMAIN-SUFFIX'
  const change = (input: string) => {
    onChange(`${type},${input}`)
  }
  return (
    <div className="stack dense">
      <div className="field">
        匹配方式
        <Select
          aria-label="匹配方式"
          showSearch={{ optionFilterProp: 'search' }}
          value={type}
          options={types}
          optionRender={(option) => (
            <Flex justify="space-between" align="center" gap={8}>
              <span>{option.label}</span>
              <small>{option.value}</small>
            </Flex>
          )}
          onChange={(next) =>
            onChange(
              `${next},${next === 'NETWORK' ? 'tcp' : domain && ['DOMAIN', 'DOMAIN-SUFFIX'].includes(next) ? value : ''}`,
            )
          }
        />
      </div>
      <div className="field">
        {domain ? '域名或网址' : label}
        {type === 'NETWORK' ? (
          <Select
            aria-label="网络协议"
            value={value}
            onChange={change}
            options={[
              { label: 'TCP', value: 'tcp' },
              { label: 'UDP', value: 'udp' },
            ]}
          />
        ) : (
          <Input
            aria-label="匹配内容"
            required
            data-focus
            autoComplete="off"
            spellCheck={false}
            value={value}
            onChange={(e) => change(e.target.value)}
            onPaste={(e) => {
              if (!domain) return
              const host = normalizeHost(e.clipboardData.getData('text'))
              if (host) {
                e.preventDefault()
                change(host)
              }
            }}
            onBlur={() => {
              if (domain && value) {
                const host = normalizeHost(value)
                if (host && host !== value) change(host)
              }
            }}
            placeholder={examples[type] ?? '输入匹配值'}
          />
        )}
      </div>
    </div>
  )
}

export function Conditions({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const lines = value.split('\n')
  const entries = lines.flatMap((raw, i) => {
    const text = raw.trim()
    return text && !text.startsWith('#') && !text.startsWith('//') ? [{ i, rule: text }] : []
  })
  const [bulk, mode] = useState(() => entries.length > 40)
  const [selected, select] = useState<number | null>(entries.length ? null : 0)
  function patch(i: number, rule: string) {
    onChange(lines.toSpliced(i, 1, rule).join('\n'))
  }
  function remove(i: number) {
    onChange(lines.toSpliced(i, 1).join('\n'))
    select(null)
  }
  const rows = entries.length ? entries : [{ i: lines.length - 1, rule: emptyCondition }]
  return (
    <Flex gap={12} vertical>
      <Segmented
        block
        value={bulk ? 'bulk' : 'one'}
        onChange={(v) => {
          mode(v === 'bulk')
          select(null)
        }}
        options={[
          { label: '逐条编辑', value: 'one' },
          { label: '批量编辑', value: 'bulk' },
        ]}
      />
      {bulk ? (
        <Input.TextArea
          aria-label="匹配条件"
          className="input-code"
          spellCheck={false}
          value={value}
          rows={9}
          required
          onChange={(e) => onChange(e.target.value)}
          placeholder={'DOMAIN-SUFFIX,example.com\nIP-CIDR,192.0.2.0/24'}
        />
      ) : (
        <>
          <div className="conditions-list">
            {rows.map(({ i, rule }) => {
              const item = describeRule(rule)
              return (
                <div className="condition-row" key={i}>
                  {selected === i || !entries.length ? (
                    <div className="grow">
                      <Condition rule={rule} onChange={(v) => patch(i, v)} />
                    </div>
                  ) : (
                    <Button
                      block
                      className="condition-open"
                      type="text"
                      icon={<EditOutlined />}
                      onClick={() => select(i)}
                    >
                      <Flex vertical align="start" className="grow">
                        <small>{item.label}</small>
                        <Typography.Text ellipsis>{item.value || '填写条件'}</Typography.Text>
                      </Flex>
                    </Button>
                  )}
                  {!!entries.length && (
                    <Button
                      type="text"
                      danger
                      icon={<DeleteOutlined />}
                      aria-label={'删除条件 ' + item.value}
                      onClick={() => remove(i)}
                    />
                  )}
                </div>
              )
            })}
          </div>
          <Button
            type="dashed"
            icon={<PlusOutlined />}
            disabled={!entries.length || entries.some((e) => !describeRule(e.rule).value.trim())}
            onClick={() => {
              const next = value.trimEnd() + '\n' + emptyCondition
              onChange(next)
              select(next.split('\n').length - 1)
              requestAnimationFrame(() =>
                document
                  .querySelector('.conditions-list .condition-row:last-child')
                  ?.scrollIntoView({ block: 'nearest' }),
              )
            }}
          >
            添加条件
          </Button>
        </>
      )}
    </Flex>
  )
}
