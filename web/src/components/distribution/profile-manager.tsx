import { arrayMove } from '@dnd-kit/sortable'
import { useMutation, useQuery } from '@tanstack/react-query'
import {
  CopyPlusIcon,
  GripVerticalIcon,
  PencilIcon,
  PlusIcon,
  Share2Icon,
  Trash2Icon,
} from 'lucide-react'
import { useState } from 'react'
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
import { DropdownMenuItem, DropdownMenuSeparator, MoreMenu } from '@/components/ui/menu'
import { Badge, Card, Empty, Loading, Spinner } from '@/components/ui/misc'
import { SortableList, useRow } from '@/components/ui/sortable'
import { api, errorMessage } from '@/lib/api'
import { queries, queryClient } from '@/lib/query'
import type { ProfileInfo } from '@/lib/types'
import { cn, timeAgo } from '@/lib/utils'
import { uniqueName } from '@/lib/yaml'
import { flush, renameLoaded, unloadProfile, useEditor } from '@/store/editor'

import { NameEditor } from './name-editor'
import { ShareDialog } from './share-dialog'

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
  const { row, grip, dragging } = useRow(profile.id)
  const rename = useMutation({
    mutationFn: (name: string) => api.renameProfile(profile.id, name),
    onSuccess: (_, name) => {
      queryClient.setQueryData(queries.profiles.queryKey, (list) =>
        list?.map((p) => (p.id === profile.id ? { ...p, name } : p)),
      )
      void queryClient.invalidateQueries(queries.profiles)
      if (useEditor.getState().profileId === profile.id) renameLoaded(name)
    },
    onError: (err) => toast.error(errorMessage(err)),
  })

  return (
    <div
      {...row}
      className={cn(
        'group flex items-center gap-2 bg-card py-2.5 pr-2 pl-1',
        dragging && 'relative z-10 rounded-lg shadow-lg ring-1 ring-border',
      )}
    >
      <button
        type="button"
        {...grip}
        className="flex h-8 w-6 shrink-0 cursor-grab touch-none items-center justify-center rounded text-muted-foreground/50 hover:bg-accent hover:text-muted-foreground active:cursor-grabbing"
        aria-label={`调整「${profile.name}」的顺序`}
      >
        <GripVerticalIcon className="size-4" />
      </button>
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          {editing ? (
            <NameEditor
              label="配置名称"
              className="max-w-64"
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
              onClick={() => navigate(`/p/${profile.id}`)}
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
      <MoreMenu>
        <DropdownMenuItem onSelect={() => setEditing(true)}>
          <PencilIcon />
          重命名
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={onDuplicate}>
          <CopyPlusIcon />
          复制配置
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={onShare}>
          <Share2Icon />
          分享配置
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem destructive onSelect={onDelete}>
          <Trash2Icon />
          删除
        </DropdownMenuItem>
      </MoreMenu>
    </div>
  )
}

/** Deletes a profile once its name is typed. */
function DeleteProfile({ profile, onClose }: { profile: ProfileInfo; onClose: () => void }) {
  const [typed, setTyped] = useState('')
  const confirmed = typed.trim() === profile.name
  const remove = useMutation({
    mutationFn: async () => {
      // Settle any pending autosave first so it can't race the delete.
      if (useEditor.getState().profileId === profile.id) await flush()
      await api.deleteProfile(profile.id)
    },
    onSuccess: () => {
      if (useEditor.getState().profileId === profile.id) unloadProfile()
      for (const key of ['profile', 'links', 'versions'])
        queryClient.removeQueries({ queryKey: [key, profile.id] })
      void queryClient.invalidateQueries(queries.profiles)
      toast.success(`已删除「${profile.name}」`)
      onClose()
    },
    onError: (err) => toast.error(errorMessage(err)),
  })
  return (
    <DialogContent>
      <DialogHeader>
        <DialogTitle>删除「{profile.name}」？</DialogTitle>
        <DialogDescription>
          此操作将永久删除草稿、历史版本和订阅链接，并撤销仅授权给此配置的 MCP
          密钥。关联设备将无法继续更新配置。
        </DialogDescription>
      </DialogHeader>
      <form
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (confirmed) remove.mutate()
        }}
      >
        <div className="grid gap-1.5">
          <p className="text-sm">
            输入配置名称 <span className="font-medium">{profile.name}</span> 确认删除
          </p>
          <Input value={typed} onChange={(e) => setTyped(e.target.value)} autoFocus />
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            取消
          </Button>
          <Button type="submit" variant="destructive" disabled={!confirmed || remove.isPending}>
            {remove.isPending && <Spinner className="text-current" />}
            删除
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  )
}

