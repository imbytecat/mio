import { confirm } from '@/components/ui/confirm'
import { useEditor } from '@/store/editor'

/** Asks before an action drops edits that could not be saved. */
export function confirmDiscard(action: string): Promise<boolean> {
  const { name, conflict, saveError } = useEditor.getState()
  const reason = conflict
    ? '此配置已在其他位置修改，尚未选择要保留的修改'
    : `保存失败：${saveError ?? '请稍后重试'}`
  return confirm({
    title: `“${name}”有未保存的修改`,
    description: `${reason}。继续${action}将丢失这些修改。`,
    confirm: `放弃修改并${action}`,
    cancel: '返回编辑',
    destructive: true,
  })
}
