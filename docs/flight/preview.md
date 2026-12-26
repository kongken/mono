# 机场查询预览（flight：独立镜像、内网配置与验收）

需求见 [kongken/mono#145](https://github.com/kongken/mono/issues/145)。本文把已有的几块拼成一条**可重复验收、可回滚、默认关闭**的预览链路：`apps/flight`（[机场查询 Web](web.md)）→ 现有 BFF 的匿名 `bff.flight.v1`（[BFF](../bff.md#匿名机场目录flight)）→ 签名内网 gRPC → `flight` 服务（[flight 服务](service.md)）→ 只读挂载的机场目录 JSON。

**当前状态：没有任何线上部署。** 仓库里所有地址都是保留示例域名（`flight.example.com` 是页面，`api.example.com` 是 BFF）；没有真实域名、DNS、Cloudflare、线上 bucket 或 Secret，也没有启用生产部署。本文区分“已经在本机用示例域名验证过的”与“上线前必须由人填入真实值并逐项验收的”（见[最后两节](#已验证的与待人工验收的)）。

## 交付物

| 文件 | 作用 |
| --- | --- |
| `deploy/flight/Dockerfile` | 独立 `flight` 服务镜像（`ghcr.io/kongken/mono-flight`）。只复制 `cmd/flight`、`internal/flight`、`internal/platform`、`pkg` 与共享迁移目录比对所需的 SQL 文件，构建阶段运行 `internal/flight`、`internal/platform`、`cmd/flight` 的测试，越界 import 会使构建失败；最终镜像是 distroless nonroot，只有 `/flight` 一个文件，**不含任何机场数据、配置或密钥** |
| `.github/workflows/docker-publish.yml` | 矩阵登记 `flight`（发布检查）；`internal/release` 的 `publishedMatrix` 同步登记，漏登记或登记错会使测试失败 |
| `deploy/flight/config.flight.preview.example.yaml` | flight 的预览配置示例：目录在 `/catalog/`（只读挂载）、gRPC 默认 TLS、只信任 BFF 公钥 |
| `deploy/flight/config.bff.flight-preview.example.yaml` | BFF **叠加片段**：只含 flight 的 HTTP 探针上游、TLS gRPC 服务、一个保留既有信任根的 `ca_file`（用已受信 CA 签发时不需要）和一个精确来源；合并进私有 `config.bff.yaml` 才启用 flight |
| `deploy/flight/compose.preview.example.yaml` | 叠加在 `deploy/compose.stack.example.yaml` 之上的 opt-in 示例：`flight`（不发布端口）、`flight-web`（按绝对 BFF 地址就地构建）、BFF 多挂一个 CA |
| `scripts/flight-preview-catalog.sh` | 从官方 OurAirports `airports.csv` 生成六站目录，并写出来源记录 |
| `scripts/flight-preview-acceptance.sh` | 可重复的端到端验收（目录生成 + 真实二进制 + 真实 BFF + 真实 Chromium） |
| `internal/e2e/flight_preview_test.go`、`apps/flight/tests/preview/` | 验收本体（`TestFlightPreviewAcceptance` 与 Playwright 用例） |
| `internal/release/flight_preview_test.go` | 守卫上述文件：镜像依赖边界、配置通过服务自己的校验、BFF 叠加片段只启用 flight、compose 叠加不发布端口 |

默认值都没变：`compose.stack.example.yaml`、`config.bff.example.yaml`、K8s 示例与反向代理示例不提 flight，BFF 在没有同时配置 `upstreams.flight` 与 `grpc.services.flight` 时不挂机场路由，`/readyz/flight` 返回 404，全局 `/readyz` 与现有产品鉴权不受影响。

## 独立服务镜像与发布检查

```sh
docker build -f deploy/flight/Dockerfile -t flight:preview .
```

- **依赖边界**：构建阶段只有 flight 自己与 `internal/platform`，所以 flight 一旦 import 其他业务或 BFF，`go build`/`go test` 就找不到包，镜像构建失败（与 tripmap、metro、timeline 镜像同一做法）。`internal/release` 的 `TestFlightImageIsBuiltFromFlightAndPlatformOnly` 另用 `go list -deps -test` 在不依赖 Docker 的情况下检查同一件事：编译与测试用到的每个本仓库包都在 Dockerfile 的 `COPY` 范围内，没有复制其他业务代码、`apps`、`packages`、密钥或名为 `airports*` 的文件，最终阶段只复制二进制，且没有 `ARG`（不会把地址或 Secret 烘进镜像）。
- **不含供应商数据与凭据**：导入器的合成夹具（`internal/flight/catalog/testdata`）只留在构建阶段，不进入最终镜像；机场目录 JSON 是运行时挂载的文件，不是镜像内容。
- **端口**：镜像声明 `18092`（HTTP：`/ping`、`/readyz`）与 `18093`（签名 gRPC）。**两个都只给内网**：Compose 叠加只 `expose`，不写 `ports`；其他环境用网络策略/Service 范围限制（HTTP 由 Butterfly 监听 `*:PORT`，见 [flight 服务](service.md#http-监听范围)）。
- **发布检查**：`docker-publish.yml` 在每个 PR 上按矩阵构建，推送到 main 或打标签时才发布；`flight-web` 条目沿用保留示例地址，是构建检查，不是可部署产物（见下节）。

## 生成预览目录（官方开放数据）

```sh
# 需要网络。每次运行一个新的快照目录；deploy/flight/data/ 已被 .gitignore 忽略
scripts/flight-preview-catalog.sh deploy/flight/data/snapshots/20261211T120000Z
```

**快照永不被覆盖，失败不留痕。** 脚本在目标旁边的暂存目录里下载/复制 CSV、运行导入器、写来源记录，并核对目录里记录的 `input_sha256` 等于该 CSV 的摘要；三件套（`airports.csv`、`airports.pilot.json`、`airports.pilot.provenance.txt`）一致后，才用一次目录重命名整体发布。目标目录必须不存在（或是空目录），否则脚本拒绝并退出 2；导入器失败（输入缺机场、CSV 损坏等）时暂存目录被清掉、目标目录不会出现，更早的快照一字节不变。因此重跑要换一个新目录（省略参数时默认 `flight-preview-data/<UTC 时间戳>`）；`FLIGHT_AIRPORTS_CSV` 指向的本地文件只被复制、不会被修改。`internal/release` 的 `TestFlightPreviewCatalogScriptNeverBreaksASnapshot` 用真实脚本固定了这些行为（含“失败重跑后旧 CSV/JSON/来源记录仍逐字节一致”）；导入器本身没有改动。

脚本下载 OurAirports 数据页所指向的 `airports.csv`（Public Domain），用已合入的导入器生成 HKG/SZX/CAN/SIN/BKK/TPE 六站 JSON，并在旁边写 `airports.pilot.provenance.txt`：来源、取得日期、上游响应的 `Last-Modified`/`ETag`、`airports.csv` 与输出 JSON 各自的 SHA-256、导入命令与仓库提交。要离线复现，保留快照里的 `airports.csv`，设置 `FLIGHT_AIRPORTS_CSV` 与 `FLIGHT_RETRIEVED_AT`（原下载日期）、指向一个新快照目录再运行，CSV 与目录 JSON 字节一致；`input_sha256` 相同即输入相同。

- **资料日期不编造**：`FLIGHT_SNAPSHOT_DATE` 不设置时，目录里的 `snapshot_date` 是 `null`，页面显示“资料日期：未提供”；上游响应头的 `Last-Modified` 只记在来源记录里，**不**当作快照日期。
- 上游文件每天更新：换一次下载就会得到不同的 `input_sha256`，必须同时更新取得日期；已验证的旧快照要保留（见[回滚](#换目录重启首次就绪检查与回滚)）。

**本次实际取得的记录**（2026-12-11 在开发机上运行；这是一份历史记录，不是仓库提交的数据）：

| 项 | 值 |
| --- | --- |
| 下载地址 | 数据页的下载入口，重定向到 OurAirports 官方数据镜像上的 `airports.csv` |
| 取得日期 | 2026-12-11 |
| 上游 `Last-Modified` | Fri, 11 Dec 2026 02:53:56 GMT（仅记录，不是快照日期） |
| `airports.csv` SHA-256 | `fc01f53f6bf92a1082836cc6d0c80d4cb35182c8003555f4e56ec60c90765921` |
| `airports.pilot.json` SHA-256 | `3ff4219bff7991646b0f1586f78210671742db11b758c4a6d477a49f9f7096fa` |
| 资料日期 / 版本 | 未提供（`null`） |
| 导入基线 | 仓库 `440a5468a5dd0ceed9823a07b26ded5367cc1f28` |

## 运行拓扑与配置

```mermaid
flowchart LR
  B[浏览器 匿名 无 Cookie] -- HTTPS --> W[flight-web 静态页 flight.example.com]
  B -- "HTTPS Connect POST (credentials: omit)" --> A[BFF api.example.com/api]
  A -- "签名 gRPC (TLS) 内网" --> F[flight 18093]
  A -- "HTTP /readyz 探针 内网" --> F
  F --> C[(只读目录 JSON)]
```

1. **flight**：复制 `deploy/flight/config.flight.preview.example.yaml` 为私有 `deploy/flight/config.flight.yaml`（已被 `.gitignore` 忽略），目录挂到 `/catalog/airports.pilot.json`（`:ro`），挂载 BFF **公钥**（`kid` 必须等于 BFF 的 `internal_auth.kid`）与 flight 自己的证书/私钥；各文件在宿主机上的位置见[下节](#宿主机路径与文件权限)。HTTP 探针与 gRPC 都不发布到公网。镜像是 distroless，没有 shell 或 `wget`，所以容器内没有 `HEALTHCHECK`；独立健康探针是 flight 自己的 `/readyz`（由编排器的 HTTP 探针或内网探测调用）和 BFF 的 `/readyz/flight`。
2. **BFF**：把 `config.bff.flight-preview.example.yaml` 的三处合并进私有 `config.bff.yaml`：`upstreams.flight`（flight 的 HTTP 探针地址）、`grpc.services.flight`（地址、`transport: tls`、证书里有的 `server_name`），必要时调整 `grpc.ca_file`（**不要覆盖已有的，见下**），以及 `cors_allowed_origins` 里**精确**增加预览页面的来源。BFF 的配置是启动快照，改完要重启。`internal_auth.issuer` 要与 flight 的 `internal_auth.issuer` 一致（示例都是 `tripmap-bff`）。
3. **页面**：必须以目标环境 BFF 的**绝对** HTTPS 地址重新构建，见下节。
4. **Compose 叠加**：`docker compose -f deploy/compose.stack.example.yaml -f deploy/flight/compose.preview.example.yaml up -d`。叠加里 BFF **不 `depends_on` flight**：flight 起不来不会拖住 BFF 或现有产品。

### 保住 BFF 已有的 TLS 上游信任

BFF 对**全部** TLS 上游（usersrv、tripmap 等）共用同一个信任池，也就是 `grpc.ca_file` 这一个文件（`internal/bff/upstream/upstream.go` 里一个 `x509.CertPool`）。所以**不能把已有的 `ca_file` 换成只给 flight 签发的 CA**：BFF 重启后所有原有 TLS 上游都会因证书不被信任而失败（全局 `/readyz` 变红）。按以下顺序选择，不改变 BFF 的 TLS 或就绪实现，也不绕过任何校验：

1. **首选：用已被信任的 CA 给 flight 签发证书**，`grpc.ca_file` 保持原样不动（叠加片段里的 `ca_file` 行不要合并，Compose 叠加里 BFF 的额外挂载也不要）。
2. **不同的 CA：做一个保留所有旧信任根的 bundle**，写成**新文件**，把 `ca_file` 指向它，旧 CA 文件原样保留（它同时是回滚目标）：

   ```sh
   cat deploy/secrets/ca.pem deploy/secrets/flight-ca.pem > deploy/secrets/ca-bundle.pem   # 旧根在前，一个都不能少
   ```

   然后挂载为 `/secrets/ca-bundle.pem`（`compose.preview.example.yaml` 已有这一行），`ca_file` 改成 `/secrets/ca-bundle.pem`。
3. 如果现有上游全是 h2c（与 `config.bff.example.yaml` 一致），还没有 `ca_file`，新文件里只有 flight 的 CA 即可。

**核验**：重启 BFF 后，至少对一个已有的 TLS 上游做一次真实调用（例如登录态下的 tripmap 请求，或其 `/readyz` 依赖项），并确认全局 `/readyz` 为 200，再看 `/readyz/flight`。验收（`TestFlightPreviewAcceptance`）按此建模：现有产品是 TLS 上游、由一个 CA 签发，flight 由另一个 CA 签发，BFF 用二者的 bundle；子测试还证明了只含 flight CA 的信任池会让现有 TLS 上游失败，而撤销 flight 配置（回到原来的 `ca_file`）后一切照常。

h2c（不加密的 HTTP/2）仍是支持的传输，只限回环或明确批准的受信内网，两端 `transport` 必须一致且不要 `ca_file`/`server_name`；预览示例默认用 TLS。

### 宿主机路径与文件权限

`compose.preview.example.yaml` 的路径相对 `deploy/`（与 `compose.stack.example.yaml` 一致），仓库根目录下对应的宿主机位置如下（都不进 Git：`.gitignore` 已忽略 `deploy/flight/data/`、`deploy/flight/config.flight.yaml`、`deploy/secrets/`）：

| Compose 里的来源 | 宿主机路径（仓库根目录起） | 内容与来源 |
| --- | --- | --- |
| `./flight/config.flight.yaml` | `deploy/flight/config.flight.yaml` | 复制 `deploy/flight/config.flight.preview.example.yaml`，只含路径与受信公钥，没有 Secret |
| `./flight/data/airports.pilot.json` | `deploy/flight/data/airports.pilot.json` | 当前生效快照的 JSON 副本；快照本身在 `deploy/flight/data/snapshots/<时间戳>/`（脚本输出，含 CSV 与来源记录，永不覆盖） |
| `./secrets/bff.pub` | `deploy/secrets/bff.pub` | BFF 的**公钥**（不是 `bff.key`） |
| `./secrets/flight.pem`、`flight.key` | `deploy/secrets/flight.pem`、`deploy/secrets/flight.key` | flight 的服务证书（SAN 含 BFF 配置的 `server_name`，如 `flight`）与私钥 |
| `./secrets/ca-bundle.pem`（BFF） | `deploy/secrets/ca-bundle.pem` | 见上节；用首选方案时没有这一项 |

```sh
# 1. 目录快照 → 生效文件（先写临时名再原子重命名）
S=deploy/flight/data/snapshots/20261211T120000Z
scripts/flight-preview-catalog.sh "$S"
cp "$S/airports.pilot.json" deploy/flight/data/.airports.pilot.json.new
mv deploy/flight/data/.airports.pilot.json.new deploy/flight/data/airports.pilot.json
# 2. flight 配置
cp deploy/flight/config.flight.preview.example.yaml deploy/flight/config.flight.yaml
# 3.（示例）用已被信任的 CA 给 flight 签发证书；真实值与 CA 私钥只在私有环境里处理
openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -keyout deploy/secrets/flight.key -subj "/CN=flight" -out flight.csr
openssl x509 -req -in flight.csr -CA deploy/secrets/ca.pem -CAkey <existing-ca-private-key> -CAcreateserial -days 90 \
  -extfile <(printf 'subjectAltName=DNS:flight\nextendedKeyUsage=serverAuth\n') -out deploy/secrets/flight.pem
openssl verify -CAfile deploy/secrets/ca.pem -verify_hostname flight deploy/secrets/flight.pem
```

**权限**：`flight` 镜像以非 root 用户运行（distroless `nonroot`，UID/GID 65532），挂载文件必须对这个用户可读，但**私钥不能对所有用户可读**：

```sh
sudo chown 65532:65532 deploy/secrets/flight.key && sudo chmod 0400 deploy/secrets/flight.key   # 只有服务用户可读
chmod 0644 deploy/secrets/flight.pem deploy/secrets/bff.pub deploy/flight/config.flight.yaml   # 公开信息
chmod 0755 deploy/flight/data deploy/flight/data/snapshots && chmod 0444 deploy/flight/data/airports.pilot.json   # 目录可进入，文件只读
```

- `flight.key` 是唯一的私钥文件，不要设成 `0644`/`0666`，也不要放进 flight 以外的容器；BFF 的签名私钥 `bff.key` 永远不挂给 flight（flight 只有 `bff.pub`）。
- 目录 JSON、配置与证书是公开信息，`0644`/`0444` 即可；挂载本身带 `:ro`，容器内不可写。
- rootless Docker、用户命名空间重映射或 Kubernetes 的 `runAsUser`/`fsGroup` 下，UID 的对应关系不同：原则不变——只让服务用户（或其组）读私钥。

### 页面（flight-web）必须按目标地址重建

`deploy/flight-web/Dockerfile` 要求构建参数 `VITE_API_BASE_URL`（BFF 的绝对 HTTPS 地址，例如示例 `https://api.example.com/api`），缺失、相对路径、非回环的 `http` 都会让构建失败，且**永远不会回落到合成数据**。`docker-publish.yml` 发布的 `mono-flight-web` 镜像是用示例地址构建的“构建检查”：**不要把它直接上线**，真实部署用目标环境的地址按 `compose.preview.example.yaml` 里的 `build:` 或自己的流水线重新构建。Nginx 只提供静态文件，没有 `/api` 代理，页面直连 BFF 的规范地址。

## 安全与访问边界

- 浏览器经 HTTPS 调 BFF 的两个匿名方法（`GetAirport`、`ListAirports`），每次 `credentials: omit`：没有 Cookie、Authorization、CSRF 或用户头，不依赖账号、OzID 或会话，BFF 也不为这条路径伪造用户身份；flight 每次仍验证 BFF 的签名、方法绑定和受众 `flight`。
- **来源只放行明确的预览来源**：`cors_allowed_origins` 是精确匹配的列表，同站点的兄弟子域、不同端口、`http`、尾点、大小写变体、`null` 与 `*` 都得不到 `Access-Control-Allow-Origin`（预检与 POST 都由验收覆盖；真实浏览器里，来源未列出的页面读不到应答，页面显示“暂不可用”，不是数据也不是“没有”）。注意这个列表是 BFF 全局的：预览来源加进去后，对 BFF 的其他路径同样被视为可信前端（它们仍要求各自的会话与 CSRF）；预览页面的静态代码只调用上述两个方法。
- 合成数据只存在于测试构建；预览与镜像都没有。目录里有某个机场不代表有航线。
- 仓库只使用保留示例域名与占位路径；真实域名、环境值、证书、密钥与 Secret 只放私有副本或挂载的 Secret，不进入仓库。

## 验收

```sh
scripts/flight-preview-acceptance.sh [目录]    # 需要 go、node（npm ci）与 Playwright 的 Chromium
```

脚本先运行 `scripts/flight-preview-catalog.sh`（需要网络，下载官方文件；快照目录默认 `flight-preview-data/<UTC 时间戳>`，不覆盖已有目录），再运行 `TestFlightPreviewAcceptance`；也可只跑后半：`FLIGHT_PREVIEW_E2E=1 FLIGHT_PREVIEW_CATALOG=<airports.pilot.json> go test ./internal/e2e -run '^TestFlightPreviewAcceptance$' -count=1 -v`。没有这两个环境变量时测试会跳过，目录是合成夹具时会直接拒绝。CI 的 `flight-preview` 任务不允许跳过。

它启动的是：

- **真实 `flight` 二进制进程**，配置取自 `config.flight.preview.example.yaml`（只替换挂载路径与监听地址，示例里缺任何一项都会失败）：TLS gRPC、目录是只读文件（目录与文件权限均为只读）、只信任 BFF 公钥；
- **真实 BFF 处理链**，设置取自 BFF 叠加片段与 compose 叠加（精确预览来源、TLS 与 `server_name`、页面构建参数）；现有产品用签名的 tripmap 状态桩表示，它是**由另一个 CA 签发的 TLS 上游**，BFF 的信任池是两个 CA 的 bundle（flight 的 CA 单独存在会让它失效，见上文）；
- 页面按 `VITE_API_BASE_URL=https://api.example.com/api` 构建，在**真实 Chromium** 里使用保留示例来源 `https://flight.example.com`（页面）、`https://api.example.com`（BFF）与未列出的 `https://other.example.com`。Chromium 只被告知把 `*.example.com` 连接发到本机 HTTPS 前端（该规则同时替换端口，来源本身与示例一致），没有真实 DNS 或外网。

覆盖（桌面 1280 与手机 390 两个视口）：

| 场景 | 判定 |
| --- | --- |
| 真实开放目录 | 目录由 OurAirports 官方文件生成，拒绝合成夹具；期望值（名称、坐标、时区、来源、许可、各日期、SHA-256）都取自目录文件本身 |
| HKG / hkg / VHHH / ` vhhh ` 同一详情 | 详情的 IATA、ICAO、名称、坐标、时区、来源名称与许可、版本/资料日期/下载日期（未知保持“未提供”）一致；当地时间在固定时刻为 16:00（UTC+8）；BFF 层 `GetAirport(HKG)` 与 `GetAirport(VHHH)` 的应答逐字段相同，且带回目录的 `input_sha256` 与取得日期 |
| 官方出港入口 | 链接 `href` 正确、新窗口、`noopener`，没有 iframe，点击前没有任何对官网的请求；点击后新页面落在该地址（官网地址在测试里由本地桩应答，**不联网核对官网内容**） |
| 匿名 | 每个请求都是对两个方法的 POST，没有 Cookie / Authorization / CSRF / 用户头；预置给 API 主机的 Cookie 从未被发送 |
| 来源策略 | 预览来源得到精确回显；兄弟子域、其他端口、`http`、大小写/尾点变体、`null`、`*` 的预检与 POST 都没有 CORS 授权；未列出的页面来源在真实浏览器里显示“暂不可用” |
| 停掉 `flight` | 只让机场查询提示“暂不可用”（不是“没有匹配”，重试仍诚实）；BFF 全局 `/readyz` 仍为 200，`/readyz/flight` 为 503，既有产品（tripmap 状态）仍可调用 |
| 恢复演练 | 目录被换成非法文件后 flight 拒绝启动（进程非零退出、不就绪），BFF 与既有产品照常；恢复先前验证过的文件并重启后 `/readyz/flight` 恢复，同一机场查询返回同样的来源摘要；禁用 flight 上游后机场路由与 `/readyz/flight` 为 404，全局就绪与既有产品不变 |

镜像本身的验证在 CI：`docker-publish.yml` 的 `flight` 与 `flight-web` 矩阵条目构建镜像；`scripts/flight-image-smoke.sh`（CI 的 `flight-images` 任务）把两个镜像作为容器运行并检查。其余守卫是 `go test ./internal/release`（镜像依赖边界与矩阵）、`make check-import-boundaries`。

## 换目录、重启、首次就绪检查与回滚

> 预览默认是 `static` 模式：换目录就是替换文件并重启，如下。受控发布（filesrv/S3 版本、BFF 发布与回滚、flight `catalog.mode: managed`）是另一条路径，见 [目录快照的受控发布与回滚](catalog-release.md)；它要求 `catalog.path` 所在目录对 flight 进程可写，不能再像下面这样只读挂载单个文件。本预览配置不启用它，也不改变上线清单。

目录只在启动时加载，**没有热更新**；换文件必须重启 flight（单实例时重启期间查询会短暂“暂不可用”，BFF 与现有产品不受影响）。

1. **生成并留证**：用 `scripts/flight-preview-catalog.sh deploy/flight/data/snapshots/<新时间戳>` 生成新快照（目录必须是新的；脚本失败时不留任何东西），核对该目录里的 `airports.pilot.provenance.txt`（来源、日期、两个 SHA-256）。**旧快照目录原样保留**——它们就是回滚目标；当前生效的是哪一份，看 `deploy/flight/data/airports.pilot.json` 与哪个快照的 JSON 逐字节相同（`cmp`）。
2. **原子替换**：把新快照的 `airports.pilot.json` 先复制到 `deploy/flight/data/` 下的临时名，再 `mv` 覆盖 `airports.pilot.json`（命令见上节；服务读取的是挂载的这一个文件，不要原地改写）；文件保持只读挂载。
3. **重启**：`docker compose -f deploy/compose.stack.example.yaml -f deploy/flight/compose.preview.example.yaml up -d --force-recreate flight`（重建容器会重新绑定被原子替换的文件；或编排器的滚动重启）。
4. **首次就绪检查**（按顺序，全部通过才算换成功）：
   - flight 进程没有退出；它的 `/readyz` 在内网返回 200（响应含 `airport_catalog: true`）。目录无效时进程会以非零状态退出，gRPC 不监听、不报告就绪。
   - BFF 的 `/readyz/flight` 返回 200（HTTP 与签名 gRPC 都健康；gRPC 连接在 flight 重启后会自动重连，可能需要数秒）。
   - 查询一次并核对来源摘要：`curl -sS -X POST https://api.example.com/api/bff.flight.v1.AirportService/GetAirport -H 'Content-Type: application/json' -H 'Connect-Protocol-Version: 1' -d '{"iataCode":"HKG"}'`，应答的 `catalog.inputSha256` 等于来源记录里的 `airports.csv` SHA-256，`airport.name`、`timezone` 符合预期；`VHHH` 返回同一条记录。
   - 在浏览器（无痕窗口）里按 HKG / VHHH 各搜一次。
5. **回滚（任选其一，按需叠加）**：
   - **恢复前一份已验证快照**：把上一个快照目录里的 `airports.pilot.json` 用同样的“临时名 + `mv`”换回 `deploy/flight/data/airports.pilot.json`，重建 flight，再做上面的就绪检查。验收脚本演练了“非法目录 → 拒绝启动 → 恢复旧文件 → 重启 → 恢复”这条路径。
   - **停用机场查询、保留现有产品**：从私有 `config.bff.yaml` 删除 `upstreams.flight`、`grpc.services.flight`（以及只为预览加的来源，若无他用），并把 `grpc.ca_file` 指回原来的文件（用了 bundle 时；旧 CA 文件一直保留），重启 BFF；机场路由与 `/readyz/flight` 随即为 404，其他产品、全局 `/readyz` 与鉴权不变。flight 与页面可以保留或停止。
   - 仅停掉 flight 也是安全的：机场查询显示“暂不可用”，BFF 全局就绪不受影响。

## 已验证的与待人工验收的

### 已用保留示例域名在本机验证的

- 真实 `flight` 二进制 + 官方开放目录 + 真实 BFF 处理链 + 真实 Chromium，经 `https://flight.example.com`、`https://api.example.com` 与未列出的 `https://other.example.com` 的上述全部场景（记录见 PR）。
- `flight` 镜像在隔离的构建上下文里编译并通过 `internal/flight`、`internal/platform`、`cmd/flight` 的测试（依赖边界）；镜像与容器级检查见 CI。
- 配置示例、BFF 叠加片段与 compose 叠加由测试读取并校验。

### 没有做、不得写成已完成的

- **没有任何联网部署或线上访问**：没有真实域名、DNS、公网证书、CDN 或线上账号；示例域名只在本机被映射到一个 Go 编写的 HTTPS 前端，它**代替**了真实网关。
- **没有对 Nginx/Caddy 网关跑过 flight 的链路**：现有网关场景（`TestGatewayDomainSets`）不含 flight，`reverse-proxy` 示例没有改动；`flight-web` 的 Nginx 配置只由镜像冒烟检查覆盖。
- 官方出港页只验证链接本身，没有请求官网。
- 没有在真实 Kubernetes/Compose 环境、真实 TLS 证书链或真实 BFF 部署上运行；`compose.preview.example.yaml` 的 `docker compose` 解析只由测试按 YAML 校验。

### 上线验收清单（待人工填入真实值并逐项勾选）

- [ ] 真实预览页面域名与 BFF 公开地址已定；`VITE_API_BASE_URL` 用该 BFF 的**绝对 HTTPS** 地址重建 `flight-web`（不使用发布的示例镜像），重建的产物里能搜到该地址。
- [ ] BFF 私有配置：`cors_allowed_origins` 精确加入真实预览来源（含协议与端口、无通配）；合并 `upstreams.flight`、`grpc.services.flight`（`server_name` 在 flight 证书里）；`grpc.ca_file` 保留所有已有信任根（用已受信的 CA 签发，或保留旧根的 bundle），并已用至少一个现有 TLS 上游核验；BFF 与 flight 的 `internal_auth` 的 `issuer`、`kid` 一致，flight 只挂载 BFF 公钥。
- [ ] flight 的 HTTP 探针端口与 gRPC 端口只在内网可达（网络策略/安全组复核），没有公网入口。
- [ ] 目录由 `scripts/flight-preview-catalog.sh` 从官方文件生成到新的快照目录，来源记录存档，挂载为只读；旧快照已保留。
- [ ] `flight.key` 只有服务用户可读（`0400`）；挂载路径与上文表格一致。
- [ ] 独立探针已接入监控：flight 的 `/readyz` 与 BFF 的 `/readyz/flight`；确认 flight 故障时全局 `/readyz` 不变。
- [ ] 在真实网关前重复“匿名搜索 HKG / VHHH 同一详情、官方入口可打开、请求不带 Cookie、其他来源被拒绝、停掉 flight 只影响机场查询”，并保存结果。
- [ ] 演练一次换目录与两条回滚路径（上一节）。

## 全部机场目录：预览与上线前置条件

全球目录（[索引](airport-directory.md)、[BFF](../bff.md#匿名全球机场目录flight)、[页面](web.md#机场入口一个-tab两种来源运行时发现)）由后端是否配置决定是否开放：**页面没有构建开关**，同一份生产页面在打开时用匿名 `GetDirectoryInfo` 发现。「机场」只有一个入口：目录 `READY` 时用全球目录作答，否则用 20 站试点作答并在页内说明范围与原因，试点、航司、地图与周边完全不变。这里列出打开它所需的、**尚未由本仓库完成**的条件。仓库里没有 flight 的 K8s 清单，只有 compose 预览示例。

目录有两种互斥的后端，对 BFF 和页面**完全一样**（同样的契约、同样的发现）；只有 flight 一侧的启用、切换和回滚不同。两种都不需要改页面构建：

| | 快照后端（默认） | PostgreSQL 后端（[显式启用](airport-directory-postgres.md)） |
| --- | --- | --- |
| 数据 | 导入器写出的版本目录（约 36 MB，不在镜像里），flight 容器里**只读挂载** | 用 `cmd/flight-airportdb` 导入为独立版本并发布；服务用只读登录连接 |
| 启用 | 在 `config.flight.yaml` 设置 `airport_directory.path`（可选 `max_bytes`），重启 flight | 写 `airport_directory.backend: postgres` 和 `airport_directory.postgres`（`dsn` 或 `dsn_file`、`max_conns`、`query_timeout`），重启 flight。**此时不能再写 `path` / `max_bytes`**，两者互斥，同时写会让配置加载失败（这是配置错误，不是数据库故障） |
| 换版本 | 换版本目录并重启 flight | 导入新版本 → `status` 核对 → 发布；运行中的服务**无需重启**，下一个请求就读新版本 |
| 回滚 | 把 `path` 指回上一个版本目录并重启 flight | `cmd/flight-airportdb rollback`（回到上一个发布版本，无需重启）；或把配置改回 `backend: snapshot` 并配 `path`，重启 |
| 关闭 | 删除 `airport_directory` 并重启 | 删除 `airport_directory` 并重启（回到“未配置”） |
| 故障 | 版本损坏 → `UNAVAILABLE`，启动不失败 | 数据库不可达、无权限、未迁移、还没发布版本 → `UNAVAILABLE`，启动不失败，不进入 `/readyz` |
| 切换时已打开的页面 | 重启期间目录“不可用”，之后可重试 | 版本一变，旧版本的翻页令牌失效：页面显示“翻页令牌已失效，已回到第一页”（`ABORTED`），不会混合两个版本的结果 |
| 资源 | flight 内存建议至少 256 MiB（稳态约 94 MiB RSS，加载峰值约 175 MiB） | 目录数据不常驻 flight 内存（按请求查询数据库）；需要数据库、迁移、导入/只读两套凭据（Secret，不进仓库）和 ANALYZE，容量与运行方式见 PostgreSQL 文档 |

通用前置条件（仓库里**都没有**完成）：

1. **后端先就绪**：快照后端先确认版本目录已挂载；PostgreSQL 后端先建库、迁移、导入、发布。两者都先确认 `GetDirectoryInfo` 为 `READY`。
2. **BFF**：需要是包含 `bff.flight.v1.AirportDirectoryService` 的版本（旧 BFF 没有这个方法，页面会把它当成“未提供”，把「机场」入口落到试点并写明原因，不会误报故障）；已有的 flight 上游与 gRPC、精确 CORS 来源无需改动。确认网关没有挡住这个服务的路径。
3. **Web**：与目录无关的页面构建不需要改：`VITE_API_BASE_URL` 与（若有）`VITE_FLIGHT_MAP_STYLE_URL` 照旧，**不需要任何目录变量，也不用改 Pages 变量或重新构建**。已部署的旧页面不含目录代码，需要先发布一次带目录代码的页面（同样的构建命令）。
4. **顺序**：先发布含目录代码的页面（目录未配置时「机场」入口仍落在试点并说明范围，只是没有全球结果）→ 带新 BFF → flight 启用所选后端并重启；页面刷新或点“重新检查”后同一个入口改用全球目录作答。每一步都可单独回退。
5. **验收**：预览页面上手动检查桌面与手机：顶层只有「机场」「航司」两个 Tab；目录 `READY` 时「机场」直接是全球目录，默认范围与“全部类型”、分页走完、关闭/直升机/水上/无代码记录有标注、按源编号的详情都正常；非 `READY` 时同一个入口落到 20 站试点并写明原因与范围，**不显示零结果**，“重新检查”期间试点列表与输入框不卸载、不清空；试点详情、航司、地图与周边对比不变；两个目录都有同一源编号的机场时，全球结果卡片与 `?dir=` 详情都有到试点详细页的入口，且试点服务故障时全球目录完全不受影响；浏览器请求不带 Cookie，每次加载只有一次探测；停掉 flight 或让数据库不可用只让入口显示“不可用 / 未能检查”而不是“没有结果”。PostgreSQL 后端另需验证一次发布和一次回滚时，已翻页的页面得到“令牌失效”而不是混合结果。
6. **回滚总原则（都不需要改页面构建）**：按上表对应后端回滚；或回退 BFF（页面把缺少的方法当成“未提供”，入口落到试点并写明原因）。任何一种都不影响 20 站与航司查询。已打开的页面点“重新检查”即可看到新状态。

两种后端的互斥由 flight 的配置校验保证；BFF 和页面不知道也不关心用的是哪一种。

## 当前限制

- 只有首批六个试点机场；不承诺全球覆盖，不能用来判断航线；搜索与展示的限制见 [机场查询 Web](web.md#当前限制)。
- 目录没有热更新、定时同步或 filesrv 分发（不在本范围）；没有航班查询/状态、评分、PostgreSQL 或新的采集任务。
- 航司查询样本是**可选**的：预览配置示例里有一段被注释的 `airlines.path`（指向随仓库提交的种子，需要自行挂载到容器内，镜像不含任何数据）。不启用时航司接口返回 `FAILED_PRECONDITION`，页面显示“航司查询样本暂未开放”，机场预览与验收不变；启用后 flight 的 `/readyz` 多一个 `airline_catalog` 依赖（见 [flight 服务](service.md#航司查询样本可选)）。目录生成脚本与上面的验收仍只覆盖六个默认试点机场。
- 预览没有真实公网/生产切换；上线清单需要有权限的人逐项完成。
