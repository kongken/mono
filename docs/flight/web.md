# 机场查询 Web（apps/flight）

`apps/flight`（包名 `@kongken/flight`）是 flight 业务的独立前端，需求见 [kongken/mono#141](https://github.com/kongken/mono/issues/141)：不登录，按机场代码、名称或服务城市查找，打开机场详情（位置、已核对时区与当地时间、来源和日期、官方出港板入口）；同一页面顶部的“机场 / 航司”切换进入只读的航司查询样本（[#135](https://github.com/kongken/mono/issues/135)）：按 IATA/ICAO 代码或名称查找，打开航司详情。

**当前状态：已接 BFF 的匿名机场查询（[#140](https://github.com/kongken/mono/issues/140) 已合入），没有部署。** 页面用 `@kongken/api-client` 生成的 `bff.flight.v1.AirportService` 客户端调用配置的 BFF 绝对地址；仓库里没有线上配置，也没有启用任何部署：`flight-web` 镜像只是用保留示例地址构建的构建检查，不是可部署产物。合成数据只存在于测试构建。

## 当前已实现

- Vite + React 应用，只复用 `@kongken/ui`、`@kongken/api-client` 与（可选地图用的）`@kongken/map-core`，不 import 其他 `apps/*`，不依赖账号、OzID 或 `@kongken/account`；没有登录入口、令牌，也不直连 flight。
- 搜索与路由（状态都在查询串，静态托管不需要重写规则）：`/` 浏览试点机场；`/?q=…` 搜索；`/?airport=HKG` 机场详情。
  - 去首尾空白并折叠空白；超过 100 个字符本地拒绝，不发请求；地址里格式不对的代码也不发请求。
  - 3 个字母按 IATA、3 到 4 位字母或数字按 ICAO，走 `GetAirport`（大小写不敏感）。目录收录则直接进详情，并把地址改写为 IATA 码，**HKG 与 VHHH 落在同一详情**；`NOT_FOUND` 时再按名称/城市 `ListAirports`（“Sing”之类的片段也能搜到）。其余输入直接 `ListAirports`。空输入列出试点机场。
  - 名称与城市搜索是英文子串匹配，沿用服务的稳定排序、结果上限和 `total_matches` / `truncated`（被截断时显示“共 N 个匹配，只显示前 M 个”）。
- 三种结果分开处理：目录没有（无匹配或代码未收录，文案强调“没收录不代表机场不存在、不代表有航线”）、服务暂不可用（可重试，不当作“没有”）、这个构建没有配置机场服务（不用别的数据代替）。
- 详情：IATA/ICAO、名称、服务城市、国家或地区、经纬度（符号决定南北/东西）、IANA 时区与时区来源、按该时区换算并持续更新的当地时间（含 UTC 偏移）、资料来源（名称、许可）、**资料日期**（上游资料对应的日期）、版本、**下载日期**（单独标注“不是机场资料的生效日期”）。时区为 `unknown` 或浏览器不认识时，时区和当地时间都写“未知”，不按国家或坐标推断；其他缺失值写“未提供”；没有来源名称时明确写出，不装作已核对。
- 官方出港板：`src/lib/official-links.ts` 里一张按 IATA 码索引的小表，目前有 HKG、SIN、NRT、TPE、MFM 五条（各机场运营方官网的出港页，人工在浏览器里打开核对过，日期与地址见该文件；TPE 的页面是繁体中文）。PEK、PKX、PVG、SHA、CAN、SZX、KUL、ICN、GMP、HND、KIX、BKK、MNL、SGN、HAN 没有能核对的出港页，所以不显示链接。有链接才显示，新窗口打开且带 `noopener noreferrer`；页面只导航，不抓取、不嵌入（没有 iframe）、不显示实时航班。没有核对过的机场不显示链接。新增条目前要人工打开页面确认是机场自己的出港页，并更新核对日期；链接地址只写在源码里，不写进文档（文档里的网址受仓库的保留名称检查约束）。
- 同城 / 区域机场（KON-254，LIO-40 A3 第一阶段，[kongken/mono#157](https://github.com/kongken/mono/issues/157)）：机场详情页在“位置”和“资料来源”之间有一个“同城 / 区域机场”区块，**纯文字列表，不需要地图**（没有配置地图、地图被降级或加载失败时都完整可用）。
  - **分组表是人工维护的**：`src/lib/peer-airports.ts` 里的 `PEER_GROUPS`，每组带 `reviewedAt` 核对日期，**不按距离阈值、城市名或国家自动推断**。目前五组：粤港澳大湾区 `HKG / SZX / CAN / MFM`、北京 `PEK / PKX`、上海 `PVG / SHA`、东京 `NRT / HND`、首尔 `ICN / GMP`；一个机场只属于一组，新增或调整分组时先人工确认并更新核对日期，同时更新 `peer-airports.test.ts`。表里只写 IATA 码，名称、坐标和距离永远来自目录实际返回的记录。
  - **只显示目录里确实有的成员**：对同组的每个其他成员各发一次 `GetAirport`（IATA，最多 3 次；不走 `ListAirports`，所以不受列表上限影响），`NOT_FOUND` 的成员不显示、不猜测坐标（例如只有 6 站的试点目录没有 `MFM`，HKG 页只列 `SZX`、`CAN`，并在说明里写“同组另有 N 个机场不在当前目录，不显示”，不点名未收录的机场）。当前机场自己不会出现在列表里。没有分组的机场（`SIN`、`BKK`、`KUL`、`TPE` 等）不发额外请求，区块写明“本站没有为这个机场维护同城 / 区域机场的分组，不代表附近没有其他机场”；有分组但其他成员都不在目录里时写“同组的其他机场目前都不在这个目录里”。
  - **直线距离**：用 `packages/map-core` 的 `haversineKm`（`@kongken/map-core/distance`，不引入地图脚本）按目录里两个机场的坐标计算，10 km 以下保留一位小数，其余取整公里。排序固定：距离近的在前，距离相同按 IATA 码；任一方坐标不是有限数或超出范围（纬度 ±90、经度 ±180）时不算距离，该项写“直线距离未知（目录里的坐标不可用）”并排在最后（按 IATA 码），**不用别的数据补坐标**。区块里固定说明：“直线距离（非路程或行程时间）；同城 / 区域参考不代表存在直飞航线、可免费改签，也不代表地面交通实时可用”，并显示分组的核对日期。
  - **跳转与历史**：每一项是真正的链接（`?airport=SZX`），普通点击是应用内 `pushState`（浏览器 Back 回到上一个机场，Forward 再前进；Ctrl/⌘ 点击保持浏览器默认行为）。候选页上的“返回搜索”按钮沿用原有规则：该历史条目不是从搜索页压入时，回到应用自己的浏览页，不依赖浏览器历史。
  - **失败**：某个成员读不到（`UNAVAILABLE`、网络、不是契约的应答）时，区块显示“同城 / 区域机场暂时读不到”和“重试”，**不会写成“没有其他机场”**，机场自己的详情、时区、来源与官方链接不受影响。
  - 样式只用令牌（`pm-inset` 区块、白色细边框列表项、`IATA/ICAO` 代码芯片），1280 与 390 宽度都不出现横向滚动。不访问任何新的第三方地址，也不要求新的 CORS 或账号配置。
  - **不在本阶段**：同组机场的多点地图、点击地图标注切换、`fitBounds`（后续阶段，会复用 `AirportMap`）；大圆航线连线；OSM 设施或轨道数据。
- 航司查询样本（`/?view=airlines`）：
  - 路由：`/?view=airlines` 浏览样本；`/?view=airlines&q=…` 搜索；`/?airline=CX` 航司详情（IATA 或 ICAO 代码，IATA 优先，没有 IATA 的用 ICAO）。`airport` 与 `airline` 详情优先于列表。
  - 搜索：两位字母或数字（至少一个字母）按 IATA、三位字母按 ICAO，走 `GetAirline`，命中直接进详情并把地址改写为 IATA 码（CX 与 CPA 落在同一页）；样本里没有时再按名称 `ListAirlines`。其余输入直接按名称/代码搜索，空输入列出样本；超过 100 个字符、格式不对的地址代码都不发请求。
  - 详情：IATA/ICAO（缺少的写“未提供”，不推测）、名称、运营模式、所属集团、枢纽机场、收录依据；每个有证据的值都带证据类型、来源链接（只有 https 才是链接）、适用日期（来源没给就写“来源没有给出适用日期”）和核对日期；没有证据的值写“未知”或“未提供”，不推断。资料来源给出 Wikidata 实体链接、P229/P230、许可与核对日期，以及样本的范围状态。
  - **每个航司页面都有不可关闭的提示：“样本目录，不代表完整名单或逐班实际承运”**，并展示目录自己的范围说明；没有实时航班、票价或评分。
  - 四种结果分开：样本里没有（无匹配或代码未收录）、服务暂不可用（可重试，不当作“没有”）、**未配置**（服务没有航司目录，`FAILED_PRECONDITION`，页面写“航司查询样本暂未开放”，机场页不受影响）、这个构建没有航司服务（同样不用别的数据代替）。航司服务只在打开航司页面时才初始化，不影响机场页面。
- 视觉风格是 **Pigment Mist**（雾蓝纸面、板岩蓝标题、一张色调卡片作主操作、1pt 细边框、无阴影、无渐变），风格卡原文保存在 [apps/flight/DESIGN.md](../../apps/flight/DESIGN.md)，详见下面的“视觉与设计令牌”。只改外观：路由、数据、边界、文案与测试钩子（`data-testid`）都没有变。
- 机场详情页有一个**可选**的地图区块（构建变量 `VITE_FLIGHT_MAP_STYLE_URL`，默认不启用，见下面“可选机场地图”）；不做账号、评分或航班号查询；目录收录某机场或航司不能用来证明航线存在或某班航班由谁承运。

## 视觉与设计令牌

- **令牌文件是唯一的取值来源**：`src/styles/tokens.css` 统一定义色彩（画布 `--pm-canvas`、纸面 `--pm-surface`、色调 `--pm-tonal`/`--pm-tonal-deep`、描边 `--pm-outline`/`--pm-hairline`、板岩蓝 `--pm-slate`、墨色与次要文字、九阶明度 `--pm-value-1…9`）、语义状态色（提示 `--pm-caution-*`、故障 `--pm-danger-*`）、字体栈与字号阶梯（`--pm-fs-*`）、间距、圆角（`--pm-radius-*`）、边框与阴影。`src/index.css` 只把这些令牌映射成 Tailwind 工具类名（`bg-pm-surface`、`text-pm-slate`、`text-body`、`rounded-card` 等）并给共用的 shadcn 按钮、输入框指向同一组令牌；**组件里不写色值**，改外观就改令牌。有深色令牌，跟随系统偏好。
- 与风格卡的两处有意差异，都为可读对比度：次要文字 `--pm-secondary` 比卡上的 `#6F7885` 更深（卡上的值在画布上约 4.3:1、在色调底上更低，这里在两者上都高于 4.5:1）；第三级灰只用于装饰，不承载信息。
- 字体：卡上的 SF Pro 用本机字体栈回退（`-apple-system`、`SF Pro`、PingFang SC、Microsoft YaHei、Noto Sans SC、`system-ui`），**不加载网络字体**，没有第三方请求，离线与匿名测试环境一样可用；等宽字体只用于 IATA/ICAO 代码和 IANA 时区。
- 组件节奏：每个浏览页只有一张色调主卡（查找机场/航司：图标圆盘、标题与一句说明、搜索框和 50pt 实心板岩蓝按钮）；列表与详情是白色纸面卡（18pt 圆角、1pt 细线）；顶部是页面标题、九阶明度色条（装饰）和“机场 / 航司”分段切换；状态态（加载、没有匹配、服务暂不可用、航司未配置、测试模式横幅、航司样本提示）都是同一套卡片，提示类用琥珀色调，故障用砖红色调，且不借用颜料色做按钮或标签。
- 版面：内容宽度最大 48rem，左右边距 20px；1280 与 390 宽度都不出现横向滚动（`tests/layout.spec.ts` 逐状态检查）。

## 可选机场地图

机场详情页可以在“位置”和“资料来源”之间显示一张只画**机场参考点**的地图（LIO-40 的 A1 + A2；调研见 KON-244：OSM 数据只作底图，是 ODbL 1.0 的 Produced Work，只需署名，没有数据合并问题）。它是显式启用的可选能力，**不启用时页面与没有这个功能时完全一样**。

### 构建开关 `VITE_FLIGHT_MAP_STYLE_URL`

- 可选、**没有默认值**。值是一个矢量底图样式地址（OpenFreeMap 风格的样式 JSON，样式自己指向 TileJSON、瓦片、字体与图标）：绝对 `http:` 或 `https:`，没有用户名/密码，没有查询串或片段（静态构建里没有地方放 API Key）。解析与校验在 `packages/map-core`（`parseOptionalStyleUrl`），与 `apps/maps` 的 `VITE_MAPS_STYLE_URL` 同一套语义。
- **未设置或为空**：详情页不渲染地图区块；构建产物里没有 MapLibre、署名常量或任何样式地址（`__FLIGHT_MAP_STYLE_URL__` 在构建时被替换为空串，整段地图代码被丢弃）；搜索页、航司页、机场页都不下载 MapLibre，浏览器请求保持“同源静态文件 + BFF”。
- **设置了合法地址**：构建出一个懒加载的地图 chunk（`AirportMap-*.js` 与它的样式表，外加同源的 worker 文件），只在打开一个机场详情页、且浏览器支持 WebGL 2 时才下载；样式地址只写在这个 chunk 里，不在入口包里。
- **设置了非法地址**（不是绝对 http(s)、带凭据、带查询串或片段）：**构建失败**，错误里点名 `VITE_FLIGHT_MAP_STYLE_URL`，不会回落到别的地图或默认地址。
- 仓库代码、CI、文档与测试**从不写真实线上瓦片域名**：示例与 E2E 一律使用保留名 `tiles.example.test`（例如 `https://tiles.example.test/styles/liberty`）。真实地址只在部署方自己的构建环境里设置。本变更不改任何 Pages 项目、Nginx 或线上环境变量。

### 页面行为

- **只画一个点**：用客户端 GeoJSON 把目录里这个机场的坐标叠在底图上（一个柔和光晕加一个实心点），区块里明确写成“机场参考点”，并说明它**不代表航站楼、跑道或登机口的具体位置**。最大缩放 13 级（`MAP_MAX_ZOOM`，不暗示更精细的位置）、最小 3 级，初始 11 级；不旋转、不倾斜。
- **手势与无障碍**：触屏设备（`pointer: coarse`）启用 `cooperativeGestures`（单指滚动页面，双指移动地图，提示文案是中文）；地图容器是带 `aria-label`（“机场名（IATA）机场参考点地图”）的分组，通过 `aria-describedby` 关联键盘说明（聚焦后方向键平移、加减号缩放）；颜色靠令牌，不靠颜色单独传达信息。
- **署名始终在页面上**：关闭 MapLibre 的默认署名控件，固定显示完整署名 `OpenFreeMap` · `© OpenMapTiles` · `Data from OpenStreetMap`（均为链接，文案与链接常量在 `packages/map-core/src/attribution.ts`），加载中、出错、无 WebGL 的降级状态下也一样。
- **降级**（核心文字详情在所有情况下都完整可用）：
  - 浏览器没有 WebGL 2（页面先用 `webgl2Available()` 检测）：区块里写明原因，**不加载地图脚本，不请求样式或瓦片**。
  - WebGL 上下文丢失、样式加载失败、TileJSON 失败、全部瓦片失败、地图无法启动：销毁地图（不再发任何请求），区块里显示错误提示与“重试”；重试会重新创建地图并重新请求。
  - 15 秒内没有样式和第一块瓦片：显示“地图加载得比较慢”和“重试”，同时继续等待。
  - 地图脚本本身加载失败：局部错误边界显示提示与重试（用新的懒加载组件重新 `import()`），不影响页面其余部分。
  - **任何失败都不会静默切换到别的第三方地图**，也没有备用瓦片源。
- **匿名与隐私**：`transformRequest` 对地图的每个请求（样式、TileJSON、瓦片、图标、字体）显式设置 `credentials: "omit"`，不带 Cookie；不加载第三方字体（CJK 标注用浏览器本机字体 `localIdeographFontFamily`），不引入追踪脚本，不发 Authorization、CSRF 或用户头。
- **视觉**：区块是一个“画框”：18pt 圆角、1pt `--pm-outline` 描边、色调底、裁切，高度取令牌 `--pm-map-height`（320px）；标记颜色在运行时读取 `--pm-slate`、`--pm-surface` 令牌（并随系统深浅色切换重新着色），组件里没有色值（`src/lib/airport-map.test.ts` 扫描 `src/components` 保证）。MapLibre 自带样式表是库自己的外观，只影响它的画布容器。

### 浏览器请求范围（启用地图的构建）

在原有的“同源静态文件 + BFF 的四个方法”之外，只增加：

1. 打开机场详情页且支持 WebGL 2 时，同源的地图 chunk、它的样式表和 worker 文件；
2. 对**配置的样式主机**的匿名跨域请求：样式 JSON、它声明的 TileJSON、矢量瓦片，以及样式声明的图标与字体（若有）。这些请求都是 `credentials: "omit"`。

没有第三个主机：搜索页、航司页、没有 WebGL 2 的机场页都不向样式主机发请求。样式主机需要对页面所在 origin 开放 CORS（不要求凭据）；本仓库不改线上配置。

## 全部机场目录（运行时发现）

在 20 站试点入口之外，有一个“全部机场”页面，数据来自 BFF 的 `AirportDirectoryService`（[BFF](../bff.md#匿名全球机场目录flight)，数据与规则见 [目录索引](airport-directory.md)）。**没有构建开关、没有编译常量，也不需要为它改 Pages 变量或重新构建**：同一份生产构建在页面打开时用现有的匿名 `GetDirectoryInfo` 发现目录是否开放。原有的 20 站机场、航司、地图与同城/区域机场对比保持原样，而且与目录互相独立：目录未配置、不可用、探测失败或探测超时，都不改变它们的任何一次查询。

### 运行时发现

每次页面加载（和每次明确的“重新检查 / 重试”）发一次匿名 `GetDirectoryInfo`：`credentials: "omit"`，没有 Cookie、Authorization、CSRF 或用户头；最多等 5 秒（`PROBE_TIMEOUT_MS`）；在 effect 里发起，不阻塞首屏，机场与航司页面不等它；同一时刻只有一个探测在进行，应用内切换页面不重复探测。结果的处理：

| 探测结果 | 导航里的“全部机场” | 打开目录地址（含 `?dir=` 深链） |
| --- | --- | --- |
| `READY` | 自动出现 | 正常查询（目录页面是单独的 chunk，打开时才下载；数据由 BFF 分页给出，页面不带数据） |
| `NOT_CONFIGURED` | 隐藏 | “全部机场目录暂未开放”，不发任何目录查询，可“重新检查” |
| 旧 BFF 没有这个方法（HTTP 404 / Connect `unimplemented`） | 隐藏 | 同上，说明“这个服务版本还没有提供全球机场目录”（这是一个答复，不是故障） |
| `UNAVAILABLE`（版本损坏） | 出现 | “全部机场目录服务暂时不可用”，可重试；**不是“没有结果”** |
| 网络失败、超时、不是契约的应答 | 隐藏 | “暂时不可用”，可重试 |

后端启用或回滚之后：已打开的页面点“重新检查”或“重试”即可；新打开的页面本来就会重新探测，刷新即可。不需要改任何构建变量，也不需要重新构建或重新部署页面。

`VITE_API_BASE_URL`、`VITE_FLIGHT_MAP_STYLE_URL` 与测试夹具（`VITE_FLIGHT_SOURCE=test-fixture`）的行为不变；BFF 构建里没有合成目录、测试钩子或测试数据（CI 与镜像冒烟都对产物做字符串检查）。

### 页面行为

- 地址：`?view=directory` 加 `scope=all`、`q`、`country`、`region`、`type`、`code`、`field=iata|icao`；详情是 `?dir=<源 ID>`。页面令牌不进地址。
- 默认范围是源标定期航班的大/中/小型机场，页面明说；“全部类型”需要用户显式选择（空结果时提示可改查全部类型，但不会自动切换）。关闭、直升机场、水上机场、没有 IATA/ICAO 代码的记录可被查到，且各有标注；**关闭的记录有醒目的“已关闭”标签，详情页有横幅**。
- 所有条件（文本、国家、行政区、类型、代码与代码字段、范围）共同生效。不合法的条件（国家不是两个字母、代码含空格等）解释后不发请求。
- 分页稳定：“加载更多”把下一页追加到同一列表，显示“已显示 N / 共 M”，到末尾有说明；下一页失败时保留已显示的内容并可重试。令牌过期（快照更新或条件不匹配）明确显示“翻页令牌已失效，已回到第一页”并重新开始，不当作错误或无结果。
- 同一代码的多个记录列为候选，不替用户选；GPS/本地代码不当作 ICAO。详情按源 ID：缺失的值写“未提供”，不推断时区或当地时间，链接只有 https 才可点。
- 匿名只读：每个请求 `credentials: "omit"`；浏览器不请求第三方。

### 测试

- 单元：`directory.test.ts`、`bff-directory-query.test.ts`（线上形态、匿名、状态与错误码映射、旧 BFF 的 404 是“未提供”、探测的超时与中止）。
- mock E2E（合成服务，同一份默认构建，桌面与手机各一遍，**不代表真实链路**）：`tests/directory.spec.ts`（页面规则：范围、分页、条件交集、令牌过期、详情）与 `tests/directory-discovery.spec.ts`（发现：READY 自动开放且整个访问只探测一次、NOT_CONFIGURED 隐藏入口并保留试点、旧 BFF、UNAVAILABLE、探测失败与探测不应答、再次检查与刷新两个方向的切换、深链、试点/航司/周边与目录状态无关）。合成服务有 125 个默认范围记录、132 个全部记录。
- 真实链路：`TestFlightBrowserChain` 只构建**一份**生产页面（只设 `VITE_API_BASE_URL`），测试前端（Go 编写的网关替身）按控制地址把 API 来源切换到不同的真实后端：目录就绪、未配置、损坏的版本、没有该方法的旧 BFF，以及连接被重置、探测不应答；`directory-real.spec.ts` 在同一份构建上验证这些状态与来回切换，并覆盖默认/全部范围、分页走完、条件交集、候选、关闭与无代码记录、详情与真实 `NOT_FOUND`、令牌过期（真实服务拒绝被改动查询的令牌，真实 BFF 映射为 `ABORTED`）、匿名（预置给 API 主机的 Cookie 从未发送，探测本身也匿名且每次加载一次），以及 flight 停服后目录显示“不可用”而不是“没有”。

## 数据源与构建门

页面只依赖只读端口 `AirportQuery` 与 `AirlineQuery`（`src/lib/query.ts`：`getAirport`/`listAirports`、`getAirline`/`listAirlines`），页面类型是应用自己的（`src/lib/airport.ts`、`src/lib/airline.ts`）。每个端口有两个实现，由构建选定（`src/lib/source-gate.ts`，有单元测试）：

| 来源 | 选择方式 | 说明 |
| --- | --- | --- |
| `bff`（默认） | 不设 `VITE_FLIGHT_SOURCE`，**必须**设 `VITE_API_BASE_URL` | `src/lib/bff-query.ts`、`bff-airline-query.ts`：生成的 `AirportService`、`AirlineService` Connect 客户端 |
| `test-fixture` | 显式 `VITE_FLIGHT_SOURCE=test-fixture` | `src/test-support/synthetic-query.ts`、`synthetic-airline-query.ts`：测试用合成机场与航司，页面有“测试模式”横幅，名称以 `Synthetic` 开头 |

- **生产构建必须有有效的 BFF 地址**：绝对 `https` URL（带不带路径如 `/api` 都可以，不能有账号、查询串或片段；`http` 只接受 `localhost`/`127.0.0.1`/`[::1]`）。缺失、相对路径（含 `/`、`/api`）、`http`（非回环）或格式不对，构建直接失败并点名 `VITE_API_BASE_URL`，**不会回落到合成数据**。开发服务器可以省略地址：用自带的 `/api` 代理转到本地 BFF（`FLIGHT_DEV_BACKEND`，默认 `http://127.0.0.1:18081`），也不是合成数据。
- 合成实现只在 `__FLIGHT_SOURCE__ === "test-fixture"` 的分支里动态 `import`，BFF 构建的产物里不包含合成机场与航司、测试钩子（`window.__flightFake`）或测试模式横幅；CI 对 BFF 构建的产物做了字符串检查，并断言缺地址的构建会失败。
- 浏览器只请求配置的 BFF 绝对地址上的四个方法（`<base>/bff.flight.v1.AirportService/GetAirport|ListAirports`、`<base>/bff.flight.v1.AirlineService/GetAirline|ListAirlines`），每个请求都是 `credentials: "omit"`：不发 Cookie，不加 Authorization、CSRF 或用户头，不伪造身份，也没有 OzID 依赖。该地址属于 BFF 的 CORS 白名单要求：页面所在 origin 要在 BFF 的 `cors_allowed_origins` 里（见 [BFF](../bff.md#匿名机场目录flight)）；本仓库不改线上白名单。
- 错误码映射：`NOT_FOUND` → 目录里没有；`INVALID_ARGUMENT` → 参数格式不对；`FAILED_PRECONDITION` → 航司目录未配置（只出现在航司调用）；`UNAVAILABLE`、`RESOURCE_EXHAUSTED`、超时、网络失败、不是契约的应答（缺机场记录或目录信息）→ 暂不可用，可重试。每次调用最长等待 9 秒（BFF 自己最迟 10 秒）。

## 命令

```sh
npm run dev:flight                      # 开发服务器（5176；默认经 /api 代理连本地 BFF）
npm run test:flight                     # 单元测试：搜索分类、路由、当地时间、官方链接表、同城/区域分组与直线距离、构建门、机场与航司 BFF 客户端（假 fetch）
VITE_API_BASE_URL=https://api.example.com/api npm run build:flight   # BFF 构建（示例地址；缺地址会失败）
VITE_FLIGHT_SOURCE=test-fixture npm run build:flight                 # 测试模式构建（合成机场）
VITE_FLIGHT_MAP_STYLE_URL=https://tiles.example.test/styles/liberty VITE_API_BASE_URL=https://api.example.com/api npm run build:flight   # 启用机场地图的构建（保留名样式主机；非法地址使构建失败）
npm run test:map-core                   # packages/map-core 单元测试
npm run typecheck:map-core              # packages/map-core 类型检查
npm run test:e2e:flight                 # 构建两份测试模式产物（无地图 / 带保留名样式主机；目录在两者里都是运行时发现）并跑 Playwright（桌面 1280 与手机 390 两个视口）
FLIGHT_BROWSER_E2E=1 go test ./internal/e2e -run '^TestFlightBrowserChain$' -count=1 -v   # 真实浏览器 → BFF → flight 目录
```

根目录的 `npm run build` 仍只构建 trip-map；`npm test` 会包含 flight 的单元测试。

## 测试

- **单元测试**（离线）：`src/lib/*.test.ts`。`bff-query.test.ts` 用假 `fetch` 验证真实生成客户端的线上形态：请求落在 BFF 绝对地址的两个方法上、`credentials: "omit"`、没有 Cookie/Authorization/CSRF/用户头，应答映射（未设置的可选日期与版本保持未设置、`unknown` 时区保持 `unknown`），以及 `NOT_FOUND`、`INVALID_ARGUMENT`、`UNAVAILABLE` 与其他错误、网络失败、残缺应答的区分。
- **mock E2E**（`apps/flight/tests/*.spec.ts`，离线）：桌面和手机两个视口（`layout.spec.ts` 另外逐个页面与状态检查无横向滚动、页面确实取令牌色、不请求外部字体或脚本），对合成服务验证全部页面交互；合成服务由 `window.__flightFake` 在页面加载前操控（失败 N 次、持续不可用、延迟、降低结果上限、去掉来源），时间用 Playwright 时钟固定为 2026-12-10 08:00 UTC。另有 `airline.spec.ts` 覆盖航司：机场/航司切换、IATA 与 ICAO 代码和名称搜索、地址改写、未知值（未知/未提供/无证据）、有证据的值与来源链接、样本提示、空结果、不可用后重试、未配置、截断、匿名（无 Cookie、只有同源静态请求）。机场部分覆盖 HKG / `hkg` / VHHH / 带空白的 `vhhh` 与地址里两种代码同一详情，非法代码不发请求，名称/城市/大小写搜索，列表、返回、截断提示，目录没有、不可用及重试、加载态，位置、时区与当地时间（含时钟走时）、两个日期、未知值、无来源，官方链接，不登录（只有同源静态请求、无 Cookie）与手机无横向滚动。**这些用的是合成数据，不代表真实链路。**
- **地图 E2E**（离线，`tests/map.spec.ts`，另有 `tests/nomap.spec.ts`）：`playwright.config.ts` 构建两份测试模式产物，一份不设 `VITE_FLIGHT_MAP_STYLE_URL`（端口 4179，输出 `dist`），一份设为保留名 `https://tiles.example.test/styles/liberty`（端口 4180，输出 `dist-map`，由 `FLIGHT_OUT_DIR` 指定）；地图规格只跑第二份，桌面 1280 与手机 390（带触屏）各一遍，样式主机的每个请求都由规格自己应答（`tests/map-serve.ts`），不碰真实地图服务。
  - 未启用（`nomap.spec.ts`）：机场页没有地图区块、没有 canvas，所有请求只在页面自己的 origin，没有 MapLibre chunk；构建出的文件里没有 `maplibre`、署名或样式地址。
  - 启用（`map.spec.ts`）：地图渲染且以机场所在瓦片为中心、署名三个链接与文案、MapLibre 默认署名控件关闭、“机场参考点”说明、`aria-label` 与键盘说明；键盘放大到 13 级为止，请求的瓦片层级最大 13；触屏启用 `cooperativeGestures`、鼠标不启用；样式主机上预置了 Cookie，规格证明没有任何请求带 Cookie/Authorization（并用 `credentials: include` 的对照请求证明检测有效），且除页面 origin 与样式主机外没有第三个主机；无 WebGL 2（注入 `getContext("webgl2") → null`）显示说明、零样式/瓦片请求、不下载地图脚本、署名与文字详情仍在、无横向滚动；WebGL 上下文丢失、样式失败（503 与连接中断）、TileJSON 失败、全部瓦片失败都显示错误与重试，重试后恢复；样式始终不应答时 15 秒后显示“加载得比较慢”（Playwright 时钟快进）；框的描边、底色、圆角与标记颜色取自令牌并随浅/深色变化；两种宽度下加载中与已绘制状态都没有横向滚动；搜索页与航司页不请求样式主机、不加载地图。
  - 真实 OpenFreeMap 样式的外观不在自动化范围内，需要手动在浏览器里检查（与 `apps/maps` 相同）。
- **同城 / 区域机场 E2E**（离线，`tests/peers.spec.ts`，无地图构建，1280 与 390 各一遍；`map.spec.ts` 另在“无 WebGL 2”和“样式失败”两种降级下断言列表仍完整）：合成服务有 6 个机场，`window.__flightFake` 新增 `moreAirports`（再提供 MFM、PEK、PKX、PVG、SHA、NRT、HND、ICN、GMP）、`badCoordinates`（某些机场的纬度越界）、`hideCodes`（目录里没有某些机场）与 `failCodes`（某些机场的 `GetAirport` 不可用）。覆盖：6 站目录下 HKG 只列 SZX、CAN 且不出现 MFM、请求恰为 `GetAirport` HKG/SZX/CAN/MFM；完整目录下 HKG 列 MFM、SZX、CAN 并带距离与免责说明；北京、上海、东京、首尔与大湾区各成员互为候选且顺序固定；ICAO 地址；同组成员全部缺席；无分组机场（SIN、TPE、ZZA）无候选、无额外请求；候选或自身坐标无效时“距离未知”；点击候选、Back/Forward 与从搜索进入的历史链、修饰键点击；成员读取失败显示重试且不当作“没有”，重试后恢复；加载态；只有同源请求且没有地图块。
- **真实链路冒烟**（`TestFlightBrowserChain`，`apps/flight/tests/real-stack/`）：Go 起真实 BFF → 签名内网 gRPC（h2c）→ flight 的本地目录（导入器的 golden 夹具，不需要数据库、usersrv 或 OzID），用保留测试域名在 HTTPS 前端后面提供用 `VITE_API_BASE_URL` 构建的页面；Chromium 匿名访问：浏览器带一个预置给 API 主机的 Cookie，验证它从未被发送；HKG、`vhhh`、`VHHH` 落在同一记录（名称、坐标、`Asia/Hong_Kong`、OurAirports 来源、版本、资料日期与下载日期）、官方链接出现且页面不请求官网，真实 `NOT_FOUND` 显示为无匹配，名称/城市搜索，非法地址不发请求；航司部分用仓库里提交的真实种子（23 家）走同一链路：切换、CX/CPA/带空白的 `cpa` 落在同一条国泰航空记录且未知字段诚实、名称搜索、真实 `NOT_FOUND` 显示为无匹配、样本提示、匿名且只调两个航司方法。随后停掉 flight，BFF 的 `/readyz` 仍为 200，机场与航司页面都显示“暂不可用”而不是“没有”，重试仍诚实。桌面与手机各一遍。需要 node、工作区依赖与 Playwright 的 Chromium，只在 `FLIGHT_BROWSER_E2E=1` 时运行；CI 的 `flight-browser` 任务要求它通过且不允许跳过。
- 不在范围内：本仓库没有为它跑真实网关（Nginx/Caddy）检查，也没有线上域名；官方出港页只验证链接本身，不请求官网。

## 构建与发布模板

- `deploy/flight-web/Dockerfile` 与 `default.conf.template`：静态站点镜像，必须传 `VITE_API_BASE_URL` 构建参数（没有默认值，缺失或不合格则构建失败）；Nginx 只提供静态文件，没有 `/api` 代理。`docker-publish.yml` 用保留示例地址把它作为“构建检查”登记（`flight-web`，与 metro-web 等同类），`internal/release/publish_matrix_test.go` 的 `publishedMatrix` 同步登记。**没有**加入 `compose.stack.example.yaml`、K8s 示例或反向代理示例，也不启用任何线上部署；opt-in 的预览叠加示例（`deploy/flight/compose.preview.example.yaml`，按绝对 BFF 地址就地构建页面、不发布端口）、独立 `flight` 服务镜像与端到端验收见 [机场查询预览](preview.md)。真实部署必须以目标环境 BFF 的绝对地址重新构建，不能直接使用发布的示例镜像。`scripts/flight-image-smoke.sh`（CI 的 `flight-images`）把页面镜像作为容器运行并检查：缺地址、相对路径与非回环 `http` 的构建失败，包内有示例地址且没有合成数据，页面与详情地址可访问，没有同源 `/api`。
- Cloudflare Pages 配方与其他静态应用相同：根目录留空、构建命令 `npm run build:flight`、输出目录 `apps/flight/dist`、`NODE_VERSION=24`；构建时变量 `VITE_API_BASE_URL` 填 BFF 的绝对公开地址，页面所在 origin 要被 BFF 的 `cors_allowed_origins` 接受。本变更不改任何 Pages 项目或线上配置。
- CI：`frontend` 任务运行单元测试（含 `packages/map-core`）与 `map-core` 类型检查、BFF 构建（及产物不含合成数据）、构建门断言、地图构建门（未设置时产物不含地图代码，合法地址能构建，非法地址使构建失败并点名变量）和 mock E2E（无地图与保留名样式主机两份）；`flight-browser` 任务运行真实链路冒烟（不启用地图）。`flight-web` 镜像是示例构建检查，不带地图变量，因此没有地图代码。

## 当前限制

- 试点机场目录之外，全球目录是否开放由后端决定（需要只读版本目录，无需改页面构建），上线前置条件见 [机场查询预览](preview.md#全部机场目录预览与上线前置条件)。搜索是子串匹配，没有拼音、重音折叠或相关度排序；试点页面没有分页，只有上限，全球目录页面分页。
- 官方出港板链接只有 HKG、SIN、NRT、TPE、MFM 五条，靠人工核对维护。
- 机场地图只有一个参考点，没有航站楼、跑道、轨道，也没有同城 / 区域机场的多点展示（列表与直线距离已有，见上；地图多点、点击标注切换与 `fitBounds` 是下一阶段）；同城 / 区域分组只有人工维护的五组，其他机场没有对照，分组不代表航线、改签或地面交通；没有离线或备用底图，样式主机不可用时只显示错误与重试；`apps/maps`、`apps/trip-map` 尚未迁移到 `packages/map-core`；真实样式主机的外观、CORS 与瓦片可用性只能在部署方自己的环境里验证，本仓库没有真实瓦片域名。
- 航司只有 23 家的查询样本，运营模式、集团、枢纽目前全部未知；不含航班号、票价或评分。
- 没有真实网关（Nginx/Caddy）与线上域名的验证，没有部署，页面保持 `noindex`；预览验收（[机场查询预览](preview.md)）用保留示例域名在本机完成，其中的 HTTPS 前端是 Go 编写的替身。
