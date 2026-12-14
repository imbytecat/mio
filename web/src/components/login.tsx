import { useState } from 'react'

import { api, type State } from '../api.ts'
import { Brand, Submit, useAction } from './ui.tsx'

export function Login({ enter }: { enter: () => Promise<State> }) {
  const [value, set] = useState('')
  const action = useAction()
  return (
    <div className="center">
      <div className="login">
        <div className="login-banner">
          <Brand />
        </div>
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault()
            void action.run(async () => {
              await api('session', { accessToken: value })
              await enter()
            })
          }}
        >
          <h1>登录管理面板</h1>
          <p>为自己和朋友生成 Mihomo 订阅。使用部署时设置的 ACCESS_TOKEN 登录。</p>
          <label className="field">
            管理员令牌
            <input
              type="password"
              required
              autoComplete="current-password"
              value={value}
              onChange={(e) => set(e.target.value)}
            />
          </label>
          {action.failure}
          <Submit busy={action.busy} label="登录" />
        </form>
      </div>
    </div>
  )
}
