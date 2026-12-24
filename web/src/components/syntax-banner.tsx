import { Link } from 'wouter'

import { LevelIcon } from '@/components/problems'
import { Button } from '@/components/ui/button'
import { useSyntaxError } from '@/store/editor'

/** Shown while the YAML does not parse: pages are read-only until it is fixed. */
export function SyntaxBanner() {
  const error = useSyntaxError()
  if (!error) return null
  return (
    <div className="flex items-center gap-2 rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 text-sm">
      <LevelIcon level="error" />
      <span className="min-w-0 flex-1 truncate">YAML 语法错误，修复前仅可查看：{error}</span>
      <Button asChild size="xs" variant="outline">
        <Link href="/yaml">修复 YAML</Link>
      </Button>
    </div>
  )
}
