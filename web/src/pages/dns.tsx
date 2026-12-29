import { GlobeIcon } from 'lucide-react'
import { useState } from 'react'

import {
  ChoiceRow,
  ListRow,
  MapRow,
  Section,
  SectionNotice,
  SwitchRow,
  TextRow,
} from '@/components/form/fields'
import { asList, hasKey, useSetting, writeAt, type Path } from '@/components/form/model'
import { FormPage, PageProblems } from '@/components/form/page'
import { Button } from '@/components/ui/button'
import type { Option } from '@/components/ui/menu'
import { Card, Empty } from '@/components/ui/misc'
import { recommendedDns } from '@/lib/dns'
import { bool, str } from '@/lib/yaml/values'
import { change, useDoc, useLocked } from '@/store/editor'

const dns = (...keys: string[]): Path => ['dns', ...keys]

type Mode = 'fake-ip' | 'redir-host' | 'normal'

const MODES: Option<Mode>[] = [{ value: 'fake-ip' }, { value: 'redir-host' }, { value: 'normal' }]

const MODE_HINT: Record<Mode, string> = {
  'fake-ip': '返回 Fake IP，连接时按域名匹配规则',
  'redir-host': '返回真实 IP，并记录域名用于匹配规则',
  normal: '仅解析域名，透明代理下域名规则可能无法匹配',
}

type FilterMode = 'blacklist' | 'whitelist' | 'rule'

const FILTER_MODES: Option<FilterMode>[] = [
  { value: 'blacklist' },
  { value: 'whitelist' },
  { value: 'rule' },
]

const FILTER_HINT: Record<FilterMode, string> = {
  blacklist: 'fake-ip-filter 中的域名返回真实 IP，其余域名使用 Fake IP',
  whitelist: '仅 fake-ip-filter 中的域名使用 Fake IP',
  rule: '由 fake-ip-filter 中的规则决定返回 Fake IP 或真实 IP',
}

type Cache = 'lru' | 'arc'

const CACHES: Option<Cache>[] = [{ value: 'lru' }, { value: 'arc' }]

const CACHE_HINT: Record<Cache, string> = {
  lru: '优先淘汰最久未使用的记录',
  arc: '兼顾使用频率，命中率更高',
}

function Intro({ onManual }: { onManual: () => void }) {
  const locked = useLocked()
  return (
    <Card>
      <Empty
        icon={<GlobeIcon />}
        title="未启用 DNS"
        action={
          <div className="flex flex-wrap justify-center gap-2">
            <Button
              disabled={locked}
              onClick={() =>
                change('应用推荐的 DNS 设置', (doc) => writeAt(doc, ['dns'], recommendedDns()))
              }
            >
              应用推荐设置
            </Button>
            <Button variant="outline" onClick={onManual}>
              手动设置
            </Button>
          </div>
        }
      >
        设备当前使用系统 DNS。
      </Empty>
      <div className="px-6 pb-8">
        <div className="mx-auto max-w-md rounded-lg bg-muted/50 px-4 py-3 text-xs leading-relaxed text-muted-foreground">
          <p className="mb-1 font-medium text-foreground">推荐设置包括</p>
          <ul className="list-disc space-y-0.5 pl-4">
            <li>Fake IP 模式，局域网、连通性检测和游戏联机的域名除外</li>
            <li>国内加密 DNS：阿里、腾讯 DoH</li>
            <li>geosite:gfw 分类使用 Cloudflare 和 Google DoH，查询遵循分流规则</li>
          </ul>
        </div>
      </div>
    </Card>
  )
}

function FakeIP() {
  const filterMode = str(useSetting(dns('fake-ip-filter-mode')).value).toLowerCase()
  const ipv6 = bool(useSetting(dns('ipv6')).value)
  const range6 = useSetting(dns('fake-ip-range6'))
  return (
    <>
      <TextRow path={dns('fake-ip-range')} hint="用于分配 Fake IP 的 IPv4 网段" />
      {(ipv6 || range6.set) && (
        <TextRow
          path={dns('fake-ip-range6')}
          hint="用于分配 Fake IP 的 IPv6 网段"
          placeholder="不使用"
        />
      )}
      <ChoiceRow
        path={dns('fake-ip-filter-mode')}
        segmented
        options={FILTER_MODES}
        hint={(v) => FILTER_HINT[v]}
      />
      {filterMode === 'rule' ? (
        <ListRow
          path={dns('fake-ip-filter')}
          hint="按顺序匹配，末尾可使用 MATCH,fake-ip 匹配其余域名"
          // What there is without one are domains, which are no rules.
          def={[]}
          placeholder="添加，例如 DOMAIN-SUFFIX,lan,real-ip"
          commas={false}
        />
      ) : (
        <ListRow
          path={dns('fake-ip-filter')}
          hint="支持 +.lan、*.example.com、geosite:分类和 rule-set:规则集 ID"
          placeholder="添加，例如 +.lan"
        />
      )}
    </>
  )
}

