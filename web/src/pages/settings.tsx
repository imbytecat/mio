import {
  ApiOutlined,
  CloudSyncOutlined,
  DownloadOutlined,
  EditOutlined,
  FileTextOutlined,
  LogoutOutlined,
  SafetyCertificateOutlined,
  UploadOutlined,
} from '@ant-design/icons'
import {
  Alert,
  Button,
  Card,
  Descriptions,
  Flex,
  Form,
  InputNumber,
  Switch,
  Tabs,
  Typography,
  Upload,
} from 'antd'
import { useState } from 'react'

import { api, type Panel } from '../api.ts'
import { Bots } from '../components/bots.tsx'
import { Edit } from '../components/edit.tsx'
import { Security } from '../components/security.tsx'
import { Header, useAction } from '../components/ui.tsx'
import { YamlEditor } from '../components/yaml-editor.tsx'

function General({ panel }: { panel: Panel }) {
  const { data } = panel
  const { refresh } = data
  const [draft, edit] = useState<typeof refresh>()
  return (
    <>
      <Card
        title="更新与校验"
        extra={
          <Button icon={<EditOutlined />} onClick={() => edit(refresh)}>
            调整刷新设置
          </Button>
        }
      >
        <Descriptions
          column={{ xs: 1, sm: 2, md: 2, lg: 2, xl: 2, xxl: 2 }}
          items={[
            { key: 'nodes', label: '节点刷新间隔', children: `${refresh.nodes} 分钟` },
            {
              key: 'rules',
              label: '远程规则',
              children: refresh.localRulesOnly ? '已停用' : `${refresh.rules} 分钟`,
            },
            {
              key: 'kernel',
              label: '配置校验',
              children: data.kernel ? 'Mihomo ' + data.kernel : '结构检查',
            },
            { key: 'version', label: '配置版本', children: `#${data.version}` },
          ]}
        />
      </Card>
      {draft && (
        <Edit
          heading="规则与刷新"
          panel={panel}
          close={() => edit(undefined)}
          change={() => ({ refresh: draft })}
        >
          <Form layout="vertical" component={false}>
            <Form.Item label="来源刷新间隔（分钟）">
              <InputNumber
                required
                aria-label="来源刷新间隔（分钟）"
                min={1}
                max={10080}
                precision={0}
                value={draft.nodes}
                onChange={(nodes) => edit({ ...draft, nodes: nodes ?? 0 })}
              />
            </Form.Item>
            <Flex justify="space-between" align="center">
              启用远程规则列表
              <Switch
                aria-label="启用远程规则列表"
                checked={!draft.localRulesOnly}
                onChange={(v) => edit({ ...draft, localRulesOnly: !v })}
              />
            </Flex>
            {!draft.localRulesOnly && (
              <Form.Item label="规则刷新间隔（分钟）">
                <InputNumber
                  required
                  aria-label="规则刷新间隔（分钟）"
                  min={1}
                  max={10080}
                  precision={0}
                  value={draft.rules}
                  onChange={(rules) => edit({ ...draft, rules: rules ?? 0 })}
                />
              </Form.Item>
            )}
          </Form>
        </Edit>
      )}
    </>
  )
}

function Configuration({ panel }: { panel: Panel }) {
  const [content, set] = useState<string>()
  const action = useAction()
  return (
    <>
      <Card title="配置文档">
        <Flex gap={16} vertical>
          <Typography.Text type="secondary">含来源地址和凭据，请勿公开。</Typography.Text>
          <Flex gap={10} wrap>
            <Button
              type="primary"
              icon={<EditOutlined />}
              loading={action.busy}
              onClick={() => void action.run(async () => set(await api<string>('document')))}
            >
              编辑配置
            </Button>
            <Button
              icon={<DownloadOutlined />}
              disabled={action.busy}
              onClick={() =>
                void action.run(async () => {
                  const text = await api<string>('document')
                  const url = URL.createObjectURL(new Blob([text], { type: 'application/yaml' }))
                  const a = document.createElement('a')
                  a.href = url
                  a.download = `mio-${panel.data.version}.private.yaml`
                  a.click()
                  setTimeout(() => URL.revokeObjectURL(url), 1000)
                })
              }
            >
              导出 YAML
            </Button>
            <Upload
              accept=".yaml,.yml"
              showUploadList={false}
              disabled={action.busy}
              beforeUpload={(file) => {
                void action.run(async () => set(await file.text()))
                return Upload.LIST_IGNORE
              }}
            >
              <Button icon={<UploadOutlined />} disabled={action.busy}>
                导入 YAML
              </Button>
            </Upload>
          </Flex>
          {action.failure}
        </Flex>
      </Card>
      {content !== undefined && (
        <Edit
          wide
          panel={panel}
          heading="编辑配置文档"
          close={() => set(undefined)}
          change={() => ({ document: content })}
        >
          <Alert type="warning" title="保存会替换整份配置，远程来源需单独刷新。" showIcon />
          <YamlEditor value={content} onChange={set} label="配置文档" />
        </Edit>
      )}
    </>
  )
}

export function Settings({ panel }: { panel: Panel }) {
  const action = useAction()
  return (
    <>
      <Header title="设置">
        <Button
          icon={<LogoutOutlined />}
          loading={action.busy}
          onClick={() =>
            void action.run(async () => {
              await api('session', undefined, 'DELETE')
              window.dispatchEvent(new CustomEvent('logout', { detail: '已退出登录。' }))
            })
          }
        >
          退出登录
        </Button>
      </Header>
      {action.failure}
      <Tabs
        aria-label="设置分类"
        destroyOnHidden
        tabBarGutter={20}
        items={[
          {
            key: 'general',
            label: '常规',
            icon: <CloudSyncOutlined />,
            children: <General panel={panel} />,
          },
          {
            key: 'configuration',
            label: '配置文档',
            icon: <FileTextOutlined />,
            children: <Configuration panel={panel} />,
          },
          {
            key: 'security',
            label: '登录与安全',
            icon: <SafetyCertificateOutlined />,
            children: (
              <Card>
                <Security />
              </Card>
            ),
          },
          {
            key: 'bots',
            label: 'MCP 助手',
            icon: <ApiOutlined />,
            children: (
              <Card>
                <Bots />
              </Card>
            ),
          },
        ]}
      />
    </>
  )
}
