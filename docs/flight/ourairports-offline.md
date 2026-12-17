# OurAirports 全量离线导入（第一阶段）

`cmd/flight-import-ourairports` / `internal/flight/ourairports` 实现 [#159](https://github.com/kongken/mono/issues/159)：读取三份显式给出的本地 CSV，生成独立的 `ourairports_offline` 版本 1。收录输入里的全部机场，包含关闭机场、直升机场、水上机场等；不代表全球实时民航覆盖或航线存在。程序只用 Go 标准库，无网络、服务、数据库、时钟或环境配置依赖。

既有 [pilot / asia 导入器](airport-catalog.md)、20 站目录与 [flight 服务](service.md) 不加载此格式；此命令不会改动它们的目录或发布状态。只读内网查询见 [全球机场目录索引](airport-directory.md)（第二阶段，读取本格式的产物，不 import 导入代码）；版本可由独立命令校验后导入 PostgreSQL 并经事务发布/回滚（见 [PostgreSQL 存储与只读查询后端](airport-directory-postgres.md)，导入器本身仍不连数据库）；S3/filesrv 发布、BFF、Web、定时采集与逐班航班均未实现。

## 获取输入与运行

手动从 [OurAirports 官方下载页](https://ourairports.com/data/) 获取 `airports.csv`、`countries.csv`、`regions.csv`；该页声明数据为 Public Domain，不保证准确性。三表的实际下载地址与 [字段字典](https://ourairports.com/help/data-dictionary.html) 写进 manifest。原始 CSV 和全量生成物放在仓库之外，不提交。

```sh
# 手动下载三份 CSV 到 ~/data/ourairports 后运行；导入命令本身不联网。
mkdir -p ~/data/ourairports-versions
go run ./cmd/flight-import-ourairports \
  -airports ~/data/ourairports/airports.csv \
  -countries ~/data/ourairports/countries.csv \
  -regions ~/data/ourairports/regions.csv \
  -retrieved-at 2026-12-14 \
  -output ~/data/ourairports-versions/2026-12-14-v1 \
  > ~/data/ourairports-quality.json
```

`-airports`、`-countries`、`-regions`、`-output` 必填。输出父目录必须已存在，版本目录必须不存在。`-retrieved-at` 是调用者明确提供的下载日期（`YYYY-MM-DD`）；三表日期不同时，用 `-airports-retrieved-at`、`-countries-retrieved-at`、`-regions-retrieved-at` 分别覆盖。每表都必须有有效日期；不知道就先查明，不以运行日期补齐。没有虚构的上游版本号、快照日期或生成时间。

标准输出始终用于质量报告；参数、文件读取或日期错误不生成报告。结构坏输入仍输出 `status: invalid` 的机器可读报告，退出 2，版本不发布。成功退出 0；输出目标占用、写入/同步/发布失败或标准输出失败退出 1。报告里的 `status: ok` 只说明输入可导入，必须同时检查退出码确认发布成功。

## 离线格式与复跑

每个新版本包含五个文件：`airports.ndjson`、`countries.ndjson`、`regions.ndjson`、`report.json`、`manifest.json`。三表各按数值 `id` 升序；JSON 对象键和报告诊断稳定排序。相同输入字节及日期重复运行到不同的新目录，五个文件逐字节相同。调整 CSV 行/列顺序不改变分表或质量报告，但 manifest 的输入 SHA-256 会按实际字节变化。

NDJSON 每行是一个完整记录，字段与官方 CSV 表头同名。机场的 19 个字段为：

```text
id ident type name latitude_deg longitude_deg elevation_ft continent
iso_country iso_region municipality scheduled_service icao_code iata_code
gps_code local_code home_link wikipedia_link keywords
```

国家表保留 `id code name continent wikipedia_link keywords`；行政区表保留 `id code local_code name continent iso_country wikipedia_link keywords`。

**所有值都是字符串，包括数字；空值统一为 `""`，没有 `null`、默认坐标或猜补。** CSV 按标准库规则解码（包含引号、逗号、换行及 CRLF 处理），支持开头 UTF-8 BOM；不修剪空白、不改大小写，保留坐标的小数文本。空白物理行按 CSV 规则忽略，不算数据记录。表头列顺序任意，必须恰好包含已登记字段；上游增加字段时显式失败，待审核升级格式，避免悄悄丢列。

机场身份是 OurAirports `id`，不是 IATA/ICAO。每表 `id` 必须是规范正十进制 uint64 字符串，不能缺失、重复或带前导零。`ident`、`gps_code`、`local_code`、`iata_code`、`icao_code` 分别保留；GPS 不能代填 ICAO。`home_link` 只是源值，不代表官网已核实；没有时区、航线或已验证状态字段。

manifest 包含 `format`、`schema_version`、`data_dictionary`、`sources` 与 `outputs`。`sources` 按表列出 CSV 文件名、官方下载 URL、`Public Domain` 与条款 URL、显式下载日期、实际输入 SHA-256、NDJSON 文件名及其 SHA-256。`outputs` 给出三份 NDJSON 和质量报告的 SHA-256（小写十六进制）。manifest 不可能包含自身摘要；需要时在外部保存它的 SHA-256。哈希覆盖原始输入字节和实际输出文件字节（含末尾换行），可用 `sha256sum` 独立复核。

## 质量报告与坏行规则

`report.json` 的 `tables` 按表记录 `rows_read`、`rows_retained`、`bad_rows`、`complete` 和每个字段的 `missing`（仅空字符串计缺失）。机场的 `distributions.type` 与 `distributions.scheduled_service` 按原值统计，未知或空值也入分布。`airport_codes` 分别统计 IATA 缺失、ICAO 缺失、都缺、都有、仅 IATA、仅 ICAO。`diagnostic_counts` 是诊断分组数，不是受影响行数；`diagnostics` 给出具体表、字段、值、源 ID 或冲突涉及的全部 ID。

| 分类 | 诊断与处理 |
| --- | --- |
| 可保留的未知 | 任意非身份字段缺失仍保留，由 `missing` 汇总；两种代码同时缺失合法，`type` 与定期航班原值不筛选记录 |
| 待审信号（`warning`） | `code_conflict`：机场 ident/IATA/ICAO/GPS、国家/行政区 code 重复；`local_code_conflict` 只在同一国家内比较；全部保留，不选一条。GPS 和 local 本就不保证全球唯一，信号不等于记录错误 |
| 待审信号（`warning`） | `missing_reference` / `unknown_reference` / `ambiguous_reference`：机场国家、行政区或行政区国家关联缺失、无匹配、多匹配；多匹配不挑选候选；`region_country_mismatch`：机场国家与唯一匹配行政区国家不符；`region_code_mismatch`：行政区 code 与国家及 local_code 不符；`unassigned_region`：源行政区 local_code 是 `U-A` |
| 待审信号（`warning`） | `missing_name`、`invalid_code`（非空 IATA 非三位大写字母、ICAO 非四位大写字母）、`invalid_coordinate`（非空非有限或超范围坐标）、`unknown_scheduled_service`（非 yes/no）。均原样保留，不修复 |
| 致命（`fatal`） | UTF-8 损坏、缺失/重复/空/额外表头、空表、CSV 引号或列数错误、源 ID 非法或重复。整次不发布，不部分成功 |

CSV 或源 ID 坏行在首个错误处停止该表，`complete: false`、`bad_rows` 与诊断的 `record` 明确标记；`record` 是从 1 开始的逻辑 CSV 记录位置，表头为 1。表头/编码坏输入也标记不完整。重复 ID 在完整读取后诊断，故该表仍可能 `complete: true`，但整体 `status: invalid`。其他可读表仍检查；失败报告里的统计可能只覆盖前缀，不能当作完整快照的全量统计。没有静默丢弃坏行后发布的模式。

## 发布、并发与限制

发布只新增版本。先独占创建同级 `.<版本>.lock` 目录，再检查最终路径不存在，在同级私有 `.<版本>.tmp-*` 目录写完五个文件，逐文件同步、关闭并同步暂存目录，最后一次 rename 暴露完整目录。正常失败清理本进程的锁和暂存目录；旧版本保持原字节，目标不会出现半套文件。同一目标的并发导入最多一个成功，已存在的目录、文件或符号链接都拒绝替换。

需要支持原子 mkdir/rename 的本地文件系统。进程被强杀可能留下锁/暂存目录：确认没有活跃写入者后由操作者清理，只重跑到一个新的版本名；程序不擅自解锁。没有 active/current 指针、旧版本清理或发布回滚；也不承诺突然断电后的持久化顺序。处理时会在内存里保留输入、记录和输出，不是流式大数据引擎。

## 验证

全部自动化使用 `internal/flight/ourairports/testdata/` 的六条虚构机场及小型国家/行政区夹具，测试中没有下载：

```sh
go test ./internal/flight/ourairports ./cmd/flight-import-ourairports
go test -race ./internal/flight/ourairports ./cmd/flight-import-ourairports
make check-import-boundaries
make test
make build
make check-docs
```

覆盖字段完整保留、BOM/表头/行序、关闭和非客运类型、两种代码都缺/GPS 不代填、关系异常、重复 ID/编码、摘要复核、坏输入不变更旧版、写入/rename 失败清理与重试，以及六个独立进程并发同目标只一个成功。模块导入守卫要求新命令只依赖该离线包及标准库，既有 flight 服务和工具不能链接它。

### 手动官方规模冒烟（2026-12-14）

开发机手动从上述官方地址下载三表，下载日期均显式传入 `2026-12-14`；响应 Last-Modified 均为 `2026-12-14 02:53:59 GMT`。原始下载大小分别为 12,781,953 / 24,583 / 485,265 字节。编译后的命令导入及本地同步发布耗时 2.605 秒（不含下载与编译），三表分别保留 **86,529 / 249 / 3,987** 行，全部完整、坏行 0；产物共 **35,916,830 字节**。这些是一次观测，不是 CI 常量或覆盖承诺。

缺失报告摘录：IATA 缺失 **77,477**，ICAO 缺失 **75,768**，两者都缺 **74,538**，两者都有 **7,822**，仅 IATA **1,230**，仅 ICAO **2,939**；GPS 缺失 **42,043**，municipality 缺失 **4,788**。保留并报告 109 个 local_code 冲突组、462 条未分配行政区、2 条行政区 code 不一致。实际 CSV 和生成的全表未提交。
