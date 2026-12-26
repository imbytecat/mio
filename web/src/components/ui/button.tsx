import { LoaderCircleIcon } from 'lucide-react'
import { Slot } from 'radix-ui'
import type { ComponentProps } from 'react'

import { cn } from '@/lib/utils'

const base =
  'inline-flex shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-md text-sm font-medium transition-[color,background-color,border-color,box-shadow] outline-none select-none focus-visible:ring-[3px] focus-visible:ring-ring/30 disabled:pointer-events-none disabled:opacity-50 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*="size-"])]:size-4'

const variants = {
  default:
    'bg-primary text-primary-foreground shadow-button hover:bg-primary/88 disabled:bg-muted disabled:text-muted-foreground disabled:opacity-100 disabled:shadow-[inset_0_0_0_1px_var(--border)]',
  destructive: 'bg-destructive text-white shadow-button hover:bg-destructive/90',
  outline:
    'border border-input/80 bg-card shadow-xs hover:bg-accent hover:text-accent-foreground dark:border-input',
  ghost: 'hover:bg-accent hover:text-accent-foreground',
}

const sizes = {
  default: 'h-9 px-3.5',
  sm: 'h-8 px-2.5 text-[13px]',
  xs: 'h-6 gap-1 rounded px-1.5 text-xs [&_svg:not([class*="size-"])]:size-3.5',
  'icon-sm': 'size-8',
  'icon-xs': 'size-6 rounded [&_svg:not([class*="size-"])]:size-3.5',
}

export function Button({
  className,
  variant = 'default',
  size = 'default',
  asChild = false,
  type = 'button',
  pending = false,
  disabled = false,
  children,
  ...props
}: ComponentProps<'button'> & {
  variant?: keyof typeof variants
  size?: keyof typeof sizes
  asChild?: boolean
  /** What it started is underway: it says so in the place of its icon, and waits. */
  pending?: boolean
}) {
  const look = cn(base, variants[variant], sizes[size], className)
  if (asChild)
    return (
      <Slot.Root className={look} {...props}>
        {children}
      </Slot.Root>
    )
  return (
    <button
      type={type}
      className={cn(look, pending && '[&>svg~svg]:hidden')}
      disabled={disabled || pending}
      {...props}
    >
      {pending && <LoaderCircleIcon className="animate-spin" />}
      {children}
    </button>
  )
}
