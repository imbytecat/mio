import { useEffect, useRef, useState, type ReactNode } from 'react'

import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

/**
 * A text field that saves when it loses focus or on Enter, so typing is one
 * undo step. Escape goes back to the saved value.
 */
export function CommitInput({
  value,
  onCommit,
  onDraft,
  validate,
  placeholder,
  className,
  mono,
  id,
  inputMode,
  disabled,
  'aria-label': ariaLabel,
}: {
  value: string
  onCommit: (value: string) => void
  /** Called on every keystroke, for live previews. */
  onDraft?: ((value: string | null) => void) | undefined
  /** An error message, or null when the value can be saved. */
  validate?: ((value: string) => string | null) | undefined
  placeholder?: string | undefined
  className?: string | undefined
  mono?: boolean | undefined
  id?: string | undefined
  inputMode?: 'text' | 'numeric' | 'url' | undefined
  disabled?: boolean | undefined
  'aria-label'?: string | undefined
}) {
  const [draft, setDraft] = useState(value)
  const focused = useRef(false)
  const cancel = useRef(false)
  useEffect(() => {
    if (!focused.current) setDraft(value)
  }, [value])
  const error = draft !== value ? (validate?.(draft) ?? null) : null

  const finish = (commit: boolean) => {
    onDraft?.(null)
    if (!commit || draft === value || error) {
      setDraft(value)
      return
    }
    onCommit(draft)
  }

  return (
    <div className="grid gap-1">
      <Input
        id={id}
        value={draft}
        placeholder={placeholder}
        inputMode={inputMode}
        disabled={disabled}
        aria-label={ariaLabel}
        aria-invalid={error !== null}
        className={cn(mono && 'font-mono text-[12.5px]', className)}
        onFocus={() => {
          focused.current = true
        }}
        onChange={(e) => {
          setDraft(e.target.value)
          onDraft?.(e.target.value)
        }}
        onBlur={() => {
          focused.current = false
          finish(!cancel.current)
          cancel.current = false
        }}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
            e.preventDefault()
            if (!error) e.currentTarget.blur()
          }
          if (e.key === 'Escape') {
            e.preventDefault()
            e.stopPropagation()
            cancel.current = true
            e.currentTarget.blur()
          }
        }}
      />
      {error && <p className="text-xs text-destructive">{error}</p>}
    </div>
  )
}

/** A whole number field; empty means "use Mihomo's default". */
export function NumberInput({
  value,
  onCommit,
  placeholder,
  unit,
  id,
  min = 0,
  max,
}: {
  value: number | null
  onCommit: (value: number | undefined) => void
  placeholder?: string
  unit?: string
  id?: string
  min?: number
  max?: number
}) {
  return (
    <div className="flex items-start gap-2">
      <div className="min-w-0 flex-1">
        <CommitInput
          id={id}
          value={value === null ? '' : String(value)}
          inputMode="numeric"
          placeholder={placeholder}
          validate={(v) => {
            if (v.trim() === '') return null
            if (!/^\d+$/.test(v.trim())) return '请填写整数'
            const n = Number(v)
            if (n < min) return `不能小于 ${min}`
            if (max !== undefined && n > max) return `不能大于 ${max}`
            return null
          }}
          onCommit={(v) => onCommit(v.trim() === '' ? undefined : Number(v))}
        />
      </div>
      {unit && <span className="pt-2 text-sm text-muted-foreground">{unit}</span>}
    </div>
  )
}

/** A titled part of the editor, separated by a hairline. */
export function Section({
  title,
  description,
  aside,
  children,
  className,
}: {
  title: ReactNode
  description?: ReactNode
  aside?: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <section className={cn('grid gap-4 border-t py-6 first:border-t-0 first:pt-0', className)}>
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 className="text-sm font-semibold">{title}</h2>
          {description && (
            <p className="mt-0.5 text-[13px] leading-relaxed text-muted-foreground">
              {description}
            </p>
          )}
        </div>
        {aside && <div className="flex shrink-0 items-center gap-2">{aside}</div>}
      </div>
      {children}
    </section>
  )
}

/** A switch with a label and a one-line explanation. */
export function SwitchRow({
  label,
  hint,
  control,
  disabled,
}: {
  label: ReactNode
  hint?: ReactNode
  control: ReactNode
  disabled?: boolean
}) {
  return (
    <div className={cn('flex items-start justify-between gap-4', disabled && 'opacity-60')}>
      <div className="min-w-0">
        <div className="text-[13px] font-medium">{label}</div>
        {hint && <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">{hint}</p>}
      </div>
      <div className="pt-0.5">{control}</div>
    </div>
  )
}
