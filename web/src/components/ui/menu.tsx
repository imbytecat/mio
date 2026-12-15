import { CheckIcon, ChevronDownIcon, ChevronRightIcon } from 'lucide-react'
import {
  DropdownMenu as DM,
  Popover as P,
  Select as S,
  Switch as SW,
  Tabs as T,
  ToggleGroup as TG,
  Tooltip as TT,
} from 'radix-ui'
import type { ComponentProps, ReactNode } from 'react'

import { cn } from '@/lib/utils'

const floating =
  'z-50 rounded-lg bg-popover text-popover-foreground shadow-popover outline-none data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95 data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95 data-[side=bottom]:slide-in-from-top-1 data-[side=top]:slide-in-from-bottom-1'

// Popover ---------------------------------------------------------------------

export const Popover = P.Root
export const PopoverTrigger = P.Trigger
export const PopoverAnchor = P.Anchor
export const PopoverClose = P.Close

export function PopoverContent({
  className,
  align = 'start',
  sideOffset = 6,
  ...props
}: ComponentProps<typeof P.Content>) {
  return (
    <P.Portal>
      <P.Content
        align={align}
        sideOffset={sideOffset}
        className={cn(floating, 'w-72 p-3', className)}
        {...props}
      />
    </P.Portal>
  )
}

// Tooltip ---------------------------------------------------------------------

export const TooltipProvider = TT.Provider

export function Tooltip({
  content,
  children,
  side = 'top',
  shortcut,
}: {
  content: ReactNode
  children: ReactNode
  side?: 'top' | 'bottom' | 'left' | 'right'
  shortcut?: string
}) {
  if (!content) return <>{children}</>
  return (
    <TT.Root>
      <TT.Trigger asChild>{children}</TT.Trigger>
      <TT.Portal>
        <TT.Content
          side={side}
          sideOffset={6}
          className="z-50 flex max-w-xs items-center gap-2 rounded-md bg-foreground px-2 py-1 text-xs leading-relaxed text-background shadow-popover data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=delayed-open]:animate-in data-[state=delayed-open]:fade-in-0"
        >
          {content}
          {shortcut && <span className="text-background/60">{shortcut}</span>}
        </TT.Content>
      </TT.Portal>
    </TT.Root>
  )
}

// Dropdown menu ---------------------------------------------------------------

export const DropdownMenu = DM.Root
export const DropdownMenuTrigger = DM.Trigger
export const DropdownMenuSub = DM.Sub

export function DropdownMenuContent({
  className,
  align = 'end',
  sideOffset = 4,
  ...props
}: ComponentProps<typeof DM.Content>) {
  return (
    <DM.Portal>
      <DM.Content
        align={align}
        sideOffset={sideOffset}
        className={cn(floating, 'min-w-40 p-1', className)}
        {...props}
      />
    </DM.Portal>
  )
}

const menuItem =
  'relative flex cursor-default items-center gap-2 rounded-md px-2 py-1.5 text-sm outline-none select-none data-[disabled]:pointer-events-none data-[disabled]:opacity-50 data-[highlighted]:bg-accent data-[highlighted]:text-accent-foreground [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground'

export function DropdownMenuItem({
  className,
  destructive,
  ...props
}: ComponentProps<typeof DM.Item> & { destructive?: boolean }) {
  return (
    <DM.Item
      className={cn(
        menuItem,
        destructive &&
          'text-destructive data-[highlighted]:bg-destructive/10 data-[highlighted]:text-destructive [&_svg]:!text-destructive',
        className,
      )}
      {...props}
    />
  )
}

export function DropdownMenuCheckboxItem({
  className,
  children,
  ...props
}: ComponentProps<typeof DM.CheckboxItem>) {
  return (
    <DM.CheckboxItem className={cn(menuItem, 'pl-7', className)} {...props}>
      <DM.ItemIndicator className="absolute left-2 flex items-center">
        <CheckIcon />
      </DM.ItemIndicator>
      {children}
    </DM.CheckboxItem>
  )
}

export function DropdownMenuSubTrigger({
  className,
  children,
  ...props
}: ComponentProps<typeof DM.SubTrigger>) {
  return (
    <DM.SubTrigger className={cn(menuItem, 'data-[state=open]:bg-accent', className)} {...props}>
      {children}
      <ChevronRightIcon className="ml-auto" />
    </DM.SubTrigger>
  )
}

export function DropdownMenuSubContent({
  className,
  ...props
}: ComponentProps<typeof DM.SubContent>) {
  return (
    <DM.Portal>
      <DM.SubContent
        className={cn(floating, 'max-h-80 min-w-40 overflow-y-auto p-1', className)}
        {...props}
      />
    </DM.Portal>
  )
}

export function DropdownMenuLabel({ className, ...props }: ComponentProps<typeof DM.Label>) {
  return (
    <DM.Label
      className={cn('px-2 py-1.5 text-xs font-medium text-muted-foreground', className)}
      {...props}
    />
  )
}

export function DropdownMenuSeparator({
  className,
  ...props
}: ComponentProps<typeof DM.Separator>) {
  return <DM.Separator className={cn('-mx-1 my-1 h-px bg-border', className)} {...props} />
}

