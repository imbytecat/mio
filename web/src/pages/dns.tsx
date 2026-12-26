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

const MODES: Option<Mode>[] = [
  { value: 'fake-ip', label: 'fake-ip' },
  { value: 'redir-host', label: 'redir-host' },
  { value: 'normal', label: 'normal' },
]

const MODE_HINT: Record<Mode, string> = {
  'fake-ip': '分配 Fake IP 并记录域名映射，连接时按域名匹配规则。',
  'redir-host': '返回真实 IP 并记录域名映射，用于规则匹配。',
  normal: '仅解析域名，不记录映射。透明代理模式下可能无法匹配域名规则。',
}

type FilterMode = 'blacklist' | 'whitelist' | 'rule'

const FILTER_MODES: Option<FilterMode>[] = [
  { value: 'blacklist', label: '黑名单' },
  { value: 'whitelist', label: '白名单' },
  { value: 'rule', label: '规则' },
]

const FILTER_HINT: Record<FilterMode, string> = {
  blacklist: '列表中的域名返回真实 IP，其余域名使用 Fake IP。',
  whitelist: '仅为列表中的域名分配 Fake IP。',
  rule: '按规则顺序决定返回 Fake IP 或真实 IP。',
}

type Cache = 'lru' | 'arc'

const CACHES: Option<Cache>[] = [
  { value: 'lru', label: 'LRU' },
  { value: 'arc', label: 'ARC' },
]

