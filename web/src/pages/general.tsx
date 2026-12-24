import { KeyRoundIcon } from 'lucide-react'
import { toast } from 'sonner'

import {
  ChoiceRow,
  ListRow,
  MapRow,
  phrase,
  Row,
  Section,
  SectionNotice,
  SwitchRow,
  TextRow,
} from '@/components/form/fields'
import { commit, mapAt, useLocked, useSetting, type Path } from '@/components/form/model'
import { FormPage, PageProblems } from '@/components/form/page'
import { Button } from '@/components/ui/button'
import { Switch, Tooltip, type Option } from '@/components/ui/menu'
import { bool, keyOf } from '@/lib/yaml'
import { useDoc } from '@/store/editor'

const PORT = { min: 0, max: 65535 }

// Ports ---------------------------------------------------------------------------

const PORTS = [
  { key: 'mixed-port', label: '混合端口', hint: '同时支持 HTTP 和 SOCKS5' },
  { key: 'port', label: 'HTTP 端口', hint: '只接受 HTTP 代理' },
  { key: 'socks-port', label: 'SOCKS5 端口', hint: '只接受 SOCKS5 代理' },
  { key: 'redir-port', label: '透明代理端口', hint: '接收 Linux 和 macOS 防火墙重定向的流量' },
  { key: 'tproxy-port', label: 'TProxy 端口', hint: 'Linux 上的 TProxy 透明代理' },
] as const

function Ports() {
  return (
    <Section id="general.ports" title="端口" description="留空表示禁用对应的监听端口">
      {PORTS.map((p) => (
        <TextRow
          key={p.key}
          path={[p.key]}
          label={p.label}
          hint={p.hint}
          placeholder="未启用"
          number={PORT}
        />
      ))}
    </Section>
  )
}

function Lan() {
  const allowLan = bool(useSetting(['allow-lan']).value)
  return (
    <Section
      defaultOpen={false}
      id="general.lan"
      title="局域网与认证"
      description="局域网访问范围和身份验证"
    >
      <SwitchRow
        path={['allow-lan']}
        label="允许局域网连接"
        def={false}
        hint="允许局域网设备通过本机 IP 地址和端口访问代理"
      />
      {allowLan && (
        <TextRow
          path={['bind-address']}
          label="监听地址"
          hint="使用 * 监听所有网卡，或指定网卡 IP 地址"
          placeholder="*"
        />
      )}
      <ListRow
        path={['authentication']}
        label="代理认证"
        hint="使用用户名和密码验证代理连接，格式为 用户名:密码"
        placeholder="添加，如 user:password"
        commas={false}
      />
    </Section>
  )
}

function Outgoing() {
  return (
    <Section
      defaultOpen={false}
      id="general.outgoing"
      title="出站连接"
      description="上网使用的网卡和路由标记"
    >
      <TextRow
        path={['interface-name']}
        label="出口网卡"
        hint="留空时自动选择"
        placeholder="自动"
      />
      <TextRow
        path={['routing-mark']}
        label="路由标记"
        hint="仅限 Linux，给发出的连接打上标记，配合策略路由使用"
        placeholder="不使用"
        number={{ min: 0 }}
      />
    </Section>
  )
}

// Running ---------------------------------------------------------------------

type Mode = 'rule' | 'global' | 'direct'

const MODE_HINT: Record<Mode, string> = {
  rule: '按规则分流',
  global: '所有连接均使用 GLOBAL 策略组的当前出口',
  direct: '所有连接都直连',
}

const LOG_LEVELS: Option<'debug' | 'info' | 'warning' | 'error' | 'silent'>[] = [
  { value: 'debug', label: 'debug', hint: '详细调试信息' },
  { value: 'info', label: 'info' },
  { value: 'warning', label: 'warning' },
  { value: 'error', label: 'error', hint: '只记录错误' },
  { value: 'silent', label: 'silent', hint: '不输出日志' },
]

function Running() {
  return (
    <Section id="general.running" title="运行">
      <ChoiceRow
        path={['mode']}
        label="运行模式"
        segmented
        def="rule"
        options={[
          { value: 'rule', label: '规则' },
          { value: 'global', label: '全局' },
          { value: 'direct', label: '直连' },
        ]}
        hint={(v: Mode) => MODE_HINT[v]}
      />
      <ChoiceRow path={['log-level']} label="日志级别" def="info" options={LOG_LEVELS} />
      <SwitchRow path={['ipv6']} label="IPv6" def hint="关闭后不使用 IPv6 地址连接" />
    </Section>
  )
}

