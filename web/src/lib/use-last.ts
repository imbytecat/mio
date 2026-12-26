import { useState } from 'react'

/** An object, or while there is none the last one there was; what is `of` something else is not. */
export function useLast<T extends object>(value: T | null | undefined, of = ''): T | null {
  const [last, setLast] = useState({ value: value ?? null, of })
  if (value && value !== last.value) setLast({ value, of })
  return value ?? (last.of === of ? last.value : null)
}
