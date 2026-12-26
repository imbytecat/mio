import { ClipboardPasteIcon, ImageIcon } from 'lucide-react'
import { useRef, useState, type ReactNode } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'

async function decode(file: File) {
  const bitmap = await createImageBitmap(file)
  try {
    const canvas = document.createElement('canvas')
    const ratio = Math.min(1, 2048 / Math.max(bitmap.width, bitmap.height))
    canvas.width = Math.max(1, Math.round(bitmap.width * ratio))
    canvas.height = Math.max(1, Math.round(bitmap.height * ratio))
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    // Nothing would come out black, as the code itself is.
    ctx.fillStyle = 'white'
    ctx.fillRect(0, 0, canvas.width, canvas.height)
    ctx.drawImage(bitmap, 0, 0, canvas.width, canvas.height)
    const image = ctx.getImageData(0, 0, canvas.width, canvas.height)
    const { default: readQR } = await import('jsqr')
    return readQR(image.data, image.width, image.height)?.data
  } finally {
    bitmap.close()
  }
}

/** Browsers let pages read it over HTTPS and on localhost only. */
const canPaste = typeof navigator.clipboard?.readText === 'function'

/** Other ways to put a link or nodes in than typing them. */
export function QuickImport({
  onText,
  children,
}: {
  onText: (value: string) => void
  children?: ReactNode
}) {
  const file = useRef<HTMLInputElement>(null)
  const [busy, setBusy] = useState(false)
  const read = async (image?: File) => {
    setBusy(true)
    try {
      const value = image ? await decode(image) : await navigator.clipboard.readText()
      if (value?.trim()) onText(value.trim())
      else toast.error(image ? '图片中没有找到二维码' : '剪贴板中没有文字')
    } catch {
      toast.error(image ? '无法读取图片' : '无法读取剪贴板，请手动粘贴')
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="flex flex-wrap gap-2">
      {canPaste && (
        <Button size="sm" variant="outline" disabled={busy} onClick={() => void read()}>
          <ClipboardPasteIcon />
          从剪贴板粘贴
        </Button>
      )}
      <Button size="sm" variant="outline" disabled={busy} onClick={() => file.current?.click()}>
        <ImageIcon />
        识别二维码
      </Button>
      <input
        type="file"
        className="hidden"
        aria-label="二维码图片"
        accept="image/*"
        ref={file}
        onChange={(e) => {
          const image = e.target.files?.[0]
          if (image) void read(image)
          e.target.value = ''
        }}
      />
      {children}
    </div>
  )
}
