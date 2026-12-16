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
  'fake-ip': '先返回假 IP，连接时再按域名匹配规则。连接最快，推荐。',
  'redir-host': '返回真实 IP，同时记下 IP 对应的域名，用来匹配规则。',
  normal: '只做普通解析，不记录域名。透明代理下按域名的规则可能匹配不到。',
}

type FilterMode = 'blacklist' | 'whitelist' | 'rule'

const FILTER_MODES: Option<FilterMode>[] = [
  { value: 'blacklist', label: '排除' },
  { value: 'whitelist', label: '仅限' },
  { value: 'rule', label: '规则' },
]

const FILTER_HINT: Record<FilterMode, string> = {
  blacklist: '列表里的域名不用假 IP，其余都用。',
  whitelist: '只有列表里的域名用假 IP。',
  rule: '逐条按规则决定用假 IP 还是真实 IP。',
}

function checkFilterRule(s: string): string | null {
  const parts = s.split(',').map((p) => p.trim().toLowerCase())
  if (parts.length < 2) return '规则格式：类型,内容,fake-ip 或 real-ip'
  if (!parts.includes('fake-ip') && !parts.includes('real-ip'))
    return '规则要以 fake-ip 或 real-ip 结尾'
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
              使用推荐设置
            </Button>
            <Button variant="outline" onClick={onManual}>
              手动设置
            </Button>
          </div>
        }
      >
        现在由系统解析域名。交给 Mihomo 解析后，可以用 fake-ip 让连接更快，并用加密 DNS 防止污染。
      </Empty>
      <div className="px-6 pb-8">
        <div className="mx-auto max-w-md rounded-lg bg-muted/50 px-4 py-3 text-xs leading-relaxed text-muted-foreground">
          <p className="mb-1 font-medium text-foreground">推荐设置包括</p>
          <ul className="list-disc space-y-0.5 pl-4">
            <li>fake-ip 模式，局域网、连通性检测和游戏联机的域名除外</li>
            <li>国内加密 DNS：阿里、腾讯 DoH</li>
            <li>被墙域名（geosite:gfw）交给 Cloudflare、Google DoH，查询按规则走代理</li>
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
        label="假 IP 网段"
        hint="假 IP 从这个 IPv4 网段里分配"
        placeholder="198.18.0.1/16"
        warn={checkIPv4CIDR}
      />
      <ChoiceRow
        path={dns('fake-ip-filter-mode')}
        label="假 IP 过滤方式"
        segmented
        def="blacklist"
        options={FILTER_MODES}
        hint={(v) => FILTER_HINT[v]}
      />
      {rules ? (
        <ListRow
          path={dns('fake-ip-filter')}
          label="假 IP 规则"
          hint="从上到下匹配，如 GEOSITE,cn,real-ip，最后用 MATCH,fake-ip 兜底"
          placeholder="添加，如 DOMAIN-SUFFIX,lan,real-ip"
          commas={false}
          validate={checkFilterRule}
          notice={
            !filter.set && (
              <Notice tone="danger">
                规则方式必须自己写规则：不写时 Mihomo 会把默认的域名列表当规则读取，配置无法加载。
              </Notice>
            )
          }
        />
      ) : (
        <ListRow
          path={dns('fake-ip-filter')}
          label={filterMode === 'whitelist' ? '使用假 IP 的域名' : '不用假 IP 的域名'}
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
        description="由 Mihomo 解析域名，代替系统 DNS"
        enable={{ path: dns('enable'), def: false, label: 'DNS' }}
      >
        <ChoiceRow
          path={dns('enhanced-mode')}
          label="解析模式"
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
          label="DNS 服务"
          hint="让其他设备把 DNS 指向这里，如 0.0.0.0:1053"
          placeholder="不开启"
        />
      </Section>

      <Section
        id="dns.servers"
        title="DNS 服务器"
        description="同一组的服务器同时查询，用最快的结果"
      >
        <ListRow
          path={dns('nameserver')}
          label="主要服务器"
          hint="大部分查询使用这里的服务器"
          def={DEFAULT_NAMESERVER}
          placeholder="添加，如 https://dns.alidns.com/dns-query"
          validate={checkServer}
        />
        <MapRow
          path={dns('nameserver-policy')}
          label="指定域名的服务器"
          hint="匹配的域名改用指定的服务器，按顺序匹配"
          keyPlaceholder="geosite:cn 或 +.example.com"
          valuePlaceholder="服务器，多个用逗号分隔"
          validateValue={checkServer}
        />
        <ListRow
          path={dns('proxy-server-nameserver')}
          label="解析代理节点"
          hint="解析节点服务器自身的域名，留空时使用主要服务器"
          placeholder="添加，如 https://doh.pub/dns-query"
          validate={checkServer}
          notice={
            needsProxyServer && (
              <Notice tone="danger">
                已开启「查询遵循规则」，这里至少要有一个服务器，否则配置无法加载。
              </Notice>
            )
          }
        />
        <ListRow
          path={dns('direct-nameserver')}
          label="直连查询"
          hint="直连出站解析域名时使用，留空时使用主要服务器"
          placeholder="添加，如 system"
          validate={checkServer}
        />
        {direct.length > 0 && (
          <SwitchRow
            path={dns('direct-nameserver-follow-policy')}
            label="直连也按域名指定"
            def={false}
            hint="直连查询也先匹配「指定域名的服务器」"
          />
        )}
        <ListRow
          path={dns('default-nameserver')}
          label="基础 DNS"
          hint="用来解析上面这些服务器自身的域名，只能写 IP"
          def={DEFAULT_BOOTSTRAP}
          placeholder="添加，如 223.5.5.5"
          validate={checkIPServer}
        />
        <ListRow
          path={dns('fallback')}
          label="备用服务器"
          hint="主要服务器的结果被判定为受污染时，改用这里的结果"
          placeholder="添加，如 https://1.1.1.1/dns-query"
          validate={checkServer}
        />
      </Section>

      <Section
        id="dns.fallback-filter"
        title="污染判定"
        description="满足条件时改用备用服务器的结果"
        defaultOpen={fallback.length > 0}
      >
        {fallback.length === 0 && (
          <SectionNotice tone="info">没有设置备用服务器，这里的设置不会生效。</SectionNotice>
        )}
        <SwitchRow
          path={dns('fallback-filter', 'geoip')}
          label="按 IP 归属地判断"
          def
          hint="结果不在下面的地区时视为受污染"
        />
        <TextRow
          path={dns('fallback-filter', 'geoip-code')}
          label="地区代码"
          hint="两位国家或地区代码"
          placeholder="CN"
        />
        <ListRow
          path={dns('fallback-filter', 'ipcidr')}
          label="受污染的 IP 段"
          hint="结果落在这些网段时视为受污染"
          placeholder="添加，如 240.0.0.0/4"
          validate={checkCIDR}
        />
        <ListRow
          path={dns('fallback-filter', 'domain')}
          label="只用备用服务器的域名"
          hint="这些域名直接查询备用服务器"
          placeholder="添加，如 +.google.com"
        />
        <ListRow
          path={dns('fallback-filter', 'geosite')}
          label="只用备用服务器的 GeoSite"
          hint="Mihomo 计划移除这一项，建议改用「指定域名的服务器」"
          placeholder="添加，如 gfw"
        />
      </Section>

      <Section defaultOpen={false} id="dns.behavior" title="查询行为">
        <SwitchRow
          path={dns('respect-rules')}
          label="查询遵循规则"
          def={false}
          hint="DNS 查询也按分流规则选择出口，减少 DNS 泄漏"
          notice={
            needsProxyServer && (
              <Notice tone="danger">
                需要同时设置「解析代理节点」的服务器，否则配置无法加载。
              </Notice>
            )
          }
        />
        <SwitchRow
          path={dns('use-hosts')}
          label="使用配置里的 hosts"
          def
          hint="先查「通用设置」中的 Hosts"
        />
        <SwitchRow
          path={dns('use-system-hosts')}
          label="使用系统 hosts 文件"
          def
          hint="如 /etc/hosts"
        />
        <SwitchRow
          path={dns('prefer-h3')}
          label="DoH 优先用 HTTP/3"
          def={false}
          hint="服务器支持时用 HTTP/3 查询"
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
          hint={(v) => (v === 'arc' ? '自适应缓存，命中率更高' : '先淘汰最久没用的记录')}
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
