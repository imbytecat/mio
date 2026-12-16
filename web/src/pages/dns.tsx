import { GlobeIcon } from 'lucide-react'
import { useState } from 'react'
import type { YAMLMap } from 'yaml'

import {
  ChoiceRow,
  FormPage,
  ListRow,
  MapRow,
  Notice,
  Section,
  SectionNotice,
  SwitchRow,
  SyntaxBanner,
  TextRow,
} from '@/components/form/fields'
import {
  asBool,
  asList,
  asString,
  change,
  hasKey,
  useLocked,
  useSetting,
  writeAt,
  type Path,
} from '@/components/form/model'
import { checkCIDR, checkIPServer, checkIPv4CIDR, checkServer } from '@/components/form/validate'
import { Button } from '@/components/ui/button'
import type { Option } from '@/components/ui/menu'
import { Card, Empty } from '@/components/ui/misc'
import type { Doc } from '@/lib/yaml'
import { useDoc } from '@/store/editor'

const dns = (...keys: string[]): Path => ['dns', ...keys]

// Mihomo 1.19's defaults, used while a key is not set.
const DEFAULT_NAMESERVER = ['https://doh.pub/dns-query', 'tls://223.5.5.5:853']
const DEFAULT_BOOTSTRAP = ['114.114.114.114', '223.5.5.5', '8.8.8.8', '1.0.0.1']
const DEFAULT_FAKE_IP_FILTER = ['dns.msftncsi.com', 'www.msftncsi.com', 'www.msftconnecttest.com']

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

function checkFilterRule(s: string): string | null {
  const parts = s.split(',').map((p) => p.trim().toLowerCase())
  if (parts.length < 2) return '规则格式：类型,内容,fake-ip 或 real-ip'
  if (!parts.includes('fake-ip') && !parts.includes('real-ip'))
    return '规则须以 fake-ip 或 real-ip 结尾'
  return null
}

// The recommended block, the same as in Mio's recommended template.
const DOMESTIC = ['https://dns.alidns.com/dns-query', 'https://doh.pub/dns-query']
const FOREIGN = ['https://1.1.1.1/dns-query#RULES', 'https://8.8.8.8/dns-query#RULES']
const RECOMMENDED_FILTER = [
  '+.localhost',
  '+.local',
  '+.lan',
  '*.msftncsi.com',
  '*.msftconnecttest.com',
  'localhost.sec.qq.com',
  'localhost.ptlogin2.qq.com',
  'localhost.work.weixin.qq.com',
  'localhost.weixin.qq.com',
  '+.stun.*.*',
  '+.stun.*.*.*',
  '+.stun.*.*.*.*',
  '+.stun.*.*.*.*.*',
  'lens.l.google.com',
  '+.stun.playstation.net',
  '*.n.n.srv.nintendo.net',
  'xbox.*.*.microsoft.com',
  '*.*.xboxlive.com',
]

function addRecommended(doc: Doc) {
  const inline = (items: string[]) => doc.createNode(items, { flow: true })
  const block = doc.createNode({
    enable: true,
    ipv6: false,
    'use-hosts': true,
    'enhanced-mode': 'fake-ip',
    'fake-ip-range': '198.18.0.1/16',
    'fake-ip-filter': RECOMMENDED_FILTER,
  }) as YAMLMap
  block.set('default-nameserver', inline(['114.114.114.114', '223.5.5.5', '119.29.29.29']))
  block.set('nameserver', inline(DOMESTIC))
  block.set('proxy-server-nameserver', inline(DOMESTIC))
  const policy = doc.createNode({}) as YAMLMap
  policy.set(doc.createNode('geosite:gfw'), inline(FOREIGN))
  block.set('nameserver-policy', policy)
  writeAt(doc, ['dns'], block)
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
            <Button disabled={locked} onClick={() => change('使用推荐的 DNS 设置', addRecommended)}>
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
  const filterMode = (asString(useSetting(dns('fake-ip-filter-mode')).value).toLowerCase() ||
    'blacklist') as FilterMode
  const filter = useSetting(dns('fake-ip-filter'))
  const rules = filterMode === 'rule'
  return (
    <>
      <TextRow
        path={dns('fake-ip-range')}
        label="Fake IP 地址范围"
        hint="用于分配 Fake IP 的 IPv4 网段"
        placeholder="198.18.0.1/16"
        warn={checkIPv4CIDR}
      />
      <ChoiceRow
        path={dns('fake-ip-filter-mode')}
        label="Fake IP 过滤模式"
        segmented
        def="blacklist"
        options={FILTER_MODES}
        hint={(v) => FILTER_HINT[v]}
      />
      {rules ? (
        <ListRow
          path={dns('fake-ip-filter')}
          label="Fake IP 过滤规则"
          hint="按顺序匹配，例如 GEOSITE,cn,real-ip。可使用 MATCH,fake-ip 作为默认规则"
          placeholder="添加，如 DOMAIN-SUFFIX,lan,real-ip"
          commas={false}
          validate={checkFilterRule}
          notice={
            !filter.set && <Notice tone="danger">规则模式下必须指定 Fake IP 过滤规则。</Notice>
          }
        />
      ) : (
        <ListRow
          path={dns('fake-ip-filter')}
          label={filterMode === 'whitelist' ? 'Fake IP 白名单' : 'Fake IP 黑名单'}
          hint="支持 +.lan、*.example.com，以及 geosite:cn、rule-set:名称"
          placeholder="添加，如 +.lan"
          def={DEFAULT_FAKE_IP_FILTER}
        />
      )}
    </>
  )
}