/** Saves what is pending when the profile is the one being edited. */
async function saveLoaded(id: string) {
  if (useEditor.getState().profileId === id && !(await flush()))
    throw new Error('草稿尚未保存，请稍后重试')
}

/** All profiles: order, rename, duplicate, share and delete. */
export function ProfileManager() {
  const profiles = useQuery(queries.profiles)
  const loaded = useEditor((s) => s.profileId)
  const [deleting, setDeleting] = useState<ProfileInfo | null>(null)
  const list = profiles.data ?? []

  const reorder = useMutation({
    mutationFn: (ids: string[]) => api.reorderProfiles(ids),
    onMutate: async (ids) => {
      await queryClient.cancelQueries(queries.profiles)
      const before = queryClient.getQueryData(queries.profiles.queryKey)
      queryClient.setQueryData(queries.profiles.queryKey, (current) =>
        ids.flatMap((id) => current?.find((p) => p.id === id) ?? []),
      )
      return before
    },
    onError: (err, _ids, before) => {
      queryClient.setQueryData(queries.profiles.queryKey, before)
      toast.error(errorMessage(err))
    },
    onSettled: () => void queryClient.invalidateQueries(queries.profiles),
  })

  const duplicate = useMutation({
    mutationFn: async (p: ProfileInfo) => {
      // The copy starts from the saved draft.
      await saveLoaded(p.id)
      const name = uniqueName(
        `${p.name.slice(0, 55)} 副本`,
        list.map((x) => x.name),
      )
      return api.createProfile(name, { case: 'copyFrom', value: p.id })
    },
    onSuccess: (created) => {
      void queryClient.invalidateQueries(queries.profiles)
      toast.success(`已创建副本「${created.name}」`, {
        description: '副本仅包含草稿，不含历史版本和设备订阅链接。',
        action: { label: '打开', onClick: () => navigate(`/p/${created.id}`) },
      })
    },
    onError: (err) => toast.error(errorMessage(err)),
  })

  const [sharing, setSharing] = useState<{ name: string; text: string } | null>(null)
  const share = useMutation({
    mutationFn: async (p: ProfileInfo) => {
      // What is shared is the saved draft.
      await saveLoaded(p.id)
      return api.profile(p.id)
    },
    onSuccess: (p) => setSharing({ name: p.name, text: p.draft }),
    onError: (err) => toast.error(errorMessage(err)),
  })

  if (profiles.isPending)
    return (
      <Card>
        <Loading className="py-8" />
      </Card>
    )
  if (profiles.isError)
    return (
      <Card>
        <Empty title="无法加载配置列表">{errorMessage(profiles.error)}</Empty>
      </Card>
    )

  const ids = list.map((p) => p.id)
  return (
    <>
      <Card className="overflow-hidden">
        {list.length === 0 ? (
          <Empty
            title="暂无配置"
            action={
              <Button size="sm" onClick={() => navigate('/new')}>
                <PlusIcon />
                新建配置
              </Button>
            }
          />
        ) : (
          <SortableList ids={ids} onMove={(from, to) => reorder.mutate(arrayMove(ids, from, to))}>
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
          </SortableList>
        )}
      </Card>
      <Dialog open={deleting !== null} onOpenChange={(open) => !open && setDeleting(null)}>
        {deleting && <DeleteProfile profile={deleting} onClose={() => setDeleting(null)} />}
      </Dialog>
      {sharing && (
        <ShareDialog name={sharing.name} text={sharing.text} onClose={() => setSharing(null)} />
      )}
    </>
  )
}
