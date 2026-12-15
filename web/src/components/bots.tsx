import { RobotOutlined, CopyOutlined, PlusOutlined, DeleteOutlined } from '@ant-design/icons'
import { Button, Flex, Input, Select, Typography } from 'antd'
import { useState } from 'react'
import useSWR from 'swr'

import { api } from '../api.ts'
import { Dialog, Identity, Notice, Section, Submit, reason, useAction } from './ui.tsx'

const scopes = {
  read: '只读 · 查询状态和分流',
  routing: '分流 · 还可预览并提交规则修改',
  admin: '管理 · 包含来源凭据、完整配置和分享链接',
}
type BotKey = { id: string; label: string; scope: keyof typeof scopes }

export function Bots() {
  const {
    data: keys = [],
    error,
    mutate,
  } = useSWR<BotKey[], Error>('bots', () => api<BotKey[]>('bots'), { shouldRetryOnError: false })
  const [adding, add] = useState(false)
  const [remove, choose] = useState<BotKey>()
  const [label, rename] = useState('')
  const [scope, select] = useState('read')
  const [secret, reveal] = useState('')
  const [copied, copy] = useState(false)
  const action = useAction()
  function close() {
    add(false)
    choose(undefined)
    reveal('')
    copy(false)
    select('read')
    rename('')
    action.clear()
  }
  return (
    <Section
      title="连接 AI 助手"
      actions={
        <Button type="primary" icon={<PlusOutlined />} onClick={() => add(true)}>
          创建密钥
        </Button>
      }
    >
      <div className="connection stack">
        <Flex wrap align="center" justify="space-between" gap={8}>
          <Typography.Text type="secondary">Streamable HTTP · Bearer</Typography.Text>
          <Typography.Text code copyable>{`${location.origin}/mcp`}</Typography.Text>
        </Flex>
        {error && <Notice>{reason(error)}</Notice>}
        {keys.length > 0 && (
          <div className="table">
            {keys.map((key) => (
              <div key={key.id} className="row">
                <Identity icon={RobotOutlined} title={key.label} detail={scopes[key.scope]} />
                <Button
                  type="text"
                  danger
                  aria-label={'删除密钥 ' + key.label}
                  icon={<DeleteOutlined />}
                  onClick={() => choose(key)}
                />
              </div>
            ))}
          </div>
        )}
      </div>
      {adding && (
        <Dialog
          title={secret ? '复制机器人密钥' : '创建机器人密钥'}
          close={close}
          locked={action.busy}
        >
          {secret ? (
            <div className="stack">
              <p>密钥只显示这一次，关闭后无法再次查看。</p>
              <div className="linkbox">
                <Input
                  aria-label="机器人密钥"
                  readOnly
                  type="password"
                  value={secret}
                  onFocus={(e) => e.target.select()}
                />
                <Button
                  icon={<CopyOutlined />}
                  type="primary"
                  onClick={() =>
                    void action.run(async () => {
                      try {
                        await navigator.clipboard.writeText(secret)
                        copy(true)
                      } catch {
                        throw new Error('无法自动复制，请选中密钥手动复制。')
                      }
                    })
                  }
                >
                  {copied ? '已复制' : '复制'}
                </Button>
              </div>
              {action.failure}
            </div>
          ) : (
            <form
              className="stack"
              onSubmit={(e) => {
                e.preventDefault()
                void action.run(async () => {
                  const result = await api<{ key: string }>('bots', { label, scope })
                  reveal(result.key)
                  await mutate()
                })
              }}
            >
              <label className="field">
                助手名称
                <Input
                  required
                  data-focus
                  value={label}
                  placeholder="如 我的助手"
                  onChange={(e) => rename(e.target.value)}
                />
              </label>
              <div className="field">
                权限
                <Select
                  aria-label="权限"
                  value={scope}
                  onChange={select}
                  options={Object.entries(scopes).map(([value, label]) => ({ value, label }))}
                />
              </div>
              {scope === 'admin' && (
                <Notice>
                  助手可读取完整节点凭据、管理分享并替换整份配置。仅向可信助手授予管理权限。
                </Notice>
              )}
              {scope === 'routing' && (
                <Notice>助手可以直接提交自己的分流预览。请在客户端为写操作开启确认。</Notice>
              )}
              {action.failure}
              <Submit label="创建密钥" back={close} busy={action.busy} />
            </form>
          )}
        </Dialog>
      )}
      {remove && (
        <Dialog title="删除机器人密钥" close={close} locked={action.busy}>
          <form
            className="stack"
            onSubmit={(e) => {
              e.preventDefault()
              void action.run(async () => {
                await api('bots/' + remove.id, undefined, 'DELETE')
                await mutate(
                  keys.filter((k) => k.id !== remove.id),
                  { revalidate: false },
                )
                close()
              })
            }}
          >
            <p>删除后「{remove.label}」将无法再访问此实例。</p>
            {action.failure}
            <Submit label="确认删除" danger back={close} busy={action.busy} />
          </form>
        </Dialog>
      )}
    </Section>
  )
}
