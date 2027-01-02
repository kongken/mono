# 前后端 monorepo 布局

仓库同时承载多个前端应用和多个后端服务。前端是 npm workspaces，后端是根目录的 Go module，两边只通过 `proto/` 契约、区域索引和测试夹具共享内容。本文描述当前已实现的目录约定。

## 目录

```
apps/
  trip-map/             前端应用“山海足迹”：Vite + React，自己的 index.html、vite.config.ts、tsconfig、public/、tests/（Playwright）、scripts/
  metro/                前端应用“地铁足迹”：Vite + React，自己的路由与内存目录缓存，tests/（Playwright，模拟 BFF；`tests/real-stack` 是 `internal/e2e` `TestMetroBrowserChain` 的真实跨 origin 用例），没有账号表单（T11：账号入口都去 OzID），不含地图资源脚本
  admin/                前端应用“统一管理控制台”（T4）：Vite + React，匿名跳 OzID 登录、按真实角色分区、用户查询、（T5）普通账号状态/`metro-admin` 的受限修改与（T6）账号安全与管理审计查询页、（T8）metro 目录管理（城市、线路、车型、专题、导入/导出、目录审计、管理令牌，已从 `apps/metro` 迁入）；没有同源代理，构建必须给出绝对 `VITE_API_BASE_URL` 与 `VITE_OZID_ORIGIN`；tests/ 有模拟 BFF 的 Playwright 与真实 BFF 的 real-stack 用例（由 internal/e2e 的 `TestAdminBrowserChain` 启动）
  ozid/                 前端应用“OzID 用户中心”：Vite + React，登录、注册、找回密码、邮件落地页（注册验证、密码重置）、概览、密码重新认证，以及资料、改密码与设备会话页面（T3）；没有同源代理，构建必须给出绝对 `VITE_API_BASE_URL`；tests/ 有模拟 BFF 的 Playwright 与真实 BFF 的 real-stack 用例（由 internal/e2e 启动）
  mail/                 前端应用 OzMail：邮箱列表、只读读信、邮箱设置、自有域名与自助购买续费；只调用 BFF 的 `bff.mail.v1` 与账号契约，构建需要 `VITE_API_BASE_URL` 与 `VITE_OZID_ORIGIN`（见 [功能描述](mail/features.md)）
  timeline/             前端应用“Timeline 手账”：Vite + React，按 Stitch 设计稿“Timeline WebApp UI/UX Design”（设计系统 Quiet Chrono Journal，含 `DESIGN.md`、`screen.png`、`code.html`）实现时间线与右侧“记一笔”面板；只调用 BFF 的 `bff.timeline.v1.TimelineService`，账号入口都去 OzID，没有同源代理，构建必须给出绝对 `VITE_API_BASE_URL` 与 `VITE_OZID_ORIGIN`；tests/ 有模拟 BFF 的 Playwright（含按设计稿的版式与交互用例）
  flight/               前端应用“机场查询”：Vite + React，不登录，按代码/名称/城市查机场，只依赖 `@kongken/ui`、`@kongken/api-client` 与 `@kongken/map-core`（可选机场地图，构建变量 `VITE_FLIGHT_MAP_STYLE_URL`，默认不启用，未启用时产物不含 MapLibre）；`AirportQuery` 端口有两个实现：默认的 BFF 实现（生成的 `bff.flight.v1.AirportService` 客户端，匿名、`credentials: omit`，构建必须给出绝对 `VITE_API_BASE_URL`，没有 OzID 依赖）与只给测试用的合成实现（必须显式 `VITE_FLIGHT_SOURCE=test-fixture`，不会进入 BFF 构建）；tests/ 有合成服务的 Playwright 与真实 BFF 的 real-stack 用例（由 internal/e2e 的 `TestFlightBrowserChain` 启动）；没有部署，见 [机场查询 Web](flight/web.md)
  city-operator/        前端应用“城市经营原型”（Phase 0）：Vite + React + MapLibre GL + H3 的单人经营沙盘；经济引擎在 `src/engine/`（纯确定性 TypeScript，与 React/MapLibre 无关），上海中心城区与杭州湖滨—武林广场（可在界面里选城，存档按城市隔离）两个 H3 九级数据包由 `scripts/build-h3-city.mjs` 离线从 OSM 导出聚合并提交在 `src/data/`；使用 `@kongken/map-core`；没有后端、账号或 API Key，样式入口由构建变量 `VITE_CITY_OPERATOR_STYLE_URL` 给出（默认 OpenFreeMap Liberty，无效值使构建失败）；tests/ 有应答保留域名的 Playwright；没有部署，见 [城市经营原型](city-operator/spec.md)
  maps/                 前端应用“Oz 地图”：Vite + React + MapLibre GL 的全屏静态地图，标准地图（默认）与游戏地图主题、`#map=zoom/lat/lng` 视角链接、定位与点选坐标；没有后端、账号或 API Key，不依赖 `packages/` 里的任何包，样式入口由构建变量 `VITE_MAPS_STYLE_URL` 给出（默认 OpenFreeMap Liberty，无效值使构建失败）；tests/ 有应答保留域名的 Playwright（不连真实地图服务）；没有部署，见 [Oz 地图](maps/features.md)
  pulsegrid/             前端应用“城市脉搏”：Vite + React + MapLibre GL 的纯前端可玩原型（5 分钟单人对规则 AI，上海外滩与广州荔湾两张地图可选）；路网是离线预编译、随应用分发的 OpenStreetMap 图包，样式入口由构建变量 `VITE_PULSEGRID_STYLE_URL` 给出（默认与 maps 相同，无效值使构建失败）；使用 `packages/map-core`；tests/ 有应答保留域名的 Playwright（不连真实地图服务）；没有后端、账号或 API Key，未部署，见 [城市脉搏](pulsegrid/spec.md)
  homepage/             前端应用“Oz Studio 站点”：Vite + React 多页构建（`index.html` 首页与 `extensions/index.html` 插件列表），没有账号或接口依赖，可独立部署到 Cloudflare Pages；页面与插件列表维护见 [站点功能描述](homepage/features.md)
