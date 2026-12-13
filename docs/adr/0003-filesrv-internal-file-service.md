# 独立内部文件服务 filesrv

**状态：已实施（KON-167，规格 [Issue #131](https://github.com/kongken/mono/issues/131)，六个阶段在同一个 PR 内完成）。** 本文取代 [ADR 0002](0002-timeline-attachments-and-mcp-boundary.md) 中“由 Timeline 直接管理对象存储与物理清理队列”的部分；ADR 0002 的领域契约（`entry_ref`/`media_ref`、`revision`、`timeline_mutations` 同事务回执与 CHECK 约束、脱敏）不变。

## 决策摘要

1. `filesrv` 是唯一持有 S3 配置、凭据、S3 客户端、图片处理和物理清理队列的服务。`tripmap`、`timeline` 与以后的业务服务只保存不透明的 `file_ref`（`fil_` + 26 位十六进制），没有存储配置、AWS SDK、图片处理和自己的清理队列。
2. BFF 是唯一编排者。`filesrv` 只接受 BFF 签发的 Ed25519 服务令牌（audience 为 `filesrv`，凭证绑定到方法），不存在业务服务到 `filesrv` 的调用，也没有业务服务之间的互调。
3. 浏览器通过 `filesrv` 签发的预签名 PUT 直传，通过短时预签名 GET（默认 5 分钟，`Cache-Control: no-store`）读取，字节不经过 BFF 或业务服务。
4. 文件的生死由**认领（`file_claims`）**决定：`CompleteUpload` 在转码并落到规范 key 的同一事务里写入第一条认领；业务删除时释放认领；**最后一条认领被释放时**文件进入 `deleting`，其全部对象 key 进入 `filesrv` 的清理队列。没有任何认领的已确认文件不存在，所以“业务行已存在而对象被删”与“对象永久无主”两种错误都被设计排除（见“不变量”）。
5. BFF 的 `file_release_outbox` 把“业务删除已落库、`filesrv` 暂时不可用”的释放持久化并重试；账号注销把 `filesrv` 作为 `auth.account_cleanup` 的一个产品，`DeleteAccountData` 在一个事务里删除该用户的全部文件行并把对象 key 入清理队列。
6. 线上没有任何附件数据，所以没有迁移、双读或旧 key 导入；`tripmap` 与 `timeline` 的对象字段与清理表在同一批迁移里被拒绝非空地删除（见“数据库”）。

## 边界

```text
浏览器 ──直传/直读（预签名 URL）──────────────► S3（只有 filesrv 有凭据）
   │
   ▼
  BFF ──签名 gRPC──► filesrv ──► PostgreSQL（filesrv 自己的库）、S3
   │
   ├──签名 gRPC──► tripmap（file_ref 在 media_objects.file_ref）
   └──签名 gRPC──► timeline（file_ref 在 timeline_media_objects.file_ref）
```

`internal/platform/moduleboundary` 用 `go list -deps` 断言：业务树之间互不依赖、平台层不依赖业务树，并且只有 `cmd/filesrv` 与 `cmd/storage-init` 依赖平台 `blobstore` 或 AWS SDK。

## filesrv 的 RPC

`filesrv.v1.FileService`（调用者必须是 BFF）：

| RPC | 行为 |
| --- | --- |
| `PrepareUpload` | 按命名空间（`tripmap`、`timeline`）的策略校验类型、大小与每小时配额，返回 `file_ref`、签名 PUT 地址与必须回放的头；幂等键相同且内容相同返回原预留，内容不同返回 `already_exists` |
| `AbortUpload` | 业务拒绝预留时的尽力补偿：释放 pending 预留并删除 staging 对象 |
| `CompleteUpload` | 锁定文件行后校验对象，按策略重新编码及生成缩略图并写入规范 key；文件就绪与认领同事务提交，并发重试复用已经写入的结果 |
| `IssueDownloadURL` | 仅所有者可取，返回短时 GET 地址 |
| `IssueAuthorizedDownload` | 匿名方法，仍要求 BFF 签名；文件必须有认领；用于共同旅行成员与公开分享页（业务服务已先完成授权） |
| `ReleaseClaim` / `BatchReleaseClaims` | 释放认领；未知文件或认领视为成功，调用方可以任意重试 |
| `ListClaims` | 分页列出认领，供 BFF 调用业务服务的 `HasMediaClaim` 对账 |

`filesrv.v1.AccountCleanupService.DeleteAccountData` 删除一个用户的全部文件。`filesrv.v1.SystemService.GetStatus` 与 `/readyz` 检查 PostgreSQL 与 S3。

## 编排（山海足迹，Timeline 同构）

| 流程 | 顺序 | 失败补偿 |
| --- | --- | --- |
| 预签名 | `filesrv.PrepareUpload`（幂等键为 `upload_id`）→ `tripmap.ReserveMedia` | 业务拒绝时不交付签名地址，未使用的预留由 filesrv 到期回收。冲突重放不取消原上传 |
| 确认 | `tripmap.GetMediaForComplete`（已就绪直接返回）→ `filesrv.CompleteUpload`（`consumer=tripmap`，`consumer_ref`=媒体公开引用）→ `tripmap.ConfirmMediaReady` | 业务因并发删除拒绝确认时，经 outbox 释放这条认领。Timeline 回收站拒绝确认，但保留认领供恢复后使用 |
| 本人读取 | `tripmap.AuthorizeMediaRead` → `filesrv.IssueDownloadURL` | — |
| 共同旅行读取 | `tripmap.AuthorizeSharedTripMediaRead` → `filesrv.IssueAuthorizedDownload` | — |
| 公开分享页照片 | `tripmap.ResolveSharePhoto`（令牌、限流、句柄）→ `filesrv.IssueAuthorizedDownload` → `302`（`Cache-Control: no-store`、`Referrer-Policy: no-referrer`） | — |
| 删除 | 业务在一个事务里关闭访问、写回执，回执响应携带需要释放的 `file_ref` → BFF `file_release_outbox` | 重放同一删除返回同样的释放列表，outbox 重试直至成功 |

`file_release_outbox`（BFF 数据库）按 `(file_ref, consumer, consumer_ref)` 唯一，先持久化再投递：租约 2 分钟、每批 50 条、指数退避 5 秒到 1 小时。投递失败不影响业务响应。

## 不变量

- **零数据丢失**：`CompleteUpload` 先认领后确认。认领存在时文件不会被清理；业务因并发删除拒绝确认时，BFF 释放认领，文件随即进入清理。
- **不留永久孤儿**：未确认的 pending 预留在上传窗口加 1 小时宽限后被回收；staging 对象由清理队列和存储桶的 `filesrv-staging` 生命周期规则兜底；已删除文件的行保留 30 天供重试后清理。
- **账号注销不留文件**：`DeleteAccountData` 与删除文件行、写清理队列同事务；对象由队列最终删除，存储不可用不会让注销停在“删除中”，也不会丢对象。
- **崩溃后继续清理**：BFF 周期性分页读取认领。业务明确报告同一 `consumer_ref` 和 `file_ref` 的附件已删除或不存在时，BFF 通过 outbox 释放认领。业务不可用时保留认领；pending 行与回收站中的附件继续持有认领。即使删除的响应丢失或 BFF 未能入队，也无需客户端重放。

## 数据库

- `filesrv` 有自己的 PostgreSQL 数据库（`migrations/filesrv/`，Atlas 校验和）：`files`、`file_claims`、`file_cleanup_objects`。清理队列只含不透明 key，不含用户标识。
- `migrations/tripmap/20261129050000_tripmap_file_refs.sql` 与 Timeline 的对应迁移把对象/上传/缩略图 key 列替换为 `file_ref`，删除 `media_cleanups` / `timeline_cleanup_objects`。破坏性语句带 `-- reviewed-destructive:` 审查标记，并在媒体表仍有行或旧清理队列非空时 `RAISE EXCEPTION`（“线上没有附件数据”被当作迁移要验证的前提，而不是假设；队列非空时先用旧版本排空）。
- Timeline 与 Tripmap 共用数据库，所以这两组迁移加入 `internal/platform/migrations/shared.go` 的共享计划（共 19 个阶段），顺序固定，探测按后缀判断，`cmd/migrate-shared` 一次执行。

## 配置与部署

- 只有 `config.filesrv.example.yaml` 有 `storage` 与 `store.s3`；`config.tripmap.example.yaml` 与 `config.timeline.example.yaml` 没有。
- `cmd/storage-init`（随 `filesrv` 镜像发布，入口 `/storage-init`）创建存储桶、浏览器 PUT/GET CORS（规则 ID `filesrv-upload`）和 staging 过期（规则 ID `filesrv-staging`）；服务启动时从不改动存储桶。
- BFF 的 `upstreams.filesrv` 与 `grpc.services.filesrv` 必填，`filesrv` 是 `auth.account_cleanup` 的必选项且排在业务产品之后。
- 公开分享页的 `Content-Security-Policy` 默认 `img-src 'self' data: blob:`，照片重定向到签名地址后需要 `share.file_origin`（存储或其前面的 CDN 的 origin）放行。

## 后果

- 公开 CDN 读取（`storage.cdn_domain`）被删除：所有读取都是短时签名地址，退出共同旅行、解除好友、撤销分享或删除照片后，已发出的地址最多还能使用到过期（默认 5 分钟）。
- `bff.tripmap.v1` 与 `bff.timeline.v1` 的读取响应不再携带 `data` 字节，改为 `url` 与 `expires_at`；两个前端同步使用 URL 读取。
- 增加一个服务和一个数据库的运维面，换来存储凭据只出现在一个地方、图片处理与清理只实现一次、新的业务服务以一个命名空间接入。

## 补充：系统制品与用户附件隔离（kongken/mono#138）

filesrv 同时保存**平台制品**（目前只有 flight 机场目录快照 `flight_airport_catalog`），但它们不是用户附件：没有所有者、`file_claims`、用户配额与清理队列，使用独立的表（`system_artifacts`、`flight_catalog_snapshots`、`system_artifact_pointers`、`system_artifact_events`）和独立对象前缀 `system-artifacts/`，用户的 claim、账号删除与图片处理路径读不到也删不到它们。只有 BFF 以发布身份（`release:<id>` + `platform-release` 角色）调用的 `SystemArtifactService` 能写入或读取；业务服务（包括 flight）仍然不持有 S3 凭证、不 import filesrv 客户端，由 BFF 把某个版本流式送到 flight 自己的受保护 RPC。详见 [目录快照的受控发布与回滚](../flight/catalog-release.md)。
