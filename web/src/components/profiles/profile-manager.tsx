import { arrayMove } from '@dnd-kit/sortable'
import { useMutation, useQuery } from '@tanstack/react-query'
import {
  CopyPlusIcon,
  LayersIcon,
  PencilIcon,
  PlusIcon,
  Share2Icon,
  Trash2Icon,
} from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'

import { ProblemCount, useProblems } from '@/components/problems'
import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import {
  Cancel,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogFor,
  DialogHeader,
  DialogTitle,
  useHold,
} from '@/components/ui/dialog'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Facts, Item, Items } from '@/components/ui/item'
import { DropdownMenuItem, DropdownMenuSeparator, MoreMenu } from '@/components/ui/menu'
import { Badge, Card, Empty, SectionHeader } from '@/components/ui/misc'
import { DRAGGED, Grip, SortableList, useRow } from '@/components/ui/sortable'
import { api } from '@/lib/api'
import { complain } from '@/lib/complain'
import { queries, queryClient } from '@/lib/query'
import type { ProfileInfo } from '@/lib/types'
import { timeAgo, copyName } from '@/lib/utils'
import { flush, forgetProfile, renameLoaded, useEditor } from '@/store/editor'

import { NameEditor } from './name-editor'
import { ShareDialog } from './share-dialog'

function Row({
  profile,
  taken,
  loaded,
  onDuplicate,
  onShare,
  onDelete,
}: {
  profile: ProfileInfo
  /** The names of the others. */
  taken: string[]
  loaded: boolean
  onDuplicate: () => void
  onShare: () => void
  onDelete: () => void
}) {
  const [editing, setEditing] = useState(false)
  const problems = useProblems(profile.id)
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
    onError: complain,
  })

  return (
    <Item
      {...row}
      className={dragging ? DRAGGED : ''}
      lead={<Grip grip={grip} label={`调整「${profile.name}」的顺序`} />}
      name={
        editing ? (
          <NameEditor
            initial={profile.name}
            taken={taken}
            onCancel={() => setEditing(false)}
            onSave={(name) => {
              setEditing(false)
              rename.mutate(name)
            }}
          />
        ) : (
          profile.name
        )
      }
      marks={loaded && <Badge variant="secondary">当前</Badge>}
      detail={
        <Facts
          of={[
            profile.published ? `第 ${profile.published.number} 版` : '未发布',
            problems?.length ? <ProblemCount problems={problems} /> : null,
            profile.published && profile.dirty && '有未发布的修改',
            `${profile.devices} 台设备`,
            `${timeAgo(profile.updated)}修改`,
          ]}
        />
      }
      onOpen={editing ? undefined : () => navigate(`/p/${profile.id}`)}
      actions={
        <MoreMenu label={`管理「${profile.name}」`}>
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
      }
    />
  )
}

/** A name as the browser shows it, and so as it gets typed. */
const shown = (name: string) => name.trim().replace(/\s+/g, ' ')

/** Deletes a profile once its name is typed. */
function DeleteProfile({ profile, onClose }: { profile: ProfileInfo; onClose: () => void }) {
  const [typed, setTyped] = useState('')
  const confirmed = shown(typed) === shown(profile.name)
  const remove = useMutation({
    mutationFn: async () => {
      // Settle any pending autosave first so it can't race the delete.
      if (useEditor.getState().profileId === profile.id) await flush()
      await api.deleteProfile(profile.id)
    },
    onSuccess: () => {
      forgetProfile(profile.id)
      for (const key of ['profile', 'devices', 'versions', 'version'])
        queryClient.removeQueries({ queryKey: [key, profile.id] })
      toast.success(`已删除「${profile.name}」`)
    },
    onError: complain,
  })
  useHold(remove.isPending)
  return (
    <DialogContent>
      <DialogHeader>
        <DialogTitle>删除「{profile.name}」？</DialogTitle>
        <DialogDescription>
          {profile.devices > 0
            ? `草稿、历史版本和 ${profile.devices} 台设备会一起永久删除，这些设备无法继续更新配置。`
            : '草稿和历史版本会一起永久删除。'}
          仅授权给此配置的 MCP 密钥会被撤销。
        </DialogDescription>
      </DialogHeader>
      <form
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (confirmed) remove.mutate(undefined, { onSuccess: onClose })
        }}
      >
        <Field
          label={
            <span className="leading-relaxed font-normal">
              输入配置名称 <span className="font-medium select-text">{profile.name}</span> 确认删除
            </span>
          }
        >
          <Input value={typed} onChange={(e) => setTyped(e.target.value)} autoFocus />
        </Field>
        <DialogFooter>
          <Cancel />
          <Button
            type="submit"
            variant="destructive"
            pending={remove.isPending}
            disabled={!confirmed}
          >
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
      complain(err)
    },
    onSettled: () => void queryClient.invalidateQueries(queries.profiles),
  })

  const duplicate = useMutation({
    mutationFn: async (p: ProfileInfo) => {
      // The copy starts from the saved draft.
      await saveLoaded(p.id)
      const name = copyName(
        p.name,
        list.map((x) => x.name),
      )
      return api.createProfile(name, { case: 'copyFrom', value: p.id })
    },
    onSuccess: (created) => {
      void queryClient.invalidateQueries(queries.profiles)
      toast.success(`已创建副本「${created.name}」`, {
        description: '副本仅包含草稿，不含历史版本和设备。',
        action: { label: '打开', onClick: () => navigate(`/p/${created.id}`) },
      })
    },
    onError: complain,
  })

  const [sharing, setSharing] = useState<{ name: string; text: string } | null>(null)
  const share = useMutation({
    mutationFn: async (p: ProfileInfo) => {
      // What is shared is the saved draft.
      await saveLoaded(p.id)
      return api.profile(p.id)
    },
    onSuccess: (p) => setSharing({ name: p.name, text: p.draft }),
    onError: complain,
  })

  if (!profiles.data) return <Awaiting of={profiles} className="py-16" />

  const ids = list.map((p) => p.id)
  const add = (
    <Button size="sm" onClick={() => navigate('/new')}>
      <PlusIcon />
      新建配置
    </Button>
  )
  return (
    <>
      {list.length === 0 ? (
        <Card>
          <Empty icon={<LayersIcon />} title="暂无配置" action={add} />
        </Card>
      ) : (
        <section className="grid grid-cols-1 gap-3">
          <SectionHeader
            title="配置"
            count={list.length}
            description="拖动可以调整配置菜单中的顺序。"
            actions={add}
          />
          <SortableList ids={ids} onMove={(from, to) => reorder.mutate(arrayMove(ids, from, to))}>
            <Items>
              {list.map((p) => (
                <Row
                  key={p.id}
                  profile={p}
                  taken={list.filter((x) => x !== p).map((x) => x.name)}
                  loaded={p.id === loaded}
                  onDuplicate={() => duplicate.mutate(p)}
                  onShare={() => share.mutate(p)}
                  onDelete={() => setDeleting(p)}
                />
              ))}
            </Items>
          </SortableList>
        </section>
      )}
      <DialogFor value={deleting} onClose={() => setDeleting(null)}>
        {(profile) => <DeleteProfile profile={profile} onClose={() => setDeleting(null)} />}
      </DialogFor>
      <DialogFor value={sharing} onClose={() => setSharing(null)}>
        {({ name, text }) => <ShareDialog name={name} text={text} />}
      </DialogFor>
    </>
  )
}
