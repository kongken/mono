# 全球机场目录的 PostgreSQL 存储与只读查询后端（flight，第一阶段）

实现 [#169](https://github.com/kongken/mono/issues/169) 的第一阶段：把 [#159 的 OurAirports 全量离线版本](ourairports-offline.md) 校验后**批量导入 PostgreSQL**，作为独立版本保存；经事务发布/回滚指针切换；并为 `flight.v1.AirportDirectoryService` 增加一个**需显式启用的只读查询后端**。

**默认行为不变**：不配置即仍是 [内存快照后端](airport-directory.md)；既有 gRPC/proto/BFF/Web 契约一字未改；本阶段不接 BFF 与前端（之后的接入见“当前限制”一节）；本 PR 不创建、不迁移任何线上数据库，也不切换任何环境。数据库不可用只让目录方法返回 `UNAVAILABLE`，不影响试点机场、航司、`/readyz` 与启动。机场记录（即使被源标为“有定期航班”）不代表存在航线。

## 总览

```text
离线版本目录 ──flight-airportdb import──▶ 数据库中的独立版本（不被服务读取）
                       │
          flight-airportdb publish / rollback（单事务切换“当前版本”指针 + 审计）
                       │
flight 服务（backend: postgres，只读登录）──每个请求解析当前版本──▶ 与快照后端逐字节一致的响应
```

| 组件 | 位置 | 权限 / 链接关系 |
| --- | --- | --- |
| 迁移 | `migrations/flight/*.sql`（`atlas.sum` 校验） | 库所有者执行；不自动运行 |
| 角色示例 | `migrations/flight/roles.sql.example` | 非迁移，不在 `atlas.sum`；库所有者执行一次 |
| 导入/发布/回滚 | `internal/flight/airportdbimport` + `cmd/flight-airportdb` | 只有该命令链接；用导入登录 |
| 只读读取 | `internal/flight/airportdb` | `cmd/flight` 链接；用只读登录；包内**没有任何写 SQL** |
| 严格产物读取与排序规则 | `internal/flight/airportdir`（只用标准库） | 两个后端共用同一份分页令牌、折叠与排序实现 |

`make check-import-boundaries`（`TestAirportDatabaseSeparatesReadAndWrite`）固定：`cmd/flight` 不链接 `airportdbimport` 与 `ourairports`；`airportdb` 不 import 写入包、不含 `INSERT/UPDATE/DELETE/TRUNCATE/ALTER/DROP/CREATE` 等写 SQL；其他命令不链接数据库代码。

## 数据模型（`migrations/flight/20261217000100_airport_directory.sql`）

表名统一 `flight_directory_` 前缀，所有数据表按 `version_id` 隔离（一个版本一套行，互不覆盖，导入从不改旧版本）。

| 表 | 内容 |
| --- | --- |
| `flight_directory_versions` | 一个已导入版本：`snapshot_id`（唯一）、manifest/report 原文、行数与默认范围行数、导入时间 |
| `flight_directory_countries` / `_regions` | 参考表，保存全部登记字段（源字符串原样） |
| `flight_directory_airports` | 机场：全部源字符串字段 + 派生列（`rank`、`in_default_scope`、`name_fold`、`city_fold`，以及可为 NULL 的大写 `*_key`：国家、行政区、IATA、ICAO、ident、gps、local） |
| `flight_directory_active` | 单行“当前发布版本”指针（`CHECK` 保证只有一行） |
| `flight_directory_publications` | 发布/回滚的追加式审计：动作、版本、`previous_version_id`、操作者、时间 |

数据库自己强制的规则（不只靠导入代码）：`snapshot_id = encode(sha256(convert_to(manifest,'UTF8')),'hex')`（快照身份就是 manifest 字节摘要，与内存后端相同）；`id > 0`、`rank >= 0`；`in_default_scope` 必须等于“`scheduled_service='yes'` 且类型为 large/medium/small airport”；`(version_id, rank)` 唯一。`rank` 是在“折叠后名称、再按数值 ID”排序下的位置，分页令牌 `{snapshot, 查询指纹, after-rank}` 与内存后端完全相同。

索引都带 `version_id` 前缀，且为部分索引：默认范围 rank、国家+rank、行政区+rank、IATA/ICAO/ident/gps/local 的 key+rank。文本子串搜索（名称/城市）没有索引，是对候选集的线性扫描（见限制）。

## 权限：导入写、运行读

`migrations/flight/roles.sql.example`（库所有者执行一次，可重复）创建两个 **NOLOGIN 组**，再把真实登录加入其中一个：

| 组 | 权限 | 谁用 |
| --- | --- | --- |
| `flight_directory_reader` | 只对 5 张读表 `SELECT`（含 `active`），不含审计表 | flight 服务 |
| `flight_directory_importer` | 数据表 `SELECT/INSERT`，`active` 额外 `UPDATE`，审计表 `INSERT/SELECT`，`EXECUTE flight_directory_analyze()`；**无** `DELETE/TRUNCATE/ALTER` | `flight-airportdb` |

```sql
CREATE ROLE flight_directory_reader_app LOGIN PASSWORD '…' IN ROLE flight_directory_reader;
CREATE ROLE flight_directory_import_job LOGIN PASSWORD '…' IN ROLE flight_directory_importer;
```

服务连接还会要求 `default_transaction_read_only=on` 与 `statement_timeout`，所以即便被误授写权限，会话仍只读。`flight_directory_analyze()` 是 `SECURITY DEFINER`（`search_path` 固定，`REVOKE ... FROM PUBLIC`，只授予导入组）：导入登录不是表所有者，无法直接 `ANALYZE`；没有新鲜统计时规划器会选错计划（实测满范围首页约 70 ms 对比约 3 ms）。

## 运维流程（runbook）

前提：版本目录已由 `cmd/flight-import-ourairports` 生成。以下都只在运维手工执行，**部署、生产库创建与迁移不在本 PR 内**。

```bash
# 0. 一次性：库所有者应用迁移与角色（也可用 atlas：atlas migrate apply --dir file://migrations/flight）
psql "$OWNER_DSN" -f migrations/flight/20261217000100_airport_directory.sql
psql "$OWNER_DSN" -f migrations/flight/roles.sql.example

# 1. 导入：整版本在一个事务里，失败什么都不留；不改变任何正在提供的数据
export FLIGHT_DIRECTORY_IMPORT_DSN='postgres://flight_directory_import_job:…@db/flight'   # 或 -dsn-file
flight-airportdb import  -version ~/data/ourairports-versions/2026-12-14-v1

# 2. 查看已存版本与当前发布
flight-airportdb status

# 3. 发布（单事务切换指针 + 审计；发布前再次校验该版本完整性）
flight-airportdb publish  -snapshot <manifest 的 sha256> -actor alice

# 4. 回滚到上一发布版本（再回滚一次则切回，即“切换”）
flight-airportdb rollback -actor alice
```

- DSN 只能来自 `-dsn-file` 或 `FLIGHT_DIRECTORY_IMPORT_DSN`，不是命令行参数（不出现在进程列表）。输出 JSON；退出码 0 成功、1 失败、2 用法错误。
- **导入**：先严格加载并校验版本目录（与内存后端同一加载器：摘要、格式、行数、报告），再 `INSERT ... ON CONFLICT (snapshot_id) DO NOTHING`，用 COPY 批量写入，核对各表行数与 rank 连续性后提交。任何一步失败整个事务回滚，不留半个版本。重复或并发导入同一快照是幂等的（已存在的版本会被重新校验后返回）。导入结束执行 `flight_directory_analyze()`（失败会明确报告，不会假装成功）。
- **发布/回滚**：持 `pg_advisory_xact_lock`，重新校验目标版本（行数、rank、默认范围、摘要；缺行/损坏的版本拒绝发布），在同一事务里改指针并追加审计行。已是当前版本的发布是空操作；回滚使用最新审计行的 `previous_version_id`；没有可回滚版本时返回明确错误。
- **服务端切换无需重启**：读取方每个请求解析一次当前版本，同一请求（以及带令牌的翻页，令牌绑定快照）始终读同一版本；翻页途中发生切换时，旧版本的令牌得到 `FAILED_PRECONDITION`（令牌属于另一个快照，需重新开始），不会混合两个版本的结果。
- 建议顺序：导入 → `status` 核对行数 → 先在预览环境以只读登录跑 `backend: postgres` 验证 → 发布。回退是 `rollback`，或把服务配置改回 `backend: snapshot` 并重启（内存后端不依赖数据库）。

## 服务配置（显式启用）

```yaml
# config.flight.yaml
airport_directory:
  backend: postgres                  # 默认 snapshot；只有明确写 postgres 才连数据库
  postgres:
    dsn_file: /run/secrets/flight-directory-dsn   # 与 dsn 二选一（必须恰好一个）；启动时读取一次
    max_conns: 4                     # 连接池上限，默认 4
    query_timeout: 5s                # 单个请求内所有数据库操作的上限，默认 5s
```

`backend: postgres` 与 `path`/`max_bytes` 互斥；不写 `backend` 却写了 `postgres`、DSN 缺失或同时给两个，配置加载失败（这是配置错误，不是数据库故障）。随仓库的 `config.flight.example.yaml` 保持 `snapshot` 默认，示例里的 postgres 块是注释。DSN 不会写入日志或错误信息（pgx 会脱敏）。

## 故障隔离与错误语义

| 情况 | 目录方法 | 其他（试点机场/航司/`/readyz`/启动） |
| --- | --- | --- |
| 未配置目录 | `FAILED_PRECONDITION`（与之前相同） | 不变 |
| 数据库不可达/超时/无权限/schema 未迁移/DSN 文件不可读 | `UNAVAILABLE`，不返回空结果或部分数据 | **不受影响**，不阻止启动，不进入就绪判定 |
| 数据库可用但还没有发布版本 | `UNAVAILABLE`（含明确原因） | 不受影响 |
| 调用被取消 | `Canceled` | — |

校验顺序不变（先校验入参，再判断状态）。故障日志限频（同类问题每 10 秒最多一条）。连接池恢复后无需重启即可恢复服务（测试覆盖）。

## 与快照后端的一致性

同一份版本目录、两个后端，对同一请求产生**相同的响应**：测试用 `proto.Equal` 逐字段比较（包括分页令牌）。覆盖：夹具查询与分页走完（页大小 1/5/17/100）、600 条随机组合查询（国家/行政区/代码/类型/文本/范围，含空结果与多页）、按 ID 详情、总数、候选规则（GPS/本地码不冒充 ICAO）。变异检查：故意破坏默认范围过滤、GPS key 列、国家 `HAVING` 子句，都会使一致性测试失败。

## 规模数据（官方 2026-12-14 样本，本机一次实测）

环境：我自己启动的 PostgreSQL 17.12（本地、共享机器、未调优，沙箱无 Docker）；CI 使用 `postgres:17-alpine`。数据：86,529 个机场（默认范围 4,138）、249 国家、3,987 行政区。以下是中位数，不同次运行会有波动。

| 步骤 | 实测 |
| --- | --- |
| 命令 `import` 总耗时（加载并校验 ≈1.0–1.2 s，转换+COPY+校验 ≈2.5–2.9 s，含 ANALYZE） | 4.4–4.8 s（3 次），进程峰值 RSS ≈180 MiB |
| 重复导入同一快照（只校验） | ≈1 s |
| 发布（含事务内重新校验） | 29–47 ms |
| 存储 | 机场表 ≈20.3 MiB，索引 ≈24.3 MiB（全部目录表含索引约 45.8 MiB）；最大索引：`ident_key` 5.1、`region_rank` 4.4、`country_rank` 3.5、唯一约束 `(version_id, rank)` 3.5、主键 2.6、`gps_key` 2.3、`local_key` 1.7 MiB |

首页（50 条）查询，每条都与快照后端结果相同：

| 查询 | 中位数 |
| --- | --- |
| 默认范围 | ≈4 ms |
| 全范围 | ≈2.8 ms |
| IATA `HKG` / ICAO `VHHH` | ≈0.8 ms |
| 文本 `tokyo`（默认范围）/ `international` | ≈7 / ≈4 ms |
| 国家 `JP`（默认范围）/ 行政区 `US-CA`（全范围） | ≈4 / ≈2.6 ms |
| 国家 `US`（全范围）/ `US` + 直升机场（全范围） | ≈23 / ≈24 ms |
| 文本 `tokyo`（全范围，线性扫描）/ 无命中文本（全范围） | ≈54 / ≈27 ms |
| 按 ID 详情 | ≈1.2 ms |

完整走完：默认范围 42 页（≈3.7 ms/页），全范围 866 页（≈4.7 ms/页），每页与快照后端一致。

复现：`AIRPORTDIR_VERSION=<官方版本目录> FLIGHT_TEST_POSTGRES_DSN=… go test ./internal/flight/airportdb -run TestScaleReport -v`（没有该变量会跳过）。

## 测试

数据库测试需要 `FLIGHT_TEST_POSTGRES_DSN`（指向**可丢弃的**实例；每个测试在随机 schema 里应用迁移与角色示例并在结束时删除）；未设置时跳过，`make test` 仍可离线运行。CI 的 `flight-db` 任务用 `postgres:17-alpine` 运行并检查关键用例必须 PASS、没有因缺库而被跳过。

- `go test ./migrations/flight`：`atlas.sum` 与迁移一致、角色文件不在 `atlas.sum`、只读组只被授予 `SELECT`、任何组都没有 `DELETE/TRUNCATE`、迁移可应用，且数据库自己拒绝：非 manifest 摘要的 `snapshot_id`、重复快照、默认范围计数大于总数、默认范围标记与类型/定期航班不符、`id<=0`、重复 id/rank、负 rank、未知版本的行或指针、第二个指针行。
- `go test ./internal/flight/airportdbimport`：导入与独立版本（不发布）、幂等、触发器注入失败后不留版本且保持原发布、并发导入同快照只写一次、发布/回滚/再回滚、5 种受损版本（缺行、坏 rank 等）永不发布、并发发布历史一致、导入/只读登录权限分离、`flight_directory_analyze()`（`reltuples` 等于机场数）。
- `go test ./internal/flight/airportdb`：与快照后端的一致性（见上）、版本切换时运行中的视图保持一致、尚未发布、数据库宕机、慢查询超时、只读连接池。
- `go test ./internal/flight/app`：经 gRPC 的 `proto.Equal` 一致性、发布/回滚后无需重启即切换、切换期间并发走页永不混合版本、数据库故障（宕机、无发布、未迁移、DSN 缺失/不可用）不影响老服务与就绪、DSN 文件、恢复。
- `go test ./internal/flight/config`、`make check-import-boundaries`。

## 当前限制与剩余迁移条件

限制：

- 文本搜索是线性扫描（全范围 `tokyo` ≈54 ms，没有 `pg_trgm`/倒排）；`total_matches` 仍需对候选集计数（裸范围用版本已校验的计数，不扫描）。
- 没有旧版本清理（每个版本约 46 MiB，累积由运维手工处理）；回滚只是“与上一发布版本切换”，不是任意版本回退（要回到更早版本，用 `publish -snapshot` 即可）。
- 发布前请确认导入已完成 ANALYZE；DSN/`dsn_file` 只在启动时读取一次，换凭据需重启；分页令牌绑定版本，切换后旧令牌过期。
- 没有热加载快照文件；`backend: postgres` 时 `airport_directory.path` 被禁止。BFF 与页面的接入（对两种后端相同，页面在运行时用 `GetDirectoryInfo` 发现，没有构建开关）见 [BFF](../bff.md#匿名全球机场目录flight) 与 [机场查询 Web](web.md#机场入口一个-tab两种来源运行时发现)；预览与上线前置条件、两种后端的启用与回滚对照见 [机场查询预览](preview.md#全部机场目录预览与上线前置条件)。

剩余迁移条件（**不在本 PR，也不是自动的**）：

1. 创建生产/预览数据库，应用迁移与角色，分发导入/只读两套凭据（Secret，不进仓库）；
2. 导入并核对官方版本，按预览验收脚本验证，再发布；
3. 在受控预览环境经既有 BFF/页面（已接入，见上）验证：入口自动出现、发布与回滚时翻页令牌失效的表现，以及可关回（`backend: snapshot` 或删除 `airport_directory`）；
4. 评估文本搜索在真实流量下是否需要 `pg_trgm`，以及旧版本清理策略；
5. 最后才考虑生产切换。
