PRAGMA user_version = 4;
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
  access INTEGER NOT NULL CHECK (access BETWEEN 1 AND 4),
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
INSERT INTO admin VALUES(1, '$argon2id$v=19$m=65536,t=3,p=2$sD3dQIdUlxEM/RiKAKC0ow$FmqmfsXBgMVRESbVsd1uibYma8hvSpT0S6v1EYwVhu0', 1);
INSERT INTO devices VALUES('cd4ozda76l', 'dyktex2zow', '手机', 'QV3PEHAVXJWAHZHBJREPOI5C4A', 1798532185, 1798532185, 1);
INSERT INTO devices VALUES('llfm7rva6c', 'vrqzmnkhcy', '电脑', 'F6ASGME2T7ADG4IC2KGYFZGQPW', 1798532185, 1798532185, 1);
INSERT INTO geo VALUES('geosite', 'http://airport.example/geosite.dat');
INSERT INTO geo VALUES('geoip', 'http://airport.example/geoip.dat');
INSERT INTO geo VALUES('mmdb', 'http://airport.example/mmdb.dat');
INSERT INTO geo VALUES('asn', 'http://airport.example/asn.dat');
INSERT INTO mcp_keys VALUES('S7EHKLDNH7TEAAPHRUH6BFWYNN', 'read', X'51A1EFEA2710F632DA78EF3C9D9C38F4BC2EFBEE88650CFF948A87912DE8E081', 'mio_mcp_MbgOMeQn', 2, 'dyktex2zow', 1798532185, 0, 0);
INSERT INTO mcp_keys VALUES('GRDGLEVEJDTIPDJVX5QITPU7PQ', 'edit', X'44019197F02BFE6266601243D05EDD709A4431B2D1B7409ACBF66471F4332F2B', 'mio_mcp_jdWF67Z0', 3, 'dyktex2zow', 1798532185, 0, 0);
INSERT INTO mcp_keys VALUES('LZH6MINHWUVF3FTO635ML5WTKV', 'publish', X'DAFDE9546B7E03D7677A1D656D28B26B98EB77D097A872967D0867299A368DE3', 'mio_mcp_yMXfrhzH', 4, NULL, 1798532185, 0, 0);
INSERT INTO mcp_keys VALUES('YGBALN42Y5PMMOVRSM45JG73NP', 'inspect', X'586D5158A65192B3235FEB92357FA8372B86CCC2952FA3FAD0B8003EB10E6D65', 'mio_mcp_hOD-tJ58', 1, 'dyktex2zow', 1798532185, 0, 0);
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
INSERT INTO sessions VALUES('7ybrh20B-oFOla4Uwgt3Jic9v6ncw5rOxwYiOdki3kI', X'257F030102FF800001020108446561646C696E6501FF8200010656616C75657301FF8400000010FF810501010454696D6501FF8200000027FF83040101176D61705B737472696E675D696E74657266616365207B7D01FF8400010C01100000FFD1FF80010F01000000102830100000000000FFFF01060A67656E65726174696F6E05696E7436340402000202696406737472696E670C1C001A51464D56495A4C585255353533563458364F554D534647564E4E09757365724167656E7406737472696E670C1D001B636F6E6E6563742D676F2F322E322E302028676F312E32372E3529076372656174656405696E743634040600FCD666D8B20A6C61737441637469766505696E743634040600FCD666D8B2076E6574776F726B06737472696E670C0E000C3132372E302E302E312F333200', 2524593.5);
INSERT INTO sources VALUES('v6pa3i3fur', 1, '{"name":"机场","kind":"subscription","url":"http://airport.example/sub","header":{"Authorization":["Bearer secret"]},"interval":7200,"filter":"HK|US","excludeFilter":"过期","excludeType":"http|socks5","rename":[{"pattern":"^(\\w+) 0*(\\d+)$","target":"$1 $2"}],"flag":"add","prefix":"机场 ","suffix":" 专线","set":{"tfo":false,"udp":true}}', 1798532185, 1798532185);
INSERT INTO sources VALUES('xyxkxu6jwb', 1, '{"name":"自建节点","kind":"nodes","nodes":"# 家里的路由器\n- {name: 回家, type: socks5, server: home.example.net, port: 1080, username: me, password: \"1234\"}\n- name: 落地\n  type: trojan\n  server: 192.0.2.4\n  port: 443\n  password: pw\n  dialer-proxy: 回家\n"}', 1798532185, 1798532185);
INSERT INTO sources VALUES('onn2llz3n6', 1, '{"name":"打不开的机场","kind":"subscription","url":"http://127.0.0.1:9/sub","proxy":"socks5://127.0.0.1:9"}', 1798532185, 1798532185);
INSERT INTO sources VALUES('woa2ttebqn', 1, '{"name":"Agent 添加的机场","kind":"subscription","url":"http://airport.example/quiet"}', 1798532185, 1798532185);
INSERT INTO upstream VALUES('proxy v6pa3i3fur', 'b415ca3cc97e513b2b00c556d57b03713334771c6f68b500628e619105d3606a', 'upload=1; download=2; total=1073741824; expire=4102444800', 1798532185, 1798532185, 1798532185, '', '2ed0f7fbbb478c8b4598e384a772b0366ffd0d609f57c44524e57f39483e815d', X'70726F786965733A0A20202D207B6E616D653A20484B2030312C20747970653A2073732C207365727665723A20312E312E312E312C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A20202D207B6E616D653A2055532030312C20747970653A2073732C207365727665723A20322E322E322E322C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A');
INSERT INTO upstream VALUES('proxy onn2llz3n6', '', '', 0, 0, 1798532185, '无法连接代理：连接被拒绝', '', NULL);
INSERT INTO upstream VALUES('rule 7xnwv4fdok', 'f2eea743753993ac5a559c7136c31827923b8651552e344f046365e11d7646ea', '', 1798532185, 1798532185, 1798532185, '', '8b0e0abab87bdbb69491a3379840351dd96157949a31b3fbaf6de62fb59fc4ce', X'2B2E6164732E6578616D706C650A747261636B65722E6578616D706C650A');
INSERT INTO upstream VALUES('proxy woa2ttebqn', '1b95480c258355540dc496c344828d6c5378ded65565472dd13a936f828d23ee', '', 1798532185, 1798532185, 1798532185, '', '2ed0f7fbbb478c8b4598e384a772b0366ffd0d609f57c44524e57f39483e815d', X'70726F786965733A0A20202D207B6E616D653A20484B2030312C20747970653A2073732C207365727665723A20312E312E312E312C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A20202D207B6E616D653A2055532030312C20747970653A2073732C207365727665723A20322E322E322E322C20706F72743A20383338382C206369706865723A206165732D3132382D67636D2C2070617373776F72643A20787D0A');
INSERT INTO upstream VALUES('rule vxgz24c4id', 'f2eea743753993ac5a559c7136c31827923b8651552e344f046365e11d7646ea', '', 1798532185, 1798532185, 1798532185, '', '8b0e0abab87bdbb69491a3379840351dd96157949a31b3fbaf6de62fb59fc4ce', X'2B2E6164732E6578616D706C650A747261636B65722E6578616D706C650A');
INSERT INTO upstream VALUES('geo mmdb', '232922f9c00666e2d83b473a86e110a858301f284241e7c05458655de0569265', '', 1798532185, 1798532185, 1798532185, '', '744df941aa9b8f456a01a359f9a011f93d79d4cc127db6601dc72c09ae04dfdb', X'ABCDEF4D61784D696E642E636F6D');
INSERT INTO upstream VALUES('geo geosite', '96cb9c28ec40b990792d9354bfc7da317126d9848bd4328f4e93d37535ee687d', '', 1798532185, 1798532185, 1798532185, '', '03484bda881156102de7a22b71d0c003664d5641f68feaa60e13973381f1a811', X'0A140A02434E120E0802120A6578616D706C652E636E0A2E0A064F50454E4149120E0802120A6F70656E61692E636F6D121408031210636861742E6578616D706C652E636F6D');
INSERT INTO upstream VALUES('geo geoip', '3c6448d75b0f6605918542aace37327936d3917c7ba1f43d8ee669b7514472b5', '', 1798532185, 1798532185, 1798532185, '', '39bec8f71be0952e52edb91fbc96d18b95567bfb5d46db98d51375f1a6634a31', X'0A0E0A02434E12080A04010001001018');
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
INSERT INTO visits VALUES(1, 'cd4ozda76l', 1798532185, '127.0.0.1', 'Go-http-client/1.1', 'config', '', 1, '');
INSERT INTO visits VALUES(2, 'cd4ozda76l', 1798532185, '127.0.0.1', 'Go-http-client/1.1', 'geo', 'geosite', 0, '');
INSERT INTO visits VALUES(3, 'llfm7rva6c', 1798532185, '127.0.0.1', 'Go-http-client/1.1', 'config', '', 2, '');
INSERT INTO visits VALUES(4, 'llfm7rva6c', 1798532185, '127.0.0.1', 'Go-http-client/1.1', 'geo', 'geosite', 0, '');
