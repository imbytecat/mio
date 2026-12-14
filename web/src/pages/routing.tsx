import { BookmarkPlus, ChevronRight, Clock, Globe, Search, X } from 'lucide-react'
import { useState } from 'react'

import { type Panel } from '../api.ts'
import { Badge, Header, Identity, Notice, Section, timestamp } from '../components/ui.tsx'
import { navigate } from '../navigation.tsx'
import { Destination } from '../routing/destination.tsx'
import { normalizeHost, readHosts } from '../routing/inbox-hosts.ts'
import { Routes } from '../routing/routes.tsx'
import { Template } from '../routing/template.tsx'

export function Routing({
  panel,
  initial = '',
  quick = false,
}: {
  panel: Panel
  initial?: string
  quick?: boolean
}) {
  const [input, set] = useState(initial)
  const [host, inspect] = useState(initial)
  const [error, report] = useState('')
  const [inbox, save] = useState(() => {
    try {
      return readHosts(localStorage.getItem('mio.inbox') ?? '[]')
    } catch {
      return []
    }
  })
  function update(items: string[]) {
    save(items)
    try {
      localStorage.setItem('mio.inbox', JSON.stringify(items))
    } catch {
      report('浏览器未允许存储，待处理列表仅本次有效。')
    }
  }
  function query(value: string, keep = false) {
    const normal = normalizeHost(value)
    if (!normal) {
      report('请输入有效域名或网页地址。')
      return
    }
    set(normal)
    report('')
    if (keep) {
      update([normal, ...inbox.filter((x) => x !== normal)])
      set('')
      inspect('')
    } else inspect(normal)
  }
  const { data } = panel
  return (
    <>
      {!quick && <Header title="分流" caption="查看首条命中规则，或单独调整一个网站的去向。" />}
      <form
        className="query"
        onSubmit={(e) => {
          e.preventDefault()
          query(input)
        }}
      >
        <div className="flex">
          <input
            data-focus
            aria-label="域名或网址"
            value={input}
            placeholder="输入域名或粘贴网址"
            onChange={(e) => {
              set(e.target.value)
              inspect('')
              report('')
            }}
          />
          <button className="primary">
            <Search size={16} />
            查询
          </button>
        </div>
        <div className="actions">
          <button type="button" className="text" onClick={() => query(input, true)}>
            <BookmarkPlus size={14} />
            存到待处理
          </button>
          <small>只提交域名，不发送路径和参数</small>
        </div>
        {error && <Notice>{error}</Notice>}
      </form>
      {host && <Destination key={host + ':' + data.version} host={host} panel={panel} />}
      {quick && !host && (
        <div className="actions inset">
          <button className="btn" onClick={() => navigate('sources')}>
            管理来源
          </button>
          <button className="btn" onClick={() => navigate('history')}>
            恢复历史版本
          </button>
        </div>
      )}
      {inbox.length > 0 && (
        <Section title="待处理" count={inbox.length}>
          <div className="table">
            {inbox.map((name) => (
              <div className="row" key={name}>
                <button className="text break" onClick={() => query(name)}>
                  {name}
                </button>
                <button
                  aria-label="移出待处理"
                  className="icon push"
                  onClick={() => update(inbox.filter((x) => x !== name))}
                >
                  <X size={15} />
                </button>
              </div>
            ))}
          </div>
        </Section>
      )}
      {!quick && (
        <>
          <Section title="个人规则" count={data.overrides.length}>
            <div className="table">
              {!data.overrides.length && (
                <div className="blank">
                  <p>查询域名后选择新出口，确认应用即可。</p>默认只修改这个域名。
                </div>
              )}
              {data.overrides.map((o) => (
                <button
                  className="row"
                  key={o.host}
                  onClick={() => {
                    query(o.host)
                    window.scrollTo(0, 0)
                  }}
                >
                  <Identity
                    icon={o.expiresAt ? Clock : Globe}
                    tone="mint"
                    title={o.host}
                    detail={
                      (o.includeSubdomains ? '包括子域名' : '仅此域名') +
                      (o.expiresAt ? ' · ' + timestamp(o.expiresAt) + ' 到期' : '')
                    }
                  />
                  {o.expiresAt > 0 && o.expiresAt * 1000 <= Date.now() ? (
                    <Badge warn>已到期</Badge>
                  ) : (
                    <b>{o.target}</b>
                  )}
                  <ChevronRight size={16} />
                </button>
              ))}
            </div>
          </Section>
          <Routes panel={panel} />
          <Template panel={panel} />
          <Section title="与预期不同的域名" count={data.drift.length}>
            {data.drift.length ? (
              <div className="table">
                {data.drift.map((e) => (
                  <button
                    className="row"
                    key={e.host}
                    onClick={() => {
                      query(e.host)
                      window.scrollTo(0, 0)
                    }}
                  >
                    <Identity
                      icon={Globe}
                      tone="sand"
                      title={e.host}
                      detail={'预期 ' + (e.before || '兜底') + ' · 当前 ' + (e.after || '兜底')}
                    />
                    <ChevronRight size={16} />
                  </button>
                ))}
              </div>
            ) : (
              <p>已检查的域名没有变化。远程规则未齐时跳过依赖上游的检查。</p>
            )}
          </Section>
        </>
      )}
    </>
  )
}
