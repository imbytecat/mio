PRAGMA user_version = 4;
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
CREATE TABLE sources(
  id TEXT PRIMARY KEY,
  rev INTEGER NOT NULL DEFAULT 1,
  spec TEXT NOT NULL,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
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
CREATE UNIQUE INDEX rulesets_name ON rulesets(spec ->> 'name');
CREATE UNIQUE INDEX sources_name ON sources(spec ->> 'name');
INSERT INTO devices VALUES('cd4ozda76l', 'dyktex2zow', '手机', 'QV3PEHAVXJWAHZHBJREPOI5C4A', 1798532185, 1798532185, 1);
INSERT INTO devices VALUES('llfm7rva6c', 'vrqzmnkhcy', '电脑', 'F6ASGME2T7ADG4IC2KGYFZGQPW', 1798532185, 1798532185, 1);
INSERT INTO geo VALUES('geosite', 'http://airport.example/geosite.dat');
INSERT INTO geo VALUES('geoip', 'http://airport.example/geoip.dat');
INSERT INTO geo VALUES('mmdb', 'http://airport.example/mmdb.dat');
INSERT INTO geo VALUES('asn', 'http://airport.example/asn.dat');
INSERT INTO profiles VALUES('dyktex2zow', '家里', 1, 'mixed-port: 7890
mode: rule
log-level: info

proxy-providers:
  机场: { type: http, url: mio://sources/v6pa3i3fur }
  自建节点: { type: http, url: mio://sources/xyxkxu6jwb }

proxy-groups:
  - name: 🚀 节点选择
    type: select
    include-all: true

rules:
  - MATCH,🚀 节点选择
', 1, 1, '', 1798532185, 1798532185);
INSERT INTO profiles VALUES('vrqzmnkhcy', '公司', 2, '# 还没有发布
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
    url: mio://sources/v6pa3i3fur
    exclude-filter: 不存在
    exclude-type: vmess
    dialer-proxy: 回家
    override: {additional-prefix: "公司 ", additional-suffix: " +", proxy-name: [{pattern: HK, target: 香港}], udp: false, ip-version: ipv4}
  自建: {type: http, url: mio://sources/xyxkxu6jwb}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [香港, DIRECT], include-all: true, default-selected: 香港}
  - {name: 香港, <<: *test, use: [机场], filter: 香港}
  - {name: 备用, type: fallback, use: [自建], filter: 没有, empty-fallback: DIRECT}
rule-providers:
  广告: {type: http, url: mio://rulesets/7xnwv4fdok}
  内网: {type: http, url: mio://rulesets/arfthuaqgb}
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
', 3, 2, 'v6pa3i3fur', 1798532185, 1798532185);
INSERT INTO rulesets VALUES('7xnwv4fdok', 1, '{"name":"广告","kind":"remote","note":"每 12 小时更新","url":"http://airport.example/ads.txt","interval":43200}', 1798532185, 1798532185);
INSERT INTO rulesets VALUES('arfthuaqgb', 1, '{"name":"公司内网","kind":"manual","text":"# 办公室\nDOMAIN-SUFFIX,corp.example.com\nIP-CIDR,10.0.0.0/8,no-resolve"}', 1798532185, 1798532185);
INSERT INTO rulesets VALUES('vxgz24c4id', 1, '{"name":"Agent 添加的规则","kind":"remote","url":"http://airport.example/ads.txt"}', 1798532185, 1798532185);
INSERT INTO sources VALUES('v6pa3i3fur', 1, '{"name":"机场","kind":"subscription","url":"http://airport.example/sub","header":{"Authorization":["Bearer secret"]},"interval":7200,"filter":"HK|US","excludeFilter":"过期","excludeType":"http|socks5","rename":[{"pattern":"^(\\w+) 0*(\\d+)$","target":"$1 $2"}],"flag":"add","prefix":"机场 ","suffix":" 专线","set":{"tfo":false,"udp":true}}', 1798532185, 1798532185);
INSERT INTO sources VALUES('xyxkxu6jwb', 1, '{"name":"自建节点","kind":"nodes","nodes":"# 家里的路由器\n- {name: 回家, type: socks5, server: home.example.net, port: 1080, username: me, password: \"1234\"}\n- name: 落地\n  type: trojan\n  server: 192.0.2.4\n  port: 443\n  password: pw\n  dialer-proxy: 回家\n"}', 1798532185, 1798532185);
INSERT INTO sources VALUES('onn2llz3n6', 1, '{"name":"打不开的机场","kind":"subscription","url":"http://127.0.0.1:9/sub","proxy":"socks5://127.0.0.1:9"}', 1798532185, 1798532185);
INSERT INTO sources VALUES('woa2ttebqn', 1, '{"name":"Agent 添加的机场","kind":"subscription","url":"http://airport.example/quiet"}', 1798532185, 1798532185);
INSERT INTO versions VALUES('dyktex2zow', 1, '', 1798532185, 'e95cca3803d52b1e885d77bffae69eb0408f9811201f599b856888e381ba9976', 'mixed-port: 7890
mode: rule
log-level: info

proxy-providers:
  机场: { type: http, url: mio://sources/v6pa3i3fur }
  自建节点: { type: http, url: mio://sources/xyxkxu6jwb }

proxy-groups:
  - name: 🚀 节点选择
    type: select
    include-all: true

rules:
  - MATCH,🚀 节点选择
');
INSERT INTO versions VALUES('vrqzmnkhcy', 1, '第一版', 1798532185, '467810eefdbbe56cd90189dbe0b8448f17c96f267b55a3df985cec73855534c0', '# 公司的电脑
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
    url: mio://sources/v6pa3i3fur
    exclude-filter: 不存在
    exclude-type: vmess
    dialer-proxy: 回家
    override: {additional-prefix: "公司 ", additional-suffix: " +", proxy-name: [{pattern: HK, target: 香港}], udp: false, ip-version: ipv4}
  自建: {type: http, url: mio://sources/xyxkxu6jwb}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [香港, DIRECT], include-all: true, default-selected: 香港}
  - {name: 香港, <<: *test, use: [机场], filter: 香港}
  - {name: 备用, type: fallback, use: [自建], filter: 没有, empty-fallback: DIRECT}
rule-providers:
  广告: {type: http, url: mio://rulesets/7xnwv4fdok}
  内网: {type: http, url: mio://rulesets/arfthuaqgb}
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
INSERT INTO versions VALUES('vrqzmnkhcy', 2, '', 1798532185, '4e92553c417dc5c0f355b4af8f559661531927b63cde03bf9b098f22b78cdaa9', '# 公司的电脑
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
    url: mio://sources/v6pa3i3fur
    exclude-filter: 不存在
    exclude-type: vmess
    dialer-proxy: 回家
    override: {additional-prefix: "公司 ", additional-suffix: " +", proxy-name: [{pattern: HK, target: 香港}], udp: false, ip-version: ipv4}
  自建: {type: http, url: mio://sources/xyxkxu6jwb}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [香港, DIRECT], include-all: true, default-selected: 香港}
  - {name: 香港, <<: *test, use: [机场], filter: 香港}
  - {name: 备用, type: fallback, use: [自建], filter: 没有, empty-fallback: DIRECT}
rule-providers:
  广告: {type: http, url: mio://rulesets/7xnwv4fdok}
  内网: {type: http, url: mio://rulesets/arfthuaqgb}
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
