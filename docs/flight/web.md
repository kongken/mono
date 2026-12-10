# 机场查询 Web（apps/flight，第一阶段）

`apps/flight`（包名 `@kongken/flight`）是 flight 业务的独立前端，需求见 [kongken/mono#141](https://github.com/kongken/mono/issues/141)：不登录，按机场代码、名称或服务城市查找，打开机场详情（位置、已核对时区与当地时间、来源和日期、官方出港板入口）。

**当前状态：第一阶段，仅测试模式，尚未联调，没有部署。** 页面只会用应用内的合成机场回答；真实链路（浏览器 → BFF → 内网 flight）依赖 [#140](https://github.com/kongken/mono/issues/140)，合并之前不存在，也没有任何公开路由、镜像、Pages 项目或线上配置。

## 当前已实现

- Vite + React 应用，只复用 `@kongken/ui`，不 import 其他 `apps/*`，不依赖账号、OzID、`@kongken/account` 或 `@kongken/api-client`；没有 Cookie、令牌，只请求自己的静态文件。
- 搜索与路由（状态都在查询串，静态托管不需要重写规则）：`/` 浏览试点机场；`/?q=…` 搜索；`/?airport=HKG` 机场详情。
  - 去首尾空白并折叠空白；超过 100 个字符本地拒绝，不发请求。
  - 3 个字母按 IATA、3 到 4 位字母或数字按 ICAO，走 `GetAirport`（大小写不敏感）。目录收录则直接进详情，并把地址改写为 IATA 码，**HKG 与 VHHH 落在同一详情**；`NOT_FOUND` 时再按名称/城市 `ListAirports`（“Sing”之类的片段也能搜到）。其余输入直接 `ListAirports`。空输入列出试点机场。
  - 名称与城市搜索是英文子串匹配，沿用服务的稳定排序、结果上限和 `total_matches` / `truncated`（被截断时显示“共 N 个匹配，只显示前 M 个”）。
- 三种结果分开处理：目录没有（无匹配或代码未收录，文案强调“没收录不代表机场不存在、不代表有航线”）、服务暂不可用（可重试，不当作“没有”）、这个构建没有配置机场服务（不用别的数据代替）。
- 详情：IATA/ICAO、名称、服务城市、国家或地区、经纬度（符号决定南北/东西）、IANA 时区与时区来源、按该时区换算并持续更新的当地时间（含 UTC 偏移）、资料来源（名称、许可）、**资料日期**（上游资料对应的日期）、版本、**下载日期**（单独标注“不是机场资料的生效日期”）。时区为 `unknown` 或浏览器不认识时，时区和当地时间都写“未知”，不按国家或坐标推断；其他缺失值写“未提供”；没有来源名称时明确写出，不装作已核对。
- 官方出港板：`src/lib/official-links.ts` 里一张按 IATA 码索引的小表，目前只有 HKG（[香港国际机场出港](https://www.hongkongairport.com/en/flights/departures/passenger.page)，2026-12-10 人工打开核对）。有链接才显示，新窗口打开且带 `noopener noreferrer`；页面只导航，不抓取、不嵌入（没有 iframe）、不显示实时航班。没有核对过的机场不显示链接。新增条目前要人工打开页面确认是机场自己的出港页，并更新核对日期。
- 不做地图底图、账号、评分或航班号查询；目录收录某机场不能用来证明航线存在。

## 数据源与“不会回落到合成数据”

页面只依赖只读端口 `AirportQuery`（`src/lib/query.ts`：`getAirport`、`listAirports`，语义对齐 #140 的 `bff.flight.v1.AirportService`），页面类型是应用自己的（`src/lib/airport.ts`），**没有复制或手写生成契约**，也没有在 BFF 里建任何路由。

合成实现 `src/test-support/synthetic-query.ts` 只在构建显式要求时才进入产物：

- `VITE_FLIGHT_SOURCE=test-fixture` 是目前唯一接受的值；生产构建（`vite build`）不设置它、或设置其他值，**构建直接失败**并说明原因（`src/lib/source-gate.ts`，有单元测试）。开发服务器可以省略，默认也是合成源。
- 合成实现只在 `__FLIGHT_SOURCE__ === "test-fixture"` 的分支里动态 `import`，构建产物据此裁剪；对一个“非合成”构建做过一次性验证，产物里没有合成数据、测试钩子或测试模式横幅（该检查用临时配置做的，没有留在仓库里，因为真实源还不存在）。
- 合成源的页面顶部有“测试模式：合成数据，尚未接入真实机场服务”横幅，机场名都以 `Synthetic` 开头，来源写“合成测试数据（不是真实机场目录）”，`index.html` 带 `noindex`。
- 一个没有配置机场服务的包（将来可能出现）显示“这个版本没有配置机场服务”，不会用别的数据代替。

## 命令

```sh
npm run dev:flight                      # 开发服务器（5176，合成源）
npm run test:flight                     # 单元测试：搜索分类、当地时间、官方链接表、构建门
VITE_FLIGHT_SOURCE=test-fixture npm run build:flight   # 测试模式构建（缺少该变量会失败）
npm run test:e2e:flight                 # 构建测试模式产物并跑 Playwright（桌面 1280 与手机 390 两个视口）
```

根目录的 `npm run build` 仍只构建 trip-map；`npm test` 会包含 flight 的单元测试。

## 测试

全部离线。Playwright（`apps/flight/tests/`）对合成服务做桌面和手机两个视口的验证，合成服务由 `window.__flightFake` 在页面加载前操控（失败 N 次、持续不可用、延迟、降低结果上限、去掉来源），时间用 Playwright 时钟固定为 2026-12-10 08:00 UTC：

- HKG、`hkg`、VHHH、带空白的 `vhhh` 与地址里的 ICAO/IATA 都落在同一个 HKG 详情；非法代码不发请求；
- 名称、城市、大小写搜索，按 IATA 排序，列表点开详情后“返回搜索”，被截断提示，100 字符上限；
- 目录没有（含不收录的代码，先 `GetAirport` 再 `ListAirports`）、服务不可用及重试（搜索页与详情页）、加载状态；
- 位置、时区与当地时间（含跨时区与时钟走时）、两个日期、未知值、无来源；
- HKG 与 VHHH 都有香港机场官方出港链接（新窗口、`noopener noreferrer`、没有 iframe、页面不请求官网）；未核对的机场没有链接；
- 不登录：只有同源静态请求、没有 Cookie、没有登录入口；手机视口没有横向滚动。

## 尚未做（#140 合并之后）

1. 把 `AirportQuery` 的真实实现接到 `@kongken/api-client` 生成的 `bff.flight.v1.AirportService` Connect 客户端（`createConnectTransport`，`credentials: "omit"`，BFF 绝对地址 `VITE_API_BASE_URL`；前端不含令牌、OzID 依赖，也不直连 flight），错误码映射：`NOT_FOUND` → `not_found`、`INVALID_ARGUMENT` → `invalid`、`UNAVAILABLE` 与其他 → `unavailable`。
2. 在 `source-gate.ts` 与 `src/lib/source.ts` 增加真实源的取值（构建要求绝对 `VITE_API_BASE_URL`，缺失即失败），保留“不显式选择就不构建”的规则；合成源只留给测试。
3. 增加真实链路 E2E（匿名浏览器 → BFF → 签名内网 gRPC → 本地目录，HKG 与 VHHH 相同、搜索、空结果、停掉 flight 时 `UNAVAILABLE` 而 BFF `/readyz` 正常）、独立构建部署（`deploy/flight-web/`、镜像矩阵、Pages 配方）与对应 CI，并更新 [flight 服务](service.md)、`docs/bff.md` 与本文档。联调之前不要把它标成已上线。