function Form() {
  const mode = (asString(useSetting(dns('enhanced-mode')).value).toLowerCase() ||
    'redir-host') as Mode
  const respect = asBool(useSetting(dns('respect-rules')).value) ?? false
  const proxyServers = asList(useSetting(dns('proxy-server-nameserver')).value)
  const direct = asList(useSetting(dns('direct-nameserver')).value)
  const fallback = asList(useSetting(dns('fallback')).value)
  const needsProxyServer = respect && proxyServers.length === 0

  return (
    <>
      <Section
        id="dns.basic"
        title="DNS"
        description="使用内置 DNS 解析域名"
        enable={{ path: dns('enable'), def: false, label: 'DNS' }}
      >
        <ChoiceRow
          path={dns('enhanced-mode')}
          label="增强模式"
          segmented
          def="redir-host"
          options={MODES}
          hint={(v) => MODE_HINT[v]}
        />
        {mode === 'fake-ip' && <FakeIP />}
        <SwitchRow
          path={dns('ipv6')}
          label="解析 IPv6"
          def={false}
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
          def={DEFAULT_NAMESERVER}
          placeholder="添加，如 https://dns.alidns.com/dns-query"
          validate={checkServer}
        />
        <MapRow
          path={dns('nameserver-policy')}
          label="域名解析策略"
          hint="按顺序匹配域名并指定 DNS 服务器"
          keyPlaceholder="geosite:cn 或 +.example.com"
          valuePlaceholder="服务器，多个用逗号分隔"
          validateValue={checkServer}
        />
        <ListRow
          path={dns('proxy-server-nameserver')}
          label="代理节点 DNS"
          hint="用于解析代理节点的域名，留空时遵循域名解析策略及主、回退 DNS 设置"
          placeholder="添加，如 https://doh.pub/dns-query"
          validate={checkServer}
          notice={
            needsProxyServer && (
              <Notice tone="danger">
                已启用「遵循路由规则」，请至少指定一个代理节点 DNS 服务器。
              </Notice>
            )
          }
        />
        <ListRow
          path={dns('direct-nameserver')}
          label="直连 DNS"
          hint="用于直连出口的域名解析，留空时遵循域名解析策略及主、回退 DNS 设置"
          placeholder="添加，如 system"
          validate={checkServer}
        />
        {direct.length > 0 && (
          <SwitchRow
            path={dns('direct-nameserver-follow-policy')}
            label="直连 DNS 遵循解析策略"
            def={false}
            hint="直连查询优先匹配「域名解析策略」"
          />
        )}
        <ListRow
          path={dns('default-nameserver')}
          label="默认 DNS 服务器"
          hint="用于解析上游 DNS 服务器的域名，须指定 IP 地址"
          def={DEFAULT_BOOTSTRAP}
          placeholder="添加，如 223.5.5.5"
          validate={checkIPServer}
        />
        <ListRow
          path={dns('fallback')}
          label="回退 DNS 服务器"
          hint="主 DNS 解析结果符合回退条件时使用"
          placeholder="添加，如 https://1.1.1.1/dns-query"
          validate={checkServer}
        />
      </Section>

      <Section
        id="dns.fallback-filter"
        setting="dns.fallback-filter"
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
          def
          hint="IP 归属地不匹配时使用回退 DNS"
        />
        <TextRow
          path={dns('fallback-filter', 'geoip-code')}
          label="地区代码"
          hint="两位国家或地区代码"
          placeholder="CN"
        />
        <ListRow
          path={dns('fallback-filter', 'ipcidr')}
          label="回退 IP 网段"
          hint="解析结果位于指定网段时使用回退 DNS"
          placeholder="添加，如 240.0.0.0/4"
          validate={checkCIDR}
        />
        <ListRow
          path={dns('fallback-filter', 'domain')}
          label="回退域名"
          hint="匹配的域名仅使用回退 DNS"
          placeholder="添加，如 +.google.com"
        />
      </Section>

      <Section defaultOpen={false} id="dns.behavior" title="查询行为">
        <SwitchRow
          path={dns('respect-rules')}
          label="遵循路由规则"
          def={false}
          hint="DNS 查询也按分流规则选择出口，减少 DNS 泄漏"
          notice={
            needsProxyServer && (
              <Notice tone="danger">请同时配置「代理节点 DNS」，否则配置无法加载。</Notice>
            )
          }
        />
        <SwitchRow
          path={dns('use-hosts')}
          label="使用 Hosts"
          def
          hint="先查「通用设置」中的 Hosts"
        />
        <SwitchRow path={dns('use-system-hosts')} label="使用系统 Hosts" def hint="如 /etc/hosts" />
        <SwitchRow
          path={dns('prefer-h3')}
          label="DoH 优先使用 HTTP/3"
          def={false}
          hint="服务器支持时使用 HTTP/3 查询"
        />
        <ChoiceRow
          path={dns('cache-algorithm')}
          label="缓存算法"
          segmented
          def="lru"
          options={[
            { value: 'lru', label: 'LRU' },
            { value: 'arc', label: 'ARC' },
          ]}
          hint={(v) => (v === 'arc' ? '自适应缓存，命中率更高' : '优先移除最久未访问的记录')}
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
      <SyntaxBanner />
      {exists || manual ? <Form /> : <Intro onManual={() => setManual(true)} />}
    </FormPage>
  )
}
