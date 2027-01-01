# 航线韧性离线分析（flight PoC-1，离线）

“航线韧性”Data PoC 的首个切片：给定一份**人工提供的离线航班观测 JSON**，按有向机场对分析承运航司数与集团数、班次频率、廉航班次占比、班次份额集中度与观测间隔，并谨慎地区分“确认独飞”和“只观测到一家”（需求见 Plane `MONO-24`，前身是 Multica `KON-198` / `KON-241`、Linear LIO-40）。算法在 `internal/flight/poc`，命令行是 `cmd/flight-poc`。

## 当前已实现

- `internal/flight/poc`：只用 Go 标准库，不联网、不读时钟、不依赖任何其他业务包；导出 `ParseInput`、`Analyze`、`Report.JSON()`、`Report.Text()`。输出确定：路线按 `origin,dest` 排序，报告里没有生成时间。
- `cmd/flight-poc`：`go run ./cmd/flight-poc -in <file.json> [-format json|text]`（默认 `json`）。输入有误退出码 2，不向标准输出写任何内容；数据不足的航线正常输出 `undetermined`，退出码 0。
- 合成输入夹具与 golden 报告：`internal/flight/poc/testdata/` 的 `sample.input.json`、`sample.report.json`、`sample.report.txt`。夹具里的机场（`ZZA`…`ZZF`）、航司（`Z1`…`Z7`）与集团（`Synthetic Group A`…`C`）都是虚构的，**不是真实数据，也不代表任何航线**。
- 边界守卫：`internal/platform/moduleboundary` 里 `cmd/flight-poc` 与 `flight` 同属 `flight` 业务树，不得 import 其他业务；另有专门测试要求 PoC 包与命令只依赖标准库，并且 `cmd/flight`、`cmd/flight-import-airports`、`cmd/flight-check-airlines` 不链接 PoC，所以 `flight` 服务及其镜像（`deploy/flight/Dockerfile`）的依赖不变。

范围外（本切片不做）：真实外部航班 API、PostgreSQL/Ent、proto/BFF、Web、定时任务、综合评分权重、Dockerfile/镜像与线上部署。PoC 不接入 `flight` 服务，也不新增任何公开路径。

## 输入

严格 JSON（未知字段、文档后多余内容都是输入错误）。

```json
{
  "schema_version": 1,
  "coverage": [
    {"origin": "ZZA", "dest": "ZZB", "start_date": "2026-03-02", "end_date": "2026-03-08", "complete": true}
  ],
  "carriers": [
    {"carrier": "Z1", "group": "Synthetic Group A", "operating_model": "FSC"}
  ],
  "flights": [
    {"origin": "ZZA", "dest": "ZZB", "operating_carrier": "Z1", "operating_flight_no": "Z1101",
     "marketing_carrier": "Z2", "marketing_flight_no": "Z2 9101", "departure": "2026-03-02T08:00:00+08:00"}
  ]
}
```

- `schema_version`：必须是 `1`。
- `coverage`：数据源声明“查询过”的覆盖窗口，每个有向机场对至多一条。`start_date`、`end_date` 是出发地**当地日期**（`YYYY-MM-DD`，含两端）；`complete` 为 `true` 表示数据源在窗口内列全了该航线所有承运人的航班。覆盖记录格式错误、重复、`end_date` 早于 `start_date` 都是输入错误（退出码 2）。没有覆盖记录的航线，覆盖视为未知。
- `carriers`（可选）：已知的航司属性，每个 `carrier`（IATA 两位代码）至多一条。`group` 是集团名称，缺省、`null` 或空白都是**未知**；有依据确认不属于任何集团的航司，把 `group` 写成它自己的名称。`operating_model` 是 `LCC` / `FSC` / `Hybrid` / `Other` / `Unknown`（不区分大小写，缺省为 `Unknown`），取值与[试点航司目录](airline-catalog.md)相同，也应当同样只在有官方证据时填写。分析**不从**品牌、代码共享或航司代码推断集团与类型；没有列出的航司两项都是未知。代码非法、重复、类型不在上述取值内，或同一集团名只有大小写不同（会把一个集团误算成两个），都是输入错误（退出码 2）。
- `flights`：观测行。每行字段是 `origin`、`dest`（IATA 三字码）、`operating_carrier`（IATA 两位航司代码，至少含一个字母）、`operating_flight_no`、可选的 `marketing_carrier` / `marketing_flight_no`、`departure`（带偏移的 RFC 3339）。字段类型错误是输入错误；**单行内容问题不让整个输入失败**，而是进入 `rejected`（见下）。

## 口径

### 号码规范化与代码共享去重

