# OzMail（mail）规格

OzMail 让用户用 OzID 账号获得一个由 Google Workspace 承载的邮箱。这里记录范围、数据、状态和安全规则；用户能看到的行为与验收场景见[功能描述](features.md)，配置、授权和部署见[运维说明](operations.md)。任务编号 MONO-1 到 MONO-5、MONO-8 到 MONO-10 和 MONO-27。

仓库是公开的：示例邮箱域名只用保留名 `mail.example.test`，真实邮箱域名和管理员地址只在数据库里，凭证只写在部署配置或 Secret 里，测试夹具全部虚构。

## 范围

| 阶段 | 内容 | 状态 |
| --- | --- | --- |
| P1（MONO-2） | 服务骨架、Workspace 适配与托管域名限制、域名配置与账号上限、套餐、管理员发放、开通任务、设置密码、延期、到期停用、恢复、取消、确认删除、审计、账号注销清理；控制台管理页；邮箱列表与设置密码页 | 已实现 |
| P2（MONO-3） | 网页邮箱（只读）：标签、会话列表、搜索、读信、附件与 .eml 下载 | 已实现 |
| P3（MONO-4） | 自助设置：改姓名、别名（只读）、转发、自动回复、两步验证状态、强制登出、第三方令牌、存储用量 | 已实现 |
| P4（MONO-5） | 自有域名：域名发放与 DNS 验证、域名下的邮箱、别名、群组和成员 | 已实现 |
| B2–B4（MONO-8 至 MONO-10） | 单个邮箱的自助购买和续费，见[购买与续费](#购买与续费)；收款由 [billing](../billing/spec.md) 负责 | 已实现 |
| MONO-27 | 在控制台管理多个托管域名、委派管理员和账号上限，见[托管域名](#托管域名)；配置里的域名改为一次性导入 | 已实现 |

不包含：网页发信、回复、转发邮件，标为已读、星标、归档、移入垃圾箱；自有域名的自助购买和续费、自动续费、升降级、余额、折扣和兑换码；历史数据迁移；管理员阅读用户邮件；组织单元、委派、群组策略等 Workspace 运维；邮件内容落库、全文索引和离线访问。

## 术语

- **套餐（Plan）**：可发放的规格，`mailbox`（单个邮箱）或 `custom_domain`（自有域名）。`domain` 是一个托管域名：前者的邮箱开在它下面，后者的自有域名加到它所在的 Workspace。
- **订单（Order）**：一次发放或购买，含有效期和当时的每年价格快照。
- **购买单（Purchase）**：用户的一次新购或续费，含金额快照和预留。付款成功后才创建或延长订单。
- **邮箱（Mailbox）**：一个 Workspace 账号，归属一个用户。
- **托管域名（Hosted Domain）**：平台提供的邮箱域名，由管理员在控制台添加。
- **自有域名（Custom Domain）**：用户自己的域名，登记在某个托管域名所在的 Workspace 里。本服务只操作这两类域名，其他域名即使在同一个 Workspace 客户里也不会碰。

## 架构

`apps/mail`（用户端）与 `apps/admin` 的“邮箱”分区 → BFF（`bff.mail.v1`，`internal/bff/mail`）→ 内部 gRPC（`mail.v1`）→ `cmd/mail`（`internal/mail`）→ `internal/mail/google` → Google。

- 只有 `cmd/mail` 持有 Google 凭证。它没有公网入口，不 import 其他业务。
- `mail.v1` 与 `bff.mail.v1` 的消息形状相同，BFF 按 wire 格式转换；契约测试防止两边走样。`PurchaseService` 例外：BFF 把购买单和付款状态合成一个 `state`，两边不同形，逐字段转换。
- PostgreSQL 保存业务数据，版本化迁移在 `migrations/mail`。Redis 只用于限流和短期锁，丢失后只会忘记当前窗口。
- mail 是 BFF 的可选服务，健康状态单独在 `/readyz/mail`，不影响全局 `/readyz`。

## 数据

| 表 | 说明 |
| --- | --- |
| `plans` | 套餐；类型和域名创建后不能改；`price_minor` 是每年价格；`purchasable`、`renewable` 默认关闭 |
| `orders` | 订单；`price_minor`/`currency` 是发放时的快照；账号注销后 `user_id` 清空 |
| `purchases` | 购买单；金额和年数创建后不变；`payment_id` 是 billing 的支付单编号；账号注销后 `user_id` 清空 |
| `reminders` | 到期提醒：订单、当时的到期日和档位（30、7、1 天），三者唯一；没有地址 |
| `mailboxes` | 邮箱；`email` 小写，未释放（`released_at` 为空）时唯一；`provider_user_id` 是 Workspace 账号的不变 ID；`auto_delete` 表示删除不需要再次确认 |
| `domains` | 自有域名；`name` 小写，未释放时唯一；`host_domain` 是承载它的托管域名；`provider_claimed_at` 在加入 Workspace 之前写入，用来分辨域名是不是本服务添加的 |
| `provider_jobs` | 还没有同步到 Workspace 的改动；同一对象同一动作只有一行 |
| `audit_logs` | 审计；`target` 是 `<类型>:<ID>`，不含地址，托管域名的 ID 就是域名；`changes` 是托管域名各项设置修改前后的值 |
| `mutation_receipts` | `mutation_id` 的回执，重复提交返回首次创建的记录 |
| `hosted_domains` | 托管域名的设置，也是生效设置的唯一来源：`admin_subject`、`max_accounts`、`status` 和 `revision`；它的行锁让计数、登记和修改设置依次进行。`unmanaged` 的行只是一个名字，不受管理 |

不保存邮箱密码、邮件主题、正文或附件。金额是整数最小货币单位。

**账号上限。** 所有仍占用 Workspace 账号的邮箱都计入（开通中、失败、停用、到期、已取消未删除），未付款购买单的预留也计入。计数与登记在同一事务内，由该域名的行锁串行化，所以并发发放不会超过上限；被拒绝时没有订单。上限和状态都在取得行锁后读取，所以管理员的改动对所有实例的下一次发放生效。

## 托管域名

`mail-admin` 在控制台管理，改动不需要重启。每个操作开始时都查一次数据库，设置不缓存，所以改动对各实例的下一个操作生效。

| 状态 | 含义 |
| --- | --- |
| `enabled` | 可以新增 |
| `disabled` | 已停用：不能发放、购买、新建套餐和发放自有域名，也不在购买页出现 |
| `unmanaged` | 已移除，或只是旧版本留下的名字；本服务不碰它，控制台不显示 |

- **添加。** 先向 Google 核对再保存：用填写的委派管理员查这个域名，必须存在于该管理员的 Workspace 并已验证；再查一个地址，确认服务账号和管理员有权管理账号。两次都是只读请求，只用到 `admin.directory.domain` 和 `admin.directory.user`。其他 scope 是否授权、管理员能不能建号都不在核对范围内，要到第一次使用时才知道，控制台会提示先发放一个邮箱确认。同一个 Workspace 里的其他域名不会因此受管理。
- **重叠。** 不能与任何未释放的自有域名相同，也不能是它的上级或子域名；反过来发放自有域名时也一样。两者互斥，同时提交只有一个成功。
- **修改。** 委派管理员、上限（1 到 1000000）和启停，带 `expected_revision`。更换委派管理员或重新启用时要再向 Google 核对；停用和调整上限不需要，所以 Google 不可用时也能停用。
- **停用或调低上限只限制新增。** 已有邮箱、续费、仍在预留时间内的付款、失败后的重试、已发放的自有域名（包括所有者在其中新建邮箱）都照常进行。预留过期之后才到账的付款要重新占名额，域名已停用时与名额已满一样，拒绝并退款（`hosted_domain_disabled`）。停用的域名上可以重新启用旧套餐，但域名恢复之前仍不能用它发放和购买。
- **移除。** 还有下面任何一项时拒绝（`hosted_domain_in_use`）：可发放的套餐、未释放的邮箱、仍在预留的购买、有效的订单、未释放的自有域名。已停用的套餐、已结束的订单和已删除的邮箱是历史记录，不阻止移除。移除只清空设置，不调用 Google，不删除任何账号或域名。移除后不能重新启用它的旧套餐，除非重新添加。
- **旧配置的导入。** 配置里的 `domains[]` 在首次启动时导入，只有一次，由 `mutation_receipts` 里的一行记录；多个实例同时启动也只导入一次。数据库里已经有托管域名时不导入。旧配置的上限没有最大值，超过 1000000 的按 1000000 导入，并记一行警告日志。之后配置怎么改都不再读取，所以控制台移除的域名不会在重启后回来。
- **审计。** 添加、修改、移除和导入都记录操作者、时间、每项设置修改前后的值和结果；被拒绝的操作记录原因。`admin_subject` 是邮箱地址，只记首字符和域名（`w***@mail.example.test`）。

## 状态

| 状态 | 含义 | 可转到 |
| --- | --- | --- |
| `provisioning` | 已登记，等待建号 | `active`、`failed` |
| `failed` | 不能开通，等待管理员 | `provisioning`、`cancelled` |
| `active` | 可用 | `suspended`、`expired`、`cancelled` |
| `suspended` | 管理员停用 | `active`、`cancelled` |
| `expired` | 到期停用 | `active`、`cancelled` |
| `cancelled` | 已取消，Workspace 账号停用并等待删除 | `deleted` |
| `deleted` | Workspace 账号已删除，地址已释放 | — |

例外：账号注销或所属的自有域名被取消时，任何未结束的状态（包括 `provisioning`）都直接转为 `cancelled`。如果当时正在建号，建好之后会立即停用。

- **事务内不调用 Google。** 改动先和任务一起提交，再由后台执行；任务幂等，失败后按 10 秒到 15 分钟退避重试，服务重启后继续。停用与恢复按数据库当前状态执行，与到达顺序无关。
- **建号。** 先查地址再创建，并在账号上写入邮箱 ID 作为标记。响应丢失后重试时，凭标记认出自己建的账号，不会重复建号。地址上是别人的账号时转为 `failed`（`address_taken`），不接管、不修改、不删除。建号连续失败 12 次（一小时多）后转为 `failed`。
- **密码。** 初始密码随机生成，谁也看不到。用户自行设置的密码只转交给 Google。
- **到期。** 到期那一刻起接口就按 `expired` 处理，后台最迟 15 秒后停用 Workspace 账号。延期后自动恢复 `expired` 的邮箱，`suspended` 的不会恢复。
- **删除。** 停用满 30 天后才能由管理员确认删除，没有确认不会删除。账号注销的邮箱从注销起满 30 天自动删除。从未开通成功的邮箱取消后立即清理。
- **删除前核对。** 用 `provider_user_id` 再查一次账号，ID、地址或域名有任何不一致就停止，记为 `ownership_mismatch`、写审计和错误日志，等管理员处理后重新确认。删除后再查一次确认账号不存在，才写 `released_at`。
- **使用前核对。** 用户每次修改账号之前都先用 `provider_user_id` 查一次账号，ID 或地址不一致时拒绝（`ownership_mismatch`），找不到时返回 `account_missing`，不发出后续请求。读信和查看设置沿用一分钟内的核对结果。所以在 Google 管理控制台改名或重建的账号，不会再被原来的用户读取或修改。

## 购买与续费

只卖单个邮箱，只用美元，按年一次性付款。mail 只认识购买单和付款结果，不认识 Stripe；收银、到账确认和退款由 [billing](../billing/spec.md) 负责，两者由 BFF 编排。没有配置 billing 时不能购买，其他功能不变。

**销售开关。** 套餐有 `purchasable`（可新购）和 `renewable`（可续费）两个开关，默认关闭，升级后已有套餐也是关闭的，由 `mail-admin` 打开。只有 `mailbox` 类型、币种为 USD 且价格大于 0 的套餐可以打开，数据库约束同样拒绝其他套餐。

| 购买单状态 | 含义 | 可转到 |
| --- | --- | --- |
| `awaiting_payment` | 等待付款，占用地址和名额 | `fulfilled`、`closed`、`rejected`、`refunded` |
| `fulfilled` | 已付款，订单已创建或延长 | `rejected`（开通时地址被占用，或开通前注销账号）、`refunded` |
| `closed` | 没有付款就结束：`expired`、`cancelled`、`account_closed` | 迟到的付款仍可转为 `fulfilled` 或 `rejected` |
| `rejected` | 已付款但无法交付，等待自动退款 | `refunded` |
| `refunded` | 已退款 | — |

- **金额** 由服务端按套餐当前价格乘以年数计算并固定在购买单上，之后改价不影响它。请求里的预期金额只用来比较，不一致时返回 `price_changed`。一次可以买 1 到 3 年。
- **预留。** 创建购买单前先查 Workspace 是否已有这个地址，查不到结果时不卖。预留 60 分钟，到时自动释放。管理员发放和用户购买使用同一把锁、同一个计数，所以名额不会超发。
- **并发限制。** 每个用户同时只有一个未付款的新购单，每个订单同时只有一个未付款的续费单，由数据库唯一索引保证；创建购买单每个用户每小时最多 10 次。
- **取消** 时 BFF 先让收银页失效，再释放预留；如果已经付款，按付款成功处理。
- **交付。** 只有 BFF 的后台身份可以调用 `SettlePurchase`。先核对支付单编号、金额和币种，不一致就不交付（`mismatch`）；没有收款或已经退款的结果不再核对金额，只用来结束购买单。在一个事务内把预留转为订单和邮箱，再按现有流程开通；重复调用结果不变。预留已经释放时重新占用，占不到就转为 `rejected`。
- **开通。** 邮箱真正建好之前，交付一直保持未完成。开通时发现地址已被占用（`address_taken`），自动取消邮箱并退款；地址被群组或别名占用时，售前查不到，开通时 Google 会一直拒绝；重试一个多小时仍被占用，同样按地址已被占用处理并退款。只是 Google 暂时不可用时不自动退款，由管理员重试或退款；管理员取消一个从未开通成功的邮箱时，用户付的钱自动全额退回（`not_provisioned`）。
- **有效期** 从交付时开始，按 UTC 日历年相加；2 月 29 日在非闰年取 2 月 28 日。
- **续费** 只适用于 `active` 和 `expired` 的单个邮箱。从原到期日和当前时间中较晚的一个算起，总有效期不超过十年，`expired` 的邮箱自动恢复。付款期间被管理员停用或取消的，拒绝并退款。有未付款的续费单时不能确认删除（`renewal_pending`）。
- **退款后收回。** Stripe 接受退款后才收回：新购退款取消邮箱，停用满 30 天后才能删除；续费退款把到期日退回到续费之前，已经过去时立即到期。退款结果早于付款结果到达时，不会再交付。
- **账号注销** 时未付款的购买单结束并释放预留。已付款但还没有开通成功的转为 `rejected` 并退款，其余已付费用不退。
- **退款条件** 由 `GetRefundTerms` 回答，只对 `billing-admin` 开放：是否已交付、是否最近一次交付、是否还在政策期限内。退款本身见 [billing 规格](../billing/spec.md#管理员退款)。

## 到期提醒

单个邮箱到期前 30 天、7 天和 1 天，各发一封邮件到所有者的 OzID 登录邮箱。是否开通 billing 都会发送。

- mail 只知道何时提醒，usersrv 才知道登录邮箱，由 BFF 后台任务每分钟搬运一次：mail `ClaimReminders`（租约 5 分钟）→ usersrv `SendExpiryReminder` → mail `AckReminder`。三个方法都只接受 BFF 的后台身份。
- 每个订单、每个到期日、每一档只有一条提醒，usersrv 用提醒 ID 作为邮件任务 ID，所以重复搬运也只发一封。
- 续费或延期改变了到期日，旧提醒不再发出，新的到期日重新计算。中断恢复后只补发最近的一档；邮件在队列里超过 1 小时作废，由下一档提醒。
- 只提醒 `active` 的邮箱；有效期本来就短于某一档的，不发那一档；账号不是正常状态时不发。
- 邮件只写剩余天数和 OzMail 的链接，不写邮箱地址。

## 自有域名

域名由管理员用 `custom_domain` 套餐发放，发放时填写域名；用户没有自助申请的接口。域名加到套餐 `domain` 所在的 Workspace，使用它的 `admin_subject`。托管域名、它们的子域名和上级域名都不能作为自有域名。

| 状态 | 含义 | 可转到 |
| --- | --- | --- |
| `provisioning` | 正在加入 Workspace 并取得验证值 | `pending_dns`、`failed` |
| `failed` | 不能加入，等待管理员 | `provisioning`、`cancelled` |
| `pending_dns` | 等用户设置 DNS 记录 | `active`、`expired`、`cancelled` |
| `active` | 可用 | `suspended`、`expired`、`cancelled` |
| `suspended` | 管理员停用 | `active`、`cancelled` |
| `expired` | 到期 | `active` 或 `pending_dns`（取决于是否验证过）、`cancelled` |
| `cancelled` | 已取消，等待删除 | `deleted` |
| `deleted` | 已从 Workspace 移除，名称已释放 | — |

- **归属。** 先查 Workspace 里没有这个域名，写下 `provider_claimed_at`，再添加。已经存在、没有这个标记，或创建时间早于标记的域名属于别人，转为 `failed`（`domain_taken`），不修改也不删除。
- **验证。** 用户添加 TXT 记录后点验证，Google 确认且 Workspace 也显示已验证，才转为 `active`。页面同时给出 MX 记录。
- **停用** 域名时其中的邮箱一起停用，但各自的状态不变，所以恢复后正好回到原样，单独停用过的仍然停用。随域名停用的邮箱不能单独恢复。
- **到期与延期** 按订单处理，域名和其中的邮箱一起停用、一起恢复。
- **群组没有停用状态**，只能删除（限制投递要用另一套接口和授权，没有申请）。所以域名停用或到期时群组保持原样，仍会把邮件转给成员；域名取消或账号注销时，因为不能再恢复，后台立即删除全部群组，Google 不可用时自动重试。
- **取消** 域名会取消其中全部邮箱（包括开通中的）。没有验证过的域名从未使用，取消后立即清理。
- **确认删除** 要求域名和其中每个邮箱都停用满 30 天。先删除邮箱，再删除还留着的群组，最后移除域名。域名下如果有不是本服务创建的账号，不会删除它，Google 会拒绝移除域名，任务一直重试并在控制台显示，等管理员处理。
- **账号注销** 时域名和其中的邮箱一起取消、解除归属，群组立即删除，其余满 30 天自动删除。
- **邮箱** 由域名所有者新建和移除，数量上限是套餐当前的 `max_mailboxes`，计数方式与托管域名相同，在域名的行锁内完成。移除等同于取消，30 天后由管理员确认删除。
- **别名、群组和成员** 只存在 Workspace 里，不落库。每个邮箱最多 30 个别名；每个域名最多 50 个群组，用 Redis 短锁防止并发超出。新地址只接受 @ 前面的部分，保留名见[实现时的选择](#实现时的选择)。群组和成员用 ID 操作，先核对群组在这个域名上。成员可以是任何邮箱地址。
- 创建类请求都带 `mutation_id`。调用 Google 前先保存回执；响应丢失后重试会认出自己创建的对象，不会报冲突，也不会重复创建。

## 网页邮箱（只读）

- `MessageService` 只有 `ListLabels`、`ListThreads`、`GetThread`，没有任何写方法；读信只申请 `gmail.readonly`，以邮箱主人的身份调用。读信不会把邮件标为已读。
- 会话列表每页默认 20、最多 50；搜索词最长 500 个字符。每个用户每分钟最多 120 次读信请求、30 次下载。
- 单个正文超过 2 MiB，或一个会话的正文合计超过 8 MiB 时，超出的正文不返回并标记 `body_truncated`，完整内容可以下载 .eml。
- **下载。** 附件和 .eml 走 BFF 的 `GET /api/mail/mailboxes/{邮箱}/messages/{邮件}/raw` 与 `.../attachments/{附件}`，mail 服务以小块流式传给 BFF，不放宽内部 gRPC 的消息上限，也不在内存里保存整个文件。单个上限 25 MiB。响应一律是 `application/octet-stream` 附件，带 `nosniff`、`no-store` 和沙箱 CSP。传到一半失败时直接断开连接，浏览器会显示下载失败，不会留下残缺文件。附件按它在邮件里的位置编号，因为 Gmail 的附件 ID 每次都不同。
- **HTML 正文不可信。** 页面把它放进 `sandbox` iframe：没有脚本、没有本站的 origin、不能提交表单，也不能改变外层页面。iframe 内的 CSP 默认禁止一切加载，只允许内联样式和 `data:` 图片；用户点“加载远程图片”后才允许 `https:` 图片。放入之前还会去掉脚本、表单控件、嵌入内容和事件属性，这是第二层保护。`mail-web` 镜像的 CSP 会被 iframe 继承，是第三层。

## 自助设置

- 只有可用的邮箱可以查看和修改设置，每个用户每分钟最多 120 次。
- **转发。** 目标地址要先由它的主人确认：第一次填写时只登记，Google 给对方发确认邮件，转发保持原状；确认之后再次开启才生效。不能转发给自己。可以选择原邮件保留、标为已读、归档或移到已删除。
- **自动回复。** 只编辑纯文本；Gmail 里设置过格式时会提示保存将替换它。开启时主题和内容至少填一项。
- **存储用量** 来自 Google 的每日报告，通常晚两到三天，新邮箱暂时没有数据。
- **别名** 只读。
- 设置密码、退出所有设备、开启转发和撤销第三方应用要求 15 分钟内验证过 OzID 密码；关闭转发不需要。
- 设置密码、改姓名、转发、自动回复、退出所有设备和撤销应用都写审计，成功和失败都记录，不含地址。
- 每类设置单独申请 scope，缺少某一项授权时只有对应的功能不可用。`admin.directory.user` 例外：开通邮箱和使用前核对都靠它，缺少时所有功能都不可用。

## 权限与安全

- **域名限制。** 适配层的每个操作先用目标地址换取“域名许可”，请求函数只接受这个许可。许可只发给托管域名和本服务登记的自有域名，其他目标不会产生任何请求，也不会去取令牌。域名必须完全相等，子域名是另一个域名。自有域名要通过验证后才能操作其中的账号和群组；添加、验证、移除域名本身是另一种许可，只对本服务登记的自有域名有效，永远不包括托管域名。查不到数据库时按暂时故障处理，任务会重试，不会当成不受管理。唯一的例外是添加托管域名前的核对（`CheckHosting`）：它针对还不受管理的域名，只发两个只读请求。服务从不列举 Workspace 客户的域名。
- **按 ID 操作。** 接口只接受邮箱 ID，由服务端核对归属后取得地址。别人的邮箱、不存在的邮箱和已删除的邮箱都是同一个 `NOT_FOUND`。修改账号时用 `provider_user_id`，不用地址。发往 Google 的路径里，空的或只由点组成的 ID（如 `..`）一律在适配层拒绝，避免“撤销一个授权”被当成“删除账号”。
- **角色。** 管理接口要求 `mail-admin`，BFF 和 mail 服务各检查一次，`ozid-admin` 不包含它；同时要求控制台的来源白名单和 `Origin`。这个角色只能由 `usersrv-admin` 授予。支付与退款是另一个角色 `billing-admin`，两者互不包含。
- **重新认证。** 敏感操作要求 15 分钟内验证过 OzID 密码，由 BFF 检查，见[自助设置](#自助设置)；管理端是添加、修改和移除托管域名。
- **日志。** 不记录地址、密码、令牌、主题、正文、附件名和搜索词。Google 的错误只保留操作名、状态码和原因代码。

## 错误原因

失败的业务调用带 `ErrorDetail.reason`：

`domain_full`、`address_in_use`、`invalid_local_part`、`reserved_local_part`、`invalid_user_id`、`user_not_found`、`user_not_active`、`plan_not_found`、`plan_inactive`、`plan_kind_mismatch`、`domain_not_configured`、`invalid_expiry`、`invalid_plan_name`、`invalid_plan_kind`、`invalid_price`、`invalid_currency`、`invalid_max_mailboxes`、`invalid_state`、`order_expired`、`order_cancelled`、`retention_not_over`、`revision_conflict`（带 `current_revision`）、`mutation_reused`、`invalid_mutation_id`、`invalid_page_token`、`invalid_label`、`invalid_query`、`not_found`、`mailbox_not_active`、`invalid_password`、`password_rejected`、`invalid_name`、`invalid_forwarding_address`、`invalid_disposition`、`invalid_vacation`、`empty_vacation`、`invalid_period`、`app_not_found`、`rate_limited`、`reauth_required`、`unmanaged_domain`、`provider_unauthorized`、`provider_not_ready`、`provider_refused`、`provider_unavailable`、`invalid_domain`、`domain_reserved`、`domain_in_use`、`domain_not_active`、`dns_not_found`、`plan_not_sellable`、`plan_not_for_sale`、`not_renewable`、`purchase_pending`、`price_changed`、`term_too_long`、`invalid_years`、`invalid_purchase_kind`、`renewal_pending`、`too_many_aliases`、`too_many_groups`、`invalid_group_name`、`invalid_member`、`busy`、`ownership_mismatch`、`account_missing`、`too_large`、`unavailable`、`hosted_domain_disabled`、`hosted_domain_exists`、`hosted_domain_removed`、`hosted_domain_overlap`、`hosted_domain_in_use`、`invalid_admin_subject`、`invalid_max_accounts`、`domain_not_in_workspace`、`domain_not_verified`、`admin_subject_not_found`、`workspace_unauthorized`、`workspace_unavailable`。

## 实现时的选择

规格没有写明、由实现选定的做法：

- 页面上的到期提示从到期前 7 天开始，与[到期提醒](#到期提醒)的邮件各自独立。自有域名没有邮件提醒，仍由管理员延期。
- 地址名 `abuse`、`postmaster`、`admin`、`administrator`、`hostmaster`、`webmaster`、`root` 是保留的，不能用于邮箱、别名或群组，自有域名也一样。前两个 Google 本身就不允许；其余大多会被证书机构用来确认域名的控制权。
- 域名所有者移除的邮箱也要等 30 天并由管理员确认才删除，与其他取消的邮箱一致。
- 发放前由 BFF 核对 OzID 账号存在且状态正常，避免发给不存在或正在注销的账号。
- 查不到 Workspace 是否已有某个地址时（Google 不可用）不创建购买单，避免收款后再退款。
- 新购已经续费过，之后又在 Stripe 后台退了第一次付款时，只减去第一次的年数，不取消邮箱：续费的钱已经付了。
- 取消、停用后的 30 天从第一次停用算起，之后再取消不会重新计时；账号注销则从注销时重新计算。
