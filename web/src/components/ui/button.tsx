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
  ...props
}: ComponentProps<'button'> & {
  variant?: keyof typeof variants
  size?: keyof typeof sizes
  asChild?: boolean
}) {
  const Comp = asChild ? Slot.Root : 'button'
  return (
    <Comp
      type={asChild ? undefined : type}
      className={cn(base, variants[variant], sizes[size], className)}
      {...props}
    />
  )
}
