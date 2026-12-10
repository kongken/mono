# 试点航司目录种子（flight，离线）

小型、人工维护的航司目录种子及其离线校验（需求见 [kongken/mono#135](https://github.com/kongken/mono/issues/135)，沿用[试点机场目录](airport-catalog.md)的可追溯原则）。算法在 `internal/flight/airlines`，校验工具是 `cmd/flight-check-airlines`，种子文件是 `internal/flight/airlines/seed/airlines.pilot.json`。

## 当前已实现

- 种子格式、规范化、冲突与未知值校验、稳定排序、规范输出；全部只读传入的字节，不联网、不连数据库、不读时钟。
- 校验工具 `flight-check-airlines`：检查种子并可输出规范形式。
- 合成测试夹具 `internal/flight/airlines/testdata/synthetic.json`：全部是虚构航司（名称含 `Synthetic`、实体 ID 为 `Q9000000xx`、来源域名为保留的 `.example`），只用来演练规则，**不是真实数据，也不代表任何覆盖**。
- 真实种子收录三家**已逐条核对的 HKG 航司查询样本**：国泰航空（CX/CPA）、香港航空（HX/CRK）、香港快运（UO/HKE）。范围和边界见下节。

## 真实种子的范围与覆盖缺口

真实种子的范围是“**香港机场官方目录中核对过的航司查询样本**”。它**不是**当前航班、航线覆盖、完整航司清单，也不是实际承运名单：机场目录只证明某航司被它列出，不证明任何具体航班由谁承运。

已核对（人工查看公开页面与 Wikidata 实体，不批量抓取，不拷贝机场整张目录；复核日期 2026-12-10）：

| 航司 | Wikidata 实体 | P229 / P230 | HKIA 官方航司目录（[页面](https://www.hongkongairport.com/en/flights/airlines-information/airlines.page)）列出的名称与代码 |
| --- | --- | --- | --- |
| Cathay Pacific（国泰航空） | `Q32141` | `CX` / `CPA` | Cathay Pacific，CPA，CX |
| Hong Kong Airlines（香港航空） | `Q1035195` | `HX` / `CRK` | Hong Kong Airlines，CRK，HX |
| HK Express（香港快运） | `Q1365358` | `UO` / `HKE` | HK Express，HKE，UO |

三家的 Wikidata 代码与官方目录一致，没有冲突或缺失。Wikidata 实体的取值取自复核日当天的版本，没有记录版本号。

保留的未知：该页面没有给出适用日期，所以证据的 `as_of` 为 `null`（不用复核日期顶替）；三家的 `operating_model` 为 `Unknown`、`group` 为 `null`、`hubs` 为 `[]`，因为没有独立可信的官方证据，不从机场目录推断。

仍然缺少（真实覆盖缺口）：
- 试点其余机场（`SZX`、`CAN`、`SIN`、`BKK`、`TPE`）的航司。
- 真实试点航班里实际遇到的承运航司：这依赖尚未选定、也未访问的航班计划数据源。
- 三家航司的分类、集团、枢纽的官方证据。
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
3. 分类、集团、枢纽只在航司官网或集团披露等官方页面确有说法时填写，记录页面、适用日期（页面没有就留 `null`）与复核日期；否则写 `Unknown`/`null`/`[]`。
4. 用 `-canonical` 整理后运行 `-strict` 校验，再提交。

## 测试

全部离线、使用固定夹具：`go test ./internal/flight/airlines/ ./cmd/flight-check-airlines/`，覆盖规范输出与重复运行一致、乱序与未规范化输入的稳定排序、重复/冲突代码、缺失代码、`Unknown` 值、证据规则、有证据但适用日期未知（`null`/空串/空白/缺省）、适用日期非法、复核日期缺失或非法、严格解码、同一集团不同航司单列；真实种子必须有效、规范，只含上表三家，范围声明写明不代表什么，没有从机场目录推断出的分类/集团/枢纽，也不含合成数据。合成夹具（`testdata/synthetic.json`）与真实种子互相独立。

## 当前限制

- 真实种子只有三家 HKG 航司查询样本，覆盖缺口见上文；机场目录只证明被列出，不证明航线、实际承运或当前运行状态。
- 校验只检查证据的形态（类型、https 地址、日期），不联网验证页面内容，也不判断说法是否真实；这靠维护时的人工核对。
- 目录不接入 [flight 服务](service.md)（没有航司 gRPC），也没有数据库、BFF、Web、定时采集、航线或航班数据、航班评分。
