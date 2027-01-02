# Docker 镜像与 GitHub Actions

## 独立镜像

镜像名为 `ghcr.io/<GitHub 仓库>-<组件>`（仓库为 `kongken/mono`）：每个后端服务和每个前端应用各一个镜像，后缀取 `cmd/<服务>`、`apps/<应用>` 的目录名，前端应用加 `-web`（如山海足迹 `trip-map-web`）以和同名业务服务区分。它们通过同一个 Actions workflow 的矩阵分别构建，构建上下文均为仓库根目录。

| 镜像 | Dockerfile | 运行内容 |
| --- | --- | --- |
| `ghcr.io/kongken/mono-tripmap` | `deploy/tripmap/Dockerfile` | tripmap 业务服务，18081（HTTP）与 18083（内部 gRPC，默认 TLS，可显式配置 h2c）端口，运行时挂载配置、证书与 BFF 公钥，只在内网暴露 |
| `ghcr.io/kongken/mono-bff` | `deploy/bff/Dockerfile` | BFF 公网入口，18081 端口，运行时挂载配置、CA 与签名私钥（见 [BFF](bff.md)） |
| `ghcr.io/kongken/mono-usersrv` | `deploy/usersrv/Dockerfile` | usersrv 账号服务，18086（HTTP，仅 `/ping`、`/readyz`）与 18087（内部 gRPC，默认 TLS）；镜像里还有运维命令 `/usersrv-admin`（用 `--entrypoint` 运行，见 [部署](deployment.md#usersrv-的部署)），运行时挂载配置、BFF 公钥和（TLS 时）证书，只在内网暴露 |
| `ghcr.io/kongken/mono-filesrv` | `deploy/filesrv/Dockerfile` | filesrv 内部文件服务，18090（HTTP，仅 `/ping`、`/readyz`）与 18091（内部 gRPC）；唯一持有 S3 配置；镜像里还有一次性命令 `/storage-init`（用 `--entrypoint` 运行，创建 bucket、直传 CORS 与 staging 过期规则，见 [部署](deployment.md#filesrv-的部署)），运行时挂载配置与 BFF 公钥，只在内网暴露 |
| `ghcr.io/kongken/mono-trip-map-web` | `deploy/trip-map-web/Dockerfile` | Nginx 提供 Vite 静态文件，80 端口，只转发分享、通知、底图与探针路径（T12 起其余同源 `/api/` 与 `/auth/` 返回 404）；配置后端时需构建参数 `VITE_API_BASE_URL`（绝对地址）与 `VITE_OZID_ORIGIN`（T10），不传则为纯本地模式 |
| `ghcr.io/kongken/mono-metro` | `deploy/metro/Dockerfile` | metro 业务服务（地铁足迹），18084（HTTP，仅 `/ping`、`/readyz`）与 18085（内部 gRPC），运行时挂载配置与 BFF 公钥，只在内网暴露 |
| `ghcr.io/kongken/mono-flight` | `deploy/flight/Dockerfile` | flight 内部机场目录服务（opt-in 预览，默认不部署），18092（HTTP，仅 `/ping`、`/readyz`）与 18093（内部 gRPC，默认 TLS）；**不含机场数据、配置或密钥**：目录 JSON、配置与 BFF 公钥运行时只读挂载，只在内网暴露（见 [机场查询预览](flight/preview.md)） |
| `ghcr.io/kongken/mono-mail` | `deploy/mail/Dockerfile` | OzMail 内部服务（可选），18094（HTTP，仅 `/ping`、`/readyz`）与 18095（内部 gRPC）；**不含配置或 Google 密钥**，运行时只读挂载，只在内网暴露（见 [运维说明](mail/operations.md)） |
| `ghcr.io/kongken/mono-billing` | `deploy/billing/Dockerfile` | 支付服务（可选），18096（HTTP，仅 `/ping`、`/readyz`）与 18097（内部 gRPC）；**不含配置或 Stripe 密钥**，运行时只读挂载，只在内网暴露（见 [运维说明](billing/operations.md)） |
| `ghcr.io/kongken/mono-mail-web` | `deploy/mail-web/Dockerfile` | OzMail 静态网页；按保留示例地址构建，只作构建检查，部署时用自己的地址重新构建并设置 `API_ORIGIN` |
| `ghcr.io/kongken/mono-flight-web` | `deploy/flight-web/Dockerfile` | Nginx 提供 `apps/flight` 静态文件，80 端口，没有 `/api`；构建参数 `VITE_API_BASE_URL`（BFF 绝对 HTTPS 地址）必填、无默认值。发布镜像用保留示例地址构建，是构建检查，**不可直接部署**，真实部署按目标地址重建（见 [机场查询预览](flight/preview.md)） |
| `ghcr.io/kongken/mono-ozid-web` | `deploy/ozid-web/Dockerfile` | Nginx 提供 `apps/ozid` 静态文件（OzID 用户中心），80 端口，**不转发任何请求**；构建参数 `VITE_API_BASE_URL` 默认 `/`，运行时 `API_ORIGIN` 默认留空（CSP 只允许同源连接）。发布镜像使用默认值，前置网关须把同源 BFF 路径转给 BFF；API 在独立主机时用绝对 https API base 重新构建，并设置对应 `API_ORIGIN`，见 [OzID 功能描述](ozid/features.md#构建镜像与运行) |
| `ghcr.io/kongken/mono-admin-web` | `deploy/admin-web/Dockerfile` | Nginx 提供 `apps/admin` 静态文件（统一管理控制台），80 端口，**不转发任何请求**，页面/资源/SPA fallback 全部在来源白名单之后；构建参数 `VITE_API_BASE_URL` 与 `VITE_OZID_ORIGIN` 必填（无默认值），运行时 `API_ORIGIN`、`ADMIN_HOST`、`ADMIN_ALLOWED_CIDRS` 必填（空值或全开的白名单使容器拒绝启动），`ADMIN_TRUSTED_PROXIES`、`ADMIN_REAL_IP_HEADER` 可选；发布的镜像按保留示例地址构建，只是构建检查，不是可部署产物，详见 [控制台功能描述](admin/features.md) |
| `ghcr.io/kongken/mono-metro-web` | `deploy/metro-web/Dockerfile` | Nginx 提供 `apps/metro` 静态文件，80 端口，只把 `/mcp/metro`、`/ping`、`/readyz` 转发给 BFF（T11 起没有同源 `/api/`，返回 404）；必须有构建参数 `VITE_API_BASE_URL`（BFF 的绝对公开 API 地址）与 `VITE_OZID_ORIGIN`，缺少或不合法时构建失败 |

`.github/workflows/docker-publish.yml` 使用官方 Checkout、Buildx、GHCR 登录、metadata 和 build-push actions，按已核对的 commit SHA 固定版本。要构建的镜像登记在 `.github/docker-images.json`（名称、后缀、Dockerfile、构建参数与说明），由 `scripts/ci-scope.mjs` 读取后作为构建矩阵；`internal/release` 的 `TestDockerPublishMatrix` 核对清单，并要求工作流没有另外的矩阵。构建 linux/amd64 镜像，BuildKit 缓存存放在 GHCR 的 registry cache（见下文），不占用 GitHub Actions cache。

## 触发与标签

| 触发事件 | 标签 | 发布行为 |
| --- | --- | --- |
| 推送 main | `main`、`sha-<短提交ID>` | 发布全部镜像 |
| 推送其他分支 | 无 | 不触发；开 PR 后自动构建检查，需要发布时手动运行 |
| 推送 `vX.Y.Z` | `X.Y.Z`、`X.Y`、`X`、`latest`、SHA 标签 | 发布全部版本镜像 |
| 面向 main 的 PR | `pr-<编号>`、SHA 标签 | 只构建受影响的镜像，不发布到 GHCR |
| 手动运行 main | `main`、SHA 标签 | 发布全部镜像 |
| 手动运行其他分支 | `nightly`、SHA 标签 | 发布全部镜像，nightly 指向最后一次完成的手动分支构建 |
| 手动运行版本 tag | 按所选 tag 生成版本标签，至少包含 SHA 标签 | 发布全部镜像 |

CI 与 Docker images 都只在 main 推送和面向 main 的 PR 上自动运行，避免同一分支更新同时触发 push 和 PR 两套检查。未开 PR 的普通分支推送不会自动验证。CI 另外每晚全量运行一次，也可以手动运行。版本 tag 仍会触发 Docker 发布。

PR 只构建 Dockerfile、它 `COPY` 的路径或 `.dockerignore` 有变化的镜像，没有受影响的镜像时跳过构建。main、版本 tag 与手动运行始终构建并发布全部镜像，因此同一提交的镜像都有相同的 `sha-*` 标签。CI 各任务的运行范围见 [CI 的运行范围](monorepo.md#ci-的运行范围)。

需要分支 nightly 时，在 Actions → Docker images → Run workflow 中选择对应分支，或运行：

```bash
gh workflow run docker-publish.yml --repo kongken/mono --ref <分支名>
```

标签生成规则由 [Docker metadata action](https://github.com/docker/metadata-action) 提供。与 neo-box 的默认构建一致，当前只发布 amd64；若需要 ARM 部署再增加平台和对应验证。

发布使用 Actions 自带的 `GITHUB_TOKEN` 和 `packages: write` 权限，不需要另外配置 Docker Hub 密钥。发布完成后可在仓库 Actions 页面和 GHCR Packages 查看 digest、标签与可见性。公开仓库不代表新建 GHCR package 一定自动公开；按需要在 Package 设置中调整访问范围。

## 缓存与构建记录

BuildKit 缓存使用 GHCR registry cache，不再使用 `type=gha`（13 个镜像各自 `mode=max` 的 GHA 缓存会占满 10 GB 的 Actions cache 上限并持续触发驱逐）。每个镜像一个 tag，放在同一个 package 中：`ghcr.io/<owner>/<repo>-cache:<image>`（例如 `ghcr.io/kongken/mono-cache:tripmap`）。只有默认分支 `main` 的 push 以 `mode=max` 写入；PR、手动非默认分支和 tag 构建只读不写，避免为各 ref 保留完整的 BuildKit 层副本，这些构建新产生的层不会留给下次运行，因此部分分支构建可能变慢。

读取缓存前，工作流用 `docker buildx imagetools inspect` 探测对应 tag：tag 尚不存在（首次在 `main` 构建之前）或当前 token 无权读取时，构建不带缓存继续，不会失败。PR 也会用 `GITHUB_TOKEN` 登录 GHCR（仅读取缓存，PR 不推送镜像）。

首次在 `main` 构建会创建 `<repo>-cache` package。由 `GITHUB_TOKEN` 创建的 package 默认私有，并继承仓库的访问关系：同仓库 PR 的 `GITHUB_TOKEN` 可以读取；fork PR 和其他无法读取的场景则自动退化为无缓存构建。如果希望这些场景也命中缓存，可在首次 `main` 构建生成 package 后，到 Package 设置中把 `<repo>-cache` 的可见性改为 Public（缓存层来自已公开的源码构建，不应包含密钥）。可见性不影响是否能构建成功，只影响缓存命中。

Docker action 不再上传 `.dockerbuild` 构建记录 artifact（`DOCKER_BUILD_RECORD_UPLOAD: 'false'`），job summary 继续生成。该记录此前每个镜像每次运行产生一个 artifact，是 Actions artifacts 存储的主要来源之一；设置见 [Docker action 的环境变量](https://github.com/docker/build-push-action#environment-variables)。

`.github/workflows/ci.yml` 中浏览器 E2E 诊断产物（`admin-browser`、`tripmap-browser`、`flight-browser`、`flight-preview`、`metro-browser`、`gateway-browser`）仍以 `if: always()` 上传，但保留期从 14 天缩短为 5 天。

这些设置影响后续构建，不会删除已有 artifacts/cache。Actions artifacts 与 Packages 共用存储额度，cache 使用独立额度；缩短保留期也不会抵消本账期已累计的存储用量，见 [GitHub Actions 计费说明](https://docs.github.com/en/billing/concepts/product-billing/github-actions)。

## 构建检查

tripmap 与 BFF 镜像只复制本服务和 `internal/platform` 的代码，只运行这些包的 Go 单元测试再生成静态二进制，因此业务之间的越界 import 会使镜像构建失败；没有实际存储测试连接时，集成测试会跳过。实际 PostgreSQL/Redis/S3 验证仍通过 `make test-integration` 单独运行。filesrv 镜像复制 `cmd/filesrv`、`cmd/storage-init`、`internal/filesrv`、`internal/platform`、`pkg/` 与 `migrations/filesrv`，只有它（和 `storage-init`）链接 AWS SDK。

前端 Docker 构建会运行 `npm run test:trip-map`、`npm run check:maps` 和 `npm run build:trip-map`；这些检查会读取 `internal/tripmap/share/assets/geometry.json`（F6 预览几何）和 `internal/tripmap/regions/{regions,catalog}.json`（F10 两端索引/摘要校验），Dockerfile 已单独 COPY 它们；前端镜像按 workspace 复制各 `package.json` 后 `npm ci`，再复制 `packages/` 与 `apps/trip-map`（不含浏览器测试），产物取自 `apps/trip-map/dist`；同时复制前端构建配方用于输入清单回归检查。它们只在构建阶段使用，不随前端运行镜像发布。tripmap 镜像构建的测试读取 `packages/fixtures`、`migrations/tripmap` 与 `migrations/timeline`（共享迁移计划的测试需要两个目录的真实 SQL 与 `atlas.sum`，只复制静态文件，不复制 Timeline 代码），也已 COPY；BFF 镜像构建的测试读取 `config.bff.example.yaml`，并复制 `pkg/`（生成的契约）；预览资源在 `internal` 下随源码进入镜像，`CGO_ENABLED=0` 即可构建。地图 GeoJSON 和静态资源随镜像发布。

usersrv 镜像复制 `cmd/usersrv`、`cmd/usersrv-admin`、`internal/usersrv`、`internal/platform`、`pkg/` 与 `migrations/usersrv`，只运行这些包的 Go 单元测试（没有测试数据库与 Redis 时集成测试跳过），再生成 `/usersrv` 与 `/usersrv-admin` 两个静态二进制，运行层为 distroless，配置默认 `/config/config.yaml`。

metro 镜像同样只复制 `cmd/metro`、`internal/metro`、`internal/platform`、`pkg/` 与 `migrations/metro`，只运行这些包的 Go 单元测试（没有测试数据库时集成测试跳过）；`metro-web` 镜像先复制全部 workspace 的 `package.json` 再 `npm ci`，构建阶段运行 `npm run test:metro` 与 `npm run build:metro`（T11 起必须传 `VITE_API_BASE_URL` 与 `VITE_OZID_ORIGIN`，没有同源 `/api` 的默认值），不含浏览器测试（Playwright 在 CI 的前端任务中运行）。Docker 守护进程在编写这些 Dockerfile 的环境中不可用，镜像按同样的输入文件在临时目录里验证了 Go 测试/构建与 npm 构建，但没有实际执行 `docker build`（usersrv 镜像同样没有）；以 CI 的镜像矩阵为准。

本地构建：

```bash
docker build -f deploy/tripmap/Dockerfile -t mono-tripmap:local .
docker build -f deploy/bff/Dockerfile -t mono-bff:local .
docker build -f deploy/trip-map-web/Dockerfile -t mono-trip-map-web:local .
docker build -f deploy/metro/Dockerfile -t mono-metro:local .
docker build -f deploy/usersrv/Dockerfile -t mono-usersrv:local .
docker build -f deploy/metro-web/Dockerfile -t mono-metro-web:local .
```

## 前端运行配置

前端默认转发到 `backend:18081`，通过运行时环境变量 `BACKEND_UPSTREAM` 指定后端入口的 `主机:端口`。该地址应为 BFF，例如 `bff:18081`；BFF 再转发到内网的 tripmap，从直连 tripmap 切换的顺序见 [BFF 部署](bff.md#本地开发与部署)。前后端容器需位于同一 Docker 网络，或该地址可从前端容器访问。

`/ping`、`/readyz`、`/api/tiles/`、`/api/notifications/` 保留完整路径转发到后端，其余同源 `/api/` 返回 404（浏览器直接调用 API 主机，会话 Cookie 属于它，同源代理无法共享登录）；F6 的 `/s/` 与 `/api/share/` 也转发到后端（后端对 `/s/<令牌>` 返回带 Open Graph 标签的页面），这两类路径不写访问日志、`error_log` 限为 `crit`，因为路径含分享令牌，详见 [公开分享页与预览图](trip-map/sharing.md#配置与部署)；后端需配置 `share.public_base_url` 与 `share.app_index_url`（指向前端容器的根地址，且不得路由回 `/s/`）。SPA 路由返回 index.html，不存在的地图或打包资源返回 404。哈希静态文件长缓存，index.html 不缓存，地图资源重新验证缓存。

前端镜像默认不配置 `VITE_API_BASE_URL`，页面是纯本地模式，不会请求后端，没有后端时也可单独运行；需要连接后端时构建时传入 `--build-arg VITE_API_BASE_URL=/api`（当前 CI 未传递）。多应用共享 BFF 时使用绝对 API 地址，见 [BFF](bff.md#多-web-app-登录与迁移54)。邮件里的链接 `/account/verify-email`、`/account/reset-password` 由前端静态站点提供（回退到 `index.html`；T2 起新邮件的链接都指向 `ozid-web`，它的模板为这两个路径单独声明），nginx 为这两个路径设置 `Referrer-Policy: no-referrer`、`Cache-Control: no-store` 与只允许同源脚本的 CSP；用户中心的 `/auth/` 代理已删除。

`admin-web` 同样没有 `BACKEND_UPSTREAM`，并且只在来源白名单之后提供页面（见 [控制台功能描述](admin/features.md#受控入口周界)；`scripts/admin-web-smoke.sh` 实测白名单、伪造转发头、其他 Host 与拒绝启动）。

`ozid-web` 没有 `BACKEND_UPSTREAM`：它是纯静态站点，默认 `VITE_API_BASE_URL=/`，由前置网关把页面所在 origin 的 BFF 路径转给 BFF；API 在独立主机时须用绝对 `VITE_API_BASE_URL` 重新构建，并在运行时设置对应的 `API_ORIGIN`（见 [OzID 功能描述](ozid/features.md#构建镜像与运行)）。

`metro-web` 使用同一个 `BACKEND_UPSTREAM`（默认 `bff:18081`）。`/mcp/metro` 不写访问日志、`error_log` 限为 `crit`（请求头带 Bearer 令牌）；`/mcp/metro` 的请求体上限 2 MiB（目录导入文档上限 1 MiB）；同源 `/api/` 与 `/auth/` 返回 404（会话 Cookie 属于 API 主机，同源代理无法共享登录）。新邮件的链接不再指向 metro：usersrv 一律用 `auth.apps.ozid.origin`（中央 OzID）；`auth.apps.metro` 只在过渡期服务升级前发出的旧邮件，令牌过期后可从 usersrv 配置里删除。metro 的产品入口自 T11 起已切换到 OzID：`metro-web` 没有账号表单，`/account/verify-email` 与 `/account/reset-password` 只服务旧邮件。CI 的 `metro-web-image` 任务（`scripts/metro-web-smoke.sh`）以示例地址构建并运行镜像，并检查缺少地址、同源 `/api` 时构建失败。

前端 `/healthz` 仅检查静态服务，不代表后端可用；后端就绪状态检查 `/readyz`。Nginx 在请求时解析后端地址，后端暂时不存在不会阻止静态站点启动。默认 resolver 使用 Docker 内置 DNS `127.0.0.11`，运行容器时需加入自定义 Docker 网络（Compose 默认创建此类网络），而不是 Docker 默认 bridge。

```bash
docker run --rm --network trip-map_default -p 8088:80 \
  -e BACKEND_UPSTREAM=backend:18081 \
  ghcr.io/kongken/mono-trip-map-web:main
```

后端见 [后端初始化](backend.md)；部署见 [部署与发布](deployment.md)。镜像中不包含真实 `config.tripmap.yaml` 或 `.env`，生产配置在运行时挂载。镜像发布只完成构建与上传，不会自动部署服务。
