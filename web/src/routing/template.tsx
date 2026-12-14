import { Download, FileUp } from 'lucide-react'
import { useState } from 'react'

import type { Panel } from '../api.ts'
import { ShareButton } from '../components/devices.tsx'
import { Edit } from '../components/edit.tsx'
import { Notice, Section, useAction } from '../components/ui.tsx'

export function Template({ panel }: { panel: Panel }) {
  const [text, setText] = useState<string>()
  const action = useAction()
  return (
    <Section title="分流模板">
      <div className="connection stack">
        <p>
          把分流分享给朋友，让对方使用自己的节点。只包含角色、节点池、分组、策略和规则。已启用的远程规则会转成本地内容，个人规则和上游地址不会分享。
        </p>
        <div className="actions">
          <ShareButton panel={panel} kind="templates" name="routing" label="分流模板" />
          <a className="btn" href="/templates/routing?dl=1">
            <Download size={15} />
            下载模板
          </a>
          <label className="btn file">
            <FileUp size={15} />
            导入模板
            <input
              type="file"
              accept=".yaml,.yml"
              onChange={(e) => {
                const file = e.target.files?.[0]
                if (file) void action.run(async () => setText(await file.text()))
                e.target.value = ''
              }}
            />
          </label>
        </div>
        {action.failure}
      </div>
      {text !== undefined && (
        <Edit
          panel={panel}
          close={() => setText(undefined)}
          heading="导入分流模板"
          change={() => ({ template: text })}
          wide
        >
          <Notice>
            替换角色、节点池、代理组、策略和分流。保留来源、订阅、个人规则和 DNS。仅导入可信模板。
          </Notice>
          <label className="field">
            模板内容
            <textarea
              className="input-code"
              rows={15}
              spellCheck={false}
              required
              value={text}
              onChange={(e) => setText(e.target.value)}
            />
          </label>
        </Edit>
      )}
    </Section>
  )
}
