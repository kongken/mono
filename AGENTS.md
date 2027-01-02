# 项目协作说明

本仓库（`kongken/mono`）是多产品 monorepo：每个产品有自己的前端应用 `apps/<产品>`、业务服务 `internal/<产品>`、浏览器契约 `proto/bff/<产品>/v1` 与产品文档 `docs/<产品>/`；账号、会话与公网入口（BFF）由各产品共用。当前有两个产品：「山海足迹」（目录名 `trip-map`，后端业务服务名 `tripmap`）和「地铁足迹」（`metro`，可选）；另有独立的静态地图 Web App「Oz 地图」（`apps/maps`，没有后端、账号或 API Key，见 [Oz 地图功能描述](docs/maps/features.md)），另有独立的纯前端城市经营原型（`apps/city-operator`，Phase 0，没有后端、账号或 API Key，见 [城市经营原型规格](docs/city-operator/spec.md)），另有可选的邮箱产品 OzMail（目录名 `mail`，用户端 `apps/mail`、后端 `internal/mail`，由 Google Workspace 承载，见 [OzMail 规格](docs/mail/spec.md)），以及跨产品的用户中心 OzID（`apps/ozid`，没有自己的业务服务，只调用 BFF，见 [OzID 功能描述](docs/ozid/features.md)）和统一管理控制台（`apps/admin`，只调用 BFF，只在来源白名单内提供页面，见 [控制台功能描述](docs/admin/features.md)）。

山海足迹是中国旅行地图 WebApp，前端使用 React、Vite、TypeScript 和 shadcn/ui；后端沿用 neo-box 的 Go、Butterfly、Gin、ConnectRPC、Ent，基础设施使用 PostgreSQL、Redis 和 S3（S3 只由内部文件服务 filesrv 访问，业务服务只保存不透明的 `file_ref`）。保持中文旅行手账风格，以省份探索和城市足迹记录为核心。

## 按任务读取文档

- 修改用户可见功能或交互前，阅读 [功能描述](docs/trip-map/features.md)，确认现有规则和验收场景。
- 修改存储、备份、行政区域或地图绘制前，阅读 [数据与地图说明](docs/trip-map/data-and-maps.md)，确认兼容性和边界数据限制。
- 修改后端启动、接口、数据库 schema、Redis 或 S3 前，阅读 [后端初始化说明](docs/backend.md)；涉及文件、照片或附件的存取、认领与清理前，阅读 [ADR 0003](docs/adr/0003-filesrv-internal-file-service.md)。
- 查找文档入口和维护方式时，阅读 [文档索引](docs/README.md)。运行命令以 `package.json` 为准，启动说明见根目录 `README.md`。

## 实现约定

- 复用 `packages/ui/src/` 中的 shadcn 组件（在 `apps/trip-map` 内引用为 `@kongken/ui/button` 等），图标使用 `@phosphor-icons/react`，沿用现有浅色、绿色主题和响应式布局。
- 全国地图、省内地图与目的地列表使用一致的区域 ID；台湾补充区域使用 `tw-` 前缀。区域名称用于展示，ID 用于识别。
- 省份独立标记与城市足迹分别存储。统计中的已探索省份取两者并集；移除一类记录时保留另一类记录。
- 地图使用随项目分发的 GeoJSON；默认保持运行时无需第三方地图请求或 API Key。联网底图是显式启用的可选能力（OSM、服务端代理的 Mapbox，或构建时配置的 OpenFreeMap 矢量底图，见 [数据与地图说明](docs/trip-map/data-and-maps.md)；矢量底图失败时回退 PNG，PNG 失败时仍可用离线 SVG），Mapbox token 只留在 tripmap 配置，不进入前端。
- 更改存储结构或区域索引时，处理已有足迹的兼容或迁移，避免将旧数据直接当作空数据覆盖。

