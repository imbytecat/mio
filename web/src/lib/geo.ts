/** The Geo databases, by the names Mihomo has for them, those that most configs use first. */
export const DATABASES: Record<string, { label: string; purpose: string }> = {
  geosite: { label: 'GeoSite', purpose: '用于 GEOSITE 规则' },
  mmdb: { label: 'GeoIP MMDB', purpose: '用于 GEOIP 规则' },
  geoip: { label: 'GeoIP DAT', purpose: '开启 geodata-mode 时代替 MMDB' },
  asn: { label: 'ASN', purpose: '用于 IP-ASN 规则' },
}