packages/
  ui/                   shadcn 组件与 cn()：@kongken/ui/button、dialog、input、utils
  api-client/           buf 生成的 ConnectRPC TypeScript 契约：@kongken/api-client/<包>/v1/<文件>_pb（`bff/v1` 为共用的账号契约，`bff/<产品>/v1` 如 `bff/tripmap/v1` 为各产品的浏览器契约，`tripmap/v1` 为业务服务契约，`platform/v1` 为共享选项）
  geo-data/             区域索引、城市坐标、区域目录、搜索索引、省份邻接表：@kongken/geo-data/<名称>.json（文件在 data/）
  fixtures/             前端与 Go 后端共同验证的 JSON 夹具
  map-core/             地图应用可复用的纯 TypeScript（无 React、无 `maplibre-gl` 运行时依赖，仿 `metro-core`）：样式地址解析与校验、OpenFreeMap / OpenMapTiles / OpenStreetMap 署名常量、WebGL2 检测、样式与瓦片错误分类与慢加载判定、Haversine 直线距离：@kongken/map-core；目前 `apps/flight`、`apps/pulsegrid` 与 `apps/city-operator` 使用，`apps/maps` 与 `apps/trip-map` 尚未迁移
  metro-core/           metro 公开站与统一控制台共用的纯函数（线路状态文案、里程格式，无 React、无网络）：@kongken/metro-core；两个应用不互相 import，共用部分放这里（T8）
  mail-core/            OzMail 用户端与统一控制台共用的部分（邮箱与域名状态、错误原因、页面读取 `useLoad`）：@kongken/mail-core；文案各自保留
  account/              trip-map、metro 与 OzID 共用的邮箱账号流程（T2 起新邮件的落地页在 OzID，产品对旧邮件只做向 OzID 的交接）：`createAccountApi`（经 `bff.v1` 的 Connect 客户端）、错误文案、登录/注册/资料/改密码/设备/注销表单（trip-map 自 T10、metro 自 T11 起不再使用，只用交接页 `handoff`；表单现只用于 OzID）、CSRF 重放（`csrf-retry`）与返回页确认（`navigation`）、邮件落地页（OzID）与产品的交接页、落地页响应头的 Vite 插件，以及测试用的假账号服务与 SMTP 接收器（`@kongken/account/<模块>`）