/** These go by their names in Mihomo, as everyone who sets them does. */
function Form() {
  const mode = str(useSetting(dns('enhanced-mode')).value).toLowerCase()
  const direct = asList(useSetting(dns('direct-nameserver')).value)
  const fallback = asList(useSetting(dns('fallback')).value)

  return (
    <>
      <Section
        id="dns.basic"
        title="DNS"
        description="使用内置 DNS 解析域名"
        enable={{ path: dns('enable'), label: 'DNS' }}
      >
        <ChoiceRow
          path={dns('enhanced-mode')}
          segmented
          options={MODES}
          hint={(v) => MODE_HINT[v]}
        />
        {mode === 'fake-ip' && <FakeIP />}
        <SwitchRow path={dns('ipv6')} hint="返回 IPv6 解析结果，网络不支持 IPv6 时请保持关闭" />
        <TextRow
          path={dns('listen')}
          hint="向其他设备提供 DNS 服务，例如 0.0.0.0:1053"
          placeholder="未启用"
        />
      </Section>

      <Section
        id="dns.servers"
        title="DNS 服务器"
        description="同组服务器并发查询，使用最先返回的结果"
      >
        <ListRow
          path={dns('nameserver')}
          hint="默认的域名解析服务器"
          placeholder="添加，例如 https://dns.alidns.com/dns-query"
        />
        <MapRow
          path={dns('nameserver-policy')}
          hint="为指定域名设置解析服务器。更精确的域名优先，geosite 等分类按顺序匹配"
          keyPlaceholder="geosite:cn 或 +.example.com"
          valuePlaceholder="服务器，多个用逗号分隔"
        />
        <ListRow
          path={dns('proxy-server-nameserver')}
          hint="用于解析节点服务器的域名，留空时遵循 nameserver-policy 和 nameserver"
          placeholder="添加，例如 https://doh.pub/dns-query"
        />
        <ListRow
          path={dns('direct-nameserver')}
          hint="用于解析直连的域名，留空时遵循 nameserver-policy 和 nameserver"
          placeholder="添加，例如 system"
        />
        {direct.length > 0 && (
          <SwitchRow
            path={dns('direct-nameserver-follow-policy')}
            hint="直连的域名优先遵循 nameserver-policy"
          />
        )}
        <ListRow
          path={dns('default-nameserver')}
          hint="用于解析上述 DNS 服务器的域名，仅支持 IP 地址"
          placeholder="添加，例如 223.5.5.5"
        />
        <ListRow
          path={dns('fallback')}
          hint="nameserver 的解析结果满足 fallback-filter 条件时使用"
          placeholder="添加，例如 https://1.1.1.1/dns-query"
        />
      </Section>

      <Section
        id="dns.fallback-filter"
        title="fallback-filter"
        description="满足以下任一条件时，使用 fallback 的解析结果"
        defaultOpen={fallback.length > 0}
      >
        {fallback.length === 0 && (
          <SectionNotice tone="info">未设置 fallback，以下条件不生效。</SectionNotice>
        )}
        <SwitchRow
          path={dns('fallback-filter', 'geoip')}
          hint="解析出的 IP 不属于 geoip-code 指定的地区"
        />
        <TextRow path={dns('fallback-filter', 'geoip-code')} hint="两位国家或地区代码" />
        <ListRow
          path={dns('fallback-filter', 'ipcidr')}
          hint="解析出的 IP 属于这些网段"
          placeholder="添加，例如 240.0.0.0/4"
        />
        <ListRow
          path={dns('fallback-filter', 'domain')}
          hint="这些域名仅使用 fallback 解析"
          placeholder="添加，例如 +.google.com"
        />
        <ListRow
          path={dns('fallback-filter', 'geosite')}
          hint="这些分类中的域名仅使用 fallback 解析"
          placeholder="添加，例如 gfw"
        />
      </Section>

      <Section defaultOpen={false} id="dns.behavior" title="查询行为">
        <SwitchRow
          path={dns('respect-rules')}
          hint="DNS 查询遵循分流规则，需同时设置 proxy-server-nameserver"
        />
        <SwitchRow path={dns('use-hosts')} hint="优先使用“通用设置”中的 Hosts" />
        <SwitchRow path={dns('use-system-hosts')} hint="优先使用系统的 Hosts，例如 /etc/hosts" />
        <SwitchRow path={dns('prefer-h3')} hint="DoH 优先使用 HTTP/3" />
        <ChoiceRow
          path={dns('cache-algorithm')}
          segmented
          options={CACHES}
          hint={(v) => CACHE_HINT[v]}
        />
      </Section>
    </>
  )
}

export function DnsPage() {
  const doc = useDoc()
  const exists = hasKey(doc, ['dns'])
  const [manual, setManual] = useState(false)
  return (
    <FormPage>
      <PageProblems address="dns" />
      {exists || manual ? <Form /> : <Intro onManual={() => setManual(true)} />}
    </FormPage>
  )
}
