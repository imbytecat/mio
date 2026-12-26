/** The Geo databases, by the names Mihomo has for them. */
export const DATABASES: Record<string, { label: string; purpose: string }> = {
  geosite: { label: 'GeoSite', purpose: '域名分类，用于 GEOSITE 规则和 DNS 解析策略' },
  mmdb: { label: 'GeoIP（MMDB）', purpose: 'IP 归属地，设备默认用它匹配 GEOIP 规则' },
  geoip: { label: 'GeoIP', purpose: 'IP 归属地，用于测试分流，以及使用 DAT 格式的配置' },
  asn: { label: 'ASN', purpose: '网络运营者，设备用它匹配 IP-ASN 规则' },
}
