import { useState } from 'react'

import { Button } from '@/components/ui/button'
import {
  Cancel,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { formatCount } from '@/lib/utils'

/** Names a group of rules, a new one or one that is there. */
export function RuleGroupDialog({
  group,
  taking,
  onSave,
  onCloseAutoFocus,
}: {
  group: { name: string; note: string } | null
  /** How many rules a new one starts with. */
  taking: number
  onSave: (name: string, note: string) => void
  onCloseAutoFocus: (e: Event) => void
}) {
  const [name, setName] = useState(group?.name ?? '')
  const [note, setNote] = useState(group?.note ?? '')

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
          {!group && (
            <DialogDescription>
              {taking > 0 &&
                `这条规则${taking > 1 ? `和后面的 ${formatCount(taking - 1)} 条` : ''}会放进分组。`}
              只用来整理规则，不影响匹配。
            </DialogDescription>
          )}
        </DialogHeader>
        <Field label="名称">
          <Input
            autoFocus
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="例如 国内服务"
          />
        </Field>
        <Field label="备注">
          <Input value={note} onChange={(e) => setNote(e.target.value)} placeholder="可选" />
        </Field>
        <DialogFooter>
          <Cancel />
          <Button type="submit" disabled={!name.trim()}>
            {group ? '保存' : '创建'}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  )
}
