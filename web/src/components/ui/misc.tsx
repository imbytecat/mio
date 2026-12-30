import { ExternalLinkIcon, LoaderCircleIcon } from 'lucide-react'
import type { ComponentProps, ReactNode } from 'react'

import { cn, formatCount } from '@/lib/utils'

const badges = {
  default: 'bg-brand/10 text-brand',
  secondary: 'bg-secondary text-secondary-foreground ring-1 ring-border/60 ring-inset',
  outline: 'text-muted-foreground ring-1 ring-border ring-inset',
  destructive: 'tone tone-red',
  warning: 'tone tone-amber',
  success: 'tone tone-green',
}

export function Badge({
  className,
  variant = 'default',
  ...props
}: ComponentProps<'span'> & { variant?: keyof typeof badges }) {
  return (
    <span
      className={cn(
        'inline-flex shrink-0 items-center gap-1 rounded-md px-1.5 py-px text-xs font-medium whitespace-nowrap [&_svg]:size-3',
        badges[variant],
        className,
      )}
      {...props}
    />
  )
}

export function Card({ className, ...props }: ComponentProps<'div'>) {
  return (
    <div
      className={cn('rounded-xl border bg-card text-card-foreground shadow-xs', className)}
      {...props}
    />
  )
}

/** On what is switched off, and says where when that is not here. */
export const Off = ({ children = '已停用' }: { children?: string }) => (
  <Badge variant="outline">{children}</Badge>
)

export type Tone = 'green' | 'amber' | 'red' | 'gray' | 'blue'

/** How something is doing, at a glance. */
export function Dot({
  tone,
  label,
  busy = false,
  className,
}: {
  tone: Tone
  /** What it means, unless that is said beside it. */
  label?: string
  /** Something is underway. */
  busy?: boolean
  className?: string
}) {
  return (
    <span
      {...(label && { role: 'img', 'aria-label': label, title: label })}
      className={cn(
        'tone-dot size-1.5 shrink-0 rounded-full',
        `tone-${tone}`,
        busy && 'animate-pulse',
        className,
      )}
    />
  )
}

/** A faint brand glow behind full-page screens (sign-in, first run). */
export function Glow() {
  return (
    <div
      aria-hidden
      className="pointer-events-none absolute inset-0 -z-10 bg-[radial-gradient(56rem_28rem_at_50%_-6rem,color-mix(in_oklch,var(--brand)_9%,transparent),transparent)]"
    />
  )
}

export function Spinner({ className }: { className?: string }) {
  return <LoaderCircleIcon className={cn('size-4 animate-spin text-muted-foreground', className)} />
}

/** Holds the place of what is still being loaded. */
export function Loading({ className }: { className?: string }) {
  return (
    <div className={cn('flex items-center justify-center py-12', className)}>
      <Spinner />
    </div>
  )
}

/** What a section is about, with what can be done with all of it. */
export function SectionHeader({
  title,
  count,
  description,
  actions,
}: {
  title: string
  count?: ReactNode
  description?: string | undefined
  actions?: ReactNode
}) {
  return (
    <div className="grid grid-cols-1 gap-1">
      <div className="flex min-h-8 flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <h2 className="flex min-w-0 items-baseline gap-2 text-[15px] font-semibold tracking-tight">
          {title}
          {count !== undefined && (
            <span className="text-sm font-normal text-muted-foreground tabular-nums">
              {typeof count === 'number' ? formatCount(count) : count}
            </span>
          )}
        </h2>
        {actions && <div className="flex max-w-full items-center gap-2">{actions}</div>}
      </div>
      {description && (
        <p className="max-w-2xl text-[13px] leading-relaxed text-muted-foreground">{description}</p>
      )}
    </div>
  )
}

export function Empty({
  icon,
  title,
  children,
  action,
  className,
}: {
  icon?: ReactNode
  title: ReactNode
  children?: ReactNode
  action?: ReactNode
  className?: string
}) {
  return (
    <div
      className={cn(
        'flex flex-col items-center justify-center gap-2 px-6 py-12 text-center',
        className,
      )}
    >
      {icon && (
        <div className="mb-2 rounded-xl border bg-card p-3 text-muted-foreground shadow-xs [&_svg]:size-5">
          {icon}
        </div>
      )}
      <p className="text-sm font-medium">{title}</p>
      {children && (
        <div className="max-w-sm text-sm leading-relaxed text-balance text-muted-foreground">
          {children}
        </div>
      )}
      {action && <div className="mt-2">{action}</div>}
    </div>
  )
}

export function Mono({ className, ...props }: ComponentProps<'span'>) {
  return <span className={cn('font-mono text-[12.5px]', className)} {...props} />
}

/** Leads to what there is to read about something elsewhere. */
export function DocsLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a
      href={href}
      target="_blank"
      rel="noreferrer"
      className="inline-flex shrink-0 items-center gap-0.5 text-xs text-muted-foreground underline decoration-border underline-offset-4 hover:text-foreground hover:decoration-foreground"
    >
      {children}
      <ExternalLinkIcon className="size-3" />
    </a>
  )
}

/** A horizontal meter for traffic and similar ratios. */
export function Meter({ value, className }: { value: number; className?: string }) {
  const pct = Math.max(0, Math.min(1, value))
  return (
    <div className={cn('h-1.5 w-full overflow-hidden rounded-full bg-muted', className)}>
      <div
        className={cn(
          'h-full rounded-full',
          pct > 0.9 ? 'bg-destructive' : pct > 0.75 ? 'bg-warning' : 'bg-brand',
        )}
        style={{ width: `${pct * 100}%` }}
      />
    </div>
  )
}
