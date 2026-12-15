// Checks for values Mihomo would reject. They warn; the value is still saved.

const V4 = /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$/

export function isIPv4(s: string): boolean {
  return V4.test(s)
}

export function isIPv6(s: string): boolean {
  if (!s.includes(':') || !/^[\da-f:.]+$/i.test(s)) return false
  try {
    new URL(`http://[${s}]/`)
    return true
  } catch {
    return false
  }
}

export function isIP(s: string): boolean {
  return isIPv4(s) || isIPv6(s)
}

export function isCIDR(s: string, family?: 4 | 6): boolean {
  const parts = s.split('/')
  if (parts.length !== 2 || !/^\d{1,3}$/.test(parts[1]!)) return false
  const ip = parts[0]!
  const bits = Number(parts[1])
  if (family !== 6 && isIPv4(ip)) return bits <= 32
  if (family !== 4 && isIPv6(ip)) return bits <= 128
  return false
}

export function checkCIDR(s: string): string | null {
  return isCIDR(s) ? null : '需要网段格式，如 192.168.0.0/16 或 fc00::/7'
}

export function checkIPv4CIDR(s: string): string | null {
  return isCIDR(s, 4) ? null : '需要 IPv4 网段，如 198.18.0.1/16'
}

/** The host a DNS server address points at: "1.1.1.1" for "tls://1.1.1.1:853". */
export function serverHost(server: string): string {
  let s = server.trim()
  const scheme = s.indexOf('://')
  if (scheme >= 0) s = s.slice(scheme + 3)
  s = s.split(/[/?#]/)[0] ?? ''
  if (s.startsWith('[')) {
    const end = s.indexOf(']')
    return end > 0 ? s.slice(1, end) : s.slice(1)
  }
  if (isIP(s)) return s
  const colon = s.lastIndexOf(':')
  return colon >= 0 ? s.slice(0, colon) : s
}

const SCHEMES = new Set([
  'udp',
  'tcp',
  'tls',
  'https',
  'http',
  'quic',
  'system',
  'dhcp',
  'rcode',
  'ts',
  'tailscale',
  'et',
  'easytier',
])

export function checkServer(s: string): string | null {
  if (s === 'system') return null
  const m = /^([a-z][a-z\d+.-]*):\/\//i.exec(s)
  if (m && !SCHEMES.has(m[1]!.toLowerCase())) return `Mihomo 不支持 ${m[1]}:// 这种 DNS 地址`
  if (!m && /[/\s]/.test(s)) return '地址格式不对，如 223.5.5.5 或 https://doh.pub/dns-query'
  return null
}

/** default-nameserver resolves the other servers, so it cannot use a domain itself. */
export function checkIPServer(s: string): string | null {
  if (s === 'system' || s.startsWith('system://')) return null
  return isIP(serverHost(s)) ? null : '这里只能用 IP 地址，不能写域名'
}

/** "443" or "8080-8880". */
export function checkPort(s: string): string | null {
  const m = /^(\d+)(?:-(\d+))?$/.exec(s)
  if (!m) return `${s} 不是端口或端口范围`
  const a = Number(m[1])
  const b = m[2] === undefined ? a : Number(m[2])
  if (a < 1 || b > 65535 || a > b) return `${s} 超出端口范围 1–65535`
  return null
}

/** Whether a listen address is reachable from other devices. */
export function isExposed(addr: string): boolean {
  const host = addr.startsWith('[')
    ? addr.slice(1, Math.max(1, addr.indexOf(']')))
    : addr.slice(0, Math.max(0, addr.lastIndexOf(':')))
  return !(host === 'localhost' || host === '::1' || host.startsWith('127.'))
}
