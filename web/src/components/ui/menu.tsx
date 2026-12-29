import {
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  MoreHorizontalIcon,
  PowerIcon,
  PowerOffIcon,
} from 'lucide-react'
import {
  DropdownMenu as DM,
  Popover as P,
  Select as S,
  Switch as SW,
  ToggleGroup as TG,
  Tooltip as TT,
} from 'radix-ui'
import type { ComponentProps, ReactNode } from 'react'

import { cn } from '@/lib/utils'

import { Button } from './button'
import { FieldContext, useField } from './field'
import { fieldLook } from './input'

const floating =
  'z-50 rounded-lg bg-popover text-popover-foreground shadow-popover outline-none data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95 data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95 data-[side=bottom]:slide-in-from-top-1 data-[side=top]:slide-in-from-bottom-1'

// Popover ---------------------------------------------------------------------

export const Popover = P.Root
export const PopoverTrigger = P.Trigger

export function PopoverContent({
  className,
  align = 'start',
  sideOffset = 6,
  children,
  ...props
}: ComponentProps<typeof P.Content>) {
  return (
    <P.Portal>
      <P.Content
        align={align}
        sideOffset={sideOffset}
        collisionPadding={8}
        className={cn(floating, 'w-72 p-3', className)}
        {...props}
      >
        {/* A field the popover opens from is not one of its own. */}
        <FieldContext value={null}>{children}</FieldContext>
      </P.Content>
    </P.Portal>
  )
}

// Tooltip ---------------------------------------------------------------------

export const TooltipProvider = TT.Provider

