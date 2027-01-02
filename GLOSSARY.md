# 领域词汇表

统一使用以下词汇命名 Issue、设计、代码和测试。尚未收录的概念先核对现有用语再补充。山海足迹的用语见 [功能描述](docs/trip-map/features.md)。

## 账号（usersrv）

| 术语 | 含义 |
| --- | --- |
| 账号 | 一个邮箱对应的共用用户，由 usersrv 保存；山海足迹与地铁足迹共用同一个账号，用户 ID 是 UUID |
| usersrv | 内部账号服务，保存邮箱、密码哈希、角色与账号状态，只被 BFF 经内部 gRPC 调用；唯一的账号来源 |
| 认证版本（`auth_version`） | 账号每次改变认证相关状态（改密码/首次设密、绑定/解绑外部身份、禁用/启用、授予/撤销角色、开始注销）加一；BFF 每个请求都复核，旧版本的会话和管理令牌随即失效 |
| 注销 | 删除共用账号**和**全部启用产品的数据（云端足迹、骑行者资料、照片等），由 BFF 的注销工作流编排并可重试；与“只删除云端数据”不同。OzID 的 `/close-account` 是网页入口；开始后账号即关闭，原 Cookie 是查看和继续它的唯一凭据，完成前不清除 |
| 退役（Logto） | 旧的外部身份提供方 Logto 已从运行时移除；旧表、旧数据与外部资源由运维按[退役文档](docs/usersrv/retirement.md)手动清理，服务不会自动删除 |

