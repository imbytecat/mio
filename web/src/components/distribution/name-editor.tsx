import { useEffect, useRef, useState } from 'react'

import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

export function NameEditor({
  initial,
  className,
  label,
  onSave,
  onCancel,
}: {
  initial: string
  className: string
  label: string
  onSave: (name: string) => void
  onCancel: () => void
}) {
  const [value, setValue] = useState(initial)
  const ref = useRef<HTMLInputElement>(null)
  useEffect(() => ref.current?.select(), [])
  const finish = () => {
    const v = value.trim()
    if (v && v !== initial) onSave(v)
    else onCancel()
  }
  return (
    <Input
      ref={ref}
      autoFocus
      value={value}
      maxLength={60}
      onChange={(e) => setValue(e.target.value)}
      onBlur={finish}
      onKeyDown={(e) => {
        if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
          e.preventDefault()
          finish()
        }
        if (e.key === 'Escape' && !e.nativeEvent.isComposing) {
          e.preventDefault()
          onCancel()
        }
      }}
      className={cn('h-7', className)}
      aria-label={label}
    />
  )
}
