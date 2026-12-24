const KEY = 'mio-last-profile'

/** Makes a profile the one the panel opens with. */
export const rememberProfile = (id: string) => localStorage.setItem(KEY, id)

/** The profile opened last, or the first one when that is gone. */
export function lastProfile<T extends { id: string }>(profiles: T[] | undefined): T | undefined {
  const id = localStorage.getItem(KEY)
  return profiles?.find((p) => p.id === id) ?? profiles?.[0]
}
