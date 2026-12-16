import { Badge } from '@/components/ui/misc'

import { useTargets } from './targets'

/** Input formats never imply that an output adapter is available. */
export function OutputLabel({
  input,
  onlySingle = false,
}: {
  input?: string
  onlySingle?: boolean
}) {
  const { data } = useTargets()
  const target = data?.[0]
  if (!target || (onlySingle && data?.length !== 1)) return null
  return (
    <>
      {input && input !== target.name && (
        <>
          <Badge variant="outline" aria-label={'输入格式 · ' + input}>
            {input}
          </Badge>
          <span aria-hidden="true" className="text-muted-foreground">
            →
          </span>
        </>
      )}
      <Badge variant="outline" className="font-normal" aria-label={'输出格式 · ' + target.name}>
        {target.name}
      </Badge>
    </>
  )
}

export function NativeSetting({ path }: { path: string }) {
  const { data } = useTargets()
  const owners = data?.filter((t) => t.nativeSettings?.includes(path))
  if (!owners?.length) return null
  return (
    <>
      {owners.map((t) => (
        <Badge
          key={t.id}
          title={t.name + ' 专属参数 · ' + path}
          aria-label={t.name + ' 专属参数'}
          className="bg-brand/8 text-[11px] font-medium"
        >
          {t.name}
        </Badge>
      ))}
    </>
  )
}
