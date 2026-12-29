import { cn, initial } from '@/lib/utils'

/** A profile's initial, on a filled ground for the profile being edited. */
export function ProfileBadge({
  name,
  active,
  className,
}: {
  name: string
  active: boolean
  className?: string
}) {
  return (
    <span
      className={cn(
        'flex size-6 shrink-0 items-center justify-center rounded-md text-[11px] font-semibold',
        active ? 'bg-primary text-primary-foreground' : 'bg-muted text-muted-foreground',
        className,
      )}
    >
      {initial(name) || '·'}
    </span>
  )
}
