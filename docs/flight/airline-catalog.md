# 试点航司目录种子（flight，离线）

小型、人工维护的航司目录种子及其离线校验（需求见 [kongken/mono#135](https://github.com/kongken/mono/issues/135)，沿用[试点机场目录](airport-catalog.md)的可追溯原则）。算法在 `internal/flight/airlines`，校验工具是 `cmd/flight-check-airlines`，种子文件是 `internal/flight/airlines/seed/airlines.pilot.json`。

## 当前已实现

- 种子格式、规范化、冲突与未知值校验、稳定排序、规范输出；全部只读传入的字节，不联网、不连数据库、不读时钟。
- 校验工具 `flight-check-airlines`：检查种子并可输出规范形式。
- 合成测试夹具 `internal/flight/airlines/testdata/synthetic.json`：全部是虚构航司（名称含 `Synthetic`、实体 ID 为 `Q9000000xx`、来源域名为保留的 `.example`），只用来演练规则，**不是真实数据，也不代表任何覆盖**。
- 真实种子收录 23 家**已逐条核对的航司查询样本**（试点机场所在国家和地区的知名航司，范围和边界见下节）。
- 种子由 [flight 服务](service.md)的可选 `airlines.path` 配置加载，经内网 `flight.v1.AirlineService`（`GetAirline`、`ListAirlines`）和匿名 BFF `bff.flight.v1.AirlineService` 只读提供给 [`apps/flight`](web.md) 的“航司”页面。没有配置时机场服务不受影响，航司接口返回 `FAILED_PRECONDITION`（未配置，不是“没有”也不是故障）。

## 真实种子的范围

真实种子的范围是“**东亚与东南亚试点机场所在国家和地区的知名航司查询样本**”：由维护者挑选的 23 家航司，逐条核对 Wikidata 实体及其 P229/P230 取值，并对照香港国际机场官方航司目录。入选本身**不是**证据，不说明该航司服务任何试点机场；机场目录只证明某航司被它列出。种子**不是**当前航班、航线覆盖、完整航司清单，也不是实际承运名单：它不证明任何具体航班由谁承运。

已核对（人工查看公开页面与 Wikidata 实体，不批量抓取，不拷贝机场整张目录；Wikidata 实体取自复核日当天的版本，没有记录版本号）：

| 航司 | Wikidata 实体 | P229 / P230 | 复核日期 |
| --- | --- | --- | --- |
| Cebu Pacific | `Q995151` | `5J` / `CEB` | 2026-12-13 |
| AirAsia | `Q406643` | `AK` / `AXM` | 2026-12-13 |
| EVA Air | `Q715113` | `BR` / `EVA` | 2026-12-13 |
| Air China | `Q51747` | `CA` / `CCA` | 2026-12-13 |
| China Airlines | `Q51756` | `CI` / `CAL` | 2026-12-13 |
| Cathay Pacific | `Q32141` | `CX` / `CPA` | 2026-12-10 |
| China Southern Airlines | `Q291090` | `CZ` / `CSN` | 2026-12-13 |
| Hong Kong Airlines | `Q1035195` | `HX` / `CRK` | 2026-12-10 |
| Japan Airlines | `Q213140` | `JL` / `JAL` | 2026-12-13 |
| Korean Air | `Q213147` | `KE` / `KAL` | 2026-12-13 |
| Malaysia Airlines | `Q308952` | `MH` / `MAS` | 2026-12-13 |
| Peach | `Q1376634` | `MM` / `APJ` | 2026-12-13 |
| China Eastern Airlines | `Q291796` | `MU` / `CES` | 2026-12-13 |
| All Nippon Airways | `Q204284` | `NH` / `ANA` | 2026-12-13 |
| Asiana Airlines | `Q211165` | `OZ` / `AAR` | 2026-12-13 |
| Bangkok Airways | `Q806487` | `PG` / `BKP` | 2026-12-13 |
| Philippine Airlines | `Q846910` | `PR` / `PAL` | 2026-12-13 |
| Singapore Airlines | `Q32245` | `SQ` / `SIA` | 2026-12-13 |
| Thai Airways | `Q188710` | `TG` / `THA` | 2026-12-13 |
| HK Express | `Q1365358` | `UO` / `HKE` | 2026-12-10 |
| VietJet Air | `Q853878` | `VJ` / `VJC` | 2026-12-13 |
| Vietnam Airlines | `Q174386` | `VN` / `HVN` | 2026-12-13 |
| Shenzhen Airlines | `Q974899` | `ZH` / `CSZ` | 2026-12-13 |

每条都满足：Wikidata 上一个实体只有一个 P229 和一个 P230 取值，且与官方目录里的名称、代码一致，没有冲突或缺失。含歧义的实体（例如一个标签对应多个实体的 Scoot）不收录。复核日期 2026-12-10 的三家（国泰航空、香港航空、香港快运）是首批；其余在 2026-12-13 核对。官方目录页面见 [HKIA 航司目录](https://www.hongkongairport.com/en/flights/airlines-information/airlines.page)。

该页面没有给出适用日期，所以 `pilot_basis` 证据的 `as_of` 为 `null`（不用复核日期顶替）。

## 运营模式与集团

2027-01-01 逐家打开官方页面人工核对，16 家有明确的运营模式说法，19 家有明确的集团说法；来源地址、类型和日期在种子里逐条记录。没有找到明确说法的保持 `Unknown`/`null`，不从机场目录、品牌、代码共享关系或常识推断。

| 代码 | 运营模式 | 依据 | 集团 | 依据 |
| --- | --- | --- | --- | --- |
| 5J | `LCC` | 宿务太平洋帮助中心公告 | JG Summit Holdings | JG Summit 官网业务单元页 |
| AK | `LCC` | AirAsia 新闻稿 | AirAsia Group | AirAsia X 完成收购的公告 |
| BR | `Unknown` | 见下 | Evergreen Group | 长荣集团官网 |
| CA | `Unknown` | 见下 | China National Aviation Holding | 中航集团官网成员企业 |
| CI | `Unknown` | 见下 | China Airlines Group | 华航永续网站 |
| CX | `FSC` | 国泰 2024 年业绩新闻稿 | Cathay Group | 国泰“关于我们” |
| CZ | `Unknown` | 见下 | China Southern Air Holding | 南航公司简介 |
| HX | `FSC` | 港航公司简介 | `null` | 见下 |
| JL | `FSC` | 日航 FSC 业务页 | JAL Group | 日航“About JAL Group” |
| KE | `FSC` | 大韩航空合并 FAQ | Hanjin Group | 韩国公平交易委员会公告 |
| MH | `FSC` | 马来西亚航空集团首页 | Malaysia Aviation Group | 集团“Our Story” |
| MM | `LCC` | 全日空集团 2026 统合报告第 8 页 | ANA Group | 集团公司名单 |
| MU | `Unknown` | 见下 | China Eastern Air Holding | 东航招聘网公司简介 |
| NH | `FSC` | 全日空集团 2026 统合报告第 8 页 | ANA Group | 集团公司名单 |
| OZ | `Unknown` | 见下 | Hanjin Group | 韩国公平交易委员会公告 |
| PG | `FSC` | 2025 One Report 第 37 页 | `null` | 见下 |
| PR | `FSC` | 菲航“The Airline in a Nutshell” | `null` | 见下 |
| SQ | `FSC` | 2025/26 财年财报附注 8 | Singapore Airlines Group | 2025/26 财年业绩新闻稿 |
| TG | `FSC` | 泰航愿景与使命页 | `null` | 见下 |
| UO | `LCC` | 国泰“关于我们” | Cathay Group | 国泰“关于我们” |
| VJ | `Hybrid` | 越捷官网文章 | Vietjet Group | 同左 |
| VN | `FSC` | 越航历史页 | Vietnam Airlines Group | 越航网上值机页 |
| ZH | `Unknown` | 见下 | China National Aviation Holding | 中航集团招聘网深航简介 |

判定口径：

- 运营模式只认来源对**这家航司**写明的全服务、低成本或混合（`full-service`/FSC、`low-cost`/LCC、`hybrid`）。“premium”“flag carrier”、星级、舱位、奖项名称都不算；集团层面的业务布局也不算到其中某家航司头上。
- 集团取来源写明的所属集团，写它自己的名称，去掉 `Limited`、`Inc.` 等法律后缀，不再往上追股东。同一集团只有一种写法：国泰航空与香港快运都是 `Cathay Group`，全日空与乐桃都是 `ANA Group`，国航与深航都是 `China National Aviation Holding`，大韩与韩亚都是 `Hanjin Group`。中文或韩文来源用该集团的官方英文名。
- `as_of` 只有韩进两条有值（`2025-05-01`，公告自己写明的指定日期）；新闻稿日期、财年末和报表里其他数字的日期都不是这条说法的适用日期，保持 `null`。

读数据时要注意：

- **韩亚航空已并入大韩航空**：大韩航空的客户公告写明，2026-12-17 起出发的 OZ 航班改用 KE 航班号，韩亚官网也跳转到大韩航空。样本仍保留 OZ，它的集团只说明 2025-05-01 时的归属，不说明它仍在运营。
- **越捷写 `Hybrid` 而不是 `LCC`**：越捷介绍 2026-10-01 获奖的官网文章自称 hybrid airline；核对过的其他越捷页面里，low-cost 只出现在奖项名称或评奖机构的话里。按 `LCC` 统计廉航时不包含它。
- **泰航、越航、大韩的说法带目标语气**（愿景、未来定位、合并目标），但都直接以全服务航司自称。

保留的未知：

| 代码 | 字段 | 原因 |
| --- | --- | --- |
| BR、CI | 运营模式 | 官网公司页与华航永续报告序章没有写明；两家的年报/法说会文件拒绝自动访问（403），未核对 |
| CA、ZH | 运营模式 | 打开的公司与集团页面没有写明；国航年报超过读取上限，未核对 |
| CZ | 运营模式 | 南航公司简介没有写明，也没有搜到其他官方说法 |
| MU | 运营模式 | 官方只说东航**集团**布局全服务与经济型两类业务，没有指明东航股份本身；年报超过读取上限，未核对 |
| OZ | 运营模式 | 韩亚官网已跳转到大韩航空，没有仍可打开的韩亚说法 |
| HX | 集团 | 公司简介不提股东或所属集团 |
| PG | 集团 | 公司自己是上市母公司，2025 One Report 没有使用集团名称 |
| PR | 集团 | 仍可打开的新闻稿只出现 PAL Holdings 高管头衔，没有写明归属；写明母公司的旧稿已 404 |
| TG | 集团 | 公司页只列业务单元与关联公司，没有集团名称 |
| 全部 | 枢纽 | 本次没有核对，`hubs` 都为 `[]` |

## 覆盖缺口

仍然缺少：
- 试点机场的完整航司：这里不是各机场的航司名单。
- 真实航班里实际遇到的承运航司：这依赖尚未选定、也未访问的航班计划数据源。
- 7 家的运营模式、4 家的集团和全部枢纽的官方证据（见[保留的未知](#运营模式与集团)）。
- 范围规则：`scope.status` 为 `undetermined` 时 `airlines` 必须为空，避免用编造的名单冒充覆盖；有航司时必须为 `explicit`，`scope.basis` 不能为空；其中名单来源与“不代表什么”的措辞靠人工维护，由测试锁定真实种子的写法。

## 字段与来源

顶层：`schema_version`（当前 1）、`source`、`scope`、`airlines`。`source` 必须逐字写明 Wikidata CC0 来源（名称、地址、`CC0 1.0`、[授权说明](https://www.wikidata.org/wiki/Wikidata:Licensing)、属性 `P229`、`P230`），校验时不一致即失败。`scope` 是 `status`（`undetermined` 或 `explicit`）、`basis`、`reviewed_at`。

每个航司分两类字段，来源不同：

| 类别 | 字段 | 来源与要求 |
| --- | --- | --- |
| Wikidata（CC0 结构化数据） | `wikidata_id`（实体 ID，如 `Q123`）、`name`（标签）、`iata_code`（[P229](https://www.wikidata.org/wiki/Property:P229)）、`icao_code`（[P230](https://www.wikidata.org/wiki/Property:P230)）、`wikidata_reviewed_at`（复核日期） | 只作为线索。缺少的代码写 `null`，不发明；两个代码至少要有一个 |
| 人工核对（官方资料） | `pilot_basis`（为何入选）、`operating_model`（`LCC`/`FSC`/`Hybrid`/`Other`/`Unknown`）、`group`、`hubs` | 每一项都带 `evidence`：`kind`、`source_url`（https）、`as_of`（来源声明该说法适用的日期，来源没给就是 `null`）、`reviewed_at`（复核日期，必填） |

规则：

- `operating_model` 为 `Unknown` 时 `evidence` 必须是 `null`；有分类就必须有证据。`group` 未知写 `null`，`hubs` 未知写 `[]`。
- 证据类型 `kind`：`airline_official`（航司官网）、`group_disclosure`（集团披露）、`regulator`（监管机构）；`pilot_basis` 另可用 `airport_official`（机场官方时刻）。机场资料不能证明分类、集团或枢纽。
- Wikidata 与 Wikipedia 的地址不能作为证据：它们只提供名称与代码，分类、集团和枢纽不能由它们、品牌、代码共享关系或营销号反推。
- 同一集团的不同实际航司各占一行，不合并。
- `as_of` 与 `reviewed_at`：`reviewed_at` 必填且必须是真实的 `YYYY-MM-DD`；`as_of` 只在来源自己给出适用日期时填写，非空时同样必须是真实日期，来源没有给就写 `null`，**不得把复核日期写成适用日期**。规范表示是 JSON `null`；字段缺省、空串或纯空白按未知处理，并在规范输出里改写为 `null`（同时给出 `not_canonical` 警告）。

## 规范化与校验

规范化：去首尾空白；IATA（两位字母或数字，至少一个字母）、ICAO（三位字母）、Wikidata ID、枢纽机场码（三位字母）转大写；`operating_model` 不区分大小写地归一为标准写法。规范化之后检查：

| 代码 | 含义 |
| --- | --- |
| `unsupported_schema_version`、`invalid_source`、`invalid_scope` | 版本、来源声明或范围声明不符 |
| `scope_undetermined_with_airlines`、`explicit_scope_without_airlines` | 范围与名单不一致（未确定却列了航司，或声明明确却没有航司） |
| `invalid_wikidata_id`、`duplicate_wikidata_id` | 实体 ID 非法或重复 |
| `invalid_name` | 名称为空、含换行或控制字符 |
| `missing_codes`、`invalid_iata_code`、`invalid_icao_code` | 两个代码都缺失，或形态不对（空串不是缺失，缺失写 `null`） |
| `duplicate_iata_code`、`duplicate_icao_code` | 两条目共用同一代码（规范化后比较）；只报告冲突，不挑选 |
| `invalid_date` | 必填日期（`reviewed_at`、`wikidata_reviewed_at`、`scope.reviewed_at`）缺失或非法，或非空的 `as_of` 不是真实存在的 `YYYY-MM-DD` 日期 |
| `missing_pilot_basis`、`missing_evidence`、`invalid_evidence`、`unexpected_evidence` | 入选理由或证据缺失、类型或地址不合法、`Unknown` 却带证据 |
| `invalid_operating_model`、`invalid_group`、`invalid_hub`、`duplicate_hub` | 分类、集团、枢纽的值不合法或重复 |

警告（不使校验失败，`-strict` 时使其失败）：`missing_iata_code`、`missing_icao_code`（对应代码为 `null`），`not_canonical`（文件不是规范形式）。

JSON 解码是严格的：未知字段、尾随内容、非法 UTF-8 都会直接失败。出现的全部错误一起列出，路径用输入文件里的顺序（如 `airlines[2].iata_code`）。

规范形式：航司按 IATA 代码排序（缺失的排最后），再按 ICAO、Wikidata ID；枢纽按机场码排序；两空格缩进，末尾换行，不转义 HTML，空列表写 `[]`、缺失值写 `null`。同一种子重复处理，输出字节一致。

## 运行

```sh
go run ./cmd/flight-check-airlines -input internal/flight/airlines/seed/airlines.pilot.json -strict
go run ./cmd/flight-check-airlines -input airlines.json -canonical > airlines.canonical.json
```

退出码：`0` 通过；`1` 违反规则（或 `-strict` 下有警告）；`2` 参数、文件或 JSON 有问题。诊断写到标准错误。

## 维护

1. 先确定试点名单及其来源，写入 `scope`。
2. 对每个航司，在 [Wikidata](https://www.wikidata.org/) 找到实体，记录实体 ID、标签、P229、P230 与复核日期，并与官方页面逐条对照；冲突或缺失按实际情况记录（缺失写 `null`），不编造。不复制全量数据，不批量抓取。
3. 分类、集团、枢纽只在航司官网或集团披露等官方页面确有说法时填写（口径见[运营模式与集团](#运营模式与集团)），记录页面、适用日期（页面没有就留 `null`）与复核日期；否则写 `Unknown`/`null`/`[]`。改动时同步更新该节的表和 `airlines_test.go` 的 `pilotFacts`；新集团先查表里有没有已用的写法。
4. 用 `-canonical` 整理后运行 `-strict` 校验，再提交。

## 测试

全部离线、使用固定夹具：`go test ./internal/flight/airlines/ ./cmd/flight-check-airlines/`，覆盖规范输出与重复运行一致、乱序与未规范化输入的稳定排序、重复/冲突代码、缺失代码、`Unknown` 值、证据规则、有证据但适用日期未知（`null`/空串/空白/缺省）、适用日期非法、复核日期缺失或非法、严格解码、同一集团不同航司单列；真实种子必须有效、规范，只含上表 23 家，范围声明写明不代表什么，每家的运营模式与集团（值、证据类型、地址、适用日期）与上表核对过的记录逐条一致、没有说法的保持未知、枢纽为空，也不含合成数据。服务端的索引与查询（IATA/ICAO/名称、稳定排序、上限、未配置）见 `go test ./internal/flight/airlines/ ./internal/flight/app/`，浏览器契约与匿名性见 [BFF](../bff.md#匿名航司查询样本flight)。合成夹具（`testdata/synthetic.json`）与真实种子互相独立。

## 服务端查询

- 加载：flight 启动时严格校验（与 `flight-check-airlines -strict` 同一套规则）并建内存索引；配置了 `airlines.path` 但文件缺失或非法时进程启动失败，不会带着坏目录对外服务。没有配置则不加载，机场目录与 `/readyz` 不受影响。
- `GetAirline`：`oneof code { iata_code, icao_code }`，去首尾空白、大小写不敏感。IATA 为两位字母或数字且至少一个字母，ICAO 为三位字母；格式错误是 `INVALID_ARGUMENT`，合法但不在样本里是 `NOT_FOUND`，未配置目录是 `FAILED_PRECONDITION`。
- `ListAirlines`：`query` 为空列出样本；否则对名称做大小写不敏感、空白折叠的子串匹配（最多 100 个字符），并按完整的 IATA/ICAO 代码匹配。结果按 IATA 代码升序（缺 IATA 的排最后），`limit` 缺省 50、上限 100，负数非法；返回 `total_matches` 与 `truncated`，没有匹配是空列表。
- 响应带 `AirlineCatalogInfo`：来源、许可、P229/P230、范围状态与说明、范围复核日期、输入摘要、航司数。字段原样映射，缺少的代码、`Unknown`、`group` 为空、`hubs` 为空保持原样，没有推断。

## 当前限制

- 真实种子只有 23 家航司查询样本，[覆盖缺口](#覆盖缺口)见上文；7 家运营模式、4 家集团仍未知，涉及它们的航线算不出完整的集团数或廉航占比；机场目录只证明被列出，不证明航线、实际承运或当前运行状态。
- 校验只检查证据的形态（类型、https 地址、日期），不联网验证页面内容，也不判断说法是否真实；这靠维护时的人工核对。
- 目录只在启动时加载，没有热更新、数据库、filesrv 或 S3 分发、定时采集、航线或航班数据、航班评分。
