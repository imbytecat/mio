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
  ensureMapAt,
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
  { key: 'mixed-port', label: '混合端口', hint: 'HTTP 和 SOCKS5 共用，最常用' },
  { key: 'port', label: 'HTTP 端口', hint: '只接受 HTTP 代理' },
  { key: 'socks-port', label: 'SOCKS5 端口', hint: '只接受 SOCKS5 代理' },
  { key: 'redir-port', label: '透明代理端口', hint: 'Linux、macOS 上用防火墙重定向过来的流量' },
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
      if (labels.length > 1) return `${labels.join('、')}都用了端口 ${n}，只有一个能启动`
    return null
  }, [doc])
}

function Ports() {
  const clash = usePortClash()
  return (
    <Section id="general.ports" title="端口" description="代理入口监听的端口，留空表示不开启">
      {PORTS.map((p) => (
        <TextRow
          key={p.key}
          path={[p.key]}
          label={p.label}
          hint={p.hint}
          placeholder="不开启"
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
    <Section id="general.lan" title="局域网与认证" description="其他设备怎样连接这里的代理">
      <SwitchRow
        path={['allow-lan']}
        label="允许局域网连接"
        def={false}
        hint="其他设备可以用这台设备的 IP 和端口连接代理"
      />
      {allowLan && (
        <>
          <TextRow
            path={['bind-address']}
            label="监听地址"
            hint="* 表示所有网卡，也可以只填一个网卡的 IP"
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
        hint="连接代理需要用户名和密码，每项写成 用户名:密码"
        placeholder="添加，如 user:password"
        commas={false}
        validate={(s) => (s.includes(':') ? null : '格式是 用户名:密码')}
      />
      <ListRow
        path={['skip-auth-prefixes']}
        label="免认证的设备"
        hint="这些网段连接时不需要认证"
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
  global: '所有连接都走 GLOBAL 组选中的出口',
  direct: '所有连接都直连',
}

const LOG_LEVELS: Option<'debug' | 'info' | 'warning' | 'error' | 'silent'>[] = [
  { value: 'debug', label: 'debug', hint: '最详细，排查问题时用' },
  { value: 'info', label: 'info' },
  { value: 'warning', label: 'warning' },
  { value: 'error', label: 'error', hint: '只记录错误' },
  { value: 'silent', label: 'silent', hint: '不输出日志' },
]

const FIND_PROCESS: Option<'strict' | 'always' | 'off'>[] = [
  { value: 'strict', label: '按需', hint: '规则用到进程时才查找' },
  { value: 'always', label: '始终', hint: '每个连接都查找，更耗电' },
  { value: 'off', label: '关闭', hint: '不查找，进程规则不生效' },
]

function Running() {
  const fingerprint = useSetting(['global-client-fingerprint'])
  return (
    <Section id="general.running" title="运行">
      <ChoiceRow
        path={['mode']}
        label="出站模式"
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
        hint="测速时去掉握手耗时，不同协议的延迟更好比较"
      />
      <SwitchRow
        path={['tcp-concurrent']}
        label="TCP 并发连接"
        def={false}
        hint="域名有多个 IP 时同时连接，用最先连上的"
      />
      <ChoiceRow
        path={['find-process-mode']}
        label="查找进程"
        def="strict"
        options={FIND_PROCESS}
        hint="匹配 PROCESS-NAME 等规则需要知道连接来自哪个进程"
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
      {fingerprint.set && (
        <SectionNotice
          action={
            <Button
              size="xs"
              variant="outline"
              onClick={() =>
                commit(['global-client-fingerprint'], undefined, '删除 global-client-fingerprint')
              }
            >
              删除
            </Button>
          }
        >
          global-client-fingerprint 已在 Mihomo 1.19.35 移除，不再生效。请改在节点上设置
          client-fingerprint。
        </SectionNotice>
      )}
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
      id="general.controller"
      title="外部控制"
      description="供 Web 面板和其他工具控制 Mihomo"
    >
      <TextRow
        path={['external-controller']}
        label="API 地址"
        hint="如 127.0.0.1:9090，只填端口时监听所有网卡"
        placeholder="不开启"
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
                if (commit(['secret'], randomSecret(), '生成密钥'))
                  toast.success('已生成新密钥，点眼睛图标可以查看')
              }}
            >
              <KeyRoundIcon />
            </Button>
          </Tooltip>
        }
      />
      {open && (
        <SectionNotice tone="danger">
          API 对其他设备开放却没有密钥，同一网络里的任何人都能控制 Mihomo。请设置密钥，或只监听
          127.0.0.1。
        </SectionNotice>
      )}
      <TextRow
        path={['external-ui']}
        label="面板目录"
        hint="存放 Web 面板文件的目录，如 ui"
        placeholder="不开启"
      />
      <TextRow
        path={['external-ui-name']}
        label="面板子目录"
        hint="下载的面板放在面板目录下的这个子目录里"
        placeholder="不使用"
      />
      <TextRow
        path={['external-ui-url']}
        label="面板下载地址"
        hint="更新面板时下载的 zip"
        placeholder={UI_URL}
        wide
      />
      <ListRow
        path={['external-controller-cors', 'allow-origins']}
        label="允许跨域的网页"
        hint="哪些网页可以直接访问 API"
        def={['*']}
        placeholder="添加，如 https://metacubex.github.io"
      />
      <SwitchRow
        path={['external-controller-cors', 'allow-private-network']}
        label="允许私有网络访问"
        def
        hint="允许公网上的面板访问局域网里的 API"
      />
    </Section>
  )
}

function Profile() {
  return (
    <Section id="general.profile" title="重启后保留" description="Mihomo 重启后恢复这些状态">
      <SwitchRow
        path={['profile', 'store-selected']}
        label="策略组的选择"
        def
        hint="记住每个策略组手动选中的出口"
      />
      <SwitchRow
        path={['profile', 'store-fake-ip']}
        label="假 IP 映射"
        def={false}
        hint="保留域名和假 IP 的对应，重启后连接不中断"
      />
    </Section>
  )
}

// TUN -------------------------------------------------------------------------------

const STACKS: Option<'mips' | 'mixed' | 'gvisor' | 'system'>[] = [
  { value: 'mips', label: 'mips', hint: 'Mihomo 自带的用户态网络栈' },
  { value: 'mixed', label: 'mixed', hint: 'TCP 用 system，UDP 用 gVisor' },
  { value: 'gvisor', label: 'gvisor', hint: '用户态网络栈，兼容性好' },
  { value: 'system', label: 'system', hint: '系统网络栈，性能好' },
]

function Tun() {
  const tun = (...keys: string[]): Path => ['tun', ...keys]
  return (
    <Section
      id="general.tun"
      title="TUN"
      description="创建虚拟网卡接管系统流量，不用为每个应用设置代理"
      enable={{ path: tun('enable'), def: false, label: 'TUN' }}
    >
      <ChoiceRow path={tun('stack')} label="网络栈" def="mips" options={STACKS} />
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
        hint="把系统流量路由到 TUN 网卡"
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
        label="劫持 DNS"
        hint="发往这些地址的 DNS 查询交给 Mihomo，any:53 表示全部"
        def={['0.0.0.0:53']}
        placeholder="添加，如 any:53"
      />
      <TextRow path={tun('mtu')} label="MTU" placeholder="9000" number={{ min: 576, max: 65535 }} />
      <ListRow
        path={tun('route-exclude-address')}
        label="不经过 TUN 的网段"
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

/** The old `sniffing` + `port-whitelist` pair, still read when `sniff` is empty. */
function LegacySniffing() {
  const doc = useDoc()
  const legacy = asList(readAt(doc, ['sniffer', 'sniffing']))
  const whitelist = asList(readAt(doc, ['sniffer', 'port-whitelist']))
  const modern = (mapAt(doc, ['sniffer', 'sniff'])?.items.length ?? 0) > 0
  if (legacy.length === 0 || modern) return null
  const convert = () =>
    change('转换为新的嗅探写法', (d) => {
      for (const proto of legacy) {
        const path: Path = ['sniffer', 'sniff', proto.toUpperCase()]
        if (whitelist.length > 0) writeListAt(d, [...path, 'ports'], whitelist.map(portValue))
        else ensureMapAt(d, path)
      }
      writeAt(d, ['sniffer', 'sniffing'], undefined)
      writeAt(d, ['sniffer', 'port-whitelist'], undefined)
    })
  return (
    <SectionNotice
      action={
        <Button size="xs" variant="outline" onClick={convert}>
          转换
        </Button>
      }
    >
      在用旧写法 sniffing / port-whitelist（{legacy.join('、')}）。Mihomo
      还能读取，转换成新写法后可以按协议设置端口。
    </SectionNotice>
  )
}

function Sniffer() {
  const sniffer = (...keys: string[]): Path => ['sniffer', ...keys]
  return (
    <Section
      id="general.sniffer"
      title="域名嗅探"
      description="从连接内容里读出域名，只有 IP 的连接也能按域名分流"
      enable={{ path: sniffer('enable'), def: false, label: '域名嗅探' }}
    >
      <LegacySniffing />
      {PROTOCOLS.map((p) => (
        <SniffRow key={p.name} {...p} />
      ))}
      <SwitchRow
        path={sniffer('override-destination')}
        label="改写目标地址"
        def
        hint="用嗅探到的域名代替原来的 IP 去连接"
      />
      <SwitchRow
        path={sniffer('force-dns-mapping')}
        label="嗅探 DNS 映射的连接"
        def
        hint="已从 DNS 记录知道域名的连接也再嗅探一次"
      />
      <SwitchRow
        path={sniffer('parse-pure-ip')}
        label="嗅探纯 IP 连接"
        def
        hint="没有对应域名的连接也尝试嗅探"
      />
      <ListRow
        path={sniffer('force-domain')}
        label="总是嗅探的域名"
        placeholder="添加，如 +.v2ex.com"
      />
      <ListRow
        path={sniffer('skip-domain')}
        label="不嗅探的域名"
        hint="嗅探后会出问题的域名，如苹果推送"
        placeholder="添加，如 +.push.apple.com"
      />
    </Section>
  )
}

// GEO data -------------------------------------------------------------------------

// Where Mio gets each database when geox-url does not say (internal/mihomo/compile.go).
const GEOX = [
  {
    key: 'geoip',
    label: 'GeoIP dat 下载地址',
    def: 'https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geoip.dat',
  },
  {
    key: 'geosite',
    label: 'GeoSite 下载地址',
    def: 'https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geosite.dat',
  },
  {
    key: 'mmdb',
    label: 'GeoIP mmdb 下载地址',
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
      id="general.geo"
      title="GEO 数据"
      description="GEOIP、GEOSITE 等规则使用的数据库。设备从 Mio 下载，Mio 从下面的地址获取并缓存。"
    >
      <SwitchRow
        path={['geodata-mode']}
        label="GeoIP 使用 dat 格式"
        def={false}
        hint="关闭时使用 mmdb 格式"
      />
      <ChoiceRow
        path={['geodata-loader']}
        label="dat 加载方式"
        segmented
        def="memconservative"
        aliases={{ memc: 'memconservative' }}
        options={[
          { value: 'memconservative', label: '省内存' },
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
    <Section id="general.hosts" title="Hosts" description="自定义域名解析，优先于 DNS">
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
      <Ports />
      <Lan />
      <Running />
      <Controller />
      <Profile />
      <Tun />
      <Sniffer />
      <Geo />
      <Hosts />
    </FormPage>
  )
}
