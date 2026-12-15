import { useMemo } from 'react'
import { encode } from 'uqr'

import { cn } from '@/lib/utils'

/** A QR code drawn as one SVG path. Always dark on light, so phones can scan it in dark mode too. */
export function QRCode({ value, className }: { value: string; className?: string }) {
  const { d, size } = useMemo(() => {
    const qr = encode(value, { ecc: 'M', border: 2 })
    let path = ''
    qr.data.forEach((row, y) => {
      let x = 0
      while (x < qr.size) {
        if (!row[x]) {
          x++
          continue
        }
        let end = x
        while (end < qr.size && row[end]) end++
        path += `M${x} ${y}h${end - x}v1h${x - end}z`
        x = end
      }
    })
    return { d: path, size: qr.size }
  }, [value])
  return (
    <svg
      viewBox={`0 0 ${size} ${size}`}
      shapeRendering="crispEdges"
      role="img"
      aria-label="二维码"
      className={cn('rounded-md bg-white', className)}
    >
      <path d={d} fill="#111" />
    </svg>
  )
}
