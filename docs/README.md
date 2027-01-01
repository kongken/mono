# 项目文档

这里记录仓库的当前约定与各产品的功能和数据说明，供产品讨论和后续开发共同使用。产品文档放在 `docs/<产品>/`（山海足迹：`docs/trip-map/`；地铁足迹：`docs/metro/`），其余文档描述共用的后端、BFF、部署和仓库布局。

| 文档 | 内容 | 何时更新 |
| --- | --- | --- |
| [功能描述](trip-map/features.md) | 使用流程、交互规则、统计口径、验收场景和功能限制 | 用户可见功能发生变化时 |
| [数据与地图说明](trip-map/data-and-maps.md) | 足迹结构、本地保存、备份格式、地图来源、区域索引、世界地图数据及世界数据结构与存储 | 存储、备份或地图数据发生变化时 |
| [世界视图规格](trip-map/world-spec.md) | 已实现（W1–W7）：国家/地区着色与海外城市点位的范围、数据模型 v1、点亮与统计口径、存储键、云端并发模型、地图数据要求、分阶段交付与验收追踪；当前行为以[功能描述](trip-map/features.md)和[数据与地图说明](trip-map/data-and-maps.md)为准 | 世界视图的规格、范围或决策变化时 |
| [公开分享页与预览图](trip-map/sharing.md) | F6 的快照模型、公开接口、隐私规则、预览图资源、部署配置、限制和测试覆盖 | 分享功能、配置或限制变化时 |
| [前后端 monorepo 布局](monorepo.md) | 前端 workspaces（`apps/`、`packages/`）与 Go 服务的目录约定、共享包职责、新增应用步骤、Cloudflare Pages 构建设置 | 目录结构、workspace 包或静态托管构建设置变化时 |
| [Timeline 文字记录](timeline/features.md) | 账号隔离的记录字段、排序筛选、回收站、revision/mutation 幂等和网页书签校验边界 | Timeline 记录行为、接口或限制变化时 |
| [OzMail 规格](mail/spec.md) | 范围与阶段、数据、邮箱状态与生命周期、托管域名限制、权限与安全、错误原因 | OzMail 的规则、状态、数据或安全约束变化时 |
| [OzMail 功能描述](mail/features.md) | 用户端页面、验收场景与自动化测试的对照、当前限制 | OzMail 用户可见行为变化时 |
| [OzMail 运维说明](mail/operations.md) | mail 服务与 BFF 配置、Google 授权范围、部署与回滚、告警处理、上线前的手动验证 | mail 的配置、scope、部署或告警变化时 |
| [billing 规格](billing/spec.md) | 支付服务的范围、数据、支付单与退款状态、回调与主动对账、把结果交给产品、账号注销、安全规则、错误原因与需要管理员处理的情况 | 支付的规则、状态、数据或安全约束变化时 |
| [billing 运维说明](billing/operations.md) | billing 与 BFF 配置、Stripe 权限与回调事件、部署与回滚、告警处理、上线前的手动验证 | billing 的配置、Stripe 接入、部署或告警变化时 |
| [FIRE 计划规格（fire）](fire/spec.md) | 待实现（P0 规格，MONO-32）：免登录测算与每月更新的范围和分期、养老金与资产推算规则、城市参数版本与核对状态、未登录数字的保留、数据与并发、变化原因的拆分算法和虚构例子、100 岁上限的显示、提醒邮件、导出/删除/注销、隐私、验收场景与待确认事项 | 规格的范围、算法、数据或决策变化时 |
| [试点机场目录导入（flight）](flight/airport-catalog.md) | `cmd/flight-import-airports` 离线读取本地 OurAirports `airports.csv`：获取输入与运行、JSON 字段、来源/许可/输入 SHA-256、诊断与警告、已核对的 IANA 时区映射、测试和限制（仅导入；机场入选不代表有航线） | 机场导入的字段、诊断、时区映射或来源变化时 |
| [OurAirports 全量离线导入（flight）](flight/ourairports-offline.md) | 三份本地 CSV 的独立离线版本、19 个机场字段、来源及摘要、缺失/冲突/关联报告、失败与并发发布规则、官方规模冒烟 | 全量离线格式、质量规则或运行方式变化时 |
| [全球机场目录索引与分页查询（flight）](flight/airport-directory.md) | `internal/flight/airportdir` 与 `flight.v1.AirportDirectoryService`：只读载入全量离线版本（manifest/摘要/格式校验、未配置或损坏不影响老服务）、默认旅客范围与显式全量范围、代码候选与 GPS/本地码规则、有界稳定分页与快照/查询绑定令牌、按源 ID 详情、官方规模冒烟（加载、内存、查询、响应大小）与限制 | 全量目录查询契约、加载规则或规模数据变化时 |
| [全球机场目录的 PostgreSQL 存储与只读后端（flight）](flight/airport-directory-postgres.md) | `migrations/flight` 版本化迁移、`cmd/flight-airportdb` 的校验导入/事务发布/回滚、导入写与运行读的权限分离（`roles.sql.example`）、`airport_directory.backend: postgres` 显式只读查询后端、与快照后端的响应一致性、故障隔离（数据库问题只让目录方法 `UNAVAILABLE`）、官方规模数据（导入耗时、索引大小、查询耗时）、运维步骤与剩余迁移条件（默认不启用，未部署） | 目录数据库表结构、权限、导入/发布流程、后端配置或规模数据变化时 |
| [试点航司目录种子（flight）](flight/airline-catalog.md) | `internal/flight/airlines` 与 `cmd/flight-check-airlines`：Wikidata CC0 线索字段与官方证据人工字段的区别、规范化与冲突校验、`Unknown` 规则、稳定规范输出、合成夹具、23 家航司查询样本及其覆盖缺口、适用日期未知规则、flight 服务端的可选加载与 `GetAirline`/`ListAirlines` 语义与维护步骤 | 航司种子的字段、校验规则、名单范围或来源变化时 |
| [flight 服务（机场目录与内网查询）](flight/service.md) | `cmd/flight` 启动时校验并加载导入的机场 JSON、内存索引、内部 gRPC `GetAirport`/`ListAirports` 与可选的 `GetAirline`/`ListAirlines`、`/readyz`、凭证与就绪规则、运行方式、测试和限制（机场入选不代表有航线；不接 S3/filesrv 或数据库） | flight 服务的契约、配置、校验或限制变化时 |
| [机场目录快照的受控发布与回滚（flight）](flight/catalog-release.md) | filesrv 系统制品层（不可变版本、校验和、当前/上一版本指针、保留与清理，与用户附件完全隔离）、BFF 发布编排（`/ops/flight/catalog/...`：发布者令牌、来源网段、审计）、flight `LoadCatalogSnapshot` 原子落盘与换索引、`catalog.mode: managed`、失败语义、命令示例（保留示例域名）、测试与限制（不含浏览器管理页、供应商实时数据、定时拉取与生产变更） | 系统制品契约、发布流程、保留策略、发布配置或失败语义变化时 |
| [航线韧性离线分析（flight PoC-1）](flight/poc.md) | `internal/flight/poc` 与 `cmd/flight-poc`：离线读取手工提供的航班观测 JSON，按有向机场对输出承运航司数与集团数、航班计划与实例、日/周频次、廉航占比、班次份额 HHI、观测最大/平均间隔，以及航司独飞与集团独飞的判定和置信度（`confirmed_exclusive` / `single_observed` / `multi_operator` / `multi_group` / `undetermined`）；输入格式、代码共享去重、号码规范化、时区与覆盖窗口口径、手算样例、合成夹具与 golden、退出码、边界守卫与限制（不联网、不接服务/数据库/BFF/Web，无综合评分，未部署） | PoC 的输入格式、口径、判定规则或命令变化时 |
| [机场查询预览（flight）](flight/preview.md) | 独立 `flight` 服务镜像与发布检查、opt-in 预览配置（flight、BFF 叠加片段、Compose 叠加）、官方 OurAirports 目录的生成与来源记录、安全边界、可重复的端到端验收、换目录/重启/首次就绪检查与回滚、已验证与待人工验收的上线清单（保留示例域名，未部署） | 预览镜像、预览配置、验收脚本或回滚步骤变化时 |
| [机场查询 Web（apps/flight）](flight/web.md) | `apps/flight` 的搜索与详情规则、只读查询端口与 BFF 客户端（匿名、`credentials: omit`）、“不回落到合成数据”的构建门、Pigment Mist 视觉风格与设计令牌（`apps/flight/DESIGN.md`、`src/styles/tokens.css`）、官方出港板链接表、航司查询样本页面（切换、搜索、未知值、样本提示、未配置/不可用）、可选机场地图（`VITE_FLIGHT_MAP_STYLE_URL` 构建开关、`packages/map-core`、懒加载、署名、降级与匿名请求）、命令、mock 与真实链路测试、构建与发布模板（未部署） | 机场查询页面、可选地图、视觉令牌、数据源、构建门或官方链接变化时 |
| [Oz 地图功能描述（apps/maps）](maps/features.md) | 独立静态地图 Web App 的 MapLibre 全屏地图、标准地图（默认）与游戏地图主题切换、`#map=zoom/lat/lng` 视角链接、定位与点选坐标、地点收藏（浏览器本地）、错误状态、样式配置、命令与验证（无后端、账号或 API Key；未部署） | 地图页面、样式配置、主题、收藏或链接规则变化时 |
| [城市经营原型规格（apps/city-operator）](city-operator/spec.md) | Phase 0 的纯前端单人经营沙盘：范围与不做的事、上海与杭州两座城市与选城、H3 数据包（来源、日期、校验和、快照与复现、字段、构建方式与规模）、地租/客流/竞争的校准（已知数据与玩法假设）、经济规则与全部公式参数（需求分流、容量、地租推高、总部管理费、定价、升级与关店、周末与事件、三家电脑公司）、界面与热力图、按城市隔离的存档、样式配置、命令、单元与浏览器测试覆盖、30 天平衡观察、Phase 1 迁移边界与已知限制（无后端、账号或 API Key；未部署） | 规则、参数、数据包、界面或限制变化时 |
| [Oz 地图搜索目录](maps/search-catalog.md) | 地图城市与机场搜索的离线目录：范围、来源与许可（OurAirports、GeoNames）、快照与摘要、更新脚本、匹配规则与局限 | 搜索目录的地点、来源或匹配规则变化时 |
| [城市脉搏 PulseGrid 规格（apps/pulsegrid）](pulsegrid/spec.md) | 独立纯前端可玩原型：5 分钟单人对规则 AI 的街区抢占与极速投递（上海外滩—苏州河—人民广场与广州荔湾沙面—上下九—永庆坊两张地图，可选）；规则与数值、规则 AI、离线 OSM 路网图包（构成、来源与许可、重新生成方式、广州快照校验和）、选图与状态隔离、两张图的可达性/瓶颈/订单分布/平衡数据、MapLibre 暗色战术底图与 `VITE_PULSEGRID_STYLE_URL`、10 Hz 确定性引擎、错误状态、单元与 Playwright 测试覆盖、平衡与试玩记录、限制与 ODbL 署名（无后端、账号或 API Key；未部署） | 规则、图包、样式配置、界面或测试覆盖变化时 |
| [Docker 镜像与 Actions](docker-images.md) | 前端、BFF、tripmap、metro、usersrv 与 filesrv 镜像，构建发布触发和运行配置 | 镜像或发布流程变化时 |
| [部署与发布](deployment.md) | 同源反代、Secret、密钥轮换、内网监听、健康探针、Legacy 导入 | 部署拓扑或运维流程变化时 |
| [BFF（公网入口）](bff.md) | 公网 Connect、内部 gRPC 与 Ed25519 凭证、跨域与配置 | BFF 路由、配置或拓扑变化时 |
| [第三方登录契约、数据模型与迁移回滚方案](adr/0001-third-party-auth-contract.md) | Issue #103 的 Google/GitHub 契约、数据模型、跨服务消费、锁序、迁移回滚与 A01–A21 证据映射；S1/S2/S3a/S3b 已通过，S3c usersrv 安全核心待审、BFF/OzID 完整流程待实现 | 第三方登录契约或实现边界变化时 |
| [Timeline 附件与 MCP 服务边界契约](adr/0002-timeline-attachments-and-mcp-boundary.md) | Timeline 附件与 MCP 的唯一边界草案：MediaObject 状态机与 revision/删除回执、`entry_ref`/`media_ref` 映射与脱敏、记录 mutation 持久幂等回执，以及待实现缺口登记 | 附件、MCP 或记录写操作边界变化时 |
| [filesrv 内部文件服务](adr/0003-filesrv-internal-file-service.md) | 对象存储收口到唯一持有 S3 的 filesrv：`file_ref`、认领（claim）模型、BFF 编排与 `file_release_outbox`、预签名上传与短时读取、账号注销清理、无迁移的前提、阶段 1–6 与验证 | 文件存取、认领、清理或存储边界变化时 |
| [OzID 与统一管理控制台规格](ozid/spec.md) | 已确认范围；T1（登录、重新认证、安全返回）、T2（统一注册验证与密码重置邮件）、T3（账号资料、密码与设备会话管理）与 T4（受控统一管理控制台与用户查询）、T5（普通账号状态与 metro-admin 的安全修改）、T6（账号安全与管理审计查询）、T7（账号注销与失败恢复）T8（metro 管理功能迁入控制台，浏览器管理周界随之切换）与 T9（MCP 独立来源白名单 `mcp.allowed_cidrs`）已实现，其余待实现：产品入口收敛及分阶段验收 | 用户中心或统一管理控制台的规格、范围与评审结论变化时 |
| [OzID 与控制台整体验收（T12）](ozid/acceptance.md) | #77 验收项到实现与测试的映射、真实网关与浏览器验收（两组保留域名）、最终来源策略、旧邮件交接与 TTL 过渡清单、各场景的证据归属、已定位修复的失败与运维待验项 | 验收范围、来源策略或网关示例变化时 |
| [OzID 功能描述（T1、T2、T3）](ozid/features.md) | 已实现：`apps/ozid` 的登录、注册、找回密码、邮件落地页（注册验证、密码重置）、概览、密码重新认证，以及资料、改密码与设备会话页面（含 BFF `RevokeOtherSessions`），邮件链接统一落到 OzID 与返回上下文随挑战保存，BFF `ResolveNavigation` 与 `navigation` 注册表、安全返回规则、同站点跨域会话不变量、构建/镜像/运行、验证分层与限制 | OzID 页面、导航规则、配置或部署变化时 |
| [统一管理控制台功能描述（T4、T5、T6、T8）](admin/features.md) | 已实现：T8 的 metro 目录管理（城市、线路、车型、专题、导入/导出、目录审计、管理令牌）迁入控制台，其管理接口与令牌接口并入管理周界，验证密码前的输入草稿只存在本标签页、失败时不离开页面（`@kongken/metro-core` 共享纯函数）；T6 的账号安全与管理审计查询（`ListSecurityAudit`：渠道与操作者显式区分、筛选与稳定翻页、重放的精确原始关联、读取本身被审计、脱敏）；T5 的普通账号禁用/启用与 `metro-admin` 授予/撤销（原因、目标版本、变更 ID 幂等回执、近 15 分钟密码认证、同事务审计）；`apps/admin` 独立控制台（匿名跳 OzID、无权限不循环、按真实角色分区）、只读用户查询（`UserAdminService.ListUsers/GetUser`）、管理周界（来源白名单、受信代理链、控制台 Origin、会话与 `ozid-admin` 角色，页面/资源/SPA fallback 与 BFF 管理读接口各自独立限制）、`ozid-admin` 的 CLI 授予与注销保护、`admin-web` 镜像与网关示例、验证分层与限制 | 控制台页面、周界规则、配置或部署变化时 |
| [后端初始化](backend.md) | 已确定的技术栈、开发环境、文件与 Consul 配置及路径前缀、健康接口、数据库模型、版本化数据库迁移（`migrations/tripmap/`）、Timeline 与 Tripmap 共享数据库的拓扑与升级（`cmd/migrate-shared`）和验证方式 | 后端基础设施、接口、schema 或迁移文件（含 filesrv 的部署与配置）变化时 |
| [后端功能调研](trip-map/backend-research.md) | 引入后端后可扩展的功能、数据模型与接口草案、同步与迁移、技术选型倾向、分阶段交付和待决问题（待实现，非当前行为） | 后端方向的决策或范围发生变化时 |
| [地铁足迹功能描述](metro/features.md) | 页面与登录、标记与公开主页、管理后台、导入导出、管理令牌与 MCP 的用户可见规则、验收场景（前端 17–21）与限制 | 用户可见功能发生变化时 |
| [usersrv 自建用户系统规格](usersrv/spec.md) | 取代 Logto 的邮箱＋密码用户系统：已确认要求、数据与安全参数、分阶段交付（P1–P6，均已实现）、逐阶段实现状态登记与验证状态（实现后的当前行为以 [后端初始化](backend.md#usersrv-服务账号核心p1)、[邮件模块](backend.md#usersrv-邮件模块p2)与[账号流程](backend.md#usersrv-账号流程p3)为准） | 规格范围或阶段状态变化时 |
| [Logto 退役与手动清理](usersrv/retirement.md) | 退役的外部资源、旧表、Redis 状态、测试数据与 S3 对象：目标、范围、顺序、回滚与验证状态；全部手动执行 | 退役对象或脚本变化时 |
| [usersrv 邮件厂商手动冒烟测试](usersrv/mail-smoke-test.md) | 启用 Mailgun、SendGrid、SMTP、SMTP2GO 前由运维手动执行的验证步骤；自动化测试只连本地假服务，不连真实厂商 | 邮件 adapter、跟踪或配置要求变化时 |
| [地铁足迹（metro）规格](metro/spec.md) | 第二个产品的目标、决策、数据模型、接口、admin 与 MCP（账号与角色已改由 usersrv 提供）、`apps/metro`、分阶段交付、验收场景与待决问题（P0–P7 均已实现；实现后的当前行为以功能描述、[后端初始化](backend.md#metro-服务地铁足迹) 与 [BFF](bff.md) 为准） | 规格范围或决策变化时 |
| [Metro 地理包（OSM 抽取与映射表）](metro/osm-geo.md) | B 线 M2：`internal/metro/osmgeo` 与 `cmd/metro-osm-build` 的合规边界、`metro-osm-bindings/1` 映射表字段与增量维护、抽取规则（多 PBF 跨省合并、孤立 route、残留 construction 标签、五种制式、stop/platform 优先级、10 m 简化）、输出契约（`manifest.json` / `NOTICE` / `report.json` / 内容哈希目录）、内容类型与压缩、发布到任意 S3 桶与回滚、实测体积与耗时、已知限制 | 映射表、抽取规则、输出契约或发布方式变化时 |
| [项目协作说明](../AGENTS.md) | 开发约定、文档同步和验证要求 | 协作流程发生变化时 |
| [Issue tracker](agents/issue-tracker.md) | GitHub Issues 操作、父子任务和依赖约定 | 任务跟踪方式变化时 |
| [Triage labels](agents/triage-labels.md) | 五类标准分流角色与 GitHub 标签映射 | 标签词汇变化时 |
| [Domain docs](agents/domain.md) | single-context 领域词汇表与 ADR 的布局和读取规则 | 领域文档组织方式变化时 |
| [项目运行说明](../README.md) | 安装、开发、构建和地图维护命令 | 项目启动方式发生变化时 |

## 维护方式

功能修改与对应文档一起完成。先描述用户可观察到的结果，再写规则和限制；使用“省级区域”“城市足迹”“省份独立标记”等已有术语。

现有文档描述已实现行为。新增文档应在上表登记，尚未实现的功能应明确标为待实现。区域数量以地图检查脚本和当前数据为准。
