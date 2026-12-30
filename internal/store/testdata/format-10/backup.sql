PRAGMA user_version = 10;
CREATE TABLE admin(
  id INTEGER PRIMARY KEY CHECK (id = 1),
  password_hash TEXT NOT NULL,
  generation INTEGER NOT NULL
);
CREATE TABLE devices(
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  -- What its address ends with, and all it takes to get what is there.
  token TEXT UNIQUE NOT NULL,
  -- It gets the config of a profile, or the nodes of some sources, which is for
  -- those of others: the JSON of a list of SharedSource.
  profile TEXT REFERENCES profiles(id) ON DELETE CASCADE,
  sources TEXT,
  disabled INTEGER NOT NULL DEFAULT 0,
  created INTEGER NOT NULL,
  last_used INTEGER NOT NULL DEFAULT 0,
  uses INTEGER NOT NULL DEFAULT 0,
  CHECK ((profile IS NULL) <> (sources IS NULL))
);
CREATE TABLE geo(
  name TEXT PRIMARY KEY,
  url TEXT NOT NULL,
  outside INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE mcp_keys(
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  digest BLOB NOT NULL UNIQUE,
  prefix TEXT NOT NULL,
  -- What the key may do, see auth.MCPAccess.
  access TEXT NOT NULL,
  profile TEXT REFERENCES profiles(id) ON DELETE CASCADE,
  created INTEGER NOT NULL,
  expires INTEGER NOT NULL,
  last_used INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE profiles(
  id TEXT PRIMARY KEY,
  name TEXT UNIQUE NOT NULL,
  position INTEGER NOT NULL DEFAULT 0,
  draft TEXT NOT NULL,
  draft_rev INTEGER NOT NULL DEFAULT 1,
  -- The number of the version devices get.
  published INTEGER,
  -- Whose traffic and expiry devices are shown: '' that of the first
  -- subscription reporting any, '*' all added up, or the ID of a source.
  usage TEXT NOT NULL DEFAULT '',
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
CREATE TABLE rulesets(
  id TEXT PRIMARY KEY,
  rev INTEGER NOT NULL DEFAULT 1,
  position INTEGER NOT NULL DEFAULT 0,
  spec TEXT NOT NULL,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
CREATE TABLE sessions(token TEXT PRIMARY KEY, data BLOB NOT NULL, expiry REAL NOT NULL);
CREATE TABLE sources(
  id TEXT PRIMARY KEY,
  rev INTEGER NOT NULL DEFAULT 1,
  position INTEGER NOT NULL DEFAULT 0,
  spec TEXT NOT NULL,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
CREATE TABLE upstream(
  key TEXT PRIMARY KEY,
  -- Tells what was asked for to get body.
  way TEXT NOT NULL DEFAULT '',
  info TEXT NOT NULL DEFAULT '',
  fetched INTEGER NOT NULL DEFAULT 0,
  -- When a download last got something else than the one before.
  changed INTEGER NOT NULL DEFAULT 0,
  attempted INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  -- sha256 of body: what was parsed or compiled from a copy is reused
  -- for as long as the content stays the same.
  hash TEXT NOT NULL DEFAULT '',
  body BLOB
);
CREATE TABLE versions(
  profile TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  number INTEGER NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  created INTEGER NOT NULL,
  -- sha256 of body: what was read or written from a version is reused for as
  -- long as devices get the same.
  hash TEXT NOT NULL,
  body TEXT NOT NULL,
  PRIMARY KEY(profile, number)
);
CREATE TABLE visits(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  device TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  at INTEGER NOT NULL,
  ip TEXT NOT NULL,
  agent TEXT NOT NULL,
  -- 'config', 'nodes', or 'geo' for a Geo database.
  kind TEXT NOT NULL,
  -- Which database, or what the nodes were written in.
  name TEXT NOT NULL,
  -- The published version a config came from.
  version INTEGER NOT NULL DEFAULT 0,
  -- Why the device got nothing; '' when it got the file.
  error TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX rulesets_key ON rulesets(spec ->> 'key');
CREATE UNIQUE INDEX rulesets_name ON rulesets(spec ->> 'name');
CREATE INDEX sessions_expiry_idx ON sessions(expiry);
CREATE UNIQUE INDEX sources_key ON sources(spec ->> 'key');
CREATE UNIQUE INDEX sources_name ON sources(spec ->> 'name');
CREATE INDEX visits_device ON visits(device, id);
INSERT INTO admin VALUES(1, '', 0);
INSERT INTO devices VALUES('6oah5olgjd', '手机', 'D3RGIQY7GZVR5WCBRQJO57VNU2', 'dsxexqwrgk', NULL, 0, 1798614831, 1798614831, 1);
INSERT INTO devices VALUES('qxzojxjyn3', '电脑', 'PEDO7DCTREXNHDO3PIMAKIG6RG', 'u6pyttelu2', NULL, 0, 1798614831, 1798614831, 1);
INSERT INTO devices VALUES('wphrcnees3', '家人', '4TFBCLCOJGRU6Q4YPTDX4FZRYC', NULL, '[{"id":"sttvaijcf7","without":["US 01"]},{"id":"jatcky4o3p","without":["回家"]},{"id":"swce5d6w4y"},{"id":"sh2hhayekb"}]', 0, 1798614831, 1798614831, 1);
INSERT INTO devices VALUES('hi5uix7ydb', '朋友', 'ZJJ4CLTLKEL4NMKTM7YT5OEFIP', NULL, '[{"id":"sttvaijcf7","without":["US 01"]},{"id":"jatcky4o3p","without":["回家"]},{"id":"swce5d6w4y"},{"id":"sh2hhayekb"}]', 0, 1798614831, 1798614831, 1);
INSERT INTO devices VALUES('iirevggxpe', '旧手机', 'PC3US344NN7UJWV3BBFGTH5DJL', 'dsxexqwrgk', NULL, 1, 1798614831, 0, 0);
INSERT INTO devices VALUES('xajlbvopvj', '以前的室友', '72NPKQP7YKV37H6ZRLN6MAGB7H', NULL, '[{"id":"swce5d6w4y"}]', 1, 1798614831, 0, 0);
INSERT INTO geo VALUES('geoip', 'http://airport.example/geoip.dat', 0);
INSERT INTO geo VALUES('mmdb', 'http://airport.example/mmdb.dat', 0);
INSERT INTO geo VALUES('asn', 'http://airport.example/asn.dat', 0);
INSERT INTO geo VALUES('geosite', 'http://airport.example/geosite.dat', 1);
INSERT INTO profiles VALUES('dsxexqwrgk', '家里', 1, 'mixed-port: 7890
mode: rule
log-level: info

proxy-providers:
  nodes: { type: http, url: mio://sources/jatcky4o3p }
  airport: { type: http, url: mio://sources/sttvaijcf7 }

proxy-groups:
  - name: 🚀 节点选择
    type: select
    include-all: true

rules:
  - MATCH,🚀 节点选择
', 1, 1, '', 1798614831, 1798614831);
INSERT INTO profiles VALUES('u6pyttelu2', '公司', 2, '# 还没有发布
# 公司的电脑
mixed-port: 7890
mode: rule
x-test: &test {type: url-test, interval: 300} # 几个策略组共用
dns:
  enable: true
  enhanced-mode: fake-ip
  nameserver: [https://dns.alidns.com/dns-query]
  nameserver-policy: {"rule-set:内网": "10.0.0.53#节点选择"}
proxy-providers:
  机场:
    type: http
    url: mio://sources/sttvaijcf7
    exclude-filter: 不存在
    exclude-type: vmess
    dialer-proxy: 回家
    override: {additional-prefix: "公司 ", additional-suffix: " +", proxy-name: [{pattern: HK, target: 香港}], udp: false, ip-version: ipv4}
  自建: {type: http, url: mio://sources/jatcky4o3p, exclude-filter: ^没有这个节点$}
  VPN: {type: http, url: mio://sources/swce5d6w4y, override: {additional-prefix: "VPN "}}
  备用节点: {type: http, url: mio://sources/kc5f3vyzhi}
  暂时不用: {type: http, url: mio://sources/sh2hhayekb, disabled: true}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [香港, 旧的, 旧路由器, DIRECT], include-all: true, default-selected: 香港}
  - {name: 旧的, type: select, disabled: true, include-all: true}
  - {name: 香港, <<: *test, use: [机场], filter: 香港}
  - {name: 备用, type: fallback, use: [自建], filter: 没有, empty-fallback: DIRECT}
rule-providers:
  广告: {type: http, url: mio://rulesets/gri5gmrl36}
  内网: {type: http, url: mio://rulesets/nyz4aevcm4}
rules:
  - RULE-SET,广告,REJECT
  - name: 工作
    note: 公司的服务固定使用香港
    rules:
      - RULE-SET,内网,DIRECT
      - DOMAIN-SUFFIX,example.com,香港
      - rule: DOMAIN-SUFFIX,example.net,香港
        note: 迁移完成前先停用
        disabled: true
  - DOMAIN-SUFFIX,example.org,旧的
  - SUB-RULE,(NETWORK,udp),UDP
  - GEOSITE,cn,DIRECT
  - GEOIP,CN,DIRECT
  - MATCH,节点选择
sub-rules:
  UDP:
    - DST-PORT,443,REJECT
    - {name: 游戏, disabled: true, rules: [''DST-PORT,3074,备用'']}
', 3, 2, 'sttvaijcf7', 1798614831, 1798614831);
INSERT INTO rulesets VALUES('gri5gmrl36', 1, 2, '{"key":"ads","name":"广告","kind":"remote","note":"每 12 小时更新","url":"http://airport.example/ads.txt","interval":43200}', 1798614831, 1798614831);
INSERT INTO rulesets VALUES('nyz4aevcm4', 1, 1, '{"key":"Office.LAN@work","name":"公司内网, 不走代理","kind":"manual","text":"# 办公室\nDOMAIN-SUFFIX,corp.example.com\nIP-CIDR,10.0.0.0/8,no-resolve"}', 1798614831, 1798614831);
INSERT INTO rulesets VALUES('ikibwmxihu', 1, 3, '{"key":"agent","name":"Agent 添加的规则","kind":"remote","url":"http://airport.example/ads.txt","outside":true}', 1798614831, 1798614831);
INSERT INTO sources VALUES('sttvaijcf7', 1, 4, '{"key":"airport","name":"机场","kind":"subscription","url":"http://airport.example/sub","header":{"Authorization":["Bearer secret"]},"interval":7200,"filter":"HK|US","excludeFilter":"过期","excludeType":"http|socks5","rename":[{"pattern":"^(\\w+) 0*(\\d+)$","target":"$1 $2"}],"flag":"add","prefix":"机场 ","suffix":" 专线","set":{"tfo":false,"udp":true}}', 1798614831, 1798614831);
INSERT INTO sources VALUES('jatcky4o3p', 1, 1, '{"key":"nodes","name":"自建节点","kind":"nodes","nodes":"# 家里的路由器\n- {name: 回家, type: socks5, server: home.example.net, port: 1080, username: me, password: \"1234\"}\n- name: 落地\n  type: trojan\n  server: 192.0.2.4\n  port: 443\n  password: pw\n  dialer-proxy: 回家\n- {name: 旧路由器, type: socks5, server: old.example.net, port: 1080, disabled: true}\n"}', 1798614831, 1798614831);
INSERT INTO sources VALUES('sh2hhayekb', 1, 5, '{"key":"sub","name":"打不开的机场","kind":"subscription","url":"http://127.0.0.1:9/sub","proxy":"socks5://127.0.0.1:9"}', 1798614831, 1798614831);
INSERT INTO sources VALUES('swce5d6w4y', 1, 2, '{"key":"vpn","name":"VPN","kind":"script","script":"const row = /\u003ctd\u003e(.+?)\u003c\\/td\u003e\u003ctd\u003e(.+?)\u003c\\/td\u003e\u003ctd\u003e(\\d+)\u003c\\/td\u003e/g\n\nasync function main({ username, password }) {\n  const page = await fetch(''http://airport.example/servers'')\n  const nodes = Array.from((await page.text()).matchAll(row), ([, name, server, port]) =\u003e ({\n    name, type: ''socks5'', server, port: Number(port), username, password,\n  }))\n  console.log(nodes.length, username)\n  return nodes\n}\n","variables":{"password":{"value":"p@ss 词","secret":true},"username":{"value":"me"}},"interval":86400}', 1798614831, 1798614831);
INSERT INTO sources VALUES('kc5f3vyzhi', 2, 3, '{"key":"nodes-2","name":"备用节点","kind":"nodes","disabled":true,"nodes":"- {name: 备用, type: socks5, server: spare.example.net, port: 1080}\n"}', 1798614831, 1798614831);
INSERT INTO sources VALUES('gp65irum6s', 1, 6, '{"key":"agent","name":"Agent 添加的机场","kind":"subscription","url":"http://airport.example/quiet","outside":true,"excludeFilter":"剩余|到期|过期|有效期|重置|官网|网址|网站|客服|频道|公告|TG群|电报群|交流群|[Ee]xpire|EXPIRE|[Tt]raffic|TRAFFIC"}', 1798614831, 1798614831);
INSERT INTO sources VALUES('mwpjkwsbrv', 1, 7, '{"key":"agent-2","name":"Agent 经代理添加的机场","kind":"subscription","url":"https://airport.example/sub","proxy":"http://proxy.example:3128","outside":true,"proxyOutside":true,"excludeFilter":"剩余|到期|过期|有效期|重置|官网|网址|网站|客服|频道|公告|TG群|电报群|交流群|[Ee]xpire|EXPIRE|[Tt]raffic|TRAFFIC"}', 1798614831, 1798614831);
INSERT INTO versions VALUES('dsxexqwrgk', 1, '', 1798614831, '2776e4b93ecf3e84a03bad0fa60d533269a3f32c642b476d452f93333a3625e3', 'mixed-port: 7890
mode: rule
log-level: info

proxy-providers:
  nodes: { type: http, url: mio://sources/jatcky4o3p }
  airport: { type: http, url: mio://sources/sttvaijcf7 }

proxy-groups:
  - name: 🚀 节点选择
    type: select
    include-all: true

rules:
  - MATCH,🚀 节点选择
');
INSERT INTO versions VALUES('u6pyttelu2', 1, '第一版', 1798614831, '89e9138f225a057293af4f01eab6f1e5ab96565aab1a10f8c5d6ea6d82ca6120', '# 公司的电脑
mixed-port: 7891
mode: rule
x-test: &test {type: url-test, interval: 300} # 几个策略组共用
dns:
  enable: true
  enhanced-mode: fake-ip
  nameserver: [https://dns.alidns.com/dns-query]
  nameserver-policy: {"rule-set:Office.LAN@work": "10.0.0.53#节点选择"}
proxy-providers:
  airport:
    type: http
    url: mio://sources/sttvaijcf7
    exclude-filter: 不存在
    exclude-type: vmess
    dialer-proxy: 回家
    override: {additional-prefix: "公司 ", additional-suffix: " +", proxy-name: [{pattern: HK, target: 香港}], udp: false, ip-version: ipv4}
  nodes: {type: http, url: mio://sources/jatcky4o3p, exclude-filter: ^没有这个节点$}
  VPN: {type: http, url: mio://sources/swce5d6w4y, override: {additional-prefix: "VPN "}}
  nodes-2: {type: http, url: mio://sources/kc5f3vyzhi}
  sub: {type: http, url: mio://sources/sh2hhayekb, disabled: true}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [香港, 旧的, 旧路由器, DIRECT], include-all: true, default-selected: 香港}
  - {name: 旧的, type: select, disabled: true, include-all: true}
  - {name: 香港, <<: *test, use: [airport], filter: 香港}
  - {name: 备用, type: fallback, use: [nodes], filter: 没有, empty-fallback: DIRECT}
rule-providers:
  ads: {type: http, url: mio://rulesets/gri5gmrl36}
  Office.LAN@work: {type: http, url: mio://rulesets/nyz4aevcm4}
rules:
  - RULE-SET,ads,REJECT
  - name: 工作
    note: 公司的服务固定使用香港
    rules:
      - RULE-SET,Office.LAN@work,DIRECT
      - DOMAIN-SUFFIX,example.com,香港
      - rule: DOMAIN-SUFFIX,example.net,香港
        note: 迁移完成前先停用
        disabled: true
  - DOMAIN-SUFFIX,example.org,旧的
  - SUB-RULE,(NETWORK,udp),UDP
  - GEOSITE,cn,DIRECT
  - GEOIP,CN,DIRECT
  - MATCH,节点选择
sub-rules:
  UDP:
    - DST-PORT,443,REJECT
    - {name: 游戏, disabled: true, rules: [''DST-PORT,3074,备用'']}
');
INSERT INTO versions VALUES('u6pyttelu2', 2, '', 1798614831, 'dabb31a7c9bfc689e6369d77d4486793c66c2d571844a1c09998b875e6010484', '# 公司的电脑
mixed-port: 7890
mode: rule
x-test: &test {type: url-test, interval: 300} # 几个策略组共用
dns:
  enable: true
  enhanced-mode: fake-ip
  nameserver: [https://dns.alidns.com/dns-query]
  nameserver-policy: {"rule-set:内网": "10.0.0.53#节点选择"}
proxy-providers:
  机场:
    type: http
    url: mio://sources/sttvaijcf7
    exclude-filter: 不存在
    exclude-type: vmess
    dialer-proxy: 回家
    override: {additional-prefix: "公司 ", additional-suffix: " +", proxy-name: [{pattern: HK, target: 香港}], udp: false, ip-version: ipv4}
  自建: {type: http, url: mio://sources/jatcky4o3p, exclude-filter: ^没有这个节点$}
  VPN: {type: http, url: mio://sources/swce5d6w4y, override: {additional-prefix: "VPN "}}
  备用节点: {type: http, url: mio://sources/kc5f3vyzhi}
  暂时不用: {type: http, url: mio://sources/sh2hhayekb, disabled: true}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [香港, 旧的, 旧路由器, DIRECT], include-all: true, default-selected: 香港}
  - {name: 旧的, type: select, disabled: true, include-all: true}
  - {name: 香港, <<: *test, use: [机场], filter: 香港}
  - {name: 备用, type: fallback, use: [自建], filter: 没有, empty-fallback: DIRECT}
rule-providers:
  广告: {type: http, url: mio://rulesets/gri5gmrl36}
  内网: {type: http, url: mio://rulesets/nyz4aevcm4}
rules:
  - RULE-SET,广告,REJECT
  - name: 工作
    note: 公司的服务固定使用香港
    rules:
      - RULE-SET,内网,DIRECT
      - DOMAIN-SUFFIX,example.com,香港
      - rule: DOMAIN-SUFFIX,example.net,香港
        note: 迁移完成前先停用
        disabled: true
  - DOMAIN-SUFFIX,example.org,旧的
  - SUB-RULE,(NETWORK,udp),UDP
  - GEOSITE,cn,DIRECT
  - GEOIP,CN,DIRECT
  - MATCH,节点选择
sub-rules:
  UDP:
    - DST-PORT,443,REJECT
    - {name: 游戏, disabled: true, rules: [''DST-PORT,3074,备用'']}
');
