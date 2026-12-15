import { Checkbox, Collapse, Flex, Input, InputNumber, Select, Typography } from 'antd'

import type { GroupType, ProxyGroup } from '../api.ts'

export function groupMode(types: GroupType[], group: ProxyGroup) {
  const mode = types.find((t) => t.name === group.type)
  if (!mode) throw new Error('该配置包含未注册的代理组类型')
  const strategy = mode.strategies?.find((s) => s.name === group.strategy) ?? mode.strategies?.[0]
  const label = [
    mode.title,
    strategy?.title,
    mode.tolerance && group.tolerance != null ? `容差 ${group.tolerance} ms` : '',
  ]
    .filter(Boolean)
    .join(' · ')
  return { mode, strategy, label }
}

export function GroupMode({
  types,
  draft,
  set,
}: {
  types: GroupType[]
  draft: ProxyGroup
  set: (draft: ProxyGroup) => void
}) {
  const { mode, strategy } = groupMode(types, draft)
  const number = (
    key: 'timeout' | 'interval' | 'max-failed-times' | 'tolerance',
    label: string,
    placeholder: string,
    max?: number,
  ) => (
    <label className="field">
      {label}
      <InputNumber<number>
        aria-label={label}
        min={0}
        {...(max ? { max } : {})}
        precision={0}
        value={draft[key] ?? null}
        placeholder={placeholder}
        onChange={(v) => set({ ...draft, [key]: v ?? undefined })}
      />
    </label>
  )
  return (
    <div className="stack dense proxy-mode">
      <div className="columns">
        <div className="field">
          代理组类型
          <Select
            aria-label="代理组类型"
            value={draft.type}
            options={types.map((t) => ({ value: t.name, label: `${t.title} · ${t.name}` }))}
            onChange={(type) =>
              set({
                ...draft,
                type,
                tolerance: undefined,
                strategy: undefined,
                'hash-key': undefined,
              })
            }
          />
        </div>
        {mode.tolerance && number('tolerance', '切换容差（毫秒）', '0', 65535)}
        {strategy && mode.strategies && (
          <div className="field">
            分配策略
            <Select
              aria-label="分配策略"
              value={strategy.name}
              options={mode.strategies.map((s) => ({
                value: s.name,
                label: `${s.title} · ${s.name}`,
              }))}
              onChange={(v) =>
                set({
                  ...draft,
                  strategy: v,
                  'hash-key': mode.strategies?.find((s) => s.name === v)?.hash
                    ? draft['hash-key']
                    : undefined,
                })
              }
            />
          </div>
        )}
      </div>
      <Typography.Text type="secondary">
        {strategy?.description ?? mode.description}
      </Typography.Text>
      {strategy?.hash && (
        <Checkbox
          checked={draft['hash-key'] === 'in-user'}
          onChange={(e) => set({ ...draft, 'hash-key': e.target.checked ? 'in-user' : undefined })}
        >
          按入站用户分配（in-user）
        </Checkbox>
      )}
      <Collapse
        size="small"
        ghost
        items={[
          {
            key: 'health',
            label: '健康检查与高级设置',
            children: (
              <div className="stack">
                <label className="field">
                  健康检查地址
                  <Input
                    aria-label="健康检查地址"
                    type="url"
                    value={draft.url ?? ''}
                    onChange={(e) => set({ ...draft, url: e.target.value || undefined })}
                    placeholder="留空使用 Mihomo 默认地址"
                  />
                </label>
                <div className="columns">
                  {number('interval', '检查间隔（秒）', mode.automatic ? '300' : '不定时检查')}
                  {number('timeout', '超时（毫秒）', '5000')}
                  {number('max-failed-times', '连续失败次数', '5')}
                  <label className="field">
                    期望状态码
                    <Input
                      aria-label="期望状态码"
                      value={draft['expected-status'] ?? ''}
                      onChange={(e) =>
                        set({ ...draft, 'expected-status': e.target.value || undefined })
                      }
                      placeholder="例如 204 或 200-299"
                    />
                  </label>
                </div>
                <label className="field">
                  图标地址
                  <Input
                    aria-label="图标地址"
                    value={draft.icon ?? ''}
                    onChange={(e) => set({ ...draft, icon: e.target.value || undefined })}
                    placeholder="可选"
                  />
                </label>
                <Flex wrap gap={12}>
                  <Checkbox
                    checked={draft.lazy !== false}
                    onChange={(e) => set({ ...draft, lazy: e.target.checked })}
                  >
                    仅使用时检查
                  </Checkbox>
                  <Checkbox
                    checked={!!draft['disable-udp']}
                    onChange={(e) => set({ ...draft, 'disable-udp': e.target.checked })}
                  >
                    禁用 UDP
                  </Checkbox>
                  <Checkbox
                    checked={!!draft.hidden}
                    onChange={(e) => set({ ...draft, hidden: e.target.checked })}
                  >
                    在客户端隐藏
                  </Checkbox>
                </Flex>
                <small>检查地址和图标会写入设备配置，请勿填写私人订阅地址。</small>
              </div>
            ),
          },
        ]}
      />
    </div>
  )
}
