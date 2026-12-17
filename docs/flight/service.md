# flight 服务（首切片：本地机场目录与内网查询）

`cmd/flight` 是 flight 业务的第一个服务（需求见 [kongken/mono#137](https://github.com/kongken/mono/issues/137)）：启动时读取 [试点机场目录导入](airport-catalog.md) 生成的 JSON，校验后建立内存索引，通过内网 gRPC 提供机场查询。代码在 `internal/flight/`，契约在 `proto/flight/v1/`。**目录里有某个机场，不代表存在或当前有直飞航线**；本服务不做航班状态、列表或打分。

## 当前已实现

- 只读本地目录文件，不联网，不用数据库、对象存储（S3/filesrv）或供应商凭据；查询没有任何持久化副作用。
- 启动时严格校验目录（见下），通过后在内存里建索引；默认（`catalog.mode: static`）之后不再读文件，也不热更新（换目录要重启）。`catalog.mode: managed` 时可经受保护的 `CatalogSnapshotService` 原子替换快照，见 [目录快照的受控发布与回滚](catalog-release.md)。
- 内部 gRPC：`flight.v1.AirportService`（`GetAirport`、`ListAirports`）、`flight.v1.AirlineService`（`GetAirline`、`ListAirlines`，可选）与 `flight.v1.SystemService`（`GetStatus`）。
- 可选的全球机场目录：`flight.v1.AirportDirectoryService`（`GetDirectoryInfo`、`SearchDirectoryAirports`、`GetDirectoryAirport`）只读 [#159 的 OurAirports 全量离线版本](ourairports-offline.md)，提供范围/代码/国家过滤、有界稳定分页与按源 ID 详情；独立于上面的 20 站目录，未配置或版本损坏都不影响它，见 [全球机场目录索引](airport-directory.md)。
- HTTP 只有 `/ping` 与 `/readyz`（监听范围见下），没有业务路径；机场查询可经默认关闭的 BFF `bff.flight.v1` 访问（见下）；独立前端 `apps/flight`（已接 BFF，未部署）见 [机场查询 Web](web.md)。
- 默认不部署：`make dev` 不启动它，`compose.stack.example.yaml` 与 K8s 示例也不含它。独立镜像（`deploy/flight/Dockerfile`，不含任何机场数据）、opt-in 的预览配置示例、运行说明、验收与回滚见 [机场查询预览](preview.md)。

## 运行

```sh
# 1. 生成目录（输入获取与参数见 airport-catalog.md）
go run ./cmd/flight-import-airports -input ~/data/airports.csv -output airports.pilot.json \
  -snapshot-date 2026-12-08 -retrieved-at 2026-12-08
# 2. 本地配置（config.flight.yaml 已被 Git 忽略；internal_auth 用 make dev-secrets 生成的公钥）
make dev-secrets
cp config.flight.example.yaml config.flight.yaml
# 3. 启动：HTTP :18092（见下方“HTTP 监听范围”），gRPC 127.0.0.1:18093（h2c）
make dev-flight
curl -s http://127.0.0.1:18092/readyz
```

配置（`config.flight.example.yaml`）：

| 配置 | 含义 |
| --- | --- |
| `catalog.path` | 目录 JSON 路径，必填；managed 模式下是原子替换的本地 last-known-good 快照 |
| `catalog.mode`、`catalog.max_bytes`、`catalog.max_age` | `static`（默认，行为不变）或 `managed`（允许 BFF 受控发布加载快照；没有有效本地快照时启动但不就绪）；后两项仅 managed，见 [受控发布](catalog-release.md) |
| `grpc.listen`、`grpc.transport` | 内网监听地址；默认 TLS（需 `cert_file`/`key_file`），本地示例显式用 `h2c`，与其他服务相同 |
| `airlines.path` | **可选**：航司查询样本 JSON（[航司目录种子](airline-catalog.md)，示例为 `internal/flight/airlines/seed/airlines.pilot.json`）。省略则不加载，机场服务完全不受影响 |
| `airport_directory.path`、`airport_directory.max_bytes` | **可选**：一个 `ourairports_offline` 版本目录与读取上限（默认 256 MiB，与 `catalog.max_bytes` 无关）。省略则目录方法 `FAILED_PRECONDITION`；已配置但校验失败不会阻止启动，目录方法 `UNAVAILABLE`，`/readyz` 与机场/航司不变。见 [全球机场目录索引](airport-directory.md) |
| `airport_directory.backend`、`airport_directory.postgres.{dsn,dsn_file,max_conns,query_timeout}` | **可选**：默认 `snapshot`；显式 `postgres` 时改读数据库中已发布的版本（只读登录，与 `path`/`max_bytes` 互斥）。数据库不可用不阻止启动、不影响 `/readyz`，目录方法 `UNAVAILABLE`。见 [PostgreSQL 存储与只读查询后端](airport-directory-postgres.md) |
| `internal_auth` | 受信 BFF 公钥：`issuer`（`tripmap-bff`）、`audience`（`flight`）、`trusted_keys`；必填 |

### HTTP 监听范围

HTTP 由 Butterfly 框架启动（`gin` 的 `Run()`），只读环境变量 `PORT`（`make dev-flight` 用 18092），**实际监听 `*:PORT`，即所有网卡，不是回环**——仓库里所有 Butterfly 服务（bff、tripmap、metro、timeline、usersrv、filesrv）都是这样，框架没有绑定地址的配置项，`grpc.listen` 只管 gRPC。已用真实进程验证：`ss -ltn` 显示 gRPC 为 `127.0.0.1:18093`，HTTP 为 `*:18092`，从本机非回环地址也能访问 `/readyz`。

因此：

- HTTP 路由只有 `/ping` 和 `/readyz`，响应只含是否就绪和依赖名 `airport_catalog`，没有业务数据，也没有业务路径；机场查询只在 gRPC，且需要 BFF 凭证。这一点由 `cmd/flight` 的进程级测试和 `internal/flight/app` 的路由测试固定。
- 不要把 HTTP 端口发布到公网或不受信网络：用主机防火墙、容器/Pod 的网络策略或 Service 的内网暴露范围，只放行探针和运维所在的内网；本地开发机上同样可以用防火墙限制 `PORT`。
- 要在进程层面绑定回环，需要改框架或自行管理 HTTP 监听，与其他服务不一致，本切片没有这样做。

## 启动校验与就绪

`catalog.Parse` 对目录文件是严格的，任何一条不满足都会拒绝整个文件（一次列出最多 20 条问题）。机场字段的规则与导入程序共用同一份实现（`internal/flight/catalog/rules.go`），所以导入成功写出的目录一定能被服务加载（有模糊测试固定这一点）：

- JSON 格式错误、有未知字段或文档之后还有多余内容；`schema_version` 不是 1；
- `source.name` 为空、`source.input_sha256` 不是 64 位小写十六进制、`snapshot_date`/`retrieved_at` 不是 `YYYY-MM-DD`；
- `airports` 为空；
- 机场的 `iata_code`（三个大写字母）、`icao_code`（三到四位大写字母或数字）、`source_id`、`name`、`country_code` 缺失或格式不对；
- 经纬度缺键或为 `null`（不会当成 0；真实的 `0` 是合法坐标）、或超出范围（纬度 ±90、经度 ±180）；
- `timezone` 既不是可加载的 IANA 区域名也不是 `unknown`（`unknown` 原样保留，不推断）；
- 同一 IATA 代码、ICAO 代码或源 ID 重复——整体拒绝，不选一条、也不覆盖。

文件缺失或校验失败时 `Bootstrap` 返回错误：Butterfly 会让进程以非零状态退出（panic），gRPC 监听不会打开，进程不会报告就绪。进程内如果索引未装载（例如测试里单独启动 HTTP 路由），`/readyz` 返回 503，`airport_catalog` 为 `false`。校验通过、索引装载完成后 `/readyz` 返回 200，`SystemService.GetStatus` 的 `airport_catalog` 为 `true`。

## 航司查询样本（可选）

配置 `airlines.path` 后，启动时用与 `flight-check-airlines -strict` 相同的规则严格校验种子并建内存索引；文件缺失或非法时进程启动失败。此时 `/readyz` 多一个 `airline_catalog` 依赖；没有配置时该依赖不存在，也不影响机场目录的就绪。

`flight.v1.AirlineService` 的两个方法与机场方法一样标记为 `anonymous`（仍验证签名、方法绑定、`aud=flight`）：

- `GetAirline`：`oneof code { iata_code, icao_code }`，大小写不敏感。格式错误是 `INVALID_ARGUMENT`，样本里没有是 `NOT_FOUND`，**没有配置航司目录是 `FAILED_PRECONDITION`**（“未配置”，与“没有”和故障都不同）。
- `ListAirlines`：`query` 为空列出样本；否则在名称里做大小写不敏感的子串匹配，并匹配完整的 IATA/ICAO 代码（最长 100 个字符），按 IATA 升序；`limit` 缺省 50、上限 100，负数非法；返回 `total_matches` 与 `truncated`。

未知值保持未知：缺少的 IATA/ICAO 为未设置，`operating_model` 为 `Unknown` 时没有证据，`group` 未设置，`hubs` 为空，`as_of` 在来源没给适用日期时未设置。响应带 `AirlineCatalogInfo`（来源、许可、范围说明与复核日期、摘要、航司数）。样本不代表完整名单，也不证明任何航班由谁承运。详见 [航司目录种子](airline-catalog.md)。

## 契约

两个机场查询方法与 `SystemService.GetStatus` 均标记为 `anonymous`，允许有效 BFF 凭证不带用户 subject（目录没有用户数据），但每次仍验证受信签名、方法绑定和 `aud=flight`：无凭证、错误受众、不受信密钥、为其他方法签发的凭证一律 `UNAUTHENTICATED`。健康检查的凭证规则不变；`anonymous` 不等于无签名访问。

**`GetAirport`**：`oneof code { iata_code, icao_code }`，大小写不敏感。同一机场用 IATA（`HKG`）和 ICAO（`VHHH`）查到的是同一条记录。格式不对或未指定代码是 `INVALID_ARGUMENT`；目录里没有是 `NOT_FOUND`（目录只含明确装载的试点机场，不代表全球覆盖）。

**`ListAirports`**：`query` 为空时列出目录；否则在机场名称或服务城市里做大小写不敏感的子串匹配（空白折叠，不做重音折叠；最长 100 个字符）。结果始终按 IATA 代码升序，所以稳定；`limit` 缺省 50、上限 100（更大的值被调低），负数是 `INVALID_ARGUMENT`。响应有 `total_matches`（截断前的匹配数）和 `truncated`；没有匹配是空列表加 `total_matches=0`，不是错误。

两个响应都带 `CatalogInfo`：`schema_version`、来源名称/URL/许可、`source_version`、`snapshot_date`、`retrieved_at`（导入时没有提供的保持未设置，不编造）、`input_sha256`、时区来源与版本、已装载机场数。`Airport` 字段与导入 JSON 一致：`source_id`、`iata_code`、`icao_code`、`name`、`service_city`（来源没有时为空）、`country_code`、`latitude_deg`、`longitude_deg`、`timezone`（已核对的 IANA 区域名，或 `unknown`）。

## 边界与后续

- 文件读取（`internal/flight/catalog` 的 `LoadFile`/`Parse`）与内存查询（`Index`）分开，查询契约不暴露文件。目录快照经 BFF 从 filesrv 受控发布到 flight（[catalog-release.md](catalog-release.md)）：flight 只提供受保护的 `LoadCatalogSnapshot`，不持有 S3 凭证，也不 import filesrv 客户端；查询契约不变。
- `flight` 是独立业务目录：`cmd/flight` 与 `internal/flight` 不得 import 其他业务目录（`make check-import-boundaries` 覆盖），也不依赖 S3 客户端（现有守卫已检查所有服务入口）。
- BFF 已有独立 `proto/bff/flight/v1` / `internal/bff/flight` 适配，只暴露 `GetAirport/ListAirports` 与（flight 配置了航司目录时可用的）`GetAirline/ListAirlines`。默认无配置无路由；同时配置 `upstreams.flight` 与 `grpc.services.flight` 才启用。浏览器不需要会话/CSRF，签名内网调用不伪造用户身份。字段与查询语义和内部契约一致；未知值、缺失来源版本/日期保持未知。详见 [BFF 机场目录](../bff.md#匿名机场目录flight)。
- flight 故障时，BFF 机场查询返回脱敏 `UNAVAILABLE`；BFF `/readyz/flight` 单独报告 HTTP/签名 gRPC 健康，不影响或延迟 BFF 全局 `/readyz` 与其他产品。flight 自身 `/readyz` 仍检查已加载目录。

## 测试

全部离线，不调用第三方数据 API；夹具是导入器的 golden 输出（`internal/flight/catalog/testdata/`），所以服务测的就是导入器真实写出的格式。

- `go test ./cmd/flight`：启动真实二进制（Butterfly 读配置、`PORT` 上提供 HTTP）：有效目录时 `/readyz` 为 200 且没有业务路径；目录缺失或非法时进程非零退出、HTTP 端口无响应。
- `go test ./internal/flight/...`：`airlines` 的索引与搜索、`application`/`app` 的航司 gRPC（未配置为 `FAILED_PRECONDITION`、代码与名称查询、`NOT_FOUND`、上限、签名与凭证）、`catalog` 的加载校验与索引（重复代码、非法坐标/时区、未知字段、截断文件、搜索与排序）；`app` 的端到端 gRPC（凭证拒绝：无凭证、错误受众、不受信密钥、错方法凭证；签名匿名查询成功；`HKG`/`VHHH` 同一记录；名称/城市搜索；空结果；稳定排序；默认与最大上限；未知值保持未知；`/readyz`；HTTP 只有两条路由；缺文件、非法目录和重复代码时不就绪也不监听）；`config` 的示例配置校验。
- `make check-import-boundaries`、`buf lint --path proto/flight`（仓库其余 proto 的既有 lint 问题不在本切片范围）。

## 当前限制

- 全球机场目录的限制（启动时加载一次、简单子串搜索等）见 [全球机场目录索引](airport-directory.md#当前限制与后续)；它不改变本节下面各条对 `AirportService` 的描述。
- 只服务目录文件里的机场（默认试点：HKG、SZX、CAN、SIN、BKK、TPE；`-preset asia` 另含 14 个，见[机场目录](airport-catalog.md)），不承诺全球覆盖；不能用来判断某条航线是否存在或当前有哪些直飞。
- static 模式下目录只在启动时加载，更新需要重启；managed 模式下只能经 BFF 受控发布替换，没有定时同步、供应商实时数据或浏览器管理页。
- 搜索是简单子串匹配，没有相关度排序、拼音或重音折叠；`ListAirports` 没有分页，只有上限。
- 没有默认启用的部署：镜像与 opt-in 预览示例见 [机场查询预览](preview.md)，没有线上环境；BFF 公开查询默认未启用；前端 `apps/flight` 的联调与测试见 [机场查询 Web](web.md)。