export function Tooltip({
  content,
  children,
  shortcut,
}: {
  content: ReactNode
  children: ReactNode
  shortcut?: string
}) {
  if (!content) return <>{children}</>
  return (
    <TT.Root>
      <TT.Trigger asChild>{children}</TT.Trigger>
      <TT.Portal>
        <TT.Content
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

/** Not modal: a modal menu takes the focus back from what an item opens. */
export function DropdownMenu(props: ComponentProps<typeof DM.Root>) {
  return <DM.Root modal={false} {...props} />
}

export const DropdownMenuTrigger = DM.Trigger

/** The focus goes back to the button, unless what an item opened has it by now. */
export function DropdownMenuContent({
  className,
  align = 'end',
  sideOffset = 4,
  onCloseAutoFocus,
  ...props
}: ComponentProps<typeof DM.Content>) {
  return (
    <DM.Portal>
      <DM.Content
        align={align}
        sideOffset={sideOffset}
        collisionPadding={8}
        onCloseAutoFocus={(e) => {
          if (document.activeElement === document.body) onCloseAutoFocus?.(e)
          else e.preventDefault()
        }}
        className={cn(floating, 'min-w-40 p-1', className)}
        {...props}
      />
    </DM.Portal>
  )
}

/** What else can be done with something. */
export function MoreMenu({
  label = '更多操作',
  size = 'icon-sm',
  children,
}: {
  label?: string
  size?: 'icon-sm' | 'icon-xs'
  children: ReactNode
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size={size} aria-label={label}>
          <MoreHorizontalIcon />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent>{children}</DropdownMenuContent>
    </DropdownMenu>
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

/** Switches something off, or on again. */
export function SwitchItem({
  off,
  onSwitch,
  children,
  ...props
}: Omit<ComponentProps<typeof DM.Item>, 'onSelect'> & {
  off: boolean
  onSwitch: (off: boolean) => void
  /** What it is, and the key that does the same. */
  children?: ReactNode
}) {
  return (
    <DropdownMenuItem onSelect={() => onSwitch(!off)} {...props}>
      {off ? <PowerIcon /> : <PowerOffIcon />}
      {off ? '启用' : '停用'}
      {children}
    </DropdownMenuItem>
  )
}

export const DropdownMenuSub = DM.Sub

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
        sideOffset={2}
        collisionPadding={8}
        className={cn(
          floating,
          'max-h-(--radix-dropdown-menu-content-available-height) max-w-64 min-w-40 overflow-y-auto p-1',
          className,
        )}
        {...props}
      />
    </DM.Portal>
  )
}

export const DropdownMenuRadioGroup = DM.RadioGroup

/** An item of a radio group; it shows its choice itself, there is no check. */
export function DropdownMenuRadioItem({
  className,
  ...props
}: ComponentProps<typeof DM.RadioItem>) {
  return <DM.RadioItem className={cn(menuItem, className)} {...props} />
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

/** The key that does the same, for those who have a keyboard. */
export function MenuShortcut({ children }: { children: ReactNode }) {
  return (
    <span className="ml-auto pl-4 text-xs tracking-wide text-muted-foreground pointer-coarse:hidden">
      {children}
    </span>
  )
}

// Select ----------------------------------------------------------------------

export interface Option<V extends string = string> {
  value: V
  /** What it is called, unless that is its value. */
  label?: string
  /** Shown below the label in a Select. */
  hint?: string
  /** Shown before the label in a Segmented. */
  icon?: ReactNode
  /** Shown behind the label in a Segmented. */
  mark?: ReactNode
}

/** Radix takes '' for no choice at all, so the option '' goes by another name there. */
const EMPTY = '-'
const toRadix = (value: string, options: Option[]) =>
  options.some((o) => o.value === value) ? value || EMPTY : ''
const fromRadix = <V extends string>(value: string) => (value === EMPTY ? '' : value) as V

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
  /** The placeholder is shown for what is none of the options. */
  value: string
  onChange: (v: V) => void
  options: Option<V>[]
  placeholder?: string
  className?: string
  disabled?: boolean
  size?: 'default' | 'sm'
  'aria-label'?: string
}) {
  return (
    <S.Root
      value={toRadix(value, options)}
      onValueChange={(v) => onChange(fromRadix(v))}
      disabled={disabled ?? false}
    >
      <S.Trigger
        {...useField()}
        className={cn(
          fieldLook,
          'flex items-center justify-between gap-2 data-[placeholder]:text-muted-foreground [&>span]:truncate',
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
              <S.Item key={o.value} value={o.value || EMPTY} className={cn(menuItem, 'pr-8')}>
                <div className="grid">
                  <S.ItemText>{o.label ?? o.value}</S.ItemText>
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
      {...useField()}
      className={cn(
        'finger inline-flex h-5 w-9 shrink-0 items-center rounded-full border border-transparent shadow-xs transition-colors outline-none focus-visible:ring-[3px] focus-visible:ring-ring/40 disabled:cursor-not-allowed disabled:opacity-50 data-[state=checked]:bg-primary data-[state=unchecked]:bg-input',
        className,
      )}
      {...props}
    >
      <SW.Thumb className="pointer-events-none block size-4 rounded-full bg-white shadow-sm data-[state=checked]:bg-primary-foreground ring-0 transition-transform data-[state=checked]:translate-x-4 data-[state=unchecked]:translate-x-0.5" />
    </SW.Root>
  )
}

// Segmented control -----------------------------------------------------------

export function Segmented<V extends string>({
  value,
  onChange,
  options,
  className,
  size = 'default',
  full = false,
  ...rest
}: {
  value: string
  onChange: (v: V) => void
  options: Option<V>[]
  /** Unless a field around it says what it is for. */
  'aria-label'?: string
  className?: string
  size?: 'default' | 'sm'
  /** As wide as what it is in, for what the rest of a form depends on. */
  full?: boolean
}) {
  return (
    <TG.Root
      {...rest}
      type="single"
      value={toRadix(value, options)}
      onValueChange={(v) => v && onChange(fromRadix(v))}
      className={cn(
        'inline-flex items-center gap-0.5 rounded-lg bg-muted p-0.5',
        full && 'flex w-full [&>button]:h-8 [&>button]:flex-1',
        className,
      )}
    >
      {options.map((o) => (
        <TG.Item
          key={o.value}
          value={o.value || EMPTY}
          className={cn(
            'inline-flex items-center justify-center gap-1.5 rounded-md px-2.5 font-medium whitespace-nowrap text-muted-foreground transition outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40 disabled:pointer-events-none disabled:opacity-60 data-[state=on]:bg-raised data-[state=on]:text-foreground data-[state=on]:shadow-sm [&_svg]:size-3.5',
            size === 'sm' ? 'h-6 text-xs' : 'h-7 text-[13px]',
          )}
        >
          {o.icon}
          <span>{o.label ?? o.value}</span>
          {o.mark}
        </TG.Item>
      ))}
    </TG.Root>
  )
}