// External control --------------------------------------------------------------

function randomSecret(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
}

const UI_URL = 'https://github.com/MetaCubeX/metacubexd/archive/refs/heads/gh-pages.zip'

function Controller() {
  const locked = useLocked()
  return (
    <Section
      defaultOpen={false}
      id="general.controller"
      title="外部控制器"
      description="通过 RESTful API 管理代理服务"
    >
      <TextRow
        path={['external-controller']}
        label="API 监听地址"
        hint="例如 127.0.0.1:9090。仅指定端口时监听所有网卡"
        placeholder="未启用"
      />
      <TextRow
        path={['secret']}
        label="密钥"
        hint="访问 API 时需要提供"
        placeholder="不需要密钥"
        secret
        aside={
          <Tooltip content="生成随机密钥">
            <Button
              variant="outline"
              size="icon-sm"
              aria-label="生成随机密钥"
              disabled={locked}
              onClick={() => {
                if (commit(['secret'], randomSecret(), '生成密钥')) toast.success('已生成新密钥')
              }}
            >
              <KeyRoundIcon />
            </Button>
          </Tooltip>
        }
      />
      <TextRow
        path={['external-ui']}
        label="面板目录"
        hint="存放 Web 面板文件的目录，如 ui"
        placeholder="未启用"
      />
      <TextRow
        path={['external-ui-url']}
        label="面板下载地址"
        hint="面板更新包地址（ZIP）"
        placeholder={UI_URL}
        wide
      />
      <ListRow
        path={['external-controller-cors', 'allow-origins']}
        label="允许的跨域来源"
        hint="允许访问 API"
        def={['*']}
        placeholder="添加，如 https://metacubex.github.io"
      />
      <SwitchRow
        path={['external-controller-cors', 'allow-private-network']}
        label="允许私有网络访问"
        def
        hint="允许公网面板访问局域网中的 API"
      />
    </Section>
  )
}

function Profile() {
  return (
    <Section
      defaultOpen={false}
      id="general.profile"
      title="缓存设置"
      description="重启后恢复已保存的状态"
    >
      <SwitchRow
        path={['profile', 'store-selected']}
        label="保存策略组选择"
        def
        hint="保存各策略组手动选择的出口"
      />
      <SwitchRow
        path={['profile', 'store-fake-ip']}
        label="保存 Fake IP 映射"
        def={false}
        hint="保留域名与 Fake IP 的映射关系"
      />
    </Section>
  )
}

// TUN -------------------------------------------------------------------------------

const STACKS: Option<'' | 'mixed' | 'gvisor' | 'system'>[] = [
  { value: '', label: '自动', hint: '由客户端选择' },
  { value: 'mixed', label: 'mixed', hint: 'TCP 使用 system，UDP 使用 gVisor' },
  { value: 'gvisor', label: 'gvisor', hint: '用户态网络栈，兼容性好' },
  { value: 'system', label: 'system', hint: '系统网络栈，性能好' },
]

function Tun() {
  const tun = (...keys: string[]): Path => ['tun', ...keys]
  return (
    <Section
      defaultOpen={false}
      id="general.tun"
      title="TUN"
      description="通过虚拟网卡接管系统流量"
      enable={{ path: tun('enable'), def: false, label: 'TUN' }}
    >
      <ChoiceRow path={tun('stack')} label="TUN 协议栈" def="" options={STACKS} />
      <TextRow
        path={tun('device')}
        label="网卡名称"
        hint="macOS 上需要以 utun 开头"
        placeholder="自动"
      />
      <SwitchRow
        path={tun('auto-route')}
        label="自动设置路由"
        def
        hint="将系统流量路由至 TUN 网卡"
      />
      <SwitchRow
        path={tun('auto-redirect')}
        label="自动重定向"
        def={false}
        hint="仅 Linux：用 nftables 转发 TCP，性能更好"
      />
      <SwitchRow
        path={tun('auto-detect-interface')}
        label="自动识别出口网卡"
        def
        hint="避免流量绕回 TUN 形成回环"
      />
      <SwitchRow
        path={tun('strict-route')}
        label="严格路由"
        def={false}
        hint="阻止流量绕过 TUN，可能影响局域网访问"
      />
      <ListRow
        path={tun('dns-hijack')}
        label="DNS 劫持"
        hint="将匹配的请求转发至内置 DNS。any:53 匹配任意目标的 53 端口"
        def={['0.0.0.0:53']}
        placeholder="添加，如 any:53"
      />
      <TextRow path={tun('mtu')} label="MTU" placeholder="9000" number={{ min: 68, max: 65535 }} />
      <ListRow
        path={tun('route-exclude-address')}
        label="排除路由网段"
        hint="发往这些地址的流量不进入 TUN"
        placeholder="添加，如 192.168.0.0/16"
      />
    </Section>
  )
}

