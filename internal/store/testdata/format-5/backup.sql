PRAGMA user_version = 5;
CREATE TABLE admin(
  id INTEGER PRIMARY KEY CHECK (id = 1),
  password_hash TEXT NOT NULL,
  generation INTEGER NOT NULL
);
CREATE TABLE devices(
  id TEXT PRIMARY KEY,
  profile TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  -- What its address ends with, and all it takes to get the config.
  token TEXT UNIQUE NOT NULL,
  created INTEGER NOT NULL,
  last_used INTEGER NOT NULL DEFAULT 0,
  uses INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE geo(
  name TEXT PRIMARY KEY,
  url TEXT NOT NULL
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
  spec TEXT NOT NULL,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
CREATE TABLE sessions(token TEXT PRIMARY KEY, data BLOB NOT NULL, expiry REAL NOT NULL);
CREATE TABLE sources(
  id TEXT PRIMARY KEY,
  rev INTEGER NOT NULL DEFAULT 1,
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
  -- 'config', or 'geo' for a Geo database.
  kind TEXT NOT NULL,
  -- Which database.
  name TEXT NOT NULL,
  -- The published version a config came from.
  version INTEGER NOT NULL DEFAULT 0,
  -- Why the device got nothing; '' when it got the file.
  error TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX rulesets_name ON rulesets(spec ->> 'name');
CREATE INDEX sessions_expiry_idx ON sessions(expiry);
CREATE UNIQUE INDEX sources_name ON sources(spec ->> 'name');
CREATE INDEX visits_device ON visits(device, id);
INSERT INTO admin VALUES(1, '', 0);
INSERT INTO devices VALUES('cwztfby6cr', 'ejucet34b4', '手机', 'FQZUFZTZ5NFLVU2DZWUFVYERPQ', 1798532136, 1798532136, 1);
INSERT INTO devices VALUES('t3m3re32qy', 'o5qgh7xt6z', '电脑', 'BT3XHFLNNAREGNTRFCT3MMENZ2', 1798532136, 1798532136, 1);
INSERT INTO geo VALUES('geosite', 'http://airport.example/geosite.dat');
INSERT INTO geo VALUES('geoip', 'http://airport.example/geoip.dat');
INSERT INTO geo VALUES('mmdb', 'http://airport.example/mmdb.dat');
INSERT INTO geo VALUES('asn', 'http://airport.example/asn.dat');
INSERT INTO profiles VALUES('ejucet34b4', '家里', 1, 'mixed-port: 7890
mode: rule
log-level: info

proxy-providers:
  机场: { type: http, url: mio://sources/plfsftdfse }
  自建节点: { type: http, url: mio://sources/an4uh4f3vn }

proxy-groups:
  - name: 🚀 节点选择
    type: select
    include-all: true

rules:
  - MATCH,🚀 节点选择
', 1, 1, '', 1798532136, 1798532136);
INSERT INTO profiles VALUES('o5qgh7xt6z', '公司', 2, '# 还没有发布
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
    url: mio://sources/plfsftdfse
    exclude-filter: 不存在
    exclude-type: vmess
    dialer-proxy: 回家
    override: {additional-prefix: "公司 ", additional-suffix: " +", proxy-name: [{pattern: HK, target: 香港}], udp: false, ip-version: ipv4}
  自建: {type: http, url: mio://sources/an4uh4f3vn}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [香港, DIRECT], include-all: true, default-selected: 香港}
  - {name: 香港, <<: *test, use: [机场], filter: 香港}
  - {name: 备用, type: fallback, use: [自建], filter: 没有, empty-fallback: DIRECT}
rule-providers:
  广告: {type: http, url: mio://rulesets/6ntbqup3zh}
  内网: {type: http, url: mio://rulesets/rxwzi425rn}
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
  - SUB-RULE,(NETWORK,udp),UDP
  - GEOSITE,cn,DIRECT
  - GEOIP,CN,DIRECT
  - MATCH,节点选择
sub-rules:
  UDP:
    - DST-PORT,443,REJECT
    - {name: 游戏, disabled: true, rules: [''DST-PORT,3074,备用'']}
', 3, 2, 'plfsftdfse', 1798532136, 1798532136);
INSERT INTO rulesets VALUES('6ntbqup3zh', 1, '{"name":"广告","kind":"remote","note":"每 12 小时更新","url":"http://airport.example/ads.txt","interval":43200}', 1798532136, 1798532136);
INSERT INTO rulesets VALUES('rxwzi425rn', 1, '{"name":"公司内网","kind":"manual","text":"# 办公室\nDOMAIN-SUFFIX,corp.example.com\nIP-CIDR,10.0.0.0/8,no-resolve"}', 1798532136, 1798532136);
INSERT INTO rulesets VALUES('cl55gxsuoh', 1, '{"name":"Agent 添加的规则","kind":"remote","url":"http://airport.example/ads.txt","outside":true}', 1798532136, 1798532136);
INSERT INTO sources VALUES('plfsftdfse', 1, '{"name":"机场","kind":"subscription","url":"http://airport.example/sub","header":{"Authorization":["Bearer secret"]},"interval":7200,"filter":"HK|US","excludeFilter":"过期","excludeType":"http|socks5","rename":[{"pattern":"^(\\w+) 0*(\\d+)$","target":"$1 $2"}],"flag":"add","prefix":"机场 ","suffix":" 专线","set":{"tfo":false,"udp":true}}', 1798532136, 1798532136);
INSERT INTO sources VALUES('an4uh4f3vn', 1, '{"name":"自建节点","kind":"nodes","nodes":"# 家里的路由器\n- {name: 回家, type: socks5, server: home.example.net, port: 1080, username: me, password: \"1234\"}\n- name: 落地\n  type: trojan\n  server: 192.0.2.4\n  port: 443\n  password: pw\n  dialer-proxy: 回家\n"}', 1798532136, 1798532136);
INSERT INTO sources VALUES('ek566zwrne', 1, '{"name":"打不开的机场","kind":"subscription","url":"http://127.0.0.1:9/sub","proxy":"socks5://127.0.0.1:9"}', 1798532136, 1798532136);
INSERT INTO sources VALUES('d46qjfjehn', 1, '{"name":"Agent 添加的机场","kind":"subscription","url":"http://airport.example/quiet","outside":true,"excludeFilter":"剩余|到期|过期|有效期|重置|官网|网址|网站|客服|频道|公告|TG群|电报群|交流群|[Ee]xpire|EXPIRE|[Tt]raffic|TRAFFIC"}', 1798532136, 1798532136);
INSERT INTO versions VALUES('ejucet34b4', 1, '', 1798532136, '21fc87f196c841ca7d65762850c781d408bd959bf6f66990ce9b7f6336734992', 'mixed-port: 7890
mode: rule
log-level: info

proxy-providers:
  机场: { type: http, url: mio://sources/plfsftdfse }
  自建节点: { type: http, url: mio://sources/an4uh4f3vn }

proxy-groups:
  - name: 🚀 节点选择
    type: select
    include-all: true

rules:
  - MATCH,🚀 节点选择
');
INSERT INTO versions VALUES('o5qgh7xt6z', 1, '第一版', 1798532136, '56da19e0803b07c3b1cb95a4c106c49ff101cffddad56304d10a0ba79b9173dc', '# 公司的电脑
mixed-port: 7891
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
    url: mio://sources/plfsftdfse
    exclude-filter: 不存在
    exclude-type: vmess
    dialer-proxy: 回家
    override: {additional-prefix: "公司 ", additional-suffix: " +", proxy-name: [{pattern: HK, target: 香港}], udp: false, ip-version: ipv4}
  自建: {type: http, url: mio://sources/an4uh4f3vn}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [香港, DIRECT], include-all: true, default-selected: 香港}
  - {name: 香港, <<: *test, use: [机场], filter: 香港}
  - {name: 备用, type: fallback, use: [自建], filter: 没有, empty-fallback: DIRECT}
rule-providers:
  广告: {type: http, url: mio://rulesets/6ntbqup3zh}
  内网: {type: http, url: mio://rulesets/rxwzi425rn}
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
  - SUB-RULE,(NETWORK,udp),UDP
  - GEOSITE,cn,DIRECT
  - GEOIP,CN,DIRECT
  - MATCH,节点选择
sub-rules:
  UDP:
    - DST-PORT,443,REJECT
    - {name: 游戏, disabled: true, rules: [''DST-PORT,3074,备用'']}
');
INSERT INTO versions VALUES('o5qgh7xt6z', 2, '', 1798532136, 'b57390ab4fa8ce7e5b5d17578e541ae13d7b5092984109da8e79cb72f859747b', '# 公司的电脑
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
    url: mio://sources/plfsftdfse
    exclude-filter: 不存在
    exclude-type: vmess
    dialer-proxy: 回家
    override: {additional-prefix: "公司 ", additional-suffix: " +", proxy-name: [{pattern: HK, target: 香港}], udp: false, ip-version: ipv4}
  自建: {type: http, url: mio://sources/an4uh4f3vn}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [香港, DIRECT], include-all: true, default-selected: 香港}
  - {name: 香港, <<: *test, use: [机场], filter: 香港}
  - {name: 备用, type: fallback, use: [自建], filter: 没有, empty-fallback: DIRECT}
rule-providers:
  广告: {type: http, url: mio://rulesets/6ntbqup3zh}
  内网: {type: http, url: mio://rulesets/rxwzi425rn}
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
  - SUB-RULE,(NETWORK,udp),UDP
  - GEOSITE,cn,DIRECT
  - GEOIP,CN,DIRECT
  - MATCH,节点选择
sub-rules:
  UDP:
    - DST-PORT,443,REJECT
    - {name: 游戏, disabled: true, rules: [''DST-PORT,3074,备用'']}
');