- 航班号去掉所有空白、转大写，可以带承运航司前缀；之后必须是 1–4 位数字，去前导零，输出为“航司代码 + 数字”（航司 `Z1`、号码 `" 0101 "` 与 `Z1101` 都是 `Z1101`）。机场与航司代码也去空白、转大写。
- 缺少营销航班号的行，营销号视为等于承运号；有 `marketing_flight_no` 时，`marketing_carrier` 缺省为承运航司。
- `origin, dest, operating_carrier, operating_flight_no` 和出发时刻（按绝对时刻比较，`+08:00` 的 08:00 与 `Z` 的 00:00 是同一时刻）都相同的行是同一班，营销号合并成排序去重的列表 `marketing_flight_no` 供人工核对。同一时刻不同偏移的写法，报告取字典序最小的写法，与行序无关。
- `merged_duplicate_rows` 记录被合并掉的多余行数。

### 航班计划与航班实例

- **航班计划**（`schedules`）是一条有向航线上的一个实际承运航班号；**航班实例**（`flights`）是它在某个出发地当地日期的一班。`schedule_count` 数前者，`flight_count` 数后者；频次、份额、HHI、廉航占比和间隔都按实例计算。
- 一个航班号在同一当地日期只算一个实例。几行给出不同出发时刻时，是同一班的不同版本，不是多出来的一班：取最早的时刻，其余列在 `conflicting_departures`，航线上的 `departure_conflicts` 记录这样的实例数，供人工核对。
- 每个计划列出 `observed_dates`（观测到的当地日期）与 `local_times`（出现过的当地出发时间）。没有列出的日期只表示**未观测到**，不说明该航班当天不飞或已停飞。

### 被拒绝的行（`rejected`）

按输入中的 1 起算位置（`record`）逐行记录，带稳定的 `code` 与说明：

| `code` | 含义 |
| --- | --- |
| `invalid_airport` | 起降机场不是三个字母 |
| `same_airport` | 起降机场相同 |
| `invalid_carrier` | 航司代码不合法 |
| `invalid_flight_no` | 号码不是 1–4 位数字（含全 0、前缀属于别的航司） |
| `unsupported_operational_suffix` | 号码带字母运营后缀（如 `101A`）；暂不支持，明确拒绝而不是并入普通号码 |
| `marketing_incomplete` | 有 `marketing_carrier` 却没有 `marketing_flight_no` |
| `invalid_departure` | 出发时间不是带偏移的 RFC 3339 |

起降机场都合法的被拒行会记到所属航线的 `rejected_records`：它可能是另一家承运人的航班，所以**只要航线上有被拒行，就不能判为 `confirmed_exclusive`**。

### 时区与窗口

- 出发时间是出发地当地墙钟时间加偏移。**出发地当地日期取时间戳里的字面日期**（不换算成 UTC），覆盖窗口按这个日期统计；例如窗口 `03-02..03-08` 时 `2026-03-02T00:30:00+01:00`（UTC 为 03-01）在窗口内，`2026-03-09T00:30:00+01:00`（UTC 为 03-08）在窗口外。
- 航班间隔用绝对时刻计算：同一墙钟 23:00，`+08:00` 与 `-05:00` 相差 13 小时。
- 窗口外的合法航班计入 `outside_coverage_flights`，不参与任何指标。

## 指标

每条航线（有向机场对 `origin→dest`，`A→B` 与 `B→A` 分开）输出：

| 字段 | 口径 |
| --- | --- |
| `schedule_count` / `schedules` | 窗口内观测到的实际承运航班号数，及各航班号的实例数、观测日期、当地出发时间 |
| `flight_count` / `flights` | 窗口内去重后的航班实例数（无覆盖记录时是全部观测），及逐班明细 |
| `operator_count` / `operators` | 实际承运航司数，及各航司班次数、班次份额、集团（未知为 `null`）、类型 |
| `group_count` / `groups` | 航司集团数，及各**已知**集团的航司、班次数、班次份额。观测到两家及以上航司而其中有集团未知时，`group_count` 为 `null`；只有一家航司时必为 1（一家航司就是一个集团，不需要知道名称） |
| `group_unknown_carriers` | 集团未知的承运航司 |
| `lcc_share` | 廉航班次占比：`LCC` 航司的实例数 ÷ 全部实例数，`Hybrid` 不算廉航。没有航班，或任一实例的航司类型未知时为 `null`；为 0 表示确实没有廉航 |
| `lcc_flights` / `operating_model_unknown_flights` | 已知廉航的实例数、类型未知的实例数，可据此看出 `lcc_share` 缺失时的上下限 |
| `daily_frequency` / `weekly_frequency` | 班次数 ÷ 覆盖窗口天数，周频次为其 ×7；没有覆盖窗口时为 `null` |
| `frequency_basis` | `complete_window`（覆盖完整，是窗口频次）、`observed_lower_bound`（覆盖不完整，只是观测下界）、`unavailable`（无覆盖窗口） |
| `market_hhi` | 班次份额的平方和，范围 0–1（不乘 10000）；没有航班时为 `null` |
| `max_flight_gap_hours` / `avg_flight_gap_hours` | 相邻两班**已观测**出发时刻之差的最大值与平均值（小时）；少于 2 班时为 `null` |

