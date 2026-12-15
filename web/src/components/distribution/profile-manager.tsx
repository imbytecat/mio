import {
  closestCenter,
  DndContext,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core'
import { restrictToParentElement, restrictToVerticalAxis } from '@dnd-kit/modifiers'
import {
  arrayMove,
  SortableContext,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { useMutation, useQuery } from '@tanstack/react-query'
import {
  CopyPlusIcon,
  GripVerticalIcon,
  MoreHorizontalIcon,
  PencilIcon,
  PlusIcon,
  Share2Icon,
  Trash2Icon,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/menu'
import { Badge, Card, Empty, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { queryClient } from '@/lib/query'
import type { ProfileInfo } from '@/lib/types'
import { cn, timeAgo } from '@/lib/utils'
import { uniqueName } from '@/lib/yaml'
import { flush, renameLoaded, unloadProfile, useEditor } from '@/store/editor'

import { ShareDialog } from './share-dialog'

function NameEditor({
  initial,
  onSave,
  onCancel,
}: {
  initial: string
  onSave: (name: string) => void
  onCancel: () => void
}) {
  const [value, setValue] = useState(initial)
  const ref = useRef<HTMLInputElement>(null)
  useEffect(() => ref.current?.select(), [])
  const finish = () => {
    const v = value.trim()
    if (v && v !== initial) onSave(v)
    else onCancel()
  }
  return (
    <Input
      ref={ref}
      autoFocus
      value={value}
      maxLength={60}
      onChange={(e) => setValue(e.target.value)}
      onBlur={finish}
      onKeyDown={(e) => {
        if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
          e.preventDefault()
          finish()
        }
        if (e.key === 'Escape') onCancel()
      }}
      className="h-7 max-w-64"
    />
  )
}

function Row({
  profile,
  loaded,
  onDuplicate,
  onShare,
  onDelete,
}: {
  profile: ProfileInfo
  loaded: boolean
  onDuplicate: () => void
  onShare: () => void
  onDelete: () => void
}) {
  const [editing, setEditing] = useState(false)
  const sortable = useSortable({ id: profile.id })
  const rename = useMutation({
    mutationFn: (name: string) => api.renameProfile(profile.id, name),
    onSuccess: (_, name) => {
      queryClient.setQueryData<ProfileInfo[]>(['profiles'], (list) =>
        list?.map((p) => (p.id === profile.id ? { ...p, name } : p)),
      )
      void queryClient.invalidateQueries({ queryKey: ['profiles'] })
      if (useEditor.getState().profileId === profile.id) renameLoaded(name)
    },
    onError: (err) => toast.error(errorMessage(err)),
  })

  return (
    <div
      ref={sortable.setNodeRef}
      style={{
        transform: CSS.Translate.toString(sortable.transform),
        transition: sortable.transition,
      }}
      className={cn(
        'group flex items-center gap-2 bg-card py-2.5 pr-2 pl-1',
        sortable.isDragging && 'relative z-10 rounded-lg shadow-lg ring-1 ring-border',
      )}
    >
      <button
        type="button"
        ref={sortable.setActivatorNodeRef}
        {...sortable.attributes}
        {...sortable.listeners}
        className="flex h-8 w-6 shrink-0 cursor-grab touch-none items-center justify-center rounded text-muted-foreground/50 hover:bg-accent hover:text-muted-foreground active:cursor-grabbing"
        aria-label={`调整「${profile.name}」的顺序`}
      >
        <GripVerticalIcon className="size-4" />
      </button>
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          {editing ? (
            <NameEditor
              initial={profile.name}
              onCancel={() => setEditing(false)}
              onSave={(name) => {
                setEditing(false)
                rename.mutate(name)
              }}
            />
          ) : (
            <button
              type="button"
              onClick={async () => {
                await flush()
                navigate(`/p/${profile.id}`)
              }}
              className="truncate text-sm font-medium hover:underline"
            >
              {profile.name}
            </button>
          )}
          {loaded && <Badge variant="secondary">当前</Badge>}
        </div>
        <p className="mt-0.5 truncate text-xs text-muted-foreground">
          {profile.published ? `第 ${profile.published.number} 版` : '未发布'}
          {profile.published && profile.dirty ? ' · 有未发布的修改' : ''}
          {` · ${profile.links} 个链接 · ${timeAgo(profile.updated)}修改`}
        </p>
      </div>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label="更多操作">
            <MoreHorizontalIcon />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onSelect={() => setEditing(true)}>
            <PencilIcon />
            重命名
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={onDuplicate}>
            <CopyPlusIcon />
            复制一份
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={onShare}>
            <Share2Icon />
            分享给朋友
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem destructive onSelect={onDelete}>
            <Trash2Icon />
            删除
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}

function DeleteDialog({ profile, onClose }: { profile: ProfileInfo | null; onClose: () => void }) {
  const [typed, setTyped] = useState('')
  useEffect(() => setTyped(''), [profile])
  const remove = useMutation({
    mutationFn: async (p: ProfileInfo) => {
      // Settle any pending autosave first so it can't race the delete.
      if (useEditor.getState().profileId === p.id) await flush()
      await api.deleteProfile(p.id)
      return p
    },
    onSuccess: (p) => {
      if (useEditor.getState().profileId === p.id) unloadProfile()
      if (localStorage.getItem('mio-last-profile') === p.id) {
        localStorage.removeItem('mio-last-profile')
      }
      for (const key of ['profile', 'links', 'versions']) {
        queryClient.removeQueries({ queryKey: [key, p.id] })
      }
      void queryClient.invalidateQueries({ queryKey: ['profiles'] })
      toast.success(`已删除「${p.name}」`)
      onClose()
    },
    onError: (err) => toast.error(errorMessage(err)),
  })
  return (
    <Dialog open={profile !== null} onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>删除「{profile?.name}」？</DialogTitle>
          <DialogDescription>
            草稿、所有历史版本和订阅链接都会删除，用这些链接的设备将无法再更新。这一步不能撤销。
          </DialogDescription>
        </DialogHeader>
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            if (profile && typed.trim() === profile.name) remove.mutate(profile)
          }}
        >
          <div className="grid gap-1.5">
            <p className="text-sm">
              输入配置名称 <span className="font-medium">{profile?.name}</span> 确认删除
            </p>
            <Input value={typed} onChange={(e) => setTyped(e.target.value)} autoFocus />
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              取消
            </Button>
            <Button
              type="submit"
              variant="destructive"
              disabled={!profile || typed.trim() !== profile.name || remove.isPending}
            >
              {remove.isPending && <Spinner className="text-current" />}
              删除
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

/** All profiles: order, rename, duplicate, share and delete. */
export function ProfileManager() {
  const profiles = useQuery({ queryKey: ['profiles'], queryFn: api.profiles })
  const loaded = useEditor((s) => s.profileId)
  const [deleting, setDeleting] = useState<ProfileInfo | null>(null)
  const list = profiles.data ?? []

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  )

  const reorder = useMutation({
    mutationFn: (ids: string[]) => api.reorderProfiles(ids),
    onMutate: async (ids) => {
      await queryClient.cancelQueries({ queryKey: ['profiles'] })
      const before = queryClient.getQueryData<ProfileInfo[]>(['profiles'])
      queryClient.setQueryData<ProfileInfo[]>(['profiles'], (current) =>
        ids.flatMap((id) => current?.find((p) => p.id === id) ?? []),
      )
      return { before }
    },
    onError: (err, _ids, ctx) => {
      if (ctx?.before) queryClient.setQueryData(['profiles'], ctx.before)
      toast.error(errorMessage(err))
    },
    onSettled: () => void queryClient.invalidateQueries({ queryKey: ['profiles'] }),
  })

  const duplicate = useMutation({
    mutationFn: async (p: ProfileInfo) => {
      // The copy starts from the saved draft.
      if (useEditor.getState().profileId === p.id) await flush()
      const name = uniqueName(
        `${p.name.slice(0, 55)} 副本`,
        list.map((x) => x.name),
      )
      return api.createProfile({ name, from: p.id })
    },
    onSuccess: (created) => {
      void queryClient.invalidateQueries({ queryKey: ['profiles'] })
      toast.success(`已复制为「${created.name}」`, {
        description: '复制的是草稿，不含历史版本和订阅链接。',
        action: { label: '打开', onClick: () => navigate(`/p/${created.id}`) },
      })
    },
    onError: (err) => toast.error(errorMessage(err)),
  })

  const [sharing, setSharing] = useState<{ name: string; text: string } | null>(null)
  const share = useMutation({
    mutationFn: async (p: ProfileInfo) => {
      // What is shared is the saved draft.
      if (useEditor.getState().profileId === p.id) await flush()
      return api.profile(p.id)
    },
    onSuccess: (p) => setSharing({ name: p.name, text: p.draft }),
    onError: (err) => toast.error(errorMessage(err)),
  })

  const onDragEnd = ({ active, over }: DragEndEvent) => {
    if (!over || active.id === over.id) return
    const ids = list.map((p) => p.id)
    const from = ids.indexOf(String(active.id))
    const to = ids.indexOf(String(over.id))
    if (from < 0 || to < 0) return
    reorder.mutate(arrayMove(ids, from, to))
  }

  if (profiles.isPending) {
    return (
      <Card className="flex justify-center py-8">
        <Spinner />
      </Card>
    )
  }
  if (profiles.isError) {
    return (
      <Card>
        <Empty title="无法加载配置列表">{errorMessage(profiles.error)}</Empty>
      </Card>
    )
  }

  return (
    <>
      <Card className="overflow-hidden">
        {list.length === 0 ? (
          <Empty
            title="还没有配置"
            action={
              <Button size="sm" onClick={() => navigate('/new')}>
                <PlusIcon />
                新建配置
              </Button>
            }
          />
        ) : (
          <DndContext
            sensors={sensors}
            collisionDetection={closestCenter}
            modifiers={[restrictToVerticalAxis, restrictToParentElement]}
            onDragEnd={onDragEnd}
          >
            <SortableContext items={list.map((p) => p.id)} strategy={verticalListSortingStrategy}>
              <div className="divide-y">
                {list.map((p) => (
                  <Row
                    key={p.id}
                    profile={p}
                    loaded={p.id === loaded}
                    onDuplicate={() => duplicate.mutate(p)}
                    onShare={() => share.mutate(p)}
                    onDelete={() => setDeleting(p)}
                  />
                ))}
              </div>
            </SortableContext>
          </DndContext>
        )}
      </Card>
      <DeleteDialog profile={deleting} onClose={() => setDeleting(null)} />
      {sharing && (
        <ShareDialog name={sharing.name} text={sharing.text} onClose={() => setSharing(null)} />
      )}
    </>
  )
}
