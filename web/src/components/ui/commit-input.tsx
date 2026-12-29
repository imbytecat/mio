import { useId, type ComponentProps } from 'react'

import { useDraft } from '@/lib/use-draft'
import { cn } from '@/lib/utils'

import { Input, SecretInput } from './input'

/** Why a text is not a whole number in a range, or null. Empty stands for the default. */
export function intProblem(text: string, min = 0, max = Infinity): string | null {
  if (text === '') return null
  if (!/^\d+$/.test(text)) return '请输入整数'
  if (Number(text) >= min && Number(text) <= max) return null
  return max === Infinity ? `不能小于 ${min}` : `范围 ${min}–${max}`
}

/**
 * A text field that saves on Enter or when it loses focus, never per
 * keystroke. Escape puts the saved value back. What cannot be saved stays in
 * the field, with the reason under it.
 */
export function CommitInput({
  value,
  onCommit,
  onDraft,
  validate,
  secret = false,
  mono = false,
  className,
  ...props
}: {
  value: string
  /** Gets the new text without the spaces around it. */
  onCommit: (text: string) => void
  /** Hears of what is typed, and of null when the saved value is back. */
  onDraft?: ((text: string | null) => void) | undefined
  /** Why a text cannot be saved, or null. */
  validate?: ((text: string) => string | null) | undefined
  /** Hides the text, with a button that shows it. */
  secret?: boolean | undefined
  mono?: boolean | undefined
} & Pick<
  ComponentProps<'input'>,
  'ref' | 'placeholder' | 'inputMode' | 'disabled' | 'className' | 'aria-label'
>) {
  const reason = useId()
  const { field, refused } = useDraft(
    value,
    (typed) => {
      const text = typed.trim()
      if (text === value) return true
      if (validate?.(text)) return false
      onCommit(text)
      return true
    },
    onDraft,
  )
  const problem = refused === null ? null : validate?.(refused.trim())
  const input = {
    ...props,
    ...field,
    ...(problem && { 'aria-invalid': true, 'aria-describedby': reason }),
    className: cn(mono && 'font-mono text-[12.5px]', className),
  }

  return (
    <div className="grid w-full min-w-0 gap-1">
      {secret ? <SecretInput {...input} /> : <Input {...input} autoComplete="off" />}
      {problem && (
        <p id={reason} className="text-xs leading-relaxed text-destructive">
          {problem}
        </p>
      )}
    </div>
  )
}
