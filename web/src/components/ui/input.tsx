import { EyeIcon, EyeOffIcon, SearchIcon, XIcon } from 'lucide-react'
import { useState, type ComponentProps, type ReactNode } from 'react'

import { composing } from '@/lib/keys'
import { cn } from '@/lib/utils'

import { Button } from './button'
import { useField } from './field'

/** What a field looks like, and a button that opens a list to pick from. */
export const fieldLook =
  'w-full min-w-0 rounded-md border border-input bg-card px-2.5 text-sm shadow-xs outline-none transition-[color,box-shadow,border-color] placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/25 disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive aria-invalid:ring-destructive/20'

export function Input({ className, type = 'text', ...props }: ComponentProps<'input'>) {
  return (
    <input
      {...useField()}
      type={type}
      spellCheck={false}
      className={cn(fieldLook, 'h-9 py-1', className)}
      {...props}
    />
  )
}

/** A field for a password: hidden, with a button that shows it. */
export function SecretInput({
  label = '',
  className,
  ...props
}: Omit<ComponentProps<'input'>, 'type' | 'autoComplete'> & {
  /** What it is for, which the button says. */
  label?: string
}) {
  const [shown, setShown] = useState(false)
  return (
    <div className="relative">
      <Input
        {...props}
        type={shown ? 'text' : 'password'}
        // Keep password managers from filling it in or saving it.
        autoComplete="new-password"
        data-1p-ignore
        data-lpignore
        className={cn('pr-10', className)}
      />
      <Button
        size="icon-sm"
        variant="ghost"
        className="absolute inset-y-0 right-0.5 my-auto text-muted-foreground"
        aria-label={(shown ? '隐藏' : '显示') + label}
        onClick={() => setShown(!shown)}
      >
        {shown ? <EyeOffIcon /> : <EyeIcon />}
      </Button>
    </div>
  )
}

export function Textarea({ className, ...props }: ComponentProps<'textarea'>) {
  return (
    <textarea
      {...useField()}
      spellCheck={false}
      className={cn(fieldLook, 'min-h-20 py-2 leading-relaxed', className)}
      {...props}
    />
  )
}

/** A field to search a list with. Escape empties it. */
export function SearchInput({
  value,
  onChange,
  className,
  aside,
  ...props
}: Omit<ComponentProps<'input'>, 'value' | 'onChange' | 'onKeyDown'> & {
  value: string
  onChange: (value: string) => void
  /** Shown at the end of the field while it is empty. */
  aside?: ReactNode
}) {
  return (
    <div className={cn('relative', className)}>
      <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
      <Input
        data-search
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== 'Escape' || composing(e)) return
          if (value) onChange('')
          else e.currentTarget.blur()
        }}
        className="h-8 px-8 text-[13px]"
        {...props}
      />
      {value ? (
        <button
          type="button"
          onClick={() => onChange('')}
          aria-label="清除搜索"
          className="absolute top-1/2 right-1.5 flex size-5 -translate-y-1/2 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground"
        >
          <XIcon className="size-3.5" />
        </button>
      ) : (
        aside
      )}
    </div>
  )
}

/** A key to press, for those who have a keyboard. */
export function Kbd({ className, ...props }: ComponentProps<'kbd'>) {
  return (
    <kbd
      className={cn(
        'pointer-events-none inline-flex h-5 min-w-5 items-center justify-center rounded border bg-muted px-1 font-sans text-[11px] font-medium text-muted-foreground pointer-coarse:hidden',
        className,
      )}
      {...props}
    />
  )
}
