import { History } from 'lucide-react'
import { useState } from 'react'

import type { Panel } from '../api.ts'
import { Edit } from '../components/edit.tsx'
import { Header, Identity, Badge, timestamp } from '../components/ui.tsx'

export function Versions({ panel }: { panel: Panel }) {
  const [id, set] = useState(0)
  return (
    <>
      <Header title="历史" caption="保留最近 20 个版本。恢复时会新增版本，已删除的链接不会恢复。" />
      <div className="table">
        {panel.data.history.map((v) => (
          <div className="row" key={v.id}>
            <Identity
              icon={History}
              tone={v.id === panel.data.version ? 'mint' : ''}
              title={v.note}
              detail={'版本 ' + v.id + ' · ' + timestamp(v.saved)}
            />
            {v.id === panel.data.version ? (
              <Badge>当前版本</Badge>
            ) : (
              <button className="btn" onClick={() => set(v.id)}>
                恢复
              </button>
            )}
          </div>
        ))}
      </div>
      {!!id && (
        <Edit
          heading="恢复历史版本"
          panel={panel}
          close={() => set(0)}
          change={() => ({ restore: id })}
        >
          <p>恢复版本 {id} 的来源、订阅和分流配置。设备需要重新拉取订阅。</p>
        </Edit>
      )}
    </>
  )
}
