# 后端初始化

> **后续扩展，待实现：** [OzID 与统一管理控制台规格](ozid/spec.md) 在现有 usersrv 上规划平台管理员角色、受限用户管理与审计，并复用现有 BFF 会话承载两个独立前端。平台管理员角色 `ozid-admin`、用户查询（`usersrv.v1.UserAdminService`）与注销保护已由 T4 实现，普通账号状态与 `metro-admin` 的受限修改由 T5 实现，见 [控制台功能描述](admin/features.md)；审计页等其余部分仍只有规格，本文的接口、模型、配置和命令以代码为准。

## Timeline 与 Tripmap 共享迁移

### 受支持的数据库拓扑

| 拓扑 | 状态 | 原因 / 做法 |
| --- | --- | --- |
| Timeline 与 Tripmap 在**同一个** PostgreSQL database（Tripmap 的库，两份配置的 `db_store` 指向同一个库） | 生产唯一支持 | `media_entry_links(entry_ref,user_id)` 外键指向 `timeline_entries(public_ref,user_id)`，`media_objects` 的 owner 外键与 `timeline_mutations` 回执表被两个服务共用；跨库无法建立这些外键，也无法在同一事务里写回执 |
| 只有 Timeline、没有 Tripmap 的独立库 | 仅本地开发或只部署 Timeline 的环境 | 按文件名顺序执行 `migrations/timeline/` 即可；同一环境随后要运行 Tripmap 时，对这个库运行 `cmd/migrate-shared`，它会识别并采用已有 Timeline 结构，再补上 Tripmap |
| Timeline 在独立 `timeline` 库、Tripmap 在 `tripmap` 库 | 不支持运行 | 先按下文“跨库转同库”把 Timeline 数据并入 Tripmap 库，再把 Timeline 的 `db_store` 指向它 |

回执访问边界：`timeline_mutations` 由两个服务共同写入，但每次读写都带认证账号（`(user_id, mutation_id)` 唯一键，`media_ref` / `entry_ref` 只在同一账号内解析），触发器 `timeline_mutations_immutable` 拒绝改写已写入的回执字段。生产应给两个服务各自的数据库角色只授 `SELECT, INSERT`（过期清理角色另加 `DELETE`），不授 `UPDATE`；授权由运维在维护窗口执行，仓库不替你改任何真实环境的权限。

### 命令

```bash
# 只检查：打印每个阶段将做什么，不写任何内容
go run ./cmd/migrate-shared -check -dsn "$SHARED_MIGRATION_DSN" -root .
# 执行（一个事务；检查被拒绝时不会有任何写入）
go run ./cmd/migrate-shared -dsn "$SHARED_MIGRATION_DSN" -root . -link-import ./deploy/sql/media_entry_links.sql
```

阶段按依赖顺序：Timeline baseline → Tripmap baseline → Timeline refs/receipts → Tripmap 20261014 baseline 之后、link staging 之前的 8 个既有增量 → link staging → 外部 link import → Tripmap media/receipt → Tripmap `file_refs`（`20261129050000_tripmap_file_refs`）→ Timeline 的后续迁移（`20261112000000_media_upload_mutations`、`20261112010000_amount_presence`、`20261112011000_categories`、`20261129040000_timeline_file_refs`），共 19 个阶段。两个 `file_refs` 迁移把对象/上传/缩略图 key 列替换为不透明的 `file_ref`，并删除各自的清理队列表（对象从此由 filesrv 管理，见 [ADR 0003](adr/0003-filesrv-internal-file-service.md)）；它们带 `-- reviewed-destructive:` 审查标记，媒体表仍有行或旧清理队列非空时 `RAISE EXCEPTION` 拒绝执行——线上没有附件数据是迁移要验证的前提；若有残留，先用旧版本排空队列并确认没有媒体行。filesrv 自己的库另有 `migrations/filesrv/`（`atlas.sum` 校验，生产 `auto_migrate: false` 并在启动 filesrv 之前应用），与这个共享计划无关。`migrations/timeline` 与 `migrations/tripmap` 里的每个文件都必须在计划中恰好出现一次，两个目录的 `atlas.sum` 也要与文件一致（`internal/platform/migrations/shared_test.go` 校验）。部署后不要再单独执行这些目录里的文件。

### 已有数据库如何被识别

写入前，工具先在同一事务里（持有 advisory lock）逐阶段检查，结果记在 `shared_migration_history`（`name`、`applied_at`、`source`、`checksum`）：

| 现状 | 处理 |
| --- | --- |
| 历史表已记录该阶段 | 跳过；记录的文件校验和与目录里的文件不一致则拒绝（已应用的迁移不可改，需要新迁移）。旧版工具写入的记录没有校验和，输出里提示内容无法校验 |
| 没有记录，但该阶段的表/列/索引**全部**已存在（例如只跑过 Tripmap 的老库、只跑过 Timeline 的独立库） | 采用（`source=adopted`）：只登记，**不重放** baseline 或增量，不删数据 |
| 没有记录，且全部不存在 | 执行该阶段（`source=applied`） |
| 只存在一部分（同名列/表/索引已被占用，或上一次手工升级中断） | 拒绝，列出已有和缺失的对象 |
| 后面的阶段已存在而前面的缺失（乱序、手改过的库） | 拒绝 |
| 历史里有本版本不认识的阶段 | 拒绝（库被更新版本迁移过） |
| 存在未建立链接的 Tripmap 媒体行且没有 `-link-import` | 拒绝，并给出行数 |
| `retire_tripmap_sessions` 将删除仍有数据的 `auth_sessions` / `account_deletion_receipts` | 拒绝；先导入旧账号，再显式加 `-accept-retire-legacy-sessions` |
| 服务器没有 `pgcrypto` | 拒绝 |

退出码 2 表示“拒绝且未写入”，输出里附带处理步骤。执行完成前会再核对：每张原有表行数不变（Timeline 的 link import 只允许增加 `timeline_entries`；被明确退役的两张表除外），且每条 Timeline 媒体与其记录属于同一账号；任何一项不成立都回滚整个事务。

### 升级步骤（允许停机；不会清空或重建 Tripmap 数据）

1. 停止 BFF、Tripmap、Timeline 的所有写入，对数据库做完整备份。
2. 在备份恢复出的副本上先运行 `-check`，再完整执行一次并验收（见下），再在生产库运行 `-check`。
3. 若有 Tripmap 媒体行，生成一次性 link import：每个媒体行需要一个同账号的 Timeline entry，导入文件可以先 `INSERT INTO timeline_entries (...)` 再 `INSERT INTO media_entry_links (media_id,user_id,entry_ref)`（模板见 `deploy/sql/media_entry_links.sql`；`entry_ref` 形如 `ent_` + 26 位小写十六进制）。缺链接、Entry 不存在、跨账号链接都会让迁移事务失败。
4. 执行迁移；输出的每个阶段是 `recorded` / `adopt` / `apply` / `skip` 之一。重复执行是空操作（全部 `recorded`）。
5. 部署新版 Tripmap、Timeline、BFF。生产保持 `auto_migrate: false`，两个服务的 `db_store` 指向同一个库；迁移永远是显式步骤。
6. 验收：再次运行 `-check`（应无待执行阶段）、抽查原有用户/足迹/快照/行程/分享/媒体行，以及 `timeline_media_objects` 与 `timeline_entries` 的 `user_id` 一致。filesrv 的库与 bucket 要先准备好：先应用 `migrations/filesrv/`，再 `storage-init`，再启动 filesrv，BFF 的 `upstreams.filesrv` 必填。

**失败与恢复。** 所有 DDL、导入与核对在一个事务内：任何阶段失败、导入失败或核对失败都会回滚，数据库保持迁移前的样子，可以修正后重跑；被拒绝的检查也没有写入，旧版本服务仍可启动。迁移**成功之后**不能直接回退到旧版服务（`media_objects.public_ref` 等新增非空约束使旧 Tripmap 无法再写入）；回退等同于恢复步骤 1 的备份，并把服务也回退到旧版本。

### 跨库转同库（Timeline 已在独立库里有数据）

```bash
go run ./cmd/migrate-shared -dsn "$TRIPMAP_DB_DSN" -root . \
  -timeline-source-dsn "$TIMELINE_DB_DSN" [-link-import ./import.sql]
```

前置条件：来源 Timeline 库已执行到当前版本的全部 `migrations/timeline/` 文件（含 `file_refs`），且没有本工具不认识的 `timeline_*` 表；目标库没有任何 Timeline 表（已有 Timeline 结构的目标库会被拒绝，避免把两份数据合并）；两边都已停写。工具在目标库的同一个事务里完成：采用/执行 Tripmap 一侧的阶段、创建 Timeline 结构、按父子顺序复制 `timeline_entries`、`timeline_media_objects`、`timeline_mutations`、`timeline_categories`（`timeline_cleanup_objects` 已随 `file_refs` 迁移删除），然后用行数和 MD5 摘要逐表核对，最后跑上面的归属核对；任何不一致都回滚目标库。来源库只读，复制完成并验收后保留为备份。对象存储里的文件不随数据库移动；`file_ref` 迁移要求媒体表为空（线上没有附件数据），文件只存在于 filesrv。完成后把 Timeline 配置的 `db_store` 指向目标库并重启。

### 验证

`internal/timeline/integration/shared_upgrade_test.go`（`TIMELINE_TEST_POSTGRES_DSN`，CI 的 Timeline 数据库作业逐个要求其 PASS 且不得 SKIP）在随机 schema 里先写入真实数据再升级：只有 Tripmap 数据的旧库（用户、足迹、快照、分享、好友、世界文档、媒体，逐表摘要对比，媒体链接与 owner 外键）、独立 Timeline 库（两种版本，摘要对比）、旧版工具留下的共享库、全新安装（16 个阶段与两个目录里文件的校验和一一对应、重复执行不变）、八种被拒绝的状态（拒绝后 schema、行数、列、索引完全不变）、导入中途失败的整体回滚后重跑、`-check` 不写入，以及跨库转同库（摘要一致、来源不变、重复执行被拒绝、跨账号外键仍然生效）。

后端基础设施已初始化，参考 `neo-box` 的技术栈和分层：Go 1.26.5+、Butterfly、Gin、ConnectRPC、Ent、PostgreSQL、Redis、AWS SDK for Go v2（S3，只在 filesrv 与 storage-init 里）。依赖版本以 `go.mod` 为准，RPC 契约使用 Buf 生成 Go 与 TypeScript 代码。

