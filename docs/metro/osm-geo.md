# Metro 地理包：离线 OSM 抽取、映射表与发布（B 线 M2）

`cmd/metro-osm-build` 与 `internal/metro/osmgeo` 实现 [规格 10.4](spec.md#104-地理地图与-odbl-边界) 的 B 线 M2：把 Metro 目录的运营线路与 OpenStreetMap 关系显式绑定，离线抽取成按城市分文件的地理包，供后续城市地图叠加真实线网与「已坐过」高亮（M3）。

本阶段只产出静态文件。它不修改 `apps/metro` 的渲染，不写 `mono_metro` 数据库，也不向任何桶上传。

## 合规边界

- **OSM 数据不进 metro 数据库**：PostgreSQL `metro` 库、`metro-catalog/1`、管理接口与 MCP 都不保存抽取的几何、站点坐标或站名。地理包是独立文件，只凭 `(city_slug, line_code)` 与目录在展示层关联。
- **ODbL 1.0**：映射表、几何与站点名都是 OpenStreetMap 数据库的衍生数据。每个包根目录都有 `NOTICE`，声明署名、许可、快照与再分发要求；`manifest.json` 的 `license` 段给出机器可读的同一组事实。
- **展示名称与颜色来自目录**：GeoJSON 只带 `line_code`、`line_codes` 等关联键。线路名称、编号、色值一律由前端按 Metro 目录提供，不采用 OSM 的 `name` 或 `colour`（全国 357 条有 `colour` 的线路中只有 132 条与目录色值同值）。
- **仓库里没有私有地址**：代码、映射表、测试与文档都不含私有域名、桶名、凭据或本机路径。示例主机只用保留名。

## 映射表

`internal/metro/osmgeo/bindings.json`（格式 `metro-osm-bindings/1`）是仓库内版本化维护的绑定表：48 城、358 条运营线，357 条带 `wikidata` 防漂移锚点，只有长春 8 号线（`changchun-8`）上游关系没有 `wikidata`，表里如实记为 `null`。

每条线路的字段：

| 字段 | 含义 |
| --- | --- |
| `code` / `name` / `stations` | 目录的线路键、名称与站数（用于交叉校验与站数告警） |
| `mode` | 五种制式之一：`subway`、`light_rail`、`monorail`、`tram`、`train`。目录不记录制式，所以由本表记录 |
| `master_ids` | `route_master` 关系；其子 `route` 关系由抽取器从 PBF 现读，主线增加支线不需要改表 |
| `route_ids` | 逐条绑定的 `route` 关系。用于主关系含多个运营交路、主线与支线必须分开画，或上游没有 `route_master` 的线路 |
| `expected_route_ids` | 复核时实际解析到的 `route` 关系。**不是输入**：用哪些关系由 PBF 决定。与实际不一致只告警，提示需要复核 |
| `wikidata` | 锚点。绑定的关系上 `wikidata` 不同即判为漂移，构建立即失败 |
| `status` / `note` | 该条绑定的复核结论与特例说明（贯通运行重叠、跨城共享、分段、站数待复核等） |

`master_ids` 与 `route_ids` 都按数值升序、唯一；城市按 `slug`、线路按 `code` 排序，因此表可直接 diff。加载时拒绝未知字段、未知制式、重复线路、没有绑定任何关系的线路——一个被悄悄丢掉字段的表会绑定错误的几何，所以不做任何默认值。

### 需要逐条绑定的线路

全国 358 条中有 19 条使用 `route_ids`，原因分三类：

- **上游没有 `route_master`**：上海 1 号线（`sh-1`，`R6800211` 是空壳）、上海 16 号线普通车（`sh-16`）、长沙磁浮 S2、成都 19 号线、宁波 6 号线一期、绍兴城际 S1、济南 6 号线东段等。
- **主关系含多个交路**：上海 16 号线的大站车与直达车、上海 1 号线的小交路、大连 3 号线主/支、天津 4 号线南北段、广州 14 号线主/支、北京 4 号线本线（不含大兴线贯通段）。
- **只能取区间**：绍兴城际 S1 从 `M11958247` 取杭州南—绍兴—上虞核心区间，避免拉入全线 30 条跨宁波国铁班次。

### 增量维护

1. 在 OSM 上找到变化的关系：新线看 `route_master`，改线看子 `route`。
2. 只改受影响的条目。`master_ids` 覆盖的子关系变化不需要改表；`route_ids` 逐条绑定，增删交路必须改表。
3. 关系换了 `wikidata`（被复用或重画）时，先确认它还是同一条线路，再更新锚点。
4. 跑一次 `go test ./internal/metro/osmgeo` —— `TestBindingTableIsCurrent` 会核对 48 城、358 条、357 条锚点与五种制式的分布。
5. 用新快照重跑抽取，把 `report.json` 里新增的 `station_count_differs`、`route_set_changed` 与 `wikidata_missing` 复核一遍。

## 抽取规则

`osmgeo.Build` 只做离线计算：没有网络、服务、数据库、时钟与环境变量。构建时间由调用方用 `-built-at` 显式给出。

1. **多个 PBF 合并去重**：所有 `*.osm.pbf` 当作一条流读。省界会把上海 11 号线花桥段（江苏）、南京 S4/S2、北京 22 号线燕郊段（河北）等切到另一个文件里，只给一个省的文件会画出半条线。同一关系/道路/节点出现在多个文件时取成员或节点更多的那份，形状不一致时告警而不是静默选择。同一次构建的所有文件必须来自同一个 `replication_timestamp`，否则失败——一个包只能是一个快照。
2. **孤立 `route` 绑定**：`route_ids` 直接指向 `route` 关系，不需要 `route_master`。
3. **残留生命周期标签**：被显式绑定的关系若同时有 `route=*` 与 `construction:route=*`（广州 12 号线、成都 S3 等）仍绘制，并输出 `construction_route_kept` 告警；只有 `construction:route` 或 `proposed:route` 而没有 `route` 的关系不绘制，输出 `construction_route_skipped` / `proposed_route_skipped` 并记入报告的 `skipped_routes`。
4. **五种制式**：`subway`、`light_rail`、`monorail`、`tram`、`train` 绘制；其他 `route` 值跳过并告警。绑定关系实际制式与表里 `mode` 不同时告警。
5. **站点**：优先取 `stop` 角色（含 `stop_entry_only` / `stop_exit_only`），只有该线路没有任何可用 `stop` 时才回退到 `platform`。名称为空或是纯月台编号（`1`、`12`、`A`、`B2`）的成员不成为站点，并输出告警——港铁的平台成员就是这样命名的，不剔除会让香港站点从 100 座膨胀到 200 座。同名且相距 150 m 以内的站点合并为一座，`line_codes` 列出所有经过的线路。
6. **几何**：每条道路先按 10 m Douglas-Peucker 抽稀，再保留 5 位小数（约 1.1 m）。端点始终保留，相邻道路因此仍然相接。

## 输出契约

CLI 写出一个自包含目录，可直接用 `rclone`、`aws s3 sync` 或任意 S3 工具同步：

```
<output>/
  manifest.json
  NOTICE
  report.json
  <snapshot-id>/
    <city_slug>.geojson     # 每城一个
```

- **`manifest.json`**：`format` + `schema_version`、`built_at`、`snapshot`（内容哈希目录、输入文件、`replication_timestamp`、写入工具）、`source`、`license`、`bindings`（格式、复核日期、SHA-256、城市/线路/锚点计数）、`files`（NOTICE 与报告的路径、类型、SHA-256、字节数；城市文件路径模板、内容类型、编码与缓存建议）、`cities`（逐城路径、SHA-256、字节数、线路数、`line_codes`、站点数、要素数、bbox、中心点）、`totals`。
- **`NOTICE`**：ODbL 1.0 署名与来源快照说明。由构建自身的事实生成，因此不会与 manifest 描述不同的快照。
- **`report.json`**：逐线记录解析到的 `route` 数、几何段数、抽取站点数、`stop` 成员数、目录站数、bbox、绑定状态与被跳过的关系，以及全部诊断。
- **分城路径带内容哈希**：`<snapshot-id>` 是全部城市文件摘要的前 16 位十六进制，几何变化必然换目录。发布新快照不会覆盖 CDN 仍在提供的旧文件。

### 内容类型与压缩

| 文件 | `Content-Type` | 建议缓存 |
| --- | --- | --- |
| `manifest.json` | `application/json` | `public, max-age=300, must-revalidate` |
| `<snapshot>/<city>.geojson` | `application/geo+json` | `public, max-age=31536000, immutable` |
| `NOTICE` | `text/plain; charset=utf-8` | `public, max-age=86400` |
| `report.json` | `application/json` | 同 manifest |

文件本身以未压缩形式存放，任何工具都能直接读。上线时建议在边缘 gzip，并同时返回 `Vary: Accept-Encoding`（否则缓存可能把 gzip 响应交给没有请求它的客户端）和基于文件 SHA-256 的强 `ETag`。48 城 10 m 简化后原始合计约 2.67 MB，gzip 后约 0.54 MB。桶若无法协商压缩，直接按未压缩发布也能工作，只是体积约 5 倍。

## 前端读取（M3）

`apps/metro` 的城市地图按 `VITE_METRO_GEOJSON_BASE_URL`（地理包根地址）读取本包，纯逻辑在 `packages/map-core`：

- `geo-package.ts`：根地址校验（`parseGeoBaseUrl`，与样式地址同等级）、包内路径解析（`geoPackageUrl`，拒绝越出包目录的相对路径与绝对 URL）、`manifest.json` 与分城 GeoJSON 的解析（`parseGeoManifest` / `parseGeoCity`，格式或版本不符即拒绝）、绘制分层（`planLinePaint` / `lineStyle`，未知 → 被筛选隐藏 → 未坐过 → 筛选保留 → 已坐过）、`bbox` 回退（`fitExtent`）。
- `geo-fetch.ts`：读取 manifest 与分城文件，**每次 `fetch` 都显式 `credentials: "omit"` 并带 `referrerPolicy: "no-referrer"`**；单文件超时 12 秒；404/410 归为“不存在”，其余 HTTP 失败归为“不可用”，abort 归为“超时”，网络错误归为“网络不通”，不是 JSON 或格式不符归为“无法解析”。`cachedGeoManifest` / `cachedGeoCity` 按页面缓存，失败的读不缓存（重试会重新请求）。
- 组件层：`apps/metro/src/components/map/useGeoOverlay.ts` 负责读取与状态，`geo-layers.ts` 负责把解析结果画成 MapLibre 图层（五个线路分层，其中可能全强度显示的三层各自垫一层白色描边 + 站点 + 站名 + 悬停/选中光晕 + 透明的点击命中层），`CityMap.tsx` 负责与页面联动。
- 署名与说明：线网画出时单独一行“© OpenStreetMap contributors · ODbL 1.0”（取 `manifest.json` 的 `license.attribution_text`，链接到本包的 `NOTICE`），与底图署名分列；地图下方说明同时改为分别注明几何与目录/乘坐记录的来源。

完整规则与验收场景见 [功能描述](features.md#地理线网叠加)。

## 运行

```sh
# 1. 取同一快照的省级 PBF（示例用保留主机名）
#    生产必须覆盖线路经过的所有省份，跨省线路只在合并后完整。
mkdir -p ~/data/osm/2026-12-30
# 2. 从管理接口导出一份 metro-catalog/1（ExportCatalog）
# 3. 构建
go run ./cmd/metro-osm-build \
  -catalog ~/data/metro-catalog.json \
  -built-at 2026-12-31T09:00:00Z \
  -output ~/data/metro-osm-geo/2026-12-31 \
  ~/data/osm/2026-12-30/*.osm.pbf \
  > ~/data/metro-osm-geo/2026-12-31-report.json
```

`-built-at` 必填且必须是 UTC 的 RFC 3339；`-bindings` 默认读仓库内的映射表。标准输出是构建报告 JSON，标准错误逐行输出诊断。退出码：`0` 成功，`2` 参数或输入错误，`1` 抽取不完整（绑定的关系缺失、锚点漂移、线路没有几何）——此时输出目录完全不会写出。

相同输入与相同 `-built-at` 重复构建到不同目录，文件逐字节相同，可以比对两次发布。

## 发布到任意 S3 兼容桶 + CDN

CLI 不含桶名、域名或凭据，发布完全交给外部工具。一次完整发布：

1. 构建到本地目录，确认退出码为 `0`。
2. 同步到桶。城市文件是不可变的，用不覆盖的同步即可；manifest 与 NOTICE 是可变的小文件。
3. 给对象设置上表的 `Content-Type`（多数工具按扩展名猜，`.geojson` 常被猜成 `application/octet-stream`，浏览器就不会解析）。
4. 让 CDN 按上表缓存；城市文件路径已含内容哈希，可以长期缓存。
5. 前端读 `manifest.json`，按 `cities[].path` 取对应城市的文件；切换快照只改 manifest 指向的目录。
6. 回滚就是把桶里的 `manifest.json` 换回上一版——旧快照的目录还在，因为路径从没被覆盖。

```sh
# 任意 S3 兼容工具，示例桶名是保留名
rclone sync ~/data/metro-osm-geo/2026-12-31 remote:metro-osm-geo/2026-12-31 \
  --header-upload "Cache-Control: public, max-age=31536000, immutable"
```

## 验证

```sh
go test ./internal/metro/osmgeo/          # 抽取、校验、映射表与打包
go test ./internal/platform/moduleboundary/  # metro 业务树不 import 其他业务
go vet ./...
```

单元测试用测试内生成的最小 `.osm.pbf` 覆盖：孤立 `route` 绑定、`route` + `construction:route` 双标签放行、`proposed:route` 跳过、五种制式、其他制式拒绝、`stop` 优先与 `platform` 回退、纯数字月台过滤、多 PBF 跨省合并（含只给一个省时的不完整对照）、同名站合并与多线共享、`wikidata` 漂移、快照不一致、缺失关系、10 m 简化与 5 位小数、`manifest.json` / `NOTICE` / `report.json` 生成、内容哈希换目录、重复构建逐字节一致。

2026-12-31 用 29 份 Geofabrik 中国省级 PBF（1.6 GB，`replication_timestamp` 2026-12-30T21:21:26Z）实测：单次构建约 31 秒（约 4 个 CPU 核并行解码），48 城 358 线、7,125 座去重站点，城市文件原始合计 2.67 MB、gzip 后 0.54 MB；单城最大北京 190 KB，最小台州 5.5 KB。构建 0 错误，40 条线因 OSM 站点数与目录不同而告警，5 条保留残留 `construction:route`，1 条含被跳过的规划子关系。

## 已知限制

- **站数差异是真实的**：目录按运营口径记站，OSM 常含贯通运行或全线关系（北京 1 号线 35 vs 22、苏州 11 号线 64 vs 28、武汉 12 号线 37 vs 23）。抽取器如实输出 OSM 的站，并逐条告警；前端只画几何与站名，线路的站数、里程、起终点仍以目录为准，两套口径不合并。
- **贯通运行重叠**：北京 1 号线与八通线、深圳 2/8 号线、苏州 3/11 号线在 OSM 中是同一条贯通关系，两条目录线路会画出重叠段。抽取器不裁剪；M3 在渲染层按“未知 → 被筛选隐藏 → 未坐过 → 筛选保留 → 已坐过”分层叠放，已坐过的那条始终在最上层，因此重叠段不会被另一条盖住，但两条线在几何上仍然重合。
- **未做几何差集**：抽取器不裁剪重叠段，也不合并分段线路（广州 12 号线与 12-2、济南 6 号线东西段仍是两条记录）。
- **站点没有换乘站归并**：同名 150 m 内合并，不同名但实为同一换乘站的（如「XX 火车站」与「XX 站」）不合并。
- **不做增量抽取**：每次都全量重读 PBF。省级 PBF 全量约 31 秒，暂时不需要增量。
- **前端只读一次**：地图在页面内缓存 manifest 与已读城市，刷新页面才重新读 manifest；发布新快照后，已打开的页面要刷新才能看到新线网（换目录不覆盖旧文件，所以这期间旧快照仍然可用）。
