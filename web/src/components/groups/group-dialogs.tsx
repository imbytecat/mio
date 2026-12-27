import { useMemo, useState } from 'react'
import { toast } from 'sonner'

import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { Choices } from '@/components/ui/choices'
import {
  Cancel,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogFor,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/menu'
import { ensureSeq } from '@/lib/config'
import { misfit, referencesTo } from '@/lib/refs'
import { useLast } from '@/lib/use-last'
import { firstFew, formatCount, quotedFew } from '@/lib/utils'
import { newItem } from '@/lib/yaml/values'
import { change, undoable, useDoc, useEditor, useOutboundNames } from '@/store/editor'

import {
  deleteGroup,
  dialingThrough,
  GROUP_TYPES,
  isSole,
  nameProblem,
  readGroups,
  TYPE_INFO,
  type GroupType,
  type GroupView,
} from './model'

// ---------------------------------------------------------------------------
// New group

function AddGroupForm({ onCreated }: { onCreated: (name: string) => void }) {
  const doc = useDoc()
  const { proxies: known } = useOutboundNames()
  const [name, setName] = useState('')
  const [type, setType] = useState<GroupType>('select')
  const [all, setAll] = useState(true)
  const trimmed = name.trim()
  const problem = trimmed ? nameProblem(doc, trimmed, null, known) : null

  const create = () => {
    if (!trimmed || problem) return
    const made = change(`新建策略组「${trimmed}」`, (d) => {
      const seq = ensureSeq(d, 'proxy-groups')
      const value = { name: trimmed, type, ...(all && { 'include-all': true }) }
      seq.items.push(newItem(d, seq, value))
    })
    if (made) onCreated(trimmed)
  }

  return (
    <form
      className="grid gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        create()
      }}
    >
      <DialogHeader>
        <DialogTitle>新建策略组</DialogTitle>
        <DialogDescription>创建后可以继续添加成员、筛选节点。</DialogDescription>
      </DialogHeader>
      <Field label="名称" error={problem}>
        <Input
          autoFocus
          value={name}
          placeholder="例如 香港、流媒体"
          onChange={(e) => setName(e.target.value)}
        />
      </Field>
      <Field label="策略类型" group>
        <Choices
          value={type}
          onChange={setType}
          options={GROUP_TYPES.map((t) => ({ value: t, ...TYPE_INFO[t] }))}
          className="sm:grid-cols-2"
        />
      </Field>
      <label className="flex items-start justify-between gap-4 text-[13px]">
        <span className="grid gap-0.5">
          <span className="font-medium">加入全部来源的节点</span>
          <span className="text-xs leading-relaxed text-muted-foreground">
            包括以后添加的来源。关闭后由你选择成员。
          </span>
        </span>
        <Switch checked={all} onCheckedChange={setAll} />
      </label>
      <DialogFooter>
        <Cancel />
        <Button type="submit" disabled={!trimmed || problem !== null}>
          创建
        </Button>
      </DialogFooter>
    </form>
  )
}

export function AddGroupDialog({
  open,
  onOpenChange,
  onCreated,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onCreated: (name: string) => void
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-xl">
        <AddGroupForm
          onCreated={(name) => {
            onOpenChange(false)
            onCreated(name)
          }}
        />
      </DialogContent>
    </Dialog>
  )
}

// ---------------------------------------------------------------------------
// Delete

function DeleteForm({ group, onDone }: { group: GroupView; onDone: () => void }) {
  const now = useDoc()
  const there = readGroups(now).some((g) => g.name === group.name)
  // Without the group it says what it did before: that goes first, then the dialog.
  const doc = useLast(there ? now : null) ?? now
  const nodes = useEditor((s) => s.inspection?.nodes)
  const sole = isSole(doc, group.name)
  const refs = useMemo(() => (sole ? referencesTo(doc, group.name) : []), [doc, sole, group.name])
  const dialing = sole ? [...dialingThrough(doc, nodes ?? [], group.name).values()].flat() : []
  const groups = [...new Set(refs.flatMap((r) => r.group ?? []))]
  // What else names it needs another outbound.
  const rules = refs.filter((r) => r.rule !== undefined).length
  const others = refs.filter((r) => r.group === undefined && r.rule === undefined)
  const uses = [
    ...(rules > 0 ? [`${formatCount(rules)} 条规则`] : []),
    ...new Set(others.map((r) => r.where)),
  ]
  const [instead, setInstead] = useState('')
  const unfit = instead ? misfit(doc, group.name, instead) : null

  const run = () => {
    let found = false
    const edited = change(`删除策略组「${group.name}」`, (d, shared) => {
      found = deleteGroup(d, shared, group, instead)
    })
    if (!edited) return
    onDone()
    if (found) toast.success(`已删除策略组「${group.name}」`, undoable())
    else toast.error(`策略组「${group.name}」已在其他地方修改或删除`)
  }

  return (
    <div className="grid gap-5">
      <DialogHeader>
        <DialogTitle>
          {group.name ? `删除策略组「${group.name}」？` : '删除未命名的策略组？'}
        </DialogTitle>
        <DialogDescription>
          {refs.length > 0
            ? '配置中引用它的地方会一并更新。'
            : dialing.length > 0
              ? '配置中没有引用它的地方。'
              : sole || !group.name
                ? '该策略组未被引用。'
                : '同名的另一个会保留，引用它的地方不变。'}
        </DialogDescription>
      </DialogHeader>

      {uses.length > 0 && (
        <Field label="替代出口" hint={`${firstFew(uses, '处')}将改用它。`} error={unfit}>
          <OutboundPicker
            rule={rules > 0}
            value={instead}
            onChange={setInstead}
            exclude={[group.name]}
            placeholder="选择替代出口"
          />
        </Field>
      )}

      {groups.length > 0 && (
        <p className="text-[13px] leading-relaxed wrap-anywhere text-muted-foreground">
          将从以下策略组中移除：<span className="text-foreground">{groups.join('、')}</span>
        </p>
      )}

      {dialing.length > 0 && (
        <p className="text-[13px] leading-relaxed wrap-anywhere text-warning">
          节点库中的{quotedFew(dialing, '个节点')}以它为前置代理，发布前需要在节点库中修改。
        </p>
      )}

      <DialogFooter>
        <Cancel />
        <Button
          variant="destructive"
          disabled={uses.length > 0 && (!instead || unfit !== null)}
          onClick={run}
        >
          删除
        </Button>
      </DialogFooter>
    </div>
  )
}

export function DeleteGroupDialog({
  group,
  onClose,
  onDeleted,
}: {
  group: GroupView | null
  onClose: () => void
  onDeleted: () => void
}) {
  return (
    <DialogFor value={group} onClose={onClose}>
      {(group) => (
        <DialogContent>
          <DeleteForm
            group={group}
            onDone={() => {
              onClose()
              onDeleted()
            }}
          />
        </DialogContent>
      )}
    </DialogFor>
  )
}