- 前端是 npm workspaces monorepo，细节见 [前后端 monorepo 布局](docs/monorepo.md)：`apps/<应用>` 是可独立构建部署的前端应用（当前有 `apps/trip-map`、`apps/metro`、`apps/ozid`、`apps/admin`、`apps/homepage`、`apps/maps`、`apps/pulsegrid`、`apps/city-operator` 与 `apps/mail`，包名 `@kongken/trip-map`、`@kongken/metro`、`@kongken/ozid`、`@kongken/admin`、`@kongken/homepage`、`@kongken/maps`、`@kongken/pulsegrid`、`@kongken/city-operator`、`@kongken/mail`），`packages/` 放跨应用或前后端共用的代码和数据（`ui`、`api-client`、`geo-data`、`fixtures`、`account`、`metro-core`、`mail-core`、`map-core`）。应用之间不互相 import，共用部分抽到 `packages/`；只被一个应用使用的代码留在该应用内，出现第二个使用方时再抽出。
- `packages/api-client/src/` 是 `make buf` 的生成目录，`packages/geo-data/data/` 的区域索引与 `internal/tripmap/regions/`、`internal/tripmap/itinerary/` 里的后端副本必须一致，`packages/fixtures/` 是前后端共同验证的夹具；它们的更新方式见 [数据与地图说明](docs/trip-map/data-and-maps.md)。

## 后端约定