当前已实现服务启动、依赖检查、Ent 建表。对象存储收口在独立的内部文件服务 filesrv（见下文“内部文件服务 filesrv”和 [ADR 0003](adr/0003-filesrv-internal-file-service.md)）：只有它持有 S3 配置与凭据，tripmap 与 timeline 只保存不透明的 `file_ref`。浏览器账号由自建的用户系统 usersrv 提供：BFF（`bff.v1.AuthService`）经内部 gRPC 调用 usersrv 完成注册、登录、改密码与注销，自己只保存 Cookie/CSRF 会话和注销工作流；tripmap 只保留业务数据（用户 UUID 对应的展示投影）与内部 gRPC，不再挂载浏览器 Connect。Logto 已从运行时移除；KON-42 新增默认关闭的独立 Google/GitHub 浏览器流程，配置、迁移与验证边界见 [BFF S4](bff.md#第三方浏览器流程kon-42--s4)。BFF 会话迁移见 `migrations/bff/20261024161800_usersrv_sessions.sql`，旧表的手动清理见 `deploy/sql/bff/retire_logto_identities.sql`。足迹读写经 `bff.tripmap.v1.FootprintService` → tripmap gRPC（服务端校验、用户隔离、revision 与限流），见 [功能描述](trip-map/features.md) 与 [BFF](bff.md)。前端持久化离线修改、重连三方合并及同记录冲突选择已实现。已补齐账号数据删除、增量变更日志与批量同步；云端快照与恢复（F3，`SnapshotService`）已实现；F4 照片与附件已实现；F6 公开分享页与预览图已实现（默认关闭，见 [公开分享页与预览图](trip-map/sharing.md)）；F12 提醒与通知已实现（邮件与浏览器推送默认关闭，见下文 F12）。未登录的城市足迹继续保存在浏览器；本地足迹迁移（F2）完全由前端经批量同步接口发起，后端没有专门的迁移接口，也不会自行读取或覆盖本地记录；云端已有足迹时，前端会在迁移前调用 `CreateSnapshot` 保存一份快照。

Redis 客户端已接入，后续用于会话、缓存或限流；本次没有把城市足迹存入 Redis。对象内容使用 S3（只有 filesrv 访问），PostgreSQL 只存业务记录和媒体的 `file_ref` 与元数据。

## 项目结构

仓库按服务组织：`cmd/<服务>/` 为入口，业务代码在 `internal/<业务>/`，跨服务共享代码在 `internal/platform/`，版本化迁移在 `migrations/<业务>/`。当前有 tripmap 与 metro 两个业务，另有自建用户系统 usersrv（账号核心、邮件模块、账号流程，已由 BFF 与两个前端接入，P1–P6 全部实现）；业务包之间不互相 import，`internal/platform/` 不依赖业务包。公网请求经 BFF（`cmd/bff`）转发到业务服务，见 [BFF（公网入口）](bff.md)。

| 路径 | 职责 |
| --- | --- |
| `cmd/bff/`、`internal/bff/`（共用的账号与会话；各产品的领域适配在 `internal/bff/<产品>/`，tripmap 的在 `internal/bff/tripmap/`） | BFF：公网唯一浏览器 RPC（`bff.v1` 账号、`bff.<产品>.v1` 业务，Connect、Cookie/CSRF），经内部 gRPC（TLS / h2c）调 tripmap（[说明](bff.md)） |
| `cmd/tripmap/` | Butterfly 服务入口，配置加载、启动、退出资源清理 |
| `cmd/metro/`、`internal/metro/`（`app`、`application`、`config`、`ent`、`testutil`） | 地铁足迹业务服务：入口、装配与内部 gRPC、`CatalogService`/`AdminService`/`RiderService`/`AccountCleanupService`、配置、Ent 模型、隔离 schema 的测试辅助（[说明](#metro-服务地铁足迹)） |
| `cmd/timeline/`、`internal/timeline/`（`app`、`application`、`config`、`ent`、`accountcleanup`） | Timeline 业务服务：账号归属记录、媒体元数据（`file_ref`）与内部 `AccountCleanupService`；没有存储配置、AWS SDK 和清理队列 |
| `cmd/usersrv/`、`internal/usersrv/`（`app`、`application`、`account`、`identity`、`passwordhash`、`ratelimit`、`worker`、`mailer`、`outbox`、`config`、`ent`、`testutil`、`integration`）、`cmd/usersrv-admin/` | 自建用户系统（规格 [usersrv](usersrv/spec.md)）：服务入口、内部 gRPC `usersrv.v1`、账号与角色、Argon2id、限流、邮件 adapter 与加密 outbox、注册/登录/找回密码、运维命令；BFF 经内部 gRPC 调用（[账号核心](#usersrv-服务账号核心p1)、[邮件模块](#usersrv-邮件模块p2)、[账号流程](#usersrv-账号流程p3)） |
| `proto/usersrv/v1/`、`migrations/usersrv/` | usersrv 的内部契约与版本化迁移 |
| `internal/bff/metro/` | 地铁足迹的 BFF 适配（目录手写映射；管理与骑行者经 `relay` 线格式转换）与账号清理器 |
| `proto/metro/v1/`、`proto/bff/metro/v1/`、`migrations/metro/` | metro 的内部与浏览器契约、版本化迁移 |
| `proto/timeline/v1/`、`migrations/timeline/` | Timeline 内部账号清理契约、opaque ref 与 mutation receipt 的版本化迁移；迁移先随机回填 ref，再建立约束与回执表，失败由数据库事务回滚 |
| `internal/tripmap/app/` | Bootstrap、依赖注入、Gin 路由、内部 gRPC 服务装配（`grpc.go`） |
| `internal/tripmap/config/` | 业务配置及必填存储名称校验 |
| `internal/tripmap/tiles/` | 可选的 Mapbox 瓦片代理：`GET /api/tiles/{z}/{x}/{y}.png` 的配置校验、请求校验、限流与上游访问（[说明](#mapbox-瓦片代理可选)） |
| `internal/tripmap/application/` | 内部 gRPC 与测试用 Connect harness：`FootprintService`、`SnapshotService`、`MediaService`、`CollaborationService`、`ReportService`、`SearchService`、`NotificationService`、`AccountCleanupService` 等；HTTP 仅 `/ping`、`/readyz` 与可选的 `/api/tiles/…`（分享/退订公开页在 BFF） |
| `internal/bff/auth/`、`internal/bff/usersrv/` | BFF 会话、注销工作流与 usersrv 错误映射（`oauth` 包与 Logto provider 已删除） |
| `internal/tripmap/share/` | F6：公开内容白名单与快照构建、统计、预览图渲染（纯 Go）、HTML 元数据注入、受信任 index.html 获取；`assets/` 含预览几何和 Noto Sans SC 子集 |
| `internal/tripmap/report/` | F8：统计总览、按时区计算的年度报告、8 项旅行成就及可追溯记录引用计算（与前端 `apps/trip-map/src/lib/report.ts` 共用 `packages/fixtures/report-stats.json` 测试夹具） |
| `internal/tripmap/notification/` | F12：提醒内容规则（回忆匹配、年度窗口、文案）、退订令牌签名、SMTP 发送、Web Push 发送与 SSRF 防护（纯 Go，可单独测试） |
| `cmd/vapid-keygen/` | `make vapid-keys`：生成 Web Push 的 VAPID 密钥对 |
| `internal/tripmap/regions/` | 嵌入的行政区域索引，供服务端校验区域 ID、名称与归属 |
| `internal/tripmap/testutil/` | 带独立 schema 和 Redis key 前缀的集成测试辅助 |
| `internal/platform/blobstore/` | S3 Put/Get/Delete、预签名上传/下载与 bucket 检查，不依赖具体供应方；只有 `cmd/filesrv` 与 `cmd/storage-init` 可以依赖它和 AWS SDK（由模块边界测试保证） |
| `cmd/filesrv/`、`internal/filesrv/`（`app`、`application`、`config`、`files`、`imaging`、`ent`、`testutil`、`integration`） | 内部文件服务：预留与签名上传、内容校验与图片处理、认领、签名读取、物理清理队列、账号清理；见下文“内部文件服务 filesrv” |
| `proto/filesrv/v1/`、`migrations/filesrv/` | filesrv 的内部契约（含 `system_artifact.proto`）与版本化迁移 |
| `internal/bff/flightrelease/` | flight 机场目录的受控发布编排与 HTTP 处理（`/ops/flight/catalog/...`）、审计（`bff_flight_release_audit`）；见 [目录快照的受控发布与回滚](flight/catalog-release.md) |
| `internal/bff/filesrv/` | BFF 的 filesrv 客户端、释放 outbox（`file_release_outbox`）、账号清理器与编排辅助 |
| `internal/tripmap/ent/schema/` | 数据库 schema 源文件 |
| `internal/tripmap/ent/` | 生成的 Ent 客户端与迁移结构 |
| `proto/tripmap/v1/` | Protobuf 接口定义 |
| `pkg/proto/`、`packages/api-client/src/` | 生成的 Go / TypeScript 契约 |
| `apps/trip-map/src/api/system.ts` | 前端 Connect-Web 匿名状态客户端（`bff.tripmap.v1.StatusService`，无 Authorization、无 Cookie） |
| `apps/trip-map/src/components/StatusPage.tsx` | 公开的 `/status` 服务状态页 |
| `cmd/storage-init/` | 读取 filesrv 的配置，显式初始化其 S3 bucket、浏览器直传 CORS（规则 `filesrv-upload`）与 staging 过期规则（`filesrv-staging`）；随 filesrv 镜像发布（入口 `/storage-init`） |
| `internal/tripmap/integration/` | 可选的实际 PostgreSQL、Redis 集成与迁移测试（没有 S3） |
| `internal/platform/health/` | 跨服务共享：有超时的依赖就绪检查 |
| `internal/platform/httpx/` | 跨服务共享：客户端地址、跨域应答、来源校验与追踪脱敏 |
| `internal/platform/servicetoken/` | 跨服务共享：BFF 与业务服务之间 60 秒 Ed25519 内部凭证的签发、校验与密钥加载 |
| `internal/platform/rpcauth/` | 跨服务共享：gRPC 客户端/服务端拦截器、proto 匿名选项读取、metadata 白名单与类型化调用者信息 |
| `internal/platform/grpcx/` | 跨服务共享：自管 gRPC 监听（默认 TLS，显式 h2c）、消息大小限制与优雅关闭 |
| `internal/platform/testkit/` | 跨服务共享：测试用临时 CA、证书与签名密钥 |
| `internal/e2e/` | 仅测试：真实 BFF → 内部 gRPC（TLS 与 h2c）→ 真实 tripmap 的端到端测试（[说明](bff.md#验证)） |
| `cmd/dev-secrets/` | `make dev-secrets`：生成本地开发签名密钥对；显式 `-tls` 才生成 CA 与证书 |

## 媒体接口（F4，`bff.tripmap.v1.MediaService` → `tripmap.v1.MediaService` + filesrv）

浏览器经 BFF `bff.tripmap.v1.MediaService`（Cookie 会话，写操作 CSRF）。照片的字节与对象只在 filesrv：tripmap 的 `media_objects` 行保存业务元数据与不透明的 `file_ref`，没有对象 key、存储配置、图片处理和清理队列，也不调用 filesrv。**BFF 是唯一编排者**，先后调用 filesrv 与 tripmap 的内部 gRPC（内部 Ed25519 凭证 + 用户 ID）。旅行附件写权限入口为 `AuthorizeTripMediaWrite`（共同旅行 active 的 owner/editor 可上传，viewer 拒绝；共享列表/读取走 `SharedTripService`）。媒体使用 `region_code` 关联目的地，和足迹 revision、快照独立。tripmap HTTP 不挂载 `MediaService` Connect，也不再挂载公开分享照片路由（由 BFF 提供）。

tripmap 的内部方法（`tripmap.v1.MediaService`）：

| 方法 | 行为 |
| --- | --- |
| `ReserveMedia` | 校验区域、可选 `trip_id`、文件名、MIME、大小与 UUID `upload_id`（`trip_id` 非空时该旅行必须属于同一用户和该区域，版本 1 账号只接受 `legacy-<区域 ID>`），限流、原子预留数量（20 个/城市，含待确认），写入 `pending` 行并记录 BFF 传来的 `file_ref`；相同 `upload_id` 与内容重放返回原预留，内容不同返回 `already_exists` |
| `GetMediaForComplete` | 返回本人 `pending` 行的 `file_ref` 与 `consumer_ref`（媒体公开引用）；他人、不存在或已删除项 `not_found`，已完成项返回当前状态 |
| `ConfirmMediaReady` | BFF 在 filesrv 认领成功后调用，写入 filesrv 报告的规范化类型、文件名、大小与尺寸并置 `ready`；幂等，已删除或对应其他文件的行拒绝 |
| `ListMedia` | 返回当前用户媒体元数据，可按区域和 `trip_id` 筛选；包括 `pending`，隐藏 `deleting`，不含 `file_ref` |
| `AuthorizeMediaRead` / `AuthorizeSharedTripMediaRead` | 只授权，不取内容：本人 `ready` 行，或 active 共同旅行成员可读的行，返回 `file_ref`、类型与文件名；他人、不存在或已删除项 `not_found` |
| `DeleteMedia` | 同一事务里删除媒体行并写入不可变幂等回执，响应携带需要释放的 `file_ref`（重放返回同样的释放列表）；BFF 把它们写入 `file_release_outbox` 并立即投递 |
| `ResolveSharePhoto`（`SharePublicService`） | 校验分享令牌、限流和照片句柄，返回 `file_ref`，或要直接发给访客的未命中/限流响应 |

BFF 的编排顺序见 [ADR 0003](adr/0003-filesrv-internal-file-service.md#编排山海足迹timeline-同构)。预签名先 `filesrv.PrepareUpload`（幂等键为 `upload_id`）再 `ReserveMedia`。业务拒绝时不交付签名地址，未使用的预留到期回收。确认先 `GetMediaForComplete`，已就绪直接返回，否则调用 `filesrv.CompleteUpload`（锁定文件行后处理并写入规范 key，就绪与认领同事务提交），最后 `ConfirmMediaReady`。业务因并发删除拒绝确认时经 outbox 释放认领。读取先 `Authorize*` 再 `filesrv.IssueDownloadURL`（本人）或 `IssueAuthorizedDownload`（共同旅行、公开分享页），BFF 的签名地址响应与对象 GET 响应均带 `Cache-Control: no-store`。公开分享页照片返回 `302`（`no-store`、`Referrer-Policy: no-referrer`）。

默认 JPEG/PNG/WebP/PDF，10 MiB，签发 60 次/用户/小时（Timeline 命名空间 120 次）；图片最多 24 MP、最长边 8000 px，缩略图最长边 480 px。照片由 filesrv 重新编码为 JPEG 且不复制 EXIF/GPS（文件名随之改为 `.jpg`，响应里的类型与文件名是规范化后的值）；PDF 只校验头尾、供下载，不做内容解析或杀毒。服务端并发图像处理最多两个，并在像素解码前检查尺寸；确认最多 60 秒。`trip_id` 是软引用（无外键）：删除旅行、取消城市、快照恢复都不改写或删除媒体；媒体接口不受 F5 请求头门控。尚未支持 HEIC、媒体离线队列。

预签名 URL 在有效期内可重复使用，所以 filesrv 只签发随机 staging key，确认后的规范 key 不可用该 URL 改写；staging 对象由清理队列与存储桶的 `filesrv-staging` 生命周期规则兜底。读取地址默认 5 分钟过期：退出共同旅行、解除好友、撤销分享或删除照片后，已发出的地址最多还能使用到过期。公开 CDN 读取（旧的 `storage.cdn_domain`）已删除。

### 删除、释放与注销

文件由 filesrv 的认领决定生死：最后一条认领被释放时文件进入 `deleting`，其全部对象 key 进入 filesrv 的清理队列（无用户标识，失败退避重试，由 filesrv 每分钟的维护循环处理）。tripmap 的删除不会因 filesrv 暂时不可用而失败：业务回执落库后，释放进入 BFF 的 `file_release_outbox`，后台每 30 秒重试（租约 2 分钟、指数退避 5 秒到 1 小时）直到成功。账号注销时 BFF 对 tripmap 与 filesrv 各调用一次清理（`auth.account_cleanup`）：tripmap 只删业务行，filesrv 的 `DeleteAccountData` 在一个事务里删除该用户的全部文件行并把对象 key 入队，所以存储不可用不会让注销停在“删除中”，对象最终由队列删除。

BFF 周期性分页对账。删除或永久删除已提交却未入队时，或确认中断后业务侧已回收 pending 行时，BFF 查到附件已不存在就补投释放任务；可恢复附件与暂时无法核验的认领仍保留。

### 直传部署配置

先升级数据库（先运行 filesrv 迁移，再运行 tripmap/Timeline 的共享迁移，见“版本化数据库迁移”），再部署 filesrv、BFF 与前端。S3 endpoint 必须同时被 filesrv 和浏览器访问，正式站点使用 HTTPS；不可把容器内网地址签发给公网浏览器。Bucket 应为本项目私有、非版本化存储，不配置公共读取策略。

浏览器直传需要 S3 CORS（和 API 的 `auth.cors_allowed_origins` 分开配置）。`storage-init` 读取 filesrv 的配置，保留其他规则，仅替换 ID 为 `filesrv-upload` / `filesrv-staging` 的规则（旧的 `tripmap-media-upload` / `tripmap-media-staging` 一并替换，不再有业务服务拥有存储规则）；不会在服务启动时更改 bucket：

```bash
go run ./cmd/storage-init -config config.filesrv.yaml \
  -media-cors-origins 'http://localhost:5173,http://127.0.0.1:5173' \
  -media-staging-lifecycle
```

正式环境换成实际前端来源（山海足迹与 Timeline 的站点），不允许 `*`；CORS 允许 PUT、GET 与签名所需的请求头。生命周期仅对配置前缀下的 `staging/` 设置 2 天过期，用于清理极长在途或重放上传。初始化权限另需读写 bucket CORS / Lifecycle；运行服务只需已有对象读写删除权限。兼容供应方须支持这两类规则；不支持时由供应方配置等效临时目录清理任务。

公开分享页的 `Content-Security-Policy` 默认 `img-src 'self' data: blob:`，照片重定向到签名地址后会被它拦截：在 `config.tripmap.yaml` 设置 `share.file_origin`（存储或其前面的 CDN 的 origin，`scheme://host[:port]`，不含路径、凭据和查询串）即可只放行这个 origin；自定义 `share.html_csp` 时由部署者自行写入。

CI 增加真实 S3 签名 PUT→校验/缩略图→签名读取→释放→清理队列删除链路（`internal/filesrv/integration`），以及账号注销链路对真实 S3 的验证（`internal/e2e`，`E2E_REQUIRE_REAL_S3=1`）；真实 PostgreSQL/Redis 验证跨用户隔离、并发配额、请求重放；浏览器测试使用模拟 RPC，覆盖桌面/手机上传、丢失响应重试、下载、删除与格式拒绝，不表示正式部署已验收。

## 内部文件服务 filesrv

filesrv 是唯一持有 S3 配置、凭据、S3 客户端、图片处理和物理清理队列的服务（[ADR 0003](adr/0003-filesrv-internal-file-service.md)）。它只有内部 gRPC（`filesrv.v1.FileService`、`AccountCleanupService`、`SystemService`）和 `GET /ping`、`GET /readyz`（检查 PostgreSQL 与 S3 bucket），只接受 BFF 签发的 Ed25519 内部凭证（`internal_auth.audience: filesrv`，凭证绑定方法），没有业务服务到它的调用。HTTP 18090、gRPC 18091 都不对公网开放。

| 配置 | 含义 |
| --- | --- |
| `db_store` | 指向 `store.db` 里 filesrv 自己的 PostgreSQL 数据库（`filesrv`，表由 `migrations/filesrv/` 版本化） |
| `storage.s3_store`、`storage.key_prefix` | 指向 `store.s3` 的命名客户端；对象 key 前缀（`storage-init` 的生命周期规则使用同一个前缀） |
| `namespaces.<名>` | 覆盖内置策略（`tripmap`、`timeline`）的 `allowed_mime`、`max_bytes`、`max_side`、`max_pixels`、`reencode`、`thumbnail`、`thumbnail_side`、`issue_limit_per_hour`、`upload_ttl`、`download_ttl`。缺省或数字 0 保留默认。`reencode: false` 保留原图字节与元数据，`thumbnail: false` 关闭缩略图。 |
| `processing.max_concurrent`、`processing.complete_timeout` | 并发图像处理上限（默认 2）与单次确认超时（默认 60 秒） |
| `grpc`、`internal_auth` | 与其他内部服务相同 |
| `auto_migrate` | 本地用 Ent 建表；生产设为 `false` 并先应用 `migrations/filesrv/` |

**系统制品（flight 机场目录快照）**：filesrv 另有 `filesrv.v1.SystemArtifactService`（`Publish`/`Activate`/`Rollback`/`ListVersions`/`Download`），只接受 BFF 以发布身份（subject `release:<id>` + 角色 `platform-release`）签发的凭证，制品类型只有 `flight_airport_catalog`。它有自己的表（`system_artifacts` 等）与对象前缀 `system-artifacts/`，没有 owner、认领、配额或清理队列，用户 claim 和账号删除路径读不到也删不到；配置 `system_artifacts.{max_bytes,retention,keep_versions}`（默认 32 MiB、30 天、最新 3 个已验证版本，当前版本永不清理）。完整流程见 [目录快照的受控发布与回滚](flight/catalog-release.md)。

数据模型：`files`（状态 `pending`/`ready`/`deleting`、三个 key：staging、规范文件、缩略图）、`file_claims`（`file_id` + `consumer` + `consumer_ref` 唯一）、`file_cleanup_objects`（只含不透明 key）。维护循环每分钟回收放弃的 pending 预留（上传窗口加 1 小时宽限）、清理 30 天前已删除的文件行并处理清理队列。新增命名空间只需在配置里增加一项，不需要新的存储代码。

本地开发：`cp config.filesrv.example.yaml config.filesrv.yaml`，`make deps-up`、`make storage-init`、`make dev-secrets`，再 `make dev`（含 `dev-filesrv`）；BFF 的 `upstreams.filesrv`、`grpc.services.filesrv` 必填，BFF 信任同一个公钥。

## flight 服务（机场目录，首切片）

独立的 [OurAirports 全量离线导入](flight/ourairports-offline.md) 只生成三表离线版本与质量报告；全球目录（`flight.v1.AirportDirectoryService`）默认只读加载该版本目录到内存，也可显式配置 `airport_directory.backend: postgres`，改读由 `cmd/flight-airportdb` 导入并发布的 PostgreSQL 版本（迁移在 `migrations/flight`，导入写/运行读权限分离，数据库故障只让目录方法 `UNAVAILABLE`，见 [PostgreSQL 存储与只读查询后端](flight/airport-directory-postgres.md)）。试点机场/航司服务本身仍不使用数据库。

`cmd/flight` 只读一份本地机场目录 JSON（由 `cmd/flight-import-airports` 生成），启动时严格校验并建内存索引，通过内部 gRPC `flight.v1.AirportService`（`GetAirport`、`ListAirports`）和 `SystemService.GetStatus` 回答查询；HTTP 只有 `/ping`、`/readyz`（本地示例 `PORT=18092`，gRPC 18093，见 `config.flight.example.yaml`；与其他 Butterfly 服务一样，HTTP 实际监听所有网卡，只靠网络策略限制，详见 [flight 服务](flight/service.md#http-监听范围)）。试点机场与航司没有数据库、S3 凭证、BFF 公开路径或前端（全球目录的 PostgreSQL 后端是显式可选项，默认关闭），默认不部署（`make dev` 不包含，没有镜像）。凭证规则与其他服务相同（`aud=flight`，匿名凭证不能调用机场方法）。配置、校验规则、契约和限制见 [flight 服务](flight/service.md)。 目录快照可在 `catalog.mode: managed` 下经 BFF 受控发布（filesrv 保存版本、BFF 编排、flight 受保护加载与原子切换，可回滚；flight 仍不持有 S3 凭证也不 import filesrv 客户端），见 [目录快照的受控发布与回滚](flight/catalog-release.md)。

## mail 服务（OzMail，可选）

`cmd/mail`（`internal/mail`）是唯一持有 Google 凭证的服务，通过内部 gRPC `mail.v1` 提供 `MailboxService`（邮箱列表、密码与自助设置）、`MessageService`（只读读信）、`ContentService`（附件与 .eml 的流式下载）、`DomainService`（自有域名、别名与群组）、`MailAdminService`（要求 `mail-admin`）、`PurchaseService`（用户的购买单）、`SettlementService` 与 `ReminderService`（只给 BFF 后台任务；其中 `GetRefundTerms` 要求 `billing-admin`）、`AccountCleanupService` 与 `SystemService`；HTTP 只有 `/ping`、`/readyz`（本地 18094，gRPC 18095）。需要自己的数据库（`migrations/mail`）和 Redis（只做限流与短期锁）。Google 不是就绪条件：它不可用时服务照常应答，改动留在 `provider_jobs` 里重试。

- 托管域名、委派管理员和账号上限保存在数据库，由控制台管理，改动立即对所有实例生效；没有任何域名时也能启动。配置里的 `domains[]` 是可选的旧格式，只在首次启动时导入一次，要导入的内容不合法时拒绝启动，导入之后不再读取（`config.mail.example.yaml`，见[升级说明](mail/operations.md#从配置迁移托管域名)）。
- 修改 `internal/mail/ent/schema` 后运行 `make ent-mail` 与 `make mail-migration NAME=... DEV_DSN=...`。
- 测试用 `internal/mail/fakegoogle`（本地假 Google）和 `TRIPMAP_TEST_POSTGRES_DSN`、`TRIPMAP_TEST_REDIS_ADDR`：`make test-integration-mail`。

规则见 [OzMail 规格](mail/spec.md)，配置与部署见[运维说明](mail/operations.md)。

## billing 服务（支付，可选）

`cmd/billing`（`internal/billing`）是唯一持有 Stripe 密钥的服务，通过内部 gRPC `billing.v1` 提供 `PaymentService`（支付单、收银会话、回调，以及只给 BFF 后台任务的 `ClaimSettlements`/`AckSettlement`）、`BillingAdminService`（要求 `billing-admin`）、`AccountCleanupService` 与 `SystemService`；HTTP 只有 `/ping`、`/readyz`（本地 18096，gRPC 18097）。需要自己的数据库（`migrations/billing`），不用 Redis。Stripe 不是就绪条件：它不可用时服务照常应答，稍后补上。

- 启动时校验密钥类型与 `stripe.mode` 一致，不一致时拒绝启动（`config.billing.example.yaml`）。
- 修改 `internal/billing/ent/schema` 后运行 `make ent-billing` 与 `make billing-migration NAME=... DEV_DSN=...`。
- 测试用 `internal/billing/fakestripe`（本地假 Stripe）和 `TRIPMAP_TEST_POSTGRES_DSN`：`make test-integration-billing`。

规则见 [billing 规格](billing/spec.md)，配置与部署见[运维说明](billing/operations.md)。

## 前端独立运行

后端是可选的。前端通过构建时环境变量 `VITE_API_BASE_URL` 决定是否连接后端：

- 未设置、为空或格式无效：纯本地模式，不创建 API 客户端，不向 `/api`、`/ping`、`/readyz` 发请求；全部功能使用浏览器本地存储。当前所有用户可见功能都属于这种情况，`npm run dev:trip-map`、`npm run build` 以及任意静态托管（含前端镜像默认构建）都无需后端。
- `/api` 这类同源路径，或 `https://api.example.com` 这类绝对 http(s) 地址：启用后端能力。**山海足迹自 T10 起要求绝对地址**（会话 Cookie 属于 API 主机，同源代理无法共享），并同时要求 `VITE_OZID_ORIGIN`（例如 `https://id.example.com`，只含 origin）；二者缺失或不合法时构建失败，不会产出一个没有登录入口的“半配置”页面（`apps/trip-map/vite.config.ts` 的构建门禁，规则见 `apps/trip-map/src/lib/ozid.ts`）。开发时 `/api` 可配合 Vite 开发代理，仅用于未配置账号入口的本地调试。

变量在构建时写入，修改后需重新构建；前端镜像通过 `--build-arg VITE_API_BASE_URL=https://api.example.com/api --build-arg VITE_OZID_ORIGIN=https://id.example.com` 传入（真实地址由私有部署配置提供），镜像发布工作流未传递，因此发布的前端镜像默认纯本地模式；CI 界面测试构建单独传入保留示例地址的绝对值。解析逻辑见 `apps/trip-map/src/lib/backend.ts`，传输层见 `apps/trip-map/src/api/transport.ts`（未启用时不创建，登录入口也不渲染），业务客户端见 `apps/trip-map/src/api/`。登录与云同步必须通过该开关判断；后端不可用时，未登录用户不受影响，有有效账号缓存的已登录用户可保留离线修改并重试同步；云端数据删除待完成或缓存异常时暂停编辑，也可退出登录回到本地模式，不会阻塞本地足迹的读写。前端同步与会话逻辑在 `apps/trip-map/src/lib/sync.ts`、`session.ts` 和 `apps/trip-map/src/hooks/useCloud.ts`。

前端是 npm workspaces（`apps/trip-map` 加 `packages/*`，见 [前后端 monorepo 布局](monorepo.md)），后端 Go module 位于仓库根目录；前后端分别构建，共用 `proto/` 契约、区域索引和测试夹具。

## 本地开发

需要 Go 1.26.5+、Docker Compose、Node.js/npm。重新生成 RPC 代码另需 Buf，生成插件由 `buf.gen.yaml` 指定。

```bash
cp config.tripmap.example.yaml config.tripmap.yaml
cp config.bff.example.yaml config.bff.yaml
make deps-up
make storage-init
make dev-secrets
make dev
```

`make dev` 同时启动 BFF 和 tripmap；也可分别运行 `make dev-bff` 与 `make dev-tripmap`。本地示例在 loopback 上显式使用 h2c，`make dev-secrets` 仅生成签名密钥对，无需 TLS 证书。若在配置内填写配套 PEM（[内联签名密钥](bff.md#配置内联签名密钥)），可跳过该生成步骤；原有文件方式仍可用。已有配置不会自动切换传输。

另开终端启动前端：

```bash
npm install
npm run dev:trip-map
```

联调后端时在 `.env.local` 设置 `VITE_API_BASE_URL=/api` 并重启 Vite；不设置则前端保持纯本地模式。开发代理默认转发到 BFF `http://127.0.0.1:18081`，BFF 在其他端口时用环境变量 `TRIPMAP_DEV_BACKEND=http://127.0.0.1:端口` 启动 Vite。登录由 BFF 的 `bff.v1.AuthService` 完成（Cookie 会话），本地 Vite 只代理 `/api`；生产使用精确的 CORS origins，配置见 [BFF](bff.md#配置)。登录、注册与找回密码表单在两个前端的账号弹窗/页面里（P5）。

Compose 只启动本项目的开发依赖，使用命名卷保存数据。S3 开发实例使用 [RustFS 官方容器](https://docs.rustfs.com/en/installation/container/docker)，提供持久化 S3 兼容接口；生产环境可配置 AWS S3 或其他兼容供应方，服务代码无需更换。

| 服务 | 本地地址 |
| --- | --- |
| PostgreSQL | `127.0.0.1:15432`，数据库 `tripmap` |
| Redis | `127.0.0.1:16379` |
| S3 API | `http://127.0.0.1:19000` |
| S3 开发控制台 | `http://127.0.0.1:19001` |
| BFF（公网入口） | `http://127.0.0.1:18081` |
| tripmap 服务 HTTP（仅供 BFF 访问） | `http://127.0.0.1:18082` |
| tripmap 服务 gRPC（本地示例 h2c，仅供 BFF 访问） | `127.0.0.1:18083` |
| Vite 前端 | 启动时输出地址，通常为 `http://localhost:5173` |

端口避开了现有 `neo-box` 开发服务。Vite 代理 `/api`、`/ping` 和 `/readyz` 到 BFF 的 `18081`；若改变 BFF 端口，同时更新代理配置。`make deps-down` 仅停止并移除本项目容器，保留数据卷。

## 配置与启动规则

`config.tripmap.example.yaml`（tripmap）和 `config.bff.example.yaml`（BFF，见 [BFF 配置](bff.md#配置)）提供本地示例。复制后的 `config.tripmap.yaml`、`config.bff.yaml` 和 `.env` 已被 Git 忽略，实际部署凭据只放在未跟踪配置或挂载的 Secret 中。

Butterfly 从 `BUTTERFLY_CONFIG_FILE_PATH` 读取同一个 YAML，`BUTTERFLY_CONFIG_TYPE=file` 启用文件模式。与 `neo-box` 一致，YAML 中的 `${VAR}` 不会自动展开。`.env.example` 提供文件模式与端口示例；`make dev` 直接设置这些变量，无需自动加载 `.env`。

### 可选共享 Cookie Domain

BFF 的 `auth.cookie_domain` 默认空值（host-only）。仅在所有子域均可信时显式设置例如 `example.com`，并启用 `auth.cookie_secure: true`；启动会拒绝公共后缀、IP、通配符、非法域以及未被域覆盖的 API/导航/CORS 主机。会话、CSRF 与注销恢复 Cookie 一致使用该 Domain；不免除精确 Origin/CORS/CSRF 校验。切换需停写、完成在途注销、清理各 API 主机旧 Cookie 并重新登录，详见 [BFF 共享 Cookie 配置](bff.md#可选共享-cookie-domain)。公开示例保持空值，真实值只由部署配置提供。

### Consul 配置与路径前缀

BFF 和 tripmap 均可通过 Consul KV 读取配置。下面的变量在进程启动前设置，不写入业务 YAML；`make dev` 会显式启用文件模式，使用 Consul 时直接运行已构建的服务或配置容器环境变量。

| 环境变量 | 用途与默认行为 |
| --- | --- |
| `BUTTERFLY_CONFIG_TYPE` | `file` 读取本地文件；Consul 模式显式设为 `consul`。当前 Butterfly 对任何非 `file` 值都选择 Consul，因此应避免拼写错误 |
| `BUTTERFLY_CONFIG_CONSUL_ADDRESS` | Consul HTTP API 地址，例如 `http://127.0.0.1:8500`；部署时填写服务进程可访问的地址 |
| `BUTTERFLY_NAMESPACE` | 应用配置的 KV 路径前缀；未设置或空字符串时为 `apps`，首尾 `/` 会被去掉 |
| `BUTTERFLY_CONFIG_CONSUL_NAMESPACE` | 可选，传给 Consul API 客户端的 Namespace；只在 Consul 部署支持并使用该能力时设置，与 KV 路径前缀独立 |

配置 key 按 `<BUTTERFLY_NAMESPACE>/<服务名>` 拼接，服务名固定为 `tripmap` 和 `bff`，不添加 `.yaml` 后缀。默认 key 分别是 `apps/tripmap`、`apps/bff`；例如前缀设为 `kongken/prod` 时，读取 `kongken/prod/tripmap`、`kongken/prod/bff`。`BUTTERFLY_CONFIG_CONSUL_NAMESPACE` 不会拼进这些 key，不能用它替代路径前缀。

每个 key 的 value 保存对应服务的**完整 YAML 内容**（业务配置及 `log`、`store` 等框架配置），结构与 `config.tripmap.example.yaml` 或 `config.bff.example.yaml` 一致；不将 YAML 字段拆成多个 KV key。Consul 模式不使用 `BUTTERFLY_CONFIG_FILE_PATH`，文件模式忽略 KV key；两种模式都不会展开 YAML 中的 `${VAR}`。

例如先在 Consul 写入 `kongken/prod/tripmap` 的完整 YAML，再启动 tripmap：

```bash
export BUTTERFLY_CONFIG_TYPE=consul
export BUTTERFLY_CONFIG_CONSUL_ADDRESS=http://127.0.0.1:8500
export BUTTERFLY_NAMESPACE=kongken/prod
# 仅在需要 Consul API Namespace 时另外设置：
# export BUTTERFLY_CONFIG_CONSUL_NAMESPACE=team-a
PORT=18082 ./bin/tripmap
```

BFF 设置相同环境变量，在其 `kongken/prod/bff` key 写入 BFF 配置后，于另一个终端启动 `PORT=18081 ./bin/bff`。示例假定已运行 `make build`；端口与监听仍遵循各服务配置。证书、公私钥等文件路径仍须在对应进程或容器内可读，Consul 不负责分发这些文件。

现有 Docker 镜像和 `deploy/compose.stack.example.yaml` 默认 `BUTTERFLY_CONFIG_TYPE=file`；切换时必须覆盖为 `consul`，并提供地址和所需路径前缀。Consul 配置在启动时读取，当前没有热更新监听；修改后需重启对应服务。`storage-init` 是独立工具，仍从本地 YAML 读取配置，不随服务的 Consul 模式切换。

### 业务配置与启动检查

- `db_store` 指向 `store.db` 的命名连接，必须为 PostgreSQL。
- `redis_store` 指向 `store.redis` 的命名连接。
- tripmap 没有 `storage` 配置，也没有 `store.s3`：对象存储只在 filesrv（见“内部文件服务 filesrv”）。
- `auth.client_ip_header` 用于分享/退订限流；生产在 BFF 之后设为 `X-Real-IP`。账号会话/CSRF 在 `config.bff.yaml`（[BFF 配置](bff.md#配置)）。
- `grpc.listen` 必填，`grpc.transport` 为 `tls`（默认）或 `h2c`：tripmap 自管的原生 gRPC 监听（业务 RPC 只在这里提供，BFF 调用）。`tls` 要求 `grpc.cert_file`、`grpc.key_file`；`h2c`（明文 HTTP/2，仅限经批准的可信内网）不加载证书，仍配置 cert/key 则启动失败；未知值启动失败，也不会按证书缺失推测为 h2c。`grpc.max_message_bytes` 默认 20 MiB。`internal_auth`（下一条）在两种模式下都必填，风险与切换见 [BFF 内部 gRPC 与凭证](bff.md#内部-grpc-与凭证)。
- `internal_auth.issuer`、`audience`、`trusted_keys[]` 必填；每项需要 `kid`，以及 `public_key`（内联 PKIX Ed25519 PEM）或 `public_key_file` **二选一**。缺失、同时设置、格式错误或非 Ed25519 均启动失败，不会回退另一来源。可选 `clock_skew`（默认 10 秒）：只接受这些 BFF 公钥签名的内部凭证，规则见 [内部 gRPC 与凭证](bff.md#内部-grpc-与凭证)。本地可用 `make dev-secrets` 生成文件或[在配置内填写 PEM](bff.md#配置内联签名密钥)。
- `mapbox_tiles.enabled` 开启 Mapbox 瓦片代理（默认关闭），`token`、`username`、`style_id` 等见下文“Mapbox 瓦片代理（可选）”。
- `share.public_base_url` 开启公开分享（为空即关闭）；`share.app_index_url`、`share.html_csp`、`share.file_origin`（公开照片重定向到的存储 origin，放行页面的 `img-src`）与限流项见下文 F6 一节。
- `auto_migrate: true` 在启动时通过 Ent 创建或补充表结构。本地示例开启；生产环境应设为 `false`，改由下文“版本化数据库迁移”中评审过的 SQL 文件升级，再启动新版本后端。

启动时检查 PostgreSQL 与 Redis，缺失或不可连接则启动失败。filesrv 启动时另外检查 S3 bucket，后端从不在启动时自动创建 bucket；`make storage-init` 是独立显式操作，bucket 已存在且可访问时直接成功，不会配置公共访问策略。

filesrv 的 S3 兼容服务可设置 endpoint 和 `use_path_style: true`；AWS S3 可省略 endpoint 并按供应方配置 region 和访问凭据。该 Butterfly 版本使用配置文件中的静态凭据。PostgreSQL 密码在框架内直接拼接 DSN，需避免 `@ : / ? # %` 等未转义字符。

## 已实现接口

下表是 tripmap 自身接口。BFF `/readyz` 含 `bff_postgres`、`bff_redis`、`tripmap_grpc` 等，见 [BFF 健康检查](bff.md#健康检查)与 [部署与发布](deployment.md#健康检查)。

| 接口 | 行为 |
| --- | --- |
| `GET /ping` | 存活检查，返回 `{"message":"pong"}` |
| `GET /readyz` | 检查 PostgreSQL 和 Redis；全部可用返回 200，否则 503（S3 只由 filesrv 检查） |
| gRPC `tripmap.v1.SystemService/GetStatus` | 仅在内部 gRPC 端口（TLS / h2c），匿名方法但仍需 BFF 凭证；返回 `ready`、各依赖的 `name` / `ready`、`footprint_schema`、`share_enabled`、`region_version` |
| `POST /api/bff.tripmap.v1.StatusService/GetStatus`（BFF） | 浏览器的匿名状态查询，内容与上一行相同，由 BFF 经内部 gRPC 获取 |

就绪检查对每个依赖设置 2 秒超时并发执行，只返回状态，不返回原始驱动错误、连接字符串或凭据。RPC 请求成功时 HTTP 状态表示 RPC 调用结果，依赖可用性应读取响应中的 `ready`；运维探针使用 `/readyz`。tripmap 原来的 Connect 版 `tripmap.v1.SystemService` 已移除，不保留旧过程名。

```bash
curl --fail http://127.0.0.1:18082/ping
curl --fail http://127.0.0.1:18082/readyz
# 经 BFF（先 make dev-secrets，BFF 与 tripmap 都已启动）
curl --fail http://127.0.0.1:18081/api/bff.tripmap.v1.StatusService/GetStatus \
  -H 'Content-Type: application/json' \
  -H 'Connect-Protocol-Version: 1' \
  -d '{}'
```

状态接口无用户数据，无需登录。前端 `getBackendStatus()` 使用独立的匿名客户端（不带 Authorization 与 Cookie）：同步前的能力检查（`footprint_schema`、`region_version`）、账号面板的分享入口和公开的 `/status` 页面都使用它；没有配置 `VITE_API_BASE_URL` 时前端根本不会发请求。

### 账号与会话（浏览器：`bff.v1.AuthService`）

浏览器通过 BFF 使用 `bff.v1.AuthService`（Cookie `kongken_sid`、CSRF）。usersrv 是唯一的账号来源：邮箱、密码哈希、账号状态、角色和 `auth_version` 都在 usersrv；BFF 不保存密码，也没有第三方登录。完整行为见 [BFF](bff.md#账号会话与注销p4)。

- BFF 会话令牌是随机生成的，库内只存摘要；会话行记录用户 UUID、usersrv 的 `auth_version`、真实的密码验证时间与过期时间，旧版本（无 `auth_version`）的行在第一次使用时被撤销。每个受保护请求和每次 MCP 工具调用都会向 usersrv 取 `GetAuthState`，账号不再 active、版本变化或 usersrv 不可用都不会转发请求。
- 限流（Redis 固定窗口）：单条足迹写入每用户 600 次/分钟；批量同步按项一次性扣减，每用户每分钟共 6000 项（一个满批 2000 项，一次迁移可连续发送数批）；已有回执的批量重放不消耗额度。超限返回 `resource_exhausted`，Redis 不可用时返回 `unavailable`（不放行）。
- 注册、邮箱验证、找回密码与密码策略（至少 12 个字符）由 usersrv 实现；BFF 对这些入口只做统一应答与入口限流之外的转发，不暴露账号是否存在。

### 足迹（`tripmap.v1.FootprintService`）

所有方法都要求登录，用户 ID 只取自会话，请求中没有用户字段。

| 方法 | 行为 |
| --- | --- |
| `GetFootprints` | 在同一事务快照中返回全部城市足迹、旅行、省份标记、`revision`、`schema_version` 与 `region_version`（城市按区域 ID、省份按省份 ID、旅行按 ID 排序）。城市的 `date` / `note` 为空；版本 1 账号读取时为每个城市合成一次 `legacy-<区域 ID>` 旅行，不修改数据 |
| `UpsertVisit` / `DeleteVisit` | 旧接口：保存或取消一个城市足迹；`UpsertVisit` 等于“城市加 `legacy-<区域 ID>` 旅行”，`DeleteVisit` 连同旅行一起删除 |
| `UpsertProvinceMark` / `DeleteProvinceMark` | 保存或取消独立省份标记；与城市足迹互不影响 |

- 服务端用嵌入的区域索引校验：区域 ID 存在，名称、所属省份与索引一致，颜色是五种之一，旅行日期为空或真实日历日期，备注不超过 1000 个 UTF-16 码元，旅行 ID 匹配 `^[A-Za-z0-9_-]{1,64}$`。校验失败返回 `invalid_argument`。
- 每次写入在持有用户行锁的事务中执行，同一用户的写入串行；只有实际改变数据才使 `revision` +1。内容相同的重复保存、删除不存在的记录都成功且不增加 revision，因此重试幂等，响应中的 `changed` / `deleted` 表示是否发生变化。
- `base_revision` 保持旧客户端兼容：未设置 `require_revision` 时，0 表示不检查，非 0 表示检查。新增 `require_revision: true` 会检查任何 base_revision（包含 0）。检查版本与当前 revision 不同、且写入会改变数据时返回 `aborted`，附带 `RevisionConflict.current_revision`；已生效请求的同内容重放仍幂等成功。新前端读取完整快照后逐记录精确版本写入，版本变化时重新三方合并，同记录冲突需要用户选择。部署须先更新支持 `require_revision` 的后端，再部署新前端（旧后端忽略该字段，无法保护初始 revision=0）。增量变更日志、删除 tombstone 和批量接口见下文 F1 新接口。
- 区域索引的后端副本是 `internal/tripmap/regions/regions.json`，必须与 `packages/geo-data/data/regions.json` 一致；`npm run download:maps` 会同时写入两份，Go 测试会比对。金门 `tw-09020`、连江县（马祖）`tw-09007` 归福建 `350000`，ID 和名称保持不变。
- 这两项旧云端记录若仍存为台湾 `710000`，快照和写入响应会返回规范化的福建归属，不修改原行、不提升 revision；旧客户端提交台湾归属时也先规范化再严格校验。与既有记录相同的规范化重放仍幂等，实际修改日期、颜色或备注后才按原有用户锁与 revision 机制写回福建归属。其他错误归属仍拒绝；没有数据库 schema 变化；F10 另提供用户确认的批量区域迁移。独立台湾省份标记保留。
- 此归属修正需先部署后端，再部署前端，以免新前端向尚未更新区域索引的旧后端提交福建记录被拒绝。

### 快照（`bff.tripmap.v1.SnapshotService` → `tripmap.v1.SnapshotService`，F3）

浏览器经 BFF Connect（Cookie + CSRF；读/list 带 schema/区域头）调用 `bff.tripmap.v1.SnapshotService`（`internal/bff/tripmap/snapshot/` → tripmap gRPC）。所有方法都要求登录，只访问当前用户自己的快照；快照内容是 `SnapshotData`（城市足迹和省份标记），保存为 gzip 压缩的 Protobuf，不可修改。tripmap HTTP 不再挂载 `SnapshotService` Connect。

| 方法 | 行为 |
| --- | --- |
| `ListSnapshots` | 按时间倒序返回元数据（ID、来源 `reason`、时间、城市、旅行与省份标记数量、快照时的 `revision`、`schema_version`），不读取内容 |
| `CreateSnapshot` | 在持有用户行锁的事务中保存当前足迹。客户端只能请求 `manual` 或 `before_migration`，其他值返回 `invalid_argument`；该 `revision` 已有快照时返回已有的（`created: false`），不重复保存。每用户每小时最多 30 次 |
| `GetSnapshot` | 返回元数据与全部记录（含旅行），供预览与比较；他人或不存在的 ID 返回 `not_found`。升级前保存的版本 1 快照在读取时转为版本 2（城市的日期与备注成为 `legacy-<区域 ID>` 旅行），已存储的载荷不被改写 |
| `RestoreSnapshot` | 参数 `snapshot_id`、`base_revision`、`mutation_id`。同一事务内：校验 `base_revision` 等于当前 revision（含 0，不同则 `aborted` 并附 `RevisionConflict`），保存 `before_restore` 快照，按最小差异（先删除、再新增或改写）把足迹改成与快照一致（先删旅行与城市，再新增或改写城市，最后新增或改写旅行；旅行换了所属城市时先删后建），每条变更照常写入变更日志并推进 revision。每用户每分钟最多 6 次 |

- 恢复的变更与普通编辑一样进入 `footprint_changes`，其他设备通过 `GetChanges` 增量同步；全部成功才提交，失败不留下部分结果，也不留下 `before_restore` 快照。
- `mutation_id` 与请求内容（快照 ID 和 `base_revision`）的哈希存入 `sync_receipts`（同一张表，`snapshot_id` 记录撤销用快照）：同 ID 同内容的重试不再次执行，返回原 revision、变更数和撤销快照（`replayed: true`；该快照已被保留规则清理时为空）；同 ID 不同内容返回 `already_exists`。回执检查先于 revision 检查，因此丢失响应后的重试不会误报冲突。
- 快照载荷在预览/恢复时按 F10 历史元组映射临时投影，旧载荷不改写；未知 `region_version`、未映射记录或目标 ID 碰撞返回 `failed_precondition`，云端不变。schema 1 的旅行 ID 按原区域 ID 生成，再映射城市归属。
- `reason` 取值：`manual`、`scheduled`、`before_migration`、`before_restore`。Protobuf 中用字符串而非 enum，是因为前端 `erasableSyntaxOnly` 禁止生成的 TypeScript enum。

**保留与定时（默认值，常量在 `internal/tripmap/application/snapshot_service.go`）。** 保留 30 天、始终保留最新 10 个、每账号最多 50 个，每次保存快照时对该账号执行，恢复期间不会清理正在恢复的快照；快照间隔 24 小时。`app.go` 的每小时维护任务在 Redis 锁 `tripmap:snapshot-maintenance`（50 分钟）保护下调用 `RunSnapshotMaintenance`：为“有足迹、自最新快照后有改动、且 24 小时内没有任何快照”的账号保存 `scheduled` 快照（在用户行锁内再次判断，多实例或重复运行不会产生重复），并对不再变化账号的过期快照执行保留规则。删除云端数据通过外键级联删除全部快照。

登录由 `bff.v1.AuthService/LoginWithEmail` 完成并设置 Cookie。空 Cookie 罐不能直接调用受保护接口；命令行测试须使用已登录的 BFF Cookie，并为写操作获取 CSRF token。

## F6 公开分享（`bff.tripmap.v1.ShareService` / `tripmap.v1.ShareService` gRPC）

用户可见规则见 [功能描述](trip-map/features.md#公开分享页与预览图f6)，行为细节、部署与限制见 [公开分享页与预览图](trip-map/sharing.md)。

**所有者接口（需要登录，账号只取自会话）。**

| 方法 | 行为 |
| --- | --- |
| `GetShare` | 返回已保存的设置、版本、完整链接（仅已发布时）、发布时的足迹 revision 与当前 revision；`enabled=false` 表示服务端未配置分享 |
| `PreviewShare` | 为候选设置构造将公开的内容并原样返回（`content_json`），同时返回当前足迹 revision 和照片句柄映射，不写任何数据；每用户每分钟 30 次 |
| `SaveShare` | 以 `expected_version` 条件保存。`mutation_id` 与**完整请求哈希**（期望版本、预览 revision、设置、选中照片、是否刷新）绑定，复用 `sync_receipts` 作为幂等回执：相同请求重放原结果，同 ID 不同内容返回 `already_exists`，过期请求不会因设置相同而被当作重放。新增内容（首次发布、新增字段或照片、`refresh_content`）在用户行锁内读取当前足迹，要求 `preview_revision` 等于当前 revision，否则 `aborted`（带 revision 冲突细节）；只收回字段时不读取足迹。重新发布生成新令牌，旧令牌从不复用。每用户每分钟 20 次写入 |
| `RevokeShare` | 无条件、立即删除令牌和快照，保留设置草稿；以 `mutation_id` 幂等 |

保存在单个事务内取得用户行的最小更新锁，与足迹同步、云端数据删除串行。快照 gzip 后上限 4 MiB，超过返回 `failed_precondition`（不截断）。`shares` 的变化不影响会话、快照或云同步。

**公开路由（无浏览器会话，分享令牌为凭证）：** `GET|HEAD /s/<token>`、`/s/<token>/og.png`、`/api/share/<token>/data`、`/api/share/<token>/photos/<句柄>`（见 [公开接口](trip-map/sharing.md#公开接口)）由 **BFF** 终止 HTTP 并调用 `tripmap.v1.SharePublicService`；领域逻辑在 `internal/tripmap/application/share_public.go`。tripmap HTTP 不再挂载 `/s/` 与 `/api/share/`（#36）。

**配置。**

| 字段 | 含义 |
| --- | --- |
| `share.public_base_url` | 站点地址，分享链接 = 它 + `/s/<令牌>`；为空则分享关闭，`GetStatus.share_enabled=false` |
| `share.app_index_url` | 受信任的前端 `index.html` 地址，用于注入 OG 标签；可空（使用最小页面）；不得包含 `/s/`、`/api/`，不受用户输入控制 |
| `share.html_csp` | 覆盖分享 HTML 的 CSP，默认严格同源；Vite 开发服务器需要放宽 |
| `share.page_rate_per_minute` / `image_…` / `miss_…` / `photo_…` | 每客户端地址每分钟限额，默认 120 / 30 / 30 / 300 |

**部署顺序与反向代理。** 先应用 `migrations/tripmap/20261014022913_f6_shares.sql`，再部署后端，最后部署前端。代理（BFF 与前端 Nginx）必须转发 `/s/` 与 `/api/share/` 到后端，且这些路径不写访问日志（令牌）；位于代理之后设置 `auth.client_ip_header`。镜像内的 Nginx 配置已处理；Vite 开发服务器代理 `/s/`。后端镜像构建需要 `internal/` 下的预览资源、`packages/fixtures` 和 `packages/geo-data/data` 中的区域索引与城市坐标；前端镜像构建需要 `internal/tripmap/share/assets/geometry.json`（`check:maps` 校验）。后端 `CGO_ENABLED=0` 构建通过。

**生成。** 修改 `proto/` 后 `make buf`（同时生成 Connect、grpc-go 与 TypeScript 代码，再由 `scripts/normalize-generated-api.mjs` 将生成的 `*_pb.ts` 末尾换行统一为一个，避免生成器附加的空行导致 `git diff --check` 失败），修改 `internal/tripmap/ent/schema/` 后 `make ent`，迁移文件用 `make migration NAME=… DEV_DSN=…` 生成；生成文件不手改。

## F7 共同旅行与好友

**公网（#37–#38）：** 浏览器经 BFF `bff.tripmap.v1.FriendService` 调用好友 RPC、`bff.tripmap.v1.SharedTripService` 调用共同旅行与共享媒体 RPC（`internal/bff/tripmap/friends/`、`internal/bff/tripmap/sharedtrip/` → tripmap gRPC `CollaborationService`）。**内网：** 完整 `CollaborationService` 仅在 tripmap gRPC 注册（`CollaborationGRPC`）；tripmap HTTP 不再挂载 `CollaborationService` Connect。

所有方法均要求登录；tripmap 仅从 BFF 签发的内部凭证取得用户 ID（`rpcauth.UserIDFrom`）。浏览器经 BFF Cookie 会话调用 `bff.tripmap.v1.FriendService` / `bff.tripmap.v1.SharedTripService`。用户可见规则与验收场景见 [功能描述](trip-map/features.md#共同旅行与好友f7)。

| 方法 | 行为 |
| --- | --- |
| `GetCollaborationOverview` | 返回当前用户的唯一好友邀请码（`fc_` 前缀，首次调用自动生成并持久化）、好友可见范围设置、全部好友关系（`accepted` 与 `pending`，带 `incoming`/`outgoing` 方向）以及相关的共同旅行列表 |
| `UpdateFriendSettings` | 更新对已确认好友公开的范围（`show_cities`、`show_dates`、`show_notes`；当 `show_cities=false` 时服务端强制将 `show_dates` 和 `show_notes` 置为 `false`） |
| `SendFriendRequest` / `RespondFriendRequest` / `RemoveFriend` | 只能通过对方的 `fc_` 邀请码发起好友申请（没有按用户名查找，非 `fc_` 输入返回 `invalid_argument`）；接受或拒绝/撤回申请；解除好友关系（同一事务内清理双方未接受的共同旅行邀请，并将双方在同一共同旅行中的成员关联解绑，各自已有旅行记录保留为独立个人足迹） |
| `GetFriendFootprints` | 仅限双方处于 `accepted` 好友状态时调用。按好友的 `friend_show_*` 设置过滤并返回好友公开的省份、统计与可选城市/日期/备注，同时计算双方省份对比（`common_provinces`、`only_me_provinces`、`only_friend_provinces`）；仅当双方均开启 `friend_show_cities` 时返回 `common_cities` 与各自独占城市数 |
| `InviteToSharedTrip` / `RespondSharedTripInvite` | 创建者选择自己已存在的 `(region_code, trip_id)` 邀请已确认好友加入（角色 `editor` 或 `viewer`）。受邀者接受时，在按用户 ID 升序加行锁的单个事务内：若受邀者尚在 `schema_version=1` 则先原位升级到 `2`，若未打卡该城市则自动创建 `city_visits` 行，写入相同 `trip_id` 的 `city_trips` 行与 `footprint_changes` 变更日志并递增 `revision` |
| `UpdateSharedTrip` | `owner` 或 `active` 的 `editor` 修改共同旅行的日期或备注，在多用户行锁事务内同步更新所有 `active` 成员的 `city_trips`、变更日志与 `revision`；通过 `FootprintService.SyncChanges` 提交 `upsert_trip` 时同样自动触发跨成员同步，而 `viewer` 的修改或删除被拒绝（`permission_denied`） |
| `SetSharedTripMemberRole` / `RemoveSharedTripMember` / `LeaveSharedTrip` / `DeleteSharedTrip` | 创建者切换成员角色（`editor` / `viewer`）、移除成员、成员主动退出或创建者解散共同旅行。成员退出或被移除时，仅删除该成员在该城市的这一次 `city_trips` 子记录（写入 `delete_trip` 变更日志并推进 `revision`），保留该成员的 `city_visits` 打卡状态、其他旅行及个人媒体，不影响创建者或其他成员；创建者解散共同旅行时删除 `shared_trips` 与 `trip_members` 协作关系，所有已加入成员的 `city_trips` 保留为各自独立个人记录 |
| `ListSharedTripMedia` / `ReadSharedTripMedia` | 仅限该次共同旅行的 `active` 成员调用，列出或读取所有成员关联到该 `(region_code, trip_id)` 且状态为 `ready` 的照片与缩略图（标注上传者）；`MediaService.PrepareUpload` 同样允许共同旅行的 `owner` 与 `editor` 上传照片并拦截 `viewer`。成员退出、被移除或解除好友后立即失去访问他人上传照片的权限 |

- **并发锁序与隔离：** 涉及多个用户的写操作（接受邀请、共同编辑、移除成员、退出、解除好友）在同一数据库事务内按 `user.ID` 字典序升序执行 `SELECT … FOR UPDATE`（`lockUsers`），避免并发死锁，并与单用户的 `SyncChanges`、快照恢复、云端数据删除严格串行。
- **限流：** 协作写操作共用 Redis 固定窗口限流（每用户每分钟 60 次）。
- **好友定位：** 只按唯一好友邀请码（`fc_` 前缀）；没有用户名，展示名可以重名，不用于定位。
- **云端数据删除联动：** 内部 `AccountCleanupService` 第一阶段业务事务立即删除该用户的全部 `friendships`、`trip_members` 及创建的 `shared_trips`，其他成员各自的 `city_trips` 足迹记录不受影响。

## F8 统计、年度报告与成就（`bff.tripmap.v1.ReportService` → `tripmap.v1.ReportService`）

所有方法均要求登录，用户身份取自会话。用户可见口径、成就规则与验收场景见 [功能描述](trip-map/features.md#足迹统计年度报告与成就f8)。

| 方法 | 行为 |
| --- | --- |
| `GetReport` | 接收可选 IANA `timezone`（默认 `Asia/Shanghai`，无效时回退 `Asia/Shanghai`）与可选 `year`。在 `RepeatableRead` 只读事务快照中读取当前用户的 `revision`、城市足迹、旅行记录与省份独立标记，计算统计总览（`overview`）、全部年度报告（`annual_reports`）与 8 项旅行成就（`achievements`），每项指标与成就均附带可追溯的记录引用（`ReportRecordRef`） |

- **Redis 缓存与实时版本隔离：** 汇总结果以 Protobuf 编码缓存在 Redis 键 `<prefix>report:v2:<user_id>|<revision>|<timezone>|<local_date>|<region_version>` 中（TTL 24 小时）。由于缓存键绑定了用户当前的足迹 `revision`、区域版本与该时区下的本地日历日期 `local_date`，任何足迹或旅行的增删改推进 `revision` 后，下一次请求立即计算新版本并写入新键，不会返回过期统计。
- **定时汇总维护：** `internal/tripmap/app/app.go` 的每小时后台维护循环在 Redis 锁 `tripmap:report-maintenance`（50 分钟）保护下调用 `RunReportMaintenance`，为近期活跃且当前 `revision` 尚未缓存的账号预热默认时区（`Asia/Shanghai`）的汇总缓存。F8 无需新增 PostgreSQL 表。

## F9 私有备注搜索（`bff.tripmap.v1.SearchService` → `tripmap.v1.SearchService`）

`SearchNotes` 要求会话，身份只取当前用户，不能提交其他用户 ID；返回 `Cache-Control: no-store`。请求：`query`（≤100 UTF-16 码元、≤8 个空白分隔词）、可选 `province_code`、`limit`（默认 20，最大 50）、`offset`（最大 100000）及可选 `expected_revision`（offset > 0 时必填）。响应：城市/省份 ID、旅行 ID、日期、纯文本完整备注、`revision`、`next_offset`、`has_more`；最多多读 1 条判断下一页，不查询总数。

- 在 3 秒超时的 PostgreSQL `RepeatableRead` 只读事务中读取用户 schema/revision 与结果；分页 revision 不同返回 `aborted`，前端回退本机结果并允许重试。账号停用、令牌撤销/过期由认证拦截器拒绝，事务内再次检查用户停用状态。
- Ent 参数化、转义的 `NoteContainsFold` 在整条备注上执行所有词的 AND 匹配（中文片段、英文不区分大小写），`%`、`_`、引号按字面匹配，不接受查询表达式。这不是中文分词、相关度排序或语义搜索。
- schema 1 查询 `city_visits.note` 并返回 `legacy-<区域 ID>`；schema 2 仅查询 `city_trips.note`，限定旅行和城市都属于当前用户，不搜索冻结旧列。省份筛选按当前区域索引的城市 ID，兼容金门/马祖旧台湾归属；返回规范化名称与省份 ID。
- 每用户每分钟最多 60 次查询（Redis，不可用返回 `unavailable`，不放行）；处理器请求读取上限 4 KiB。结果不放 Redis、不创建备注副本或新增表/扩展，不需要数据库迁移。
- 当前利用已有用户索引缩小范围后执行字面包含扫描，无专用全文/GIN 索引；超大账号或深分页可能超时，需要后续测量后再决定专用索引/分词方案。前端失败时明确显示本机缓存结果，不把错误当成空结果。

区域拼音搜索由 `packages/geo-data/data/search-index.json` 在前端离线完成，不调用后端。部署新增 RPC 时先升级后端再部署前端；旧后端没有接口时备注搜索会提示并回退本机缓存。

## F10 区域数据服务（`bff.tripmap.v1.RegionService` → `tripmap.v1.RegionService`）

浏览器经 BFF 调用 `proto/bff/tripmap/v1/region.proto`；BFF 适配 tripmap 内部 gRPC（`internal/bff/tripmap/region/` → `internal/tripmap/application/region_grpc.go`）。业务契约仍为 `proto/tripmap/v1/regions.proto`，实现在 `internal/tripmap/application/region_service.go`。所有方法须认证（BFF Cookie + 内部凭证），只迁移当前会话用户的数据，区域索引本身不含私有足迹。使用与足迹校验同一 `internal/tripmap/regions.Index`，版本和映射由前后端共用生成流程维护，详见 [数据与地图说明](trip-map/data-and-maps.md#区域索引版本与维护f10)。不新增表、列或数据库迁移。

| 方法 | 行为 |
| --- | --- |
| `GetRegionIndex` | `known_version` 与当前一致时返回 `not_modified: true`，不重复传 `index_json`/`mappings`；否则返回完整公开 ID/名称索引、精确历史元组映射及支持版本；不包含 GeoJSON |
| `PreviewRegionUpgrade` | 3 秒超时、RepeatableRead 只读事务；返回当前 `version`、用户 `revision`、城市或 orphan-media 变化与 `blockers`；每用户 60 次/分钟；`Cache-Control: no-store` |
| `ApplyRegionUpgrade` | 必须提交当前 `version`、预览 `base_revision` 与唯一 `mutation_id`；每用户每分钟 6 个新尝试，既有回执不耗额度。用户行锁内重新计划、保存 `before_migration` 快照（同 revision 已有则复用），原位迁移并写日志和回执，同一事务提交 |

- 城市 ID 改号保留城市数据库 ID、颜色、用户内容及稳定旅行 ID；必要时先原位升级 schema 1，再原子替换不可普通编辑的旅行 region 字段，保留行 ID 和创建/更新时间。迁移媒体关联而不动 S3 key，包括已取消打卡的 orphan-media。媒体-only 迁移不增加足迹 revision。独立省份标记与已发布分享不更新。
- 同 ID 同请求返回原 revision/数量/快照 ID，跨 RPC 复用或不同内容返回 `already_exists`；回执先于当前版本/revision 检查。版本不一致/未映射/碰撞/共同旅行待协调返回 `failed_precondition`；预览 revision 变化返回 `aborted`；所有拒绝均不留下部分修改或迁移快照。
- `SystemService.GetStatus.region_version` 与 `GetFootprints` / `GetChanges.region_version` 广播当前摘要。前端统一发送 `X-Tripmap-Regions`，CORS 允许该头；新前端在同步前核对能力与版本。认证后区域相关 RPC 拒绝非空的不匹配头，Auth 和 Region 诊断/迁移不受头限制。缺失头继续按 legacy 客户端兼容，F5 的 schema 保护仍有效；`SyncChanges` 仅对已提交的精确回执绕过区域版本检查，新写入仍拒绝。
- 普通足迹写入、快照恢复和新媒体签发在退休/未映射城市 ID 尚未迁移时停止，避免在原旧行旁创建第二条当前城市。迁移表不猜测名称、不重用现存 ID，所有旧 ID 直接指向当前目标；拆分、多对一用户记录合并、省份 ID 改号与共同旅行跨账号 ID 改号未自动实现。真实 ID 改号与待发送旧批次并存时，应先导出缓存交由维护者处理；不会改写队列或悄悄丢弃未同步目标。

**部署。** 先部署带相同索引/映射摘要的后端，再部署前端。区域版本更新前归档历史版本并保留映射，重新生成 search/map/share 受影响资源及 Go/TS 契约，验证通过后发布；地图仍随页面静态分发，运行时不取第三方边界数据。不做启动时全库自动迁移或自动回滚行政数据。

## F11 行程服务（`bff.tripmap.v1.ItineraryService` → `tripmap.v1.ItineraryService`）

浏览器经 BFF 调用 `proto/bff/tripmap/v1/itinerary.proto`；BFF 适配 tripmap 内部 gRPC（`internal/bff/tripmap/itinerary/` → `internal/tripmap/application/itinerary_grpc.go`）。业务契约仍为 `proto/tripmap/v1/itinerary.proto`，实现在 `internal/tripmap/application/itinerary_service.go`，路程估算在 `internal/tripmap/itinerary`（内嵌 `coords.json`，由 `apps/trip-map/scripts/prepare-city-coords.mjs` 从 `apps/trip-map/public/maps` 生成并与 `packages/geo-data/data/city-coords.json` 逐字节一致，`npm run check:maps` 与 Go 测试都会核对）。所有方法须认证（BFF Cookie + 内部凭证），只读写当前用户的行程；不可见行程统一 `not_found`。

| 方法 | 行为 |
| --- | --- |
| `ListItineraries` | 返回自己的全部行程（含站点、路段、总计）和估算策略 `policy` |
| `GetItinerary` | 按 ID 读取，不存在或不属于自己返回 `not_found` |
| `SaveItinerary` | 创建或更新；新建时 `expected_version` 为 0；更新已有行程必须提交其当前版本，为 0 或不符返回 `aborted`；同 `mutation_id` 同内容返回原结果且 `replayed: true`，内容不同返回 `already_exists`；校验名称/备注/颜色、2–100 个站点、区域 ID（历史 ID 先按 F10 映射）、日期、备注、交通方式 |
| `DeleteItinerary` | 删除自己的行程；`expected_version` 大于 0 时须等于当前版本，否则 `aborted`；不存在（且未带版本）返回 `deleted: false` |

- 估算策略固定为 `offline_great_circle`、`external_api_enabled: false`、`free_builtin`、`redis_leg_24h_and_local_deterministic`。单段结果缓存在 Redis `<prefix>:itinerary:leg:v1:<from>:<to>:<mode>`（24 小时）；缓存不可用时直接计算，不影响结果。`from_cache` 仅表示整条行程的路段都来自缓存。
- 表 `itineraries`：所属用户（外键，级联删除）、`itinerary_id`（`user_id + itinerary_id` 唯一）、标题、备注、颜色、`version`、站点 JSON、创建/更新时间；迁移 `migrations/tripmap/20261014140617_f11_itineraries.sql`。
- 删除云端数据时删除行程；`RegionService` 迁移同时改写行程站点中的历史城市 ID（行程里出现未映射区域时作为阻止项）。其余部署与验证同上，先部署后端再部署前端。

## F12 提醒与通知（`bff.tripmap.v1.NotificationService` / `tripmap.v1.NotificationService`）

规则与验收见 [功能描述](trip-map/features.md#提醒与通知f12)。浏览器经 BFF `bff.tripmap.v1.NotificationService`（Connect + Cookie 会话）；BFF 适配 tripmap gRPC `NotificationService`（内部 Ed25519 凭证 + 用户 ID）。所有设置方法须认证，只读写当前会话用户的设置。契约：`proto/bff/tripmap/v1/notification.proto`、`proto/tripmap/v1/notification.proto`；实现在 `internal/bff/tripmap/notification/`（BFF 适配）、`internal/tripmap/application/notification_service.go`（业务 RPC）、`notification_maintenance.go`（发送）、`notification_public.go` / `notification_public_grpc.go`（退订领域逻辑），发送通道在 `internal/tripmap/notification`。tripmap HTTP 不再挂载 `NotificationService` Connect 或公开退订路由（#44 清理其余 Connect 代理）。

**配置**（`notification`，全部可选；示例见 `config.tripmap.example.yaml`，真实凭据放在被忽略的 `config.tripmap.yaml` 或挂载 Secret 中）：

| 字段 | 说明 |
| --- | --- |
| `public_base_url` | 站点对外地址；邮件链接和点击推送后打开的地址由它生成，不读取请求头。`/api/` 须能到达本后端（Vite 开发代理和前端镜像的 Nginx 已转发） |
| `secret` | 签名退订链接，至少 32 个字符；启用 SMTP 时必填。更换会使已发邮件里的退订链接失效 |
| `smtp.host/port/username/password/from/tls` | 发信服务器；`tls` 为 `starttls`（默认）、`tls`（隐式 TLS，常用 465）或 `none`（仅本地测试服务器） |
| `web_push.vapid_public_key/vapid_private_key/subject` | 浏览器推送；用 `make vapid-keys` 生成，`subject` 为 `mailto:` 或 `https:`；非 localhost 的站点须使用 HTTPS |

邮件渠道需要 `smtp.host`、`from`、`secret` 和 `public_base_url` 同时配置，推送渠道需要两把 VAPID 密钥；不完整的配置在启动校验时报错，未配置的渠道在接口里报告为不可用，开关无法开启。

| 方法 | 行为 |
| --- | --- |
| `GetNotificationSettings` | 返回每个类型/渠道的开关（缺失的行视为关闭）、时区、发送小时、是否显示地点、打码邮箱、待验证邮箱、已订阅设备数，以及 `email_available`、`push_available`、`vapid_public_key` |
| `UpdateNotificationSettings` | 更新时区（IANA 名称）、发送小时（0–23）、是否显示地点和所列开关；开启邮件需要服务器已配置且已有验证邮箱，开启推送需要服务器已配置，否则 `failed_precondition` |
| `RequestEmailVerification` | 向新地址发送 6 位验证码（SHA-256 哈希、绑定用户和地址，15 分钟有效）；每账号每小时 5 次、每地址每小时 3 次 |
| `ConfirmEmail` | 校验验证码，最多尝试 5 次；成功后地址才生效 |
| `RemoveEmail` | 删除地址并关闭所有邮件开关 |
| `RegisterPushSubscription` / `RemovePushSubscription` | 保存或删除当前浏览器的订阅；同一端点登记到另一账号时转移；每账号最多 10 个；端点和密钥只用于发送，不返回客户端 |
| `SendTestNotification` | 向一个渠道发送固定的通用测试消息（不含足迹数据）；推送全部失败时返回 `unavailable` |

写接口每用户每分钟 30 次，读接口 120 次；提供商返回的邮箱不会被存储（邮箱只来自用户输入并验证）。

**发送。** `internal/tripmap/app` 每小时在 Redis 锁 `tripmap:notification-maintenance` 下运行一次 `RunNotificationMaintenance`：按用户时区计算本地日期，到达发送小时后，为开启的类型/渠道在 `notification_deliveries` 里以唯一键（用户、类型、渠道、周期；周期为本地日期，年度为年份）先占位再发送，所以多实例或重复检查不会重复发送；失败最多尝试 3 次，状态为 `pending/sent/failed/skipped`，占位后进程崩溃的周期不再重发（最多一次）；发送记录保留 30 天后清理。回忆匹配规则：往年同月同日的旅行，非闰年的 2 月 28 日包含 2 月 29 日的旅行；旧版本 1 账号读取 `city_visits.travel_date`，版本 2 账号读取 `city_trips`；年度回顾在用户本地 1 月 1–7 日发送上一年的数量。

**邮件。** 标准库 `net/smtp`，UTF-8 quoted-printable，拒绝头注入；每封邮件带 `List-Unsubscribe` 与 `List-Unsubscribe-Post: List-Unsubscribe=One-Click`。退订链接 `GET/HEAD/POST /api/notifications/unsubscribe?t=<令牌>` 由 **BFF** 应答 HTML，经 gRPC 调用 `tripmap.v1.NotificationPublicService/ProcessEmailUnsubscribe`（匿名内部凭证 + 签名令牌）：令牌为 `userID|kind` 的 HMAC-SHA256（`kind` 为 `*` 表示全部邮件类型），无状态；GET/HEAD 只显示确认页，POST（含邮件客户端一键退订）才关闭对应开关；BFF 边缘与 tripmap 均按客户端 IP 限流，响应 `no-store`、`noindex`、严格 CSP，密钥未配置时不可用，访问日志与 Referer 不记录令牌。

**推送。** 使用 `github.com/SherClockHolmes/webpush-go`；发送前校验端点：必须是 https、域名（非 IP）、端口 443，拨号时再次检查解析出的 IP 不在内网/回环/链路本地等范围，不跟随重定向、不使用代理；返回 404/410 的订阅删除，连续失败 5 次的订阅删除。前端 Service Worker 在 `apps/trip-map/public/sw.js`，只显示服务端发来的标题和正文，点击只打开本站；前端镜像的 Nginx 对 `/sw.js` 设置 `no-cache`，并对 `/api/notifications/` 关闭访问日志、清除 Referer。

**数据与部署。** 新表 `notification_profiles`（每用户一行：时区、发送小时、是否显示地点、已验证邮箱、待验证邮箱及验证码哈希/过期时间/尝试次数）、`notification_settings`（`user_id + kind + channel` 唯一，缺失即关闭）、`push_subscriptions`（`endpoint_hash` 唯一）、`notification_deliveries`；均通过 `users` 外键级联删除，删除云端数据时一并清除。迁移 `migrations/tripmap/20261014165138_f12_notifications.sql` 为纯新增。**部署顺序：** 先执行该迁移，再升级后端，最后部署前端；未配置 `notification` 时不发送任何内容。

**验证与限制。** `internal/tripmap/notification` 的测试覆盖文案、令牌、SMTP（本地假服务器）、Web Push（本地 TLS 假推送服务和 SSRF 拒绝）；`internal/tripmap/application` 的集成测试（需要 PostgreSQL 与 Redis）覆盖设置、邮箱验证、订阅转移、发送时区与幂等、重试、退订、用户隔离和云端数据清理；前端有单元测试与桌面/手机 Playwright 验收。没有对真实 SMTP 服务商和真实浏览器推送服务做验证；投递语义为最多一次，没有送达回执；每小时一次的检查使实际发送可能晚最多约 1 小时。

## 世界足迹云端文档与账号同步（`bff.tripmap.v1.WorldService` → `tripmap.v1.WorldService`，W5–W6）

规则与客户端状态机见 [世界视图规格](trip-map/world-spec.md) 第 9 节；这里记录服务端实现、前端同步、数据模型、迁移与限制。登录用户的世界视图只有一份**整体替换**的云端文档，不做逐记录合并；冲突由客户端按整份文档选择。

浏览器经 BFF 调用 `proto/bff/tripmap/v1/world.proto`；BFF 适配器 `internal/bff/tripmap/world/` 转调 tripmap 内部 gRPC（`proto/tripmap/v1/world.proto`，业务实现 `internal/tripmap/application/world_service.go` / `world_grpc.go`）。校验、规范形式、请求摘要与存储编码在不依赖数据库的 `internal/tripmap/world`。文档是**类型化 protobuf**（`WorldDocument`：`kind`、`version`、`countries`、`places`，坐标为整数微度 `lat_e6` / `lng_e6`），不是 JSON 字符串。所有方法须认证，只读写会话用户自己的文档；世界数据不进入足迹、云端快照、搜索、分享、报告、共同旅行、提醒与媒体。

| 方法 | 行为 |
| --- | --- |
| `GetWorld` | 返回 `revision` 与文档（`Cache-Control: no-store`）；从未写入的用户得到空文档（`kind: "world"`、`version: 1`、无国家与城市）与 `revision = 0`，读取不建任何行 |
| `ReplaceWorld` | 请求带 `base_revision`、`request_id`（`^[A-Za-z0-9_-]{1,64}$`）与完整文档；响应带 `applied`、`replayed`、`revision`、`document`、`cloud_revision` |

**`ReplaceWorld` 判定顺序**（`request_id` 与文档校验之外的每一步都在同一个数据库事务里，先取该用户 `users` 行的行锁，所以同一用户的写入串行）：

1. **格式与文档校验**：`base_revision` 为负、`request_id` 格式错误、文档不满足规格第 4 节（含 `kind`/`version`、国家码目录、`CN` 禁止、颜色、ID、名称裁剪与控制字符、坐标范围、日期、备注长度、重复项、城市 ≤ 5000、旅行 ≤ 10000、所有字符串字段 UTF-8 字节总和 ≤ 2,500,000）：`INVALID_ARGUMENT`，不改动任何状态，不记回执，`request_id` 仍可使用。
2. **回执重放（先于 `base_revision`）**：同一用户已有该 `request_id` 的回执且摘要相同 → `applied = true`、`replayed = true`、`revision` 为回执里的结果版本、`document` 为该请求自带的（规范形式）文档、`cloud_revision` 为当前版本；不递增，不看 `base_revision`，即使其他设备已写入新版本。摘要不同 → `ALREADY_EXISTS`（同一 `request_id` 被用于不同内容，包括同文档不同 `base_revision`），不改动任何状态。
3. **比较并替换**：`base_revision` 等于当前 `revision` → 规范化后的文档与云端结构相等则不改动、不加 `revision`，否则写入并 `revision + 1`；`applied = true`、`replayed = false`，并记录回执（含内容未变的空操作）。不相等（落后或超前）→ 不改动、不记回执，`applied = false`，`revision` 与 `cloud_revision` 为云端当前值、`document` 为云端文档：这是冲突，不是错误。

**并发。** 行锁保证同一 `base_revision` 的并发请求只有一个成功、其余按冲突返回，同一个 `request_id` 同时发两次是一次写入加一次重放。首次写入依赖每用户唯一的 `world_documents.user_id`：若约束因并发创建而拒绝，事务回滚后重读，看到的是对方已提交的版本，于是按冲突返回（最多尝试 3 次，仍失败则返回 `ABORTED` 让客户端重试），不会变成内部错误。

**回执。** 每用户保留最近 32 份成功请求的回执（`request_id`、请求摘要、结果 `revision`、每用户递增的 `seq`），写入后删除 `seq` 更旧的；回执不保存文档。摘要是服务端对 `base_revision` 与规范形式文档按固定编码计算的 SHA-256（`world.Digest`，不依赖 protobuf 序列化，客户端不参与）。回执被淘汰后，用同一 `request_id` 重放按第 3 步处理：得到冲突（云端若恰好等于目标，由客户端静默视为成功），不会重复写入。

**限流与消息大小。** 每用户每分钟读 120 次、写 60 次（含冲突与被拒的请求），超出返回 `RESOURCE_EXHAUSTED`；BFF 的 Connect 读上限是 `grpcx.LegitimatePayloadBytes`（16 MiB），内部 gRPC 为 20 MiB，合法文档（文字最多 2.5 MB）远小于二者。BFF 把 `GetWorld` 登记为只读（不要求 CSRF），`ReplaceWorld` 与其他写入一样要求 Origin 与 CSRF 令牌，并沿用 `X-Kongken-User` 账号守卫；Origin 与 CORS 是产品应用已登记的那一套，与足迹接口相同。

**存储。** 两个新 Ent 实体（`internal/tripmap/ent/schema/world.go`），迁移 `migrations/tripmap/20261026175706_world_documents.sql`（纯新增，不改动既有表）：

| 表 | 关键字段与约束 |
| --- | --- |
| `world_documents` | 所属用户（`user_id` 唯一，`users` 外键级联删除）、`revision`（≥ 1，每次改动加 1）、gzip 压缩的规范形式 `tripmap.v1.WorldDocument` 载荷、城市数与旅行数、创建/更新时间；用户首次产生改动时才有行 |
| `world_receipts` | 所属用户（外键级联删除）、`request_id`、请求摘要（十六进制 SHA-256）、结果 `revision`、每用户递增的 `seq`、创建时间；`(user_id, request_id)` 唯一、`(user_id, seq)` 唯一 |

**账号注销。** 两个实体都在 `internal/tripmap/accountcleanup` 登记（`registry_test.go` 要求每个 `User` 边都显式登记）：`deleteUserRow` 在删除用户行的同一事务里先显式删除回执与文档（外键级联删除是第二道保证）。注销后同一邮箱重新注册得到空世界（`revision = 0`），旧 `request_id` 也可重新使用。

**国家码目录。** `internal/tripmap/world/catalog.json` 是 `packages/geo-data/data/world-catalog.json` 的逐字副本（后端只读取 `code`；`CN` 在目录里但不能作为存储值，`HK`/`MO`/`TW` 不在目录里）。`npm run prepare:world` 同时写入两份，`npm run prepare:world -- --verify` 与 `npm run check:maps` 核对两份逐字一致，Go 测试 `TestCatalogIsTheFrontendCatalog` 也核对。

**测试。** `internal/tripmap/world` 用共享夹具 `packages/fixtures/world-documents.json` 验证（不带 `scope` 的 54 条用例与前端一致，含规范形式、`kind` 与白名单；`json-text`（20 条，依赖 JSON 形状/类型/小数位）与 `utf16`（2 条，孤立代理项）按夹具约定跳过，孤立代理项用无效 UTF-8 单独覆盖），另测 `trip-dates.json`、空白集合（逐码点对照 `unicode.White_Space` 全集）、上限边界（恰好 2,500,000 字节通过、多 1 字节拒绝）、摘要与存储编码；`internal/tripmap/application/world_test.go` 测未知用户、与足迹数据互不相干、回执保留 32 份与顺序、创建竞争重试、损坏载荷、注销与限流；`internal/e2e/world_chain_test.go` 经真实 BFF（Cookie + CSRF + Origin）→ tripmap → PostgreSQL 覆盖规范形式、隔离与写入守卫、非法文档、最大文档、冲突、重放与 `ALREADY_EXISTS`、回执淘汰、并发写入与注销（规格第 13 节场景 D、E、F、K）。

**限制。** 没有逐记录合并或增量同步；文档整体读写，最大约 2.5 MB 文字；回执只保留 32 份，更早的重放会退化为冲突；`GetWorld` 不做条件请求。海外城市列表没有搜索；两个标签页同时刷新离线副本的并发情形尚未单独验证。

## Mapbox 瓦片代理（可选）

规则与验收见 [功能描述](trip-map/features.md#全国与省内地图)，前端启用方式与署名见 [数据与地图说明](trip-map/data-and-maps.md#mapbox-代理底图可选)，部署见 [部署与发布](deployment.md#mapbox-底图可选)。实现在 `internal/tripmap/tiles/`，由 `internal/tripmap/app/app.go` 挂载到 tripmap 的内部 HTTP 端口；BFF 在 `internal/bff/gateway/services.go` 登记 `/api/tiles/` 并透明转发（见 [BFF](bff.md#路由)），BFF 不持有 Mapbox 配置。不新增 proto、数据库表、迁移或足迹字段。

**配置**（`mapbox_tiles`，示例见 `config.tripmap.example.yaml`；真实 token 只放在被忽略的 `config.tripmap.yaml` 或挂载 Secret 中）：

| 字段 | 说明 |
| --- | --- |
| `enabled` | 默认 `false`。关闭时 `/api/tiles/…` 对任何请求返回不缓存的 404，不访问 Mapbox、不使用 Redis；未配置此段的部署行为与之前完全相同 |
| `token` | Mapbox 公共访问令牌（`pk.` 开头；`sk.` 密钥令牌会被拒绝）。只在服务端使用，不进入响应、日志、错误和追踪；更换后重启 tripmap 即生效，前端无需重建 |
| `username`、`style_id` | 样式所属账号与样式 ID，1–64 位字母、数字、`-`、`_`；启用时三者都必填 |
| `style_version` | 可选，1–32 位字母、数字、`-`、`_` 的样式版本标签（如 `2026-10`）。设置后浏览器可见的瓦片地址为 `/api/tiles/{z}/{x}/{y}.png?v=<标签>`，只接受与配置完全相同的值；它不发给 Mapbox、不是机密，作用见下文“缓存与样式切换” |
| `max_zoom` | 1–22，默认 18；超过的层级返回 400 |
| `rate_per_minute` | 每个客户端地址每分钟请求数，默认 600，最大 100000 |
| `upstream_timeout` | 单次 Mapbox 请求（含读取响应）的上限，默认 5 秒，最大 30 秒 |
| `max_response_bytes` | 单个瓦片大小上限，默认 512 KiB，范围 1 KiB–4 MiB |

启用但配置不合法（缺字段、token 格式错误、名称含特殊字符、数值越界）时 tripmap 启动校验失败；错误信息只写字段名，不含 token。上游地址固定为 `https://api.mapbox.com` 的 Static Tiles API（`/styles/v1/{username}/{style_id}/tiles/256/{z}/{x}/{y}.png`），配置里没有可改的上游，客户端也不能指定 token、样式或上游。

**token 与账号建议**：只授予 `styles:tiles` 读取范围，只接受 `pk.` 公共令牌（高权限 `sk.` secret token 启动校验即失败）；在 Mapbox 账号设置用量告警。若 token 配了 URL 限制，tripmap 的服务端请求不带 `Referer`，可能被 Mapbox 以 403 拒绝——应改用不带 URL 限制的最小权限 token，**不要**通过伪造来源头绕过。

**请求规则**（任何一项不满足都不会访问 Mapbox，且响应都带 `Cache-Control: no-store`）：

| 条件 | 响应 |
| --- | --- |
| 代理未启用 | 404 |
| 方法不是 `GET`（含 `HEAD`） | 405，`Allow: GET` |
| 路径不是规范的 `/api/tiles/{z}/{x}/{y}.png`（多余段、`//`、`..`、编码斜杠、结尾 `/`、扩展名不是小写 `.png`） | 404 |
| 坐标不是无符号十进制整数（含前导零、正负号、小数）、`z` 超过 `max_zoom`、`x` 或 `y` 不小于 2^z | 400 |
| 带查询参数，但不是“已配置 `style_version` 且恰为 `?v=<该值>`”（含 `access_token`、`style`、重复或大小写不同的 `v`、值不匹配、未配置版本时带 `v`、空 `?`） | 400 |
| 超过 `rate_per_minute`（计数键含客户端地址，复用 Redis 固定窗口限流，键前缀 `tiles:`） | 429，`Retry-After: 60` |
| 限流存储不可用或尚未连接 | 502（不放行，避免无限制地消耗 Mapbox 额度） |

客户端地址按 `auth.client_ip_header`（生产 `X-Real-IP`，由 BFF 覆盖写入）解析；未设置时使用 TCP 对端。限流只复用现有 Redis 固定窗口操作，没有新增 Redis 命令。

**上游访问**：只发送 `Accept`、`User-Agent` 与 `Accept-Encoding: identity`（条件请求时另加下文的 `If-None-Match` 或 `If-Modified-Since`），不转发客户端的 `Authorization`、`Cookie`、`Referer`、`Origin` 或内部身份声明；不跟随重定向（任何 3xx 视为无效响应）；请求使用独立的 HTTP 传输，不经过会记录 URL 的出站追踪。成功须是 HTTP 200、不超过 `max_response_bytes`、PNG 且为 256×256 像素；其他情况一律为脱敏的 502（正文固定为 `Bad Gateway`，不透传上游状态码或错误正文，日志只记录原因类别且不含 token 或带凭据的 URL），超时为 504，浏览器已断开时终止上游请求且不再写响应。上游返回 429、401、403、404、5xx 对浏览器都是 502。

**响应**：成功返回 `image/png`，并只保留 Mapbox 的 `Cache-Control`、`Expires`、`Last-Modified` 与按样式限定范围的 `ETag`（上游没给缓存头时用 `Cache-Control: no-cache`）；不透传 `Set-Cookie`、CORS 或其他上游头。没有服务端瓦片缓存、持久瓦片库或预取，也不延长 Mapbox 给出的新鲜期。

**缓存与样式切换**（2026-10 按 [Static Tiles API 文档](https://docs.mapbox.com/api/maps/static-tiles/) 核对：该接口返回 `Cache-Control: max-age=43200, s-maxage=43200`，卫星源 `s-maxage=604800`，样式自带的缓存头会覆盖默认值；样式改动最长约 12 小时才会在 Mapbox 侧生效）：

- **条件请求**：浏览器带 `If-None-Match` 时，只有本样式签发的 ETag 会去掉范围标记后下传给 Mapbox（最多 8 个，头部超过 2 KiB、格式错误或为 `*` 时不下传，按无条件请求返回完整图片）；没有 `If-None-Match` 时才下传合法 HTTP 日期的 `If-Modified-Since`。Mapbox 返回 304 时，tripmap 返回无正文的 304，带与 200 相同口径的 `Cache-Control`、`Expires`、`Last-Modified`、`ETag`；Mapbox 的 304 缺少 ETag 且浏览器只给了一个本样式 ETag 时沿用该值。Mapbox 在没有下传验证器时返回 304 视为无效响应（502）。条件请求同样先过方法、路径、坐标、查询和限流校验，校验失败不会访问 Mapbox。
- **缓存身份**：返回给浏览器的 ETag 形如 `"<指纹>-<Mapbox 的 ETag>"`，指纹是 `username`、`style_id`、`style_version` 的 SHA-256 前 5 字节（十六进制），不含 token。换账号、样式或版本后，旧样式的 ETag 不会被下传，也不会得到 304。缓存不按用户区分，不保存或转发用户凭据；响应不带 `Vary`。
- **样式切换流程**：同时修改 tripmap 的 `style_id`（或 `username`）与 `style_version`，并用相同的 `VITE_OSM_TILE_VERSION` 重新构建前端；新页面的瓦片地址随之改变，浏览器不会复用旧样式的新鲜缓存。`style_version` 只是版本标签，不能选择样式、账号或上游。token 轮换仍只改 tripmap 配置，不涉及版本或前端。
- **兼容旧前端**：配置了 `style_version` 后，没有 `?v=` 的旧地址仍可用，但响应固定为 `Cache-Control: no-cache`（不带 `Expires`），浏览器每次用 ETag 重新验证，切换样式时不会被旧缓存遮住；值不匹配的 `?v=` 返回 400。未配置 `style_version` 时行为与以前相同，不接受 `?v=`。
- **限制**：未配置 `style_version` 时切换 `style_id`/`username`，浏览器地址不变，已缓存的旧样式瓦片仍会在 Mapbox 给出的新鲜期内（Static Tiles 默认最长 12 小时）被直接复用，之后才会因 ETag 范围变化得到完整 200，因此切换样式前应先配置版本；只有 `If-Modified-Since` 而没有 ETag 的客户端无法发现同一地址上的样式切换，应使用版本化地址；无效输入、关闭的代理、限流和上游错误一律 `no-store`，不会带验证器，也不会以图片成功状态返回。

**验证**：`internal/tripmap/app/tiles_routes_test.go` 通过真实 tripmap 路由和本地模拟 Mapbox（替换 HTTP 客户端的网络）覆盖成功、关闭、无效输入、限流、超时、过大和无效响应、重定向、取消、凭据隔离与日志脱敏，以及验证器下传、304、内容变化后 200、跨样式隔离、版本化与旧地址、条件请求不绕过校验和错误 `no-store`；`internal/tripmap/config/config_test.go` 覆盖配置校验及 token 不出现在错误和打印里；BFF 转发（含验证器与 304）见 `internal/bff/app/tiles_test.go`。自动化测试不使用真实 token，也不产生 Mapbox 请求。使用真实 token 的验收在独立环境完成。

## 数据库模型

| 表 | 关键字段与约束 |
| --- | --- |
| `users` | BFF 身份映射 ID、`schema_version`（足迹结构，默认 1，F5 升级后为 2）、可空且可重复的登录名、展示名/头像缓存、`friend_code`（F7 好友邀请码）、`friend_show_cities/dates/notes`（F7 对好友公开范围）、足迹 `revision`、创建/更新时间；不保存认证凭据 |
| `auth_identities`（遗留） | 旧的外部身份 `(issuer, sub)` 映射；不再被运行时读写，由 `retire_logto_identities.sql` 手动清理（范围见 [Logto 退役](usersrv/retirement.md)） |
| `auth_browser_sessions` | BFF 浏览器会话：令牌摘要、用户 UUID、`auth_version`、`authenticated_at`（真实的密码验证时间）、创建/过期/最近使用时间与撤销标记 |
| `bff_account_deletions` | 注销工作流（按开始注销的会话令牌摘要，一个用户一行；恢复凭据是按代次命名的 `kongken_del_*` Cookie）：阶段 `begin/cleanup/finish/local/done`、固定的产品清单与已完成产品、次数/最后错误/下次重试时间、租约、回执过期时间 |
| `city_visits` | 所属用户、区域 ID/名称、所属省份、颜色、日期字符串、备注；`user_id + region_code` 唯一。F5 起日期与备注列是版本 1 的冻结副本，不再更新 |
| `city_trips` | F5：所属用户、所属城市行（外键，级联删除）、旅行 ID（`user_id + trip_id` 唯一）、区域 ID、日期字符串、备注、创建/更新时间 |
| `province_marks` | 所属用户、省份 ID、颜色；`user_id + province_code` 唯一 |
| `media_objects` | 所属用户、唯一 object key、内容类型、非负字节大小、pending/ready/deleting 状态、区域 ID、可空软引用 `trip_id` 等 F4 字段 |
| `shares` | F6：所属用户（`user_id` 唯一，级联删除）、可空唯一 `token`（43 位 base64url，明文存储）、`visibility`（private / link / public，默认 private）、`show_cities/dates/notes/photos`、选中照片 ID（JSON）、`version`、`published_revision`、`published_at`、gzip 的发布快照 `payload`（公开内容 + 服务端独有的句柄映射）；撤销后令牌与载荷为空，保留设置草稿 |
| `friendships` | F7：规范化排序的 `user_low_id` 与 `user_high_id`（外键级联删除，`(user_low_id, user_high_id)` 唯一）、发起方 `requester_id`、`status`（`pending` / `accepted`）、创建/更新时间 |
| `shared_trips` | F7：创建者 `owner_id`（外键级联删除）、`trip_id`（`(owner_id, trip_id)` 唯一）、`region_code`、创建/更新时间 |
| `trip_members` | F7：所属共同旅行 `shared_trip_id`（外键级联删除）、成员 `user_id`（外键级联删除，`(shared_trip_id, user_id)` 唯一）、`role`（`owner` / `editor` / `viewer`）、`status`（`invited` / `active`）、加入时间与创建/更新时间 |
| `notification_profiles` | F12：所属用户（唯一，级联删除）、时区、发送小时、`show_places`、已验证邮箱与验证时间、待验证邮箱、验证码哈希/过期时间/尝试次数 |
| `notification_settings` | F12：所属用户、`kind`（memory / annual_report）、`channel`（email / push）、`enabled`；`(user_id, kind, channel)` 唯一，缺失行视为关闭 |
| `push_subscriptions` | F12：所属用户（可转移）、`endpoint_hash`（唯一）、端点、`p256dh`、`auth`（敏感，不入日志）、失败次数 |
| `notification_deliveries` | F12：所属用户、`kind`、`channel`、`period`、`status`（pending / sent / failed / skipped）、尝试次数；`(user_id, kind, channel, period)` 唯一，`created_at` 索引，30 天后清理 |
| `snapshots` | 所属用户、`reason`（manual / scheduled / before_migration / before_restore）、快照时的 `revision`、城市、旅行（`trip_count`）与省份标记数量、`schema_version`（旧行为 1）、gzip 压缩的 `SnapshotData` 载荷、创建时间；所有字段不可修改；`user_id + created_at`、`user_id + revision` 索引；用户删除时级联 |

城市足迹与省份独立标记分表。删除城市不影响省份独立标记；用户归属为必填外键，删除用户时数据库级联删除这些元数据。tripmap 的云端数据删除服务只删除业务元数据（包括媒体行），不接触对象；文件与对象由 filesrv 的账号清理处理（同事务删除文件行并把对象 key 入清理队列），任一产品清理失败时注销工作流保持“删除中”以便重试。

时间戳默认 UTC。旅行日期仍是 `YYYY-MM-DD` 字符串，允许空值，不做时区转换。Ent 验证日期是否为有效日历日期（年份 `0000` 与前端一致地接受，`packages/fixtures/trip-dates.json` 同时驱动前端测试和 `TestTripDatesMatchTheSharedFrontendFixtures`），并限制颜色为前端五种色值、备注按与前端一致的 UTF-16 长度限制为最多 1000。区域有效性、名称与归属由 `FootprintService` 在写入前校验。

一用户一城市一条城市足迹，城市下有任意多次旅行（F5）。现有浏览器备份格式为 `version: 2`（可导入版本 1），本地数据迁移由前端以批量同步完成；服务端只有账号从版本 1 到版本 2 的原位升级，见下文。

## 版本化数据库迁移

`migrations/tripmap/` 保存按时间戳排序的、只增不删的 PostgreSQL SQL 文件和 `atlas.sum` 校验和（Atlas 目录格式）。当前有下列文件：

| 文件 | 内容 |
| --- | --- |
| `20261014011442_baseline.sql` | F5 之前（`main`）的完整结构，用于全新数据库；已有数据库不执行 |
| `20261014011446_f5_multiple_trips.sql` | F5 的纯新增变更：`media_objects.trip_id`（默认空串）及索引、`snapshots.schema_version`（默认 1）与 `trip_count`（默认 0）、`users.schema_version`（默认 1）、新表 `city_trips`（外键级联、`(user_id, trip_id)` 唯一索引）。不删除、不改写任何已有列或行 |
| `20261014022913_f6_shares.sql` | F6 的纯新增变更：新表 `shares`（`token` 唯一索引、`user_id` 唯一索引、外键级联删除） |
| `20261014050044_f7_collaboration.sql` | F7 的纯新增变更：`users` 新增 `friend_code`（唯一索引）与 `friend_show_cities/dates/notes`（带默认值），新增 `friendships`、`shared_trips`、`trip_members` 三张表及唯一索引与外键级联删除 |
| `20261014140617_f11_itineraries.sql` | F11 的纯新增变更：新表 `itineraries`（`(user_id, itinerary_id)` 唯一索引、`users` 外键级联删除，站点为 JSON 列）；不改动既有表 |
| `20261014165138_f12_notifications.sql` | F12 的纯新增变更：新表 `notification_profiles`、`notification_settings`、`push_subscriptions`、`notification_deliveries`（唯一索引与 `users` 外键级联删除）；不改动既有表 |
| `20261017180000_retire_tripmap_sessions.sql` | 删除 tripmap 侧旧 `auth_sessions` / `account_deletion_receipts`；认证遗留列由手动 SQL 清理 |
| `20261026175706_world_documents.sql` | W5 的纯新增变更：新表 `world_documents`（`user_id` 唯一、`users` 外键级联删除）与 `world_receipts`（`(user_id, request_id)`、`(user_id, seq)` 唯一索引、`users` 外键级联删除）；不改动既有表 |

BFF 的 `20261024161800_usersrv_sessions.sql` 给会话和管理令牌增加 `auth_version`、去掉对旧身份映射的外键，并新建 `bff_account_deletions`；不导入旧测试账号，旧 BFF Cookie 会话在第一次使用时被撤销。旧 BFF 表 `auth_identities`、`account_deletion_receipts`（以及更早的 `auth_users` / `auth_sessions`）与 tripmap 用户表中的认证遗留列不会被版本化迁移自动删除。升级与各脚本的目标库、执行顺序见 [部署说明](deployment.md#自建用户系统的数据迁移)，退役对象与范围见 [Logto 退役与手动清理](usersrv/retirement.md)。脚本不会由服务启动自动执行。

**生成。** 修改 `internal/tripmap/ent/schema/` 并运行 `make ent` 后，用 `make migration NAME=<变更名> DEV_DSN='postgres://…'` 生成下一个文件（`cmd/migrate-gen`）：它在 `DEV_DSN` 指向的服务器上临时创建一个随机命名的空数据库，重放现有 `migrations/tripmap/` 得到“当前结构”，与 Ent schema 比较后写出差异和新的 `atlas.sum`，然后删除该数据库；因此所用账号需要 `CREATEDB`，不会碰服务器上的其他库。生成器只写新增和修改类语句（不写 `DROP COLUMN` / `DROP INDEX`，也不生成会丢数据的回滚脚本）。迁移文件只通过生成器更新，手改会使 `atlas.sum` 校验失败。

**升级顺序（已有生产数据库，由 `auto_migrate` 建表）。**

1. 备份数据库（F5 对账号的升级是单向的，回退旧后端需要这份备份）。
2. 把后端配置改为 `auto_migrate: false`。
3. （仅 Tripmap 单独部署且不运行 Timeline 的历史说明；与 Timeline 同库的部署一律使用 `cmd/migrate-shared`，见上文“Timeline 与 Tripmap 共享迁移”。）对数据库依次执行 baseline 之后的文件，每个文件一个事务：`psql "$DSN" -v ON_ERROR_STOP=1 -1 -f migrations/tripmap/20261014011446_f5_multiple_trips.sql`，再依次执行 `20261014022913_f6_shares.sql`、`20261014050044_f7_collaboration.sql`、`20261014140617_f11_itineraries.sql`、`20261014165138_f12_notifications.sql` 和 `20261026175706_world_documents.sql`（已升级到前一版的数据库只执行尚未应用的文件）。已有数据库的结构等同于 baseline，所以 baseline 本身不执行；若使用带版本记录的迁移工具，把 baseline 版本标记为已执行。语句不带 `IF NOT EXISTS`：重复执行会报错并回滚，不会静默重复。
4. 部署新后端；已有账号在第一次被新前端写入时才升级到结构 2（见上文），旧行保持原样。
5. 全新数据库：按文件名顺序执行全部文件（含 baseline）。

**验证。** `internal/tripmap/integration/migrations_test.go`（随 `make test-integration` 和 CI 的 `go test ./...` 运行，需要 `TRIPMAP_TEST_POSTGRES_DSN`）在随机 schema 里先应用 baseline 并插入旧用户、城市足迹、快照和媒体行，再按上面的方式应用后续文件：检查旧行数据不变且新列取默认值、`city_trips` 为空，并要求迁移后的库与 `Schema.Create` 建出的库对 Ent 报告的待执行差异完全一致（Ent 对两条部分唯一索引的谓词文本有恒定的重建提示，两边同样出现，因此按“完全相同”比较）；另一个测试校验 `atlas.sum` 与文件一致。CI 与实际 PostgreSQL 一起运行这些测试。

**限制。** 迁移流水线只覆盖 PostgreSQL 结构；部署时仍需人工执行并记录已执行的版本（没有内置的迁移执行器或版本表）；回滚依赖数据库备份。

## metro 服务（地铁足迹）

目录探索字段由 `migrations/metro/20261027001759_catalog_discovery.sql` 新增：城市 `region`、线路 `vehicle_type` 和 `station_names`。先应用迁移，再部署 metro/BFF，最后部署 metro-web 与控制台；同时在 `navigation.apps.metro.paths` 增加精确路径 `/topics`（`/topics/*` 不包含总览页）。新增字段默认未分类/空列表，迁移保留已有城市、线路与乘坐年份；填充数据后可在公开站按区域/编组筛选及按站名搜索。管理员 CRUD、JSON 导入导出、MCP、目录审计和两层目录契约均包含字段，限制见 [地铁目录规则](metro/features.md#目录数据规则)。

城市地图中心点由 `migrations/metro/20261231063551_city_position.sql` 新增两个可空列，已有城市保持为空（城市页没有地理底图）。同样先应用迁移，再部署 metro/BFF，最后部署控制台与 metro-web；地理底图还需要 metro-web 构建时设置 `VITE_METRO_MAP_STYLE_URL`（再叠加线网则另加 `VITE_METRO_GEOJSON_BASE_URL`），见 [城市地图](metro/features.md#城市地图可选)。旧控制台保存城市时不会带上这两个字段，会把它们清空，因此填写坐标前先更新控制台。
规格与决策见 [metro 规格](metro/spec.md)。已实现：共用的角色层、服务骨架与目录读取、管理接口、骑行者资料与乘坐记录、账号清理（P0–P3，本节）；管理令牌与 MCP 端点在 BFF（P4，见 [BFF](bff.md)）；前端 `apps/metro`（P5–P6，见 [功能描述](metro/features.md)）；镜像与部署清单（P7，见 [Docker 镜像](docker-images.md)）。metro 服务本身不感知 MCP 和令牌，它只看到内部凭证里的角色与 `x-bff-channel`、`x-bff-token-id`。

**接口**（内部 gRPC，经 BFF 暴露，见 [BFF](bff.md)）：

| 服务 | 方法 | 访问 |
| --- | --- | --- |
| `metro.v1.SystemService` | `GetStatus` | 匿名（BFF 就绪探测） |
| `metro.v1.CatalogService` | `ListCities`（`known_version` → `not_modified`；按运营线路总里程降序，同里程按线路数降序、再按 `slug` 升序）、`GetCity`、`ListLines`（默认只返回 `operating`）、`ListRollingStockTopics`、`GetRollingStockTopic` | 匿名 |
| `metro.v1.AdminService` | 城市、车型、线路、车型专题各 `Create`/`Update`/`Delete`，`ListAdminCities`/`ListAdminRollingStocks`/`ListAdminLines`/`ListAdminRollingStockTopics`，`ImportCatalog`、`ExportCatalog`、`ListAuditLogs` | `required_role = "metro-admin"`，metro 自己再检查凭证里的角色 |
| `metro.v1.RiderService` | `GetPublicProfile`；`GetMyProfile`、`UpdateMyProfile`、`ListMyLines`、`MarkLine`、`MarkLines`、`UnmarkLine` | 前者匿名，其余登录；用户只取自凭证 |
| `metro.v1.AccountCleanupService` | `CleanupUserData` | 登录（凭证里的用户，`user_id` 若填必须一致） |

**目录规则**（`internal/metro/application`）：

- 目录写入在一个事务里完成变更、审计行和 `catalog_state.version + 1`；`Update`/`Delete` 必须带 `expected_revision`，不一致返回 `FAILED_PRECONDITION` 和 `RevisionConflictDetail`（当前 revision）；`Update` 提交的值与已存值相同时什么都不改（revision、version、审计都不动）。并发更新用行锁（`SELECT … FOR UPDATE`）串行化，同一 revision 只有一个成功。
- 校验集中在 `catalogdoc.go`：导入、管理 RPC 与审计快照共用同一套记录类型。字段错误返回 `INVALID_ARGUMENT` 加 `ValidationDetail`（字段路径，导入里形如 `lines[3].color`）；唯一键冲突返回 `ALREADY_EXISTS`。`status` 未指定按 `operating`；车型专题至少要有 `rolling_stock_codes` 或 `cars` 之一；`length_km` 等数值最多两位小数；日期只接受 `YYYY-MM-DD`；链接只接受 https。
- 引用完整性：被线路引用的城市、车型不能删除；有乘坐记录的线路不能删除（`LineGuard`，应改为 `retired`）。`Line.code` 创建后不可改；线路可改城市。违反时返回 `FAILED_PRECONDITION` 加 `ReferencedDetail`（各引用数量）。数据库外键同为 `RESTRICT`。
- 导入（`metro-catalog/1`）：按自然键 upsert，全有或全无，不删除；先做记录级校验，再检查引用能否在文件或库内解析；`dry_run` 返回新增/更新/无变化数量和逐条错误，不写入、不加版本、不写审计；真实导入有错误时整体拒绝；没有任何变化的导入不加版本、不写审计、不增加 revision；每条实际变化的记录写一行审计。单次最多 2000 条记录、1 MiB。非 dry-run 先锁 `catalog_state` 再规划。`ExportCatalog` 输出同一格式且顺序稳定，导出再导入全部“无变化”。
- 审计（`admin_audit_logs`）：执行者、渠道（`web`/`mcp`，来自 BFF 下传的 `x-bff-channel`）、令牌 ID、请求 ID、`action`（如 `line.update`）、实体与 JSON 快照；只增不改，没有自动清理。账号删除不清除审计里的 `actor_user_id`。
- 骑行者：资料行在第一次 `UpdateMyProfile` 时创建（读取不创建）；`handle` 小写化后须匹配 `^[a-z0-9_]{3,32}$` 且不在保留字表，冲突返回 `ALREADY_EXISTS`；公开前必须有 `handle`（数据库约束同样要求）；社交账号按平台校验用户名，或接受指向该平台域名的 https 链接；`GetPublicProfile` 对不存在、未公开、格式不对的 handle 返回同样的 `NOT_FOUND`。`MarkLine` 对同一用户同一线路 upsert（重复调用只改年份，不带年份即清空），只有 `operating`/`suspended` 线路能新标记，其余返回 `FAILED_PRECONDITION`（已有记录可保留、改年份、取消）；`MarkLines` 用同一条状态规则；`UnmarkLine` 对没标记过的线路也成功；线路不存在返回 `NOT_FOUND`；年份须在 1900 到当年之间。统计（城市数、线路数、总里程）在查询时计算。 `MarkLines` 在一个事务里新增最多 100 条记录，已有记录（包括并发写入的）用 `ON CONFLICT` 保持原样，按线路 ID 排序写入以避免同一用户的两个批次互相死锁；它没有数据库变更，升级顺序是 metro、BFF、metro-web，旧 BFF 不认识这个方法，所以前端最后发布。

**配置**：`config.metro.example.yaml` 复制为被忽略的 `config.metro.yaml`：`db_store`（metro 独占的 PostgreSQL 库，例如 `createdb metro`）、可选 `redis_store`、`auto_migrate`（本地建表；生产关闭并执行 `migrations/metro/`）、`grpc.*`（与 tripmap 相同的 tls/h2c 规则）、`internal_auth`（`audience: metro`，只放 BFF 公钥）。HTTP 端口只有 `/ping` 与 `/readyz`，内网使用。`make dev-metro` 以 18084（HTTP）与 18085（gRPC）启动。

**数据库模型**（`internal/metro/ent/schema`，业务规则同时写成数据库 `CHECK`，手工改库也写不进非法行）：

| 表 | 关键字段与约束 |
| --- | --- |
| `cities` | `slug`（唯一，≤32，小写字母数字连字符）、`name`、`header_images`（JSON，≤8）、`map_svg_url`、`sort_order`（控制台列表排序）、`latitude_deg` / `longitude_deg`（城市地图中心点，可空，同时有或同时无，CHECK 约束范围）、`revision`、时间戳 |
| `rolling_stocks` | `code`（唯一，≤32）、可空的 `length_m`/`width_m`（`numeric(6,2)`，>0）和 `capacity`、`revision` |
| `lines` | `code`（唯一，不可改，`^[a-z0-9][a-z0-9-]{1,31}$`）、`city_id`（外键 `RESTRICT`）、`name`、`number`（0 未编号）、`status`（planned / under_construction / operating / suspended / retired）、可空 `rolling_stock_id`（外键 `RESTRICT`）、`cars`、`cars_addition`、`stations`、`length_km`（`numeric(8,2)`）、`color`（`#RRGGBB`）、可空日期 `commenced_on`/`extended_on`、`is_loop`、`revision` |
| `rolling_stock_topics` | `slug`（唯一）、`name`、`rolling_stock_codes`、`cars`（JSON 列表）、`revision` |
| `catalog_state` | 单行（`id = 1`），`version` 单调递增；其行锁让并发管理写入排队 |
| `admin_audit_logs` | 见上，索引 `created_at`、`(entity_type, entity_id, created_at)`、`(actor_user_id, created_at)` |
| `rider_profiles` | 主键 `user_id`（BFF 用户 ID）、可空唯一 `handle`、`display_name`、`subtitle`、`bio`（≤500）、`location`、`header_images`、五个社交字段、`is_public`（默认 false，公开须有 handle） |
| `rider_lines` | `(user_id, line_id)` 唯一，`line_id` 外键 `RESTRICT`，可空 `ridden_year`（≥1900） |

**迁移**：`migrations/metro/`（`baseline`、`admin_audit`、`rider`）由 `make metro-migration NAME=<变更名> DEV_DSN='postgres://…'` 生成，规则同 tripmap（先 `make ent-metro`）；全新库按文件名顺序全部执行。

**健康与验证**：`/readyz` 报告 `postgres`（配置了 Redis 时再加 `redis`）；BFF 的 `/readyz` 增加 `metro` 与 `metro_grpc`。`internal/metro/application` 的测试直接调用服务实现，使用隔离的 PostgreSQL schema（需要 `TRIPMAP_TEST_POSTGRES_DSN`，未设置则跳过）；`internal/platform/moduleboundary` 保证 `internal/metro`、`internal/bff/metro` 与 tripmap 互不 import。

## usersrv 服务（账号核心，P1）

规格见 [usersrv 规格](usersrv/spec.md)（阶段状态也登记在那里）。**当前实现 P1（账号核心）、P2（邮件模块，见[下一节](#usersrv-邮件模块p2)）、P3（账号流程，见[其后](#usersrv-账号流程p3)）、P4（BFF 与产品鉴权，见 [BFF](bff.md#账号会话与注销p4)）、P5（两个前端）与 P6（镜像、发布与 Logto 退役）。** BFF 登记 usersrv 为必需上游并经内部 gRPC 调用它；运行时没有 Logto。镜像为 `ghcr.io/kongken/mono-usersrv`（`deploy/usersrv/Dockerfile`，含 `/usersrv` 与运维命令 `/usersrv-admin`），部署步骤见 [部署与发布](deployment.md#usersrv-的部署)，旧数据的手动清理见 [Logto 退役与手动清理](usersrv/retirement.md)。正式环境开放前仍须完成：真实邮件厂商的手动冒烟（[说明](usersrv/mail-smoke-test.md)，本仓库没有对任何真实厂商实测）与按需的手动退役步骤。

**运行**：`config.usersrv.example.yaml` 复制为被忽略的 `config.usersrv.yaml`，准备 usersrv 独占的 PostgreSQL 库（例如 `createdb usersrv`）和 Redis（必需；限流计数在 Redis，不可用时拒绝而不是放行）；Redis key 都以 `key_prefix`（默认 `usersrv:`）开头。`make dev-usersrv` 以 HTTP 18086（`/ping`、`/readyz`，内网）与 gRPC 18087 启动。`/readyz` 报告 `postgres`、`redis` 与 `worker`（后台清理的本地状态）。gRPC 默认 TLS，本机可显式 `transport: h2c`（密码走这条链路，跨主机必须用 TLS）；只接受 `internal_auth.trusted_keys` 里 BFF 公钥签发、`aud=usersrv`、绑定方法且 60 秒内的凭证，所有方法（包括匿名标注的）都要求有效凭证，本人方法只取凭证里的 `sub`。生产关闭 `auto_migrate`，执行 `migrations/usersrv/`；新迁移用 `make usersrv-migration NAME=… DEV_DSN=…`（先 `make ent-usersrv`），规则同 tripmap。

**接口**（`usersrv.v1`，仅内部 gRPC）：

| 服务 | 方法 |
| --- | --- |
| `SystemService` | `GetStatus` |
| `AccountService`（匿名，仍需 BFF 凭证；P3） | `RequestRegistration`、`CompleteRegistration`、`AuthenticateWithEmail`、`RequestPasswordReset`、`ResetPassword`，见[账号流程](#usersrv-账号流程p3) |
| `AccountService`（本人，取凭证里的 `sub`） | `GetAuthState`（每请求复核用：状态、`auth_version`、角色、昵称与头像，不含邮箱）、`GetMyAccount`（另含登录邮箱）、`VerifyPassword`（重新认证）、`ChangePassword`、`UpdateMyProfile`、`BeginDeletion`、`FinishDeletion` |

错误用 `google.rpc.ErrorInfo`（domain `usersrv.v1`，reason 为 `INVALID_CREDENTIALS`、`ACCOUNT_NOT_ACTIVE`、`VERSION_CONFLICT`、`RATE_LIMITED`、`INVALID_ARGUMENT`、`DELETION_MISMATCH`、`TOKEN_INVALID`、`REGISTRATION_CLOSED`）；错误密码与内部凭证错误因此不会混淆。日志与审计不含邮箱、密码、令牌。

**第三方账号基础（KON-38，S2）**：已加入外部身份 schema、可空密码的兼容读写、配置校验及 `usersrv.v1` 基础消息；S2 不包含 adapter 或完整流程；Google/GitHub adapter 的后续实现见下方 KON-39/KON-40 说明，KON-41 的内部挑战/事务实现见下文，浏览器入口仍待实现，当前公网不能第三方登录或创建无密码账号。`AuthenticateWithEmail`、`GetAuthState`、`GetMyAccount` 的内部响应新增 `has_password`，只依赖哈希是否非 NULL；BFF 的内部 usersrv adapter 接收该字段，浏览器页面尚未使用它。NULL 哈希的邮箱登录、重新认证和改密均验证 dummy 哈希后中性拒绝，不能把空密码作为首次设密凭据；现有邮件 reset 能写入首次密码，递增版本并保留绑定。首次设密通知和新的操作确认已在下方 S3c 中实现。

`auth.external.enabled` 与 `auth.external.providers.{google,github}.enabled` 独立且均默认 false；现有 `auth.registration_enabled` 仍默认 true，provider 门禁不读取注册开关。启用的 provider 要求非空 `client_id`、恰一项 `client_secret`/`client_secret_file`、正整数 `config_version` 和精确的 `/api/identity/callback/{provider}` URL；禁止凭据、query、fragment、编码路径和非 HTTPS（只有显式 `allow_loopback_http` 可接受本机 HTTP）。回调 origin 必须由运维与 BFF 注册地址核对；此阶段尚无 BFF callback 配置或路由，usersrv 不跨服务读取 BFF 配置。issuer/endpoint 不可配置，Google 固定 `https://accounts.google.com`，GitHub 固定 `https://github.com`；未知 provider 启动失败。外部全局开启还要求 `proof_key_id` 引用 `mail.encryption.keys` 中已加载的 key，后续挑战必须使用独立用途的 associated data；`require_verified_email` 默认 true 且不可关闭。未启用 provider 不读取其 Secret 文件，校验错误、fmt/slog 和 JSON 格式化不输出 client secret；readiness 不访问真实 provider。配置示例保留关闭状态，配置校验通过不表示流程已实现。

外部认证固定错误 reason/code 已定义在 `proto/usersrv/v1/external.proto` 与 usersrv 错误映射中；`PROVIDER_REJECTED` 在 BFF 映射为中性认证失败，未带受信 usersrv reason 的 `UNAUTHENTICATED` 仍视为内部凭据错误。完整行为矩阵和后续事务要求见 [ADR 0001 §6](adr/0001-third-party-auth-contract.md#6-配置与发布边界)。

**Google OIDC adapter（KON-39，S3a）**：`internal/usersrv/externalprovider` 实现 ADR 的 `ExternalProvider`，提供 `Name`、`AuthorizationURL`、`ExchangeCode`、`ValidateConfiguration`；usersrv Bootstrap 从已校验配置装配到 `Resources.ExternalProviders`。注册开关不参与 provider 装配，外部全局/Google 开关共同决定是否启用；配置是启动时的不可变快照，替换配置需重建 adapter，后续挑战层仍须在提交时复核当前代次/开关。构造、启动和 readiness 不访问厂商；此阶段没有外部认证 RPC、账号事务或浏览器 callback，Google adapter 尚不能单独提供登录。

- 固定 discovery、授权、token 和 JWKS 地址，discovery 必须与所有固定端点及 RS256 一致；配置/请求不能传入 issuer 或 endpoint。授权只请求 `openid email profile`，带原流程 state、nonce、S256 challenge、固定 callback，不申请 offline access。code 交换只发送一次 POST，传固定 client/callback、原 verifier；先校验 verifier 形态及其 S256 与原 challenge 一致、provider 和 `config_version` 匹配，仍由 Google 校验 code 与原授权的绑定。不使用 tokeninfo/userinfo，不保存 refresh/access/ID token 或原始 claims。
- 使用已有的 `golang-jwt/jwt/v5` 验签，只接受 RS256/RSA、有效 kid 和签名用途的 2048–8192 位公钥；拒绝 JOSE 远端 key URL、内嵌 key、未知 critical header。验证 `exp`（必需且未过期）、`iat`（必需、为正、早于 exp，最多允许 30 秒未来时钟偏差）、可选 nbf、稳定 sub、原流程 nonce；只信任配置的单个 Web client audience，拒绝未登记的附加 audience，azp 若出现必须等于该 client。两种官方 Google issuer 写法归一为固定规范 issuer。出现 at_hash 时还校验临时 access token 的 SHA-256 摘要。
- 只有有效签名下 `email_verified=true` 的规范邮箱可成为候选；缺失、未验证、格式无效或 noreply 占位域名统一 `PROVIDER_REJECTED`，不产生用户或注册邮件挑战。已验证 Gmail 是 `google_authoritative`；Workspace 还要求签名 hd 与规范邮箱域匹配，不能用后缀或授权请求的 hd 提示替代。其他已验证邮箱（含 hd 不匹配）是 `provider_verified`，后续注册必须走 OzID 邮件验证。外部 sub 决定身份，邮箱/昵称/头像变化不改身份键；非法资料采用本地默认昵称/空头像，不抓取远程头像。
- 整个调用最长 10 秒（调用方更早取消则更早结束），每响应最多 64 KiB、ID token 最多 32 KiB、JWKS 最多 32 个 key；TLS 校验开启，所有 HTTP 重定向均拒绝。discovery/JWKS 按 Cache-Control/Age 缓存（缺省 5 分钟，上限 6 小时，no-cache/no-store 不复用）；过期缓存遇故障不作为认证依据。未知 kid/签名轮换可触发刷新，强制刷新最多每 30 秒一次；并发 GET 合并，等待可取消，无后台刷新。code POST 从不自动重试；429/5xx/网络/超时，以及请求取消后才送达的无法解析或非 200 响应为 `UNAVAILABLE`，其他不可用证明为中性 `PROVIDER_REJECTED`，错误不含厂商原文或秘密。

返回值只有 provider、规范 issuer/sub、候选邮箱/信任等级、规范资料和 token 签发时间，后者不能刷新 OzID 密码认证时间。fmt/slog 对配置、请求、claims 和结果均脱敏；结果不是 user UUID、登录 Cookie 或绑定授权。adapter 没有数据库/会话依赖，也不拥有已消费 nonce 的进程内列表；本地假服务证明 provider code 重放被拒及 nonce 必须匹配，跨实例/浏览器重放保护仍依赖 KON-41/KON-42 的持久挑战和 BFF state 单次消费，尚未实现。

本地 contract tests 经同一 provider interface 调用真实 HTTP/JWT 实现，注入 transport 仅把固定官方地址导到本地 TLS 假 discovery/token/JWKS；覆盖服务端 PKCE/单次 code、错误签名/claims/nonce/算法、邮箱矩阵、key 轮换/过期/并发/刷新限额、异常/超长响应、取消和日志脱敏，不访问真实 Google。协议依据：[Google OIDC](https://developers.google.com/identity/openid-connect/openid-connect)、[Google 邮箱权威性与服务端校验](https://developers.google.com/identity/sign-in/web/backend-auth)；引用与本地假服务测试均不代表真实厂商冒烟已完成。两 provider 继续默认关闭，未部署。

**GitHub OAuth adapter（KON-40，S3b）**：实现同一个 `ExternalProvider`，Bootstrap 离线装配，独立受外部全局/GitHub 开关控制，注册关闭不禁用 adapter。没有新增 RPC、账号写入或浏览器入口，所有外部开关仍默认关闭。

- 固定 `github.com` 授权/token 与 `api.github.com` 本人/邮箱端点，不能由配置、客户端 profile、API 返回的 URL 或 Link 替换。授权只请求 `user:email`，带原 state、S256 challenge 和固定 callback。交换时先检查 provider、配置代次、原 challenge/verifier，再以配置的 client ID/secret 和固定 callback 发出一次 POST；只接受该交换返回的 bearer，返回 scope 必须恰为 `user:email`，避免接受历史授权累积的额外权限。不请求 offline access，不保存/刷新 access 或 refresh token。OAuth 没有 OIDC nonce；state 比较和单次消费由后续 BFF 持久挑战承担。
- 每次交换均用同一临时 bearer 读取 `/user`，固定 REST 版本 `2026-03-10`；只接受 `type=User` 的正数 uint64 JSON ID，直接转为规范十进制 subject，拒绝浮点/指数/字符串/零/溢出，包含大于 2^53 的 ID 不丢位。issuer 固定 `https://github.com`。不以 login、昵称、邮箱或 avatar/profile URL 作为身份键；昵称/头像沿用本地规范化及默认值，服务端不抓头像。
- 只从 `/user/emails` 选择唯一的 `primary && verified` 规范可投递地址，不信任 `/user.email`，不回传完整列表。每页 100 条、最多 5 页，逐页构造固定端点；不跟随 Link。缺失、未验证、noreply 域或 `noreply/no-reply` 本地名、非法地址、重复主邮箱、超过分页上限统一 `PROVIDER_REJECTED`，无部分身份结果。按 ADR §1.3/A02 转现有邮箱注册或已有账号登录后主动绑定，不实现原票已被收紧的补填分支；真实投递能力仍由 OzID 邮件确认验证。有效候选一律 `provider_verified`，即使是 Gmail 也不能免 OzID 验证；注册确认、编辑邮箱后撤销旧证明和邮件挑战留给 KON-41/KON-42。
- 总调用共用 10 秒截止时间（包含 token、本人、各页邮箱），每响应最多 64 KiB，TLS 校验开启、所有重定向拒绝、无自动重试。429/5xx/网络/超时、带剩余额度 0 或 Retry-After 的 403，以及请求取消后才送达的无法解析或非 200 响应，映射 `UNAVAILABLE`；其他 API/证明错误中性拒绝，不透出厂商原文。结果只含最小身份事实，认证时间是本次证明校验时间，不能刷新 OzID 密码认证时间；配置、请求、adapter、身份的 fmt/slog 均脱敏。

本地 TLS 假 OAuth/user/email contract tests 验证 client/callback、PKCE、单次 code、错误/跨 provider code、完整邮箱矩阵、数字 ID 精度及稳定性、受限分页、重定向/响应体/JSON/权限/限流/故障、各阶段取消、共享截止时间和日志脱敏；Google 原有测试及独立开关装配也参与回归。协议依据：[GitHub OAuth 授权码与 PKCE](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/authorizing-oauth-apps)、[本人 API](https://docs.github.com/en/rest/users/users#get-the-authenticated-user)、[邮箱 API](https://docs.github.com/en/rest/users/emails#list-email-addresses-for-the-authenticated-user)、[REST 版本](https://docs.github.com/en/rest/about-the-rest-api/api-versions)。自动化不访问真实 GitHub；这不是持久挑战/账号事务/浏览器端到端或真实厂商冒烟证据。

**usersrv 安全核心（KON-41，S3c）**：`account` 实现持久挑战、邮件交接、原子注册与绑定/解绑、首次设密通知和受控注销；`application.ExternalIdentityService` 通过现有签名 gRPC 服务暴露，Go/Connect/TypeScript 由 proto 生成。请求没有用户 ID 字段：账号操作只取 BFF 凭证 sub，匿名方法同样要求方法绑定的 BFF 签名。登录/切换账号用匿名凭证与 `intent=login`；Link 用 sub、会话摘要、认证版本和 `intent=link`。S3c 自身不提供 BFF 浏览器入口；S4 的固定回调/会话与测试见 [BFF S4](bff.md#第三方浏览器流程kon-42--s4)，OzID UI 仍待后续，两 provider 默认关闭。

- `auth_challenges` 单独承载第三方/操作证明；原 `account_tokens` 注册/reset purpose 不变。挑战绑定用途、flow/context 摘要、provider/配置代次、用户/会话/版本和具体解绑 ID；最长 15 分钟。usersrv 不存 state、PKCE verifier、nonce、OAuth code/token。code 先在短事务原子抢占 `issued → exchanging`，释放事务后调用 adapter，再依当前门禁完成账号检查；失败终结或滞留至到期，不能再兑换。已有身份登录只更新身份快照/最近认证时间，不改账号邮箱、资料、密码、角色或版本。
- 最小身份/候选邮箱以 AES-GCM 短期加密，`proof_key_id` 对应配置 key，associated data 使用独立于邮件的用途前缀并绑定 challenge ID/context；启动拒绝缺失解密 key。注册只在最终原浏览器提交时建账号和首条身份；非权威邮箱先走独立 10 分钟邮件确认，编辑/重发撤销旧摘要/确认。只有唯一邮箱和外部键全部满足才提交，碰撞统一 `REGISTRATION_UNAVAILABLE`；不会查邮箱后自动登录/合并。新账号无密码、无管理角色。外部注册回执在挑战本行保留 24 小时，绑定原浏览器、mutation 和规范请求 hash；只返回原 UUID 引用，不能凭重放签发会话。
- 邮件链接固定 OzID origin，新增 `/account/confirm-external-email#token=…&challenge_id=…` 与 `/account/confirm-operation#token=…&challenge_id=…`，页面/HTTP 路由留待后续实现。只有显式 Confirm RPC 校验摘要；Get RPC 不消费。另一设备可确认邮件，但不能以 token 代替原 context/session 最终提交。绑定/解绑/注销，有密码必须实际校验当前密码；无密码向 OzID 已验证邮箱发送本操作确认。重复 Begin 同一无密码操作 context 会重发并作废旧 token，不延长原浏览器期限；新 flow 相互独立。邮件不能代替平台管理员密码确认，平台管理员仍不能自助注销。
- 总锁序为 external-key 事务 advisory lock → users 行锁 → identity 行锁 → 按 ID 排序的 challenges → receipt；新注册在 key 锁下插入 users/identity 后锁挑战并重验，任何并发邮件修改都回滚整个临时建号。纯密码/禁用/注销路径保持 users-first，不反向请求 external key；provider 网络始终在事务外。同账号同 provider 一条、同键一个 owner，禁止覆盖/转移；最后凭据在用户锁下重算。旧 identity ID 与旧回执不能删除后来重绑的新记录。
- `auth_operation_receipts` 绑定原会话和规范请求 hash，24 小时内在版本检查前识别同请求；不同请求复用 mutation 为 `MUTATION_REPLAY_MISMATCH`。成功绑定/解绑原子提升 `auth_version`，消费挑战，写审计、回执、唯一通知事件及加密 outbox；同身份同账号返回 `already_applied`，不重复升版本或发通知。结果查询/重放只展示旧结果，不授权旧会话执行新操作。现有 ResetPassword 在用户/token 锁下首次设密，消费所有 reset token、提升版本、记录 `password.set_first/account.recovery` 和唯一通知；重复 reset 仍中性 `TOKEN_INVALID`，不自动登录，原身份保留。
- `auth.registration_enabled` 关闭仍允许已有身份登录、已有账号 Link/操作邮件、解绑和首次设密；仅外部新建号分支被拒。最终建号事务重新读当前门禁。进程内配置准入读锁覆盖最终提交，关闭动作等待已准入事务排空后才返回；部署替换启动配置仍必须排空所有旧实例，不承诺集群热更新 API。全局/provider 门禁只约束登录/注册/Link，解绑、首次设密、通知和本地清理不要求 provider 在线。
- `auth_notifications` 唯一键为 `(source_kind, source_id, notification_kind)`，绑定/解绑 source 为 receipt ID、首次设密为 reset token ID；收件人只能是原 OzID 已验证邮箱。`mail_jobs.source_kind` 区分旧 token、新挑战、通知和 OzMail 的到期提醒（`reminder`），均用现有加密、固定厂商/配置代次、有限重试和 uncertain 不重发规则。通知只有安全说明与固定 `/security` 链接，无 token/一键撤销；投递失败不回滚账号。到期维护擦除证明/邮件摘要、清理 24 小时回执和 7 天通知事件。新增流程 DTO/证明的 fmt/slog 脱敏，审计只含内部 UUID、固定动作/结果、provider 与 request/mutation ID。

迁移为 `20261102182653_external_security_core.sql` 及 `20261102182700_security_mail_templates.sql`，后者显式替换旧模板 CHECK（Ent 不自动 diff 已有 CHECK 表达式）；开发 `auto_migrate` 同步更新该约束。生产须先完整应用迁移，暂停并排空旧 outbox worker，再切换新 usersrv；新模板只交给新 worker 投递。旧排队邮件默认 `source_kind=account_token`、密文不变；出现新模板后不能回退不能识别它们的旧 worker，新挑战/回执也不能交给旧代码继续。无密码账号的 S2 回滚限制继续成立。

S3c 自动化使用隔离 PostgreSQL/Redis、真实签名 usersrv gRPC、真实事务/outbox 与本地假 OAuth/邮件，覆盖 A04–A11、A13–A14、A17–A18 的 usersrv 部分：同邮箱/同键竞争、并发最终提交、两个解绑、解绑与首次设密、绑定与禁用的锁顺序、outbox 失败全回滚、通知不确定结果、旧回执/重绑、跨设备确认但 context 隔离、邮件重发、配置关闭排空、Redis 失败与限流、非空旧库升级及数据库 CHECK。Google/GitHub adapter 合约和原邮箱/管理流程参与回归。A07/A11 的 BFF 会话/MCP、A09/A10 的 Cookie/浏览器、A12 的管理时间/Origin/IP 与 A13 的恢复 Cookie/跨产品清理仍需后续票验收；无真实厂商冒烟或部署。

**账号规则**（`internal/usersrv/identity`、`account`）：

- 邮箱（`NormalizeEmail`，登录、注册、重置与运维命令共用）：去首尾空白，整个地址转小写（有意的策略，保留 `+tag`，不猜别名）；只接受单个纯 ASCII 地址，最长 254 字节，本地部分是 ≤64 字节的 dot-atom，域名是至少两段的 DNS 名（接受 ASCII 的 `xn--` 标签，顶级段不能全为数字，因此没有 IP）；拒绝换行、显示名、多个地址、注释、引号本地部分、控制字符与非 ASCII（IDN 请填 punycode）。规范化后的地址是唯一键（`email_canonical`）。
- 昵称：去首尾空白后 1–40 个字符、无控制字符，空值取默认“旅行者”；头像为空或不带凭据的 https 绝对链接（≤500 字节、仅 ASCII），服务端从不抓取它。密码 12–128 个字符且 ≤512 字节，原样处理（不裁剪、不规范化），不要求字符类别；仅用于比对的旧密码只做大小检查。
- 状态 `active / disabled / deleting`；`auth_version` 每次改变认证相关状态（改密码、禁用/启用、授予/撤销角色、开始注销）都在同一事务里加一，乐观并发（`Where(auth_version = 旧值)`）保证并发改密码只有一个成功；旧版本的会话或管理令牌下一次复核即失败。资料修改只改 `profile_version`，不改 `auth_version`。
- 密码：Argon2id，PHC 字符串存储，默认 64 MiB、3 次迭代、并行度 1、盐 16 字节、输出 32 字节；进程内最多 `max_concurrent`（默认 2）个并发计算，排队超过 `wait_timeout`（默认 2 秒）返回 `UNAVAILABLE`；未知邮箱也做一次等成本虚拟校验（`VerifyDummy`）。P1 不做旧参数哈希的自动升级。
- 注销：`BeginDeletion`（本人，幂等，同工作流 ID 重放成功，其他 ID 被拒）把账号切到 `deleting`、加版本、作废令牌；`FinishDeletion` 要求 `deleting` 且工作流 ID 一致，删除账号与角色并写 24 小时的 tombstone；已禁用账号不能开始注销，需先启用。
- 后台：每小时清除过期令牌（过期或已使用满 7 天）、过期 tombstone 与超过 90 天的审计行。

**限流**（默认值写在示例配置的 `rate_limit` 下，可改）：重新认证与修改密码按用户 10 次/15 分钟、按 IP 40 次/15 分钟（成功也计数）；资料写入每用户 30 次/分钟；注销每用户 10 次/15 分钟。Redis key 里的主体是独立 HMAC 密钥（`auth.hmac_key` 或 `hmac_key_file`，至少 32 字节）的摘要。

**数据库模型**（`internal/usersrv/ent/schema`，规则同时写成数据库 `CHECK`，手工改库也写不进非法行）：

| 表 | 关键字段与约束 |
| --- | --- |
| `users` | UUID 主键、`email_canonical`（唯一）、`email_verified_at`、`password_hash`（Sensitive，可空 PHC 字符串；NULL 表示无密码）、`password_set_at`（历史未知为 NULL，真实设置/修改/重置时写入）、`status`、`auth_version`（≥1）、`display_name`、`avatar_url`、`profile_version`、注销标记（`deletion_started_at`、`deletion_mutation_id`）、时间戳 |
| `external_identities` | UUID、`user_id` 外键级联删除、`provider/issuer/subject` 全局唯一、`user_id/provider` 唯一、可空 provider 资料快照、不可变 `linked_at`、`last_authenticated_at/updated_at`；subject/邮箱快照标为 Sensitive，不存 token/code/claims；S2 只落地模型，生产写入路径待 S3 |
| `user_roles` | `(user_id, role)` 唯一，外键 `ON DELETE CASCADE`；白名单是 `metro-admin`、`ozid-admin`、`mail-admin`、`billing-admin` |
| `account_tokens` | 唯一的 32 字节 `token_hash`（只存哈希）、用途（注册/重置）及与用途绑定的约束、过期与使用时间、可空的返回上下文 `return_app_id`/`return_path`（成对出现）；由 P2 的 outbox 签发，P3 的注册/重置流程消费 |
| `security_audit` | 用户 ID（可空）、操作者、动作、结果、请求 ID，以及 CLI 的 `reason`；只增不改，不含邮箱 |
| `deletion_tombstones` | 用户 UUID、工作流 ID、完成与过期时间；不含邮箱 |

**角色与状态运维**（`bin/usersrv-admin`，唯一入口，没有浏览器或 RPC 路径，也没有“第一个注册的用户自动成为管理员”）：

```bash
USERSRV_DATABASE_URL='postgres://…' bin/usersrv-admin grant-role -email a@example.com -role metro-admin -operator alice -reason "ticket 42"
bin/usersrv-admin -config config.usersrv.yaml disable -user-id <uuid> -operator alice -reason "abuse report"
```

命令有 `grant-role`、`revoke-role`、`disable`、`enable`、`show`；数据库地址优先取 `USERSRV_DATABASE_URL`（命令行参数对其他用户可见），否则用 `-config` 读服务 YAML 的 `store.db`。只有已验证邮箱且状态为 `active` 的账号才能被授予角色；撤销、禁用、启用不要求。每次尝试（包括被拒绝的）都记录操作者、原因与结果；原因里不要写邮箱。已经处于目标状态时只写审计、不加版本。

**资源预算**（本地一次测量，机器为 8 核；不是压测，部署前需在目标环境复测）：默认参数下一次哈希约 200 ms、一次校验约 185 ms；并发上限 2 时 40 个校验排队完成约 3.6 秒（约 11 次/秒）。每次计算占 64 MiB，上限 2 个并发即常驻约 128 MiB；Go 的垃圾回收滞后，测量时进程 `Sys` 达到约 330 MiB。容器内存限制建议不低于 512 MiB，并按需设置 `GOMEMLIMIT`。调低参数前须记录原因。

**测试**：`make test` 运行全部单元测试，需要 PostgreSQL / Redis 的测试在未设置 `USERSRV_TEST_POSTGRES_DSN`、`USERSRV_TEST_REDIS_ADDR` 时跳过；`make test-integration-usersrv` 使用 Compose 示例的本地地址跑全部（每个测试用随机 schema 与 Redis key 前缀，不触碰其他服务的开发数据；Redis 的限流窗口测试需要真实 Redis 的过期行为）。覆盖：邮箱与密码校验、Argon2 并发上限、账号状态与版本并发、注销与 tombstone 重放、角色 CLI（含被拒）、限流与 Redis 故障、真实 gRPC 栈下的凭证拒绝（错误 `aud`、错误方法、过期、伪造密钥）、`/readyz`，以及迁移文件重放后与 Ent schema 一致、校验和与数据库约束。`internal/platform/moduleboundary` 保证 `internal/usersrv` 不 import 其他业务，BFF 不 import `internal/usersrv`。

## usersrv 邮件模块（P2）

规格见 [usersrv 规格](usersrv/spec.md)。邮件模块由两个包组成，由 [P3 的注册与找回密码流程](#usersrv-账号流程p3)调用，浏览器经 BFF 的 `bff.v1.AuthService` 触发它。

**配置**（`config.usersrv.example.yaml` 的 `mail:` 段）：只能启用一个 provider（`mailgun`/`sendgrid`/`smtp`/`smtp2go`，不自动故障转移），并配置对应厂商段；未知 provider、缺少必填参数、混入其他厂商参数、非法 `region`（`us`/`eu`）或 `smtp.tls_mode`（`implicit_tls`/`starttls`）都让 usersrv 启动失败。`from_email`/`from_name`/`reply_to` 全局配置，`timeout` 默认 10 秒（最多 1 分钟）。`allow_insecure_loopback` 只允许开发时对回环地址用明文 SMTP。Key 与密码不进日志。`mail.encryption` 的 AES-256-GCM key 是 32 字节标准 base64，用 `key` 或 `key_file` 提供，必须不同于 `auth.hmac_key`；生产放 Secret，不与数据库放在一起。

**adapter**（`internal/usersrv/mailer`）：Mailgun 用 `api.mailgun.net`/`api.eu.mailgun.net`（`/v3/{domain}/messages`，Basic 认证），SendGrid 用 `api.sendgrid.com/v3/mail/send`（Bearer），SMTP2GO 用 `api.smtp2go.com/v3/email/send`（原生 API，`X-Smtp2go-Api-Key`），SMTP 用 `implicit_tls` 或 `starttls`（STARTTLS 不可用时拒绝，不降级明文）并始终校验证书。所有 HTTP adapter：禁用重定向与连接复用、TLS 1.2 以上、响应体限 16 KiB 且脱敏后才进入错误。错误分类：401/403 与多数 4xx 为 permanent（401/403 另带认证告警）；408/429/503 与请求尚未发出的网络错误为 temporary；请求已发出后的超时/断线与其余 5xx 为 uncertain；SMTP 4xx 为 temporary，5xx 为 permanent，DATA 结束后断线为 uncertain。

**outbox**（`internal/usersrv/outbox`，表 `mail_jobs`）：

- 签发（`Issue`）在**调用方的事务**里同时写账号令牌（只存 SHA-256 摘要）与任务；任务里的收件人、模板参数与明文令牌用 AES-256-GCM 加密，关联数据绑定任务 ID 与用途，格式带版本与 key ID。令牌只在 `pending`/`sending` 的密文里存在，进入终态立即清空，数据库 `CHECK` 保证这一点。
- 同进程 worker（3 秒轮询，`/readyz` 的 `mail_outbox`）用 `UPDATE … WHERE status='pending'` 抢占任务并设置 lease（发送超时＋30 秒），多副本只会发送一次；发送与写结果不随关停取消，进行中的发送会完成。lease 过期（进程中途死亡）的任务标为 `uncertain`，**不会自动重发**，以免重复发出可用令牌；`uncertain` 需运维人工判断，用户可重新申请。
- 发送前复核：挑战存在且未消费未过期、账号 active、`auth_version` 一致（重置）、邮箱仍未被注册（注册）；否则任务取消（`cancelled`）。令牌过期则任务 `expired`。
- 临时失败最多 3 次尝试，退避 1 分钟、5 分钟，每次用同一令牌，不会换发新的。永久失败与不确定结果不重试。
- 任务固定签发时的 provider 与 `mail.generation`，与当前不一致则取消（`config_changed`）。切换厂商：先排空队列、递增 `generation`、换 provider，之后用户重新申请。轮换加密 key：新增 key，设为 `active_key_id`，旧 key 保留到不再有用它加密的任务；队列里任务缺少解密 key 时 usersrv 拒绝启动（`mail_key_missing`），不会悄悄丢弃。
- 记录保留 7 天，janitor 每小时清理过期记录；`BeginDeletion`/`FinishDeletion` 取消该用户未发的账号邮件。

**到期提醒**：`usersrv.v1.ReminderService.SendExpiryReminder` 只接受 BFF 的后台身份，参数只有提醒 ID、用户 ID 和剩余天数。提醒 ID 就是任务 ID，重复调用只发一封；在队列里超过 1 小时作废。规则见 [OzMail 规格](mail/spec.md#到期提醒)。

**固定链接**：`auth.apps.ozid.origin`（必填，中央 OzID 来源）的精确 origin（必须 HTTPS；仅在 `auth.allow_loopback_http` 开启时回环主机可用 HTTP）加固定路径 `/account/verify-email` 或 `/account/reset-password`，令牌放在 `#token=` 片段里，不进入服务端日志。所有新的账号邮件都链接到这里，与申请来自哪个应用无关；收件人和请求都不能指定任何 URL、origin 或链接用的应用。`auth.apps` 里其他条目（`trip-map`、`metro`）只在过渡期服务升级前签发或已排队的旧邮件（见 [OzID 功能描述](ozid/features.md#邮件流程t2)）；可选的 `mail` 只用于 OzMail 的到期提醒，没有配置时提醒也链接到 OzID。Mailgun 与 SendGrid 请求关闭点击/打开跟踪（否则令牌会经厂商域名）；SMTP2GO 需在账户里关闭。

**限流**（`outbox.Guard`，Redis 原子，邮箱按独立 HMAC 摘要作 key，Redis 不可用时返回 `UNAVAILABLE`）：顺序为每客户端 IP、全服务、每邮箱 60 秒冷却、每邮箱每用途、每邮箱合计。邮箱维度超限为“抑制”（调用方仍应给统一的中性成功应答，不发信，避免泄露邮箱是否存在）；IP 与全服务超限返回 `RESOURCE_EXHAUSTED`。默认值见示例配置的 `rate_limit`。

**日志与指标**：没有指标导出器；`Service.Snapshot()` 提供计数，每次处理一个任务输出结构化日志：任务 ID、provider、模板、状态、错误类、次数、耗时、`code` 与 `alert`，永不含邮箱、令牌、链接、Key 或厂商返回的原文。告警事件：`mail_vendor_auth_failed`、`mail_uncertain`、`mail_permanent_failure`、`mail_decrypt_failed`、`mail_render_failed`、`mail_key_missing`、`mail_backlog`。

**测试与手动验证**：`make test-integration-usersrv` 里四个 adapter 对本地受控的 HTTP/SMTP 假服务做契约测试（认证方式、From/Reply-To、单收件人、中文标题、文本与 HTML、超时/取消、错误分类、拒绝重定向与证书错误、日志脱敏；Mailgun US 与 EU 各一例），outbox 与限流用真实 PostgreSQL/Redis（原子性、无明文落库、加密与轮换、重试与退避、同令牌、多副本只发一次、复核取消、provider 固定、清理、数据库约束、日志无敏感信息）。**自动化不会连接真实厂商**，真实服务的验证步骤见[手动冒烟测试](usersrv/mail-smoke-test.md)；SPF/DKIM/DMARC 由运维在厂商与 DNS 侧配置。已知限制：SMTP 只实现 AUTH PLAIN/LOGIN；厂商 API 按公开文档实现，尚未对真实服务验证。

## usersrv 账号流程（P3）

规格见 [usersrv 规格](usersrv/spec.md)（§5.1–5.4、§10）。流程在 `internal/usersrv/account/flows.go` 与 `internal/usersrv/application/account.go`，由 BFF 经内部 gRPC 调用（P4）；浏览器表单与邮件落地页是 P5（已实现）。五个匿名方法同样要求有效 BFF 凭证；请求的客户端 IP 与请求 ID 只取自凭证。

**注册验证**（先验证邮箱再设置密码，不自动登录）：

- `RequestRegistration(email, app_id, return_path)`：邮箱语法错误或返回上下文形态不合法（`app_id` 不是稳定应用 ID、`return_path` 不是规范 pathname）是 `INVALID_ARGUMENT`（字段名）；`app_id`/`return_path` 只是返回上下文，不选择链接 origin，随挑战存入 `account_tokens.return_app_id/return_path`（两个可空列；应用与路径是否被允许由 BFF 导航注册表在入口与出口各校验一次，usersrv 只查形态）；没有配置 `auth.apps.ozid` 时返回 `UNAVAILABLE`；语法正确时**一律返回空成功**。只有该邮箱没有任何账号（含禁用、注销中）时，才在同一事务里写 `registration` 令牌与加密的 `mail_jobs`；已有账号的地址只写一行不带邮箱的 `ignored` 审计。邮箱维度限流（冷却、每小时上限、合计）只抑制不发信、仍返回成功；IP 与全服务限流返回 `RESOURCE_EXHAUSTED`；Redis 不可用返回 `UNAVAILABLE` 且不入队。不接受密码，不创建用户。重发不作废尚未过期的旧链接。
- `CompleteRegistration(token, password, display_name)`：先校验密码与昵称策略（与令牌无关，失败不消费令牌），再读令牌，最后在一个事务里：按邮箱锁定该地址全部注册令牌（固定顺序，同邮箱完成串行）、确认本令牌存在且未消费未过期、地址仍无账号，创建已验证的 `active` 账号（新 UUID，`auth_version=1`），消费该地址的全部注册令牌并取消它们尚未发出的邮件，审计 `account.create` 同事务。令牌格式错误、不存在、用途不符（如重置令牌）、过期、已消费、邮箱已被注册或并发落败，**全部是同一个** `FAILED_PRECONDITION`/`TOKEN_INVALID`；邮箱唯一索引冲突同样按落败处理。验证成功不返回会话，只回传挑战保存的返回上下文（`app_id`、`return_path`，旧挑战为空）。
- `auth.registration_enabled: false` 时，请求与完成都返回 `FAILED_PRECONDITION`/`REGISTRATION_CLOSED`（对所有人相同），不影响登录与找回密码；重新开启后尚未过期的链接仍可用。

**登录**（`AuthenticateWithEmail`）：只接受邮箱＋密码。邮箱格式错误是字段错误；未知邮箱（做等成本虚拟校验）、错误密码、禁用、注销中**都返回同一个** `UNAUTHENTICATED`/`INVALID_CREDENTIALS`（文案 `invalid credentials`）。先按规范邮箱（10 次/15 分钟）和客户端 IP（40 次/15 分钟）计数，每次尝试都计，不论邮箱是否存在，超限在做哈希之前就返回 `RESOURCE_EXHAUSTED`。成功返回用户 ID、基础资料、角色与 `auth_version`，供 BFF 建立会话；usersrv 自己不建立会话。对已存在账号的每次尝试写一行 `login` 审计（`ok`/`wrong_password`/`inactive`），不含邮箱与密码。

**找回密码**：

- `RequestPasswordReset(email, app_id, return_path)`：与注册申请同样“一律成功”（返回上下文规则相同）；只有 `active` 账号才在同一事务里（先锁用户行）签发绑定该用户与当时 `auth_version` 的 `password_reset` 令牌与邮件任务。申请本身不改密码、不改版本、不撤销任何会话。
- `ResetPassword(token, new_password)`：目标用户取自令牌，请求里没有用户 ID。事务里先锁账号再锁令牌（与注销、角色变更的加锁顺序一致，避免死锁），要求令牌未消费未过期、账号仍 `active` 且 `auth_version` 与签发时一致，然后写入新哈希、`auth_version`＋1、消费该账号全部重置令牌并取消其未发邮件，审计 `password.reset` 同事务。过期、已消费、用途错误、账号被禁用/注销、版本变化（改密、授予/撤销角色、禁用再启用等）一律是同一个 `TOKEN_INVALID`；并发提交（同一令牌或同账号的两个令牌）只有一个成功。成功后不自动登录，只回传保存的返回上下文；旧会话与管理令牌在下一次 `GetAuthState` 复核时因版本不符而失效。

**限流**（§10，Redis 原子，Redis 不可用时返回 `UNAVAILABLE`）：令牌提交（注册完成与重置共用计数）每 IP 30 次/15 分钟、每令牌摘要 5 次/15 分钟，成功与失败都计，令牌只以 SHA-256 摘要进入计数 key（再经 HMAC），不论格式或是否存在；`rate_limit.token_submit_per_ip`、`token_submit_per_token` 可配。登录使用既有的 `password_per_account`（按规范邮箱）与 `password_per_ip`。邮件申请限流见[邮件模块](#usersrv-邮件模块p2)。

**审计**：`account.create`、`password.reset`、`password.change`（既有）与状态/凭据变更同事务；`registration.request`、`password_reset.request` 记录 `issued`（重置带用户 ID）、`ignored`（无账号或非 active，无用户 ID）、`suppressed`；都不含邮箱、密码、令牌。

**资料、改密、重新认证**沿用 P1 的 `UpdateMyProfile`（只改昵称与头像，`profile_version`＋1，不动 `auth_version`）、`ChangePassword`（要求当前密码，成功后 `auth_version`＋1，使包括当前设备在内的全部会话和管理令牌在下次复核失效，同时使已签发的重置令牌失效）与 `VerifyPassword`（重新认证，返回当时的 `auth_version`）。

**测试**：`make test-integration-usersrv` 里 `internal/usersrv/app/flows_test.go` 在真实 gRPC 栈（PostgreSQL、Redis、outbox）上以本地假邮件接收器走完整闭环：注册申请→收信→从邮件读出令牌→验证并设置密码→登录→申请重置→收信→重置→旧密码失败、新密码成功；另覆盖统一应答与统一失败（已注册/禁用/注销中/未知地址）、令牌过期/用途错误/已消费/格式错误、攻击者预设密码、并发完成与并发重置（含同邮箱两个令牌）、令牌绑定的 `auth_version` 与账号状态、发送前复核、关闭注册、令牌只存摘要且无明文落库、审计内容、各限流与 Redis 故障时不放行。已知限制：没有浏览器入口（BFF 在 P4）；注册完成时按令牌限流 5 次，连续输入不合规密码会占用该令牌的额度。

## 生成、构建与验证

```bash
make ent            # 修改 Ent schema 后生成客户端
make ent-metro      # 修改 metro 的 Ent schema 后生成客户端
make ent-usersrv    # 修改 usersrv 的 Ent schema 后生成客户端
make buf            # 修改 proto 后生成 Go / TypeScript 契约
buf lint
make test           # Go 单元测试；未配置连接时跳过实际存储集成测试
make build          # bin/tripmap、bin/bff、bin/metro、bin/usersrv 与 bin/usersrv-admin
npm test
npm run build
```

实际存储集成测试在开发依赖已启动且 bucket 已初始化后运行：

```bash
make test-integration
```

该命令使用 Compose 示例的本地地址和开发凭据，运行 `internal/tripmap/integration`、`internal/tripmap/application`、`internal/filesrv/integration` 与 `internal/e2e`；同时设置 `USERSRV_TEST_POSTGRES_DSN`、`USERSRV_TEST_REDIS_ADDR`、`USERSRV_TEST_REDIS_PASSWORD`，因为 `internal/e2e` 的真实账号链需要 usersrv——**没有这些变量时账号链的测试会整体跳过（不算通过）**。使用其他测试环境时，设置 `TRIPMAP_TEST_POSTGRES_DSN`、`TRIPMAP_TEST_REDIS_ADDR`、`TRIPMAP_TEST_REDIS_PASSWORD`、`FILESRV_TEST_S3_ENDPOINT`、`FILESRV_TEST_S3_ACCESS_KEY`、`FILESRV_TEST_S3_SECRET_KEY`、`FILESRV_TEST_S3_BUCKET`（filesrv 是唯一访问 S3 的服务，所以也是唯一的 S3 测试变量；先用 `storage-init` 创建该 bucket）与上述 `USERSRV_TEST_*`，运行 `go test -v ./internal/tripmap/integration ./internal/tripmap/application ./internal/filesrv/integration ./internal/e2e`。**Redis 必须是真实的 Redis**：限流窗口过期（`ratelimit.TestWindowExpires`）依赖真实的 TTL，用内存模拟的 Redis 会让它失败；PostgreSQL 与 S3 也用与 CI 相同的版本（PostgreSQL 17、`rustfs/rustfs:1.0.1`）验证过。`internal/filesrv/integration/storage_test.go` 用真实 PostgreSQL 与真实 S3 验证签名 PUT（含“自带 Content-Type 的 PUT 被拒绝”）、规范化 JPEG 与缩略图的签名 GET、最后一条认领释放后清理队列删除全部对象，以及账号注销只删除该所有者的对象；`internal/e2e` 另有真实 S3 的注销清理测试（`real_s3_deletion_chain_test.go`，设置 `FILESRV_TEST_S3_*` 时运行，带照片与未完成上传的账号注销后对象全部删除、他人对象保留）。设置 `E2E_REQUIRE_REAL_S3=1`（`make test-integration` 与 CI 的 Backend 任务已设置）后，这个测试与 `TestChainCloseAccountRecoversFromAnObjectStoreOutage` 在缺少任何 `FILESRV_TEST_S3_*` 变量时直接失败，而不是跳过或回退到内存存储；不设置时本地保持默认（内存存储 / 跳过）。

PostgreSQL 测试创建独立随机 schema 并清理，Redis 测试使用随机 key 和 TTL，S3 测试（filesrv 的集成测试）仅操作带随机前缀的测试对象并删除。测试覆盖城市唯一约束、非法日期/颜色、省份标记独立性、用户级联、Redis 读写和 filesrv 的 S3 上传下载删除，以及版本化迁移的升级校验（见上文“版本化数据库迁移”）。

`internal/e2e/` 提供 **`ChainHarness`**（`chain_harness_test.go`）：在设置 `TRIPMAP_TEST_POSTGRES_DSN`、`TRIPMAP_TEST_REDIS_ADDR` 与 `USERSRV_TEST_POSTGRES_DSN`、`USERSRV_TEST_REDIS_ADDR` 时启动真实 BFF（独立 schema + Redis 前缀）→ 内部 gRPC（默认 TLS，可选 h2c）→ 真实 usersrv 与 tripmap（各自独立 schema，邮件远端换成本地收件箱），经 httptest 暴露 BFF 公网 URL。`FreshBrowser()` 返回带 cookie jar 的 **`Browser`**，自动处理 CSRF（`IssueCSRFToken` + `X-CSRF-Token`）与足迹读所需的 `X-Tripmap-Schema` / `X-Tripmap-Regions`；`Register`/`Login` 等辅助方法走真实的 `RequestRegistration` → 收件箱取令牌 → `CompleteRegistration` → `LoginWithEmail`；`Me` / `Logout` / 足迹读与 sync（`GetFootprints`、`GetChanges`、`SyncChanges`）走 Connect 公共客户端；`region_chain_test.go` 覆盖 `bff.tripmap.v1.RegionService` 金门迁移、阻止项与 CSRF；`sessions_chain_test.go` 覆盖 `ListSessions`/`RevokeSession`；`notification_test.go` 覆盖 `bff.tripmap.v1.NotificationService` 与 BFF 公开退订 HTTP；`snapshot_chain_test.go` 覆盖快照创建、去重、恢复、幂等重放与用户隔离；`media_chain_test.go` 覆盖 `bff.tripmap.v1.MediaService` 经 filesrv 的预留/直传/确认/签名读取/删除与用户隔离、重放，以及 filesrv 故障时删除经 BFF 释放 outbox 重试直到对象被清理（默认内存对象存储；`share_test.go` 还覆盖公开分享页照片的签名地址重定向、删除后立即失效）；`report_chain_test.go` 覆盖 `bff.tripmap.v1.ReportService` / `SearchService` 与用户隔离；`shared_trip_chain_test.go` 覆盖 `bff.tripmap.v1.SharedTripService` 邀请/viewer 写入拒绝、editor 足迹 sync、共享媒体与解除好友撤销。后续 ticket 只追加场景测试，复用该 harness。harness 还启动真实 filesrv（独立 schema，默认内存对象存储，可传入 `filesrvfiles.Store` 换成真实 S3 或故障包装，也可用 `ChainFilesrvUnary` 向 filesrv 注入 gRPC 故障；`Browser`/`ChainHarness.UploadPhoto` 走完整的预留→PUT→确认链路）。运行：`go test ./internal/e2e/ -count=1`（与 `make test-integration` 同一套 PG/Redis 环境；无需 S3）。

`internal/bff/auth`、`internal/bff/session`、`internal/bff/ingress`、`internal/bff/usersrv` 的测试覆盖会话状态、入口策略、错误映射与注销工作流；`internal/e2e/` 覆盖真实 BFF + usersrv + PostgreSQL/Redis + 两个产品服务的账号链（只替换邮件远端）。真实邮件厂商验收仍需部署凭据。

[Docker 镜像与 Actions](docker-images.md) 说明各服务与前端镜像（tripmap、BFF、metro、usersrv 与两个前端）的构建发布。`deploy/tripmap/Dockerfile` 仅构建 tripmap 后端镜像，运行时挂载 `/config/config.yaml`；容器中连接 Compose 依赖时，配置地址使用服务名和容器端口，而不是宿主机的 `127.0.0.1`。

## 下一阶段

从 [后端功能调研](trip-map/backend-research.md) 中选择尚未实现的业务切片继续。F0（本地读取失败保护）以及 F1 的登录、前端云端读写、持久化离线修改与冲突选择已实现；云端数据删除与增量/批量同步已补齐；真实邮件厂商验证留待部署后完成，不能把 F1 全范围标为交付。F2（本地足迹迁移上云）、F3（云端快照与恢复）、F4（照片与附件）、F5（同城多次旅行）、F6（公开分享页与预览图）与 F7（共同旅行与好友）已实现；F8（统计、年度报告与成就）和 F9（区域搜索增强、私有备注搜索）已实现；F10 区域版本与兼容迁移已实现，限制见对应章节；F11 行程与路线连线和 F12 提醒与通知已实现（F12 未经真实邮件与推送服务验证）。

## F1 新接口与部署

- **浏览器注销账号（BFF）：** `bff.v1.AuthService/DeleteAccount` 请求 `confirmation: "DELETE"` 与幂等键；首次要求最近 15 分钟内验证过密码。BFF 把工作流写库后依次执行 usersrv `BeginDeletion`、各产品内部 gRPC `CleanupUserData`（tripmap 清理业务元数据；metro 清理骑行者资料与乘坐记录；filesrv 删除该用户的全部文件并把对象入清理队列；均幂等）、usersrv `FinishDeletion` 与本地清理，失败可重试（见 [BFF](bff.md#账号会话与注销p4)），完成回执 24 小时。注销会删除账号本身。
- **浏览器身份与云端数据删除** 仅经 BFF `bff.v1.AuthService`；tripmap 不提供公网 Auth Connect，内部 `AccountCleanupService` 供 BFF 编排业务数据删除调用。
- `FootprintService.GetChanges`：参数 `since_revision` / `limit`，返回有序 `changes`、`next_revision`、`current_revision`、`has_more` 与 `resync_required`。
- `FootprintService.SyncChanges`：参数 `mutation_id`、`base_revision` 和 1–2000 条 oneof 变更（F5 前为 600；上限容纳一次完整迁移：497 个城市、每城市多次旅行与 34 个省份标记，更大的改动由客户端拆成连续批次）。变更为旧版 `upsert_visit`（城市加 `legacy-<区域 ID>` 旅行）、`delete_visit`（连同旅行）、`upsert_mark`、`delete_mark` 以及 F5 新增的 `upsert_city`（只改城市字段）、`upsert_trip`（城市必须已存在，在账号中或在同一批次更早的位置）、`delete_trip`。旅行的所属城市不可更改。全批原子处理，冲突返回 ABORTED；同一 ID 相同内容返回原结果，复用 ID 提交不同内容返回 ALREADY_EXISTS。日志、revision、回执与记录在同一事务提交。

当前 BFF 的注销状态在 `bff_account_deletions`（无身份外键，完成后回执保留 24 小时）；tripmap 保存 `footprint_changes`、`sync_receipts`，不再保存认证或删除状态列。F3 再新增 `snapshots` 表和 `sync_receipts.snapshot_id`（可空列），应在部署前审核 Ent 迁移并**先升级后端，再部署前端**。旧 RPC 保留原语义并自动记录变化。旧数据不会被清空，也不会被服务端自动迁移上云（由用户在前端主动迁移），缺失旧日志时走全量快照。

CI 现在启动 PostgreSQL、Redis 和 S3 兼容测试服务，执行真实处理器/race 与对象读写检查。前端 CI 构建启用 `/api`，自动执行桌面及手机的账号界面验收（登录、注册、邮件落地页、账号设置、注销；模拟 RPC）。真实邮件厂商、生产凭据和生产数据不进入 CI；前端发布镜像仍保持默认纯本地模式，部署云端能力需设置构建参数。

F1 代码范围已覆盖云端数据删除与增量同步；真实邮件厂商验收仍未完成。F2 迁移不新增接口；F5 把批量上限提到 2000、批量限流预算提到每分钟 6000 项。

## F5 升级与部署顺序

**兼容机制。** 每个足迹、快照请求携带 `X-Tripmap-Schema: 2`（新前端的拦截器统一设置；CORS 的 `Access-Control-Allow-Headers` 已加入该头，跨站部署无需额外配置）。`SystemService.GetStatus` 返回 `footprint_schema`（当前 2），`GetFootprints` / `GetChanges` / 快照响应带 `schema_version`，新前端据此在首次同步前判断后端是否已升级。

- 账号为版本 1 且请求带头：在用户行锁内原位升级账号（见 [数据与地图说明](trip-map/data-and-maps.md#f5-服务端数据与升级)），再按版本 2 语义处理本次写入；读取不会升级账号，版本 1 账号读取时得到合成的 `legacy-` 旅行。
- 账号为版本 2 而请求没有头：足迹与快照 RPC 一律返回 `failed_precondition`（消息以 “client upgrade required” 开头）。媒体接口不门控。已有回执的批量同步重放先于门控检查，因此账号升级前发出、丢失响应的批次仍可得到原结果。
- 账号为版本 1 且请求没有头：行为与升级前完全相同，旧前端在升级发生前可继续使用。

**部署顺序。** 先审核并应用数据库变更（新增 `city_trips`、`users.schema_version`、`media_objects.trip_id`、`snapshots.schema_version`/`trip_count` 与索引；列均有默认值，可在旧后端仍运行时先加），再升级后端，最后部署前端。新前端自带能力检测：连到未升级的后端时拒绝同步并保留本机修改，不依赖这一顺序；旧前端连到已升级后端时，未升级账号继续可用，已升级账号被拒绝并提示刷新。

**回滚。** 账号升级是单向的：一旦某账号升到版本 2，旧后端只认识 `city_visits` 里冻结的日期与备注，会看不到升级之后新增的旅行，也看不到对已有旅行的修改，因此回滚到旧后端前必须备份数据库，并接受升级后旅行相关修改丢失；不要在升级过账号的数据库上回滚后继续让旧客户端写入：旧后端对 `city_visits` 的修改不会回流到 `city_trips`，账号的 `schema_version` 仍为 2。需要重新升级时，应从升级前的数据库备份恢复，而不是依赖自动回填。

**请求体与限流。** 一个满批（2000 项、每项备注 1000 个字符）按 JSON 最坏估计约 6–12 MB。Footprint 处理器 Connect 读上限为 16 MiB；前端镜像 Nginx `/api` 为 `client_max_body_size 20m`（`deploy/trip-map-web/default.conf.template`，含 framing 余量）；自行部署的边缘代理应 ≥20 MiB，见 [部署与发布](deployment.md#请求体大小)。批量限流按项计（每用户每分钟 6000 项），单条写入仍为每分钟 600 次。

**验证。** `make test` 在没有数据库连接时跳过存储相关测试；F5 的 Go 测试需要 `TRIPMAP_TEST_POSTGRES_DSN` 与 `TRIPMAP_TEST_REDIS_ADDR`（媒体测试经 filesrv 与内存对象存储，不需要 S3；真实 S3 测试另需 `make test-integration` 的环境）。

## 跨功能加固测试覆盖

以下用例在 `TRIPMAP_TEST_POSTGRES_DSN` 与 `TRIPMAP_TEST_REDIS_ADDR` 已配置时运行真实 Connect → BFF → TLS gRPC → tripmap 链（`internal/e2e/chain_harness_test.go`），未配置则跳过。

| 测试 | 规格要点 |
| --- | --- |
| `TestChainMaxLegitimateSyncBatchPersists` | 接近满批迁移同步成功并持久化；重任务下游期限约 25s（需 `Connect-Timeout-Ms`） |
| `TestChainSyncBatchCountOverLimitRejected` | 超过 2000 项批量返回 `invalid_argument`，无写入 |
| `TestChainConnectBodyOverReadMaxRejected` | 超过 Connect 16 MiB 读上限被拒绝，不挂起 |
| `TestChainGrpcOversizedMessageRejected` | 超过内部 gRPC 默认 20 MiB 消息被拒绝 |
| `TestLegitimatePayloadLimitsAreConsistent` | 公网 16 MiB、内部 20 MiB、Nginx `client_max_body_size` 一致 |
| `TestChainDeadlineBudgets` | 普通 10s / 重任务 25s 上限、更短 `Connect-Timeout-Ms`、不可抬高上限 |
| `TestChainClientCancellationPropagates` | 取消 Connect 请求后下游 gRPC 上下文取消 |
| `TestChainNoAutomaticRetryOnUnavailable` | 下游 `Unavailable` 仅调用一次 |
| `TestChainRequestIDAndTraceparent` | 非法 request-id 替换、有效 traceparent 下传 |
| `TestChainSensitiveValuesStayOutOfLogsAndResponses` | 会话/CSRF 等不出现在响应与捕获日志 |
| `TestChainConnectProtocolVersionRequired` / `TestChainRejectsGRPCAndGRPCWeb` | 仅 Connect；拒绝 gRPC/gRPC-Web |
| `TestChainAnonymousFootprintDenied` | 匿名默认拒绝受保护读 |
| `TestChainForgedClientIPIgnored` | 伪造客户端地址 metadata 不被采信 |
| `TestForgedMetadataChangesNothing`（`trust_test.go`） | 伪造身份 metadata 无效 |
| `TestTripmapRejectsEveryCallWithoutAValidBFFCredential`（`trust_test.go`） | 无凭证/匿名凭证不能访问受保护方法 |
| `TestPublicKeyRotation` / `TestTripmapOnlyTalksTLSToATrustedIdentity`（`trust_test.go`） | 密钥轮换与 TLS 身份 |
| `TestChainOverH2C`（`transport_chain_test.go`） | 同一条真实链路在 h2c 上复跑隔离、匿名拒绝、消息上限、期限、取消、不重试与伪造地址用例；设置 `TRIPMAP_TEST_GRPC_TRANSPORT=h2c` 可让整个链路套件在 h2c 上运行 |
| `TestH2CListenerIsNotReachableOverTLS` / `TestMismatchedTransportsFailInsteadOfFallingBack` / `TestBFFReadinessFollowsTheGRPCTransport`（`transport_test.go`） | h2c 不接受 TLS 客户端且仍需签名、两端模式不一致时失败而不回退、BFF `/readyz` 随传输做真实签名调用；`TestTripmapRejectsEveryCall…`、`TestForgedMetadataChangesNothing`、`TestPublicKeyRotation`、状态与依赖用例在 tls 与 h2c 上参数化 |
| `TestPublicEntryIsConnectOnlyAndUnknownPathsAreNotForwarded`（`bff/app/status_test.go`） | 公网协议与路由 |
| `TestCredentialPathsStayOutOfTraces`（`bff/app/app_test.go`） | 分享/退订路径 span 脱敏 |

## flight 机场目录的匿名 BFF 查询

flight 仍是默认不部署的独立业务，不依赖数据库、S3、filesrv 或登录；航司查询样本种子是可选配置（`airlines.path`），不配置时不影响机场服务；全球机场目录（`airport_directory.path`，只读内网 `AirportDirectoryService`，BFF 与前端均未接入）同样可选，未配置或版本损坏都不影响老服务，见 [全球机场目录索引](flight/airport-directory.md)；它也可显式改用 PostgreSQL 后端（`airport_directory.backend: postgres`，只读登录，导入/发布走独立命令 `flight-airportdb`，不影响默认快照后端与 `/readyz`），见 [PostgreSQL 存储与只读查询后端](flight/airport-directory-postgres.md)。内部服务与目录加载见 [flight 服务](flight/service.md)，浏览器契约、配置与限流见 [BFF 机场目录](bff.md#匿名机场目录flight)。新增 `proto/bff/flight/v1` 与 `internal/bff/flight`，仅 `AirportService.GetAirport/ListAirports` 与 `AirlineService.GetAirline/ListAirlines` 匿名只读（后者在 flight 没有航司目录时返回 `FAILED_PRECONDITION`，见 [BFF 航司查询样本](bff.md#匿名航司查询样本flight)）；内部对应方法允许无 subject 的 BFF 凭证，签名、受众 `flight`、方法绑定和密钥信任检查保持。

BFF 默认没有 flight 配置或机场路由；启用需同时设置 `upstreams.flight` 与 `grpc.services.flight`，传输与 flight 匹配。flight 的 HTTP/gRPC 不对公网开放。BFF 不将 flight 加入账号数据清理；查询故障返回脱敏 `UNAVAILABLE`。flight 的 HTTP/签名 gRPC 健康单独由 BFF `/readyz/flight` 报告，**不影响也不延迟全局 `/readyz`**；其他 upstream 聚合规则不变。没有前端、航班列表、评分或在线启用。

契约修改后运行 `make buf`、`buf lint --path proto/bff/flight --path proto/flight`、`npm run build`；后端运行 `make test` / `make build`。机场链路测试无需存储（`go test ./internal/e2e -run '^TestFlight'`）；正式路由表、Redis 限流与已登录产品的故障隔离测试为 `go test ./internal/e2e -run TestChainFlight -count=1 -v`，需要前文的 PostgreSQL/Redis 测试变量。
