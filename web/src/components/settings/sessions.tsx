import { useMutation, useQuery } from '@tanstack/react-query'
import { BotIcon, GlobeIcon, LaptopIcon, SmartphoneIcon, TabletIcon } from 'lucide-react'
import { toast } from 'sonner'

import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import { Facts, Item, Items } from '@/components/ui/item'
import { Badge, SectionHeader } from '@/components/ui/misc'
import { api } from '@/lib/api'
import { clientLabel } from '@/lib/client'
import { complain } from '@/lib/complain'
import { queryClient } from '@/lib/query'
import type { BrowserSession } from '@/lib/types'
import { formatTime, timeAgo } from '@/lib/utils'

const ICONS = {
  desktop: LaptopIcon,
  mobile: SmartphoneIcon,
  tablet: TabletIcon,
  bot: BotIcon,
  unknown: GlobeIcon,
}

const sessionKey = ['sessions'] as const

export function Sessions() {
  const sessions = useQuery({
    queryKey: sessionKey,
    queryFn: api.sessions,
    staleTime: 0,
    gcTime: 0,
  })
  const list = sessions.data ?? []

  /** Ends one session, or for null all but this one. */
  const revoke = useMutation({
    mutationFn: async (id: string | null) => {
      if (id === null) return (await api.revokeOtherSessions()).revoked
      await api.revokeSession(id)
      return 1
    },
    onSuccess: (count, id) => {
      queryClient.setQueryData<BrowserSession[]>(sessionKey, (current) =>
        current?.filter((s) => (id === null ? s.current : s.id !== id)),
      )
      toast.success(count ? `已退出 ${count} 个会话` : '没有其他登录会话')
    },
    onError: complain,
    onSettled: () => void queryClient.invalidateQueries({ queryKey: sessionKey }),
  })

  const revokeOthers = async () => {
    const ok = await confirm({
      title: '退出所有其他会话？',
      description: '其他浏览器需要重新登录。当前会话和设备不受影响。',
      confirm: '退出其他会话',
      destructive: true,
    })
    if (ok) revoke.mutate(null)
  }

  return (
    <section className="grid gap-3">
      <SectionHeader
        title="登录会话"
        description="7 天未使用或登录满 30 天后自动退出。"
        actions={
          list.some((s) => !s.current) && (
            <Button
              variant="outline"
              size="sm"
              disabled={revoke.isPending}
              onClick={() => void revokeOthers()}
            >
              退出其他会话
            </Button>
          )
        }
      />
      {!sessions.data ? (
        <Awaiting of={sessions} className="py-6" />
      ) : (
        <Items>
          {list.map((s) => {
            const name = clientLabel(s.client, '未知浏览器')
            return (
              <Item
                key={s.id}
                icon={ICONS[s.client.type]}
                name={name}
                marks={s.current && <Badge variant="secondary">当前浏览器</Badge>}
                detail={
                  <Facts
                    of={[
                      `${formatTime(s.created)} 登录`,
                      !s.current && s.lastActive > 0 && `${timeAgo(s.lastActive)}使用`,
                      `${formatTime(s.expires)} 前有效`,
                    ]}
                  />
                }
                actions={
                  !s.current && (
                    <Button
                      variant="ghost"
                      size="sm"
                      aria-label={`退出「${name}」的会话`}
                      disabled={revoke.isPending}
                      onClick={() => revoke.mutate(s.id)}
                    >
                      退出
                    </Button>
                  )
                }
              />
            )
          })}
        </Items>
      )}
    </section>
  )
}