- Go module 位于根目录；前端是 npm workspaces（见下节“前端约定”）。一个仓库承载多个后端服务：`cmd/<服务>/` 为入口，业务代码放在 `internal/<业务>/`（tripmap 的 `app/` 装配、`application/` RPC 服务、存储模块和 Ent schema 都在 `internal/tripmap/`），跨服务共享代码放在 `internal/platform/`。
- 业务包之间不互相 import，`internal/platform/` 不依赖任何业务包；只被一个业务使用的代码留在该业务目录，出现第二个使用方时再移入 `internal/platform/`。各服务镜像只复制本服务与 `internal/platform`，越界 import 会使镜像构建失败。
- `flight`（航班数据）是独立业务目录 `internal/flight/`，同样不 import 其他业务：离线程序 `cmd/flight-import-airports` 生成机场目录 JSON，内部服务 `cmd/flight`（只有内网 gRPC 与健康检查，不用数据库、S3 或 BFF 公开路径，默认不部署）加载它并提供查询，契约在 `proto/flight/v1`。修改目录快照的发布、回滚、filesrv 系统制品层（`system_artifacts`，与用户附件隔离）、BFF `/ops/flight/catalog` 或 flight `catalog.mode: managed` 前阅读 [目录快照的受控发布与回滚](docs/flight/catalog-release.md)（flight 不持有 S3 凭证也不 import filesrv 客户端），修改机场导入、诊断或时区映射前阅读 [试点机场目录导入](docs/flight/airport-catalog.md)，修改服务前阅读 [flight 服务](docs/flight/service.md)，修改独立前端 `apps/flight` 前阅读 [机场查询 Web](docs/flight/web.md)（外观取值只在 `apps/flight/src/styles/tokens.css`，风格卡在 `apps/flight/DESIGN.md`，组件里不写色值；机场详情页的地图区块是可选能力，构建变量 `VITE_FLIGHT_MAP_STYLE_URL` 无默认值，未设置时不含任何地图代码，非法值使构建失败，仓库与测试里只用保留名 `tiles.example.test`，见该文档“可选机场地图”），修改 `flight` 镜像、预览配置示例、目录生成/验收脚本或回滚步骤前阅读 [机场查询预览](docs/flight/preview.md)（保留示例域名，默认不部署；预览启用只靠 BFF 同时配置 `upstreams.flight` 与 `grpc.services.flight`，真实域名与 Secret 不进仓库）（匿名调用 BFF，构建必须有有效 `VITE_API_BASE_URL`，合成数据只在显式测试构建里，不能回落）；机场详情页的“同城 / 区域机场”列表来自人工维护、带核对日期的分组表 `apps/flight/src/lib/peer-airports.ts`（不按距离自动推断，只显示目录实际收录的成员，直线距离取 `packages/map-core` 的 `haversineKm`，不依赖地图，见 [机场查询 Web](docs/flight/web.md)）；全量 OurAirports 离线版本（`cmd/flight-import-ourairports`，见 [离线导入](docs/flight/ourairports-offline.md)）可经可选配置 `airport_directory.path` 由 `internal/flight/airportdir` 只读载入并提供 `flight.v1.AirportDirectoryService`（过滤、有界稳定分页、按源 ID 详情；只经产物格式交接，`cmd/flight` 不得链接导入器，未配置或版本损坏时不得影响试点机场/航司/就绪，不得放宽 `catalog.max_bytes`，修改前阅读 [全球机场目录索引](docs/flight/airport-directory.md)）；同一目录也可显式选 `airport_directory.backend: postgres`（`migrations/flight` 迁移、`internal/flight/airportdb` 只读后端、离线命令 `cmd/flight-airportdb` 导入/发布/回滚；默认仍是快照，数据库问题只让目录方法 `UNAVAILABLE`，只读包不得含写 SQL、`cmd/flight` 不得链接 `airportdbimport`，修改迁移后须重算 `migrations/flight/atlas.sum`，修改前阅读 [PostgreSQL 存储与只读查询后端](docs/flight/airport-directory-postgres.md)）；机场目录不能用来证明航线存在；试点航司目录种子由离线工具 `cmd/flight-check-airlines` 校验，修改前阅读 [试点航司目录种子](docs/flight/airline-catalog.md)（只有来自官方证据的分类、集团、枢纽才可填写，未知写 `Unknown`；官方来源没给适用日期时 `as_of` 为 `null`，不用复核日期顶替）；种子经可选配置 `airlines.path` 由 flight 加载并提供 `flight.v1.AirlineService`，再经匿名 BFF `bff.flight.v1.AirlineService` 与 `apps/flight` 的“航司”页面只读展示，样本不代表完整名单或逐班实际承运，未配置时是 `FAILED_PRECONDITION` 且不得影响机场服务；机场时区只在对照 `zone1970.tab` 核对后加入；离线航线韧性分析在子包 `internal/flight/poc`（命令 `cmd/flight-poc`，只用标准库，不接服务、数据库、BFF 或 Web，不被 `cmd/flight` 链接），修改前阅读 [航线韧性离线分析](docs/flight/poc.md)。
- `mail`（OzMail）是独立业务目录 `internal/mail/`，只有 `cmd/mail` 持有 Google 凭证；修改前阅读 [OzMail 规格](docs/mail/spec.md)，修改配置、scope 或部署前阅读 [运维说明](docs/mail/operations.md)。适配层 `internal/mail/google` 的每个操作必须先经域名许可（只发给托管域名和本服务登记的自有域名），新增方法要登记进 `google_test.go` 的操作清单；唯一的例外是添加托管域名前的只读核对 `CheckHosting`，不要再增加；数据库事务内不调用 Google，改动经 `provider_jobs` 执行；密码、地址、主题、正文、附件名和搜索词不进日志。测试只连 `internal/mail/fakegoogle`，示例邮箱域名只用 `mail.example.test`，真实域名与凭证不进仓库。托管域名、委派管理员和账号上限只在 `hosted_domains` 表里，由控制台管理：新增会占名额或依赖域名的操作时先用 `lockOpenHost` 取得行锁，再读上限和状态，不要缓存；配置里的 `domains[]` 只在首次启动时导入一次。修改 Ent schema 用 `make ent-mail`，迁移用 `make mail-migration`，契约改 `proto/mail/v1` 时同步改 `proto/bff/mail/v1`（两边同形；只有 `PurchaseService` 不同形，BFF 在那里合并购买单和付款状态）。读信保持只读：不要给 `MessageService` 加写方法或申请 `gmail.readonly` 之外的读信 scope；HTML 正文只放进 `apps/mail/src/lib/frame.ts` 生成的沙箱 iframe，不得加 `allow-scripts` 或 `allow-same-origin`。
- `billing`（支付，可选）是独立业务目录 `internal/billing/`，只有 `cmd/billing` 持有 Stripe 密钥；修改前阅读 [billing 规格](docs/billing/spec.md)，修改配置、回调事件或部署前阅读 [运维说明](docs/billing/operations.md)。支付状态只根据向 Stripe 查询的结果改变，回调只触发查询；数据库事务内不调用 Stripe；金额由服务端计算。billing 不认识邮箱、套餐，mail 不认识 Stripe，两者由 BFF 编排；后台任务用 `platform-worker` 身份，不要让用户会话取得它，给管理接口加方法时写 `required_role`。密钥、签名、回调原文、收银页地址和付款人信息不进日志和数据库，用户 ID 和邮箱地址不发给 Stripe。测试只连 `internal/billing/fakestripe`，仓库里不写真实定价、密钥和编号。Stripe 的行为以官方文档为准，升级固定的接口版本前核对变更。修改 Ent schema 用 `make ent-billing`，迁移用 `make billing-migration`。
- BFF（`cmd/bff`、`internal/bff/`）是唯一公网入口，统一处理跨域、客户端地址（覆盖写入 `X-Real-IP`）和追踪脱敏；业务服务只在内网监听，提供 `/ping` 与 `/readyz`。账号、会话、CSRF 与入口策略是共用的（`bff.v1`、`internal/bff/auth` 等）；每个产品的浏览器契约放在 `proto/bff/<产品>/v1`（包名 `bff.<产品>.v1`），BFF 适配代码放在 `internal/bff/<产品>/`，并由该包的 `Mount*` 函数在 `internal/bff/app` 登记，产品之间不互相 import；`internal/bff/billing`（支付）由各产品共用，产品可以 import 它，它不 import 任何产品。新增业务或公开路径时在 `internal/bff/gateway/services.go` 登记 proto 包、HTTP 路径和浏览器请求头，携带凭据的路径填写 `Trace`，并在 BFF 配置的 `upstreams` 中增加地址。
- 修改 `proto/` 后运行 `make buf`，修改 `internal/<业务>/ent/schema/` 后运行 `make ent`，将生成的 Go / TypeScript / Ent 文件一起提交；生成文件只通过生成器更新。版本化迁移按业务放在 `migrations/<业务>/`。
- 私有业务接口先实现认证与用户隔离，当前公共接口除健康状态外，只有可选的匿名瓦片代理 `GET /api/tiles/{z}/{x}/{y}.png`（默认关闭，见 [后端初始化](docs/backend.md)）；城市区域 ID 规则与前端一致。
- 配置示例使用本地开发值，真实凭据放在忽略的 `config.tripmap.yaml` 或挂载 Secret 中。
- `usersrv`（自建用户系统，阶段状态见 [规格](docs/usersrv/spec.md)）是内部账号服务：`internal/usersrv` 不 import 其他业务，BFF 不 import `internal/usersrv`，只经 `usersrv.v1` 内部 gRPC 调用（`internal/bff/usersrv` 只放错误映射）；目前实现 P1（账号核心）、P2（邮件 adapter 与加密 outbox）、P3（注册验证、邮箱密码登录、找回密码）、P4（BFF 会话、每请求 `GetAuthState`、注销工作流、产品鉴权）P5（trip-map 与 metro 的登录、注册、找回密码、账号设置和邮件落地页，共用代码在 `packages/account`；OzID 复用其中的表单、邮件落地页与 API 客户端：T2 起注册、找回密码和邮件落地页集中在 OzID，新的账号邮件的链接都指向 `auth.apps.ozid`（必填；只有 OzMail 的到期提醒可以指向可选的 `auth.apps.mail`），申请时校验过的来源应用与路径随挑战保存，旧产品落地页只服务升级前发出的邮件，见 [OzID 功能描述](docs/ozid/features.md)）与 P6（镜像、部署示例与 Logto 退役文档，见 [退役说明](docs/usersrv/retirement.md)）。BFF 不保存密码，运行时没有 Logto 或 OAuth 代码。邮件的真实厂商只做手动冒烟验证（至今没有对任何真实厂商实测），自动化测试只连本地假服务。跑 `make test-integration` 需要真实 Redis 并设置 `USERSRV_TEST_*`，否则账号链整体跳过。修改其 Ent schema 用 `make ent-usersrv`，迁移用 `make usersrv-migration`，测试用 `make test-integration-usersrv`。

