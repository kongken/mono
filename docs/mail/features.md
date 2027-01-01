# OzMail：功能描述

规则与状态见[规格](spec.md)，部署见[运维说明](operations.md)。

## 用户端（`apps/mail`）

登录、注册和重新认证都在 OzID 完成，回来后停在原来的页面。

OzID 概览页有 OzMail 的入口。注销 OzID 账号前，注销页会说明：邮箱立即停用，群组立即删除，其余内容（邮件、自有域名、别名）满 30 天后自动永久删除，期间不能恢复（见[账号注销](../ozid/features.md#账号注销t7)）。

### 我的邮箱（`/`）

- 列出自己的邮箱、状态和有效期。没有邮箱时说明邮箱由管理员发放；开放购买时同时给出购买入口。
- 状态有：开通中、开通失败、可用、已停用、已到期、已取消。已删除的不显示。不可用的状态都有一句说明。
- 有邮箱在开通中时，页面每 5 秒自动更新。
- 可用的邮箱到期前 7 天起提示剩余天数，最后 24 小时用更醒目的提示。
- 单个邮箱到期前 30 天、7 天和 1 天，各有一封提醒邮件发到 OzID 登录邮箱。邮件写剩余天数和 OzMail 的链接，不写邮箱地址；续费或延期后不再发旧的提醒。

### 邮箱页（`/mailboxes/<ID>`）

- 地址栏里是邮箱 ID，不是邮箱地址。别人的邮箱和不存在的邮箱都显示“没有找到这个邮箱”。
- 可以续费的邮箱在有效期旁边显示“续费”。已到期的邮箱说明续费后会自动恢复，以及从哪一天起可能被永久删除。不能续费的（管理员停用、套餐没有开放续费、自有域名下的邮箱）不显示续费入口，提示联系管理员。
- 可用的邮箱可以设置密码：8 到 100 个字符，英文字母、数字和半角符号，输入两次。成功后可以用它登录 Gmail 或邮件客户端。
- 密码只转交给 Google。页面提交后立即清空输入，不写进地址栏或浏览器存储。
- 距离上次验证 OzID 密码超过 15 分钟时，页面提示去 OzID 验证，回来后需要重新填写。
- 页面上还有这些设置，各自独立加载，某一项不可用不影响其他项：
  - **姓名**：收件人看到的发件人名字。
  - **自动转发**：填写目标地址并选择如何处理原邮件。对方没有确认之前显示“还没有确认”，转发不会生效。
  - **自动回复**：主题、内容、起止日期（包含结束当天），可以只回复通讯录或同一组织的人。
  - **安全**：两步验证状态（只读）、退出所有设备（先确认）、查看和撤销第三方应用。
  - **别名与存储**：别名列表（只读）和存储用量。
- 开启转发、退出所有设备和撤销应用与设置密码一样，要求最近验证过 OzID 密码；关闭转发不需要。
- 邮箱账号在 Google 管理控制台被改名或重建后，页面提示记录对不上，不能再读信或修改设置，需要联系管理员。
- 浏览器里的登录换成另一个账号后，旧账号的内容会立即消失，旧页面发出的请求也会被拒绝。

### 购买与续费（`/plans`、`/plans/<ID>`、`/mailboxes/<ID>/renew`）

- 没有配置付款服务时，导航里没有“购买”，也没有任何续费入口；管理员发放的邮箱照常使用。
- 套餐页显示名称、每年价格（美元）和邮箱域名。名额已满时说明原因，不能购买；邮箱域名已停用的套餐不显示，恢复后重新出现。付款服务暂时不可用时仍显示套餐，但不能下单，并说明读信和设置不受影响。
- 下单页填写地址名（续费不需要）并选择 1 到 3 年。付款前显示总价、到期日（续费显示现在的和新的到期日）和退款规则，并说明到期不会自动续费。
- 价格在打开页面之后变了，提交时不会付款，页面显示新的金额供核对。
- 每个用户同时只能有一笔未付款的新购，每个邮箱同时只能有一笔未付款的续费，页面会引导到购买记录。
- 点“去付款”后前往 Stripe 的收银页；页面只会跳转到 `https://checkout.stripe.com`，其他地址一律不跳转。

退款规则：新购在开通后 7 天内可以全额退款；续费在新周期开始之前可以全额退款；邮箱到期后才续费的，新周期立即开始，默认不能退款；其他情况由管理员决定。退款联系管理员办理。

### 购买结果（`/purchases/<ID>`）与购买记录（`/purchases`）

结果页只查询状态，打开或离开都不影响处理。状态会自动更新：

| 状态 | 页面内容 |
| --- | --- |
| 等待付款 | 地址保留到几点；可以“继续付款”或“取消购买”（先确认） |
| 确认中 | 不需要再次付款；超过 30 秒后说明可以离开页面；没有完成付款的会自动关闭。从收银页返回时直接显示这个状态，没有任何付款按钮 |
| 开通中 | 已收到付款，正在开通；开通失败时说明管理员会处理，不需要再次付款 |
| 已完成 | 新购可以前往设置密码；续费显示新的到期日 |
| 已关闭 | 过期或取消，没有扣款。保留时间已过、但还不能确认有没有付款时，仍显示“确认中”，不会说没有扣款，也不引导重新购买 |
| 退款中、已退款 | 没有成功的原因（地址或名额被占用等），全额退款原路退回 |

取消时如果付款刚好已经完成，按付款成功处理。购买记录列出全部新购和续费，每次加载 20 条。

### 读信（`/mailboxes/<ID>/mail`）

- 左侧是标签（收件箱、已发送、垃圾邮件等，以及自己建的标签），右侧是会话列表，每次加载 20 条。未读的会话加粗并标出“未读”。
- 搜索范围是全部邮件，支持 Gmail 的搜索写法。搜索词不出现在地址栏里。
- 打开会话显示全部邮件，最后一封和未读的默认展开；返回后列表保持原样。
- 读信不会把邮件标为已读。页面没有写信、回复、转发、归档、删除、标记或移动的功能。
- HTML 邮件里的脚本不会执行，默认不加载远程图片。有远程图片时页面会说明原因，并提供“加载远程图片”按钮，只对这一封有效。
- 可以下载附件和 .eml 原件，单个最大 25 MB，超过时会说明。
- 服务没有读信授权时，这里给出明确说明，邮箱设置仍然可用。

### 自有域名（`/domains`、`/domains/<ID>`）

- 列出自己的域名、状态、邮箱数量和有效期。没有域名时说明域名由管理员发放。
- 等待验证时显示要设置的 TXT 和 MX 记录。点“立即验证”后，查不到记录会说明稍后再试；通过后域名变为可用。
- 可用的域名可以：
  - 新建邮箱（数量以套餐为准，满了以后按钮不可用）、移除邮箱（先确认，立即停用且不能恢复，仍占用名额直到删除）；每个邮箱的密码和设置在它自己的页面。
  - 查看、添加和删除邮箱的别名。
  - 新建和删除群组，查看、添加和移除成员。
- 邮箱、别名和群组的地址名不能用 `abuse`、`postmaster`、`admin`、`administrator`、`hostmaster`、`webmaster`、`root`，会提示换一个。
- 停用、到期、取消或登记失败的域名只显示说明，不提供操作。停用和到期不影响群组，发给群组的邮件仍会转给成员，页面会说明；取消域名会立即删除群组。

## 控制台（`apps/admin` 的“邮箱”分区）

见[控制台功能描述](../admin/features.md#邮箱管理mono-2mono-5)。

## 验收场景

| # | 场景 | 自动化测试 |
| --- | --- | --- |
| 1 | 管理员发放后用户看到“开通中”，成功后“可用”，设置密码后可以登录邮箱 | `TestChainMailGrantToFirstSignIn`、`TestGrantedMailboxBecomesUsable`、`apps/mail/tests/mailboxes.spec.ts` |
| 2 | Google 暂时不可用时自动重试，重启后继续，不重复建号 | `TestProvisioningSurvivesOutageAndRestart`、`TestLeasedJobIsTakenOverAfterItsLease`、`TestProvisioningGivesUpAndCanBeRetried` |
| 3 | 地址已存在时开通失败，原账号没有变化 | `TestExistingAccountIsNeverTakenOver` |
| 4 | 既不是托管域名、也不是已登记自有域名的目标都被拒绝，且没有发出请求 | `TestUnmanagedTargetsAreRefusedBeforeAnyRequest`（用反射检查适配层的每个方法，只有添加前的核对例外，见第 17 项）、`TestUnmanagedDomainIsRefusedWithoutARequest` |
| 5 | 用别人的邮箱 ID 调用任一接口都是 `NOT_FOUND` | `TestChainMailForeignMailboxIsNotFoundEverywhere`（检查每个方法）、`TestForeignMailboxIsNotFound` |
| 5（P3） | 设置类接口同样覆盖 | 同上，另有 `TestSettingsNeedAnActiveMailboxOfOnesOwn` |
| 6 | 到期立即停用，延期自动恢复，管理员停用的保持停用 | `TestExpiryExtensionAndSuspension` |
| 7 | 不满 30 天不能确认删除，满 30 天没有确认也不删除 | `TestDeletionNeedsRetentionAndConfirmation` |
| 8 | 账号注销后立即停用，满 30 天自动删除，地址可以重新发放 | `TestChainClosingTheAccountStopsTheMailbox`、`TestClosingTheAccount`、`TestClosingDuringProvisioning`、`apps/ozid/tests/ozid-close-account.spec.ts`（注销页的说明与进度） |
| 9 | 达到上限时拒绝且不留订单；并发争抢只成功一个；其他域名不受影响 | `TestDomainLimit` |
| 10 | 浏览、搜索、读信、下载附件和 .eml；不标为已读；没有写操作 | `TestChainMailReading`、`TestChainMailDownloadRefusals`、`TestReadingIsReadOnly`、`TestContentStreamsUpToTheLimit`、`apps/mail/tests/reading.spec.ts` |
| 11 | 含脚本和远程图片的 HTML 邮件不执行脚本，默认不发出远程请求 | `apps/mail/tests/reading.spec.ts`（“a hostile mail…”，分别在有和没有生产 CSP 时运行；“the frame alone holds…”） |
| 12 | 缺少读信授权时设置仍可用，读信显示明确错误 | `TestChainMailWithoutReadScope`、`TestMissingReadScopeOnlyStopsReading`、`apps/mail/tests/reading.spec.ts` |
| 13 | 没有 `mail-admin` 或不在来源白名单内不能调用管理接口 | `TestChainMailAdminNeedsRoleAndPerimeter`、`TestChainMailAdminOutsideTheAllowlist` |
| 14 | 数据库、日志和响应里找不到邮箱密码 | `TestChainMailPasswordLeavesNoTrace`、`TestPasswordIsStoredNowhere` |
| 15 | mail 未部署或不可用时其他产品不受影响 | `TestChainMailOutageStaysWithMail`、`TestChainWithoutMail` |
| 16 | 管理员在控制台添加托管域名后，不重启就能在它下面新建套餐和发放邮箱；没有验证密码、角色或 CSRF 时拒绝 | `TestChainMailHostedDomains`、`apps/admin/tests/mail.spec.ts` |
| 17 | 域名不在管理员的 Workspace、没有验证、管理员不存在、账号不是管理员或缺少授权时都不能添加，且没有修改 Google | `TestHostingIsCheckedWithGoogle`、`TestCheckHostingOnlyReads` |
| 18 | 停用或调低上限只阻止新增：续费、已占名额的付款、恢复和自有域名下的邮箱不受影响；预留过期后才到账的付款退款 | `TestDisabledDomainOnlyStopsWhatIsNew`、`TestReservedPlaceIsHonoured` |
| 19 | 多个实例同时发放和购买不超过上限，改动立即对所有实例生效 | `TestLimitHoldsAcrossInstances` |
| 20 | 仍有套餐、邮箱、预留、订单或自有域名时不能移除；移除与同时进行的新增、购买和到账付款互斥；移除不调用 Google，可以重新添加 | `TestRemovalWaitsForEverythingThatDepends`、`TestRemovalAndNewWorkExcludeEachOther`、`TestRemovalAndPurchasesExcludeEachOther` |
| 21 | 空库可以启动并从控制台添加第一个域名；旧配置只导入一次，多个实例同时启动也一样，用量和关联不变 | `TestTheFirstDomainCanBeAddedInTheConsole`、`TestConfiguredDomainsAreImportedOnce`、`TestImportKeepsUseAndRunsOnceForAllInstances`、`TestUpgradeOfHostedDomains` |
| 22 | 审计记录操作者、时间、修改前后和结果，不含完整的管理员地址 | `TestHostedDomainChangesAreAudited` |

购买与续费的场景编号按 [billing 验收场景](../billing/spec.md#验收场景)，页面测试在 `apps/mail/tests/shop.spec.ts`。

到期提醒邮件的测试：`internal/mail/integration/reminders_test.go`（三档各一次、续费后重新计算、中断后只补最近一档、并发领取、只提醒可用的邮箱）、`internal/usersrv/outbox/reminder_test.go`（只发一封、不含地址、账号停用不发、过时作废、缺少迁移时不丢失）、`TestChainMailExpiryReminder`（真实链路，用户和管理员都不能触发）。

自有域名的测试：`TestChainMailCustomDomain`（真实链路，含其他用户调用每个方法都是 `NOT_FOUND`）、`internal/mail/integration/domains_test.go`（归属、并发上限、停用与恢复、到期与延期、删除、注销、别名、群组、承载域名被移除）、`TestDomainOperationsAreForCustomDomainsOnly`、`TestGroupsOfAnotherDomainAreOutOfReach`、`apps/mail/tests/domains.spec.ts`、`apps/admin/tests/mail.spec.ts`。

自助设置的测试：`TestChainMailSettings`（含重新认证）、`internal/mail/integration/settings_test.go`（转发确认、自动回复、用量、每个 scope 缺失只影响自己的功能、账号对不上时不再使用）、`apps/mail/tests/settings.spec.ts`。

Go 测试在 `internal/mail/integration`、`internal/mail/google` 和 `internal/e2e`，只连本地的假 Google 服务。

## 当前限制

- 没有对真实 Google Workspace 做过验证，上线前要按[运维说明](operations.md#上线前的手动验证)手动检查。
- 自有域名到期没有邮件提醒，只在页面上显示。
- 邮件里引用的内嵌图片（`cid:`）不在正文中显示，作为附件下载。
- 正文区域高度固定，可以拖动调整：页面不读取沙箱里的内容，所以无法自动适应高度。
- 用户只能自助购买单个邮箱，不能自助申请或续费自有域名。没有自动续费、升降级和部分退款。邮箱用户不能自己取消，自有域名下的邮箱可以由所有者移除。
- 页面不检查 MX 记录是否已经生效。
