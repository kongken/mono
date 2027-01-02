# 机场查询 Web（apps/flight）

`apps/flight`（包名 `@kongken/flight`）是 flight 业务的独立前端，需求见 [kongken/mono#141](https://github.com/kongken/mono/issues/141)：不登录，按机场代码、名称或服务城市查找，打开机场详情（位置、已核对时区与当地时间、来源和日期、官方出港板入口）；同一页面顶部的“机场 / 航司”切换进入只读的航司查询样本（[#135](https://github.com/kongken/mono/issues/135)）：按 IATA/ICAO 代码或名称查找，打开航司详情。

**顶层只有一个机场入口。** 20 站试点与全球机场目录收敛到同一个「机场」Tab（[#177](https://github.com/kongken/mono/issues/177)）：页面在打开时用匿名 `GetDirectoryInfo` 发现目录是否开放，`READY` 时「机场」默认用全球目录查询，其余任何结果（未配置、旧 BFF、版本损坏、探测失败或超时）都落到原 20 站试点并在页内说明当前范围。没有第二个机场 Tab，也不会把试点与全球结果混在一页。两者都不改变航司、地图与同城/区域机场的行为，也不互相拖累。

**当前状态：已接 BFF 的匿名机场查询（[#140](https://github.com/kongken/mono/issues/140) 已合入），没有部署。** 页面用 `@kongken/api-client` 生成的 `bff.flight.v1.AirportService`、`AirlineService` 与 `AirportDirectoryService` 客户端调用配置的 BFF 绝对地址；仓库里没有线上配置，也没有启用任何部署：`flight-web` 镜像只是用保留示例地址构建的构建检查，不是可部署产物。合成数据只存在于测试构建。

## 当前已实现

- Vite + React 应用，只复用 `@kongken/ui`、`@kongken/api-client` 与（可选地图用的）`@kongken/map-core`，不 import 其他 `apps/*`，不依赖账号、OzID 或 `@kongken/account`；没有登录入口、令牌，也不直连 flight。
- **一个搜索框，两种来源**（`src/App.tsx`）：机场入口的搜索框由入口本身持有（不是试点或目录各自的组件），所以重新检查把入口从试点切到全球目录时，输入框里的草稿不会被清空或覆盖。
  - 试点作答时：`/` 浏览试点机场；`/?q=…` 搜索。去首尾空白并折叠空白；超过 100 个字符本地拒绝，不发请求；地址里格式不对的代码也不发请求。3 个字母按 IATA、3 到 4 位字母或数字按 ICAO，走 `GetAirport`（大小写不敏感），收录则直接进详情并把地址改写为 IATA 码，**HKG 与 VHHH 落在同一详情**；`NOT_FOUND` 时再按名称/城市 `ListAirports`（“Sing”之类的片段也能搜到）。名称与城市搜索是英文子串匹配，沿用服务的稳定排序、结果上限和 `total_matches` / `truncated`。
  - 全球目录作答时：同一个框的输入按同一套代码规则分流（`src/lib/directory-search.ts`）——3 个字母或 3–4 位字母/数字进目录的**代码条件**，其余进**关键词条件**；目录的关键词搜索不看代码，所以代码必须走代码条件才能继续命中。在「机场代码」字段里填了代码时，那个字段优先，框里的内容只作为关键词。框里输入的代码始终留在框里，不写进「机场代码」字段，所以接着搜另一个代码、名称，或把范围改成“全部类型”再查，都不会被上一个代码限制；后退、前进与刷新时表单按地址还原（`src/lib/useEntryForm.ts`）。代码查不到时页内提供「把这段文字按名称或城市再找一次」的一次点击回退，不自动改写查询。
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

## 机场入口：一个 Tab，两种来源（运行时发现）

「机场」Tab 的数据来自两个彼此独立的来源：20 站试点（`AirportService`）与全球机场目录（`AirportDirectoryService`，[BFF](../bff.md#匿名全球机场目录flight)，数据与规则见 [目录索引](airport-directory.md)）。**没有构建开关、没有编译常量，也不需要为目录改 Pages 变量或重新构建**：同一份生产构建在页面打开时用现有的匿名 `GetDirectoryInfo` 发现目录是否开放，然后**同一个入口**只用一个来源作答。没有第二个机场 Tab，也不把试点与全球结果混在一页；航司、地图与同城/区域机场对比保持原样，而且与目录互相独立。

### 运行时发现

每次页面加载、每次明确的“重新检查”，以及目录开放后的某次读取失败时，各发一次匿名 `GetDirectoryInfo`：`credentials: "omit"`，没有 Cookie、Authorization、CSRF 或用户头；最多等 5 秒（`PROBE_TIMEOUT_MS`，包括目录客户端脚本的下载，脚本卡住也按超时处理）；在 effect 里发起；同一时刻只有一个探测在进行，应用内切换页面不重复探测。**只有机场列表地址**（`/`、`/?q=…`、带目录条件的地址）等首轮探测收敛；`?airport=` 与航司页面完全不等待，也不因探测迟到而重挂载。结果的处理：

| 探测结果 | 「机场」Tab | 列表地址（`/`、`/?q=…`） | `?dir=<源 ID>` 深链 |
| --- | --- | --- | --- |
| `READY` | 用全球目录作答（目录视图是单独的 chunk，此时才下载；数据由 BFF 分页给出，页面不带数据） | 全球目录查询 | 目录记录详情 |
| `NOT_CONFIGURED` | 用 20 站试点作答，页内说明“服务没有配置全球机场目录 · 当前查询范围：20 站试点机场” | 试点查询；地址里试点不支持的目录条件一并说明未使用 | “全球机场目录暂未开放”+ 编号说明 + 重新检查 + 前往试点入口 |
| 旧 BFF 没有这个方法（HTTP 404 / Connect `unimplemented`） | 同上，文案是“这个服务版本还没有提供全球机场目录”（这是一个答复，不是故障） | 同上 | 同上 |
| `UNAVAILABLE`（版本损坏） | 同上，文案是“全球机场目录暂时不可用：服务里的版本没有通过校验” | 同上 | “全球机场目录暂时读不到”+ 重新检查 + 前往试点入口 |
| 探测网络失败、不是契约的应答 | 同上，文案是“没能检查全球机场目录：网络失败，或答复不符合约定” | 同上 | 同上 |
| 探测超时（5 秒内无答复） | 同上，文案是“检查全球机场目录超时，5 秒内没有答复” | 同上 | 同上 |
| `READY`，但目录视图的脚本下载失败或 5 秒内没有到达 | 同上，文案是“全球机场目录的页面没能加载”；“重新检查”会再下载一次 | 同上 | 同上 |

- **绝不把目录故障显示成零结果**：以上每一种不能由目录作答的结果都落到试点并写明原因，试点自己的“没有匹配”只表示试点目录里没有这个机场。
- **开放之后又不能作答**（`src/lib/directory-watch.ts`）：目录的查询或详情读取失败（不可用、未配置、网络）时重新探测一次，等待期间只显示“正在重新检查全球机场目录…”。探测不再是 `READY` 就按上表落到试点，搜索框与地址不变；仍是 `READY` 则留在目录里显示“暂时不可用”和“重试”，一次偶发失败不会切走页面。“加载更多”失败不触发重新探测：已显示的结果仍然有效，保留并可重试。
- **不闪动**：首次探测未收敛时只显示一个稳定的加载态，绝不先渲染试点列表再跳变成全球目录。
- **保留输入**：搜索框由入口持有；点“重新检查”时试点页面、结果与输入框都不卸载、不清空，按钮在检查期间禁用并显示“正在检查…”，连续点击只发一次探测；探测变 `READY` 后草稿原样带入全球目录的搜索框。
- **诚实说明范围**：降级时地址里只有全球目录支持的条件（`scope=all`、`country`、`region`、`type`、`code`）会在提示里逐项点名“试点查询没有使用这些条件”，不会静默丢弃。例外是搜索框自己产生的代码（如 `?code=HKG&field=iata`）：它就是框里的内容，由试点照常按代码查找。
- 后端启用或回滚之后：已打开的页面点“重新检查”即可；新打开的页面本来就会重新探测。不需要改任何构建变量，也不需要重新构建或重新部署页面。

`VITE_API_BASE_URL`、`VITE_FLIGHT_MAP_STYLE_URL` 与测试夹具（`VITE_FLIGHT_SOURCE=test-fixture`）的行为不变；BFF 构建里没有合成目录、测试钩子或测试数据（CI 与镜像冒烟都对产物做字符串检查）。

### 地址与前进/后退

状态都在查询串，静态托管不需要重写规则。新地址一律写干净的根路径，**不再强加 `view=directory`**：

| 地址 | 含义 |
| --- | --- |
| `/` | 机场入口的浏览页：`READY` 时是全球目录第一页（默认民航范围），否则是试点列表 |
| `/?q=tokyo`、`/?q=HKG` | 同一个搜索框，与在框里输入完全一样：`READY` 时按代码规则进目录的代码或关键词条件，否则是试点的搜索；不改写地址 |
| `/?scope=passenger&q=hong` | 明确的关键词条件：文字形似代码、但要按名称或城市查（“按名称或城市再找一次”写出的地址） |
| `/?scope=all&country=JP&type=heliport&code=HND&field=icao&region=JP-13` | 目录自己的条件，共同生效；只在 `READY` 时有意义，否则在提示里点名未使用 |
| `/?dir=4170` | 目录记录详情，按上游源 ID；格式不对的编号本地拒绝，不发请求 |
| `/?airport=HKG`、`/?airport=VHHH` | 试点机场详情；ICAO 地址原地 `replaceState` 规范化为 IATA 码，两者落在同一详情 |
| `/?view=airlines`、`/?view=airlines&q=cathay`、`/?airline=CX` | 航司样本；行为不变 |

- **完全兼容旧链接**：`?view=directory` 与 `?view=directory&scope=all&q=…&country=…&region=…&type=…&code=…&field=…` 照旧解析成同一个机场入口并保留全部条件，**只读不写**（打开旧地址不会改写它，前进/后退历史与原来一致）。
- 详情优先级仍是 `airport` > `airline` > `dir`；页面令牌仍然只存内存、不进地址。
- `searchEntryBefore()` 与页内“返回列表 / 返回搜索”沿用原规则：从搜索页压入的详情条目用浏览器 Back 回到那个搜索页；直接打开的条目回到应用自己的浏览页（`/`），不跳出应用。

### 全球目录的页面行为

- 默认范围是源标定期航班的大/中/小型机场，页面明说；“全部类型”需要用户显式选择（空结果时提示可改查全部类型，但不会自动切换）。关闭、直升机场、水上机场、没有 IATA/ICAO 代码的记录可被查到，且各有标注；**关闭的记录有醒目的“已关闭”标签，详情页有横幅**。
- 所有条件（文本、国家、行政区、类型、代码与代码字段、范围）共同生效。不合法的条件（国家不是两个字母、代码含空格等）解释后不发请求。
- 分页稳定：“加载更多”把下一页追加到同一列表，显示“已显示 N / 共 M”，到末尾有说明；下一页失败时保留已显示的内容并可重试。令牌过期（快照更新或条件不匹配）明确显示“翻页令牌已失效，已回到第一页”并重新开始，不当作错误或无结果。
- 同一代码的多个记录列为候选，不替用户选；GPS/本地代码不当作 ICAO。详情按源 ID：缺失的值写“未提供”，不推断时区或当地时间，链接只有 https 才可点。
- 代码查不到时给出“把这段文字按名称或城市再找一次”的一次点击回退（查的就是按钮上写的那个代码），不自动改写查询。之后再加条件查询，这段文字仍按关键词处理，直到读者改动搜索框。
- 匿名只读：每个请求 `credentials: "omit"`；浏览器不请求第三方。

### 全球记录 → 试点详细页（按 `source_id` 精确关联）

试点详情页有全球目录没有的东西：已核对的时区与当地时间、可选地图、同城/区域机场与官方出港板。两个目录是彼此独立的快照，**唯一可靠的共同键是上游（OurAirports）源编号**：`DirectoryAirport.sourceId` 与试点 `Airport.sourceId` 是同一个号（试点目录在导入时强制每条记录的 `source_id` 非空且唯一）。**名称、IATA/ICAO 代码都不用于匹配**——它们可以缺失、重复或被复用。

- `src/lib/pilot-link.ts`：纯函数。只有「记录未关闭、源编号是规范正整数、试点索引里同号命中、命中记录有 IATA 码」同时成立才返回试点入口（`/?airport=<IATA>`）；名字相同但编号不同、代码相同但编号不同、编号相同但已关闭，一律不给入口。
- `src/lib/usePilotIndex.ts`：目录**实际在作答**时（`READY` 且当前是机场列表或目录详情）按需请求一次 `ListAirports({ query: "", limit: 100 })` 建立 `Map<sourceId, Airport>`，成功后整个页面生命周期内复用，切到航司或试点详情再回来不重复请求；失败时等下次回到目录再试；试点只有 20 站，100 是服务上限。结果卡片只用索引，不会按卡片发请求。**试点服务故障（不可用、超时、未配置）时索引静默为空**：不显示横幅、不影响目录的结果/分页/详情，只是不显示试点入口。
- **截断兜底**：若将来试点超过 100 站、`listAirports` 返回 `truncated: true`，目录详情页在索引未命中且记录有 IATA/ICAO 码时允许单次 `GetAirport`，并**再次校验 `answer.airport.sourceId === record.sourceId`** 才显示入口。
- **入口 UI**：结果卡片是「容器 + 两个并列链接」（目录记录本身、试点详细页），**从不把一个 `<a>` 嵌在另一个 `<a>` 里**，两者都保留键盘可达与 Ctrl/⌘ 新标签行为，普通点击在应用内打开，所以试点页的“返回搜索”回到原来的结果；目录详情页有 `data-testid="directory-pilot-entry"` 区块，说明按源编号精确匹配、不按名称或代码推断，并给出入口。文案按构建诚实：没有 `VITE_FLIGHT_MAP_STYLE_URL` 的构建不写“地图”。
- 样式只用令牌（`airport-map.test.ts` 扫描 `src/components` 禁止硬编码色值），1280 与 390 宽度都无横向滚动。

### 测试

- 单元：`route.test.ts`（单入口地址、旧链接只读、`routeUrl` 写干净地址）、`directory.test.ts`、`directory-search.test.ts`（一个框的分流规则，地址与表单互相还原）、`directory-watch.test.ts`（哪些读取失败要重新探测）、`pilot-link.test.ts`（只按源编号匹配；同名、同码、已关闭、非法编号、截断兜底的二次校验）、`bff-query.test.ts`（`sourceId` 透传）、`bff-directory-query.test.ts`（线上形态、匿名、状态与错误码映射、旧 BFF 的 404 是“未提供”、探测的超时与中止）。
- mock E2E（合成服务，同一份默认构建，桌面与手机各一遍，**不代表真实链路**）：`tests/directory.spec.ts`（目录作答时的页面规则：连续搜索与后退/刷新、范围、分页、条件交集、令牌过期、详情、试点入口的正/负样本、试点服务故障隔离）与 `tests/directory-discovery.spec.ts`（发现与降级：只有两个 Tab；`READY` 与五类降级各自的原因文案与范围说明；绝不显示零结果；首屏只有一个加载态；重新检查不卸载、不清空输入、连点只探测一次；`?dir=` 深链在非 `READY` 时的诚实页面；开放之后又不能作答时落回试点、偶发失败不切走；目录脚本下载失败或卡住；试点/航司/周边不等待探测）。合成服务有 128 个默认范围记录、137 个全部记录，其中含试点链接的正样本与四类干扰记录（同名不同号、同 IATA 不同号、以试点 ICAO 为 ident、同号但已关闭）。
- 真实链路：`TestFlightBrowserChain` 只构建**一份**生产页面（只设 `VITE_API_BASE_URL`），测试前端（Go 编写的网关替身）按控制地址把 API 来源切换到不同的真实后端：目录就绪、未配置、损坏的版本、没有该方法的旧 BFF，以及连接被重置、探测不应答；`directory-real.spec.ts` 在同一份构建上验证这些状态与来回切换，并覆盖默认/全部范围、分页走完、条件交集、候选、关闭与无代码记录、详情与真实 `NOT_FOUND`、令牌过期（真实服务拒绝被改动查询的令牌，真实 BFF 映射为 `ABORTED`）、匿名（预置给 API 主机的 Cookie 从未发送，探测本身也匿名且正常情况下每次加载一次），以及 flight 停服后的诚实降级。真实链路的试点夹具与目录夹具没有共同的源编号，所以那里断言的是“没有记录凭空声称有试点页”。
- 预览验收（`TestFlightPreviewAcceptance`，真实开放数据）：无目录配置，验证入口落到试点、范围提示与匿名性不变。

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
npm run test:flight                     # 单元测试：搜索分类、单入口路由与旧链接、一个框的分流、试点链接（source_id）、当地时间、官方链接表、同城/区域分组与直线距离、构建门、机场/航司/目录 BFF 客户端（假 fetch）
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

- **单元测试**（离线）：`src/lib/*.test.ts`。`route.test.ts` 覆盖单入口地址（目录地址就是机场视图、旧 `?view=directory` 只读、`routeUrl` 写干净根路径）；`directory-search.test.ts` 覆盖一个框的分流（代码进代码条件、其余进关键词条件、字段里的代码优先）与地址、表单的互相还原；`directory-watch.test.ts` 覆盖哪些读取失败要重新探测；`pilot-link.test.ts` 覆盖只按源编号匹配（同名、同 IATA/ICAO、已关闭、非法编号、截断兜底的二次校验）；`bff-query.test.ts` 用假 `fetch` 验证真实生成客户端的线上形态：请求落在 BFF 绝对地址的两个方法上、`credentials: "omit"`、没有 Cookie/Authorization/CSRF/用户头，`sourceId` 原样透传，应答映射（未设置的可选日期与版本保持未设置、`unknown` 时区保持 `unknown`），以及 `NOT_FOUND`、`INVALID_ARGUMENT`、`UNAVAILABLE` 与其他错误、网络失败、残缺应答的区分。
- **mock E2E**（`apps/flight/tests/*.spec.ts`，离线）：桌面和手机两个视口（`layout.spec.ts` 另外逐个页面与状态检查无横向滚动、页面确实取令牌色、不请求外部字体或脚本），对合成服务验证全部页面交互；合成服务由 `window.__flightFake` 在页面加载前操控（失败 N 次、持续不可用、延迟、降低结果上限、去掉来源），时间用 Playwright 时钟固定为 2026-12-10 08:00 UTC。另有 `airline.spec.ts` 覆盖航司：机场/航司切换、IATA 与 ICAO 代码和名称搜索、地址改写、未知值（未知/未提供/无证据）、有证据的值与来源链接、样本提示、空结果、不可用后重试、未配置、截断、匿名（无 Cookie、只有同源静态请求）。机场部分覆盖 HKG / `hkg` / VHHH / 带空白的 `vhhh` 与地址里两种代码同一详情，非法代码不发请求，名称/城市/大小写搜索，列表、返回、截断提示，目录没有、不可用及重试、加载态，位置、时区与当地时间（含时钟走时）、两个日期、未知值、无来源，官方链接，不登录（只有同源静态请求、无 Cookie）与手机无横向滚动。合成服务默认 `directory: "ready"`，所以面向试点列表的用例显式把目录设为未配置（这正是降级时读者看到的样子），目录本身的状态在 `directory-discovery.spec.ts` 里逐个覆盖。**这些用的是合成数据，不代表真实链路。**
- **地图 E2E**（离线，`tests/map.spec.ts`，另有 `tests/nomap.spec.ts`）：`playwright.config.ts` 构建两份测试模式产物，一份不设 `VITE_FLIGHT_MAP_STYLE_URL`（端口 4179，输出 `dist`），一份设为保留名 `https://tiles.example.test/styles/liberty`（端口 4180，输出 `dist-map`，由 `FLIGHT_OUT_DIR` 指定）；地图规格只跑第二份，桌面 1280 与手机 390（带触屏）各一遍，样式主机的每个请求都由规格自己应答（`tests/map-serve.ts`），不碰真实地图服务。
  - 未启用（`nomap.spec.ts`）：机场页没有地图区块、没有 canvas，所有请求只在页面自己的 origin，没有 MapLibre chunk；构建出的文件里没有 `maplibre`、署名或样式地址。
  - 启用（`map.spec.ts`）：地图渲染且以机场所在瓦片为中心、署名三个链接与文案、MapLibre 默认署名控件关闭、“机场参考点”说明、`aria-label` 与键盘说明；键盘放大到 13 级为止，请求的瓦片层级最大 13；触屏启用 `cooperativeGestures`、鼠标不启用；样式主机上预置了 Cookie，规格证明没有任何请求带 Cookie/Authorization（并用 `credentials: include` 的对照请求证明检测有效），且除页面 origin 与样式主机外没有第三个主机；无 WebGL 2（注入 `getContext("webgl2") → null`）显示说明、零样式/瓦片请求、不下载地图脚本、署名与文字详情仍在、无横向滚动；WebGL 上下文丢失、样式失败（503 与连接中断）、TileJSON 失败、全部瓦片失败都显示错误与重试，重试后恢复；样式始终不应答时 15 秒后显示“加载得比较慢”（Playwright 时钟快进）；框的描边、底色、圆角与标记颜色取自令牌并随浅/深色变化；两种宽度下加载中与已绘制状态都没有横向滚动；搜索页与航司页不请求样式主机、不加载地图。
  - 真实 OpenFreeMap 样式的外观不在自动化范围内，需要手动在浏览器里检查（与 `apps/maps` 相同）。
- **同城 / 区域机场 E2E**（离线，`tests/peers.spec.ts`，无地图构建，1280 与 390 各一遍；`map.spec.ts` 另在“无 WebGL 2”和“样式失败”两种降级下断言列表仍完整）：合成服务有 6 个机场，`window.__flightFake` 新增 `moreAirports`（再提供 MFM、PEK、PKX、PVG、SHA、NRT、HND、ICN、GMP）、`badCoordinates`（某些机场的纬度越界）、`hideCodes`（目录里没有某些机场）与 `failCodes`（某些机场的 `GetAirport` 不可用）。覆盖：6 站目录下 HKG 只列 SZX、CAN 且不出现 MFM、请求恰为 `GetAirport` HKG/SZX/CAN/MFM；完整目录下 HKG 列 MFM、SZX、CAN 并带距离与免责说明；北京、上海、东京、首尔与大湾区各成员互为候选且顺序固定；ICAO 地址；同组成员全部缺席；无分组机场（SIN、TPE、ZZA）无候选、无额外请求；候选或自身坐标无效时“距离未知”；点击候选、Back/Forward 与从搜索进入的历史链、修饰键点击；成员读取失败显示重试且不当作“没有”，重试后恢复；加载态；只有同源请求且没有地图块。
- **真实链路冒烟**（`TestFlightBrowserChain`，`apps/flight/tests/real-stack/`）：目录状态由 Go 测试前端按控制地址切换（就绪 / 未配置 / 损坏版本 / 无该方法的旧 BFF / 连接重置 / 探测不应答），`directory-real.spec.ts` 在同一份构建上验证每个状态的文案与降级、重新检查与刷新两个方向的切换、`?dir=` 深链、默认与全部范围、分页、条件交集、候选、关闭与无代码记录、真实 `NOT_FOUND`、令牌过期与匿名；试点列表相关的用例先把后端切到未配置（与真实降级一致），并在每个用例后恢复就绪。Go 起真实 BFF → 签名内网 gRPC（h2c）→ flight 的本地目录（导入器的 golden 夹具，不需要数据库、usersrv 或 OzID），用保留测试域名在 HTTPS 前端后面提供用 `VITE_API_BASE_URL` 构建的页面；Chromium 匿名访问：浏览器带一个预置给 API 主机的 Cookie，验证它从未被发送；HKG、`vhhh`、`VHHH` 落在同一记录（名称、坐标、`Asia/Hong_Kong`、OurAirports 来源、版本、资料日期与下载日期）、官方链接出现且页面不请求官网，真实 `NOT_FOUND` 显示为无匹配，名称/城市搜索，非法地址不发请求；航司部分用仓库里提交的真实种子（23 家）走同一链路：切换、CX/CPA/带空白的 `cpa` 落在同一条国泰航空记录、运营模式与集团带来源显示、没有核对过的枢纽仍是“未提供”，国航的运营模式与香港航空的集团保持未知、名称搜索、真实 `NOT_FOUND` 显示为无匹配、样本提示、匿名且只调两个航司方法。随后停掉 flight，BFF 的 `/readyz` 仍为 200，机场与航司页面都显示“暂不可用”而不是“没有”，重试仍诚实。桌面与手机各一遍。需要 node、工作区依赖与 Playwright 的 Chromium，只在 `FLIGHT_BROWSER_E2E=1` 时运行；CI 的 `flight-browser` 任务要求它通过且不允许跳过。
- 不在范围内：本仓库没有为它跑真实网关（Nginx/Caddy）检查，也没有线上域名；官方出港页只验证链接本身，不请求官网。

## 构建与发布模板

- `deploy/flight-web/Dockerfile` 与 `default.conf.template`：静态站点镜像，必须传 `VITE_API_BASE_URL` 构建参数（没有默认值，缺失或不合格则构建失败）；Nginx 只提供静态文件，没有 `/api` 代理。镜像清单 `.github/docker-images.json` 用保留示例地址把它作为“构建检查”登记（`flight-web`，与 metro-web 等同类），`internal/release/publish_matrix_test.go` 的 `publishedMatrix` 同步登记。**没有**加入 `compose.stack.example.yaml`、K8s 示例或反向代理示例，也不启用任何线上部署；opt-in 的预览叠加示例（`deploy/flight/compose.preview.example.yaml`，按绝对 BFF 地址就地构建页面、不发布端口）、独立 `flight` 服务镜像与端到端验收见 [机场查询预览](preview.md)。真实部署必须以目标环境 BFF 的绝对地址重新构建，不能直接使用发布的示例镜像。`scripts/flight-image-smoke.sh`（CI 的 `flight-images`）把页面镜像作为容器运行并检查：缺地址、相对路径与非回环 `http` 的构建失败，包内有示例地址且没有合成数据，页面与详情地址可访问，没有同源 `/api`。
- Cloudflare Pages 配方与其他静态应用相同：根目录留空、构建命令 `npm run build:flight`、输出目录 `apps/flight/dist`、`NODE_VERSION=24`；构建时变量 `VITE_API_BASE_URL` 填 BFF 的绝对公开地址，页面所在 origin 要被 BFF 的 `cors_allowed_origins` 接受。本变更不改任何 Pages 项目或线上配置。
- CI：`frontend` 的 `flight` 任务（只在本应用或它使用的包变化时运行，见 [CI 的运行范围](../monorepo.md#ci-的运行范围)；`packages/map-core` 的单元测试与类型检查在 `shared-packages` 任务）运行单元测试、BFF 构建（及产物不含合成数据）、构建门断言、地图构建门（未设置时产物不含地图代码，合法地址能构建，非法地址使构建失败并点名变量）和 mock E2E（无地图与保留名样式主机两份）；`flight-browser` 任务运行真实链路冒烟（不启用地图）。`flight-web` 镜像是示例构建检查，不带地图变量，因此没有地图代码。

## 当前限制

- 试点机场目录之外，全球目录是否开放由后端决定（需要只读版本目录，无需改页面构建），上线前置条件见 [机场查询预览](preview.md#全部机场目录预览与上线前置条件)。搜索是子串匹配，没有拼音、重音折叠或相关度排序；试点页面没有分页，只有上限，全球目录页面分页。一个搜索框的代码判定沿用试点规则（3 个字母为 IATA、3–4 位为 ICAO），所以像 “hong” 这样的四字母词会先当代码查；查不到时页内提供一次点击的“按名称或城市再找一次”，不自动改写。
- 试点入口只在两个目录共享同一个上游源编号时出现；两个快照的编号体系不同（或试点记录缺 IATA 码、目录记录已关闭）时不显示，这是有意的：宁可没有入口，也不凭名称或重复代码猜。试点索引只在目录作答时请求，成功后不再请求（上限 100 站），将来试点超过 100 站时只有目录详情页会做一次单条回退查询。
- 官方出港板链接只有 HKG、SIN、NRT、TPE、MFM 五条，靠人工核对维护。
- 机场地图只有一个参考点，没有航站楼、跑道、轨道，也没有同城 / 区域机场的多点展示（列表与直线距离已有，见上；地图多点、点击标注切换与 `fitBounds` 是下一阶段）；同城 / 区域分组只有人工维护的五组，其他机场没有对照，分组不代表航线、改签或地面交通；没有离线或备用底图，样式主机不可用时只显示错误与重试；`apps/maps`、`apps/trip-map` 尚未迁移到 `packages/map-core`；真实样式主机的外观、CORS 与瓦片可用性只能在部署方自己的环境里验证，本仓库没有真实瓦片域名。
- 航司只有 23 家的查询样本：16 家有运营模式、19 家有集团（都带官方来源与核对日期，见 [航司目录种子](airline-catalog.md#运营模式与集团)），其余显示“未知”或“未提供”，枢纽目前全部未提供；不含航班号、票价或评分。
- 没有真实网关（Nginx/Caddy）与线上域名的验证，没有部署，页面保持 `noindex`；预览验收（[机场查询预览](preview.md)）用保留示例域名在本机完成，其中的 HTTPS 前端是 Go 编写的替身。
