import { toast } from 'sonner'

/** Copies text and says so. */
export async function copyText(text: string, done: string) {
  if (await write(text)) toast.success(done)
  else toast.error('复制失败，请手动复制')
}

/** Falls back to a hidden textarea on plain-HTTP origins. */
async function write(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    // A modal traps focus. A textarea outside it can lose selection while
    // execCommand still reports success.
    const previous = document.activeElement
    const container =
      previous?.closest('[role="dialog"], [role="alertdialog"]') ??
      document.querySelector('[role="dialog"][data-state="open"]') ??
      document.body
    const area = document.createElement('textarea')
    area.value = text
    area.readOnly = true
    area.tabIndex = -1
    area.style.position = 'fixed'
    area.style.top = '0'
    area.style.opacity = '0'
    container.append(area)
    try {
      area.focus({ preventScroll: true })
      area.select()
      return (
        document.activeElement === area &&
        area.selectionStart === 0 &&
        area.selectionEnd === area.value.length &&
        document.execCommand('copy')
      )
    } catch {
      return false
    } finally {
      area.value = ''
      area.remove()
      if (previous instanceof HTMLElement) previous.focus({ preventScroll: true })
    }
  }
}
