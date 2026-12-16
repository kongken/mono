# Oz 地图搜索目录（apps/maps）

地图的[城市与机场搜索](features.md)只查**随页面分发的离线目录**：没有在线接口，不请求 Tachyon、Flight 或 BFF，不依赖底图图层，部署时和浏览器里都不会拉取数据。目录刻意很小，只覆盖常用城市和主要机场，**不是全球地址搜索**。

## 当前范围

- 152 个城市：中国大陆省会和主要城市、香港、澳门、台湾主要城市，东亚、东南亚、南亚、中东、欧洲、北美、南美、非洲、大洋洲的常用城市。
- 145 个机场：上述城市的主要民用机场（有定期航班），含北京、上海、成都、台北、东京、大阪、首尔、曼谷、伦敦、巴黎、纽约、华盛顿等多机场城市的各个机场。
- 同名处理：伦敦（英国、加拿大）、伯明翰（英国、美国）、圣地亚哥（智利的 Santiago、美国的 San Diego）在结果里用国家和地区区分。
- 机场目录只表示机场在哪里，**不表示有航线**；也不是 Flight 服务的机场目录（[试点机场目录](../flight/airport-catalog.md)的 20 个机场、时区映射都与此无关，两者互不依赖）。

具体名单在 `apps/maps/data/places.seed.json`；生成结果是 `apps/maps/src/data/places.generated.ts`（约 58 KB，gzip 约 15 KB，随主包加载）。

## 来源与许可

| 数据 | 来源 | 许可 | 用到的字段 |
| --- | --- | --- | --- |
| 机场 | [OurAirports](https://ourairports.com/data/) `airports.csv`（与 Flight 导入同一上游，仓库流程见[机场目录导入](../flight/airport-catalog.md)，但这里不复用 Flight 的 Go 代码或 JSON，因为需要 ICAO、英文名、所属城市） | Public Domain | `iata_code`、`icao_code`、`name`、`latitude_deg`、`longitude_deg`、`iso_country`、`municipality`；只取 `type` 不是 `closed`/`heliport` 且 `scheduled_service=yes` 的行 |
| 城市 | [GeoNames](https://www.geonames.org/) `cities15000`（人口 15000 以上） | CC BY 4.0，**必须署名**：页面左下角署名栏写明“城市坐标：GeoNames (CC BY 4.0)” | `geonameid`、`name`、`latitude`、`longitude`、`country code`、`admin1 code`、`population`（只用来在同名候选里挑人口最多的一条） |
| 中文名、别名、排序、同名说明 | 人工策划，写在 `places.seed.json` | 本仓库 | 简体中文名；繁体、旧称、缩写等别名；国家以外的区分文字（如“安大略省”）；列表顺序即同等匹配的顺序 |

英文名、坐标、ICAO 都取自上游，不手写；坐标保留 4 位小数（约 11 米）。GeoNames 的城市坐标是聚居地中心点，不是行政边界。

当前快照（`CATALOG_INFO`，由生成脚本写入）：

| 数据 | 快照日期 | 取得日期 | SHA-256 |
| --- | --- | --- | --- |
| OurAirports `airports.csv` | 2026-12-13（取自该文件的 HTTP `Last-Modified`） | 2026-12-14 | `64efa8612eb5b762d6e51554ed81c185be28513ece439704f20fc7a14e2feb9a` |
| GeoNames `cities15000.txt` | 2026-12-13（取自压缩包的 HTTP `Last-Modified`） | 2026-12-14 | `58a61acae140fa8b2dae3dc65465a782888a274be7f007d7ca348b91219924e9` |

上游每天更新，换了快照就会得到不同的摘要和可能不同的坐标，请同时更新两个日期。

## 更新方式（离线、手动）

1. 下载 `airports.csv`（`https://davidmegginson.github.io/ourairports-data/airports.csv`）和 `cities15000.zip`（`https://download.geonames.org/export/dump/cities15000.zip`，解压出 `cities15000.txt`），都保存在仓库之外。
2. 需要增减地点时先改 `apps/maps/data/places.seed.json`：城市写 GeoNames 的 `name`/`asciiname` 和 `country`（同名时加 `admin1`），机场写 IATA 码；都要给简体中文名。
3. 运行：

```sh
node apps/maps/scripts/build-places.mjs \
  --airports ~/data/airports.csv --airports-snapshot 2026-12-13 \
  --cities ~/data/cities15000.txt --cities-snapshot 2026-12-13 \
  --retrieved 2026-12-14
```

脚本只读本地文件，不联网、不读时钟，同样的输入和参数得到逐字节相同的输出。城市找不到、机场没有恰好一条开放记录（关闭的机场与现役机场共用代码时会被排除，仍不唯一则失败）、没有定期航班或坐标非法时，整体失败并列出全部问题，不写出文件。机场的所属城市名取同名中文的城市的英文名；两个城市同名（伦敦、圣地亚哥）时保留机场自己的 `municipality`。

4. 运行 `npm run test:maps`；`placeSearch.test.ts` 会检查目录一致性（唯一 ID、IATA 唯一、坐标范围、许可与摘要、规模上限），并断言常用查询的结果。

## 匹配规则

实现是 `apps/maps/src/lib/placeSearch.ts`（纯字符串匹配，查询不会当作正则）：

- 归一化：Unicode 兼容分解、去重音、小写、去撇号、分隔符（空格、`-`、`_`、`.`、`/`、`·`、括号）折成空格，比较时忽略空格。
- 分数：IATA 三字码精确 > ICAO 四字码精确 > 名称/别名精确 > 前缀 > 词首 > 子串（英文至少 3 个字符，中文至少 2 个字）。机场所属城市的名称只按整名或前缀匹配，权重 0.6，所以城市排在它自己的机场前面。
- 多个词（`shanghai airport`）要求每个词都出现在该地点的名称里；中文“某某机场”按“某某”加“机场”两个词理解。
- 同分时城市在机场之前，再按目录顺序。
- 输入单个英文字母、空白或没有匹配时返回空结果，不猜测、不退化成别的服务。

## 局限

- 只有目录里的地点；目录外的城市、县区、街道、门牌、酒店、景点都搜不到，界面会明说。
- 中文名由人工整理，可能与某些写法不一致；繁体名只给了常见几个别名，没有做简繁自动转换。
- 目录不会随上游自动更新；机场新开、关闭或更名后需要按上节手动更新。
- GeoNames 的“城市”是聚居地，行政区划与城市中心点可能与其他地图不同。
