import { LockOutlined } from '@ant-design/icons'
import { Collapse, Form, Input, Typography } from 'antd'
import { useId } from 'react'

export function PasswordField({
  label,
  name,
  current = false,
  focus = false,
}: {
  label: string
  name: string
  current?: boolean
  focus?: boolean
}) {
  const id = useId()
  return (
    <Form.Item
      label={label}
      htmlFor={id}
      required
      extra={name === 'newPassword' ? '12 到 128 个字符' : undefined}
    >
      <Input.Password
        id={id}
        prefix={<LockOutlined />}
        aria-label={label}
        data-focus={focus || undefined}
        name={name}
        autoComplete={current ? 'current-password' : 'new-password'}
        required
        autoCapitalize="none"
        spellCheck={false}
      />
    </Form.Item>
  )
}

export function NewPasswordFields() {
  return (
    <>
      <PasswordField label="新密码" name="newPassword" />
      <PasswordField label="确认新密码" name="confirmPassword" />
    </>
  )
}

export function newPassword(form: FormData) {
  const password = form.get('newPassword')
  if (typeof password !== 'string') throw new Error('请输入新密码。')
  const length = Array.from(password).length
  if (!password.trim() || length < 12 || length > 128)
    throw new Error('密码需要 12 到 128 个字符，不能全是空白。')
  if (password !== form.get('confirmPassword'))
    throw new Error('两次输入的密码不一致，请重新确认。')
  return password
}

export function PasswordHelp() {
  return (
    <Collapse
      ghost
      size="small"
      items={[
        {
          key: 'recover',
          label: '忘记密码？',
          children: (
            <div className="stack dense">
              <Typography.Text>在部署主机上运行</Typography.Text>
              <Typography.Text code copyable>
                ./mio reset-password
              </Typography.Text>
              <Typography.Text>Docker Compose</Typography.Text>
              <Typography.Text code copyable>
                docker compose exec mio /mio reset-password -data /data
              </Typography.Text>
              <Typography.Text type="secondary">
                自定义目录请带上原来的 -data 路径。重置会退出所有面板会话，订阅和分享链接保留。
              </Typography.Text>
            </div>
          ),
        },
      ]}
    />
  )
}
