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

const nameOf = ({ client }: BrowserSession) => clientLabel(client, '未知浏览器')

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
    mutationFn: async (ended: BrowserSession | null) => {
      if (ended) await api.revokeSession(ended.id)
      else await api.revokeOtherSessions()
    },
    onSuccess: (_, ended) => {
      queryClient.setQueryData<BrowserSession[]>(sessionKey, (current) =>
        current?.filter((s) => (ended ? s.id !== ended.id : s.current)),
      )
      toast.success(`${ended ? `“${nameOf(ended)}”` : '其他浏览器'}已退出登录`)
    },
    onError: complain,
    onSettled: () => void queryClient.invalidateQueries({ queryKey: sessionKey }),
  })

  const revokeOthers = async () => {
    const ok = await confirm({
      title: '退出其他浏览器？',
      description: '其他浏览器需要重新登录。',
      confirm: '退出其他浏览器',
      destructive: true,
    })
    if (ok) revoke.mutate(null)
  }

  return (
    <section className="grid gap-3">
      <SectionHeader
        title="已登录的浏览器"
        description="7 天未使用或登录满 30 天后自动退出"
        actions={
          list.some((s) => !s.current) && (
            <Button
              variant="outline"
              size="sm"
              disabled={revoke.isPending}
              onClick={() => void revokeOthers()}
            >
              退出其他浏览器
            </Button>
          )
        }
      />
      {!sessions.data ? (
        <Awaiting of={sessions} className="py-6" />
      ) : (
        <Items>
          {list.map((s) => {
            const name = nameOf(s)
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
                    ]}
                  />
                }
                actions={
                  !s.current && (
                    <Button
                      variant="ghost"
                      size="sm"
                      aria-label={`退出“${name}”`}
                      disabled={revoke.isPending}
                      onClick={() => revoke.mutate(s)}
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
