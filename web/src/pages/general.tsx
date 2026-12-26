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
  const login = useSetting(['authentication']).value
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
        hint="允许局域网设备通过本机 IP 地址和端口访问代理"
      />
      {allowLan && (
        <>
          <TextRow
            path={['bind-address']}
            label="监听地址"
            hint="使用 * 监听所有网卡，或指定网卡 IP 地址"
          />
          <ListRow
            path={['lan-allowed-ips']}
            label="允许的设备"
            hint="只接受这些网段的设备连接"
            placeholder="添加，如 192.168.0.0/16"
          />
          <ListRow
            path={['lan-disallowed-ips']}
            label="拒绝的设备"
            hint="优先于允许的设备"
            placeholder="添加，如 192.168.1.100/32"
          />
        </>
      )}
      <ListRow
        path={['authentication']}
        label="代理认证"
        hint="使用用户名和密码验证代理连接，格式为 用户名:密码"
        placeholder="添加，如 user:password"
        commas={false}
      />
      {login !== undefined && (
        <ListRow
          path={['skip-auth-prefixes']}
          label="免认证的设备"
          hint="这些网段的设备连接时不需要用户名和密码"
          placeholder="添加，如 127.0.0.1/8"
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
      description="延迟计算、出口网卡和 TCP 保活"
    >
      <SwitchRow
        path={['unified-delay']}
        label="统一延迟"
        hint="测速时排除握手耗时，便于比较不同协议的延迟"
      />
      <SwitchRow
        path={['tcp-concurrent']}
        label="TCP 并发"
        hint="并发连接域名的多个 IP，采用首个成功的连接"
      />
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
      <SwitchRow
        path={['disable-keep-alive']}
        label="关闭 TCP Keep-Alive"
        hint="Android 上始终关闭"
      />
      {!silent && (
        <>
          <TextRow
            path={['keep-alive-idle']}
            label="Keep-Alive 空闲时间"
            hint="连接空闲多久后开始保活探测，单位秒"
            placeholder="系统默认"
            number={{ min: 0 }}
          />
          <TextRow
            path={['keep-alive-interval']}
            label="Keep-Alive 间隔"
            hint="保活探测的间隔，单位秒"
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
  { value: 'strict', label: '按需' },
  { value: 'always', label: '始终' },
  { value: 'off', label: '关闭' },
]

const FIND_PROCESS_HINT = {
  strict: '有 PROCESS-NAME 等进程规则时查找连接所属的进程',
  always: '为每个连接查找所属的进程，占用更多资源',
  off: '不查找连接所属的进程，进程规则不生效',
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
      <SwitchRow path={['ipv6']} label="IPv6" hint="关闭后不使用 IPv6 地址连接" />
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
        path={['external-ui-name']}
        label="面板子目录"
        hint="安装在面板目录中的哪个子目录"
        placeholder="不使用"
      />
      <TextRow path={['external-ui-url']} label="面板下载地址" hint="面板更新包地址（ZIP）" wide />
      <ListRow
        path={['external-controller-cors', 'allow-origins']}
        label="允许的跨域来源"
        hint="允许访问 API"
        placeholder="添加，如 https://metacubex.github.io"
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
    <Section
      defaultOpen={false}
      id="general.profile"
      title="缓存设置"
      description="重启后恢复已保存的状态"
    >
      <SwitchRow
        path={['profile', 'store-selected']}
        label="保存策略组选择"
        hint="保存各策略组手动选择的出口"
      />
      <SwitchRow
        path={['profile', 'store-fake-ip']}
        label="保存 Fake IP 映射"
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
      enable={{ path: tun('enable'), label: 'TUN' }}
    >
      <ChoiceRow path={tun('stack')} label="TUN 协议栈" options={STACKS} />
      <TextRow
        path={tun('device')}
        label="网卡名称"
        hint="macOS 上需要以 utun 开头"
        placeholder="自动"
      />
      <SwitchRow path={tun('auto-route')} label="自动设置路由" hint="将系统流量路由至 TUN 网卡" />
      <SwitchRow
        path={tun('auto-redirect')}
        label="自动重定向"
        hint="仅 Linux：用 nftables 转发 TCP，性能更好"
      />
      <SwitchRow
        path={tun('auto-detect-interface')}
        label="自动识别出口网卡"
        hint="避免流量绕回 TUN 形成回环"
      />
      <SwitchRow
        path={tun('strict-route')}
        label="严格路由"
        hint="阻止流量绕过 TUN，可能影响局域网访问"
      />
      <ListRow
        path={tun('dns-hijack')}
        label="DNS 劫持"
        hint="将匹配的请求转发至内置 DNS。any:53 匹配任意目标的 53 端口"
        placeholder="添加，如 any:53"
      />
      <TextRow path={tun('mtu')} label="MTU" number={{ min: 68, max: 65535 }} />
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
  { name: 'HTTP', hint: '从请求中读出 Host', port: '80', other: '8080-8880' },
  { name: 'TLS', hint: '从握手中读出 SNI', port: '443', other: '8443' },
  { name: 'QUIC', hint: '从 QUIC 握手中读出 SNI', port: '443', other: '8443' },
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
      description="从连接内容中提取域名，用于域名分流"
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
                  commit(path, on ? {} : undefined, phrase(on ? '嗅探' : '不再嗅探', name))
                }
              />
            </Row>
            {key !== undefined && (
              <ListRow
                path={[...path, 'ports']}
                label={`${name} 端口`}
                def={[port]}
                placeholder={`添加，如 ${other}`}
                coerce={portValue}
              />
            )}
          </Fragment>
        )
      })}
      {enabled && used.length === 0 && (
        <SectionNotice>还没有选择协议，域名嗅探不会生效。</SectionNotice>
      )}
      <SwitchRow
        path={sniffer('override-destination')}
        label="改写目标地址"
        hint="使用嗅探到的域名替换原始目标 IP"
      />
      <SwitchRow
        path={sniffer('force-dns-mapping')}
        label="嗅探 DNS 映射的连接"
        hint="对已有 DNS 映射的连接再次嗅探"
      />
      <SwitchRow
        path={sniffer('parse-pure-ip')}
        label="嗅探纯 IP 连接"
        hint="对没有域名映射的连接尝试嗅探"
      />
      <ListRow
        path={sniffer('force-domain')}
        label="强制嗅探的域名"
        placeholder="添加，如 +.v2ex.com"
      />
      <ListRow
        path={sniffer('skip-domain')}
        label="跳过嗅探的域名"
        hint="嗅探后无法正常使用的域名，例如 Apple 推送服务"
        placeholder="添加，如 +.push.apple.com"
      />
    </Section>
  )
}

