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
INSERT INTO admin VALUES(1, '$argon2id$v=19$m=65536,t=3,p=2$iFov4PPKceng7p5jmkf+Fw$blkNe0T77p3tZbWL8qCUPtS86tMlwnLAvA09m1Gr7lI', 1);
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
INSERT INTO mcp_keys VALUES('4IACW2L3Y73673YAPY7QOUI63T', 'inspect', X'2F15A14B43CC7107F1BB677A8DC272EA1CE46EE611967A3634B995A0D342E35A', 'mio_mcp_QQxkRLKP', 'inspect', 'dsxexqwrgk', 1798614831, 0, 0);
INSERT INTO mcp_keys VALUES('YCGIDDTKJ7PL2ESDQXVUP5R6GO', 'read', X'E429AA7CF75036F6CF420BBF1E3F79F3F48F91369D90C4A6BCA9F72B7ABB3D6D', 'mio_mcp_sC1KKhQr', 'read', 'dsxexqwrgk', 1798614831, 0, 0);
INSERT INTO mcp_keys VALUES('ETNZZ56ANAYLCGVBGPGEHIHUU6', 'edit', X'E1C4966FD899D56A5B423B64C204559085336ACD4610B6FE74AE6EBAF66DFB08', 'mio_mcp_F739csU8', 'edit', 'dsxexqwrgk', 1798614831, 0, 0);
INSERT INTO mcp_keys VALUES('CIOLB7FPQ7YXVINEMUQ2OWBAL6', 'publish', X'609926124EE3CC43AE68392C58A19D156EE84A297C9D53179C027CEBABC5FFCE', 'mio_mcp_rAzPrKxo', 'publish', NULL, 1798614831, 0, 0);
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
INSERT INTO sessions VALUES('LLwOOP66P9R5YQEydTV-AGIaK2-0rF9ClAtLPw5fTaU', X'257F030102FF800001020108446561646C696E6501FF8200010656616C75657301FF8400000010FF810501010454696D6501FF8200000027FF83040101176D61705B737472696E675D696E74657266616365207B7D01FF8400010C01100000FFD1FF80010F01000000102830100000000000FFFF010609757365724167656E7406737472696E670C1D001B636F6E6E6563742D676F2F322E322E302028676F312E32372E3529076372656174656405696E743634040600FCD6695E5E0A6C61737441637469766505696E743634040600FCD6695E5E076E6574776F726B06737472696E670C0E000C3132372E302E302E312F33320A67656E65726174696F6E05696E7436340402000202696406737472696E670C1C001A5042355636585A484F47334F514952554945344637514849515200', 2524593.5);
INSERT INTO sources VALUES('sttvaijcf7', 1, 4, '{"key":"airport","name":"机场","kind":"subscription","url":"http://airport.example/sub","header":{"Authorization":["Bearer secret"]},"interval":7200,"filter":"HK|US","excludeFilter":"过期","excludeType":"http|socks5","rename":[{"pattern":"^(\\w+) 0*(\\d+)$","target":"$1 $2"}],"flag":"add","prefix":"机场 ","suffix":" 专线","set":{"tfo":false,"udp":true}}', 1798614831, 1798614831);
INSERT INTO sources VALUES('jatcky4o3p', 1, 1, '{"key":"nodes","name":"自建节点","kind":"nodes","nodes":"# 家里的路由器\n- {name: 回家, type: socks5, server: home.example.net, port: 1080, username: me, password: \"1234\"}\n- name: 落地\n  type: trojan\n  server: 192.0.2.4\n  port: 443\n  password: pw\n  dialer-proxy: 回家\n- {name: 旧路由器, type: socks5, server: old.example.net, port: 1080, disabled: true}\n"}', 1798614831, 1798614831);
INSERT INTO sources VALUES('sh2hhayekb', 1, 5, '{"key":"sub","name":"打不开的机场","kind":"subscription","url":"http://127.0.0.1:9/sub","proxy":"socks5://127.0.0.1:9"}', 1798614831, 1798614831);
INSERT INTO sources VALUES('swce5d6w4y', 1, 2, '{"key":"vpn","name":"VPN","kind":"script","script":"const row = /\u003ctd\u003e(.+?)\u003c\\/td\u003e\u003ctd\u003e(.+?)\u003c\\/td\u003e\u003ctd\u003e(\\d+)\u003c\\/td\u003e/g\n\nasync function main({ username, password }) {\n  const page = await fetch(''http://airport.example/servers'')\n  const nodes = Array.from((await page.text()).matchAll(row), ([, name, server, port]) =\u003e ({\n    name, type: ''socks5'', server, port: Number(port), username, password,\n  }))\n  console.log(nodes.length, username)\n  return nodes\n}\n","variables":{"password":{"value":"p@ss 词","secret":true},"username":{"value":"me"}},"interval":86400}', 1798614831, 1798614831);
INSERT INTO sources VALUES('kc5f3vyzhi', 2, 3, '{"key":"nodes-2","name":"备用节点","kind":"nodes","disabled":true,"nodes":"- {name: 备用, type: socks5, server: spare.example.net, port: 1080}\n"}', 1798614831, 1798614831);
INSERT INTO sources VALUES('gp65irum6s', 1, 6, '{"key":"agent","name":"Agent 添加的机场","kind":"subscription","url":"http://airport.example/quiet","outside":true,"excludeFilter":"剩余|到期|过期|有效期|重置|官网|网址|网站|客服|频道|公告|TG群|电报群|交流群|[Ee]xpire|EXPIRE|[Tt]raffic|TRAFFIC"}', 1798614831, 1798614831);
INSERT INTO sources VALUES('mwpjkwsbrv', 1, 7, '{"key":"agent-2","name":"Agent 经代理添加的机场","kind":"subscription","url":"https://airport.example/sub","proxy":"http://proxy.example:3128","outside":true,"proxyOutside":true,"excludeFilter":"剩余|到期|过期|有效期|重置|官网|网址|网站|客服|频道|公告|TG群|电报群|交流群|[Ee]xpire|EXPIRE|[Tt]raffic|TRAFFIC"}', 1798614831, 1798614831);
INSERT INTO upstream VALUES('proxy sttvaijcf7', 'b415ca3cc97e513b2b00c556d57b03713334771c6f68b500628e619105d3606a', 'upload=1; download=2; total=1073741824; expire=4102444800', 1798614831, 1798614831, 1798614831, '', '2ed0f7fbbb478c8b4598e384a772b0366ffd0d609f57c44524e57f39483e815d', X'70726F786965733A0A20202D207B6E616D653A20484B2030312C20747970653A2073732C207365727665723A20312E312E312E312C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A20202D207B6E616D653A2055532030312C20747970653A2073732C207365727665723A20322E322E322E322C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A');
INSERT INTO upstream VALUES('proxy sh2hhayekb', '', '', 0, 0, 1798614831, '无法连接代理：连接被拒绝', '', NULL);
INSERT INTO upstream VALUES('proxy swce5d6w4y', '97cbcddf73ca70a536659e52113ccaefe66b1a3c89d6ba2a72ddd253911c7d0e', '', 1798614831, 1798614831, 1798614831, '', '6a1a2b12fe9f95feae291f45841f3b898ce359eef2b1020622ed72df5b54be17', X'5B7B226E616D65223A22486F6E67204B6F6E67222C2274797065223A22736F636B7335222C22736572766572223A22686B2E76706E2E6578616D706C65222C22706F7274223A313038302C22757365726E616D65223A226D65222C2270617373776F7264223A227040737320E8AF8D227D2C7B226E616D65223A22556E6974656420537461746573222C2274797065223A22736F636B7335222C22736572766572223A2275732E76706E2E6578616D706C65222C22706F7274223A313038312C22757365726E616D65223A226D65222C2270617373776F7264223A227040737320E8AF8D227D5D');
INSERT INTO upstream VALUES('rule gri5gmrl36', 'f2eea743753993ac5a559c7136c31827923b8651552e344f046365e11d7646ea', '', 1798614831, 1798614831, 1798614831, '', '8b0e0abab87bdbb69491a3379840351dd96157949a31b3fbaf6de62fb59fc4ce', X'2B2E6164732E6578616D706C650A747261636B65722E6578616D706C650A');
INSERT INTO upstream VALUES('proxy gp65irum6s', '4def7f2da8b29dc006c25fb7ac9378da09eb1ccd0699e108c60655934e26b861', '', 1798614831, 1798614831, 1798614831, '', '2ed0f7fbbb478c8b4598e384a772b0366ffd0d609f57c44524e57f39483e815d', X'70726F786965733A0A20202D207B6E616D653A20484B2030312C20747970653A2073732C207365727665723A20312E312E312E312C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A20202D207B6E616D653A2055532030312C20747970653A2073732C207365727665723A20322E322E322E322C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A');
INSERT INTO upstream VALUES('proxy mwpjkwsbrv', '', '', 0, 0, 1798614831, '无法连接代理：域名不存在', '', NULL);
INSERT INTO upstream VALUES('rule ikibwmxihu', 'c8136aee818225f8451d445f1df64637420a46ddd617df4721cdf6ee6e1f9da8', '', 1798614831, 1798614831, 1798614831, '', '8b0e0abab87bdbb69491a3379840351dd96157949a31b3fbaf6de62fb59fc4ce', X'2B2E6164732E6578616D706C650A747261636B65722E6578616D706C650A');
INSERT INTO upstream VALUES('geo geosite', 'f2fa2e9fe0a875166c9edd4422e828fe03bbd78147ddba6e85a2c1f643bddb40', '', 1798614831, 1798614831, 1798614831, '', '03484bda881156102de7a22b71d0c003664d5641f68feaa60e13973381f1a811', X'0A140A02434E120E0802120A6578616D706C652E636E0A2E0A064F50454E4149120E0802120A6F70656E61692E636F6D121408031210636861742E6578616D706C652E636F6D');
INSERT INTO upstream VALUES('geo mmdb', '232922f9c00666e2d83b473a86e110a858301f284241e7c05458655de0569265', '', 1798614831, 1798614831, 1798614831, '', '744df941aa9b8f456a01a359f9a011f93d79d4cc127db6601dc72c09ae04dfdb', X'ABCDEF4D61784D696E642E636F6D');
INSERT INTO upstream VALUES('geo geoip', '3c6448d75b0f6605918542aace37327936d3917c7ba1f43d8ee669b7514472b5', '', 1798614831, 1798614831, 1798614831, '', '39bec8f71be0952e52edb91fbc96d18b95567bfb5d46db98d51375f1a6634a31', X'0A0E0A02434E12080A04010001001018');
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
INSERT INTO visits VALUES(1, '6oah5olgjd', 1798614831, '127.0.0.1', 'Go-http-client/1.1', 'config', '', 1, '');
INSERT INTO visits VALUES(2, '6oah5olgjd', 1798614831, '127.0.0.1', 'Go-http-client/1.1', 'geo', 'geosite', 0, '');
INSERT INTO visits VALUES(3, 'qxzojxjyn3', 1798614831, '127.0.0.1', 'Go-http-client/1.1', 'config', '', 2, '');
INSERT INTO visits VALUES(4, 'qxzojxjyn3', 1798614831, '127.0.0.1', 'Go-http-client/1.1', 'geo', 'geosite', 0, '');
INSERT INTO visits VALUES(5, 'wphrcnees3', 1798614831, '127.0.0.1', 'Go-http-client/1.1', 'nodes', 'mihomo', 0, '');
INSERT INTO visits VALUES(6, 'hi5uix7ydb', 1798614831, '127.0.0.1', 'Go-http-client/1.1', 'nodes', 'links', 0, '');
