# 试点航司目录种子（flight，离线）

小型、人工维护的航司目录种子及其离线校验（需求见 [kongken/mono#135](https://github.com/kongken/mono/issues/135)，沿用[试点机场目录](airport-catalog.md)的可追溯原则）。算法在 `internal/flight/airlines`，校验工具是 `cmd/flight-check-airlines`，种子文件是 `internal/flight/airlines/seed/airlines.pilot.json`。

## 当前已实现

- 种子格式、规范化、冲突与未知值校验、稳定排序、规范输出；全部只读传入的字节，不联网、不连数据库、不读时钟。
- 校验工具 `flight-check-airlines`：检查种子并可输出规范形式。
- 合成测试夹具 `internal/flight/airlines/testdata/synthetic.json`：全部是虚构航司（名称含 `Synthetic`、实体 ID 为 `Q9000000xx`、来源域名为保留的 `.example`），只用来演练规则，**不是真实数据，也不代表任何覆盖**。
- 真实种子目前**没有收录任何航司**，见下节“覆盖缺口”。

## 覆盖缺口（需要使用者补齐的依赖）

- 试点只确定了机场（`HKG`、`SZX`、`CAN`，加 `SIN`、`BKK`、`TPE`），**没有确定航司名单**。航司名单应来自试点航班里实际遇到的承运航司，这依赖尚未选定、也未访问的航班计划数据源。
- 因此种子的 `scope.status` 为 `undetermined`，`airlines` 为空；规则**禁止**在 `undetermined` 时列出航司，避免用编造的名单冒充覆盖。
- 补齐方式：名单确定后，把 `scope.status` 改为 `explicit`，`scope.basis` 写明名单的来源，再逐条添加航司（见“维护”）。没有证据的航司不添加；不为凑数量添加不相关航司。

## 字段与来源

顶层：`schema_version`（当前 1）、`source`、`scope`、`airlines`。`source` 必须逐字写明 Wikidata CC0 来源（名称、地址、`CC0 1.0`、[授权说明](https://www.wikidata.org/wiki/Wikidata:Licensing)、属性 `P229`、`P230`），校验时不一致即失败。`scope` 是 `status`（`undetermined` 或 `explicit`）、`basis`、`reviewed_at`。

每个航司分两类字段，来源不同：

| 类别 | 字段 | 来源与要求 |
| --- | --- | --- |
| Wikidata（CC0 结构化数据） | `wikidata_id`（实体 ID，如 `Q123`）、`name`（标签）、`iata_code`（[P229](https://www.wikidata.org/wiki/Property:P229)）、`icao_code`（[P230](https://www.wikidata.org/wiki/Property:P230)）、`wikidata_reviewed_at`（复核日期） | 只作为线索。缺少的代码写 `null`，不发明；两个代码至少要有一个 |
| 人工核对（官方资料） | `pilot_basis`（为何入选）、`operating_model`（`LCC`/`FSC`/`Hybrid`/`Other`/`Unknown`）、`group`、`hubs` | 每一项都带 `evidence`：`kind`、`source_url`（https）、`as_of`（该说法适用的日期）、`reviewed_at`（复核日期） |

规则：

- `operating_model` 为 `Unknown` 时 `evidence` 必须是 `null`；有分类就必须有证据。`group` 未知写 `null`，`hubs` 未知写 `[]`。
- 证据类型 `kind`：`airline_official`（航司官网）、`group_disclosure`（集团披露）、`regulator`（监管机构）；`pilot_basis` 另可用 `airport_official`（机场官方时刻）。机场资料不能证明分类、集团或枢纽。
- Wikidata 与 Wikipedia 的地址不能作为证据：它们只提供名称与代码，分类、集团和枢纽不能由它们、品牌、代码共享关系或营销号反推。
- 同一集团的不同实际航司各占一行，不合并。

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
| `invalid_date` | 不是真实存在的 `YYYY-MM-DD` 日期 |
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
2. 对每个航司，在 [Wikidata](https://www.wikidata.org/) 找到实体，记录实体 ID、标签、P229、P230 与复核日期；不复制全量数据。
3. 分类、集团、枢纽只在航司官网或集团披露等官方页面确有说法时填写，记录页面、适用日期与复核日期；否则写 `Unknown`/`null`/`[]`。
4. 用 `-canonical` 整理后运行 `-strict` 校验，再提交。

## 测试

全部离线、使用固定夹具：`go test ./internal/flight/airlines/ ./cmd/flight-check-airlines/`，覆盖规范输出与重复运行一致、乱序与未规范化输入的稳定排序、重复/冲突代码、缺失代码、`Unknown` 值、证据规则、严格解码、同一集团不同航司单列，以及真实种子必须有效且不含合成数据。

## 当前限制

- 真实种子还没有任何航司，见“覆盖缺口”。
- 校验只检查证据的形态（类型、https 地址、日期），不联网验证页面内容，也不判断说法是否真实；这靠维护时的人工核对。
- 目录不接入 [flight 服务](service.md)（没有航司 gRPC），也没有数据库、BFF、Web、定时采集、航线或航班数据、航班评分。
