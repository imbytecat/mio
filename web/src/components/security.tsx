import { KeyOutlined, DesktopOutlined } from '@ant-design/icons'
import { Button, Form, Input, Tag } from 'antd'
import { useState } from 'react'
import useSWR from 'swr'

import { api } from '../api.ts'
import { NewPasswordFields, PasswordField, newPassword } from './password.tsx'
import { Dialog, Identity, Notice, Section, Submit, timestamp, useAction } from './ui.tsx'

type Session = { id: string; device: string; current: boolean; created: number; expires: number }

export function Security() {
  const [changing, change] = useState(false)
  const [remove, choose] = useState<Session>()
  const action = useAction()
  const {
    data: sessions = [],
    error,
    mutate,
  } = useSWR<Session[], Error>('sessions', () => api<Session[]>('sessions'), {
    refreshInterval: 30000,
  })
  function close() {
    change(false)
    choose(undefined)
    action.clear()
  }
  return (
    <Section
      title="登录与安全"
      actions={
        <Button icon={<KeyOutlined />} onClick={() => change(true)}>
          修改密码
        </Button>
      }
    >
      <div className="stack">
        {error && (
          <Notice>
            {error.message}
            <Button type="link" onClick={() => void mutate()}>
              重试
            </Button>
          </Notice>
        )}
        <div className="table">
          {sessions.map((session) => (
            <div key={session.id} className="row">
              <Identity
                icon={DesktopOutlined}
                tone={session.current ? 'mint' : ''}
                title={session.device}
                detail={`${timestamp(session.created)} 登录 · ${timestamp(session.expires)} 到期`}
              />
              {session.current ? (
                <Tag color="success">当前设备</Tag>
              ) : (
                <Button onClick={() => choose(session)}>退出设备</Button>
              )}
            </div>
          ))}
        </div>
      </div>
      {changing && (
        <Dialog title="修改管理员密码" close={close} locked={action.busy}>
          <form
            className="stack"
            method="post"
            onSubmit={(event) => {
              event.preventDefault()
              const form = new FormData(event.currentTarget)
              void action.run(async () => {
                const currentPassword = form.get('currentPassword')
                const next = newPassword(form)
                if (next === currentPassword) throw new Error('新密码须与当前密码不同。')
                await api('password', { currentPassword, newPassword: next })
                window.dispatchEvent(
                  new CustomEvent('logout', { detail: '密码已更新，请使用新密码登录。' }),
                )
              })
            }}
          >
            <Input type="hidden" name="username" autoComplete="username" value="admin" />
            <Form component={false} layout="vertical" disabled={action.busy}>
              <PasswordField current focus name="currentPassword" label="当前密码" />
              <NewPasswordFields />
            </Form>
            <p>保存后所有设备都需重新登录。订阅、分享链接和机器人密钥保持不变。</p>
            {action.failure}
            <Submit label="保存并退出" busy={action.busy} back={close} />
          </form>
        </Dialog>
      )}
      {remove && (
        <Dialog title="退出其他设备" close={close} locked={action.busy}>
          <form
            className="stack"
            onSubmit={(event) => {
              event.preventDefault()
              void action.run(async () => {
                await api('sessions/' + remove.id, undefined, 'DELETE')
                await mutate()
                close()
              })
            }}
          >
            <p>
              结束 {remove.device} 在 {timestamp(remove.created)} 的登录？该设备需重新输入密码。
            </p>
            {action.failure}
            <Submit label="确认退出" danger busy={action.busy} back={close} />
          </form>
        </Dialog>
      )}
    </Section>
  )
}