export function MenuShortcut({ children }: { children: ReactNode }) {
  return (
    <span className="ml-auto pl-4 text-xs tracking-wide text-muted-foreground">{children}</span>
  )
}

// Select ----------------------------------------------------------------------

export interface Option<V extends string = string> {
  value: V
  label: ReactNode
  hint?: ReactNode
}

export function Select<V extends string>({
  value,
  onChange,
  options,
  placeholder,
  className,
  disabled,
  size = 'default',
  ...rest
}: {
  value: V | ''
  onChange: (v: V) => void
  options: Option<V>[]
  placeholder?: string
  className?: string
  disabled?: boolean
  size?: 'default' | 'sm'
  id?: string
  'aria-label'?: string
}) {
  return (
    <S.Root
      value={value === '' ? undefined : value}
      onValueChange={(v) => onChange(v as V)}
      disabled={disabled ?? false}
    >
      <S.Trigger
        className={cn(
          'flex w-full items-center justify-between gap-2 rounded-md border border-input bg-card px-2.5 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/25 disabled:opacity-50 data-[placeholder]:text-muted-foreground [&>span]:truncate',
          size === 'sm' ? 'h-8' : 'h-9',
          className,
        )}
        {...rest}
      >
        <S.Value placeholder={placeholder} />
        <S.Icon asChild>
          <ChevronDownIcon className="size-4 shrink-0 opacity-50" />
        </S.Icon>
      </S.Trigger>
      <S.Portal>
        <S.Content
          position="popper"
          sideOffset={4}
          className={cn(
            floating,
            'max-h-80 min-w-[var(--radix-select-trigger-width)] overflow-hidden',
          )}
        >
          <S.Viewport className="p-1">
            {options.map((o) => (
              <S.Item key={o.value} value={o.value} className={cn(menuItem, 'pr-8')}>
                <div className="grid">
                  <S.ItemText>{o.label}</S.ItemText>
                  {o.hint && <span className="text-xs text-muted-foreground">{o.hint}</span>}
                </div>
                <S.ItemIndicator className="absolute right-2 flex items-center">
                  <CheckIcon className="!text-primary" />
                </S.ItemIndicator>
              </S.Item>
            ))}
          </S.Viewport>
        </S.Content>
      </S.Portal>
    </S.Root>
  )
}

// Switch ----------------------------------------------------------------------

export function Switch({ className, ...props }: ComponentProps<typeof SW.Root>) {
  return (
    <SW.Root
      className={cn(
        'peer inline-flex h-5 w-9 shrink-0 items-center rounded-full border border-transparent shadow-xs transition-colors outline-none focus-visible:ring-[3px] focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50 data-[state=checked]:bg-primary data-[state=unchecked]:bg-input',
        className,
      )}
      {...props}
    >
      <SW.Thumb className="pointer-events-none block size-4 rounded-full bg-white shadow-sm data-[state=checked]:bg-primary-foreground ring-0 transition-transform data-[state=checked]:translate-x-4 data-[state=unchecked]:translate-x-0.5" />
    </SW.Root>
  )
}

// Tabs ------------------------------------------------------------------------

export const Tabs = T.Root
export const TabsContent = T.Content

export function TabsList({ className, ...props }: ComponentProps<typeof T.List>) {
  return (
    <T.List
      className={cn(
        'inline-flex h-9 items-center gap-1 rounded-lg bg-muted p-1 text-muted-foreground',
        className,
      )}
      {...props}
    />
  )
}

export function TabsTrigger({ className, ...props }: ComponentProps<typeof T.Trigger>) {
  return (
    <T.Trigger
      className={cn(
        'inline-flex h-7 items-center justify-center gap-1.5 rounded-md px-3 text-[13px] font-medium whitespace-nowrap transition outline-none focus-visible:ring-2 focus-visible:ring-ring/40 data-[state=active]:bg-card data-[state=active]:text-foreground data-[state=active]:shadow-sm [&_svg]:size-3.5',
        className,
      )}
      {...props}
    />
  )
}

// Segmented control -----------------------------------------------------------

export function Segmented<V extends string>({
  value,
  onChange,
  options,
  className,
  size = 'default',
  disabled = false,
}: {
  value: V
  onChange: (v: V) => void
  options: Option<V>[]
  className?: string
  size?: 'default' | 'sm'
  disabled?: boolean
}) {
  return (
    <TG.Root
      type="single"
      value={value}
      disabled={disabled}
      onValueChange={(v) => v && onChange(v as V)}
      className={cn('inline-flex items-center gap-0.5 rounded-lg bg-muted p-0.5', className)}
    >
      {options.map((o) => (
        <TG.Item
          key={o.value}
          value={o.value}
          className={cn(
            'inline-flex items-center justify-center gap-1.5 rounded-md px-2.5 font-medium whitespace-nowrap text-muted-foreground transition outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40 disabled:pointer-events-none disabled:opacity-60 data-[state=on]:bg-card data-[state=on]:text-foreground data-[state=on]:shadow-sm [&_svg]:size-3.5',
            size === 'sm' ? 'h-6 text-xs' : 'h-7 text-[13px]',
          )}
        >
          {o.label}
        </TG.Item>
      ))}
    </TG.Root>
  )
}