无法计算的指标一律是 `null`，不是 0。数值四舍五入到 4 位小数。最大间隔只是样本里的观测间隔：覆盖不完整时**不能**当作整段窗口的上界，覆盖完整时也不含窗口首尾到第一、最后一班的间隔。覆盖不完整时，`market_hhi`、`lcc_share` 和各份额同样只描述观测到的班次。报告**不生成**综合风险分。

## 独飞与置信度

`status` 取下列四种之一，`reasons` 列出依据，`confidence` 是 `high` / `medium` / `low` / `none`：

| `status` | 条件 | `confidence` |
| --- | --- | --- |
| `confirmed_exclusive` | 只观测到一家承运航司，且覆盖 `complete`、窗口不少于 7 天（`MinConfirmWindowDays`）、该航线没有被拒行 | `high` |
| `multi_operator` | 观测到两家及以上承运航司（观测到就是事实；覆盖不完整或未知时 `operator_count` 只是下界，并带 `operator_count_is_lower_bound`） | 覆盖完整 `high`，否则 `medium` |
| `single_observed` | 只观测到一家，至少 2 班（`MinObservedFlights`），但不满足确认条件：覆盖不完整或未知、窗口短于 7 天或有被拒行 | `low` |
| `undetermined` | 数据不足：没有观测到航班，或只有一班又不满足确认条件 | `none` |

### 集团独飞

`group_status`、`group_confidence`、`group_reasons` 对航司集团作同样的判定，与航司独飞分开给出：两家航司同属一个集团时，航线是 `multi_operator`，同时可以是集团独飞。

| `group_status` | 条件 | `group_confidence` |
| --- | --- | --- |
| 与 `status` 相同 | 没有观测到航班，或只观测到一家航司：直接沿用航司判定与理由 | 同左 |
| `confirmed_exclusive` | 两家及以上航司全部已知同属一个集团，且满足确认独飞的覆盖条件（`complete`、不少于 7 天、没有被拒行） | `high` |
| `single_observed` | 两家及以上航司全部已知同属一个集团，但不满足上述覆盖条件 | `low` |
| `multi_group` | 观测到两个及以上已知集团（观测到就是事实） | 覆盖完整且没有未知集团 `high`，否则 `medium` |
| `undetermined` | 两家及以上航司中有集团未知，且已知集团不足两个：未知的那家可能属于同一集团，也可能不是 | `none` |

`group_reasons` 另有 `multiple_groups_observed`、`single_group_observed`、`group_unknown`、`group_count_is_lower_bound`（覆盖不完整，可能还有别的集团）。

### 缺数据时

覆盖不完整（或未知）时，“0 班”只表示未观测到：该航线是 `undetermined`（`no_flights_observed`），不是“无服务”；“只观测到一家”也不等于确认独飞。覆盖完整而 0 班时同样是 `undetermined`，不推断停飞。`reasons` 取值：`multiple_operators_observed`、`single_operator_observed`、`coverage_complete`、`coverage_incomplete`、`coverage_unknown`、`window_too_short`、`no_flights_observed`、`insufficient_sample`、`rejected_records_present`、`operator_count_is_lower_bound`。

## 手算样例

`sample.input.json` 的 `ZZA→ZZB`（覆盖 `2026-03-02..03-08`，7 天，完整）有 6 行：

1. `Z1101` 03-02 08:00（+08:00）
2. 同一航班的代码共享行，营销号 `Z2 9101`
3. `" 0101 "`（航司 `z1`，小写）03-03 08:00 → 规范化为 `Z1101`
4. `Z2` `201` 03-05 08:00
5. `Z1` `101` 03-06 08:00
6. 与第 5 行相同时刻的重复写法（`08:00:00.000+08:00`）

去重后是 4 班（行 1+2 为一班，行 5+6 为一班；`merged_duplicate_rows` = 2）、2 家：`Z1` 三班、`Z2` 一班。

