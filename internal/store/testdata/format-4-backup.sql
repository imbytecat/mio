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
INSERT INTO "devices" VALUES('gmppzjh6lw','odoy2xw6lq','手机','IJMT72S7IHXH5YBRPIZNVRJLJR',1798453864,1798453864,1);
INSERT INTO "devices" VALUES('ytvbu3fpoq','z3mfk3laft','电脑','64K4CY44T4TC3M2BSBTFG7VK4L',1798453864,0,0);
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
INSERT INTO "profiles" VALUES('odoy2xw6lq','家里',1,'# 注释
mixed-port: 7891
proxy-providers:
  cloud: {type: http, url: "mio://sources/b4t35jdlei"}
  home: {type: http, url: "mio://sources/ucdl2tq5nu"}
proxy-groups:
  - {name: 节点选择, type: select, include-all: true}
rule-providers:
  ads: {type: http, url: "mio://rulesets/hvudwnnm7a"}
rules:
  - RULE-SET,ads,REJECT
  - MATCH,节点选择
',2,1,'',1798453864,1798453864);
INSERT INTO "profiles" VALUES('z3mfk3laft','公司',2,'# 注释
mixed-port: 7891
proxy-providers:
  cloud: {type: http, url: "mio://sources/b4t35jdlei"}
  home: {type: http, url: "mio://sources/ucdl2tq5nu"}
proxy-groups:
  - {name: 节点选择, type: select, include-all: true}
rule-providers:
  ads: {type: http, url: "mio://rulesets/hvudwnnm7a"}
rules:
  - RULE-SET,ads,REJECT
  - MATCH,节点选择
',1,1,'b4t35jdlei',1798453864,1798453864);
CREATE TABLE rulesets(
  id TEXT PRIMARY KEY,
  rev INTEGER NOT NULL DEFAULT 1,
  spec TEXT NOT NULL,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
INSERT INTO "rulesets" VALUES('hvudwnnm7a',1,'{"name":"去广告","kind":"manual","note":"自己写的","text":"+.ads.example"}',1798453864,1798453864);
CREATE TABLE sources(
  id TEXT PRIMARY KEY,
  rev INTEGER NOT NULL DEFAULT 1,
  spec TEXT NOT NULL,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
INSERT INTO "sources" VALUES('b4t35jdlei',1,'{"name":"Example Cloud","kind":"subscription","url":"http://127.0.0.1:18990/sub","header":{"X-Token":["example"]},"excludeFilter":"台湾","set":{"udp":true}}',1798453864,1798453864);
INSERT INTO "sources" VALUES('ucdl2tq5nu',1,'{"name":"家里的节点","kind":"nodes","nodes":"- {name: 回家, type: socks5, server: home.example.net, port: 1080}\n"}',1798453864,1798453864);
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
INSERT INTO "versions" VALUES('odoy2xw6lq',1,'第一版',1798453864,'27c2d83fd48ecfa915fa480310810883200a28e510270299e7e5ed272368c7d6','# 注释
mixed-port: 7890
proxy-providers:
  cloud: {type: http, url: "mio://sources/b4t35jdlei"}
  home: {type: http, url: "mio://sources/ucdl2tq5nu"}
proxy-groups:
  - {name: 节点选择, type: select, include-all: true}
rule-providers:
  ads: {type: http, url: "mio://rulesets/hvudwnnm7a"}
rules:
  - RULE-SET,ads,REJECT
  - MATCH,节点选择
');
INSERT INTO "versions" VALUES('z3mfk3laft',1,'',1798453864,'da528b9ce8772eebda5828c6a39483dc2f234cb1b341fbe6a8ac988ae16c0462','# 注释
mixed-port: 7891
proxy-providers:
  cloud: {type: http, url: "mio://sources/b4t35jdlei"}
  home: {type: http, url: "mio://sources/ucdl2tq5nu"}
proxy-groups:
  - {name: 节点选择, type: select, include-all: true}
rule-providers:
  ads: {type: http, url: "mio://rulesets/hvudwnnm7a"}
rules:
  - RULE-SET,ads,REJECT
  - MATCH,节点选择
');
CREATE UNIQUE INDEX sources_name ON sources(spec ->> 'name');
CREATE UNIQUE INDEX rulesets_name ON rulesets(spec ->> 'name');
