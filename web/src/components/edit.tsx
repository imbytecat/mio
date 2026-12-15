import { ArrowRightOutlined } from '@ant-design/icons'
import { Alert, ConfigProvider, Descriptions, Flex, Tag, Typography } from 'antd'
import { useRef, useState, type ReactNode } from 'react'

import { api, VersionConflict, type Change, type Panel, type Preview } from '../api.ts'
import { NodeList, ConfigButton } from './node-list.tsx'
import { Dialog, Submit, useAction } from './ui.tsx'

export function Summary({ preview: p }: { preview: Preview }) {
  return (
    <Flex vertical gap={16}>
      <Flex justify="space-between" align="center" wrap gap={8}>
        <Typography.Text strong>{p.note}</Typography.Text>
        {p.subscriptionId && (
          <ConfigButton sub={{ name: p.subscriptionId, title: '待生成的配置' }} draftKey={p.key} />
        )}
      </Flex>
      {p.inspection && <NodeList data={p.inspection} />}
      {p.ruleCount !== undefined && <Tag color="success">已读取 {p.ruleCount} 条有效规则</Tag>}
      {p.effects.length > 0 && (
        <Descriptions
          size="small"
          bordered
          column={1}
          items={p.effects.map((e) => ({
            key: e.host,
            label: e.host,
            children: (
              <Flex align="center" gap={10} wrap>
                {e.before || '兜底'}
                <ArrowRightOutlined />
                <Typography.Text strong>{e.after || '兜底'}</Typography.Text>
              </Flex>
            ),
          }))}
        />
      )}
      {p.warnings.map((w) => (
        <Alert type="warning" key={w} title={w} showIcon />
      ))}
      {p.checked > 0 && (
        <Typography.Text type="secondary">Mihomo 已校验 {p.checked} 份配置</Typography.Text>
      )}
    </Flex>
  )
}

export function Edit({
  panel,
  heading,
  close,
  change,
  children,
  label = '预览改动',
  wide = false,
  preserveNew = false,
}: {
  panel: Panel
  heading: string
  close: () => void
  change: () => Change
  children: ReactNode
  label?: string
  wide?: boolean
  preserveNew?: boolean
}) {
  const [result, setResult] = useState<{ preview: Preview; draft: Change }>()
  const [base, setBase] = useState(panel.data.version)
  const [stale, setStale] = useState(false)
  const { busy, run, failure, clear } = useAction()
  const form = useRef<HTMLFormElement>(null)
  function back() {
    setResult(undefined)
    clear()
  }
  const content = (
    <form
      ref={form}
      className="stack"
      onSubmit={(event) => {
        event.preventDefault()
        event.stopPropagation()
        if (!result && !stale) {
          const invalid = event.currentTarget.querySelector<HTMLElement>('[aria-invalid="true"]')
          if (invalid) {
            invalid.focus()
            return
          }
        }
        void run(async () => {
          if (stale) {
            setBase((await panel.reload()).version)
            setStale(false)
            back()
            if (!preserveNew) close()
            return
          }
          try {
            if (result) {
              const version = await api<number>('apply', { key: result.preview.key })
              close()
              await panel.saved(result.draft, version, result.preview)
            } else {
              const draft = change()
              const preview = await api<Preview>('preview', { base, ...draft })
              setResult({ preview, draft })
              form.current?.closest('.ant-modal-body')?.scrollTo(0, 0)
            }
          } catch (error) {
            if (error instanceof VersionConflict) setStale(true)
            throw error
          }
        })
      }}
    >
      <fieldset disabled={busy || !!result || stale} hidden={!!result}>
        <ConfigProvider componentDisabled={busy || !!result || stale}>
          <div className="stack">{children}</div>
        </ConfigProvider>
      </fieldset>
      {result && <Summary preview={result.preview} />}
      {failure}
      <Submit
        busy={busy}
        label={stale ? (preserveNew ? '保留输入并刷新' : '重新加载') : result ? '确认保存' : label}
        {...(stale ? {} : result ? { back } : { back: close })}
        cancel={result ? '返回修改' : '取消'}
      />
    </form>
  )
  return (
    <Dialog
      title={result ? (result.preview.inspection ? '检查节点并确认保存' : '确认改动') : heading}
      close={close}
      locked={busy}
      wide={wide || !!result?.preview.inspection}
    >
      {content}
    </Dialog>
  )
}