## 文档同步

- 新增、调整或删除用户可见行为时，在同一次变更中更新所属产品的功能描述的对应规则和验收场景：山海足迹是 `docs/trip-map/features.md`，地铁足迹是 `docs/metro/features.md`（目录与业务规则见 `docs/metro/spec.md`），OzMail 是 `docs/mail/features.md`，支付是 `docs/billing/spec.md`，OzID 与统一管理控制台分别是 `docs/ozid/features.md`、`docs/admin/features.md`；账号入口、返回页或会话行为改变时，同时检查产品之间共用的 `docs/ozid/features.md` 与 `docs/usersrv/spec.md`。
- 更改数据字段、版本、备份校验、地图来源或区域映射时，同步更新 `docs/trip-map/data-and-maps.md`。
- 后端配置、模型或接口改变时同步更新 `docs/backend.md`，BFF 路由、配置或部署拓扑改变时同步更新 `docs/bff.md`；业务功能实际实现后更新功能描述及调研状态。
- metro 的 OSM 映射表、抽取规则、地理包输出契约或发布方式改变时，同步更新 [Metro 地理包](docs/metro/osm-geo.md)。
- 新建专题文档后，在 `docs/README.md` 增加入口；启动或常用命令改变时，更新根目录 `README.md`。
- 文档区分“当前已实现”与“当前限制”。尚未实现的想法如需记录，单独标明待实现，避免写成现有功能。
- 详细功能规则以 `docs` 为主，根目录 `README.md` 保留项目简介、运行方式和文档入口，减少重复维护。

