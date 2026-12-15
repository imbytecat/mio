import { DownloadOutlined, ImportOutlined } from '@ant-design/icons'
import { Button, Upload } from 'antd'
import { useState } from 'react'

import type { Panel } from '../api.ts'
import { ShareButton } from '../components/devices.tsx'
import { Edit } from '../components/edit.tsx'
import { Notice, useAction } from '../components/ui.tsx'
import { YamlEditor } from '../components/yaml-editor.tsx'

export function Template({ panel }: { panel: Panel }) {
  const [text, setText] = useState<string>()
  const action = useAction()
  return (
    <>
      <div className="stack">
        <p>分享分流和代理组，不含节点与上游地址。</p>
        <div className="actions">
          <ShareButton panel={panel} kind="templates" name="routing" label="分流模板" />
          <Button icon={<DownloadOutlined />} href="/templates/routing?dl=1">
            下载模板
          </Button>
          <Upload
            accept=".yaml,.yml"
            showUploadList={false}
            disabled={action.busy}
            beforeUpload={(file) => {
              void action.run(async () => setText(await file.text()))
              return Upload.LIST_IGNORE
            }}
          >
            <Button icon={<ImportOutlined />} loading={action.busy}>
              导入模板
            </Button>
          </Upload>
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
          <YamlEditor label="模板内容" value={text} onChange={setText} />
        </Edit>
      )}
    </>
  )
}
