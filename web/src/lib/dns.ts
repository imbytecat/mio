import { isNode, parseDocument, visit, type YAMLMap } from 'yaml'

/** What applies while a key of `dns` is not set, as in internal/profile/neutral.go. */
export const DNS_DEFAULTS = {
  nameserver: ['https://doh.pub/dns-query', 'tls://223.5.5.5:853'],
  bootstrap: ['114.114.114.114', '223.5.5.5', '8.8.8.8', '1.0.0.1'],
  fakeIPFilter: ['dns.msftncsi.com', 'www.msftncsi.com', 'www.msftconnecttest.com'],
}

/** What internal/templates/recommended.yaml has for DNS. */
export const RECOMMENDED = `dns:
  enable: true
  ipv6: false
  use-hosts: true
  enhanced-mode: fake-ip
  fake-ip-range: 198.18.0.1/16
  fake-ip-filter:
    - +.localhost
    - +.local
    - +.lan
    - "*.msftncsi.com"
    - "*.msftconnecttest.com"
    - localhost.sec.qq.com
    - localhost.ptlogin2.qq.com
    - localhost.work.weixin.qq.com
    - localhost.weixin.qq.com
    - +.stun.*.*
    - +.stun.*.*.*
    - +.stun.*.*.*.*
    - +.stun.*.*.*.*.*
    - lens.l.google.com
    - +.stun.playstation.net
    - "*.n.n.srv.nintendo.net"
    - xbox.*.*.microsoft.com
    - "*.*.xboxlive.com"
  default-nameserver: [ 114.114.114.114, 223.5.5.5, 119.29.29.29 ]
  nameserver: [ https://dns.alidns.com/dns-query, https://doh.pub/dns-query ]
  proxy-server-nameserver: [ https://dns.alidns.com/dns-query, https://doh.pub/dns-query ]
  nameserver-policy:
    geosite:gfw: [ https://1.1.1.1/dns-query#RULES, https://8.8.8.8/dns-query#RULES ]
`

/** The recommended `dns` for a config that has none. */
export function recommendedDns(): YAMLMap {
  const dns = parseDocument<YAMLMap>(RECOMMENDED).get('dns') as YAMLMap
  visit(dns, (_, node) => {
    // Where it is in the text above says nothing in the config.
    if (isNode(node)) node.range = null
  })
  return dns
}
