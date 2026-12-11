# 机场查询 Web（apps/flight）

`apps/flight`（包名 `@kongken/flight`）是 flight 业务的独立前端，需求见 [kongken/mono#141](https://github.com/kongken/mono/issues/141)：不登录，按机场代码、名称或服务城市查找，打开机场详情（位置、已核对时区与当地时间、来源和日期、官方出港板入口）。

**当前状态：已接 BFF 的匿名机场查询（[#140](https://github.com/kongken/mono/issues/140) 已合入），没有部署。** 页面用 `@kongken/api-client` 生成的 `bff.flight.v1.AirportService` 客户端调用配置的 BFF 绝对地址；仓库里没有线上配置，也没有启用任何部署：`flight-web` 镜像只是用保留示例地址构建的构建检查，不是可部署产物。合成数据只存在于测试构建。

## 当前已实现

- Vite + React 应用，只复用 `@kongken/ui` 与 `@kongken/api-client`，不 import 其他 `apps/*`，不依赖账号、OzID 或 `@kongken/account`；没有登录入口、令牌，也不直连 flight。
- 搜索与路由（状态都在查询串，静态托管不需要重写规则）：`/` 浏览试点机场；`/?q=…` 搜索；`/?airport=HKG` 机场详情。
  - 去首尾空白并折叠空白；超过 100 个字符本地拒绝，不发请求；地址里格式不对的代码也不发请求。
  - 3 个字母按 IATA、3 到 4 位字母或数字按 ICAO，走 `GetAirport`（大小写不敏感）。目录收录则直接进详情，并把地址改写为 IATA 码，**HKG 与 VHHH 落在同一详情**；`NOT_FOUND` 时再按名称/城市 `ListAirports`（“Sing”之类的片段也能搜到）。其余输入直接 `ListAirports`。空输入列出试点机场。
  - 名称与城市搜索是英文子串匹配，沿用服务的稳定排序、结果上限和 `total_matches` / `truncated`（被截断时显示“共 N 个匹配，只显示前 M 个”）。
- 三种结果分开处理：目录没有（无匹配或代码未收录，文案强调“没收录不代表机场不存在、不代表有航线”）、服务暂不可用（可重试，不当作“没有”）、这个构建没有配置机场服务（不用别的数据代替）。
- 详情：IATA/ICAO、名称、服务城市、国家或地区、经纬度（符号决定南北/东西）、IANA 时区与时区来源、按该时区换算并持续更新的当地时间（含 UTC 偏移）、资料来源（名称、许可）、**资料日期**（上游资料对应的日期）、版本、**下载日期**（单独标注“不是机场资料的生效日期”）。时区为 `unknown` 或浏览器不认识时，时区和当地时间都写“未知”，不按国家或坐标推断；其他缺失值写“未提供”；没有来源名称时明确写出，不装作已核对。
- 官方出港板：`src/lib/official-links.ts` 里一张按 IATA 码索引的小表，目前只有 HKG（香港机场管理局官网的客运航班出港页，2026-12-10 人工打开核对，地址见该文件）。有链接才显示，新窗口打开且带 `noopener noreferrer`；页面只导航，不抓取、不嵌入（没有 iframe）、不显示实时航班。没有核对过的机场不显示链接。新增条目前要人工打开页面确认是机场自己的出港页，并更新核对日期；链接地址只写在源码里，不写进文档（文档里的网址受仓库的保留名称检查约束）。
- 不做地图底图、账号、评分或航班号查询；目录收录某机场不能用来证明航线存在。

## 数据源与构建门

页面只依赖只读端口 `AirportQuery`（`src/lib/query.ts`：`getAirport`、`listAirports`），页面类型是应用自己的（`src/lib/airport.ts`）。有两个实现，由构建选定（`src/lib/source-gate.ts`，有单元测试）：

| 来源 | 选择方式 | 说明 |
| --- | --- | --- |
| `bff`（默认） | 不设 `VITE_FLIGHT_SOURCE`，**必须**设 `VITE_API_BASE_URL` | `src/lib/bff-query.ts`：生成的 `AirportService` Connect 客户端 |
| `test-fixture` | 显式 `VITE_FLIGHT_SOURCE=test-fixture` | `src/test-support/synthetic-query.ts`：测试用合成机场，页面有“测试模式”横幅，机场名以 `Synthetic` 开头 |

- **生产构建必须有有效的 BFF 地址**：绝对 `https` URL（带不带路径如 `/api` 都可以，不能有账号、查询串或片段；`http` 只接受 `localhost`/`127.0.0.1`/`[::1]`）。缺失、相对路径（含 `/`、`/api`）、`http`（非回环）或格式不对，构建直接失败并点名 `VITE_API_BASE_URL`，**不会回落到合成数据**。开发服务器可以省略地址：用自带的 `/api` 代理转到本地 BFF（`FLIGHT_DEV_BACKEND`，默认 `http://127.0.0.1:18081`），也不是合成数据。
- 合成实现只在 `__FLIGHT_SOURCE__ === "test-fixture"` 的分支里动态 `import`，BFF 构建的产物里不包含合成机场、测试钩子（`window.__flightFake`）或测试模式横幅；CI 对 BFF 构建的产物做了字符串检查，并断言缺地址的构建会失败。
- 浏览器只请求配置的 BFF 绝对地址上的两个方法（`<base>/bff.flight.v1.AirportService/GetAirport|ListAirports`），每个请求都是 `credentials: "omit"`：不发 Cookie，不加 Authorization、CSRF 或用户头，不伪造身份，也没有 OzID 依赖。该地址属于 BFF 的 CORS 白名单要求：页面所在 origin 要在 BFF 的 `cors_allowed_origins` 里（见 [BFF](../bff.md#匿名机场目录flight)）；本仓库不改线上白名单。
- 错误码映射：`NOT_FOUND` → 目录里没有；`INVALID_ARGUMENT` → 参数格式不对；`UNAVAILABLE`、`RESOURCE_EXHAUSTED`、超时、网络失败、不是契约的应答（缺机场记录或目录信息）→ 暂不可用，可重试。每次调用最长等待 9 秒（BFF 自己最迟 10 秒）。

## 命令

```sh
npm run dev:flight                      # 开发服务器（5176；默认经 /api 代理连本地 BFF）
npm run test:flight                     # 单元测试：搜索分类、当地时间、官方链接表、构建门、BFF 客户端（假 fetch）
VITE_API_BASE_URL=https://api.example.com/api npm run build:flight   # BFF 构建（示例地址；缺地址会失败）
VITE_FLIGHT_SOURCE=test-fixture npm run build:flight                 # 测试模式构建（合成机场）
npm run test:e2e:flight                 # 构建测试模式产物并跑 Playwright（桌面 1280 与手机 390 两个视口）
FLIGHT_BROWSER_E2E=1 go test ./internal/e2e -run '^TestFlightBrowserChain$' -count=1 -v   # 真实浏览器 → BFF → flight 目录
```

根目录的 `npm run build` 仍只构建 trip-map；`npm test` 会包含 flight 的单元测试。

## 测试

- **单元测试**（离线）：`src/lib/*.test.ts`。`bff-query.test.ts` 用假 `fetch` 验证真实生成客户端的线上形态：请求落在 BFF 绝对地址的两个方法上、`credentials: "omit"`、没有 Cookie/Authorization/CSRF/用户头，应答映射（未设置的可选日期与版本保持未设置、`unknown` 时区保持 `unknown`），以及 `NOT_FOUND`、`INVALID_ARGUMENT`、`UNAVAILABLE` 与其他错误、网络失败、残缺应答的区分。
- **mock E2E**（`apps/flight/tests/*.spec.ts`，离线）：桌面和手机两个视口，对合成服务验证全部页面交互；合成服务由 `window.__flightFake` 在页面加载前操控（失败 N 次、持续不可用、延迟、降低结果上限、去掉来源），时间用 Playwright 时钟固定为 2026-12-10 08:00 UTC。覆盖 HKG / `hkg` / VHHH / 带空白的 `vhhh` 与地址里两种代码同一详情，非法代码不发请求，名称/城市/大小写搜索，列表、返回、截断提示，目录没有、不可用及重试、加载态，位置、时区与当地时间（含时钟走时）、两个日期、未知值、无来源，官方链接，不登录（只有同源静态请求、无 Cookie）与手机无横向滚动。**这些用的是合成数据，不代表真实链路。**
- **真实链路冒烟**（`TestFlightBrowserChain`，`apps/flight/tests/real-stack/`）：Go 起真实 BFF → 签名内网 gRPC（h2c）→ flight 的本地目录（导入器的 golden 夹具，不需要数据库、usersrv 或 OzID），用保留测试域名在 HTTPS 前端后面提供用 `VITE_API_BASE_URL` 构建的页面；Chromium 匿名访问：浏览器带一个预置给 API 主机的 Cookie，验证它从未被发送；HKG、`vhhh`、`VHHH` 落在同一记录（名称、坐标、`Asia/Hong_Kong`、OurAirports 来源、版本、资料日期与下载日期）、官方链接出现且页面不请求官网，真实 `NOT_FOUND` 显示为无匹配，名称/城市搜索，非法地址不发请求；随后停掉 flight，BFF 的 `/readyz` 仍为 200，页面显示“暂不可用”而不是“没有”，重试仍诚实。桌面与手机各一遍。需要 node、工作区依赖与 Playwright 的 Chromium，只在 `FLIGHT_BROWSER_E2E=1` 时运行；CI 的 `flight-browser` 任务要求它通过且不允许跳过。
- 不在范围内：本仓库没有为它跑真实网关（Nginx/Caddy）检查，也没有线上域名；官方出港页只验证链接本身，不请求官网。

## 构建与发布模板

- `deploy/flight-web/Dockerfile` 与 `default.conf.template`：静态站点镜像，必须传 `VITE_API_BASE_URL` 构建参数（没有默认值，缺失或不合格则构建失败）；Nginx 只提供静态文件，没有 `/api` 代理。`docker-publish.yml` 用保留示例地址把它作为“构建检查”登记（`flight-web`，与 metro-web 等同类），`internal/release/publish_matrix_test.go` 的 `publishedMatrix` 同步登记。**没有**加入 `compose.stack.example.yaml`、K8s 示例或反向代理示例，也不启用任何线上部署；opt-in 的预览叠加示例（`deploy/flight/compose.preview.example.yaml`，按绝对 BFF 地址就地构建页面、不发布端口）、独立 `flight` 服务镜像与端到端验收见 [机场查询预览](preview.md)。真实部署必须以目标环境 BFF 的绝对地址重新构建，不能直接使用发布的示例镜像。`scripts/flight-image-smoke.sh`（CI 的 `flight-images`）把页面镜像作为容器运行并检查：缺地址、相对路径与非回环 `http` 的构建失败，包内有示例地址且没有合成数据，页面与详情地址可访问，没有同源 `/api`。
- Cloudflare Pages 配方与其他静态应用相同：根目录留空、构建命令 `npm run build:flight`、输出目录 `apps/flight/dist`、`NODE_VERSION=24`；构建时变量 `VITE_API_BASE_URL` 填 BFF 的绝对公开地址，页面所在 origin 要被 BFF 的 `cors_allowed_origins` 接受。本变更不改任何 Pages 项目或线上配置。
- CI：`frontend` 任务运行单元测试、BFF 构建（及产物不含合成数据）、构建门断言和 mock E2E；`flight-browser` 任务运行真实链路冒烟。

## 当前限制

- 只有 BFF 提供的试点机场目录，不承诺全球覆盖；搜索是英文子串匹配，没有拼音、重音折叠或相关度排序；结果没有分页，只有上限。
- 官方出港板链接只有 HKG 一条，靠人工核对维护。
- 没有真实网关（Nginx/Caddy）与线上域名的验证，没有部署，页面保持 `noindex`；预览验收（[机场查询预览](preview.md)）用保留示例域名在本机完成，其中的 HTTPS 前端是 Go 编写的替身。