// Sniffer -------------------------------------------------------------------------

const PROTOCOLS = [
  { name: 'HTTP', hint: '从请求中读出 Host' },
  { name: 'TLS', hint: '从握手中读出 SNI' },
  { name: 'QUIC', hint: '从 QUIC 握手中读出 SNI' },
]

function Sniffer() {
  const doc = useDoc()
  const locked = useLocked()
  // Read regardless of case: keep the spelling the config uses.
  const used = mapAt(doc, ['sniffer', 'sniff'])?.items.map((p) => keyOf(p.key)) ?? []
  const enabled = bool(useSetting(['sniffer', 'enable']).value)
  return (
    <Section
      defaultOpen={false}
      id="general.sniffer"
      title="域名嗅探"
      description="从连接内容中提取域名，用于域名分流"
      enable={{ path: ['sniffer', 'enable'], def: false, label: '域名嗅探' }}
    >
      {PROTOCOLS.map(({ name, hint }) => {
        const key = used.find((k) => k.toUpperCase() === name)
        const path = ['sniffer', 'sniff', key ?? name]
        return (
          <Row key={name} path={path} inline label={name} hint={hint}>
            <Switch
              checked={key !== undefined}
              disabled={locked}
              aria-label={phrase('嗅探', name)}
              onCheckedChange={(on) =>
                commit(path, on ? {} : undefined, phrase(on ? '嗅探' : '不再嗅探', name))
              }
            />
          </Row>
        )
      })}
      {enabled && used.length === 0 && (
        <SectionNotice>还没有选择协议，域名嗅探不会生效。</SectionNotice>
      )}
    </Section>
  )
}

// GEO data -------------------------------------------------------------------------

// Where Mio gets each database when geox-url does not say (internal/profile/compile.go).
const GEOX = [
  {
    key: 'geoip',
    label: 'GeoIP（DAT）下载地址',
    def: 'https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geoip.dat',
  },
  {
    key: 'geosite',
    label: 'GeoSite 下载地址',
    def: 'https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geosite.dat',
  },
  {
    key: 'mmdb',
    label: 'GeoIP（MMDB）下载地址',
    def: 'https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geoip.metadb',
  },
  {
    key: 'asn',
    label: 'ASN 下载地址',
    def: 'https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/GeoLite2-ASN.mmdb',
  },
]

function Geo() {
  return (
    <Section
      defaultOpen={false}
      id="general.geo"
      title="GEO 数据库"
      description="GEOIP、GEOSITE 等规则使用的数据库。Mio 负责下载和缓存，可在「规则库」查看状态。"
    >
      {GEOX.map((g) => (
        <TextRow key={g.key} path={['geox-url', g.key]} label={g.label} placeholder={g.def} wide />
      ))}
    </Section>
  )
}

function Hosts() {
  return (
    <Section
      defaultOpen={false}
      id="general.hosts"
      title="Hosts"
      description="自定义域名解析，优先于 DNS"
    >
      <MapRow
        path={['hosts']}
        label="域名映射"
        hint="支持 *.example.com 和 +.example.com，多个 IP 用逗号分隔"
        keyPlaceholder="域名，如 router.lan"
        valuePlaceholder="IP 或域名"
      />
    </Section>
  )
}

export function GeneralPage() {
  return (
    <FormPage>
      <PageProblems address="general" />
      <Running />
      <Ports />
      <Lan />
      <Outgoing />
      <Controller />
      <Profile />
      <Tun />
      <Sniffer />
      <Geo />
      <Hosts />
    </FormPage>
  )
}
