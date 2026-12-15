import { Tag } from 'antd'

import type { Status } from '../api.ts'

export function StatusBadge({ s }: { s: Status }) {
  if (s.failure)
    return s.saved ? <Tag color="warning">沿用旧快照</Tag> : <Tag color="error">不可用</Tag>
  if (s.adapter === 'nodes') return <Tag color={s.count ? 'processing' : 'warning'}>本地</Tag>
  if (!s.saved) return <Tag color="warning">待更新</Tag>
  return <Tag color={s.count ? 'success' : 'warning'}>可用</Tag>
}