详见 [usersrv 规格](docs/usersrv/spec.md) 与 [后端初始化](docs/backend.md#usersrv-服务账号核心p1)。

## 文件服务（filesrv）

| 术语 | 含义 |
| --- | --- |
| filesrv | 内部文件服务：唯一持有 S3 配置与凭据、唯一读写 bucket 的服务，只接受 BFF 签发的 Ed25519 凭证，不调用其他服务；见 [ADR 0003](docs/adr/0003-filesrv-internal-file-service.md) |
| `file_ref` | filesrv 返回的不透明文件引用；tripmap 与 timeline 只保存它，不保存对象 key、bucket 或 URL，也不出现在浏览器可见的 `media_ref` 里 |
| 命名空间（namespace） | filesrv 里一类调用方的策略边界（`tripmap`、`timeline`）：大小上限、每小时预留数、上传窗口与下载链接时长；文件属于其创建时的命名空间和所有者 |
| 认领（claim） | `(file_ref, consumer, consumer_ref)` 一条记录，表示某个业务行在使用这个文件；最后一条认领被释放后文件进入 `deleting` 并排队物理删除 |
| 编排者 | BFF：唯一依次调用 filesrv 与业务服务的一方（预留、完成、释放）；业务服务之间、业务服务到 filesrv 没有调用 |
| 释放发件箱（`file_release_outbox`） | BFF 库里的表：业务删除已落库但 filesrv 暂不可用时，持久化待释放的认领并重试，保证不留永久孤儿 |
| 签名地址 | filesrv 签发的短时预签名 PUT（上传）或 GET（读取，默认 5 分钟）；字节不经过 BFF，也没有长期公开链接 |
| 账号数据删除（`DeleteAccountData`） | filesrv 在注销工作流里的清理器：同一事务删除该账号全部文件行并把对象入清理队列，之后由后台任务物理删除，所以对象存储故障不会卡住注销 |

## OzMail（mail）

| 术语 | 含义 |
| --- | --- |
| 托管域名 | 平台提供的邮箱域名，由 `mail-admin` 在控制台添加，委派管理员、账号上限和启停只保存在 mail 数据库里。不包括用户的自有域名；mail 只操作这两类域名，不碰同一 Workspace 客户里的其他域名 |
| 自有域名 | 用户自己的域名，加入某个托管域名所在的 Workspace；通过 DNS 验证后，所有者可以管理其中的邮箱、别名和群组 |
| 套餐 / 订单 | 可发放的规格 / 一次发放或购买（有效期与价格快照） |
| 购买单（Purchase） | 用户的一次新购或续费，含金额快照和名额预留；付款成功后才创建或延长订单 |
| 确认删除 | 管理员对停用满 30 天的邮箱作出的删除决定；没有它不会删除（账号注销的邮箱除外） |
| `mail-admin` | OzMail 管理员角色，独立于 `ozid-admin` 与 `metro-admin`，只能由运维 CLI 授予 |

详见 [OzMail 规格](docs/mail/spec.md)。

## 支付（billing）

| 术语 | 含义 |
| --- | --- |
| 支付单（Payment） | billing 的一次收款，对应产品的一个引用编号（OzMail 是购买单 ID）；只根据向 Stripe 查询的结果改变 |
| 交付（Settlement） | 把支付单的结果（到账、关闭、退款）交给产品并得到确认 |
| 主动对账 | billing 定期向 Stripe 查询未结束的支付单和退款，收不到回调时也能得到同样的结果 |
| 后台身份 | BFF 后台任务调用内部接口用的身份（角色 `platform-worker`），用户和管理员都不能取得 |
| `billing-admin` | 查询支付和退款的管理员角色，与其他角色互不包含，只能由运维 CLI 授予 |

详见 [billing 规格](docs/billing/spec.md)。

## 第三方登录（已实现，默认关闭）

以下术语对应 [ADR 0001](docs/adr/0001-third-party-auth-contract.md) 的已确认范围；KON-38 已加入基础模型与内部能力消息，KON-39/KON-40 已加入独立 Google/GitHub 身份校验 adapter；KON-41 已加入 usersrv 持久挑战、邮件交接、注册/身份事务、回执和通知；BFF 浏览器流程和 OzID 页面也已接入（见 [OzID 功能描述](docs/ozid/features.md)）。两个 provider 默认关闭，还没有用真实厂商验证过。

| 术语 | 含义 |
| --- | --- |
| 外部身份 | 挂在 usersrv 账号上的 provider 稳定主体，由 provider、issuer、subject 唯一确定；邮箱和用户名称不作为身份键 |
| 无密码账号 | 已验证 OzID 邮箱、尚未设置密码且至少绑定一个外部身份的正式账号；允许长期只使用第三方登录 |
| 注册开关 | 控制是否允许新建账号；关闭时已有账号的登录、主动绑定及恢复仍可用，独立于提供方启停 |
| 登录挑战 | BFF 保存的一次浏览器授权上下文，绑定 state、PKCE、nonce、意图和发起浏览器；usersrv 挑战只通过唯一流程引用关联它 |
| 操作挑战 | usersrv 为某账号、会话、认证版本及具体操作/目标保存的一次性授权上下文；邮件确认后仍需原浏览器最终提交 |
| 操作回执 | 按账号、操作和 mutation ID 记录的幂等结果；仅显示原请求结果，不授予继续登录或执行操作的权限 |
| 绑定时间 | 外部身份记录首次成功关联账号的时间，登录时不覆盖；解绑后重绑产生新身份记录和新绑定时间 |

## 世界视图（W1–W7 已实现）

| 术语 | 含义 |
| --- | --- |
| 世界视图 | 山海足迹中记录国家/地区、海外城市和旅行的独立视图；不改写中国足迹数据 |
| 世界文档 | 版本 1 的整体世界足迹数据，包含独立国家/地区标记、海外城市和每座城市的旅行 |
| 派生 `CN` | 根据中国足迹摘要点亮的中国；只在世界视图显示，永远不写入世界文档 |
| 世界账号缓存 | `shanhai-world-cloud-v1:<用户 UUID>`，保存当前目标、云端确认副本和待同步请求；与中国足迹账号缓存分离 |
| `pending` | 世界账号缓存中已经生成且不可改写的整体替换请求；包含 `request_id`、云端基线 `revision` 和文档快照 |
| 世界冲突 | 云端或另一标签页已有不同世界文档时暂停发送；用户可先导出双方数据，再选择以本机或云端为准 |
| 世界离线缓存 | Service Worker 使用的按目录版本区分的世界地图数据缓存和页面外壳缓存；只包含同源静态资源 |

详见 [世界视图功能描述](docs/trip-map/features.md)、[数据与地图说明](docs/trip-map/data-and-maps.md) 与 [世界视图规格](docs/trip-map/world-spec.md)。

## 用户中心与统一管理（T1–T6 已实现，其余待实现）

以下是 [OzID 与统一管理控制台规格](docs/ozid/spec.md) 确定的用语。OzID 的统一登录、重新认证与安全返回（T1）、统一注册验证与密码重置邮件（T2）、账号资料与设备会话页面（T3）已实现，见 [OzID 功能描述](docs/ozid/features.md)；统一管理控制台、平台管理员角色与用户查询（T4）、普通账号状态与 `metro-admin` 的安全修改（T5）、账号安全与管理审计查询（T6）已实现，见 [控制台功能描述](docs/admin/features.md)；OzID 网页注销页与失败恢复（T7）已实现，见 [OzID 功能描述](docs/ozid/features.md#账号注销t7)；产品入口收敛尚未实现。

| 术语 | 含义 |
| --- | --- |
| OzID | 跨产品用户中心的正式品牌，提供统一登录和用户自助账号管理；不是另一套账号来源 |
| 导航注册表（`navigation`） | BFF 配置：稳定应用 ID → 精确 origin 与允许的返回路径；`ResolveNavigation` 只从它生成返回地址，客户端传入的任何地址都不会成为跳转目标或 CORS 项 |
| 稳定应用 ID | `ozid`、`admin`、`trip-map`、`metro`、`timeline`、`mail`；不是主机名、Cookie domain 或跳转 URL |
| 统一管理控制台 | 独立于用户中心的管理站点，集中承载账号管理和 metro 等产品管理；不是只管理账号的 OzID Admin。T4 起存在（`apps/admin`，用户查询；T5 起可禁用/启用普通账号、授予/撤销 `metro-admin`），metro 分区待迁移，见 [功能描述](docs/admin/features.md) |
| 管理周界（`admin` 配置） | BFF 对管理接口的独立入口检查：来源 IP 白名单（空 = 全部拒绝）、受信代理链、精确控制台 Origin；与网关/`admin-web` 镜像的白名单是两道各自独立的防线 |
| 平台管理员 | 持有 `ozid-admin` 的用户，管理允许的账号状态和角色（T4 起可查询用户，T5 起可在网页修改普通账号状态与 `metro-admin`，不能改平台管理员；T6 起可查看账号安全与管理审计）；只能由运维 CLI 授予，不自动获得 metro 管理权，也不能被网页自助注销（usersrv 在 `BeginDeletion` 拒绝，对所有调用方有效；缺少的只是 OzID 自己的注销页） |
| metro 管理员 | 持有 `metro-admin` 的用户，只获得地铁管理权限；不自动获得用户管理权 |
| 共享浏览器会话 | 多个已接入应用通过同一 BFF 使用的登录会话；退出当前会话影响这些应用，但不同于退出所有设备 |

## 世界视图（W1–W7 已实现）

| 术语 | 含义 |
| --- | --- |
| 世界视图 | 山海足迹中记录国家/地区独立标记、海外城市与旅行的视图；中国在其中作为由中国足迹派生的 `CN` 点亮，不改变中国视图的数据 |
| 世界文档 | `kind: "world"`、`version: 1` 的国家/地区与海外城市数据结构，本机、备份和云端使用同一语义 |
| 世界目录 | 世界视图可搜索的国家/地区目录；包含没有可点击几何的小区域，并记录边界来源、授权与版本摘要 |
| 世界数据缓存 | 世界地图、目录和页面外壳的同源离线缓存；缓存由版本与 SHA-256 清单绑定，更新失败时保留上一份完整副本 |
| 世界账号缓存 | 登录账号的 `shanhai-world-cloud-v1:<用户 UUID>` 缓存，保存云端确认文档、待同步目标与在途请求；按账号隔离 |
| 世界冲突 | 本机待同步文档与云端文档基于不同版本或内容产生的冲突，由用户导出后选择整份文档来源 |

详见 [世界视图功能描述](docs/trip-map/features.md) 与 [世界视图规格](docs/trip-map/world-spec.md)。

## 地铁足迹（metro）

| 术语 | 含义 |
| --- | --- |
| 城市 | 有地铁的城市，用 `slug` 标识。**不是**山海足迹的“行政区域/城市足迹” |
| 线路 | 一条地铁线，用 `code` 标识，属于一个城市 |
| 车型 | 一种列车型号（旧称 Rolling Stock），用 `code` 标识 |
| 车型专题 | 按车型编码或编组数筛选线路并按城市汇总的统计页 |
| 乘坐记录 | 用户标记“坐过”某条线路，可带年份 |
| 骑行者资料 | 用户的公开主页资料：昵称、简介、社交链接、是否公开 |
| 目录 | 城市、线路、车型、车型专题的统称，由管理员维护；变化时目录版本（`catalog_state.version`）加一 |
| 管理员 | 持有 usersrv 角色 `metro-admin` 的用户 |
| 管理令牌 | 供 MCP 客户端使用的长期凭证，由管理员创建，可吊销；以 `mcp_` 开头，BFF 只存摘要 |

详见 [metro 规格](docs/metro/spec.md) 与 [功能描述](docs/metro/features.md)。

## 航班数据（flight：离线机场导入与内网查询）

| 术语 | 含义 |
| --- | --- |
| 试点机场目录 | `cmd/flight-import-airports` 从本地 OurAirports `airports.csv` 生成的少量机场 JSON；入选只表示被请求并导入成功，不代表该机场之间存在或当前有直飞航线 |
| 已核对时区 | 人工对照 IANA tzdb `zone1970.tab` 确认过的“机场 → IANA 区域”映射；没有核对的机场输出 `unknown`，不从 UTC 偏移或国家猜测 |
| 输入摘要（`input_sha256`） | 实际读入的 `airports.csv` 字节的 SHA-256，用来确认复跑使用同一份快照 |
| flight 服务 | `cmd/flight`：启动时校验并加载试点机场目录 JSON，建立内存索引，只经内部 gRPC（`flight.v1`）回答 `GetAirport` / `ListAirports`；没有数据库、对象存储、公网路径或打分，默认不部署 |
| 目录快照 | flight 服务加载的那一份机场 JSON；响应里的 `CatalogInfo`（来源、许可、版本/日期、`input_sha256`）描述它，未提供的元数据保持未设置 |
| 试点航司目录种子 | `internal/flight/airlines/seed/airlines.pilot.json`：小型、人工维护的航司目录，目前是 23 家“东亚与东南亚试点机场所在国家和地区的知名航司查询样本”，逐家对照过香港机场官方目录（不代表航班、航线、完整清单或实际承运）；名称和 IATA/ICAO 取自 Wikidata（CC0）作线索，分类、集团、枢纽只在有官方证据时填写，否则 `Unknown`/`null`/`[]`；不代表航线或承运关系 |
| 航司范围声明（`scope`） | 种子里的 `undetermined`/`explicit`：没有已核对的名单时为 `undetermined`，此时不得列出任何航司，避免合成名单冒充覆盖；有航司时为 `explicit` 并写明名单来源与不代表什么 |
| 适用日期（`as_of`）与复核日期（`reviewed_at`） | 证据里来源声明的适用日期（来源没给就是 `null`）和人工核对的日期（必填）；复核日期不得充当适用日期 |
| 合成夹具 | `internal/flight/airlines/testdata/synthetic.json`：虚构航司，只用于测试规则，不是真实数据 |
| 航线韧性 PoC | `internal/flight/poc` 与 `cmd/flight-poc`：离线读取手工提供的观测 JSON，按有向机场对（`origin→dest`）输出分析；只用标准库，不联网、不读时钟，不接 flight 服务、数据库、BFF 或 Web，没有综合评分 |
| 航班计划（`schedules`） | PoC 里一条有向航线上的一个实际承运航班号，列出观测到它的当地日期与出发时间；没有列出的日期只表示未观测到，不说明停飞 |
| 航班实例（`flights`） | 一个航班计划在某个出发地当地日期的一班，频次与份额都按它计算；代码共享行合并进同一班，营销航班号保留为列表供人工核对，同日不同出发时刻算作同一班并记为冲突 |
| 覆盖窗口（`coverage`） | 数据源声明查询过的出发地当地日期范围，`complete` 表示窗口内列全了该航线所有承运人；不完整时“0 班”只表示未观测到 |
| 班次份额 HHI（`market_hhi`） | 各实际承运航司班次份额的平方和（0–1）；只反映观测到的班次 |
| 独飞判定（`status`） | `confirmed_exclusive`（覆盖完整且窗口足够长时只有一家）、`single_observed`（只观测到一家，不等于独飞）、`multi_operator`（观测到两家及以上）、`undetermined`（数据不足）；不生成风险分 |
| 集团独飞判定（`group_status`） | 对航司集团作同样的判定，另有 `multi_group`（观测到两个及以上已知集团）；集团只取自输入，不从品牌或代码共享推断，集团未知而影响结论时为 `undetermined` |
| 廉航班次占比（`lcc_share`） | `LCC` 航司的航班实例数占比，`Hybrid` 不算；任一实例的航司类型未知时为 `null`，不是 0 |

详见 [试点机场目录导入](docs/flight/airport-catalog.md)、[试点航司目录种子](docs/flight/airline-catalog.md)、[flight 服务](docs/flight/service.md) 与 [航线韧性离线分析](docs/flight/poc.md)。
