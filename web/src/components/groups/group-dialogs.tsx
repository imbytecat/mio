import { RadioGroup } from 'radix-ui'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'

import { OutboundPicker } from '@/components/outbound-picker'
import { patternParts, RegionChips, useRegions } from '@/components/region-chips'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/menu'
import { referencesTo } from '@/lib/refs'
import { ensureSeq, newItem } from '@/lib/yaml'
import { apply, undo, useDoc } from '@/store/editor'

import { SwitchRow } from './fields'
import { TypeIcon } from './group-list'
import {
  deleteGroup,
  GROUP_TYPES,
  nameProblem,
  TYPE_INFO,
  type GroupType,
  type GroupView,
} from './model'

// ---------------------------------------------------------------------------
// New group

function AddGroupForm({
  onCreated,
  onCancel,
}: {
  onCreated: (name: string) => void
  onCancel: () => void
}) {
  const doc = useDoc()
  const regions = useRegions().data?.regions
  const [name, setName] = useState('')
  const [type, setType] = useState<GroupType>('select')
  const [all, setAll] = useState(true)
  const [filter, setFilter] = useState('')
  const trimmed = name.trim()
  const problem = trimmed ? nameProblem(doc, trimmed, null) : null

  // Picking one region names the group after it, unless a name was typed.
  const regionName = (f: string) => {
    const parts = patternParts(f)
    const r = parts.length === 1 ? regions?.find((x) => x.pattern === parts[0]) : undefined
    return r ? `${r.flag} ${r.name}` : ''
  }
  const pickRegions = (next: string) => {
    if (!trimmed || trimmed === regionName(filter)) setName(regionName(next))
    setFilter(next)
  }

  const create = () => {
    if (!trimmed || nameProblem(doc, trimmed, null)) return
    const ok = apply((d) => {
      const seq = ensureSeq(d, 'proxy-groups')
      const value: Record<string, unknown> = { name: trimmed, type }
      if (all) value['include-all'] = true
      if (all && filter) value.filter = filter
      seq.items.push(newItem(d, seq, value))
    }, `新建策略组「${trimmed}」`)
    if (!ok) {
      toast.error('YAML 有语法错误，请先在 YAML 页修复')
      return
    }
    onCreated(trimmed)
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
        <DialogDescription>规则把流量交给策略组，策略组再决定用哪个节点。</DialogDescription>
      </DialogHeader>
      <Field label="名称" htmlFor="new-group-name" error={problem}>
        <Input
          id="new-group-name"
          autoFocus
          value={name}
          placeholder="例如 节点选择、流媒体、自动选择"
          aria-invalid={problem !== null}
          onChange={(e) => setName(e.target.value)}
        />
      </Field>
      <div className="grid gap-1.5">
        <span className="text-[13px] font-medium">类型</span>
        <RadioGroup.Root
          value={type}
          onValueChange={(v) => setType(v as GroupType)}
          aria-label="类型"
          className="grid gap-2 sm:grid-cols-2"
        >
          {GROUP_TYPES.map((t) => (
            <RadioGroup.Item
              key={t}
              value={t}
              className="group/type flex items-start gap-2.5 rounded-lg border px-3 py-2.5 text-left transition-colors outline-none hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring/40 data-[state=checked]:border-foreground/25 data-[state=checked]:bg-accent"
            >
              <TypeIcon
                type={t}
                className="mt-0.5 text-muted-foreground group-data-[state=checked]/type:text-brand"
              />
              <span className="grid gap-0.5">
                <span className="text-sm font-medium">{TYPE_INFO[t].label}</span>
                <span className="text-xs leading-relaxed text-muted-foreground">
                  {TYPE_INFO[t].hint}
                </span>
              </span>
            </RadioGroup.Item>
          ))}
        </RadioGroup.Root>
      </div>
      <SwitchRow
        label="先包含全部节点和代理集合"
        hint="之后可以用筛选缩小范围，或者关掉它手动挑选成员。"
        control={
          <Switch checked={all} onCheckedChange={setAll} aria-label="包含全部节点和代理集合" />
        }
      />
      {all && (
        <div className="grid gap-1.5">
          <span className="text-[13px] font-medium">只要这些地区的节点</span>
          <RegionChips value={filter} onChange={pickRegions} />
          <p className="text-xs leading-relaxed text-muted-foreground">
            可选。不选就是全部节点，以后也可以在「成员」里修改。
          </p>
        </div>
      )}
      <DialogFooter>
        <Button variant="outline" onClick={onCancel}>
          取消
        </Button>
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
          onCancel={() => onOpenChange(false)}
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

function DeleteForm({
  group,
  onDone,
  onCancel,
}: {
  group: GroupView
  onDone: () => void
  onCancel: () => void
}) {
  const doc = useDoc()
  const refs = useMemo(() => referencesTo(doc, group.name), [doc, group.name])
  const rules = refs.filter((r) => r.path[0] === 'rules' || r.path[0] === 'sub-rules')
  const members = refs.filter((r) => r.path[0] === 'proxy-groups' && r.path[2] === 'proxies')
  const others = refs.filter((r) => !rules.includes(r) && !members.includes(r))
  const [target, setTarget] = useState('')

  const run = () => {
    const ok = apply((d) => deleteGroup(d, group, target), `删除策略组「${group.name}」`)
    if (!ok) {
      toast.error('YAML 有语法错误，请先在 YAML 页修复')
      return
    }
    onDone()
    toast.success(`已删除策略组「${group.name}」`, {
      action: { label: '撤销', onClick: () => undo() },
    })
  }

  return (
    <div className="grid gap-5">
      <DialogHeader>
        <DialogTitle>删除策略组「{group.name}」？</DialogTitle>
        <DialogDescription>
          {refs.length === 0 ? '没有地方用到它，可以直接删除。' : '删除前先处理用到它的地方。'}
        </DialogDescription>
      </DialogHeader>

      {rules.length > 0 && (
        <Field label={`${rules.length} 条规则指向它，改为指向`} hint="这些规则会改用你选的出口。">
          <OutboundPicker
            value={target}
            onChange={setTarget}
            exclude={[group.name]}
            placeholder="选择新的出口"
          />
        </Field>
      )}

      {members.length > 0 && (
        <p className="text-[13px] leading-relaxed text-muted-foreground">
          会从这些策略组的成员中移除：
          <span className="text-foreground">
            {members.map((r) => r.where.replace(/^策略组「(.*)」的成员$/, '$1')).join('、')}
          </span>
        </p>
      )}

      {others.length > 0 && (
        <div className="grid gap-1.5 rounded-lg bg-warning/10 px-3 py-2.5 text-[13px]">
          <span>这些地方也用到了它，删除后需要手动修改：</span>
          <ul className="grid gap-0.5 text-muted-foreground">
            {others.map((r) => (
              <li key={r.path.join('/') + r.where}>· {r.where}</li>
            ))}
          </ul>
        </div>
      )}

      <DialogFooter>
        <Button variant="outline" onClick={onCancel}>
          取消
        </Button>
        <Button variant="destructive" disabled={rules.length > 0 && !target} onClick={run}>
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
  // Keep showing the group while the dialog animates out.
  const [kept, setKept] = useState(group)
  if (group && group !== kept) setKept(group)
  const shown = group ?? kept
  return (
    <Dialog open={group !== null} onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        {shown && (
          <DeleteForm
            group={shown}
            onCancel={onClose}
            onDone={() => {
              onClose()
              onDeleted()
            }}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}
