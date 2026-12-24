import { useId, useState } from 'react'

import { Button } from '@/components/ui/button'
import {
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, Input } from '@/components/ui/input'

/** Names a group of rules, a new one or one that is there. */
export function RuleGroupDialog({
  group,
  onSave,
  onCancel,
  onCloseAutoFocus,
}: {
  group: { name: string; note: string } | null
  onSave: (name: string, note: string) => void
  onCancel: () => void
  onCloseAutoFocus: (e: Event) => void
}) {
  const [name, setName] = useState(group?.name ?? '')
  const [note, setNote] = useState(group?.note ?? '')
  const id = useId()

  return (
    <DialogContent className="max-w-md" onCloseAutoFocus={onCloseAutoFocus}>
      <form
        className="grid gap-5"
        onSubmit={(e) => {
          e.preventDefault()
          if (name.trim()) onSave(name.trim(), note.trim())
        }}
      >
        <DialogHeader>
          <DialogTitle>{group ? '编辑分组' : '新建分组'}</DialogTitle>
          <DialogDescription>分组只用来整理规则，不改变匹配顺序。</DialogDescription>
        </DialogHeader>
        <Field label="名称" htmlFor={`${id}-name`}>
          <Input
            id={`${id}-name`}
            autoFocus
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="例如 国内服务"
          />
        </Field>
        <Field label="备注" htmlFor={`${id}-note`}>
          <Input
            id={`${id}-note`}
            value={note}
            onChange={(e) => setNote(e.target.value)}
            placeholder="可选"
          />
        </Field>
        <DialogFooter>
          <Button variant="outline" onClick={onCancel}>
            取消
          </Button>
          <Button type="submit" disabled={!name.trim()}>
            {group ? '保存' : '创建'}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  )
}