## 按变更验证

- 应用代码或构建配置改变后运行 `npm run build`（只构建 trip-map；metro、OzID 与控制台没有本地模式，改动后用示例地址单独运行 `npm run build:metro` 等，并运行对应的 `npm run test:e2e:<应用>`）；标记或自动配色逻辑改变后另运行 `npm test`。
- 改动网关示例（`deploy/reverse-proxy/Caddyfile.example`）、Nginx 模板、来源策略或管理/MCP 周界后，运行 `GATEWAY_E2E=1 GATEWAY_NGINX=… GATEWAY_CADDY=… go test ./internal/e2e -run TestGatewayDomainSets -v`（需要 Postgres/Redis、nginx、caddy 与 Chromium；CI 的 `gateway-browser` 任务不允许跳过），见 [整体验收](docs/ozid/acceptance.md)。
- 后端改变后运行 `make test` 和 `make build`；存储连接、模型或对象操作改变后，另在独立开发环境运行 `make test-integration`；契约变化后检查 `buf lint` 和前端构建。
- 地图数据、区域索引、投影或归一化逻辑改变后，另运行 `npm run check:maps`；数据更新涉及的文件一起提交。
- 修改 `packages/map-core` 后运行 `npm run test:map-core` 与 `npm run typecheck:map-core`；修改 `apps/flight` 的地图区块或全部机场目录后另运行 `npm run test:flight`、`npm run test:e2e:flight`（含无地图与保留名样式主机两份构建，目录由页面在运行时发现、没有构建开关；目录的真实链路与各后端状态用 `FLIGHT_BROWSER_E2E=1 go test ./internal/e2e -run '^TestFlightBrowserChain$'`）。
- 修改 `apps/city-operator` 后运行 `npm run test:city-operator`、`npm run build:city-operator` 与 `npm run test:e2e:city-operator`（同样需要 Chromium 与 WebGL）；改动经济参数（`src/engine/params.ts`）时同步更新规格里的数值与平衡观察（`npm run simulate -w @kongken/city-operator`），新增或改动城市数据包时用 `scripts/build-h3-city.mjs --city <城市 ID>`（原始导出做成快照并用 `--check` 复现）、重新运行 `npm run calibrate -w @kongken/city-operator -- <城市 ID>` 并登记进 `src/data/cities.ts`，城市 ID 是存档键的一部分，不要改；步骤见 [规格](docs/city-operator/spec.md#数据包)。
- 修改 `internal/mail` 后运行 `make test-integration-mail`；修改 `apps/mail` 后运行 `npm run test:mail`、`npm run build:mail`（需要 `VITE_API_BASE_URL` 与 `VITE_OZID_ORIGIN`）与 `npm run test:e2e:mail`，改动 `deploy/mail-web` 后运行 `scripts/mail-web-smoke.sh`。
- 修改 `internal/billing`、`internal/bff/billing` 或 OzMail 的购买与续费后运行 `make test-integration-billing`；[验收场景](docs/billing/spec.md#验收场景)与测试的对照随之更新。
- 修改 `apps/maps` 后运行 `npm run test:maps`、`npm run build:maps` 与 `npm run test:e2e:maps`（需要 Chromium 与 WebGL；真实 OpenFreeMap 的外观另做手动检查）。
- 修改 `apps/pulsegrid` 后运行 `npm run test:pulsegrid`、`npm run build:pulsegrid` 与 `npm run test:e2e:pulsegrid`（需要 Chromium 与 WebGL；真实 OpenFreeMap 的外观另做手动检查）。图包 `src/data/<地图 id>.generated.ts`（上海 `shanghai-bund`、广州 `guangzhou-liwan`）只能用 `scripts/build-graph.mjs` 从 OSM 导出重新生成（广州用已提交的 `data/snapshots/` 快照可逐字节复现）；换地图或改起点后用 `npm run analyze -w @kongken/pulsegrid -- <地图 id>` 复核平衡，不要手改，也不要从渲染的瓦片推导路网；规则与数值变化时同步更新 [docs/pulsegrid/spec.md](docs/pulsegrid/spec.md)。
- 修改 metro 的 OSM 映射表或地理包抽取器后运行 `go test ./internal/metro/osmgeo`，并用真实省级 PBF 与一份 `metro-catalog/1` 导出跑一次 `make metro-osm-geo`（见 [地理包说明](docs/metro/osm-geo.md)）；生成的包是 ODbL 衍生数据，只发布到外部静态桶，不提交进仓库，也不写入 `mono_metro` 数据库。
- 修改 metro 的城市地图、地理线网叠加或其构建开关后运行 `npm run test:metro`、`npm run test:map-core`、`npm run typecheck:map-core`，用示例地址构建 `npm run build:metro`，并运行 `npm run test:e2e:metro`（含无地图、只有底图、底图加线网三份构建，保留名 `tiles.example.test` 与 `geo.example.test`；需要 Chromium 与 WebGL）；改动 `deploy/metro-web` 后运行 `scripts/metro-web-smoke.sh`。线网叠加只读地理包，不写 metro 数据库，也不改 `bindings.json`。
- 用户交互改变后，在浏览器验证对应功能场景；布局改变后检查桌面及手机尺寸，清理自行创建的测试足迹。
- CI 只运行与改动有关的任务（`scripts/ci-scope.mjs`，见 [CI 的运行范围](docs/monorepo.md#ci-的运行范围)）。新增服务、目录、`ci.yml` 任务或让测试读取别处的文件时，同步更新该脚本的规则；镜像登记在 `.github/docker-images.json`。改动其中任何一处后运行 `node --test scripts/ci-scope.test.mjs` 与 `go test ./internal/release`。
- 仅文档变更时检查路径、链接和描述与实现是否一致，无需为此重新构建应用。
- 完成时说明功能与文档的变化、验证结果及仍存在的限制。

## Agent skills

### Issue tracker

需求、任务和规格使用 GitHub Issues；操作前阅读 [Issue tracker](docs/agents/issue-tracker.md)。

### Triage labels

分流使用五类标准标签；操作前阅读 [Triage labels](docs/agents/triage-labels.md)。

### Domain docs

采用 single-context。探索代码、命名领域概念或调整架构前，阅读 [Domain docs](docs/agents/domain.md)。