cmd/ internal/ pkg/ proto/ migrations/   Go 后端，规则见 AGENTS.md 与 backend.md、bff.md
deploy/                 Dockerfile、Nginx 与 Compose/K8s/反代示例（deployment.md）
```

## 多产品命名约定

一个产品在各层使用同一个短名（山海足迹是 `trip-map` / `tripmap`，地铁足迹是 `metro`），新增产品按此对齐；地铁足迹是第二个产品，各层位置见表：


| 层 | 位置 |
| --- | --- |
| 前端应用 | `apps/<产品>`，包名 `@kongken/<产品>`，镜像 `…-<产品>-web`，部署文件 `deploy/<产品>-web/`（山海足迹的目录名是 `trip-map`，地铁足迹是 `metro`） |
| 业务服务 | `cmd/<产品>`、`internal/<产品>`、`proto/<产品>/v1`、`migrations/<产品>/`，镜像 `…-<产品>` |
| 浏览器契约与 BFF 适配 | `proto/bff/<产品>/v1`、`internal/bff/<产品>/`（见 [BFF](bff.md#新增业务)） |
| 产品文档 | `docs/<产品>/` |

共用部分不带产品名：`packages/*`、`internal/platform`、`proto/platform`、`bff.v1`（账号与会话）、BFF 的 `auth`、`session`、`ingress`、`gateway`、`billing`（支付，产品可以 import 它，它不 import 产品）。

账号服务 usersrv 不属于任何一个产品，而是两个产品共用的服务：`cmd/usersrv`、`cmd/usersrv-admin`（运维命令）、`internal/usersrv`、`proto/usersrv/v1`、`migrations/usersrv/`、`deploy/usersrv/`，镜像 `…-usersrv`（见 [Docker 镜像](docker-images.md)、[部署](deployment.md#usersrv-的部署)）。它与业务服务一样不被其他业务 import，BFF 只经 `usersrv.v1` 内部 gRPC 调用它。

## 规则

- 所有 npm 命令在仓库根目录执行，根 `package.json` 的脚本转发到各应用（应用生命周期脚本按应用命名：`dev:trip-map`、`build:trip-map`、`test:trip-map`、`preview:trip-map`、`test:e2e:trip-map`，metro、ozid 同理（`dev:metro`、`build:ozid`、`test:e2e:ozid` 等）；`test` 对所有应用运行，`build` 只构建 trip-map（本地模式可无后端），metro、OzID 与控制台必须带绝对 `VITE_API_BASE_URL`（metro 与控制台还要 `VITE_OZID_ORIGIN`）单独构建（`build:metro`、`build:ozid`、`build:admin`）；地图数据脚本 `check:maps`、`prepare:*`、`download:maps` 因属于 `packages/geo-data` 的数据流程，名称不带应用前缀，目前转发到 `@kongken/trip-map`）。依赖由根目录统一安装与锁定（单个 `package-lock.json`）。
- `apps/*` 之间不互相 import；共用的代码放进 `packages/*`。包以源码形式发布（`exports` 指向 `.ts`、`.tsx`、`.json`），不单独构建，由使用它的应用的 Vite 与 `tsc` 一起编译。只被一个应用使用的代码留在该应用里，出现第二个使用方时再抽出。
- `packages/ui` 与 `packages/account` 的 Tailwind 类名需要被扫描：应用的 CSS 入口用 `@source` 指向它们（`apps/trip-map/src/index.css`、`apps/metro/src/index.css`）。新增应用时同样要加。`packages/account` 的落地页响应头插件 `accountLandingHeaders()` 也要加进应用的 `vite.config.ts`，应用入口 `main.tsx` 在渲染前先调用 `captureLandingToken()`。OzID（`apps/ozid`）已按此接入（[#80 / T2](https://github.com/kongken/mono/issues/80)，T1 时的临时例外已消除）：`vite.config.ts` 用 `accountLandingHeaders()`，`main.tsx` 在渲染前调用 `captureLandingToken()`，`deploy/ozid-web/default.conf.template` 为两个落地页路径单独设置 `Referrer-Policy: no-referrer`、`Cache-Control: no-store` 与同源脚本 CSP。邮件安全要求不变：令牌只在 URL fragment、页面立即清除、不缓存、不外泄 Referer、只允许同源脚本。今后再有应用提供这些落地页时同样必须接入这两个钩子和响应头。
- `packages/api-client/src/` 由 `make buf` 生成（`buf.gen.yaml`），不手改。
- `packages/geo-data/data/regions.json`、`region-catalog.json` 在后端各有一份必须逐字一致的副本（`internal/tripmap/regions/`、`internal/tripmap/itinerary/coords.json`），因为 Go 用 `embed` 内嵌；Go 测试和 `npm run check:maps` 会比对。更新流程见 [数据与地图说明](trip-map/data-and-maps.md)。
- `packages/fixtures` 的夹具由前端 `npm test` 与 Go 测试同时读取。
- 地图 GeoJSON（`apps/trip-map/public/maps/`）和生成区域数据的脚本（`apps/trip-map/scripts/`）目前仍属于 `apps/trip-map`。第二个前端应用需要同一份地图时，再把地图文件和脚本移入 `packages/geo-data`。

## 新增前端应用

1. 建 `apps/<名称>/`，带 `package.json`（`name` 取 `@kongken/<名称>`，依赖用到的 `@kongken/*` 包，版本写 `*`）。
2. 复制 `apps/trip-map` 的 Vite、TypeScript 配置，在 CSS 入口加 `@source "…/packages/ui/src"`。
3. 在根 `package.json` 增加按应用命名的转发脚本（`dev:<名称>`、`build:<名称>`、`test:<名称>` 等），或直接使用 `npm run <脚本> -w @kongken/<名称>`；根 `test` 会自动覆盖所有应用；根 `build` 只构建 trip-map（本地模式可无后端），metro、OzID 与控制台必须带绝对地址单独构建（`npm run build:metro`、`build:ozid`、`build:admin`；机场查询是 `build:flight`，只需绝对 `VITE_API_BASE_URL`，没有 OzID 地址）。
4. 新增 `deploy/<名称>-web/Dockerfile`（镜像后缀 `-<名称>-web`），先复制各 workspace 的 `package.json` 再 `npm ci`，并在镜像清单 `.github/docker-images.json` 中登记、在 `internal/release/publish_matrix_test.go` 的 `publishedMatrix` 中列出（该测试会拒绝缺失、重复或被替换的镜像）；在 `.github/workflows/ci.yml` 的 `frontend` 任务的 `Build` 步骤里登记应用和它构建需要的地址（单元测试与浏览器测试自动按根脚本 `test:e2e:<名称>` 运行），其余专用任务见 [CI 的运行范围](#ci-的运行范围)。
5. 如需访问后端，在 BFF 路由表登记浏览器请求头（见 [BFF](bff.md)），应用只使用 `@kongken/api-client`。

## Cloudflare Pages 构建设置

静态托管的前端应用各自一个 Pages 项目，配置完全一样：构建根目录留空（仓库根目录），构建命令是根脚本 `npm run build:<应用>`，输出目录是 `apps/<应用>/dist`，构建时变量写在各自项目的 dashboard 里。workspace 依赖和 `packages/` 在应用目录之外，所以构建只能从仓库根跑；Pages 不运行前端镜像的 Nginx，所以页面只按下面的方式找到后端。

**仓库根目录不能放 `wrangler.json`。** Pages 从项目根目录读 Wrangler 配置文件，读到之后就把文件里的 `pages_build_output_dir` 和 `vars` 当成这两个字段的唯一来源：根目录留空的项目全都会被它接管，dashboard 里填的输出目录和变量不再生效。这个状态在构建日志里很显眼——`Found wrangler.json file … pages_build_output_dir: …` 和 `Build environment variables: (none found)`。homepage 的配置因此放在 `apps/homepage/wrangler.json`（输出 `./dist`，只在从该目录直接 deploy 时用），仓库根不再有这份文件。

### 山海足迹

| 设置 | 值 |
| --- | --- |
| Root directory（根目录） | 留空（仓库根目录） |
| Build command | `npm run build:trip-map` |
| Build output directory | `apps/trip-map/dist` |
| Install command | 默认（`npm ci` 或 `npm install`，在根目录执行） |
| `NODE_VERSION` | `24` |

构建时变量沿用原有名称：`VITE_API_BASE_URL`、`VITE_OSM_TILE_URL`、`VITE_OSM_TILE_MAX_ZOOM`、`VITE_OSM_TILE_ATTRIBUTION`、`VITE_OSM_TILE_PROVIDER`；可选的 OpenFreeMap 矢量底图另有 `VITE_VECTOR_BASEMAP_STYLE_URL`、`VITE_VECTOR_BASEMAP_MAX_ZOOM`（见 [数据与地图说明](trip-map/data-and-maps.md#openfreemap-矢量底图可选)）。`/api/`、`/s/` 的同源转发不会在 Pages 上自动存在：纯本地模式无需处理；启用后端时，`VITE_API_BASE_URL` 填 BFF 的绝对地址（BFF 负责跨域），分享链接的 OG 标签需要另行把 `/s/` 转发到 BFF（当前仓库没有提供 Pages 的转发配置）。

### Oz 主页

| 设置 | 值 |
| --- | --- |
| Root directory（根目录） | 留空（仓库根目录） |
| Build command | `npm run build:homepage` |
| Build output directory | `apps/homepage/dist` |
| Install command | 默认（在根目录执行） |
| `NODE_VERSION` | `24` |

### 机场查询（flight，未启用）

| 设置 | 值 |
| --- | --- |
| Root directory（根目录） | 留空（仓库根目录） |
| Build command | `npm run build:flight` |
| Build output directory | `apps/flight/dist` |
| Install command | 默认（在根目录执行） |
| `NODE_VERSION` | `24` |

`VITE_API_BASE_URL`（BFF 的绝对公开地址，例如 `https://api.example.com/api`）**是必需的**：缺失、相对路径或不合格（非 https，回环地址除外）时 `apps/flight/vite.config.ts` 的构建门让构建失败，而不是发布一个没有数据的页面，也不会改用合成数据。页面匿名调用该地址，没有 OzID 地址要配；页面所在 origin 要被 BFF 的 `cors_allowed_origins` 接受。仓库没有为它创建任何 Pages 项目，也不改线上配置，见 [机场查询 Web](flight/web.md)。

### Timeline

| 设置 | 值 |
| --- | --- |
| Root directory（根目录） | 留空（仓库根目录） |
| Build command | `npm run build:timeline` |
| Build output directory | `apps/timeline/dist` |
| Install command | 默认（在根目录执行） |
| `NODE_VERSION` | `24` |

`VITE_API_BASE_URL`（BFF 的绝对公开地址，例如 `https://api.example.com/api`）与 `VITE_OZID_ORIGIN`（OzID 的 origin，例如 `https://id.example.com`）**都是必需的**：Timeline 与其他产品一样没有同源 `/api` 代理，会话 Cookie 属于 API 主机，所以缺少任一个时 `apps/timeline/vite.config.ts` 的构建门会让构建失败，而不是发布一个连不上自己数据的页面。

Pages 的变量是项目的**构建时**变量（Settings → Environment variables，新版界面叫 Variables and secrets），**Production 与 Preview 是两套**：只保存在 Production 下的变量，预览分支的部署看不到。变量保存后也不会补进已有的构建，需要重新部署一次。构建失败时会打印这次构建实际能看到的 `VITE_*` 变量名（只有名字，不含值），可据此区分“变量没进这次构建”（环境选错、项目不对、保存后没重新部署）与“名字或值不对”。构建日志开头 `Detected the following tools from environment` 应显示 `nodejs@24`——仓库 CI 用的就是 Node 24，报 22 说明 `NODE_VERSION` 没生效。

如果日志里出现 `Found wrangler.json file … pages_build_output_dir: apps/homepage/dist`，说明这次构建的项目读到了仓库根的旧配置：确认分支已包含把该文件移到 `apps/homepage/` 的提交，或者把根目录指向 `apps/timeline` 并按应用目录的脚本构建（`npm run build`、输出 `dist`）绕开它。走 CI 直传也可以完全绕开 Pages 的构建环境：GitHub Actions 里跑 `npm run build:timeline`，再 `wrangler pages deploy apps/timeline/dist --project-name <项目>`。

Timeline 是单屏应用、没有前端路由，Pages 不需要额外的 SPA 回退规则。页面直接跨站点调用 BFF：`cors_allowed_origins` 必须包含该 Pages 域名，`navigation.apps.timeline` 用同一个 origin 登记（见 [Timeline 的部署](deployment.md#timeline-的部署)）。

### 构建监听路径

默认情况下，每次推送都会让所有 Pages 项目各构建一次，不论改了哪个应用。在每个项目的 Settings → Build → Build watch paths 里把 Include paths 设成下面的值，就只在相关文件变化时构建（Exclude paths 留空；`*` 也匹配下级目录，语法见 Cloudflare Pages 文档的 “Build watch paths”）：

| 应用 | Include paths |
| --- | --- |
| `homepage`、`maps`（不用 `packages/`） | `apps/<应用>/*`、`package.json`、`package-lock.json` |
| 其他应用 | `apps/<应用>/*`、`packages/*`、`package.json`、`package-lock.json` |

这是 dashboard 里的设置，仓库不管理它，也无法从仓库确认各项目是否已经设置。

## CI 的运行范围

`ci.yml` 与 `docker-publish.yml` 的第一个任务 `scope` 运行 `scripts/ci-scope.mjs`，根据改动的文件决定后面运行什么；每次运行的 Summary 列出范围和跳过的任务。

| 触发 | CI（`ci.yml`） | 镜像（`docker-publish.yml`） |
| --- | --- | --- |
| 面向 main 的 PR | 整个 PR 相对 main 的改动所需的任务；新推送取消旧的运行 | 只构建受影响的镜像，不发布 |
| 推送 main | 这次推送的改动所需的任务；不取消之前提交的运行，否则那次改动没有检查 | 构建并发布全部镜像 |
| 每晚 03:17（UTC+8） | 全部 | — |
| 手动运行 | 全部：`gh workflow run ci.yml --ref <分支>` | 全部，见 [Docker 镜像与 Actions](docker-images.md#触发与标签) |

规则：

- **不认识的路径运行全部**。新目录忘了登记只会多跑，不会漏跑；`scripts/ci-scope.test.mjs` 要求仓库里每个文件都有归属，因此新增服务或目录时测试会提示登记。
- **仓库检查（`repo-checks`）每次都运行**，只改文档也一样：范围脚本自己的测试、镜像清单、Timeline 发布示例，以及全仓库的真实域名、凭据与旧入口扫描（`internal/e2e/legacy_entries_test.go`）。
- **前端**：`frontend` 每个应用一个并行任务；浏览器测试较长的应用再分成几个任务（见[浏览器测试的分份](#浏览器测试的分份)）。应用自己、它直接或间接使用的 `packages/`（从各 `package.json` 读取）或根 `package*.json` 变化时运行。带测试的共享包另在 `shared-packages` 里测试。
- **后端**：任何 Go 代码、迁移、配置示例、部署示例或 Go 测试读取的共享数据（`packages/geo-data`、`packages/fixtures`）变化时，运行全部 Go 测试，不按服务挑选，分成并行的三个任务，各有自己的 PostgreSQL、Redis 与 S3：`backend` 用 `-race` 测试 `internal/e2e` 以外的所有包；`backend-e2e` 把 `internal/e2e` 分成几份，每份一个任务（见[分片](#internale2e-的分片)）；`backend-required` 运行 `go vet` 与必须逐个看到通过的场景（真实 S3、filesrv 迁移、MCP 来源周界）。`internal/platform`、`pkg`、`proto` 与 `go.mod` 影响所有 Go 任务。
- **真实浏览器链路**：启动到的服务或应用变化时运行。账号链路启动 BFF、usersrv、tripmap、metro 与 filesrv，机场链路启动 BFF 与 flight。
- **镜像**：输入从 Dockerfile 的 `COPY` 读取，不另外维护。
- 改 `ci.yml` 运行全部 CI 任务；改 `docker-publish.yml` 或镜像清单构建全部镜像；改范围脚本两者都运行。

### `internal/e2e` 的分片

同一个包里的测试逐个运行，所以这个包单独占了后端测试一半以上的时间，多核也帮不上。`scripts/go-test-shard.sh` 编译一次测试程序，按它列出的顺序轮流把测试分给各份，并要求分到的每个测试都报告了结果；新增测试不需要登记。份数就是 `ci.yml` 里 `backend-e2e` 的 `part` 列表长度，加一项就多一份。每份日志末尾列出最慢的 10 个测试。本地运行其中一份（数据库变量同 `make test-integration`）：

```bash
scripts/go-test-shard.sh ./internal/e2e 1 3
```

`-race` 的编译结果与普通编译不能共用，所以这几个任务不用 `setup-go` 自带的缓存，而是按编译方式各有一份（`go-race-…`、`go-plain-…`），只由 main 写入，每周以及 `go.mod`、`go.sum` 变化时更新。

### 浏览器测试的分份

`scripts/ci-scope.mjs` 的 `BROWSER_PARTS` 登记哪些应用的浏览器测试分成几个任务，目前是 `maps` 与 `trip-map`（各 2 份）。每份用 Playwright 的 `--shard` 运行一部分测试，合起来是全部；单元测试、地图数据检查、构建与构建拒绝检查只在第一份运行。登记的应用要在 `playwright.config.ts` 里设 `fullyParallel: true`，否则只能按整个文件分配。它的测试因此会以任意顺序、同时运行（每份 2 个 worker）：每个测试只用自己打开的页面，不依赖其他测试留下的状态，也不在模块里保存可变数据；断言“没有发出请求”之前先等地图要完当前视野的瓦片（maps 的 `tilesSettled`），不要用固定的等待时间。本地运行其中一份：

```bash
npm run test:e2e -w @kongken/trip-map -- --shard=1/2
```

### 查看与登记

本地查看某些文件会触发什么：

```bash
node scripts/ci-scope.mjs explain apps/metro/src/App.tsx internal/metro/app/app.go
```

给 `ci.yml` 增加任务时，在脚本的 `JOBS` 里登记它依赖的范围，并写上 `needs: scope` 与对应的 `if`；测试会比较两边。

限制：按范围运行依赖登记的依赖关系。测试新读取了别处的文件而规则没有跟上时，PR 可能漏跑，要到每晚的全量运行才发现；给测试增加跨目录读取时同步改规则。main 上某次推送失败后，下一次推送只检查自己的改动，绿色不代表前一次的失败已经修复。

## 当前限制

- 每个前端镜像的 Dockerfile 都要在 `npm ci` 之前复制本应用和它直接或间接依赖的 `packages/*` 的 `package.json`；给应用增加 `packages/` 依赖时同步改它的 Dockerfile。不相关的应用不必复制。
- `packages/ui` 只含现在用到的三个组件；新增 shadcn 组件时通过官方 CLI 加到 `packages/ui/src/` 并在其 `exports` 中登记（`apps/trip-map/components.json` 里的别名需要随之调整）。