- 份额 0.75 与 0.25，`market_hhi` = 0.75² + 0.25² = 0.5625 + 0.0625 = **0.625**。
- 出发时刻 03-02、03-03、03-05、03-06（均 08:00），间隔 24 h、48 h、24 h：最大 **48 h**，平均 (24+48+24)/3 = 32 h。
- 日频次 4/7 ≈ 0.5714，周频次 4。
- 两家承运人 → `multi_operator`，覆盖完整 → `confidence` 为 `high`。
- 4 个实例属于 2 个计划：`Z1101`（03-02、03-03、03-06）与 `Z2201`（03-05）。
- `carriers` 写明 `Z1`（`FSC`）与 `Z2`（`LCC`）同属 `Synthetic Group A` → `group_count` = 1，`group_status` 为 `confirmed_exclusive`：航司不独飞，集团独飞。
- 廉航占比 `lcc_share` = 1/4 = **0.25**。

`ZZF→ZZA`（同一窗口，完整）有 4 行：`Z3302` 在 03-02 有 09:20 与 09:00 两个时刻、03-04 09:00 一班，`Z4402` 在 03-05 09:00 一班。

- 03-02 的两个时刻是同一实例，取 09:00，`departure_conflicts` = 1；共 3 班，份额 2/3 与 1/3，`market_hhi` = 4/9 + 1/9 ≈ 0.5556，间隔 48 h、24 h，平均 36 h。
- `Z3`（`LCC`）与 `Z4`（`Hybrid`）属于不同集团 → `group_count` = 2、`multi_group`；`lcc_share` = 2/3 ≈ 0.6667。

同一份夹具还演示：`ZZB→ZZA` 完整覆盖一周、一家、3 班（另有一班按当地日期落在窗口外）→ `confirmed_exclusive`；`ZZA→ZZC` 覆盖不完整 → `single_observed`；`ZZB→ZZE` 完整覆盖但有一行 `401A` 被拒绝 → `single_observed`；`ZZC→ZZA` 完整覆盖但 0 班、`ZZA→ZZF` 无覆盖记录且只有 1 班、`ZZE→ZZB` 窗口只有 3 天且只有 1 班 → `undetermined`；`ZZD→ZZA` 覆盖不完整但见到两家 → `multi_operator`（`medium`），其中 `Z6` 的集团与类型未知 → `group_count`、`lcc_share` 为 `null`，`group_status` 为 `undetermined`。

## 运行与验收

```bash
go run ./cmd/flight-poc -in internal/flight/poc/testdata/sample.input.json            # JSON
go run ./cmd/flight-poc -in internal/flight/poc/testdata/sample.input.json -format text
echo $?                                                                                 # 成功 0；输入错误 2

go test ./internal/flight/... ./cmd/flight-poc/... ./internal/platform/moduleboundary/... ./internal/release/...
go test ./internal/platform/moduleboundary/ -count=1                                   # make check-import-boundaries
./scripts/check-doc-links.sh                                                            # make check-docs
```

测试全部离线：`internal/flight/poc` 覆盖 6 行去重为 4 班/2 家、HHI 0.625、最大间隔 48 h、号码规范化、各类非法行拒绝、被拒行阻止确认独飞、跨日与跨时区间隔、按出发地当地日期统计窗口、覆盖完整/不完整/未知/窗口过短与低样本下的四种判定、集团数与集团独飞（含集团未知、被拒行）、廉航占比及其 `null` 条件、计划与实例计数、同日出发时刻冲突、0 班不判停飞、`null` 指标、输入错误、与行序无关的确定输出及 golden 对比；`cmd/flight-poc` 覆盖 golden 输出一致、数据不足退出码 0 与各类输入错误退出码 2。

有意改变口径后，核对差异再更新 golden：`go test ./internal/flight/poc -update`。

## 当前限制

- 数据只来自手工提供的 JSON；覆盖完整与否由输入声明，PoC 无法验证。
- 集团与航司类型同样来自手工输入，PoC 不读取航司目录，也不核对证据；[试点航司目录](airline-catalog.md#运营模式与集团)里 23 家目前有 19 家有集团、16 家有类型，其余仍是 `null` / `Unknown`。真实航线上，多家承运而其中有集团未知的航司时得不到集团数，有类型未知的航司时得不到廉航占比；目录里的越捷是 `Hybrid`，不计入廉航。
- 不给出逐日的独飞判定或逐日承运航司数。
- 不支持运营后缀航班号、ICAO 航司代码和多段航线（经停）；不处理取消或延误，不使用到达时间。
- 窗口与间隔只按已观测航班计算；不给出综合评分或“风险分”。
- 机场与航司目录、`flight` 服务和 BFF 都没有接入本分析，也没有任何线上部署。
