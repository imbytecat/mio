import { Eye, EyeOff } from 'lucide-react'
import { useId, useState } from 'react'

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
  const [visible, show] = useState(false)
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <div className="password-input">
        <input
          id={id}
          data-focus={focus || undefined}
          name={name}
          type={visible ? 'text' : 'password'}
          required
          autoComplete={current ? 'current-password' : 'new-password'}
          autoCapitalize="none"
          spellCheck={false}
        />
        <button
          type="button"
          className="icon"
          aria-label={(visible ? '隐藏' : '显示') + label}
          onClick={() => show(!visible)}
        >
          {visible ? <EyeOff size={17} /> : <Eye size={17} />}
        </button>
      </div>
    </div>
  )
}

export function NewPasswordFields() {
  return (
    <>
      <div>
        <PasswordField label="新密码" name="newPassword" />
        <small className="block inset">12 到 128 个字符。建议使用密码管理器生成并保存。</small>
      </div>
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
    <details className="login-help">
      <summary>忘记密码？</summary>
      <p>在部署 Mio 的主机上执行对应命令，按提示输入新密码。</p>
      <small>直接运行</small>
      <code>./mio reset-password</code>
      <small>Docker Compose</small>
      <code>docker compose exec mio /mio reset-password -data /data</code>
      <p>
        使用自定义数据目录时，请指定相同的 <code>-data</code>{' '}
        路径。重置会退出所有面板登录，保留订阅和分享链接。
      </p>
    </details>
  )
}
