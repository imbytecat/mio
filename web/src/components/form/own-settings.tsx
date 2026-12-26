import { useState } from 'react'

import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/misc'
import type { Setting } from '@/lib/types'
import { useDoc } from '@/store/editor'

import { ChoiceRow, ListRow, Row, Section, SwitchRow, TextRow } from './fields'
import { mapAt, ownSetting, showInYaml, type Path } from './model'

/** Ports go into a list as numbers. */
const numeral = (item: string) => (/^\d+$/.test(item) ? Number(item) : item)

function OwnRow({ base, setting }: { base: Path; setting: Setting }) {
  const { label, options, default: def } = setting
  const own = ownSetting(useDoc(), base, setting)
  const hint = setting.hint || undefined
  const path = [...base, ...setting.path]
  if (own.state === 'other') {
    return (
      <Row group path={path} label={label} hint="已在 YAML 中用其他写法设置">
        <Button variant="outline" size="xs" onClick={() => showInYaml(own.node)}>
          在 YAML 中查看
        </Button>
      </Row>
    )
  }
  const row = { path, label, hint }
  switch (setting.kind) {
    case 'switch':
      return <SwitchRow {...row} own def={def === 'true'} />
    case 'choice':
      return (
        <ChoiceRow
          {...row}
          own={setting}
          def={def}
          options={options}
          segmented={options.length < 4}
        />
      )
    case 'list':
      return <ListRow {...row} placeholder={`添加，如 ${def}`} coerce={numeral} />
    case 'number':
      return <TextRow {...row} placeholder={def} number={{ min: 0 }} />
    case 'text':
      return <TextRow {...row} placeholder={def} />
  }
}

/** A form for settings only one client has. They go into its section, which is at `base`. */
export function OwnSettings({
  id,
  title,
  base,
  settings,
  defaultOpen = false,
}: {
  id: string
  title: string
  base: Path
  settings: Setting[]
  defaultOpen?: boolean
}) {
  const doc = useDoc()
  // Not to fold over whoever takes the last one out.
  const [initially] = useState(defaultOpen)
  const written = mapAt(doc, base) ? settings : []
  const set = written.filter((s) => ownSetting(doc, base, s).state !== 'unset').length
  return (
    <Section
      id={id}
      defaultOpen={initially}
      description={settings.map((s) => s.label).join('、')}
      title={
        <>
          {title}
          {set > 0 && <Badge>已设置 {set} 项</Badge>}
        </>
      }
    >
      {settings.map((s) => (
        <OwnRow key={s.path.join('.')} base={base} setting={s} />
      ))}
    </Section>
  )
}
