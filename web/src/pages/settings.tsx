import type { ReactNode } from 'react'
import { Redirect } from 'wouter'

import { AgentSettings } from '@/components/settings/agents'
import { GeneralSettings } from '@/components/settings/general'
import { Logs } from '@/components/settings/logs'
import { System } from '@/components/settings/system'
import { Page, Tabs } from '@/components/ui/page'
import { SETTINGS_PAGES } from '@/lib/pages'

const CONTENTS: Record<string, ReactNode> = {
  settings: <GeneralSettings />,
  'settings/agents': <AgentSettings />,
  'settings/logs': <Logs />,
  'settings/system': <System />,
}

/** The settings of Mio itself, whatever profile is edited. */
export function SettingsPage({ tab }: { tab: string | undefined }) {
  const path = tab ? `settings/${tab}` : 'settings'
  if (!(path in CONTENTS)) return <Redirect to="/settings" replace />
  return (
    <Page className="pt-3">
      <Tabs
        label="设置"
        active={`/${path}`}
        parts={SETTINGS_PAGES.map((p) => ({ href: `/${p.path}`, label: p.label }))}
      />
      {CONTENTS[path]}
    </Page>
  )
}
