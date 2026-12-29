PRAGMA user_version = 9;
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
  -- 'config', or 'geo' for a Geo database.
  kind TEXT NOT NULL,
  -- Which database.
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
INSERT INTO admin VALUES(1, '$argon2id$v=19$m=65536,t=3,p=2$UXj/iSLp5bY+X9ph2HavDg$g3zAV8ZWTeq5VZMugeXlWA/05GFepYkkDDX8faBaya4', 1);
INSERT INTO devices VALUES('y2yh4wfrso', '6xgucur433', '手机', '7W64FFRKFOIIX6C2VQ6KZPMJFE', 1798576667, 1798576667, 1);
INSERT INTO devices VALUES('wqvimwpzif', 'kxxjqb2xfw', '电脑', 'Y7GUFSTQIQ5UTGIBCLN3N2VVB4', 1798576667, 1798576667, 1);
INSERT INTO geo VALUES('geoip', 'http://airport.example/geoip.dat', 0);
INSERT INTO geo VALUES('mmdb', 'http://airport.example/mmdb.dat', 0);
INSERT INTO geo VALUES('asn', 'http://airport.example/asn.dat', 0);
INSERT INTO geo VALUES('geosite', 'http://airport.example/geosite.dat', 1);
INSERT INTO mcp_keys VALUES('VULRMAUQQWZYQG6F4OUO57RBBH', 'edit', X'C3F6627E7571E516F92D7A6FC40BF359B0D926FB0A4AFE5DAE5F7CA3E16232F4', 'mio_mcp_yj-gV49B', 'edit', '6xgucur433', 1798576667, 0, 0);
INSERT INTO mcp_keys VALUES('CMVVJRAVO2EBR6PEXRZSKPFAVU', 'publish', X'FC7EE778CE778E090AD09B2CD3263762A60CA184A9A9FA829EC6E1FE12B7BA32', 'mio_mcp_bjcFlRN8', 'publish', NULL, 1798576667, 0, 0);
INSERT INTO mcp_keys VALUES('H5VILNZFT7FG6VLHB3ONTZZ47V', 'inspect', X'E009E447875A8B14EB525943EB154589C85552B17E435C0A9B1281AB1C45C91A', 'mio_mcp_wiVDahV6', 'inspect', '6xgucur433', 1798576667, 0, 0);
INSERT INTO mcp_keys VALUES('UCXRLNJKSXKHSZWJ36M77TNUFB', 'read', X'E27703EBF1E1017F55D91F7D330B7B8BF6D6A55E7F8E31BD5C4A1F32652667EC', 'mio_mcp_-xrBJs32', 'read', '6xgucur433', 1798576667, 0, 0);
INSERT INTO profiles VALUES('6xgucur433', '家里', 1, 'mixed-port: 7890
mode: rule
log-level: info

proxy-providers:
  nodes: { type: http, url: mio://sources/yjx3gl4fkr }
  airport: { type: http, url: mio://sources/fsi24ool4x }

proxy-groups:
  - name: 🚀 节点选择
    type: select
    include-all: true

rules:
  - MATCH,🚀 节点选择
', 1, 1, '', 1798576667, 1798576667);
INSERT INTO profiles VALUES('kxxjqb2xfw', '公司', 2, '# 还没有发布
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
    url: mio://sources/fsi24ool4x
    exclude-filter: 不存在
    exclude-type: vmess
    dialer-proxy: 回家
    override: {additional-prefix: "公司 ", additional-suffix: " +", proxy-name: [{pattern: HK, target: 香港}], udp: false, ip-version: ipv4}
  自建: {type: http, url: mio://sources/yjx3gl4fkr, exclude-filter: ^没有这个节点$}
  VPN: {type: http, url: mio://sources/rtb63ogvnt, override: {additional-prefix: "VPN "}}
  备用节点: {type: http, url: mio://sources/2okxl6ohrw}
  暂时不用: {type: http, url: mio://sources/sxmf6zqjny, disabled: true}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [香港, 旧的, 旧路由器, DIRECT], include-all: true, default-selected: 香港}
  - {name: 旧的, type: select, disabled: true, include-all: true}
  - {name: 香港, <<: *test, use: [机场], filter: 香港}
  - {name: 备用, type: fallback, use: [自建], filter: 没有, empty-fallback: DIRECT}
rule-providers:
  广告: {type: http, url: mio://rulesets/5ikhoszeyz}
  内网: {type: http, url: mio://rulesets/arsxjhwqfo}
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
', 3, 2, 'fsi24ool4x', 1798576667, 1798576667);
INSERT INTO rulesets VALUES('5ikhoszeyz', 1, 2, '{"key":"ads","name":"广告","kind":"remote","note":"每 12 小时更新","url":"http://airport.example/ads.txt","interval":43200}', 1798576667, 1798576667);
INSERT INTO rulesets VALUES('arsxjhwqfo', 1, 1, '{"key":"Office.LAN@work","name":"公司内网, 不走代理","kind":"manual","text":"# 办公室\nDOMAIN-SUFFIX,corp.example.com\nIP-CIDR,10.0.0.0/8,no-resolve"}', 1798576667, 1798576667);
INSERT INTO rulesets VALUES('bsgeqba25e', 1, 3, '{"key":"agent","name":"Agent 添加的规则","kind":"remote","url":"http://airport.example/ads.txt","outside":true}', 1798576667, 1798576667);
INSERT INTO sessions VALUES('Mfcoh5XjvsGN0V4y9q-kBW9qq4ALotpazVW0OT4QHeU', X'257F030102FF800001020108446561646C696E6501FF8200010656616C75657301FF8400000010FF810501010454696D6501FF8200000027FF83040101176D61705B737472696E675D696E74657266616365207B7D01FF8400010C01100000FFD1FF80010F01000000102830100000000000FFFF010602696406737472696E670C1C001A32445636485942364E4C4742584A333432464341483546334F5A09757365724167656E7406737472696E670C1D001B636F6E6E6563742D676F2F322E322E302028676F312E32372E3529076372656174656405696E743634040600FCD66834360A6C61737441637469766505696E743634040600FCD6683436076E6574776F726B06737472696E670C0E000C3132372E302E302E312F33320A67656E65726174696F6E05696E7436340402000200', 2524593.5);
INSERT INTO sources VALUES('fsi24ool4x', 1, 4, '{"key":"airport","name":"机场","kind":"subscription","url":"http://airport.example/sub","header":{"Authorization":["Bearer secret"]},"interval":7200,"filter":"HK|US","excludeFilter":"过期","excludeType":"http|socks5","rename":[{"pattern":"^(\\w+) 0*(\\d+)$","target":"$1 $2"}],"flag":"add","prefix":"机场 ","suffix":" 专线","set":{"tfo":false,"udp":true}}', 1798576667, 1798576667);
INSERT INTO sources VALUES('yjx3gl4fkr', 1, 1, '{"key":"nodes","name":"自建节点","kind":"nodes","nodes":"# 家里的路由器\n- {name: 回家, type: socks5, server: home.example.net, port: 1080, username: me, password: \"1234\"}\n- name: 落地\n  type: trojan\n  server: 192.0.2.4\n  port: 443\n  password: pw\n  dialer-proxy: 回家\n- {name: 旧路由器, type: socks5, server: old.example.net, port: 1080, disabled: true}\n"}', 1798576667, 1798576667);
INSERT INTO sources VALUES('sxmf6zqjny', 1, 5, '{"key":"sub","name":"打不开的机场","kind":"subscription","url":"http://127.0.0.1:9/sub","proxy":"socks5://127.0.0.1:9"}', 1798576667, 1798576667);
INSERT INTO sources VALUES('rtb63ogvnt', 1, 2, '{"key":"vpn","name":"VPN","kind":"subscription","url":"http://airport.example/servers","interval":86400,"script":"const row = /\u003ctd\u003e(.+?)\u003c\\/td\u003e\u003ctd\u003e(.+?)\u003c\\/td\u003e\u003ctd\u003e(\\d+)\u003c\\/td\u003e/g\n\nfunction main(content, { username, password }) {\n  const nodes = Array.from(content.matchAll(row), ([, name, server, port]) =\u003e ({\n    name, type: ''socks5'', server, port: Number(port), username, password,\n  }))\n  console.log(nodes.length, username)\n  return nodes\n}\n","variables":{"password":{"value":"p@ss 词","secret":true},"username":{"value":"me"}}}', 1798576667, 1798576667);
INSERT INTO sources VALUES('2okxl6ohrw', 2, 3, '{"key":"nodes-2","name":"备用节点","kind":"nodes","disabled":true,"nodes":"- {name: 备用, type: socks5, server: spare.example.net, port: 1080}\n"}', 1798576667, 1798576667);
INSERT INTO sources VALUES('5jlvvshzht', 1, 6, '{"key":"agent","name":"Agent 添加的机场","kind":"subscription","url":"http://airport.example/quiet","outside":true,"excludeFilter":"剩余|到期|过期|有效期|重置|官网|网址|网站|客服|频道|公告|TG群|电报群|交流群|[Ee]xpire|EXPIRE|[Tt]raffic|TRAFFIC"}', 1798576667, 1798576667);
INSERT INTO sources VALUES('3jlqvatwqq', 1, 7, '{"key":"agent-2","name":"Agent 经代理添加的机场","kind":"subscription","url":"https://airport.example/sub","proxy":"http://proxy.example:3128","outside":true,"proxyOutside":true,"excludeFilter":"剩余|到期|过期|有效期|重置|官网|网址|网站|客服|频道|公告|TG群|电报群|交流群|[Ee]xpire|EXPIRE|[Tt]raffic|TRAFFIC"}', 1798576667, 1798576667);
INSERT INTO upstream VALUES('proxy fsi24ool4x', 'b415ca3cc97e513b2b00c556d57b03713334771c6f68b500628e619105d3606a', 'upload=1; download=2; total=1073741824; expire=4102444800', 1798576667, 1798576667, 1798576667, '', '2ed0f7fbbb478c8b4598e384a772b0366ffd0d609f57c44524e57f39483e815d', X'70726F786965733A0A20202D207B6E616D653A20484B2030312C20747970653A2073732C207365727665723A20312E312E312E312C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A20202D207B6E616D653A2055532030312C20747970653A2073732C207365727665723A20322E322E322E322C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A');
INSERT INTO upstream VALUES('proxy sxmf6zqjny', '', '', 0, 0, 1798576667, '无法连接代理：连接被拒绝', '', NULL);
INSERT INTO upstream VALUES('proxy rtb63ogvnt', '49824e827d0c53a8d84a590a792d71afc68dd17a7e2fd84dca8a577487c7e829', '', 1798576667, 1798576667, 1798576667, '', 'addfda6f166c4d75ae5e09a34448286c85eb0167c2801fc2bc18ee6ff4d61cd5', X'3C21646F63747970652068746D6C3E3C7469746C653E536572766572733C2F7469746C653E0A3C7461626C653E0A3C74723E3C74643E486F6E67204B6F6E673C2F74643E3C74643E686B2E76706E2E6578616D706C653C2F74643E3C74643E313038303C2F74643E3C2F74723E0A3C74723E3C74643E556E69746564205374617465733C2F74643E3C74643E75732E76706E2E6578616D706C653C2F74643E3C74643E313038313C2F74643E3C2F74723E0A3C2F7461626C653E0A');
INSERT INTO upstream VALUES('rule 5ikhoszeyz', 'f2eea743753993ac5a559c7136c31827923b8651552e344f046365e11d7646ea', '', 1798576667, 1798576667, 1798576667, '', '8b0e0abab87bdbb69491a3379840351dd96157949a31b3fbaf6de62fb59fc4ce', X'2B2E6164732E6578616D706C650A747261636B65722E6578616D706C650A');
INSERT INTO upstream VALUES('proxy 5jlvvshzht', '4def7f2da8b29dc006c25fb7ac9378da09eb1ccd0699e108c60655934e26b861', '', 1798576667, 1798576667, 1798576667, '', '2ed0f7fbbb478c8b4598e384a772b0366ffd0d609f57c44524e57f39483e815d', X'70726F786965733A0A20202D207B6E616D653A20484B2030312C20747970653A2073732C207365727665723A20312E312E312E312C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A20202D207B6E616D653A2055532030312C20747970653A2073732C207365727665723A20322E322E322E322C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A');
INSERT INTO upstream VALUES('proxy 3jlqvatwqq', '', '', 0, 0, 1798576667, '无法连接代理：域名不存在', '', NULL);
INSERT INTO upstream VALUES('rule bsgeqba25e', 'c8136aee818225f8451d445f1df64637420a46ddd617df4721cdf6ee6e1f9da8', '', 1798576667, 1798576667, 1798576667, '', '8b0e0abab87bdbb69491a3379840351dd96157949a31b3fbaf6de62fb59fc4ce', X'2B2E6164732E6578616D706C650A747261636B65722E6578616D706C650A');
INSERT INTO upstream VALUES('geo geosite', 'f2fa2e9fe0a875166c9edd4422e828fe03bbd78147ddba6e85a2c1f643bddb40', '', 1798576667, 1798576667, 1798576667, '', '03484bda881156102de7a22b71d0c003664d5641f68feaa60e13973381f1a811', X'0A140A02434E120E0802120A6578616D706C652E636E0A2E0A064F50454E4149120E0802120A6F70656E61692E636F6D121408031210636861742E6578616D706C652E636F6D');
INSERT INTO upstream VALUES('geo mmdb', '232922f9c00666e2d83b473a86e110a858301f284241e7c05458655de0569265', '', 1798576667, 1798576667, 1798576667, '', '744df941aa9b8f456a01a359f9a011f93d79d4cc127db6601dc72c09ae04dfdb', X'ABCDEF4D61784D696E642E636F6D');
INSERT INTO upstream VALUES('geo geoip', '3c6448d75b0f6605918542aace37327936d3917c7ba1f43d8ee669b7514472b5', '', 1798576667, 1798576667, 1798576667, '', '39bec8f71be0952e52edb91fbc96d18b95567bfb5d46db98d51375f1a6634a31', X'0A0E0A02434E12080A04010001001018');
INSERT INTO versions VALUES('6xgucur433', 1, '', 1798576667, '6b714d9b24e055f91c3aaf1533b53b424de1b3e8226eb56f25f7458b084a9c2d', 'mixed-port: 7890
mode: rule
log-level: info

proxy-providers:
  nodes: { type: http, url: mio://sources/yjx3gl4fkr }
  airport: { type: http, url: mio://sources/fsi24ool4x }

proxy-groups:
  - name: 🚀 节点选择
    type: select
    include-all: true

rules:
  - MATCH,🚀 节点选择
');
INSERT INTO versions VALUES('kxxjqb2xfw', 1, '第一版', 1798576667, 'a7de1814bee4d38cb6629d834c8c21c69446eee5373f544f14a2de7cef3cf06a', '# 公司的电脑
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
    url: mio://sources/fsi24ool4x
    exclude-filter: 不存在
    exclude-type: vmess
    dialer-proxy: 回家
    override: {additional-prefix: "公司 ", additional-suffix: " +", proxy-name: [{pattern: HK, target: 香港}], udp: false, ip-version: ipv4}
  nodes: {type: http, url: mio://sources/yjx3gl4fkr, exclude-filter: ^没有这个节点$}
  VPN: {type: http, url: mio://sources/rtb63ogvnt, override: {additional-prefix: "VPN "}}
  nodes-2: {type: http, url: mio://sources/2okxl6ohrw}
  sub: {type: http, url: mio://sources/sxmf6zqjny, disabled: true}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [香港, 旧的, 旧路由器, DIRECT], include-all: true, default-selected: 香港}
  - {name: 旧的, type: select, disabled: true, include-all: true}
  - {name: 香港, <<: *test, use: [airport], filter: 香港}
  - {name: 备用, type: fallback, use: [nodes], filter: 没有, empty-fallback: DIRECT}
rule-providers:
  ads: {type: http, url: mio://rulesets/5ikhoszeyz}
  Office.LAN@work: {type: http, url: mio://rulesets/arsxjhwqfo}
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
INSERT INTO versions VALUES('kxxjqb2xfw', 2, '', 1798576667, '8c9874b715c9a3057550aa77afde8f447dc5ff55ab5eeb06dd3c7404c45e15f8', '# 公司的电脑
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
    url: mio://sources/fsi24ool4x
    exclude-filter: 不存在
    exclude-type: vmess
    dialer-proxy: 回家
    override: {additional-prefix: "公司 ", additional-suffix: " +", proxy-name: [{pattern: HK, target: 香港}], udp: false, ip-version: ipv4}
  自建: {type: http, url: mio://sources/yjx3gl4fkr, exclude-filter: ^没有这个节点$}
  VPN: {type: http, url: mio://sources/rtb63ogvnt, override: {additional-prefix: "VPN "}}
  备用节点: {type: http, url: mio://sources/2okxl6ohrw}
  暂时不用: {type: http, url: mio://sources/sxmf6zqjny, disabled: true}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [香港, 旧的, 旧路由器, DIRECT], include-all: true, default-selected: 香港}
  - {name: 旧的, type: select, disabled: true, include-all: true}
  - {name: 香港, <<: *test, use: [机场], filter: 香港}
  - {name: 备用, type: fallback, use: [自建], filter: 没有, empty-fallback: DIRECT}
rule-providers:
  广告: {type: http, url: mio://rulesets/5ikhoszeyz}
  内网: {type: http, url: mio://rulesets/arsxjhwqfo}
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
INSERT INTO visits VALUES(1, 'y2yh4wfrso', 1798576667, '127.0.0.1', 'Go-http-client/1.1', 'config', '', 1, '');
INSERT INTO visits VALUES(2, 'y2yh4wfrso', 1798576667, '127.0.0.1', 'Go-http-client/1.1', 'geo', 'geosite', 0, '');
INSERT INTO visits VALUES(3, 'wqvimwpzif', 1798576667, '127.0.0.1', 'Go-http-client/1.1', 'config', '', 2, '');
INSERT INTO visits VALUES(4, 'wqvimwpzif', 1798576667, '127.0.0.1', 'Go-http-client/1.1', 'geo', 'geosite', 0, '');
