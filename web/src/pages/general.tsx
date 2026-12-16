import { KeyRoundIcon } from 'lucide-react'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'

import {
  ChoiceRow,
  CommitInput,
  FormPage,
  ListRow,
  MapRow,
  phrase,
  Row,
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
  commit,
  mapAt,
  readAt,
  useLocked,
  useSetting,
  writeAt,
  writeListAt,
  type Path,
} from '@/components/form/model'
import { checkCIDR, checkPort, isExposed } from '@/components/form/validate'
import { Button } from '@/components/ui/button'
import { Select, Switch, Tooltip, type Option } from '@/components/ui/menu'
import { keyOf } from '@/lib/yaml'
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

function usePortClash(): string | null {
  const doc = useDoc()
  return useMemo(() => {
    const users = new Map<number, string[]>()
    for (const p of PORTS) {
      const n = Number(readAt(doc, [p.key]))
      if (n > 0) users.set(n, [...(users.get(n) ?? []), p.label])
    }
    for (const [n, labels] of users)
      if (labels.length > 1) return `${labels.join('、')}端口冲突（${n}），请指定不同端口`
    return null
  }, [doc])
}

function Ports() {
  const clash = usePortClash()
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
      {clash && <SectionNotice tone="danger">{clash}</SectionNotice>}
    </Section>
  )
}

function Lan() {
  const allowLan = asBool(useSetting(['allow-lan']).value) ?? false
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
        <>
          <TextRow
            path={['bind-address']}
            label="监听地址"
            hint="使用 * 监听所有网卡，或指定网卡 IP 地址"
            placeholder="*"
          />
          <ListRow
            path={['lan-allowed-ips']}
            label="允许的设备"
            hint="只接受这些网段的设备连接"
            def={['0.0.0.0/0', '::/0']}
            placeholder="添加，如 192.168.0.0/16"
            validate={checkCIDR}
          />
          <ListRow
            path={['lan-disallowed-ips']}
            label="拒绝的设备"
            hint="优先于允许的设备"
            placeholder="添加，如 192.168.1.100/32"
            validate={checkCIDR}
          />
        </>
      )}
      <ListRow
        path={['authentication']}
        label="代理认证"
        hint="使用用户名和密码验证代理连接，格式为 用户名:密码"
        placeholder="添加，如 user:password"
        commas={false}
        validate={(s) => (s.includes(':') ? null : '请输入 用户名:密码')}
      />
      <ListRow
        path={['skip-auth-prefixes']}
        label="免认证的设备"
        hint="指定网段可免认证访问"
        placeholder="添加，如 127.0.0.1/8"
        validate={checkCIDR}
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

