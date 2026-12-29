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
INSERT INTO admin VALUES(1, '$argon2id$v=19$m=65536,t=3,p=2$MhcN3hIN3QD+xqHFyC0BDQ$ZvM5Xdz8oNjvWqEAHaPaAJpAbf0+4Q7z1x72pw3+OWE', 1);
INSERT INTO devices VALUES('cwztfby6cr', 'ejucet34b4', '手机', 'FQZUFZTZ5NFLVU2DZWUFVYERPQ', 1798532136, 1798532136, 1);
INSERT INTO devices VALUES('t3m3re32qy', 'o5qgh7xt6z', '电脑', 'BT3XHFLNNAREGNTRFCT3MMENZ2', 1798532136, 1798532136, 1);
INSERT INTO geo VALUES('geosite', 'http://airport.example/geosite.dat');
INSERT INTO geo VALUES('geoip', 'http://airport.example/geoip.dat');
INSERT INTO geo VALUES('mmdb', 'http://airport.example/mmdb.dat');
INSERT INTO geo VALUES('asn', 'http://airport.example/asn.dat');
INSERT INTO mcp_keys VALUES('MRNWPHFYRUFNKMJAZNHEQB46KU', 'inspect', X'B1ECDC6DF6F24C63C09E89DDB92405FAB0CCC8381392CC58D6E7C473B0AEFECA', 'mio_mcp_Yi-YIyQ5', 'inspect', 'ejucet34b4', 1798532136, 0, 0);
INSERT INTO mcp_keys VALUES('B7NR4HREYV7SCDS4BZ2CITVCMC', 'read', X'B429B03BA2D981199AA5016F574190552E12E2C34F800520DCE3B6984F010261', 'mio_mcp_GvGugzAF', 'read', 'ejucet34b4', 1798532136, 0, 0);
INSERT INTO mcp_keys VALUES('FL2Z4AFP2LA6DZB3JNIQCHB3UN', 'edit', X'F7A50A8D383D931C55F639CF906700D7BCA63D9AC4D043664D30EB52A07EB287', 'mio_mcp_1tjJIDAB', 'edit', 'ejucet34b4', 1798532136, 0, 0);
INSERT INTO mcp_keys VALUES('76E4T25PTYLCLANFFQPCYQQUKA', 'publish', X'9F85382B549F73C1C22BB46F6CE1A6A3EE606C4361EE0D66D3AB0EC002D1C189', 'mio_mcp_VaFXAMff', 'publish', NULL, 1798532136, 0, 0);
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
INSERT INTO sessions VALUES('a9gIpRDj3zKLCNqAkBjBMIRF3xEN6c-5r-8BAexVH7k', X'257F030102FF800001020108446561646C696E6501FF8200010656616C75657301FF8400000010FF810501010454696D6501FF8200000027FF83040101176D61705B737472696E675D696E74657266616365207B7D01FF8400010C01100000FFD1FF80010F01000000102830100000000000FFFF01060A67656E65726174696F6E05696E7436340402000202696406737472696E670C1C001A554737564A5847364B59584D46493532444C4A364356544F424109757365724167656E7406737472696E670C1D001B636F6E6E6563742D676F2F322E322E302028676F312E32372E3529076372656174656405696E743634040600FCD666D8500A6C61737441637469766505696E743634040600FCD666D850076E6574776F726B06737472696E670C0E000C3132372E302E302E312F333200', 2524593.5);
INSERT INTO sources VALUES('plfsftdfse', 1, '{"name":"机场","kind":"subscription","url":"http://airport.example/sub","header":{"Authorization":["Bearer secret"]},"interval":7200,"filter":"HK|US","excludeFilter":"过期","excludeType":"http|socks5","rename":[{"pattern":"^(\\w+) 0*(\\d+)$","target":"$1 $2"}],"flag":"add","prefix":"机场 ","suffix":" 专线","set":{"tfo":false,"udp":true}}', 1798532136, 1798532136);
INSERT INTO sources VALUES('an4uh4f3vn', 1, '{"name":"自建节点","kind":"nodes","nodes":"# 家里的路由器\n- {name: 回家, type: socks5, server: home.example.net, port: 1080, username: me, password: \"1234\"}\n- name: 落地\n  type: trojan\n  server: 192.0.2.4\n  port: 443\n  password: pw\n  dialer-proxy: 回家\n"}', 1798532136, 1798532136);
INSERT INTO sources VALUES('ek566zwrne', 1, '{"name":"打不开的机场","kind":"subscription","url":"http://127.0.0.1:9/sub","proxy":"socks5://127.0.0.1:9"}', 1798532136, 1798532136);
INSERT INTO sources VALUES('d46qjfjehn', 1, '{"name":"Agent 添加的机场","kind":"subscription","url":"http://airport.example/quiet","outside":true,"excludeFilter":"剩余|到期|过期|有效期|重置|官网|网址|网站|客服|频道|公告|TG群|电报群|交流群|[Ee]xpire|EXPIRE|[Tt]raffic|TRAFFIC"}', 1798532136, 1798532136);
INSERT INTO upstream VALUES('proxy plfsftdfse', 'b415ca3cc97e513b2b00c556d57b03713334771c6f68b500628e619105d3606a', 'upload=1; download=2; total=1073741824; expire=4102444800', 1798532136, 1798532136, 1798532136, '', '2ed0f7fbbb478c8b4598e384a772b0366ffd0d609f57c44524e57f39483e815d', X'70726F786965733A0A20202D207B6E616D653A20484B2030312C20747970653A2073732C207365727665723A20312E312E312E312C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A20202D207B6E616D653A2055532030312C20747970653A2073732C207365727665723A20322E322E322E322C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A');
INSERT INTO upstream VALUES('proxy ek566zwrne', '', '', 0, 0, 1798532136, '无法连接代理：连接被拒绝', '', NULL);
INSERT INTO upstream VALUES('rule 6ntbqup3zh', 'f2eea743753993ac5a559c7136c31827923b8651552e344f046365e11d7646ea', '', 1798532136, 1798532136, 1798532136, '', '8b0e0abab87bdbb69491a3379840351dd96157949a31b3fbaf6de62fb59fc4ce', X'2B2E6164732E6578616D706C650A747261636B65722E6578616D706C650A');
INSERT INTO upstream VALUES('proxy d46qjfjehn', '4def7f2da8b29dc006c25fb7ac9378da09eb1ccd0699e108c60655934e26b861', '', 1798532136, 1798532136, 1798532136, '', '2ed0f7fbbb478c8b4598e384a772b0366ffd0d609f57c44524e57f39483e815d', X'70726F786965733A0A20202D207B6E616D653A20484B2030312C20747970653A2073732C207365727665723A20312E312E312E312C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A20202D207B6E616D653A2055532030312C20747970653A2073732C207365727665723A20322E322E322E322C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A');
INSERT INTO upstream VALUES('rule cl55gxsuoh', 'c8136aee818225f8451d445f1df64637420a46ddd617df4721cdf6ee6e1f9da8', '', 1798532136, 1798532136, 1798532136, '', '8b0e0abab87bdbb69491a3379840351dd96157949a31b3fbaf6de62fb59fc4ce', X'2B2E6164732E6578616D706C650A747261636B65722E6578616D706C650A');
INSERT INTO upstream VALUES('geo mmdb', '232922f9c00666e2d83b473a86e110a858301f284241e7c05458655de0569265', '', 1798532136, 1798532136, 1798532136, '', '744df941aa9b8f456a01a359f9a011f93d79d4cc127db6601dc72c09ae04dfdb', X'ABCDEF4D61784D696E642E636F6D');
INSERT INTO upstream VALUES('geo geosite', '96cb9c28ec40b990792d9354bfc7da317126d9848bd4328f4e93d37535ee687d', '', 1798532136, 1798532136, 1798532136, '', '03484bda881156102de7a22b71d0c003664d5641f68feaa60e13973381f1a811', X'0A140A02434E120E0802120A6578616D706C652E636E0A2E0A064F50454E4149120E0802120A6F70656E61692E636F6D121408031210636861742E6578616D706C652E636F6D');
INSERT INTO upstream VALUES('geo geoip', '3c6448d75b0f6605918542aace37327936d3917c7ba1f43d8ee669b7514472b5', '', 1798532136, 1798532136, 1798532136, '', '39bec8f71be0952e52edb91fbc96d18b95567bfb5d46db98d51375f1a6634a31', X'0A0E0A02434E12080A04010001001018');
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
INSERT INTO visits VALUES(1, 'cwztfby6cr', 1798532136, '127.0.0.1', 'Go-http-client/1.1', 'config', '', 1, '');
INSERT INTO visits VALUES(2, 'cwztfby6cr', 1798532136, '127.0.0.1', 'Go-http-client/1.1', 'geo', 'geosite', 0, '');
INSERT INTO visits VALUES(3, 't3m3re32qy', 1798532136, '127.0.0.1', 'Go-http-client/1.1', 'config', '', 2, '');
INSERT INTO visits VALUES(4, 't3m3re32qy', 1798532136, '127.0.0.1', 'Go-http-client/1.1', 'geo', 'geosite', 0, '');
