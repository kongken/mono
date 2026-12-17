# 试点机场目录导入（flight，离线）

`cmd/flight-import-airports` 把本地的 [OurAirports](https://ourairports.com/data/) `airports.csv` 转成试点机场 JSON，是 flight 业务的第一个程序（需求见 [kongken/mono#134](https://github.com/kongken/mono/issues/134)）。算法在 `internal/flight/catalog`；生成的 JSON 由 [flight 服务](service.md)加载并提供内网查询。

三表全量导入另用 [OurAirports 全量离线导入](ourairports-offline.md) 的独立命令与格式，不替换本页的 pilot / asia 目录，也不被 flight 服务加载。

## 当前已实现

- 只读本地文件：不联网、不连数据库、不读取当前时间；同一输入、机场范围与来源元数据重复运行，输出字节一致。
- 目录只是机场信息：**机场入选不代表存在或当前有直飞航线**，不能用它证明航线。
- 不提交全量 CSV。仓库里只有合成夹具 `internal/flight/catalog/testdata/`（不是上游数据的快照）。

## 获取输入并运行

1. 从 [OurAirports 数据页](https://ourairports.com/data/) 下载 `airports.csv`（该页声明数据为 Public Domain），保存到仓库之外，例如 `~/data/airports.csv`。字段含义见[数据字典](https://ourairports.com/help/data-dictionary.html)。
2. 运行：

```sh
go run ./cmd/flight-import-airports \
  -input ~/data/airports.csv \
  -output airports.pilot.json \
  -snapshot-date 2026-12-08 \
  -retrieved-at 2026-12-08
```

| 参数 | 含义 |
| --- | --- |
| `-input` | 必填，本地 `airports.csv` |
| `-output` | 输出 JSON 路径；省略时写标准输出。只在导入成功后才写入：先写同目录的临时文件，完整写入并同步后原子替换目标文件；任何一步失败都会清理临时文件，已有文件保持原字节。替换已有的普通文件时沿用它原来的权限：临时文件以该文件的权限创建（再经 umask 过滤），从创建起就不比它更宽（例如 `umask 022` 下替换权限为 `0600` 的快照，写入阶段的临时文件也是 `0600`，不会先以 `0644` 存在再收窄），写完后恢复原权限再替换；新建文件按创建时的 umask 取 `0644` 的子集（例如 `umask 077` 下是 `0600`），不会比 umask 允许的更宽，程序不读取也不修改进程的 umask |
| `-preset` | 具名机场范围：`pilot`（`HKG,SZX,CAN,SIN,BKK,TPE`）或 `asia`（pilot 加上 `PEK,PKX,PVG,SHA,KUL,ICN,GMP,NRT,HND,KIX,MNL,SGN,HAN,MFM`，共 20 个）；可与 `-airports`、`-airports-file` 合用（取并集），未知名称退出码为 `2` |
| `-airports` | 逗号分隔的 IATA 代码；三个范围参数（`-preset`、`-airports`、`-airports-file`）都省略时用默认试点范围 `pilot`，输出与以前逐字节相同 |
| `-airports-file` | 每行一个 IATA 代码的清单，支持空行和 `#` 注释；可与 `-airports` 合用（取并集） |
| `-source-version` | 上游版本标识；只在确有依据时填写，否则输出 `null` |
| `-snapshot-date` | 快照所代表的日期（`YYYY-MM-DD`），不知道就不填 |
| `-retrieved-at` | 下载日期（`YYYY-MM-DD`）。取得日期由调用者显式传入，程序不读取时钟 |

退出码：`0` 成功；`1` 请求的机场有错误（不写输出）；`2` 参数或输入文件有问题。警告写到标准错误，同时保存在 JSON 的 `warnings`。

复跑：保留同一份 `airports.csv`、同样的参数；对比输出里的 `source.input_sha256`（输入文件的 SHA-256）即可确认输入是否相同。上游文件每天更新，换了快照就会得到不同的摘要，请同时更新 `-snapshot-date`。

## 输出

顶层字段：`schema_version`（当前 1）、`source`、`timezone_source`、`requested_iata_codes`（排序去重后的请求范围）、`airports`、`warnings`。

`source`：`name`、`url`、`file`、`data_dictionary`、`license`（`Public Domain`）、`license_note`、`version`、`snapshot_date`、`retrieved_at`（后三项未传入时为 `null`，不会编造）、`input_sha256`（实际读入字节的 SHA-256，十六进制）。

`airports` 按 IATA 代码排序，每项：

| 字段 | 来源 |
| --- | --- |
| `source_id` | CSV `id`（OurAirports 机场 ID） |
| `iata_code` | CSV `iata_code`（大写） |
| `icao_code` | CSV 专用 `icao_code` 列；缺失即报错，**不用 `gps_code` 代替** |
| `name` | CSV `name` |
| `service_city` | CSV `municipality`；为空时输出空串并给出警告 |
| `country_code` | CSV `iso_country`（ISO 3166-1 alpha-2，含 `HK`、`TW` 等地区代码） |
| `latitude_deg`、`longitude_deg` | CSV 十进制度数 |
| `timezone` | 已核对的 IANA 时区名；没有核对过的映射时为 `unknown` |

读取规则：按表头名读列（列顺序、行顺序不影响结果，允许 UTF-8 BOM）；表头缺少必需列（`id`、`name`、`latitude_deg`、`longitude_deg`、`iso_country`、`municipality`、`icao_code`、`iata_code`）或有重复列时整次导入失败。只有 `iata_code` 命中请求范围的行才会被校验，其他行即使字段缺失或坐标非法也不影响导入。

## 诊断

这些规则与 [flight 服务](service.md)加载目录时的校验共用同一份实现：导入成功写出的 JSON 一定能被服务加载。请求的机场出现下列错误时，导入整体失败，列出全部错误，不写输出，也不猜测或覆盖：

| 代码 | 含义 |
| --- | --- |
| `airport_missing` | 输入里没有该 IATA 代码的行 |
| `duplicate_iata` | 同一 IATA 代码有多行；列出全部候选 `source_ids`，需要使用者另行处理输入（例如换更干净的快照），程序不挑选（不按类型或是否关闭来猜） |
| `missing_icao_code` | 缺少 `icao_code` |
| `invalid_utf8` | 命中请求的行里，写入输出的列（`id`、`name`、`iso_country`、`municipality`、`icao_code`）或坐标列含有非法 UTF-8 字节。JSON 会把这些字节悄悄变成 U+FFFD，可能让不同的值变得相同，所以拒绝而不是替换；无关行里的坏字节不受影响 |
| `invalid_icao_code` | `icao_code` 非空但不是三到四位字母或数字（例如 `INVALID`） |
| `duplicate_icao_code`、`duplicate_source_id` | 两个请求的机场共用同一 ICAO 代码或源 ID；列出涉及的 IATA 和 `source_ids`，不挑选 |
| `missing_source_id`、`missing_name`、`missing_country` | 缺少对应必需字段 |
| `invalid_coordinates` | 纬度/经度为空、不是十进制数、非有限值或超出范围（纬度 ±90、经度 ±180） |

警告（保留在输出的 `warnings`）：

| 代码 | 含义 |
| --- | --- |
| `unknown_timezone` | 该机场没有已核对的时区映射，或行里的 `iso_country` 与核对时的国家/地区不一致；`timezone` 为 `unknown` |
| `missing_service_city` | `municipality` 为空 |

## 时区映射

`internal/flight/catalog/timezone.go` 是人工核对过的“机场 → IANA 区域”表，对照 [tzdb `zone1970.tab`](https://data.iana.org/time-zones/tzdb/zone1970.tab)（版本 2026f）逐项确认区域存在且包含该机场所在国家/地区：

| 机场 | 国家/地区 | 区域 | `zone1970.tab` 对应行 |
| --- | --- | --- | --- |
| HKG | HK | `Asia/Hong_Kong` | `HK` |
| SZX、CAN、PEK、PKX、PVG、SHA | CN | `Asia/Shanghai` | `CN`（Beijing Time） |
| MFM | MO | `Asia/Macau` | `MO` |
| SIN | SG | `Asia/Singapore` | `SG,AQ,MY` |
| KUL | MY | `Asia/Singapore` | `SG,AQ,MY`（peninsular Malaysia；沙巴与砂拉越是 `Asia/Kuching`，这里不使用） |
| BKK | TH | `Asia/Bangkok` | `TH,CX,KH,LA,VN` |
| HAN | VN | `Asia/Bangkok` | `TH,CX,KH,LA,VN`（north Vietnam） |
| SGN | VN | `Asia/Ho_Chi_Minh` | `VN`（south Vietnam）；越南分在两行，所以按机场而不是按国家分配 |
| TPE | TW | `Asia/Taipei` | `TW` |
| ICN、GMP | KR | `Asia/Seoul` | `KR` |
| NRT、HND、KIX | JP | `Asia/Tokyo` | `JP,AU` |
| MNL | PH | `Asia/Manila` | `PH` |

不由 UTC 偏移或“国家 → 区域”猜测：新增机场前先对照 `zone1970.tab` 核对，再在表里加一行。`testdata/zone1970.2026f.excerpt.tab` 固定了上面用到的行，`TestVerifiedTimezonesMatchZone1970` 逐项检查每个机场的区域存在于对应行且包含该国家/地区。输出的 `timezone_source` 记录来源和版本。

## 测试

全部离线，不依赖实时 CSV：

- `go test ./internal/flight/... ./cmd/flight-import-airports/`：合成 CSV 与 golden JSON（`testdata/pilot.golden.json`、`warnings.golden.json`；用 `go test ./internal/flight/catalog -update` 重写），覆盖 20 个机场与具名范围、每个映射对照 `zone1970.tab` 摘录、正常、行/列乱序与重复运行字节一致、无关坏行、缺机场、重复 IATA、缺 ICAO、非法坐标、未知时区和命令行行为。
- `make check-import-boundaries`：`flight` 已登记为业务目录，`cmd/flight-import-airports` 与 `internal/flight` 不得 import 其他业务目录。

## 当前限制

- 导入程序本身只做导入：没有定时拉取、数据库、BFF、Web、全球同步，没有航线指标（航司目录种子是单独的离线工具，见 [航司目录种子](airline-catalog.md)）；查询由 [flight 服务](service.md)提供。
- 重复 IATA 只报告不解决；OurAirports 里已关闭机场可能与现役机场共用代码，遇到时需要使用者处理输入。
- 时区只覆盖上表 20 个机场；其余机场输出 `unknown`，需要先核对再扩表。机场进入 `asia` 范围不代表该机场有任何航线。
- 上游 CSV 里这些机场的 `iso_country` 必须与核对时的国家/地区一致，否则时区为 `unknown` 并给出 `unknown_timezone` 警告。
- 经纬度原样沿用上游数值（不做重采样或校正）。
