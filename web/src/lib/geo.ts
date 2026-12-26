/** The Geo databases, by the names Mihomo has for them. */
export const DATABASES: Record<string, { label: string; purpose: string }> = {
  geosite: { label: 'GeoSite', purpose: '域名分类，用于 GEOSITE 规则和 DNS 分流' },
  geoip: { label: 'GeoIP', purpose: 'IP 归属地，用于 GEOIP 规则' },
  mmdb: { label: 'GeoIP（MMDB）', purpose: 'Mihomo 默认使用它匹配 GEOIP 规则' },
  asn: { label: 'ASN', purpose: '网络运营者，Mihomo 使用它匹配 IP-ASN 规则' },
}