// Geo databases ------------------------------------------------------------------

const GEO_LOADERS: Option<'memconservative' | 'standard'>[] = [
  { value: 'memconservative', label: '低内存', hint: '按需读取文件' },
  { value: 'standard', label: '标准', hint: '一次读入整个文件' },
]

const GEOSITE_MATCHERS: Option<'succinct' | 'mph'>[] = [
  { value: 'succinct', label: 'succinct', hint: '占用内存少' },
  { value: 'mph', label: 'mph', hint: '匹配更快，占用更多内存' },
]

function Geo() {
  const updates = bool(useSetting(['geo-auto-update']).value)
  return (
    <Section
      defaultOpen={false}
      id="general.geo"
      title="GEO 数据库"
      description="设备从 Mio 下载，下载地址在「规则库」中设置"
    >
      <SwitchRow path={['geodata-mode']} label="使用 GeoIP DAT 格式" hint="关闭时使用 MMDB 格式" />
      <ChoiceRow path={['geodata-loader']} label="加载方式" options={GEO_LOADERS} />
      <ChoiceRow path={['geosite-matcher']} label="GeoSite 匹配方式" options={GEOSITE_MATCHERS} />
      <SwitchRow
        path={['geo-auto-update']}
        label="自动更新"
        hint="设备定期从 Mio 下载最新的数据库"
      />
      {updates && (
        <TextRow
          path={['geo-update-interval']}
          label="更新间隔"
          hint="单位小时"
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
