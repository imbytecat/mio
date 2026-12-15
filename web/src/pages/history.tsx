import { HistoryOutlined, RollbackOutlined } from '@ant-design/icons'
import { Button, Card, Flex, Table, Tag, Typography } from 'antd'
import { useState } from 'react'

import type { Panel, State } from '../api.ts'
import { Edit } from '../components/edit.tsx'
import { Header, timestamp } from '../components/ui.tsx'

export function Versions({ panel }: { panel: Panel }) {
  const { data } = panel
  const [record, set] = useState<State['history'][number]>()
  return (
    <>
      <Header title="版本历史" caption={`当前版本 ${data.version}`} />
      <Card size="small">
        <Table
          size="middle"
          rowKey="id"
          dataSource={data.history}
          pagination={false}
          tableLayout="fixed"
          columns={[
            {
              title: '版本',
              width: 76,
              render: (_, v) => <Typography.Text type="secondary">#{v.id}</Typography.Text>,
            },
            {
              title: '变更',
              render: (_, v) => (
                <Flex vertical gap={3}>
                  <Typography.Text className="break">{v.note}</Typography.Text>
                  <Typography.Text type="secondary" className="history-phone">
                    {timestamp(v.saved)}
                  </Typography.Text>
                </Flex>
              ),
            },
            {
              title: '保存时间',
              responsive: ['sm'],
              width: 175,
              render: (_, v) => timestamp(v.saved),
            },
            {
              title: '操作',
              width: 100,
              align: 'right',
              render: (_, v) =>
                v.id === data.version ? (
                  <Tag color="success">当前</Tag>
                ) : (
                  <Button
                    size="small"
                    type="link"
                    icon={<RollbackOutlined />}
                    onClick={() => set(v)}
                  >
                    恢复
                  </Button>
                ),
            },
          ]}
        />
      </Card>
      {record && (
        <Edit
          heading="恢复历史版本"
          panel={panel}
          close={() => set(undefined)}
          change={() => ({ restore: record.id })}
        >
          <Flex align="center" gap={10}>
            <HistoryOutlined />
            <Typography.Text strong>
              版本 {record.id} · {record.note}
            </Typography.Text>
          </Flex>
          <Typography.Text type="secondary">
            恢复来源、订阅和分流配置，已删除的分享链接不会恢复。
          </Typography.Text>
        </Edit>
      )}
    </>
  )
}
