# flight 机场目录快照的受控发布与回滚（filesrv / S3）

需求见 [kongken/mono#138](https://github.com/kongken/mono/issues/138)。已处理好的机场目录 JSON（[导入器](airport-catalog.md)的输出）通过 **filesrv 系统制品层**保存为不可变版本，再由 **BFF 受控发布路径**依次加载进 flight 并切换“当前版本”；失败时 flight 继续使用旧快照，回滚是切回仍在保留期内的旧版本。**本切片不上线、不改生产配置**，不做浏览器管理页、不接供应商实时数据、不做定时自动拉取。

```
发布者（运维，机器调用）──HTTPS + Bearer──► BFF  /ops/flight/catalog/...   （来源网段 + 发布者令牌 + 审计）
                                              │
                      ┌───────────────────────┴───────────────────────┐
              签名 gRPC（release 身份）                       签名 gRPC（release 身份）
                      ▼                                               ▼
   filesrv  SystemArtifactService                    flight  CatalogSnapshotService
   PostgreSQL（版本、校验和、指针、事件）             校验 → 原子写本地 last-known-good → 原子换内存索引
   S3  system-artifacts/…（不可变对象）               （不持有 S3 凭证，也不 import filesrv 客户端）
```

## 责任划分

| 组件 | 负责 | 不做 |
| --- | --- | --- |
| filesrv | 保存不可变版本、校验和、当前/上一版本指针、保留与清理、审计事件；校验“信封”（JSON、`schema_version`、`source`、机场数） | 不理解机场规则（重复代码、坐标等由 flight 终审）；不与用户附件共用任何表、队列或路径 |
| flight | 受保护的 `LoadCatalogSnapshot`：校验大小与 SHA-256、完整目录规则，成功后原子落盘并原子换索引 | 不持有 S3 凭证、不 import filesrv 客户端、不主动拉取 |
| BFF | 发布者鉴权、来源网段、编排（发布 → 从 filesrv 流式拉取 → 流式加载进 flight → 移动指针）、审计 | 不保存目录内容，不返回任何存储地址 |

边界由 `internal/platform/moduleboundary` 固定：`cmd/flight` 不依赖 `pkg/proto/filesrv` 与 `blobstore`/AWS SDK，`cmd/filesrv` 不依赖 `pkg/proto/flight`，业务树互不 import。

## 谁能调用

只有配置的**发布身份**。BFF 为每个配置的发布者 ID（`flight_release.publishers[].id`）签发内部凭证：`subject = release:<id>`、角色 `platform-release`（仅在方法声明 `required_role = "platform-release"` 时才被签入）。filesrv 与 flight 的相应 RPC 都要求这个 subject 前缀加这个角色：匿名、普通登录用户、只有角色名的用户 ID、只有 subject 没有角色的调用全部被拒（`UNAUTHENTICATED` / `PERMISSION_DENIED`）。没有浏览器入口，没有预签名 URL。

BFF 路由 `/ops/flight/catalog/...` 的访问控制（`internal/bff/flightrelease`）：

1. **来源网段**：`flight_release.allowed_cidrs`（与 `admin.*`、`mcp.*` 各自独立；`trusted_proxies`/`forwarded_header` 规则相同）；为空则拒绝所有人，`0.0.0.0/0` 等全开网段启动即报错。
2. **非浏览器**：带 `Origin`、`Sec-Fetch-Site`、`Sec-Fetch-Mode` 的请求一律 403；从不读 Cookie，不回应 CORS。
3. **发布者令牌**：`Authorization: Bearer <token>`，BFF 只保存令牌的 SHA-256（`token_sha256`），以常数时间比较；令牌本身不进配置或仓库。缺失或错误为 401。
4. 一个 BFF 进程同时只运行一个发布操作（并发请求得到 409）；filesrv 的 `expected_active_version_id` 守卫保护多实例场景。

生成令牌与哈希（令牌放在运维自己的 Secret 存储里，至少 128 位随机）：

```sh
TOKEN=$(openssl rand -hex 32)
printf %s "$TOKEN" | sha256sum | cut -d' ' -f1   # 写进 flight_release.publishers[].token_sha256
```

## BFF 路由

| 路由 | 作用 |
| --- | --- |
| `GET /ops/flight/catalog` | 版本列表、当前/上一版本、flight 当前服务的快照、两边是否一致（`in_sync`） |
| `POST /ops/flight/catalog/versions` | 发布：请求体为目录 JSON（`Content-Type: application/json`）。可选 `X-Content-SHA256`（本地文件的 64 位小写十六进制 SHA-256），不一致为 422 且不发送。新版本 `201`，相同字节的再次发布 `200` 且 `created=false`（幂等，不产生新版本） |
| `POST /ops/flight/catalog/versions/{version_id}/activate` | 先加载进 flight，成功后才在 filesrv 移动当前指针 |
| `POST /ops/flight/catalog/rollback` | 回滚到上一版本；可选 JSON 体 `{"target_version_id": "..."}` 指定仍在保留期内的版本 |
| `POST /ops/flight/catalog/sync` | 把 filesrv 的当前版本再次加载进 flight（重启回到旧文件、部分失败后对账）；已一致时什么也不做 |

响应只含版本 ID、序号、SHA-256、大小、发布者、时间、保留截止时间和目录元数据（来源名/版本/许可、`input_sha256`、机场数），不含对象键或地址。

```sh
# 1. 生成目录（见 airport-catalog.md），算出校验和
SHA=$(sha256sum airports.pilot.json | cut -d' ' -f1)
# 2. 发布（创建一个不可变版本；此时线上服务不变）
curl -sS -X POST https://bff.example.com/ops/flight/catalog/versions \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -H "X-Content-SHA256: $SHA" --data-binary @airports.pilot.json
# 3. 激活（flight 校验并换索引成功后才移动指针）
curl -sS -X POST https://bff.example.com/ops/flight/catalog/versions/sav_0123456789abcdef0123456789/activate \
  -H "Authorization: Bearer $TOKEN"
# 4. 查看 / 回滚 / 对账
curl -sS https://bff.example.com/ops/flight/catalog -H "Authorization: Bearer $TOKEN"
curl -sS -X POST https://bff.example.com/ops/flight/catalog/rollback -H "Authorization: Bearer $TOKEN"
curl -sS -X POST https://bff.example.com/ops/flight/catalog/sync -H "Authorization: Bearer $TOKEN"
```

## filesrv 系统制品层

- **与用户附件完全隔离**：自己的表（`system_artifacts`、`flight_catalog_snapshots`、`system_artifact_pointers`、`system_artifact_events`，迁移 `migrations/filesrv/…_system_artifacts.sql`）、自己的对象前缀 `system-artifacts/<类型>/<版本>.json`（用户文件、缩略图、staging 各有自己的前缀）。没有 owner、`file_claims`、用户配额、清理队列；账号删除与用户 claim 路径读不到这些表，也不会删除这些对象。仓库里有回归断言：系统制品从不出现在 `file_claims`、`files` 或账号删除结果里。
- 制品类型只有 `flight_airport_catalog`；未知类型 `INVALID_ARGUMENT`。
- RPC `filesrv.v1.SystemArtifactService`（全部要求 release 身份）：`Publish`（客户端流：头 `{类型, 大小, SHA-256}` + 分块）、`Activate`、`Rollback`、`ListVersions`、`Download`（服务端流：先版本说明再分块，每次读出后先按发布时记录的 SHA-256 复核，不一致 `DATA_LOSS` 且一字节都不发送）。
- **不可变版本**：版本 ID `sav_` + 26 位十六进制，序号单调递增。按（类型，SHA-256）内容寻址：同样的字节再次发布返回原版本，`created=false`。版本只有 `pending → verified → purging` 状态；发布先预留，对象写入并回读校验后才 `verified`，没有验证过的版本不能激活。
- **指针**：每个类型一行 `system_artifact_pointers`（当前版本、上一版本、序号）。`Activate` 与 `Rollback` 在行锁内移动指针并写事件；`expected_active_version_id` 不匹配时 `ABORTED`，不移动。
- **保留与清理**：保留**最新 3 个已验证版本**或 **30 天**内的版本（取并集；`system_artifacts.keep_versions`、`retention` 可配），**当前版本永不清理**；回滚目标必须仍在保留期内（已清理的版本 `NOT_FOUND`）。filesrv 的维护循环（每分钟）删除超期版本：先标记 `purging` 再删对象再删行，删除失败则保留标记重试；超过 1 小时仍未验证的 `pending` 预留被回收。
- 上传上限 `system_artifacts.max_bytes`（默认 32 MiB）；超出为 `INVALID_ARGUMENT`（BFF 另有 `flight_release.max_bytes`，超出返回 413）。
- S3 不可用：发布 `UNAVAILABLE`，不产生可激活的半成品；已激活版本的指针与 flight 当前快照不受影响。

## flight 受保护加载

flight 默认 `catalog.mode: static`，与之前完全相同（启动必须有有效目录，否则进程退出；拒绝快照加载）。受控发布使用 `catalog.mode: managed`：

- `LoadCatalogSnapshot`（客户端流，release 身份）：头 `{version_id, sequence, size_bytes, sha256}` + 分块。校验顺序：大小上限、声明大小、SHA-256、完整目录规则（`catalog.Parse`，与导入器同一份实现）。任何一步失败都返回 `INVALID_ARGUMENT`，索引与本地文件**保持原样**。
- 成功后：临时文件 → `fsync` → 原子 `rename` → 目录 `fsync`，写成功才用 `atomic.Pointer` 原子换内存索引（查询路径不会看到半个目录）；写本地失败（`UNAVAILABLE`）同样不换索引。加载相同 SHA-256 的快照是幂等空操作（`changed=false`）。
- 本地文件旁有一个辅助的 `<path>.meta.json`，记录来源 `version_id` 与序号，供重启后报告；丢失或损坏不影响服务，只是版本显示为手工放置。
- `GetCatalogSnapshotStatus`：当前快照（版本、序号、SHA-256、机场数、加载时间、来源 `snapshot_rpc` 或 `local_file`）、最近一次刷新状态（`none` / `ok` / `failed`）、时间与脱敏错误。
- **没有任何有效本地快照时**（文件缺失、损坏或超过 `catalog.max_age`）：managed 模式照常启动，但**不就绪**：`/readyz` 503、`SystemService.GetStatus.airport_catalog=false`、机场 RPC 为 `UNAVAILABLE`；第一次成功加载后立即就绪。static 模式保持“缺文件即启动失败”。
- 配置：`catalog.mode`、`catalog.max_bytes`（默认 32 MiB）、`catalog.max_age`（0 为不限制，仅 managed）。

## 发布流程与失败语义

1. **发布**：BFF 计算 SHA-256，流式送入 filesrv；filesrv 校验信封（有效 JSON、`schema_version`、`source`、机场数）与声明的大小/哈希后写 S3、回读复核、置 `verified`。线上服务**不变**。
2. **激活**：BFF 记录当前版本（旧版本）→ 从 filesrv 流式下载目标版本（filesrv 先复核）→ 原样流式送入 flight → flight 校验并原子切换 → **之后**才在 filesrv 用 `expected_active_version_id` 守卫移动指针。因此 flight 拒绝的版本（例如重复的 IATA 代码）永远不会成为当前版本。
3. **回滚**：与激活相同的流程，目标是上一版本或指定的仍在保留期内的版本；不删除也不重建任何版本。
4. **对账**：`sync` 重新加载 filesrv 的当前版本；已一致时是空操作。

| 故障 | 结果 |
| --- | --- |
| 校验和或大小与声明不符（上传、BFF → filesrv、filesrv → flight 任一段） | 拒绝（422 / 502），什么都不改变；flight 继续使用旧快照 |
| 存储内容被损坏（与发布时记录的哈希不符） | filesrv 返回 `DATA_LOSS`，BFF 502；flight 没有收到任何字节 |
| 下载中途失败 | BFF 取消到 flight 的流，flight 看不到“看似完整”的流，旧快照保持 |
| S3 不可用 | 发布或激活 503，`failed` 记入审计；旧快照与指针不变 |
| flight 拒绝目录（规则不满足） | 422；filesrv 指针不移动；该版本保留但永不能成为当前版本，按保留策略清理 |
| flight 已加载但 filesrv 指针移动失败 | 409 + 审计 `partial`；运行 `sync`（或重试同一操作）让两边重新一致，以 filesrv 为准 |
| 未授权身份、来源外网段、浏览器请求 | 403 / 401；不触达 filesrv 或 flight |
| 另一个发布操作正在运行 | 409，稍后重试 |

flight 重启后读取本地 last-known-good，不需要 filesrv 或 BFF 在线；如果它落后于 filesrv 的当前版本，用 `sync` 追平。

## 审计

每次发布、激活、回滚、对账（包括失败）：写结构化日志，并在 BFF 库的 `bff_flight_release_audit` 表追加一行（迁移 `migrations/bff/…_flight_release_audit.sql`）：发布者 ID、动作、结果（`ok` / `noop` / `partial` / `failed`）、目标版本、旧版本、SHA-256、错误类别（gRPC 码名，不含服务消息）、客户端 IP、请求 ID。不记录令牌、目录内容或存储地址；BFF 没有数据库时只写日志。filesrv 另有 `system_artifact_events` 记录发布、指针移动与清理。

## 配置

- BFF：`flight_release`（`config.bff.example.yaml`）：`publishers`、`allowed_cidrs`、`trusted_proxies`、`forwarded_header`、`max_bytes`、`timeout`；需要 `upstreams.flight` 与 `upstreams.filesrv` 及对应 `grpc.services`。没有 `publishers` 就没有路由。
- filesrv：`system_artifacts`（`config.filesrv.example.yaml`）：`max_bytes`、`retention`、`keep_versions`。
- flight：`catalog.mode`/`max_bytes`/`max_age`（`config.flight.example.yaml`）。
- 上线前：BFF 签名公钥已在 filesrv 与 flight 受信；flight 切换到 `managed` 时挂载的 `catalog.path` 目录必须对进程可写（原子替换需要在同一目录建临时文件），与预览里“只读挂载目录文件”的做法不同，见 [机场查询预览](preview.md)。

## 测试

- `go test ./internal/filesrv/...`：版本生命周期、幂等发布、校验和不符、损坏对象、S3 故障、保留与清理（含当前版本不被清、回滚目标过期）、与用户附件和账号删除的隔离、gRPC 身份与角色强制。
- `go test ./internal/flight/...`、`go test ./cmd/flight`：校验失败保留旧索引、原子替换与重启恢复、未授权身份、static 模式拒绝加载、managed 无快照启动不就绪（含真实二进制）。
- `go test ./internal/bff/...`：配置校验、来源网段/浏览器/令牌、编排（中途失败、部分失败、并发）。
- `go test ./internal/e2e -run FlightCatalogRelease`：真实 BFF 处理器 → 签名 gRPC → 真实 filesrv（PostgreSQL + 内存对象存储）→ 真实 managed flight：六机场发布、幂等再发布、校验和不符、存储损坏、S3 故障保持旧快照、回滚、未授权身份、无快照 `/readyz` 503、审计行。需要 `TRIPMAP_TEST_POSTGRES_DSN`，不需要 Redis。
- `go test ./internal/release/...`、`go test ./internal/platform/moduleboundary/`：flight/filesrv 镜像边界与导入边界。

## 当前限制

- 没有浏览器管理页、供应商实时数据、定时自动拉取；没有生产 S3/Secret 变更，也没有已部署的环境。
- filesrv 只校验“信封”，机场规则由 flight 终审，所以规则不满足的版本可以被发布，但激活会被拒绝。
- 发布互斥只在单个 BFF 进程内；多实例依赖 filesrv 的 `expected_active_version_id` 守卫。
- flight 多副本时，需要对每个副本执行加载（当前由 BFF 配置的 flight 地址决定，通常是一个服务地址）；多副本的逐实例分发与对账不在本切片范围。
