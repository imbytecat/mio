import { MonitorIcon, MoonIcon, SunIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Tooltip } from '@/components/ui/menu'
import { cycleTheme, useTheme, type Theme } from '@/lib/theme'

const THEME: Record<Theme, { icon: ReactNode; label: string }> = {
  system: { icon: <MonitorIcon />, label: '跟随系统外观' },
  light: { icon: <SunIcon />, label: '浅色外观' },
  dark: { icon: <MoonIcon />, label: '深色外观' },
}

/** Goes on to the next look, and says which that is: two of them may look the same. */
export const switchTheme = () => toast(THEME[cycleTheme()].label, { id: 'theme', duration: 1500 })

export function ThemeButton() {
  const { icon, label } = THEME[useTheme((s) => s.theme)]
  return (
    <Tooltip content={label}>
      <Button
        variant="ghost"
        size="icon-sm"
        className="text-muted-foreground"
        aria-label={`切换外观，当前为${label}`}
        onClick={switchTheme}
      >
        {icon}
      </Button>
    </Tooltip>
  )
}
