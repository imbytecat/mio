import { ArrowRight } from 'lucide-react'
import { useEffect, useState } from 'react'

import { api, type Hit, type Panel, type Preview, type Override } from '../api.ts'
import { Summary } from '../components/edit.tsx'
import { Notice, reason, useAction } from '../components/ui.tsx'

export function Destination({
  panel,
  host,
  subscription,
}: {
  panel: Panel
  host: string
  subscription: string
}) {
  const { data } = panel
  const [hit, setHit] = useState<Hit>()
  const [scope, setScope] = useState(false)
  const [track, setTrack] = useState(false)
  const [temp, setTemp] = useState(false)
  const [target, choose] = useState<string>()
  const [preview, setPreview] = useState<{ p: Preview; override: Override }>()
  const [error, report] = useState('')
  const action = useAction()
  const own = data.overrides.find((o) => o.host === host)
  useEffect(() => {
    let stale = false
    void api<Hit>('resolve', { host, subscription })
      .then((r) => {
        if (!stale) {
          setHit(r)
          setScope(own?.includeSubdomains ?? false)
        }
      })
      .catch((e: unknown) => {
        if (!stale) report(reason(e))
      })
    return () => {
      stale = true
    }
  }, [host, own?.includeSubdomains, subscription])
  useEffect(() => {
    setPreview(undefined)
    if (target === undefined) return
    let stale = false
    report('')
    const override = {
      host,
      target,
      includeSubdomains: scope,
      track: !temp && track,
      expiresAt: temp ? Math.floor(Date.now() / 1000) + 1800 : 0,
    }
    void api<Preview>('preview', { base: data.version, override })
      .then((p) => {
        if (!stale) setPreview({ p, override })
      })
      .catch((e: unknown) => {
        if (!stale) report(reason(e))
      })
    return () => {
      stale = true
    }
  }, [data.version, host, scope, temp, target, track])
  return (
    <div className="result stack">
      {hit && (
        <>
          <div>
            <small>当前去向 · {host}</small>
            <h2>{hit.target || '取决于目标 IP'}</h2>
            {hit.rule ? (
              <>
                <p>
                  {hit.section} / {hit.set}
                </p>
                <code>{hit.rule}</code>
              </>
            ) : (
              <p>
                没有域名规则命中。大陆 IP 走 {hit.fallback.china}，其他走 {hit.fallback.other}。
              </p>
            )}
          </div>
          {hit.uncertain && (
            <Notice>前序规则还依赖端口、进程或 Geo 数据，实际结果可能不同。</Notice>
          )}
          {!!hit.missing.length && (
            <details>
              <summary className="warn">
                尚缺 {hit.missing.length} 份远程规则，当前仅按已有内容推演
              </summary>
              <p>{hit.missing.join('、')}</p>
            </details>
          )}
          <fieldset className="stack line" disabled={action.busy}>
            <label className="field">
              修改去向
              <select
                value={target ?? '-'}
                onChange={(e) => {
                  choose(e.target.value === '-' ? undefined : e.target.value)
                  report('')
                }}
              >
                <option value="-">选择出口并预览</option>
                {own && <option value="">移除个人规则</option>}
                {data.targets.map((t) => (
                  <option key={t} value={t}>
                    {t}
                  </option>
                ))}
              </select>
            </label>
            {target !== '' && (
              <>
                <label className="flex">
                  <input
                    type="checkbox"
                    checked={scope}
                    onChange={(e) => setScope(e.target.checked)}
                  />
                  包括子域名
                </label>
                {scope && <small>预览仅列出已登记的域名，其他子域名也可能改变。</small>}
                <label className="flex">
                  <input
                    type="checkbox"
                    checked={temp}
                    onChange={(e) => setTemp(e.target.checked)}
                  />
                  只改 30 分钟
                </label>
                {!temp && (
                  <label className="flex">
                    <input
                      type="checkbox"
                      checked={track}
                      onChange={(e) => setTrack(e.target.checked)}
                    />
                    把新出口记为长期预期
                  </label>
                )}
                {track && !temp && (
                  <small>覆盖此域名的原预期。以后即使移除个人规则，仍会检查它的去向。</small>
                )}
                {temp && <small>到期后需在设备上重新拉取。已有的同域名个人规则会被替换。</small>}
              </>
            )}
          </fieldset>
        </>
      )}
      {!hit && !error && <p>正在查找首条命中…</p>}
      {error && <Notice>{error}</Notice>}
      {target !== undefined && !preview && !error && <p>正在预览改动…</p>}
      {preview && (
        <>
          <div className="line">
            <Summary preview={preview.p} />
          </div>
          <button
            className="primary"
            disabled={action.busy}
            onClick={() =>
              void action.run(async () => {
                const version = await api<number>('apply', { key: preview.p.key })
                await panel.saved({ override: preview.override }, version, preview.p)
              })
            }
          >
            {action.busy ? '保存中…' : '确认应用'}
            <ArrowRight size={15} />
          </button>
        </>
      )}
      {action.failure}
    </div>
  )
}
