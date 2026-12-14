import type { Status } from '../api.ts'
import { Badge } from './ui.tsx'

export function StatusBadge({ s }: { s: Status }) {
  return (
    <Badge warn={!!s.failure || !s.count}>
      {s.failure
        ? s.saved
          ? '沿用旧快照'
          : '不可用'
        : s.adapter === 'nodes'
          ? '本地'
          : s.saved
            ? '可用'
            : '待更新'}
    </Badge>
  )
}
