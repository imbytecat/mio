import { arrayMove } from '@dnd-kit/sortable'
import { PencilLineIcon, PowerIcon, PowerOffIcon, Trash2Icon, type LucideIcon } from 'lucide-react'
import { useEffect, useRef, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import { confirmLeave } from '@/components/ui/confirm'
import { Tooltip } from '@/components/ui/menu'
import { DocsLink, Mono, Off } from '@/components/ui/misc'
import { Grip, SortableList, useRow } from '@/components/ui/sortable'
import { composing } from '@/lib/keys'
import { cn } from '@/lib/utils'

import {
  changed,
  draftOf,
  newDraft,
  newNodeText,
  refused,
  switched,
  withDraft,
  type Draft,
  type DraftCheck,
  type SetNode,
} from './model'
import { address, typeLabel, type NodeSummary } from './node'
import { NodeFields } from './node-fields'
import { PasteBox, type Box, type Read } from './paste-box'

const DOCS = 'https://wiki.metacubex.one/config/proxies/'

/** Where Escape belongs to the node being edited, not the sheet. */
export const NODE_EDITOR = '[data-node-editor]'

/** What a node is, and where. */
export function NodeFacts({ type, server, port }: NodeSummary) {
  return (
    <>
      {typeLabel(type || '未知类型')}
      {server && ' · '}
      {server && <Mono className="text-xs">{address(server, port)}</Mono>}
    </>
  )
}

/** The name of a node over what it is, a line each. */
export function NodeLines({ summary }: { summary: NodeSummary }) {
  return (
    <>
      <span className="flex min-w-0 items-center gap-1.5">
        <span className={cn('truncate text-sm', summary.disabled && 'text-muted-foreground')}>
          {summary.name || '未命名'}
        </span>
        {summary.disabled && <Off />}
      </span>
      <span className="truncate text-xs text-muted-foreground">
        <NodeFacts {...summary} />
      </span>
    </>
  )
}

/** Does something with what is in a row, which is what its icon stands for. */
export const RowButton = ({
  icon: Icon,
  does,
  name,
  onClick,
}: {
  icon: LucideIcon
  does: string
  name: string
  onClick: () => void
}) => (
  <Tooltip content={does}>
    <Button
      variant="ghost"
      size="icon-xs"
      aria-label={`${does}“${name}”`}
      className="text-muted-foreground"
      onClick={onClick}
    >
      <Icon />
    </Button>
  </Tooltip>
)

function NodeRow({
  node: { key, summary },
  among,
  fixed,
  onEdit,
  onSwitch,
  onRemove,
}: {
  node: SetNode
  /** There are others, which it can be put in order with. */
  among: boolean
  /** It cannot be moved now. */
  fixed: boolean
  onEdit: () => void
  onSwitch: () => void
  onRemove: () => void
}) {
  const { name, disabled } = summary
  const { row, grip, dragging } = useRow(String(key), fixed)
  return (
    <div
      {...row}
      className={cn(
        'flex min-w-0 items-center gap-1 bg-card pr-1.5',
        among ? 'pl-1' : 'pl-3',
        dragging && 'relative z-10 shadow-md',
      )}
    >
      {among && <Grip grip={grip} label={`调整“${name}”的顺序`} />}
      <button
        type="button"
        data-node-key={key}
        className="grid min-w-0 flex-1 gap-0.5 rounded-sm py-1.5 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:ring-inset"
        onClick={onEdit}
      >
        <NodeLines summary={summary} />
      </button>
      <RowButton
        icon={disabled ? PowerIcon : PowerOffIcon}
        does={disabled ? '启用' : '停用'}
        name={name}
        onClick={onSwitch}
      />
      <RowButton icon={Trash2Icon} does="移除" name={name} onClick={onRemove} />
    </div>
  )
}

/** Writes a node of a set, in the list or in place of its row. */
function NodeEditor({
  draft,
  check,
  onChange,
  onSave,
  onCancel,
}: {
  draft: Draft
  check: DraftCheck
  onChange: (text: string) => void
  onSave: () => void
  onCancel: () => void
}) {
  const box = useRef<HTMLDivElement>(null)
  // Opened by a click or a key: typing goes here, and to what is wrong once that shows.
  useEffect(() => {
    box.current?.scrollIntoView({ block: 'nearest' })
    const wrong = box.current?.querySelector<HTMLElement>('[aria-invalid=true]')
    const field = wrong ?? box.current?.querySelector<HTMLElement>(FIELDS)
    field?.focus()
    box.current?.querySelector('[data-problem]')?.scrollIntoView({ block: 'nearest' })
  }, [draft.refusals])

  return (
    <div
      ref={box}
      data-node-editor
      className="grid grid-cols-1 gap-4 bg-muted/40 p-3"
      onKeyDown={(e) => {
        // Enter is about the node here, not about the sheet.
        if (e.key !== 'Enter' || composing(e)) return
        if (!(e.target instanceof HTMLInputElement)) return
        e.preventDefault()
        onSave()
      }}
    >
      <div className="flex items-baseline justify-between gap-3">
        <span className="text-[13px] font-medium">
          {draft.creating ? '手动填写节点' : '编辑节点'}
        </span>
        <DocsLink href={DOCS}>协议文档</DocsLink>
      </div>
      <NodeFields
        text={draft.text}
        mistake={draft.refusals > 0 && 'error' in check ? check : undefined}
        onChange={onChange}
        creating={draft.creating}
      />
      <div className="flex items-center justify-end gap-2">
        <Button size="sm" variant="ghost" onClick={onCancel}>
          取消
        </Button>
        <Button size="sm" variant="outline" onClick={onSave}>
          {draft.creating ? '添加到列表' : '完成'}
        </Button>
      </div>
    </div>
  )
}

/** What takes the focus in an editor. */
const FIELDS = 'input,.cm-content'

/**
 * Nodes written by hand: one line each, the one being edited in its place,
 * and a box that takes more.
 */
export function NodeList({
  nodes,
  draft,
  check,
  taken,
  box,
  read,
  links,
  problem,
  adding,
  onNodes,
  onDraft,
  onBox,
}: {
  nodes: SetNode[]
  draft: Draft | null
  check: DraftCheck | null
  /** The names in the list, with what is being written. */
  taken: string[]
  /** What is still to be added, and what that has turned out to be. */
  box: Box
  read: Read
  /** See PasteBox. */
  links: ReactNode
  problem: string | undefined
  /** For a new source, where writing the first node is a choice of its own. */
  adding: boolean
  onNodes: (change: (nodes: SetNode[]) => SetNode[]) => void
  onDraft: (draft: Draft | null) => void
  onBox: (box: Box) => void
}) {
  const list = useRef<HTMLDivElement>(null)
  const writeButton = useRef<HTMLButtonElement>(null)

  /** Puts what is being written into the list. With mistakes in it, it stays open. */
  const settle = (): boolean => {
    if (changed(draft) && check && 'error' in check) {
      onDraft(refused(draft))
      return false
    }
    onNodes((nodes) => withDraft(nodes, draft, check))
    onDraft(null)
    return true
  }
  const open = (next: Draft) => {
    if (settle()) onDraft(next)
  }

  // Focus goes back where the editor was opened from.
  const refocus = (key: number) =>
    requestAnimationFrame(() =>
      (
        list.current?.querySelector<HTMLElement>(`[data-node-key="${key}"]`) ?? writeButton.current
      )?.focus(),
    )
  const close = (key: number) => {
    onDraft(null)
    refocus(key)
  }
  const leave = async (draft: Draft) => {
    if (!changed(draft) || (await confirmLeave())) close(draft.key)
  }

  const editor = draft && check && (
    <NodeEditor
      key={draft.key}
      draft={draft}
      check={check}
      onChange={(text) => onDraft({ ...draft, text })}
      onSave={() => {
        if ('error' in check) onDraft(refused(draft))
        else if (settle()) refocus(draft.key)
      }}
      onCancel={() => close(draft.key)}
    />
  )
  return (
    <div
      className="grid grid-cols-1 gap-3"
      onKeyDown={(e) => {
        // Escape leaves the node being edited; CodeMirror's search panel closes itself.
        if (e.key !== 'Escape' || composing(e) || !draft) return
        const at = e.target instanceof Element ? e.target : null
        if (at?.closest(NODE_EDITOR) && !at.closest('.cm-panels')) void leave(draft)
      }}
    >
      {(nodes.length > 0 || draft) && (
        <SortableList
          ids={nodes.map((n) => String(n.key))}
          onMove={(from, to) => onNodes((nodes) => arrayMove(nodes, from, to))}
        >
          <div ref={list} className="divide-y overflow-hidden rounded-lg border">
            {nodes.map((n) =>
              n.key === draft?.key ? (
                editor
              ) : (
                <NodeRow
                  key={n.key}
                  node={n}
                  among={nodes.length > 1}
                  fixed={draft !== null}
                  onEdit={() => open(draftOf(n))}
                  onSwitch={() =>
                    onNodes((nodes) =>
                      nodes.map((x) => (x.key === n.key ? switched(x, !x.summary.disabled) : x)),
                    )
                  }
                  onRemove={() => onNodes((nodes) => nodes.filter((x) => x.key !== n.key))}
                />
              ),
            )}
            {draft?.creating && editor}
          </div>
        </SortableList>
      )}
      <PasteBox
        box={box}
        read={read}
        links={links}
        problem={problem}
        autoFocus={adding}
        label={adding ? '链接或节点配置' : '添加节点'}
        placeholder={
          adding && nodes.length === 0
            ? '粘贴订阅链接或节点链接，每行一个'
            : '粘贴更多节点链接，每行一个'
        }
        onBox={onBox}
        onAdd={(added) => onNodes((nodes) => [...nodes, ...added])}
        onRemove={(keys) => {
          onNodes((nodes) => nodes.filter((n) => !keys.includes(n.key)))
          if (draft && keys.includes(draft.key)) onDraft(null)
        }}
        aside={
          !draft?.creating &&
          (!adding || nodes.length > 0) && (
            <Button
              ref={writeButton}
              size="sm"
              variant="ghost"
              className="text-muted-foreground"
              onClick={() => open(newDraft(newNodeText(taken)))}
            >
              <PencilLineIcon />
              手动填写
            </Button>
          )
        }
      />
    </div>
  )
}