const CACHE_HINT: Record<Cache, string> = {
  lru: '优先移除最久未使用的记录',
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
                change('使用推荐的 DNS 设置', (doc) => writeAt(doc, ['dns'], recommendedDns()))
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
        当前使用系统 DNS。应用推荐设置后启用内置 DNS 和加密查询。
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
      <TextRow
        path={dns('fake-ip-range')}
        label="Fake IP 地址范围"
        hint="用于分配 Fake IP 的 IPv4 网段"
      />
      {(ipv6 || range6.set) && (
        <TextRow
          path={dns('fake-ip-range6')}
          label="Fake IPv6 地址范围"
          hint="解析 IPv6 时用于分配 Fake IP 的 IPv6 网段"
          placeholder="不使用"
        />
      )}
      <ChoiceRow
        path={dns('fake-ip-filter-mode')}
        label="Fake IP 过滤模式"
        segmented
        options={FILTER_MODES}
        hint={(v) => FILTER_HINT[v]}
      />
      {filterMode === 'rule' ? (
        <ListRow
          path={dns('fake-ip-filter')}
          label="Fake IP 过滤规则"
          hint="按顺序匹配，例如 GEOSITE,cn,real-ip。可使用 MATCH,fake-ip 作为默认规则"
          // What there is without one are domains, which are no rules.
          def={[]}
          placeholder="添加，如 DOMAIN-SUFFIX,lan,real-ip"
          commas={false}
        />
      ) : (
        <ListRow
          path={dns('fake-ip-filter')}
          label={filterMode === 'whitelist' ? 'Fake IP 白名单' : 'Fake IP 黑名单'}
          hint="支持 +.lan、*.example.com，以及 geosite:cn、rule-set:名称"
          placeholder="添加，如 +.lan"
        />
      )}
    </>
  )
}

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
          label="增强模式"
          segmented
          options={MODES}
          hint={(v) => MODE_HINT[v]}
        />
        {mode === 'fake-ip' && <FakeIP />}
        <SwitchRow
          path={dns('ipv6')}
          label="解析 IPv6"
          hint="返回 IPv6 地址。网络不支持 IPv6 时保持关闭"
        />
        <TextRow
          path={dns('listen')}
          label="DNS 监听地址"
          hint="对其他设备提供 DNS 服务的监听地址，例如 0.0.0.0:1053"
          placeholder="未启用"
        />
      </Section>

      <Section id="dns.servers" title="DNS 服务器" description="并发查询组内服务器，采用首个响应">
        <ListRow
          path={dns('nameserver')}
          label="主 DNS 服务器"
          hint="用于未指定解析策略的域名"
          placeholder="添加，如 https://dns.alidns.com/dns-query"
        />
        <MapRow
          path={dns('nameserver-policy')}
          label="域名解析策略"
          hint="为指定的域名换用其他服务器。写得更精确的域名优先，geosite 等分类按顺序匹配"
          keyPlaceholder="geosite:cn 或 +.example.com"
          valuePlaceholder="服务器，多个用逗号分隔"
        />
        <ListRow
          path={dns('proxy-server-nameserver')}
          label="代理节点 DNS"
          hint="用于解析代理节点的域名，留空时遵循域名解析策略及主、回退 DNS 设置"
          placeholder="添加，如 https://doh.pub/dns-query"
        />
        <ListRow
          path={dns('direct-nameserver')}
          label="直连 DNS"
          hint="用于直连出口的域名解析，留空时遵循域名解析策略及主、回退 DNS 设置"
          placeholder="添加，如 system"
        />
        {direct.length > 0 && (
          <SwitchRow
            path={dns('direct-nameserver-follow-policy')}
            label="直连 DNS 遵循解析策略"
            hint="直连查询优先匹配「域名解析策略」"
          />
        )}
        <ListRow
          path={dns('default-nameserver')}
          label="默认 DNS 服务器"
          hint="用于解析上游 DNS 服务器的域名，须指定 IP 地址"
          placeholder="添加，如 223.5.5.5"
        />
        <ListRow
          path={dns('fallback')}
          label="回退 DNS 服务器"
          hint="主 DNS 解析结果符合回退条件时使用"
          placeholder="添加，如 https://1.1.1.1/dns-query"
        />
      </Section>

      <Section
        id="dns.fallback-filter"
        title="回退过滤"
        description="符合条件时采用回退 DNS 的解析结果"
        defaultOpen={fallback.length > 0}
      >
        {fallback.length === 0 && (
          <SectionNotice tone="info">尚未配置回退 DNS 服务器，过滤条件暂不生效。</SectionNotice>
        )}
        <SwitchRow
          path={dns('fallback-filter', 'geoip')}
          label="GeoIP 过滤"
          hint="IP 归属地不匹配时使用回退 DNS"
        />
        <TextRow
          path={dns('fallback-filter', 'geoip-code')}
          label="地区代码"
          hint="两位国家或地区代码"
        />
        <ListRow
          path={dns('fallback-filter', 'ipcidr')}
          label="回退 IP 网段"
          hint="解析结果位于指定网段时使用回退 DNS"
          placeholder="添加，如 240.0.0.0/4"
        />
        <ListRow
          path={dns('fallback-filter', 'domain')}
          label="回退域名"
          hint="匹配的域名仅使用回退 DNS"
          placeholder="添加，如 +.google.com"
        />
        <ListRow
          path={dns('fallback-filter', 'geosite')}
          label="回退分类"
          hint="这些 GeoSite 分类中的域名仅使用回退 DNS"
          placeholder="添加，如 gfw"
        />
      </Section>

      <Section defaultOpen={false} id="dns.behavior" title="查询行为">
        <SwitchRow
          path={dns('respect-rules')}
          label="遵循分流规则"
          hint="DNS 查询也按分流规则选择出口，减少 DNS 泄漏。需要同时填写「代理节点 DNS」"
        />
        <SwitchRow path={dns('use-hosts')} label="使用 Hosts" hint="先查「通用设置」中的 Hosts" />
        <SwitchRow path={dns('use-system-hosts')} label="使用系统 Hosts" hint="如 /etc/hosts" />
        <SwitchRow
          path={dns('prefer-h3')}
          label="DoH 优先使用 HTTP/3"
          hint="服务器支持时使用 HTTP/3 查询"
        />
        <ChoiceRow
          path={dns('cache-algorithm')}
          label="缓存算法"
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
