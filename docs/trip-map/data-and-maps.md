# 数据与地图说明

> **世界视图（已实现本机模式、云端后端及前端账号同步）：** 世界数据结构、存储键与界面的设计见 [世界视图规格](world-spec.md)，不改变下文任何现有结构或存储键。世界地图的边界数据、目录和加载器见下文“世界地图数据”；世界数据结构、本机存储、账号缓存、备份导入导出与编辑界面见“世界数据结构与存储”。云端文档接口、并发控制、账号缓存、离线待同步、冲突选择与账号注销清理已实现，见 [后端说明](../backend.md)“世界足迹云端文档”。

## 足迹数据结构

存储键为 `shanhai-travel-v2`，当前结构版本为 `2`（F5：城市足迹下有旅行子记录）。本地存储与导出备份使用同一结构；读取同时接受版本 `1` 与 `2`，导出一律为 `2`。`shanhai-travel-v1` 是 F5 之前版本使用的键，仍可能被尚未刷新的旧页面写入：新版只读取它（当 `shanhai-travel-v2` 不存在时作为数据来源），从不写入或删除，键名里的 `v1`/`v2` 是存储位置的代际，与 `version` 字段无关。

```json
{
  "version": 2,
  "visits": [
    {
      "code": "330100",
      "name": "杭州市",
      "province": "330000",
      "color": "#719fc6",
      "trips": [
        { "id": "legacy-330100", "date": "2026-10-12", "note": "西湖漫步" },
        { "id": "t0mgx3k1y8c4f2a9z", "date": "2027-03-05", "note": "樱花季" }
      ]
    }
  ],
  "provinces": {
    "330000": "#4b937d"
  }
}
```

| 字段 | 含义与约定 |
| --- | --- |
| `version` | 数据结构版本，接受 `1` 或 `2`，其他值进入读取失败保护 |
| `regionVersion` | F10 写入/导出时另带的区域内容摘要 `sha256:…`；与结构版本独立。上例省略此字段的旧备份仍可读；未知或更新版本进入保护，不按空数据覆盖 |
| `visits` | 城市足迹数组，每个 `code` 唯一 |
| `code` | 城市或区县 ID，以字符串保存 |
| `name` | 当前区域索引中的显示名称 |
| `province` | 所属省级区域 ID，以字符串保存 |
| `color` | 五种足迹色彩之一，属于城市 |
| `trips` | 该城市的旅行数组，可以为空（城市打卡保留）；每次旅行的 `id` 在整个文件内唯一 |
| `trips[].id` | 稳定 ID，匹配 `^[A-Za-z0-9_-]{1,64}$`；新旅行为 `t` 加 9 位时间（base36）与 8 位随机字符，版本 1 迁入的为 `legacy-<区域 ID>` |
| `trips[].date` | `YYYY-MM-DD` 格式的真实日历日期，或空字符串；年份 `0000` 与前后端的 Go `time.Parse` 一致地被接受（`0000-02-29` 有效，因为公元 0 年按闰年计），`packages/fixtures/trip-dates.json` 的有效与无效日期同时由前端测试和后端测试校验，保证两端判断相同 |
| `trips[].note` | 备注字符串，最多 1000 个 UTF-16 码元 |
| `provinces` | 省份独立标记，键为省级区域 ID，值为颜色 |

版本 1（每个城市一条 `date` / `note`）读取时转为每城市一次旅行，ID 为 `legacy-<区域 ID>`，日期与备注（包括空记录）原样迁入；服务端用同一规则，所以同一条旧记录在不同设备上升级后 ID 相同、可以合并。存储时旅行按 ID 升序，同样数据得到同样的形状。**不加人为的小上限**：旅行数量、文件内旅行总数没有额外限制，已存在的合法备份不会因为新增限制而无法无损读取；导入文件大小上限为 32,000,000 字节。

版本 1 里 `date` 符合 `YYYY-MM-DD` 格式但不是真实日历日期（如 `2026-02-30`）的记录，读取、导入和账号缓存升级都不会静默清除日期或改写备注：本地读取与账号缓存进入保护流程，导入先提示；用户明确选择“清除不存在的日期”后，只清空这些日期，备注、其余日期和其他记录保持不变。其他无效记录仍按原有规则拒绝或在“恢复可识别的记录”中丢弃。

颜色映射为：山野绿 `#4b937d`、日落黄 `#e2af5c`、珊瑚橙 `#d88370`、海岸蓝 `#719fc6`、暮光紫 `#a08cbd`。

新探索省份的独立标记或第一条城市足迹，按全国已探索省份的记录代表色选择使用次数最少的颜色（每省计一次，独立标记颜色优先）；已有记录代表色时沿用。后续城市足迹选择本省现有城市足迹中使用次数最少的颜色。使用次数相同时按上述颜色顺序选择；新记录仍保存具体颜色值，既有手选颜色不重新计算；颜色规则不受旅行次数影响。

业务行为见 [功能描述](features.md)。保存城市会原位替换原 ID 的记录（新城市追加到末尾）；记录代表色优先取独立省份标记的保存颜色，否则取该数组中第一条所属城市记录，用于新记录的颜色分配。全国地图显示颜色另根据本地全国地图共同边界的邻接表，为全部 34 个省份确定固定配色：优先处理已有邻居颜色种类最多的省份，再按邻居数量及区域 ID 排序；排除邻居已用颜色后选择全局使用次数最少的颜色，同次数时按调色板顺序选择。只显示已探索省份的固定颜色，相邻省份不同色优先于颜色数量均衡，不承诺各颜色数量相等，列表与全国分享图片沿用同一映射；不写回存储，不依赖城市记录顺序或旧备份中的颜色，

## 本地存储与兼容性