const FIND_PROCESS: Option<'strict' | 'always' | 'off'>[] = [
  { value: 'strict', label: '按需', hint: '仅在匹配进程规则时查询' },
  { value: 'always', label: '始终', hint: '查询所有连接的进程信息，功耗较高' },
  { value: 'off', label: '关闭', hint: '禁用进程查询和进程规则' },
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
      <SwitchRow
        path={['unified-delay']}
        label="统一延迟"
        def={false}
        hint="测速时排除握手耗时，便于比较不同协议的延迟"
      />
      <SwitchRow
        path={['tcp-concurrent']}
        label="TCP 并发"
        def={false}
        hint="并发连接多个 IP，采用首个成功的连接"
      />
      <ChoiceRow
        path={['find-process-mode']}
        label="进程匹配模式"
        def="strict"
        options={FIND_PROCESS}
        hint="用于匹配 PROCESS-NAME 等进程规则"
      />
      <TextRow
        path={['keep-alive-interval']}
        label="Keep-Alive 间隔"
        hint="TCP 保活探测的间隔，单位秒"
        placeholder="系统默认"
        number={{ min: 0 }}
      />
      <TextRow
        path={['keep-alive-idle']}
        label="Keep-Alive 空闲时间"
        hint="连接空闲多久后开始保活探测，单位秒"
        placeholder="系统默认"
        number={{ min: 0 }}
      />
      <SwitchRow
        path={['disable-keep-alive']}
        label="关闭 TCP Keep-Alive"
        def={false}
        hint="Android 上始终关闭"
      />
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
  const controller = asString(useSetting(['external-controller']).value)
  const secret = asString(useSetting(['secret']).value)
  const locked = useLocked()
  const open = controller !== '' && isExposed(controller) && secret === ''
  return (
    <Section
      defaultOpen={false}
      id="general.controller"
      setting="external-controller"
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
      {open && (
        <SectionNotice tone="danger">
          API 对外开放且未设置密钥，同一网络中的其他设备均可访问控制接口。请设置密钥或仅监听
          127.0.0.1。
        </SectionNotice>
      )}
      <TextRow
        path={['external-ui']}
        label="面板目录"
        hint="存放 Web 面板文件的目录，如 ui"
        placeholder="未启用"
      />
      <TextRow
        path={['external-ui-name']}
        label="面板子目录"
        hint="指定面板文件的安装子目录"
        placeholder="不使用"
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
      setting="profile"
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

const STACKS: Option<'mips' | 'mixed' | 'gvisor' | 'system'>[] = [
  { value: 'mips', label: 'mips', hint: 'Mihomo 自带的用户态网络栈' },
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
      <ChoiceRow path={tun('stack')} label="TUN 协议栈" def="mips" options={STACKS} />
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
      <TextRow path={tun('mtu')} label="MTU" placeholder="9000" number={{ min: 576, max: 65535 }} />
      <ListRow
        path={tun('route-exclude-address')}
        label="排除路由网段"
        hint="发往这些地址的流量不进入 TUN"
        placeholder="添加，如 192.168.0.0/16"
        validate={checkCIDR}
      />
    </Section>
  )
}

// Sniffer -------------------------------------------------------------------------

const PROTOCOLS = [
  { name: 'HTTP', hint: '从请求中读出 Host', ports: [80, '8080-8880'] },
  { name: 'TLS', hint: '从握手中读出 SNI', ports: [443, 8443] },
  { name: 'QUIC', hint: '从 QUIC 握手中读出 SNI', ports: [443, 8443] },
] as const

const OVERRIDE: Option<'inherit' | 'true' | 'false'>[] = [
  { value: 'inherit', label: '跟随全局' },
  { value: 'true', label: '改写' },
  { value: 'false', label: '不改写' },
]

const portValue = (s: string): string | number => (/^\d+$/.test(s) ? Number(s) : s)

function splitPorts(text: string): string[] {
  return text
    .split(/[\s,，]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

function SniffRow({ name, hint, ports }: (typeof PROTOCOLS)[number]) {
  const doc = useDoc()
  const locked = useLocked()
  const [error, setError] = useState<string | null>(null)
  // Mihomo reads these keys case-insensitively: keep the spelling the config uses.
  const key =
    mapAt(doc, ['sniffer', 'sniff'])
      ?.items.map((p) => keyOf(p.key))
      .find((k) => k.toUpperCase() === name) ?? null
  const path: Path = ['sniffer', 'sniff', key ?? name]
  const current = asList(readAt(doc, [...path, 'ports']))
  const override = asBool(readAt(doc, [...path, 'override-destination']))

  const toggle = (on: boolean) =>
    change(phrase(on ? '嗅探' : '不再嗅探', name), (d) => {
      if (on) writeListAt(d, [...path, 'ports'], [...ports])
      else writeAt(d, path, undefined)
    })

  const savePorts = (text: string): boolean => {
    const list = splitPorts(text)
    const bad = list.map(checkPort).find((p) => p !== null)
    if (bad) {
      setError(bad)
      return false
    }
    setError(null)
    change(`修改 ${name} 嗅探端口`, (d) => {
      // No ports means every port; the protocol itself stays on.
      if (list.length === 0) mapAt(d, path)?.delete('ports')
      else writeListAt(d, [...path, 'ports'], list.map(portValue))
    })
    return true
  }

  return (
    <Row
      inline
      label={name}
      hint={hint}
      error={error}
      below={
        key !== null && (
          <div className="grid gap-x-3 gap-y-2 sm:grid-cols-[minmax(0,1fr)_11rem]">
            <div className="grid gap-1">
              <span className="text-[11px] text-muted-foreground">端口</span>
              <CommitInput
                value={current.join(', ')}
                onCommit={savePorts}
                onRevert={() => setError(null)}
                placeholder="全部端口"
                disabled={locked}
                aria-label={`${name} 端口`}
              />
            </div>
            <div className="grid gap-1">
              <span className="text-[11px] text-muted-foreground">改写目标地址</span>
              <Select
                value={override === undefined ? 'inherit' : override ? 'true' : 'false'}
                onChange={(v) =>
                  commit(
                    [...path, 'override-destination'],
                    v === 'inherit' ? undefined : v === 'true',
                    `修改 ${name} 改写目标地址`,
                  )
                }
                options={OVERRIDE}
                size="sm"
                disabled={locked}
                aria-label={`${name} 改写目标地址`}
              />
            </div>
          </div>
        )
      }
    >
      <Switch
        checked={key !== null}
        disabled={locked}
        aria-label={phrase('嗅探', name)}
        onCheckedChange={toggle}
      />
    </Row>
  )
}

function Sniffer() {
  const sniffer = (...keys: string[]): Path => ['sniffer', ...keys]
  return (
    <Section
      defaultOpen={false}
      id="general.sniffer"
      setting="sniffer"
      title="域名嗅探"
      description="从连接内容中提取域名，用于域名分流"
      enable={{ path: sniffer('enable'), def: false, label: '域名嗅探' }}
    >
      {PROTOCOLS.map((p) => (
        <SniffRow key={p.name} {...p} />
      ))}
      <SwitchRow
        path={sniffer('override-destination')}
        label="改写目标地址"
        def
        hint="使用嗅探到的域名替换原始目标 IP"
      />
      <SwitchRow
        path={sniffer('force-dns-mapping')}
        label="嗅探 DNS 映射的连接"
        def
        hint="对已有 DNS 映射的连接再次嗅探"
      />
      <SwitchRow
        path={sniffer('parse-pure-ip')}
        label="嗅探纯 IP 连接"
        def
        hint="尝试嗅探无域名映射的连接"
      />
      <ListRow
        path={sniffer('force-domain')}
        label="强制嗅探域名"
        placeholder="添加，如 +.v2ex.com"
      />
      <ListRow
        path={sniffer('skip-domain')}
        label="跳过嗅探域名"
        hint="无需嗅探的域名，例如 Apple 推送服务"
        placeholder="添加，如 +.push.apple.com"
      />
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
  const autoUpdate = asBool(useSetting(['geo-auto-update']).value) ?? false
  return (
    <Section
      defaultOpen={false}
      id="general.geo"
      setting="geox-url"
      title="GEO 数据库"
      description="GEOIP、GEOSITE 等规则使用的数据库。Mio 负责下载和缓存，可在「规则库」查看状态。"
    >
      <SwitchRow
        path={['geodata-mode']}
        label="使用 GeoIP DAT 格式"
        def={false}
        hint="关闭时使用 MMDB 格式"
      />
      <ChoiceRow
        path={['geodata-loader']}
        label="GEO 文件加载模式"
        segmented
        def="memconservative"
        aliases={{ memc: 'memconservative' }}
        options={[
          { value: 'memconservative', label: '低内存' },
          { value: 'standard', label: '标准' },
        ]}
        hint={(v) => (v === 'standard' ? '一次读入整个文件，加载更快' : '按需读取，占用内存少')}
      />
      <ChoiceRow
        path={['geosite-matcher']}
        label="GeoSite 匹配方式"
        segmented
        def="succinct"
        aliases={{ hybrid: 'mph' }}
        options={[
          { value: 'succinct', label: 'succinct' },
          { value: 'mph', label: 'mph' },
        ]}
        hint={(v) => (v === 'mph' ? '匹配更快，占用更多内存' : '占用内存少')}
      />
      <SwitchRow
        path={['geo-auto-update']}
        label="自动更新"
        def={false}
        hint="设备定期从 Mio 下载最新的数据库"
      />
      {autoUpdate && (
        <TextRow
          path={['geo-update-interval']}
          label="更新间隔"
          hint="单位小时"
          placeholder="24"
          number={{ min: 1 }}
        />
      )}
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
      <SyntaxBanner />
      <Running />
      <Ports />
      <Lan />
      <Controller />
      <Profile />
      <Tun />
      <Sniffer />
      <Geo />
      <Hosts />
    </FormPage>
  )
}
