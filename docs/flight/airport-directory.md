# 全球机场目录索引与分页查询（flight，第二阶段）

`internal/flight/airportdir` 与 `flight.v1.AirportDirectoryService` 实现 [#161](https://github.com/kongken/mono/issues/161)：把 [#159 的 OurAirports 全量离线版本](ourairports-offline.md) 载入 flight 服务的**只读内存索引**，通过内网签名 gRPC 提供过滤、有界稳定分页与按源 ID 查详情。**只是后端内网能力**：没有公网 BFF 路径、前端、S3/filesrv 或定时采集；默认不配置即完全关闭；合并 PR 不启用任何线上数据。本文描述默认的内存快照后端；可显式启用的 PostgreSQL 只读后端（同一契约、响应一致）见 [PostgreSQL 存储与只读查询后端](airport-directory-postgres.md)。

记录在目录里、甚至被源标为“有定期航班”，都**不代表**存在航线或某日有直飞。既有 20 站试点目录（`AirportService`）、航司查询与 #158 的周边机场不变，也不读取这个目录。

## 数据交接：产物格式，不是导入代码

读取方只依赖导入器发布的**版本目录**（`manifest.json`、`report.json`、三份 `*.ndjson`），不 import 导入器：`internal/flight/airportdir` 只用标准库，`cmd/flight` 不链接 `internal/flight/ourairports`（`make check-import-boundaries` 里的 `TestAirportDirectoryReadsTheArtifactOnly` 与既有 `TestOurAirportsIsStandalone` 固定这一点）。格式漂移会在加载时失败，而不是悄悄丢列。测试夹具由真实导入器生成（`airportdirtest`），所以测的是导入器真实写出的字节。

加载（一次，启动时）要求全部通过，否则整个版本不使用：

- manifest 是 `ourairports_offline` 版本 1，没有未知字段，三张表与输出文件名完全对应，输出摘要是 64 位小写十六进制，下载日期是 `YYYY-MM-DD`；
- manifest 与四个数据文件（三表加 `report.json`）都必须是目录内的普通文件：符号链接（即使指向同样字节的原件）、FIFO、套接字、设备、目录在**打开前**按 `Lstat` 拒绝，打开后再核对同一文件（防止检查后被替换）；访问限定在版本目录内（`os.Root`，目录本身可以是符号链接）。Unix 上以非阻塞方式打开，所以没有写者的 FIFO 不会挂住启动；所有平台上单个文件的打开与读取另有 30 秒上限（超时只使该版本不可用）。读取总量不超过 `airport_directory.max_bytes`（默认 256 MiB，与试点快照的 32 MiB 上限无关），每个文件的实际 SHA-256 等于 manifest 的记录；
- `report.json` 是同格式、`status: ok`，每表 `complete`、无坏行，且行数等于实际解析的记录数；
- 每行是恰好带全部登记字段的单个 JSON 对象（缺键、`null`、未知键、同一行多个值都拒绝），`id` 是规范正十进制 uint64，严格升序、无重复，每表非空。

快照身份是 **manifest.json 实际字节的 SHA-256**（manifest 记录所有数据文件的摘要，所以它固定整个版本）；响应还带三表的来源 URL、许可、下载日期、输入/输出摘要与行数。没有虚构的上游版本号或生成时间。

## 配置与状态

```yaml
# config.flight.yaml，可选；示例见 config.flight.example.yaml
airport_directory:
  path: ~/data/ourairports-versions/2026-12-14-v1   # 一个版本目录
  max_bytes: 268435456                              # 可选，读取上限
```

| 状态 | 条件 | 查询 | `GetDirectoryInfo` |
| --- | --- | --- | --- |
| 未配置 | 没有 `path` | `FAILED_PRECONDITION` | `NOT_CONFIGURED` |
| 不可用 | 已配置，但版本缺失/损坏/摘要或格式不符 | `UNAVAILABLE`，不返回任何空结果或部分数据 | `UNAVAILABLE` |
| 就绪 | 全部校验通过 | 正常 | `READY` 加快照信息 |

**全量目录的任何问题都不拖累老服务**：加载失败只写日志（含原因与路径），服务照常启动，试点机场、航司与 `/readyz`、`SystemService.GetStatus` 的依赖列表（仍只有 `airport_catalog`，及已配置时的 `airline_catalog`）完全不变。启动时只加载一次，换版本要重启，没有热更新、定时同步或回滚机制；离线版本本身不可变，回滚是把 `path` 指回旧版本目录并重启，关闭是删除 `airport_directory` 并重启。

## 契约（`proto/flight/v1/directory.proto`）

三个方法都标记 `anonymous`（与既有机场/航司方法一致：每次仍验证受信 BFF 签名、方法绑定和 `aud=flight`，不需要用户 subject；无凭证或错受众是 `UNAUTHENTICATED`）。HTTP 仍只有 `/ping` 与 `/readyz`。

**`SearchDirectoryAirports`**：

- `scope`：缺省或 `PASSENGER` 是**默认旅客范围**——源 `scheduled_service` 为 `yes` 且 `type` 是 `large_airport`、`medium_airport` 或 `small_airport`（[#161 澄清](https://github.com/kongken/mono/issues/161#issuecomment-7709224656)）；`ALL` 是快照的每一条记录（关闭机场、直升机场、水上机场、气球机场及其他类型、无 IATA/ICAO 的记录都在，不删除）。默认范围条数随快照变化，不是固定值；官方 2026-12-14 样本观测为 4,138 条（脚本独立重算一致；此前“有定期航班且未关闭”的宽口径为 4,332，其中多出的 105 个直升机场与 89 个水上机场现在只在 `ALL` 里）。
- 过滤（可组合，都是精确或有界匹配）：`query`（名称或 `municipality` 的大小写不敏感子串，折叠空白，不做重音折叠，≤100 字符）、`country_code`（`iso_country`）、`region_code`（`iso_region`，如 `US-CA`）、`airport_types`（源 `type` 集合，≤10 个）、`code` 加 `code_field`（缺省比较 IATA、ICAO 与源 `ident`；也可单选 IATA、ICAO、IDENT、GPS、LOCAL，大小写不敏感）。**GPS 与本地代码不会被当作 ICAO**：只有显式选择 `GPS`/`LOCAL` 才比较它们。同一代码对应多个机场时，**全部**作为候选按同一顺序返回，不选第一条。
- 排序是（折叠名称，源 ID 数值）——全序且在一个快照内稳定。`page_size` 缺省 50、上限 100（更大被调低），负数 `INVALID_ARGUMENT`；单次响应绝不回传整表。`total_matches` 是整个查询的匹配数。
- `page_token` 编码快照 ID、规范化后的查询指纹和续读位置。判定顺序固定：先看结构（无法解码、缺少或为 `null` 的键、负位置）——不合法是 `INVALID_ARGUMENT`（缺失的位置不会被当成 0，显式 `0` 合法）；结构合法后看快照与查询——来自另一个快照，或查询条件（含范围）变了，是 `FAILED_PRECONDITION`，要求不带令牌重新开始（不论该令牌的位置在新快照里是否存在）；同一快照与查询下位置超出范围才是 `INVALID_ARGUMENT`。所以不会漏项或重复。`page_size` 可以在翻页时更改。最后一页没有 `next_page_token`（刚好整除时不会多一页空页）。

**`GetDirectoryAirport`**：按规范十进制 `source_id` 取一条，任意范围；非规范 ID 是 `INVALID_ARGUMENT`，快照里没有是 `NOT_FOUND`。

**`DirectoryAirport`** 保留源的 19 个字段（全是字符串，`""` 表示源无值，不含默认坐标、时区、网址核实或其他猜测），另有：`in_default_scope`；`country_name`、`region_name`（仅当代码在国家/行政区表里**恰好**匹配一行时填充，多匹配或无匹配留空）。源 ID 是稳定身份，IATA/ICAO 可空。

所有响应带 `DirectoryInfo`：格式与版本、`snapshot_id`、记录数、默认范围记录数、三表来源信息。

## 官方规模冒烟（2026-12-14，本地一次观测）

输入：官方 `airports.csv` / `countries.csv` / `regions.csv`（下载响应 Last-Modified `Mon, 14 Dec 2026 02:53:59 GMT`，与 #160 的样本字节大小一致：12,781,953 / 24,583 / 485,265），三表输入摘要分别为 `accb930f…9476`、`2a9dbee6…c639`、`76831f7b…3df5`，下载日期显式传入 `2026-12-14`。用 `flight-import-ourairports` 导入得到版本 `2026-12-14-v1`，快照 ID（manifest SHA-256）`04a49155c1e72c6186cef1ac6f6efea8c12d8d277e98fc808b90bd06f99e07d8`，**86,529 / 249 / 3,987** 行，airports.ndjson 34,914,141 字节。默认范围 **4,138**（大/中/小型机场且源标定期航班）。开发机 AMD Ryzen 7 7735HS，16 线程，Go 1.27，一次观测，不是承诺：

| 项目 | 结果 |
| --- | --- |
| 加载（读取 + 摘要校验 + 严格解析 + 建索引） | 约 0.63–0.66 s，4.06M 次分配 |
| 驻留堆（GC 后，`HeapAlloc` 增量） | 约 62 MiB |
| 真实 `cmd/flight` 进程 RSS | 不配置目录 28.6 MiB；配置后稳态约 94 MiB（+66 MiB），加载瞬间峰值（`VmHWM`）约 175 MiB |
| 查询（单次，`-benchtime=200x`） | 按 IATA 0.25 µs…按源 ID 0.15 µs；默认范围分页 0.29 ms；全范围 0.33 ms；国家 US 0.43 ms；名称子串（默认范围）0.42 ms；名称子串全范围/无命中 3.5–4.0 ms |
| 默认范围走完全部页（100 条/页，42 页） | 约 12 ms，约 0.28 ms/页 |
| 响应大小（经 gRPC 服务层） | 默认范围 50 条 13.6 KB，100 条 26.6 KB；全范围 100 条 16.5 KB；单条查询约 1.3 KB |
| gRPC 端到端 | 全范围以 100 条/页走完 866 页，恰好 86,529 条且无重复（`TestOfficialSampleOverTheWire`） |

搜索示例（官方样本）：`code=HKG` 得 1 条 `VHHH`；`query=tokyo` 默认范围 1 条、全范围 577 条（总数大，只返回一页）；`country_code=JP` 默认范围 85 条；`region_code=US-CA` 全范围 2,431 条；无命中是空页加 `total_matches=0`。

复现（全量文件不进仓库，不依赖 CI）：

```sh
mkdir -p ~/data/ourairports-oz/versions
go run ./cmd/flight-import-ourairports -airports ~/data/ourairports-oz/airports.csv \
  -countries ~/data/ourairports-oz/countries.csv -regions ~/data/ourairports-oz/regions.csv \
  -retrieved-at 2026-12-14 -output ~/data/ourairports-oz/versions/2026-12-14-v1 > /dev/null
export AIRPORTDIR_VERSION=~/data/ourairports-oz/versions/2026-12-14-v1
go test ./internal/flight/airportdir -run TestScaleReport -v        # 加载、内存、各类查询耗时与响应大小
go test ./internal/flight/airportdir -run xxx -bench . -benchmem    # 基准
go test ./internal/flight/app -run TestOfficialSampleOverTheWire -v # 经 gRPC 走完全部分页
```

未设置 `AIRPORTDIR_VERSION` 时这些用例自动跳过。

## 测试

自动化全部离线、使用合成夹具（真实导入器生成）：

- `go test ./internal/flight/airportdir/...`：默认/全量范围（默认只含大/中/小型且源标定期航班；关闭、直升机、水上基地、无代码记录可被显式查到）、国家/行政区/代码/类型/文本组合条件取交集（含候选少于代码候选的负例、正例与分页）、同码不同 ID 返回多个候选、GPS/本地代码不冒充 ICAO、各过滤项与折叠规则、名称并列按 ID 排序、不同页大小下分页完整且与一次性结果一致、令牌绑定快照与查询（过期/格式错误；缺失或 null 的位置、跨快照的任意位置、判定顺序）、规范 ID 查询、损坏版本（改字节、截断、缺文件、坏 manifest、符号链接与 FIFO（含检查后被替换）、打开超时、未知/缺失字段、`null`、非规范/重复/乱序 ID、坏报告、行数不符、超出读取上限、非普通文件）、快照 ID 随内容变化。
- `go test ./internal/flight/app`：未配置时目录方法 `FAILED_PRECONDITION` 而试点查询/就绪/航司不变；摘要损坏、缺失、空目录时目录 `UNAVAILABLE` 而老服务照常（启动不失败）；经 gRPC 的范围、候选、详情、分页走完、跨快照与跨查询令牌、输入校验、页大小上限、凭证规则、HTTP 仍只有两条路由。
- `go test ./internal/flight/config`、`make check-import-boundaries`、`buf lint --path proto/flight`。

## 当前限制与后续

- 只读本地目录、启动加载一次；没有热更新、按需切换版本（需要版本切换用 [PostgreSQL 后端](airport-directory-postgres.md)）、S3/filesrv 发布。BFF 与前端的接入见 [BFF](../bff.md#匿名全球机场目录flight) 与 [机场查询 Web](web.md#机场入口一个-tab两种来源运行时发现)（页面在运行时用 `GetDirectoryInfo` 发现，没有构建开关；两种后端对 BFF 与页面完全一样）。`internal/flight` 镜像会带上本包，但镜像里没有任何机场数据，目录需运维挂载并配置路径；**不要**把版本目录当作试点快照发布到 `catalog.max_bytes`（32 MiB）通道，那个上限没有改动。
- 默认范围只含源标定期航班的大/中/小型机场；定期航班标记是源的声明，没有核实，不代表某日有直飞。直升机场、水上机场等需用 `scope=ALL`（可加 `airport_types` 限定类型）才能查到。
- 名称搜索是简单子串匹配：没有相关度、拼音或重音折叠；全范围子串搜索是线性扫描（样本约 4 ms），没有倒排索引。`total_matches` 每次都要完整扫描一次候选。
- 数据质量问题（缺代码、代码冲突、`local_code` 不唯一、未分配行政区等）原样保留，只在导入报告里诊断；本服务不修复、不选择。
- 后续：在受控预览环境验证与 20 站入口并存且可关回（清单见 [机场查询预览](preview.md#全部机场目录预览与上线前置条件)）；最后才考虑生产切换。