- 启动时读取并校验本地 JSON（逻辑在 `apps/trip-map/src/lib/persistence.ts`），只在用户编辑、导入或处理保护窗口后才写入完整数据，仅打开页面不改写。写入前检查 `shanhai-travel-v2` 的存储文本仍是本页上次读取或写入的版本，否则暂停并交给用户选择；覆盖前把**对方页面的原文**另存为 `shanhai-travel-v2-conflict-<时间戳>`，保存失败时必须先导出同一份原文（页面按导出的确切文本校验，对方又写入新内容则需重新导出）。首次从旧键升级写入前，先把旧键当时内容的摘要写入 `shanhai-travel-v2-legacy-seen`（写入失败则拒绝保存）；之后旧键的摘要与该记录不同，说明旧页面又写入了内容，新版提示用户合并、导出或保留在旧位置，不会自动覆盖也不会删除。原文本一直保留在旧键里，不再额外复制备份。这些副本不会自动清理。
- 存储按浏览器和网站来源隔离，协议、主机或端口不同会使用不同存储；开发预览与正式站点不会自动共享记录。
- 后端 PostgreSQL/Redis 基础设施（对象存储在独立的 filesrv）已初始化，详见 [后端初始化](../backend.md)。配置后端并登录后，足迹以服务端确认副本与本机待同步差异做三方合并：前端批量发送显式目标变更（城市足迹按区域 ID、省份标记按省份 ID，逻辑在 `apps/trip-map/src/lib/sync.ts`），不会整体覆盖云端；本地足迹迁移上云（F2）在前端把迁移结果作为一次目标变更交给同一同步引擎，不改变存储结构版本。账号缓存 `shanhai-cloud-v2:<用户 UUID>`（`saved`、祖先副本 `confirmed`、`revision`、待发批次 `pendingBatch` 及其原 mutation ID、整体提交意图 `atomic`）是账号离开页面、被 OzID 登录或其他应用退出打断时的唯一保护：每次编辑先写入它再发送，离开前保存失败则不离开；返回后只按 `Me` 的用户 UUID 找回它；切换账号只清理其他账号没有未同步内容的缓存；T10 没有改变任何存储键或字段，匿名本地足迹（`shanhai-travel-v2` / `v1`）和旧数据读取保护不被账号流程读写。
- 登录相关的浏览器存储：`shanhai-session-v1`（用户信息及可选 `expiresAt` 提示；会话令牌在 HttpOnly Cookie，不在 localStorage）、`shanhai-cloud-v2:<用户 ID>`（`{schema: 2, regionVersion, saved, revision, confirmed, pendingBatch?, atomic?}`；旧版页面使用的 `shanhai-cloud-v1:<用户 ID>` 仍可能被写入，新版只读取、不改写：`shanhai-cloud-v2:` 不存在时从旧键接管，之后以 `shanhai-cloud-v2-legacy-seen:<用户 ID>` 记录接管时旧键的内容摘要，旧键的摘要变化即被识别为旧页面的写入并提示用户。`atomic: true` 表示未同步的变更是整体提交（F2 迁移），跨刷新、失败、冲突保留，只在该批次被服务器确认或没有差异时清除并立即写入，超过 2000 项或没有批量请求能力时数据与该标记都保留、同步暂停，不会自动回退。`saved` 为页面目标足迹，`confirmed` 为最后确认的祖先足迹，`revision` 对应祖先；差异表示待同步新增、编辑或删除，原有 `{saved, revision}` 缓存兼容为已确认副本；没有 `schema` 的版本 1 缓存读取时转为版本 2，其中待发送批次里的城市操作改为兼容的旧版操作（`legacyUpsertVisit`），批次 ID 与 revision 保持不变，以便丢失响应后用原请求重放。`pendingBatch` 最多 2000 项（与批量同步上限一致；此前的前端读取上限 100 小于发送上限 600，会把合法批次判为损坏，已修复）。版本 1 缓存里的待发送批次从旧键原样接管，旧键本身不被改动。无法解析或任一副本校验失败时保留原始字符串并停止覆盖，供导出恢复）。前端启动时清理旧 `sessionStorage` 键 `shanhai-oauth-pending-v1`（旧版 OAuth 流程遗留），登录只用邮箱＋密码，没有任何回调处理。登录期间不读写本地足迹键；确认退出登录清除当前账号的 v2 缓存及会话（旧键只在新版已接管其当时内容或其中没有未发送内容时一并清除），不触碰本地足迹及其 `-unreadable-*` 副本；删除本项目云端数据成功后清除该账号的全部键（`shanhai-cloud-v2:`、`shanhai-cloud-v1:`、接管记录、迁移记录，即使旧键被旧页面改过或已无法读取）；其他账号的未同步或损坏缓存不自动清理。每次编辑先保存完整目标及祖先再发送，保存失败拒绝编辑；重连先三方合并，无整体云端覆盖。同记录冲突需用户选择，旅行日期不充当修改时间。浏览器清理存储或用户确认退出会丢失未同步修改，应先导出备份。
- 读取失败（JSON 无法解析、版本不是 1 或 2、记录未通过校验、日期不是真实日历日期）时保留原始缓存字符串，暂停自动保存，由用户选择导出原始数据、恢复可识别的记录或以空数据开始；后两者先把原始数据复制到 `<来源键>-unreadable-<时间戳>`（来源键是被读取的 `shanhai-travel-v2` 或旧键 `shanhai-travel-v1`；旧键里无法读取的内容永远不会被覆盖，只能导出）。恢复预览的“丢弃的旅行”包含整条城市记录无效时其内的旅行（版本 1 的城市计 1 次）。缓存不存在或为空属于正常首次使用。这些副本不会自动清理，也不会被应用读取。
- 身份与业务资料：usersrv 是唯一账号来源（邮箱、密码哈希、角色，用户 ID 为 UUID）。BFF `auth_browser_sessions` 保存 Cookie 会话哈希与 `auth_version`；tripmap `users` 只存业务 profile 与可重复的展示资料缓存，不保存密码。注销账号会通过 BFF 的注销工作流清理业务资料、对象与会话，并删除 usersrv 里的账号本身；同一邮箱再次注册得到新的 UUID 和空白业务数据。旧的 Logto 账号与测试数据不迁移，手动 SQL 的目标库、时机与 S3 限制见 [Logto 退役与手动清理](../usersrv/retirement.md) 和 [部署说明](../deployment.md#自建用户系统的数据迁移)。
- 云端快照（F3）：服务端 `snapshots` 表保存某一 revision 下全部城市足迹、旅行与省份标记的不可修改副本（gzip 压缩的 `SnapshotData`，`schema_version` 为 2 时含 `trips`；升级前保存的 `schema_version` 1 载荷每城市带一个日期与备注，读取和恢复时临时转为版本 2，存储内容不被改写，也不会因此丢失日期或备注）。快照用于恢复，不是备份文件格式：快照不能导出。新 `SnapshotData` 带 `region_version`，旧载荷没有此字段视为 legacy；按 F10 迁移表投影后预览/恢复，持久化载荷从不重写。未知版本、未映射或 ID 碰撞则拒绝预览/恢复；当前账号含退休 ID 时先完成区域迁移，再恢复快照。保留期限与数量见 [后端初始化](../backend.md)。
- 迁移相关存储：`shanhai-migrated-v1:<用户 ID>` 保存已迁移或已确认无需迁移的本机足迹指纹（条数与内容哈希）；不含足迹内容，退出登录不清除，本机足迹变化后指纹不再匹配，会重新提示。本机足迹键迁移前后不变。迁移必须在一个原子批次内完成（≤ 2000 项，超出时预览阻止）；本机旅行 ID 已被云端另一座城市占用时，上传使用新 ID（`<原 ID 前 40 个字符>-m-<区域 ID>`，必要时加序号）。旅行 ID 在同一账号内全局唯一（`trip_id` 唯一索引按用户）。
- 金门 `tw-09020`、连江县（马祖）`tw-09007` 保留原 ID，省份归属改为福建 `350000`。版本 1 的本地缓存、导入备份和账号缓存的 `saved` / `confirmed` 中，原归属台湾 `710000` 的这两项在校验时规范化到福建；名称及其余字段仍须通过严格校验，重复 ID 仍拒绝，恢复可识别记录也使用相同迁移。颜色、日期、备注及独立省份标记均保留，不移动或删除独立台湾标记。两个账号缓存副本同时规范化，保留待同步差异及 revision，不产生虚假的归属冲突。
- F10 的通用迁移表支持已审核的一对一旧 ID、名称或归属变化；只接受当前元组或明确历史元组，禁止同一个旧 ID 指向多个目标、重复元组、重用现存 ID 和未展平的映射链。映射后与另一个原始 ID 碰撞时停止整份迁移/部分恢复，保留原文；未登记变更仍走保护流程，不猜测或清空。
- 写入失败会显示保存异常提示，内存中的记录仍可导出；页面关闭后不能保证保留未写入数据。

## 区域索引版本与维护（F10）

- `packages/geo-data/data/regions.json` 与 `internal/tripmap/regions/regions.json` 保持逐字一致；`packages/geo-data/data/region-history.json` 保存已审核元组映射与支持的历史版本。`npm run prepare:regions` 生成 `packages/geo-data/data/region-catalog.json` 和 `internal/tripmap/regions/catalog.json`，其 `version` 是规范序列化 `{regions, mappings}` 的 SHA-256，包含名称、归属与迁移语义，而不是手动递增号。Go 启动时校验摘要绑定；`npm test` 和 `npm run check:maps` 检查生成文件与两端副本。
- 当前生产迁移表只有金门、马祖两条真实归属变化；`packages/fixtures/region-upgrades.json` 是前后端共用的退休 ID 测试夹具，不进入生产表。保持 34 省、497 区域、391 全国目的地；不修改 GeoJSON、旧存储键或 F5 的结构版本。
- 有效的本地原文在第一次覆盖为版本化数据前另存到 `shanhai-regions-original:<来源键>:<内容摘要>`；账号缓存的 `saved` / `confirmed` 与外层同时写当前版本，但 `pendingBatch` 的原请求、ID、revision 不改。区域副本写入失败拒绝覆盖。v1 独立旧键本身保留；F0 已保存或导出原文的显式恢复不重复强制复制。区域副本不被应用自动读取；本地副本不自动清理，账号退出/删除云端数据时删除该账号的副本，其他账号副本保留。
- 云端 `ApplyRegionUpgrade` 更新当前用户的区域元数据，ID 改号时原位保留城市行 ID、旅行稳定 ID/行 ID/时间与所有用户内容，迁移媒体的区域引用（含取消打卡后保留的文件），不改对象 key。schema 1 在城市 ID 改号前先将旧日期、备注转成 schema 2 的 `legacy-<原 ID>` 旅行。媒体不进入足迹快照，媒体-only 迁移不增加足迹 revision。已发布分享保持当时内容不变。
- 同步回执继续按冻结的 F9 线格式（只去除服务器时间、既有岛屿省份别名）计算，不能根据当前区域投影重新计算原请求摘要。旧已提交批次先查回执，区域版本不匹配也可安全答复既有回执；新写入才检查版本。前端只投影已确认祖先和增量日志，绝不重写待发送原请求；一条旧日志可投影为城市加旅行，但仍只消耗一个原 revision。

**更新顺序。** 先归档当前摘要到 `packages/geo-data/data/region-history.json.supportedVersions`，保留全部既有历史元组，为每个真实变更添加精确旧元组到当前目标的映射（链必须展平）；更新两份区域索引及涉及的静态地图资源，再运行 `npm run prepare:regions`、`npm run prepare:search`、其他受影响的地图/分享生成命令。生成器拒绝遗忘历史版本或删除旧映射元组。检查 maps、测试、前后端构建后先部署后端，再部署前端；用户确认云端迁移，不在启动时自动改写数据。未知未来版本、拆分、记录碰撞、省份 ID 变更与共同旅行跨账号 ID 改号不自动迁移；保留数据并由维护者处理。历史媒体重归属不会裁剪已接受的文件，目标桶已达上限时拒绝新增上传。

## 媒体数据（F4）

媒体不改变 `Saved` 或浏览器备份结构，也不进入云端足迹快照与 revision。`media_objects` 记录用户、不透明的 `file_ref`、MIME、大小与状态，另有 `region_code`、`filename`、`upload_id`、`request_hash`、`upload_expires_at`、`width`、`height`（对象、上传与缩略图 key 列已随 `file_refs` 迁移删除，key 只在 filesrv）。新增字段均有默认值或可为空，保留旧元数据；`(user_id, upload_id)` 对非空 ID 唯一，旧记录的空 ID 不受唯一约束影响。状态为 `pending`、`ready`、`deleting`。

关联使用与地图相同的城市区域 ID，媒体不依赖城市足迹的数据库行，也不会随足迹取消、迁移或快照恢复级联删除。F5 增加可空的 `trip_id`（默认空，旧记录保持原样），指向旅行 ID：它是软引用，没有数据库外键，因此删除旅行、取消城市或快照恢复都不会删除或改写媒体；上传时服务端要求该旅行属于同一用户和同一城市（版本 1 账号只接受 `legacy-<区域 ID>`），不可关联他人或其他城市的旅行。旅行已不存在时，文件仍在城市附件中可见并可单独删除。只有 filesrv 重新编码/验证后的文件可通过鉴权 RPC 取得短时签名地址，数据库不保存文件内容，tripmap 的媒体行只有不透明的 `file_ref`（没有对象 key 列）；PDF 保持原文件，照片转 JPEG 并生成缩略图，删除原元数据。

S3 key 属于 filesrv，在它配置的前缀下分为 staging 与正式对象，不使用文件名、区域名或客户端提交的路径，tripmap 看不到也不保存它们；预留、认领和物理清理队列都在 filesrv 的库（`migrations/filesrv/`），见[后端初始化](../backend.md#内部文件服务-filesrv)。tripmap 的 `media_objects` 记录 `file_ref`、状态与业务元数据，`tripmap_cleanup_objects`（原 `media_cleanups`）已删除。

删除先把状态改为 `deleting` 关闭读取，业务回执携带 `file_ref`，BFF 释放 filesrv 的认领（失败经 `file_release_outbox` 重试），最后一个认领释放后 filesrv 排队删除对象。tripmap 的每小时维护任务只处理 `deleting` 与 24 小时未完成的 `pending` 业务行，对象清理与未完成上传预留的回收由 filesrv 自己的每分钟任务负责。照片和附件没有浏览器持久化缓存，照片和附件没有浏览器持久化缓存，缩略图仅在窗口内使用 Blob URL，关闭后释放；JSON 备份不包含媒体，需单独下载。

读取不再有公开 CDN 模式：鉴权接口仅向本人和有效共同旅行成员返回 `ready` 对象的 5 分钟签名地址，地址不持久化。配置和部署细节见 [后端初始化](../backend.md#内部文件服务-filesrv)与 [ADR 0003](../adr/0003-filesrv-internal-file-service.md)。

## 共同旅行与足迹归属（F7）

共同旅行不改变本地 `Saved`（`version: 2`）或导出备份的 JSON 结构。当受邀好友接受某次 `(region_code, trip_id)` 的共同旅行邀请后，服务端在受邀者账号内确保存在该 `region_code` 的 `city_visits` 行（已打卡该城市则保留受邀者原有的城市颜色与其他旅行；未打卡则自动配色创建），并写入相同 `trip_id` 的 `city_trips` 子记录，同时写入受邀者的 `footprint_changes` 变更日志并递增 `revision`。因此每个已加入成员在各自的设备、缓存和导出备份中都拥有这条标准的 `trips[]` 记录。

- **共同编辑同步：** 创建者（`owner`）或共同编辑（`editor`）修改共同旅行的日期或备注时，服务端在同一事务内更新所有 `active` 成员对应的 `city_trips` 行并推进各自 `revision`；只读成员（`viewer`）无权通过同步或协作接口修改、删除该旅行或上传关联照片。
- **退出、移除与解散：** 成员退出或被移除时，服务端仅删除该成员账号下对应的单条 `city_trips` 子记录（写入 `delete_trip` 变更日志），**保留该成员在该城市的 `city_visits` 打卡状态、其他旅行及个人媒体**，不影响创建者或其他成员的记录。创建者解散共同旅行或双方解除好友关系时，仅解除 `shared_trips` / `trip_members` 协作绑定，所有已加入成员的 `city_trips` 均保留为各自的独立个人记录。
- **共同旅行媒体归属：** 成员为共同旅行上传的照片仍保存在各自的 `media_objects` 名下（关联同一 `region_code` 与 `trip_id`）；当前处于 `active` 状态的共同旅行成员可通过 `CollaborationService` 查看该次旅行下所有成员状态为 `ready` 的照片，退出、被移除或解除好友后立即失去访问他人照片的权限。

## 统计、年度报告与成就（F8）

年度报告与旅行成就（F8）直接基于现有的城市足迹（`visits` / `city_visits`）、旅行子记录（`trips` / `city_trips`）和省份独立标记（`provinces` / `province_marks`）计算，不改变本地 `Saved`（`version: 2`）或导出备份的 JSON 格式，也不新增 PostgreSQL 表。

- **前后端一致口径与共享测试夹具：** 前端 `apps/trip-map/src/lib/report.ts` 与后端 `internal/tripmap/report/report.go` 使用相同的规则处理全国 34 个省级区域、391 个全国统计城市（北京 `110000`、天津 `120000`、上海 `310000`、重庆 `500000`、香港 `810000`、澳门 `820000` 区县合并为各 1 座）和 497 个省内可记录区域，并由 `packages/fixtures/report-stats.json` 同时驱动前端与 Go 单元测试。
- **时区与可追溯性：** 旅行记录日期保持 `YYYY-MM-DD` 日历字符串，不随 UTC 偏移改变年份；用户请求的 IANA 时区（默认 `Asia/Shanghai`）用于计算当前本地日历日期 `generated_on` 与当前年份 `current_year`。每项省内进度、年度报告统计和成就状态都附带指向原始省份、城市或旅行记录的 `ReportRecordRef` 引用。
- **服务端 Redis 缓存：** 后端 `ReportService.GetReport` 将汇总结果缓存在 Redis 键 `<prefix>report:v1:<user_id>|<revision>|<timezone>|<local_date>`（TTL 24 小时）中，并由每小时维护任务预热默认时区缓存；足迹 `revision` 变化后立即命中新键。

## 行程与城市坐标（F11）

- `packages/geo-data/data/city-coords.json` 与 `internal/tripmap/itinerary/coords.json` 保存 497 个可记录区域的中心点 `[GCJ 经度, GCJ 纬度, WGS-84 经度, WGS-84 纬度]`，由 `apps/trip-map/scripts/prepare-city-coords.mjs` 从 `apps/trip-map/public/maps/*.json` 的 `center/centroid` 生成（台湾区域已是 WGS-84，两组相同）。地图区域更新后运行 `npm run prepare:coords` 并一起提交；`npm run check:maps` 校验是否最新、是否覆盖全部区域。
- SVG 地图用 GCJ 坐标投影，OSM 底图用 WGS-84 坐标，与现有边界一致；路线只依赖这份静态数据，不请求第三方服务。
- 行程本地保存为 `{ version: 1, regionVersion, activeId, itineraries: [...] }`（键 `shanhai-itineraries-v1`，账号缓存键 `shanhai-cloud-itineraries-v1:<用户 ID>`）；读取时按 F10 映射升级站点区域 ID，无法识别的行程记录被忽略而不覆盖其余数据。备份文件可带 `itineraries` 和 `activeItineraryId`，不带时导入不触碰现有行程。
- 估算：球面直线距离（地球半径 6371 km，取 0.1 km 整数）乘交通方式绕行系数（铁路 120%、自驾 130%、飞机 105%、轮渡 115%、其他 120%），用时按平均速度（220/80/700/35/100 km/h）加固定缓冲（20/15/50/25/15 分钟）；Go 与 TypeScript 使用同一整数运算，`packages/fixtures/itinerary-routes.json` 同时驱动两侧测试。

## 提醒数据（F12）

提醒设置（时区、发送小时、开关、验证邮箱、推送订阅）只保存在账号的云端，不进入足迹备份文件、本地存储或快照，也不改变足迹结构、区域 ID 或地图数据；导入、恢复备份不会改动提醒设置。回忆提醒读取账号现有旅行的 `YYYY-MM-DD` 日期（版本 1 账号读取城市足迹的日期），按用户设置的时区取“今天”的月日匹配；通知文案只用旅行数量和（用户允许时）城市名称，不使用备注或照片。字段与表见 [后端初始化](../backend.md#f12-提醒与通知tripmapv1notificationservice)。

## 搜索数据（F9）

- 搜索不改变区域 ID、`Saved` version 2、本地存储键、旅行记录或备份格式。私有备注检索直接读取本机当前足迹，或服务端当前用户的 `city_visits`（schema 1）/`city_trips`（schema 2）；不创建持久化备注索引、缓存结果或重复数据。云端分页绑定 revision，返回纯文本，结果不会进入分享页。
- `packages/geo-data/data/search-index.json` 只含公开的区域 ID 到无声调拼音/首字母的映射（34 省 + 497 区域）。`apps/trip-map/scripts/prepare-search-index.mjs` 基于 `packages/geo-data/data/regions.json` 生成，使用开发依赖 `pinyin-pro` 和少量地名多音字覆盖；部署时不加载拼音词典、不发第三方请求。金门/马祖仍使用 `tw-` ID 并由福建索引归属。
- 区域名称/索引更新后运行 `npm run prepare:search`，一并提交搜索索引；`npm test` 检查生成结果与源码一致。搜索全称/简称与拼音优先、无直接结果才做单次编辑纠错，未提供任意别名、分词或语义搜索；搜索详细行为与验收见 [功能描述](features.md#f9-验收)。

## 备份导入导出

导出文件名为 `山海足迹-YYYY-MM-DD.json`。日期来自浏览器本地时间，文件内容为完整足迹数据（版本 2，含旅行）。

导入最多接受 32,000,000 字节的文件，先解析和校验，再显示城市与旅行数量的替换确认弹窗。确认后整体替换数据，不做合并；确认前提供导出当前备份入口。版本 1 与版本 2 备份都可导入；含不存在日期的备份要在弹窗里明确点击“清除不存在的日期并导入”才会清除这些日期。

当前校验包括结构版本（1 或 2）、足迹数组、省份标记对象、城市与所属省份及名称的一致性、重复城市 ID、允许的颜色、旅行 ID 格式与整个文件内唯一、日期是否为真实日历日期和备注长度。校验依赖当前 `packages/geo-data/data/regions.json`，区域索引更新可能影响旧备份兼容性。

## 地图文件与区域索引

| 文件 | 职责 |
| --- | --- |
| `apps/trip-map/public/maps/100000.json` | 全国省级边界及南海附图数据 |
| `apps/trip-map/public/maps/<省级区域ID>.json` | 对应省内行政区域边界 |
| `packages/geo-data/data/regions.json` | 省份 ID、全称、简称及下级区域 ID/名称，用于列表、搜索和备份校验 |
| `packages/geo-data/data/search-index.json` | F9 离线名称搜索的拼音/首字母索引，由 `npm run prepare:search` 生成 |
| `packages/geo-data/data/province-neighbors.json` | 全国地图共同边界邻接表，用于相邻不同色的固定配色 |
| `apps/trip-map/scripts/prepare-province-neighbors.mjs` | 从本地全国地图的共享边界线段生成邻接表 |
| `apps/trip-map/src/lib/cityMaps.ts` | 全国“按城市”着色时一次性加载全部省内地图；任一文件失败则整体失败，不显示不完整地图 |
| `apps/trip-map/src/lib/maps.ts` | GeoJSON 多边形方向归一化，适配 d3 的球面绘制 |
| `apps/trip-map/src/lib/tiles.ts` | 解析瓦片源与矢量底图的环境变量、Mapbox 代理与 OpenFreeMap 署名、开关提示文案 |
| `apps/trip-map/src/lib/tileConfig.ts` | 把构建时环境变量解析为全站共用的瓦片源与矢量底图配置 |
| `apps/trip-map/src/lib/vectorBasemap.ts` | OpenFreeMap 矢量底图：把 MapLibre GL 作为 Leaflet 底层图层，监测失败并通知回退；仅在启用且开启底图后按需加载 |
| `apps/trip-map/src/assets/mapbox-logo.svg` | Mapbox 官方标识（取自 Mapbox 署名文档，未改动；仅代理底图模式显示） |
| `apps/trip-map/src/lib/coords.ts` | GCJ-02 与 WGS-84 坐标转换，用于把边界叠加到 OSM 底图 |
| `apps/trip-map/src/components/OsmProvinceMap.tsx` | 省内与全国可选底图（Leaflet）：PNG 瓦片，或启用时的矢量底图，PNG 为回退；按需加载 |
| `apps/trip-map/scripts/download-maps.mjs` | 根据现有全国地图下载省内地图并重建索引 |
| `apps/trip-map/scripts/prepare-taiwan.mjs` | 处理补充县市边界数据的名称、ID、中心点及多边形方向 |
| `apps/trip-map/scripts/split-fujian-regions.mjs` | 将补充边界中的金门、马祖拆入福建，并移除福州、泉州中的重复岛屿组件 |
| `apps/trip-map/scripts/check-maps.mjs` | 校验全国覆盖、省内索引一致性、ID 唯一性、多边形方向及投影路径，以及 F6 预览几何与当前地图、区域索引和固定配色一致 |
| `apps/trip-map/src/lib/projection.ts` | 全国与省内地图共用的投影镜头和南海附图位置（应用、分享页和预览几何生成共用） |
| `internal/tripmap/share/assets/geometry.json` | F6 预览图用的预投影省份多边形与固定配色，由 `npm run prepare:share-geometry` 生成 |

当前共有 34 个省级区域和 497 个可记录下级区域（福建 11、台湾 20）。全国城市统计将直辖市和港澳的 112 个区县合并为 6 个目的地，分母为 391；这只改变统计，不合并或删除足迹记录。数量是当前数据快照；更新后以 `npm run check:maps` 的实际结果为准。

普通区域 ID 来自数据中的 `adcode`，应用统一转换为字符串；补充数据使用 `tw-<county_id>`，例如台北市为 `tw-63000`，避免与其他区域 ID 冲突。`tw-` 表示数据源而非省份归属，迁入福建的金门与马祖仍沿用该前缀，避免破坏已有记录。

## 来源与边界限制

全国及除补充县市边界外的省内数据来自 [阿里云 DataV GeoAtlas](https://datav.aliyun.com/portal/school/atlas/area_selector)，省内下载接口为 `https://geo.datav.aliyun.com/areas_v3/bound/<adcode>_full.json`。

台湾县市及福建金门、马祖的补充边界来自 [ronnywang/twgeojson](https://github.com/ronnywang/twgeojson) 的 `twcounty2010.2.json`。其源数据为 2012 年县市边界；处理脚本将部分名称转换为简体，并把桃园县显示为桃园市，未据此重绘边界。下载全部省内文件后，拆分脚本将金门、马祖归入福建，从福州、泉州的 DataV 多多边形中移除对应的独立岛屿组件，避免重复点选；小组件按转换到 WGS-84 的球面中心与补充岛屿范围匹配，仅作用于这两个城市。全国地图原有福建轮廓不变。

直辖市和港澳提供区县数据，而不是常规省份的地级市数据。地图用于旅行可视化，下载快照可能与最新行政区划不同。

## 世界地图数据

世界视图（[规格](world-spec.md) 第 3、10 节）使用的边界、国家/地区目录和搜索索引已经生成并用于本机界面；现有的中国视图、区域索引、存储键和 `100000.json` 都没有改动。

| 文件 | 职责 |
| --- | --- |
| `apps/trip-map/public/maps/world.json` | 233 个国家/地区的多边形（GeoJSON，`properties.code` 为 ISO 3166-1 alpha-2 或 `XK`），**不含 `CN`、`HK`、`MO`、`TW`** |
| `apps/trip-map/public/maps/100000.json` | 世界视图里的 `CN`：直接使用这份现有文件（34 个省级区域加 `100000_JD`），不复制、不修改 |
| `packages/geo-data/data/world-catalog.json` | 247 项目录（ISO 3166-1 去掉 `HK`、`MO`、`TW`，加 `XK`）：中文名、英文名、别名、大洲、`hasShape`、标注用代表点；同时记录来源、授权、改动、输入与输出的 SHA-256 和目录内容摘要 |
| `internal/tripmap/world/catalog.json` | 上述目录的逐字节副本，由 Go `embed` 内嵌用于云端文档的国家码校验；与前端目录一同生成，不手改 |
| `packages/geo-data/data/world-search-index.json` | 中文名与别名的拼音、首字母；英文名、别名和 ISO 码在运行时直接匹配。内容完全由目录的名称和别名决定，目录里记录它的 SHA-256，`check:maps` 还会离线重新生成并比对 |
| `apps/trip-map/scripts/prepare-world-map.mjs` | 生成脚本，见下文 |
| `apps/trip-map/scripts/world-names.mjs`、`world-iso-codes.mjs` | 手工维护的常用译名与别名、没有多边形的 13 个 ISO 条目、ISO 3166-1 代码对照表 |
| `apps/trip-map/scripts/check-world-map.mjs` | 离线校验（由 `npm run check:maps` 调用） |
| `apps/trip-map/scripts/report-world-overlap.mjs` | 0.25° 栅格法的邻国与 `CN` 重叠、缝隙面积，仅供评审参考，不是检查门槛 |
| `apps/trip-map/src/lib/world-catalog.ts` | 目录与搜索索引的按需加载；按中文名、拼音、首字母、英文名、别名和 ISO 码搜索 |
| `apps/trip-map/src/lib/world-map.ts` | 同源静态文件加载与校验、世界投影（Natural Earth，独立于 `projection.ts` 的中国相机）、`CN` 最后绘制和“`CN` 优先”的命中判定 |
| `apps/trip-map/src/lib/world-notice.ts` | “地图来源与限制”的文案常量 |

**来源与授权**：[Natural Earth](https://www.naturalearthdata.com/) `v5.1.2`（提交 `f1890d9f152c896d250a77557a5751a93d494776`）的 1:50m 国家/地区数据 `ne_50m_admin_0_countries.geojson`，输入文件 SHA-256 为 `3e458fc036ad0a66411f2c1e6cac49c5d7bfb81cb1123bc513b22511a2b7fdeb`（3,083,490 字节）。Natural Earth 的[使用条款](https://www.naturalearthdata.com/about/terms-of-use/)写明：全部矢量与栅格地图数据属于公有领域，可以任意方式使用，包括修改、电子传播和印刷，无需许可，无需署名；本应用仍在界面里标注来源。授权原文保存在 `world-catalog.json` 的 `source.licenseText`。

**改动**（逐项列入目录元数据 `transform`，并在界面的限制说明里展示）：

- 来源里的 `CN`、`HK`、`MO`、`TW` 要素不使用：`CN` 改用 `100000.json`，港澳台在世界视图里归入 `CN`。
- 没有 ISO 码的北塞浦路斯并入塞浦路斯，索马里兰并入索马里；澳大利亚的印度洋领地、阿什莫尔和卡捷群岛本来就带 `AU`，保留在 `AU` 中。这些多边形只是并入，没有求并集。
- 没有 ISO 码且存在归属争议的锡亚琴冰川不归入任何国家，不绘制。
- 坐标四舍五入到两位小数（约 1 公里），不做其他简化；相邻国家共享的顶点保持一致，边界不会因取整出现缝隙。
- 来源里没有独立多边形的 13 个 ISO 条目（`BQ`、`BV`、`CC`、`CX`、`GF`、`GI`、`GP`、`MQ`、`RE`、`SJ`、`TK`、`UM`、`YT`）在目录里 `hasShape: false`：可搜索、可作为所属国家，但不能点击地图选中。其中 `GF`、`GP`、`MQ`、`RE`、`YT` 的陆地在来源里属于法国的多边形，`SJ` 属于挪威，`BQ` 属于荷兰，`CX`、`CC` 属于澳大利亚；点选这些位置会建议所属的宗主国，用户可在目录里改选。
- 目录里的 `point` 只用于标注，不是任何城市的坐标。

**边界争议与覆盖限制**：边界依数据源绘制，可能与任何国家或地区的官方地图不同；地图只用于个人旅行记录，不代表对任何领土主权的立场。`CN` 来自中国地图、其余国家来自 Natural Earth，两者相接处存在重叠和缝隙：重叠处以 `CN` 为准（`CN` 最后绘制，点击先判 `CN`），缝隙不填补。当前数据在 0.25° 栅格下，邻国多边形落入 `CN` 的面积约 91,211 km²（印度约 72,115，俄罗斯约 6,083，蒙古约 4,520），两个来源之间的缝隙约 24,193 km²；用 `npm run report:world-overlap` 可重新计算（耗时约 1 分钟，仅供参考，不是检查门槛）。

**更新与校验**：

- `npm run prepare:world` 下载固定版本的输入，先校验 SHA-256，不符则失败，再写出四个输出文件：`world.json`、前端 `world-catalog.json`、后端 `internal/tripmap/world/catalog.json` 副本和 `world-search-index.json`；`-- --input <文件>` 可改用本地副本，同样校验。输出是确定性的：同一输入逐字节得到相同文件。更新目录时，两份目录及其余生成文件须一同提交。
- `npm run prepare:world -- --verify` 重新生成并与已提交文件比较（需要网络），用来确认确定性与未被手改。
- `npm run check:maps` 离线运行：前后端目录副本逐字节一致；目录与 ISO 3166-1 一致且没有 `HK`、`MO`、`TW`；`hasShape` 的目录项与 `world.json` 的要素一一对应；`CN` 由 `100000.json` 的 34 个省级区域和 10 个部分的 `100000_JD` 组成且与 `regions.json` 一致；摘要链（输入、`world.json`、搜索索引、`100000.json`、目录）完整，搜索索引与目录离线重新生成的结果逐字一致；多边形方向、可绘制性与取整网格；新增世界资源 gzip 后合计不超过 600 KB（当前约 420 KB，不含复用的 `100000.json`）。Go 测试 `TestCatalogIsTheFrontendCatalog` 也核对目录副本一致性。
- `CN` 的基线是未修改的 `100000.json`：它的 SHA-256 固定在 `check-world-map.mjs` 的 `CHINA_BASELINE_SHA256`，被改动时 `check:maps` 失败。有意更新全国地图时，要在同一次变更里更新这个常量并重新运行 `npm run prepare:world`（目录里的 `china.sha256` 随之更新）。
- 世界资源由浏览器按需加载（目录与索引是单独的代码块），没有第三方请求，也不需要任何 Key。

### 世界视图的离线缓存

世界视图首次在线加载成功后，断网刷新仍可使用。两份缓存，都只含同源文件：

- **地图数据** `shanhai-world-data-<目录 version>`：`maps/world.json` 与 `maps/100000.json`，只由页面读写。每次使用前（无论来自缓存还是网络）都按目录里记录的 SHA-256（`geometry.sha256`、`china.sha256`）校验：缓存里不匹配的文件被删除并重新获取；网络取回的文件不匹配则拒绝使用且不写入缓存，所以不会显示不完整或过期的世界地图。目录 `version` 变化后名字不同，旧版本的缓存不会被读取；它在新版本的离线副本（外壳加清单）**完整写入之后**才删除，并且仍被某个完整外壳的清单引用的不删。外壳更新失败、被中断，或浏览器不支持 Service Worker 时，一律不清理，旧外壳读取的旧数据缓存继续保留，所以断网时旧版本的页面、世界地图和中国地图仍然可用。
- **页面外壳** `shanhai-world-shell-<id>`（`id` 是首页 `index.html` 的 SHA-256 前 16 位，一个缓存对应一次构建）：首页和世界视图已加载的 `assets/` 下带哈希的脚本、样式与按需代码块（包括世界目录与搜索索引）、图标，以及最后写入的清单 `shell-manifest.json`（文件列表、所属的世界数据缓存名、`maps/100000.json` 的 SHA-256）。世界视图在线加载成功后，页面注册 `sw.js` 并写入它（Service Worker 只能看到它接管之后发出的请求，所以由页面主动写入）：先下载全部文件，确认新下载的首页引用的 `assets/` 文件都是本页加载过的（部署发生在中间时不混用），再写入新缓存，清单最后写入，之后才删除旧的外壳缓存。下载失败、缓存写入失败（如存储已满）或确认不通过时，新写的半成品被删掉，**上一份完整的外壳与它的文件原样保留**，页面继续使用旧的离线副本；没有清单的缓存永远不会被使用。

`public/sw.js` 除推送外新增 `fetch` 处理，且只在网络失败时才用缓存：首页导航失败时返回最新一份完整外壳里的首页；`assets/` 与图标优先用缓存（文件名带哈希，内容不变），首页与这些文件总是来自同一份外壳，不会混用两个版本；`maps/100000.json` 网络失败时只读该外壳清单指定的世界数据缓存里的同一份文件，且字节必须与清单记录的 SHA-256 一致，否则不提供（中国视图得到网络错误，而不是错误或过期的边界），所以中国视图与世界视图共用同一地址和同一份缓存。它不处理 `/api/`、其他来源和非 GET 请求，自己不写任何缓存，也不影响 `shanhai-travel-v2` 等存储键。

限制：只有在线打开过世界视图的浏览器才有离线缓存；离线时用哪份外壳取决于 `caches.keys()` 的创建顺序（最新的完整外壳），多份并存只发生在旧外壳删除失败的窗口里；浏览器不支持 `:focus-visible`（Safari 15.4 与 Firefox 85 之前）时，鼠标点击聚焦国家仍会触发自动平移；在线时 Service Worker 对每个 `assets/` 和导航请求多做一次缓存清单查找，失败时回落到网络；应用升级后，需要在线再打开一次世界视图才会换成新版本的缓存，在此之前断网只能看到上一个版本完整的页面（首页、文件、世界地图与中国地图都是同一版本）；`crypto.subtle` 不可用的非安全上下文使用内置的 SHA-256 实现校验，但 Service Worker 与缓存在这种环境里不可用，离线不可用。

## 世界数据结构与存储

世界视图的数据层（[规格](world-spec.md) 第 4–7 节）和本机编辑界面（城市、旅行、备份、数据保护）已经实现并有测试；中国视图的数据、存储键和备份格式没有任何改动，中国视图只多了一条提示：导入世界备份时在校验前说明“这是世界足迹备份，请在世界视图导入”。

| 文件 | 内容 |
| --- | --- |
| `apps/trip-map/src/lib/world.ts` | 类型、严格校验（`validateWorld`，返回规范化文档）、坐标与名称规则、上限、增删改（每次编辑后重新校验，失败不改动原文档） |
| `apps/trip-map/src/lib/world-stats.ts` | 点亮国家/地区与统计：把中国足迹的只读摘要（`summarizeChina`）并入，派生 `CN` |
| `apps/trip-map/src/lib/world-persistence.ts` | 本机存储、读取保护、写前检查、冲突与不可读数据的副本、JSON 备份与导入预览 |
| `apps/trip-map/src/lib/world-form.ts` | 城市表单（文字原样保存）与逐字段的严格读取；`world.ts` 的 `savePlace` 把城市与它的全部旅行一次写入，`parseCoordinateInput` 只接受十进制坐标 |
| `apps/trip-map/src/hooks/useWorldLocal.ts` | 界面用的状态：编辑（先校验再写入，冲突时修改仍留在页面）、恢复/重新开始、冲突的两种选择、导入预览与确认 |
| `apps/trip-map/src/lib/world-map.ts` | 另含 `pickLocation`：把地图上（含缩放平移）的点击还原为 WGS-84 度数，保留 4 位小数，轮廓之外返回空 |
| `packages/fixtures/world-documents.json` | 前后端共用的校验夹具：有效/无效文档、空白字符表、坐标取整用例、上限 |

**文档（`kind: "world"`，`version: 1`）**：`{ countries: [{ code, color }], places: [{ id, name, country, lat, lng, trips: [{ id, date, note }] }] }`。

- `code`/`country` 是目录里的 ISO 3166-1 alpha-2 代码或 `XK`，必须与世界目录一致、大小写敏感。`CN` 由中国足迹派生，不能出现在世界数据里（不能标记，城市也不能属于 `CN`）；`HK`、`MO`、`TW` 不在目录中。
- `color` 必须是应用调色板之一；新标记取使用最少的颜色，并列时按调色板顺序。
- 未定义的字段在所有层级都被拒绝；`version` 不是 1 的文档被拒绝，不会被当作旧版本升级或截断。
- `id` 为 1–64 个 ASCII 字母、数字、`_` 或 `-`；城市 id 在城市之间唯一，行程 id 在整个文件内（所有城市的行程之间）唯一；两个编号空间互相独立，城市 id 可以与某个行程 id 相同。新建 id 与行程一样由时间戳和随机数组成，城市以 `p` 开头。
- 名称：先去掉首尾的 `White_Space` 字符和 U+FEFF（其余空白、零宽字符保持原样，不做 Unicode 规范化；去除是从两端各扫一遍，耗时与长度成正比），再要求 1–60 个 UTF-16 单元、不含控制字符（`Cc`，含 U+0085）、不含孤立代理项。保存的是去空白后的规范形式；首尾带空白的名称被裁剪后接受，不当作错误。
- 坐标：纬度 −90…90、经度 −180…180、至多 6 位小数（判定 `|x·10⁶ − round(x·10⁶)| < 10⁻⁶`）。界面写入前按“四舍五入、远离零取整”到 6 位，例如 `35.67620049` 写成 `35.6762`；没有负零。
- 日期是真实存在的 `YYYY-MM-DD` 或空字符串；备注至多 1000 个 UTF-16 单元。
- **不做几何校验**：数据层（`validateWorld`、`savePlace`、导入预览）没有地图几何，只校验国家代码（在目录里、不是 `CN`）、坐标范围与小数位，不判断坐标落在哪个国家。“位置在中国”只由界面在城市表单保存时按已绘制的地图（`hitTestWorld`，`CN` 优先）拒绝，位置与所选外国不一致只提示；地图载入中或载入失败时没有几何可用，表单一律拒绝保存（`readForm` 的 `where` 为 `unknown`），不会因此跳过检查；因此导入的备份里坐标在中国或与国家不符的城市会被接受，之后在界面里编辑它时才会被拒绝保存。
- 规范顺序：国家按代码、城市和行程按 id 升序；校验返回该顺序，保存与导出都使用它。
- 上限：5000 个城市、10000 次行程、所有字符串字段合计 2,500,000 个 UTF-8 字节；导入的文件不超过 4,000,000 字节。超限被拒绝，不会截断。错误信息带出错记录的位置（数组下标、记录 id 和字段名）；界面给用户看的是不带位置的原因（`WorldValidationError.detail`）。

**点亮与统计**：点亮的国家/地区 = 标记 ∪ 城市所属国家 ∪ 派生的 `CN`；中国足迹里有城市或省级标记时 `CN` 点亮（港澳台的省级标记也算）。颜色是标记颜色，仅由城市或中国派生时用固定的山野绿 `#4b937d`。统计为点亮的国家/地区数（`CN` 计 1）、城市数和行程数。中国足迹处于读取保护（不可读）时不点亮 `CN`，由界面提示。取消标记不删除城市，删除城市不取消标记。

**本机存储**：键 `shanhai-world-v1`；冲突副本 `shanhai-world-v1-conflict-<毫秒时间>`，不可读副本 `shanhai-world-v1-unreadable-<毫秒时间>`。从不读取或写入 `shanhai-travel-*`、`shanhai-cloud-*`。规则与中国足迹的保护一致：

- 打开页面只读取，不写入；之后只在编辑、导入或用户选择后写入。
- 读取失败（存储不可用）时不覆盖也不写入；文本无法解析、校验失败或版本未知时，原文原样保留，保存暂停，直到用户选择恢复可识别的记录（只保留通过校验的标记、城市和行程，统计丢弃数，不修补；未知或更新版本不会被挖取，保留下来的记录超过上限时也不截断，视为不可恢复，恢复扫描有总记录预算，标记、城市、行程合计超过 30,000 条时不扫描、不提供恢复，原文照常保留，仍可导出或以空白开始；超限时也尽早放弃）或从空白开始，两者都先把原文复制到 `-unreadable-` 副本，复制失败则什么都不替换。
- 每次写入前比较存储中的文本与本页最后读到或写入的文本；不同则不写，报告冲突。用户选择保留本页数据时，先把对方文本复制到 `-conflict-` 副本，成功后才覆盖。
- 写入被浏览器拒绝（存储满或被禁用）时内存数据保留，可以导出。

**账号云端缓存**：登录后使用 `shanhai-world-cloud-v1:<用户 UUID>`，结构为 `{schema: 1, saved, confirmed: {revision, document}, pending?: {request_id, base_revision, document}}`。`saved` 是页面当前目标，`confirmed` 是服务端确认的祖先，`pending` 是已经生成且不可改写的在途整体替换请求。编辑先写入缓存，再调用 `WorldService.ReplaceWorld`；断网、超时或丢响应时保留原请求 ID，恢复连接后重放。云端冲突先导出本机和云端文档，再选择以本机为准或以云端为准。该缓存与中国足迹账号缓存 `shanhai-cloud-v2:<用户 UUID>`、本机世界键完全分离；退出登录清理当前账号的世界缓存，其他账号的待同步缓存不自动清理。缓存无法解析、校验失败或写入失败时暂停编辑并保留原文，页面提供原始缓存或当前文档导出。多标签页写入前比较本页最近读到的缓存文本，发现变化就暂停并保留对方副本。

**备份与导入**：导出为 `山海足迹-世界-<日期>.json`（与中国备份的 `山海足迹-<日期>.json` 区分），内容是上面的文档。导入是整体替换，先按文档规则校验并给出预览（新增、覆盖、不变、将被丢弃的国家标记、城市和行程数），不写入任何东西；确认后才写入。中国备份、其他 JSON 文件、无效的世界文件和超过 4,000,000 字节的文件都被拒绝并说明原因；中国视图也不接受世界文件。

**共享夹具**：`packages/fixtures/world-documents.json` 是前后端必须一致的规则的唯一来源，前端测试（`world.test.mjs`）直接读取，后端的世界模型（云端阶段）同样读取。带 `scope` 的用例只适用于特定场合：`json-text`（依赖 JSON 文件的形状、类型、另一种备份类型的文件或浮点小数位；Go 测试运行时先判 `kind`、`version`，再判未知字段）、`utf16`（需要孤立代理项，以 `\uD800` 形式的 JSON 转义写出；Go 的 JSON 读取器会把它换成 U+FFFD，Go 测试跳过）。坐标小数位的容差边界（恰在阈值上的 `1e-12`、略低于阈值的 `9.9e-13` 等）也在其中；`trips[].date` 另外与 `trip-dates.json` 逐项比对。

## OSM 底图（可选）

省内地图可通过开关改用 [OpenStreetMap](https://www.openstreetmap.org/copyright) 瓦片（`https://tile.openstreetmap.org/{z}/{x}/{y}.png`）作为底图，使用 Leaflet 绘制，并在首次开启时按需加载。偏好保存在独立存储键 `shanhai-basemap-v1`（`osm` 或 `off`），不属于足迹数据，也不进入导出备份。

- 默认关闭，关闭时不发起任何第三方地图请求，仍满足“运行时无需第三方地图请求或 API Key”；开启后才会请求瓦片，无需 API Key。
- DataV 边界为 GCJ-02 坐标，而 OSM 使用 WGS-84。开启底图时对除 `tw-` 补充数据（含福建金门、马祖）、香港、澳门以外的区域做 GCJ-02 到 WGS-84 的近似转换；转换仅用于底图视图，`apps/trip-map/public/maps` 数据与区域 ID 不变，SVG 视图仍使用原坐标。
- 瓦片通过 CSS 滤镜降低饱和度与对比度，使叠加的区域颜色和标签更清晰。评估过 Carto Positron 公共瓦片，目前需要 API Key，不可直接使用；更浅的底图建议改用自托管瓦片。
- 瓦片源可在构建时通过环境变量配置，未设置或格式无效时回落到上述 OSM 公共瓦片：`VITE_OSM_TILE_URL`（必须包含 `{z}`、`{x}`、`{y}`）、`VITE_OSM_TILE_MAX_ZOOM`（1–22 的整数；自定义地址默认 18，默认地址为 19）、`VITE_OSM_TILE_ATTRIBUTION`（附加署名，作为 HTML 显示，仅用于受信任的构建配置；OpenStreetMap 署名始终保留）。变量在构建时写入，修改后需重新构建；Docker 镜像通过 `--build-arg` 传入，当前 CI 工作流尚未传递这些参数。源码见 `apps/trip-map/src/lib/tiles.ts`。
- 全国地图的 SVG 视图使用圆锥投影并包含南海附图；开启 OSM 时改用 Leaflet 的 Web 墨卡托，不绘制南海附图，南海诸岛按原始坐标出现在底图上（三沙岛屿可拖动查看），海南主体视图范围固定为 `apps/trip-map/src/App.tsx` 中的 `NATIONAL_VIEW`。全国 OSM 的省份边界取自 `100000.json`，按城市着色复用各省内文件（首次开启时才加载，约 4 MB），并叠加省份边界线。对 GCJ-02 的转换与省内一致，台湾、香港、澳门及其下级区域不转换。
- **Mapbox 代理底图（可选）**：见下一节。未设置 `VITE_OSM_TILE_PROVIDER=mapbox` 时一切保持上述行为。
- 当前限制：开发阶段直接使用 OSM 公共瓦片，其[使用政策](https://operations.osmfoundation.org/policies/tiles/)不适合大流量生产场景，正式上线前需改为自托管瓦片或商业服务；香港、澳门边界未做坐标转换，台湾边界精度以数据源为准；边界与底图的行政区域线可能存在差异和偏移。


## Mapbox 代理底图（可选）

部署者已有 Mapbox token 时，可让浏览器从本站取 Mapbox 栅格底图，token 只存在于 tripmap 配置。链路：浏览器 → BFF（`GET /api/tiles/{z}/{x}/{y}.png`，透明转发）→ tripmap（匿名、限流、校验）→ `https://api.mapbox.com` 的 Static Tiles API（固定 256 像素、`.png`）。后端配置、错误码和部署见 [后端初始化](../backend.md#mapbox-瓦片代理可选) 与 [部署与发布](../deployment.md#mapbox-底图可选)。不新增 proto、数据库表或足迹字段；足迹、区域 ID、坐标转换（仍按 OSM/WGS-84 处理）、偏好 `shanhai-basemap-v1` 与 SVG 地图不变。

前端启用方式（构建时变量，修改后需重新构建）：

- `VITE_OSM_TILE_URL`：同源部署用相对地址 `/api/tiles/{z}/{x}/{y}.png`；前端与 BFF 跨源部署用 BFF 的绝对地址，如 `https://api.example.com/api/tiles/{z}/{x}/{y}.png`，并确认 BFF 的 `cors_allowed_origins` 与边缘转发都包含该路径（Leaflet 以图片方式加载瓦片，默认不要求 CORS）。
- `VITE_OSM_TILE_PROVIDER=mapbox`：声明上述地址是本站的 Mapbox 代理，随之显示 Mapbox 标识和署名，并更新开关文字与提示。仅当同时配置了有效的瓦片地址才生效；缺少地址、地址含 `access_token` 或值不是 `mapbox` 时回落到 OSM 默认，避免在 OSM 瓦片上标注 Mapbox，也避免 token 进入前端。
- `VITE_OSM_TILE_MAX_ZOOM`：不应大于服务端 `mapbox_tiles.max_zoom`（默认 18；自定义地址的前端默认值同为 18）；超过服务端上限的层级会得到 400 并触发底图失败提示。
- `VITE_OSM_TILE_VERSION`：可选，仅 Mapbox 代理模式生效，须与服务端 `mapbox_tiles.style_version` 相同（1–32 位字母、数字、`-`、`_`）。设置后每个瓦片地址追加 `?v=<版本>`；值不合法、地址已带查询串或不是 Mapbox 代理时忽略。它是公开的版本标签，与 token 无关。切换样式时同时改服务端 `style_id`/`style_version` 与此变量并重新构建，见 [后端初始化](../backend.md#mapbox-瓦片代理可选)。
- `VITE_OSM_TILE_ATTRIBUTION`：附加署名；使用 Mapbox 卫星类样式时应在此补充 `© Maxar` 链接。

署名：按 [Mapbox 署名要求](https://docs.mapbox.com/help/dive-deeper/attribution/)（2026-10 核对），地图左下角显示 Mapbox 标识（链接 `https://www.mapbox.com/`，不改色），其上方显示 “© Mapbox”（`https://www.mapbox.com/about/maps/`）、“© OpenStreetMap contributors”（`https://www.openstreetmap.org/copyright`）和 “Improve this map”（`https://apps.mapbox.com/feedback/#/{经度}/{纬度}/{缩放}`，随地图移动更新）。栅格瓦片没有 Mapbox SDK 的遥测，不需要额外的遥测退出入口。Mapbox 日后调整要求时，以官方文档为准并更新此处与 `apps/trip-map/src/lib/tiles.ts`。

当前限制：

- 需要联网，且由 tripmap 所在环境访问 `api.mapbox.com`；断网、token 失效、额度耗尽或限流时底图失败，页面提示可关闭底图，不会自动改用 OSM 公共瓦片。
- 瓦片请求量和费用仍受 Mapbox 条款与定价约束；256 像素瓦片的请求数是 512 像素的 4 倍（官方定价按请求计费），代理的限流只保护服务，不替代 Mapbox 账号的用量告警。
- 浏览器缓存遵循 Mapbox 返回的 `Cache-Control`、`Expires`、`Last-Modified` 与按样式限定范围的 `ETag`，条件请求（`If-None-Match`、`If-Modified-Since`）会下传，Mapbox 确认未变化时返回 304；服务端没有瓦片缓存、持久瓦片库或预取，也不延长新鲜期。Mapbox 的样式改动最长约 12 小时才在其侧生效，这一延迟无法由代理缩短；切换到不同的样式 ID 或账号则用版本化地址（`style_version` 与 `VITE_OSM_TILE_VERSION`）让浏览器立即换用新地址。没有版本的旧地址在配置了 `style_version` 后改为每次重新验证。
- 全国 SVG 视图、分享图片和备份不使用 Mapbox 瓦片。

## OpenFreeMap 矢量底图（可选）

部署者可让“联网底图”改用 [OpenFreeMap](https://openfreemap.org/) 的矢量样式（OpenMapTiles 数据，源自 OpenStreetMap），由 MapLibre GL 绘制。它与上面的 PNG 底图是两套独立配置：**默认关闭**，未配置时所有行为、请求与设置都与原来一致；启用也只是把底图开关打开后显示的底图换成矢量底图，不改默认值，不改世界 SVG 视图。

**配置**（构建时，修改后需重新构建；Docker 镜像用 `--build-arg`，Cloudflare Pages 写在项目变量里；当前 CI 工作流未传递）：

- `VITE_VECTOR_BASEMAP_STYLE_URL`：MapLibre 样式地址，例如 `https://tiles.lovec.at/styles/liberty`（mars 上部署的 OpenFreeMap Liberty）。必须是绝对的 `http(s)` 地址，且不含账号密码、查询串（密钥）或片段，否则视为未配置。样式引用的 TileJSON、瓦片、字体与图标也由样式指定，应与样式同在可信的 OpenFreeMap 部署上，并允许跨域（CORS）。
- `VITE_VECTOR_BASEMAP_MAX_ZOOM`：可选，1–22 的整数，默认 18（OpenFreeMap 数据到 14 级，更高层级由 MapLibre 放大已有瓦片）。

**实现方式**：Leaflet 仍负责地图视图、缩放、拖动、点选、行政区叠加、路线与署名；MapLibre 只作为 Leaflet 瓦片层下的一个画布，并随 Leaflet 的视图同步（`@maplibre/maplibre-gl-leaflet`）。因此区域 ID、GCJ-02 到 WGS-84 的转换（见上节）、点选与键盘规则、数据语义都不变。叠加图层的显示效果与 PNG 底图一致，矢量图层同样经过淡化滤镜。

**按需加载与请求**：启用且访客打开底图开关之前，不请求样式，也不下载 MapLibre（单独的代码块和 Worker 文件，随站点同源提供）。底图关闭时没有任何矢量或 PNG 请求。开启后浏览器只请求样式所指向的主机（样式、TileJSON、矢量瓦片、字体、图标和样式用到的栅格背景），不再请求 PNG 瓦片源；中日韩文字由浏览器本地字体绘制，不请求对应字体。MapLibre 自带的署名控件与标识关闭，改用地图左下角统一的署名。

**署名**：地图左下角显示 “OpenFreeMap”（`https://openfreemap.org`）、“© OpenMapTiles”（`https://www.openmaptiles.org/`）和 “Data from OpenStreetMap”（`https://www.openstreetmap.org/copyright`），文字取自 OpenFreeMap 的 TileJSON。它们由前端固定提供，不依赖样式文件是否带署名。

**回退**：满足以下任一条件时，该页面会话内改用上面的 PNG 底图（`VITE_OSM_TILE_*` 的配置或默认 OSM），署名随之换成 PNG 底图的署名，并提示“矢量底图不可用，已改用 …”：

- 浏览器没有 WebGL 2（不会请求样式），或 GL 上下文丢失；
- 样式、TileJSON、图标或字体在首次绘制前加载失败；
- 矢量瓦片全部失败（至少 3 次失败且一次都没成功，或所有请求结束后没有一个成功）；
- 20 秒内没有加载完样式并取得至少一个矢量瓦片。

回退只在当前页面会话内记住，刷新后会再尝试矢量底图；单个瓦片失败不会触发回退。PNG 底图也失败时，沿用原有提示“底图加载失败，可关闭底图后继续标记”，行政区叠加仍可点选；关闭底图开关即回到离线 SVG 地图，本地数据、设置与备份不受影响。底图开关偏好仍是 `shanhai-basemap-v1`，含义不变。

当前限制：

- 需要联网和 WebGL 2；矢量图层依赖样式的字体、图标与瓦片，离线时回退到 PNG（离线通常也失败），此时用 SVG 地图。
- 部署站点如果加了内容安全策略（CSP），需允许样式所在主机的 `connect-src` 与 `img-src`，以及 `worker-src 'self' blob:`；站点自带的 Nginx 模板没有配置 CSP。
- MapLibre 代码块约 1 MB（压缩后约 300 KB），Worker 约 520 KB，仅在启用并开启底图时下载；世界视图的离线外壳缓存不包含它们。
- 样式与瓦片服务由部署者负责（OpenFreeMap 公共服务的用量与条款见其官网）；样式更新会直接改变底图外观，浏览器按样式服务的缓存头缓存。
- 全国 SVG 视图、世界视图、分享图片和备份不使用矢量底图。

## 绘制与维护

浏览器从部署站点读取本地地图资源，通过 Vite 的 `BASE_URL` 拼接路径。运行时无需请求供应方接口或配置地图 API Key。

全国地图使用圆锥正形投影，省内使用墨卡托投影。全国相机范围按主体边界计算，南海相关附图单独绘制。海南省内 SVG 主图的缩放范围使用除三沙之外的本岛区域，三沙原始边界使用独立墨卡托投影绘制为附图（分享图片沿用此布局）；OSM 初始及重置视野也使用本岛边界，完整三沙图层仍保留。此调整不修改 GeoJSON、区域 ID 或足迹数据。数据先通过 `normalizeMap` 修正多边形方向，避免被 d3 解释为地球另一侧的大面积区域。

全国“按城市”着色复用各省内 GeoJSON，使用全国圆锥投影重新绘制，不新增数据文件或区域 ID，也不改变存储。省内数据与全国数据均使用 DataV 的 GCJ-02 坐标，台湾及福建金门、马祖的补充边界为 WGS-84，全国尺度下的偏移可忽略；省份轮廓仍取自 `100000.json`，与城市边界在海岸线或边界处可能有细小错位，海南三沙的岛屿按其原始坐标绘制。

邻接表由全国 GeoJSON 的共同边界线段生成（经纬度四位小数归一化，单点接触和隔海不算相邻），无运行时第三方请求。更换全国地图后运行 `npm run prepare:map-colors`，一并提交更新的邻接表；`npm run check:maps` 检查邻接表与全国边界一致，自动配色测试逐条验证共同边界两侧不同色。地图来源或精度变化可能导致配色变化，当前邻接识别依赖两侧使用匹配的线段采样。

更新省内地图时运行 `npm run download:maps`，然后运行 `npm run prepare:search` 重建名称搜索索引，完成后运行 `npm run check:maps` 与 `npm run build`，再检查受影响区域的可视效果及旧足迹兼容性。下载脚本依赖现有全国文件，当前不会自动刷新 `100000.json`；更新全国数据需单独替换该文件，再重建省内数据与索引。

下载失败可能留下部分已更新地图，需检查地图与索引一致性后再交付。地图文件、区域索引、来源说明和受影响的数量描述应在同一次变更中同步更新。

## F1 增量与幂等批次

账号缓存可选 `pendingBatch` 保存 `{id, revision, ops}`，发送前持久化整个请求；存在批次就算待同步，即使目标已回到祖先状态也不能当作已确认。重新打开先重放原批次，再三方合并最新增量，避免把自己的已确认中间状态误判为其他设备冲突。旧缓存缺少该字段时仍可读取，损坏批次阻止覆盖。

服务端 `footprint_changes` 保存用户范围内的 revision 与完整 upsert/删除操作，`sync_receipts` 保存请求 ID、哈希、结果 revision 和变更数量。实际变化逐项增加 revision；同一批次在一个事务中处理，失败整批回滚。重复 ID 必须对应完全相同请求，否则拒绝。日志与回执当前保留至删除云端数据，尚未实现裁剪策略。

`GetChanges` 分页读取，当前每页默认 200、最多 500；历史缺失或游标超出可用范围时要求完整快照。旧用户不回填历史；从新代码首次写入开始记录，旧逐条 RPC 同样记录日志。批量接口每批 1–2000 项（F5 前为 600；一个城市现在对应一条城市操作加若干条旅行操作，更大的改动由前端按序拆成多个批次，城市先于其旅行），使用服务端当前 revision 校验，不使用旅行日期判定修改先后。前端一次读取最多 20 页，过长历史回退完整快照，失败不提交部分游标。

注销账号时，BFF 的注销工作流先让 usersrv 把账号置为注销中，再调用 tripmap 的 `CleanupUserData` 清理对象并通过数据库外键删除用户所有关联业务数据，最后删除 usersrv 里的账号。完成回执仅保留发起注销的 BFF 会话令牌哈希及 24 小时有效期，没有用户 ID 或足迹；过期后由后台任务删除。浏览器备份见上文“足迹数据结构”，已升级到版本 2。

## F5 服务端数据与升级

- 新表 `city_trips`：用户、所属城市行（外键，级联删除）、`trip_id`、`region_code`、日期字符串、备注、创建/更新时间；`user_id + trip_id` 唯一。用户删除时级联删除。
- `users.schema_version`（默认 1）。第一次由声明 `X-Tripmap-Schema: 2` 的客户端写入时，在用户行锁内把每个城市的日期与备注复制为 `legacy-<区域 ID>` 旅行并把账号升到 2；该升级幂等（已存在的旅行保留），不改变 revision 与变更日志。`city_visits.travel_date` / `note` 此后保留为冻结的旧数据副本，不再更新，用于回滚后的旧后端。
- `media_objects.trip_id`、`snapshots.schema_version`（旧行默认 1）与 `snapshots.trip_count`。
- 删除城市同一事务内级联删除其旅行；旅行不能改变所属城市。变更日志新增 `upsert_city`、`upsert_trip`、`delete_trip` 三类操作；旧的 `upsert_visit` 仍表示“城市加 `legacy-<区域 ID>` 旅行”，旧日志条目可继续回放。
- 兼容性与部署顺序见 [后端初始化](../backend.md#f5-升级与部署顺序)。

## F6 分享快照与预览资源

**当前已实现。** 分享配置保存在 `shares` 表（见 [后端初始化](../backend.md#数据库模型)），与城市足迹、省份标记、旅行和媒体分表；删除或修改足迹不会改写已发布的快照，发布快照里也不引用这些行。公开内容（`internal/tripmap/share.Content`，版本 1）是显式白名单：

```json
{
  "v": 1, "published_on": "2026-10-14",
  "fields": { "cities": false, "dates": false, "notes": false, "photos": false },
  "stats": { "explored_provinces": 2, "total_provinces": 34, "cities": 3, "total_cities": 391, "trips": 4,
             "by_province": [{ "code": "330000", "cities": 2, "total": 11 }] },
  "provinces": ["330000", "350000"],
  "cities": [{ "code": "330100", "name": "杭州市", "province": "330000", "color": "#4b937d",
               "trips": [{ "date": "2026-05-01", "note": "…", "photos": [{ "id": "pAbCdEfGh", "w": 800, "h": 600 }] }] }]
}
```

`cities` 只在 `fields.cities` 时出现；`date`、`note`、`photos` 只在对应字段开启时出现；省份独立标记与城市足迹的并集计入已探索省份（与 [统计口径](features.md#统计口径) 一致，直辖市区县与特别行政区在全国范围合计 1 座城市，台湾补充区域保留 `tw-` 区域 ID）。不含用户、旅行、媒体的标识。服务端另存句柄到媒体 ID 的映射，仅服务端可见。快照 gzip 后不超过 4 MiB。

**预览资源。**

- `internal/tripmap/share/assets/geometry.json`：全国地图按前端投影（`apps/trip-map/src/lib/projection.ts`：圆锥等角投影，平行纬线 25°/47°，中心 105°E，与应用同一镜头）预先投影的省份多边形、南海诸岛附图，以及固定省份配色（`nationalProvinceColors` 的全部 34 省结果）。由 `npm run prepare:share-geometry` 生成；`npm run check:maps` 要求它与 `apps/trip-map/public/maps/100000.json`、`packages/geo-data/data/regions.json`、固定配色逐字一致，更新地图数据后需重新生成并一并提交。
- `internal/tripmap/share/assets/NotoSansSC-{Regular,Bold}.subset.otf` 与 `OFL.txt`：Noto Sans SC 子集（SIL OFL 1.1），保留许可证；子集由 `apps/trip-map/scripts/subset-share-font.sh` 生成，只含预览图的固定文字和数字。更改预览图固定文字时必须重新生成子集（`TestFontCoversEveryRenderedCharacter` 会检查）。
- 前端分享页使用同一投影和同一配色，地图来自随项目分发的 `maps/100000.json`；运行时没有第三方地图请求。
- 统计固定样例：`packages/fixtures/share-stats.json` 同时驱动 Go（`TestStatsMatchTheSharedFrontendFixtures`）和前端（`apps/trip-map/scripts/share.test.mjs`），两边口径必须保持一致。

**限制。** 预览图只绘制省份层级，不绘制城市名、备注、日期或照片；发布快照不会因行政区划更新而自动迁移，已发布内容保持当时的区域代码与名称。
