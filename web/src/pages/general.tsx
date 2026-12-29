import { KeyRoundIcon } from 'lucide-react'
import { Fragment } from 'react'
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
import { commit, mapAt, useSetting, type Path } from '@/components/form/model'
import { FormPage, PageProblems } from '@/components/form/page'
import { Button } from '@/components/ui/button'
import { Switch, Tooltip, type Option } from '@/components/ui/menu'
import { bool, keyOf } from '@/lib/yaml/values'
import { useDoc, useLocked } from '@/store/editor'

const PORT = { min: 0, max: 65535 }

// Ports ---------------------------------------------------------------------------

const PORTS = [
  { key: 'mixed-port', label: '混合端口', hint: '同时支持 HTTP 和 SOCKS5' },
  { key: 'port', label: 'HTTP 端口', hint: '仅支持 HTTP 代理' },
  { key: 'socks-port', label: 'SOCKS5 端口', hint: '仅支持 SOCKS5 代理' },
  { key: 'redir-port', label: 'Redir 端口', hint: '接收 Linux 和 macOS 防火墙重定向的流量' },
  { key: 'tproxy-port', label: 'TProxy 端口', hint: 'Linux 透明代理（TProxy）' },
] as const

function Ports() {
  return (
    <Section id="general.ports" title="端口">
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
  const login = useSetting(['authentication']).value
  return (
    <Section defaultOpen={false} id="general.lan" title="局域网与认证">
      <SwitchRow
        path={['allow-lan']}
        label="允许局域网连接"
        hint="局域网中的其他设备可使用本机代理"
      />
      {allowLan && (
        <>
          <TextRow path={['bind-address']} label="监听地址" hint="* 表示监听所有网卡" />
          <ListRow
            path={['lan-allowed-ips']}
            label="允许的网段"
            hint="仅允许这些网段的设备连接"
            placeholder="添加，例如 192.168.0.0/16"
          />
          <ListRow
            path={['lan-disallowed-ips']}
            label="禁止的网段"
            hint="优先级高于允许的网段"
            placeholder="添加，例如 192.168.1.100/32"
          />
        </>
      )}
      <ListRow
        path={['authentication']}
        label="代理认证"
        hint="连接代理时验证用户名和密码"
        placeholder="添加，例如 user:password"
        commas={false}
      />
      {login !== undefined && (
        <ListRow
          path={['skip-auth-prefixes']}
          label="免认证的网段"
          hint="来自这些网段的连接无需认证"
          placeholder="添加，例如 127.0.0.1/8"
        />
      )}
    </Section>
  )
}

function Connecting() {
  const silent = bool(useSetting(['disable-keep-alive']).value)
  return (
    <Section
      defaultOpen={false}
      id="general.connecting"
      title="连接"
      description="延迟、出口网卡和 TCP 保活"
    >
      <SwitchRow
        path={['unified-delay']}
        label="统一延迟"
        hint="测试延迟时排除握手耗时，便于比较不同协议"
      />
      <SwitchRow
        path={['tcp-concurrent']}
        label="TCP 并发"
        hint="同时连接域名解析出的所有 IP，使用最先成功的连接"
      />
      <TextRow path={['interface-name']} label="出口网卡" placeholder="自动" />
      <TextRow
        path={['routing-mark']}
        label="路由标记"
        hint="仅 Linux：为出站连接附加标记，用于策略路由"
        placeholder="不使用"
        number={{ min: 0 }}
      />
      <SwitchRow
        path={['disable-keep-alive']}
        label="禁用 TCP Keep-Alive"
        hint="Android 上始终禁用"
      />
      {!silent && (
        <>
          <TextRow
            path={['keep-alive-idle']}
            label="Keep-Alive 空闲时间"
            hint="连接空闲达到该时长后开始保活探测，单位：秒"
            placeholder="系统默认"
            number={{ min: 0 }}
          />
          <TextRow
            path={['keep-alive-interval']}
            label="Keep-Alive 间隔"
            hint="保活探测的发送间隔，单位：秒"
            placeholder="系统默认"
            number={{ min: 0 }}
          />
        </>
      )}
    </Section>
  )
}

// Running ---------------------------------------------------------------------

type Mode = 'rule' | 'global' | 'direct'

const MODE_HINT: Record<Mode, string> = {
  rule: '按规则分流',
  global: '所有连接使用客户端中 GLOBAL 所选的策略',
  direct: '所有连接直连',
}

const LOG_LEVELS: Option<'debug' | 'info' | 'warning' | 'error' | 'silent'>[] = [
  { value: 'debug', hint: '输出详细调试信息' },
  { value: 'info' },
  { value: 'warning' },
  { value: 'error', hint: '仅输出错误' },
  { value: 'silent', hint: '不输出日志' },
]

const FIND_PROCESS: Option<'strict' | 'always' | 'off'>[] = [
  { value: 'strict' },
  { value: 'always' },
  { value: 'off' },
]

const FIND_PROCESS_HINT = {
  strict: '仅在存在 PROCESS-NAME 等规则时匹配进程',
  always: '始终匹配进程，资源占用更高',
  off: '不匹配进程，PROCESS-NAME 等规则不生效',
}

function Running() {
  return (
    <Section id="general.running" title="运行">
      <ChoiceRow
        path={['mode']}
        label="运行模式"
        segmented
        options={[
          { value: 'rule', label: '规则' },
          { value: 'global', label: '全局' },
          { value: 'direct', label: '直连' },
        ]}
        hint={(v: Mode) => MODE_HINT[v]}
      />
      <ChoiceRow path={['log-level']} label="日志级别" options={LOG_LEVELS} />
      <SwitchRow path={['ipv6']} label="IPv6" hint="关闭后不使用 IPv6 建立连接" />
      <ChoiceRow
        path={['find-process-mode']}
        label="进程匹配"
        segmented
        options={FIND_PROCESS}
        hint={(v) => FIND_PROCESS_HINT[v]}
      />
    </Section>
  )
}

// External control --------------------------------------------------------------

function randomSecret(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
}

function Controller() {
  const locked = useLocked()
  return (
    <Section
      defaultOpen={false}
      id="general.controller"
      title="外部控制器"
      description="供 Web 面板等程序控制 Mihomo"
    >
      <TextRow
        path={['external-controller']}
        label="API 监听地址"
        hint="例如 127.0.0.1:9090，仅填写端口时监听所有网卡"
        placeholder="未启用"
      />
      <TextRow
        path={['secret']}
        label="密钥"
        hint="访问 API 时用于验证身份"
        placeholder="未设置"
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
        hint="存放 Web 面板文件的目录，例如 ui"
        placeholder="未启用"
      />
      <TextRow
        path={['external-ui-name']}
        label="面板子目录"
        hint="Web 面板在上述目录中的位置"
        placeholder="不使用"
      />
      <TextRow path={['external-ui-url']} label="面板下载地址" hint="ZIP 压缩包的地址" wide />
      <ListRow
        path={['external-controller-cors', 'allow-origins']}
        label="允许的跨域来源"
        hint="允许访问 API 的网站"
        placeholder="添加，例如 https://metacubex.github.io"
      />
      <SwitchRow
        path={['external-controller-cors', 'allow-private-network']}
        label="允许私有网络访问"
        hint="允许公网面板访问局域网中的 API"
      />
    </Section>
  )
}

function Profile() {
  return (
    <Section defaultOpen={false} id="general.profile" title="缓存">
      <SwitchRow
        path={['profile', 'store-selected']}
        label="保存策略组选择"
        hint="重启后保留客户端中的选择"
      />
      <SwitchRow
        path={['profile', 'store-fake-ip']}
        label="保存 Fake IP 映射"
        hint="重启后保留域名与 Fake IP 的对应关系"
      />
    </Section>
  )
}

// TUN -------------------------------------------------------------------------------

const STACKS: Option<'mips' | 'mixed' | 'gvisor' | 'system'>[] = [
  { value: 'mips', hint: 'Mihomo 自研的协议栈' },
  { value: 'mixed', hint: 'TCP 使用 system，UDP 使用 gvisor' },
  { value: 'gvisor', hint: '用户态协议栈，兼容性好' },
  { value: 'system', hint: '系统协议栈，性能好' },
]

function Tun() {
  const tun = (...keys: string[]): Path => ['tun', ...keys]
  return (
    <Section
      defaultOpen={false}
      id="general.tun"
      title="TUN"
      description="通过虚拟网卡接管系统流量"
      enable={{ path: tun('enable'), label: 'TUN' }}
    >
      <ChoiceRow path={tun('stack')} label="TUN 协议栈" options={STACKS} />
      <TextRow
        path={tun('device')}
        label="网卡名称"
        hint="macOS 上须以 utun 开头"
        placeholder="自动"
      />
      <SwitchRow path={tun('auto-route')} label="自动设置路由" hint="将系统流量路由到 TUN 网卡" />
      <SwitchRow
        path={tun('auto-redirect')}
        label="自动重定向"
        hint="仅 Linux：使用 nftables 重定向 TCP 连接，性能更好"
      />
      <SwitchRow
        path={tun('auto-detect-interface')}
        label="自动识别出口网卡"
        hint="避免流量重新进入 TUN 形成回环"
      />
      <SwitchRow
        path={tun('strict-route')}
        label="严格路由"
        hint="阻止流量绕过 TUN，可能影响局域网访问"
      />
      <ListRow
        path={tun('dns-hijack')}
        label="DNS 劫持"
        hint="由内置 DNS 处理的请求，any:53 表示任意地址的 53 端口"
        placeholder="添加，例如 any:53"
      />
      <TextRow path={tun('mtu')} label="MTU" number={{ min: 68, max: 65535 }} />
      <ListRow
        path={tun('route-exclude-address')}
        label="排除路由网段"
        hint="目标为这些网段的流量不经过 TUN"
        placeholder="添加，例如 192.168.0.0/16"
      />
    </Section>
  )
}

// Sniffer -------------------------------------------------------------------------

const PROTOCOLS = [
  { name: 'HTTP', hint: '读取请求中的 Host', port: '80', other: '8080-8880' },
  { name: 'TLS', hint: '读取握手中的 SNI', port: '443', other: '8443' },
  { name: 'QUIC', hint: '读取 QUIC 握手中的 SNI', port: '443', other: '8443' },
]

/** A port goes into a list as a number, a range as text. */
const portValue = (item: string) => (/^\d+$/.test(item) ? Number(item) : item)

function Sniffer() {
  const sniffer = (...keys: string[]): Path => ['sniffer', ...keys]
  const doc = useDoc()
  const locked = useLocked()
  // Read regardless of case: keep the spelling the config uses.
  const used = mapAt(doc, sniffer('sniff'))?.items.map((p) => keyOf(p.key)) ?? []
  const enabled = bool(useSetting(sniffer('enable')).value)
  return (
    <Section
      defaultOpen={false}
      id="general.sniffer"
      title="域名嗅探"
      description="从流量中识别域名，用于匹配规则"
      enable={{ path: sniffer('enable'), label: '域名嗅探' }}
    >
      {PROTOCOLS.map(({ name, hint, port, other }) => {
        const key = used.find((k) => k.toUpperCase() === name)
        const path = sniffer('sniff', key ?? name)
        return (
          <Fragment key={name}>
            <Row path={path} inline label={name} hint={hint}>
              <Switch
                checked={key !== undefined}
                disabled={locked}
                aria-label={phrase('嗅探', name)}
                onCheckedChange={(on) =>
                  commit(path, on ? {} : undefined, phrase(on ? '嗅探' : '停止嗅探', name))
                }
              />
            </Row>
            {key !== undefined && (
              <ListRow
                path={[...path, 'ports']}
                label={`${name} 端口`}
                def={[port]}
                placeholder={`添加，例如 ${other}`}
                coerce={portValue}
              />
            )}
          </Fragment>
        )
      })}
      {enabled && used.length === 0 && <SectionNotice>未选择协议，域名嗅探不生效。</SectionNotice>}
      <SwitchRow
        path={sniffer('override-destination')}
        label="改写目标地址"
        hint="使用嗅探到的域名代替目标 IP 建立连接"
      />
      <SwitchRow
        path={sniffer('force-dns-mapping')}
        label="嗅探 DNS 映射的连接"
        hint="对已有 DNS 映射的连接再次嗅探"
      />
      <SwitchRow
        path={sniffer('parse-pure-ip')}
        label="嗅探纯 IP 连接"
        hint="对未获取到域名的连接进行嗅探"
      />
      <ListRow
        path={sniffer('force-domain')}
        label="强制嗅探的域名"
        placeholder="添加，例如 +.example.com"
      />
      <ListRow
        path={sniffer('skip-domain')}
        label="跳过嗅探的域名"
        hint="嗅探后无法正常工作的域名，例如 Apple 推送服务"
        placeholder="添加，例如 +.push.apple.com"
      />
    </Section>
  )
}

// Geo databases ------------------------------------------------------------------

const GEO_LOADERS: Option<'memconservative' | 'standard'>[] = [
  { value: 'memconservative', hint: '按需读取，内存占用低' },
  { value: 'standard', hint: '一次性加载整个文件' },
]

const GEOSITE_MATCHERS: Option<'succinct' | 'mph'>[] = [
  { value: 'succinct', hint: '内存占用低' },
  { value: 'mph', hint: '匹配更快，内存占用更高' },
]

function Geo() {
  const updates = bool(useSetting(['geo-auto-update']).value)
  return (
    <Section
      defaultOpen={false}
      id="general.geo"
      title="GEO 数据库"
      description="设备从 Mio 下载，下载地址在“规则库”中设置"
    >
      <SwitchRow
        path={['geodata-mode']}
        hint="GEOIP 规则使用 DAT 格式的数据库，关闭时使用 MMDB 格式"
      />
      <ChoiceRow path={['geodata-loader']} hint="DAT 文件的加载方式" options={GEO_LOADERS} />
      <ChoiceRow
        path={['geosite-matcher']}
        hint="GEOSITE 规则的匹配算法"
        options={GEOSITE_MATCHERS}
      />
      <SwitchRow path={['geo-auto-update']} label="自动更新" hint="设备定期从 Mio 下载最新数据库" />
      {updates && (
        <TextRow
          path={['geo-update-interval']}
          label="更新间隔"
          hint="单位：小时"
          number={{ min: 1 }}
        />
      )}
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
        keyPlaceholder="域名，例如 router.lan"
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
      <Connecting />
      <Controller />
      <Profile />
      <Tun />
      <Sniffer />
      <Geo />
      <Hosts />
    </FormPage>
  )
}
