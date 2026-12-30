# billing（支付服务）规格

billing 替各产品收款：登记支付单、打开 Stripe 托管收银页、确认到账、退款，并把结果交给产品。它只认识产品名、引用编号、金额和用户 ID，不认识邮箱、域名和套餐。目前唯一的使用方是 OzMail（见[购买与续费](../mail/spec.md)）。配置、密钥与部署见[运维说明](operations.md)。任务编号 MONO-7 到 MONO-10。

仓库是公开的：Stripe 密钥、账户、会话与付款编号、真实定价都不写进仓库；测试里的金额和编号全部虚构。

## 范围

- 只接 Stripe，只用美元（USD），一次性付款。使用 Stripe 托管收银页，不接触卡号。
- 只开放银行卡这一类付款方式，因为它即时到账。
- 只支持全额退款。

不包含：自动扣款、余额、优惠码、部分退款、其他支付渠道、发票、税务计算和多币种。

## 架构

- `cmd/billing`（`internal/billing`）是唯一持有 Stripe 密钥和回调签名密钥的服务，没有公网入口，只提供内部 gRPC `billing.v1` 与健康检查。适配层在 `internal/billing/stripe`，直接调用 REST 接口并固定接口版本。
- 业务服务之间不互相调用，由 BFF 编排。Stripe 的回调发到 BFF 的固定地址，BFF 把原始请求体和签名头交给 billing。
- billing 是 BFF 的可选服务，健康状态单独在 `/readyz/billing`。Stripe 不是就绪条件：它不可用时服务照常应答，稍后补上。
- **后台身份。** 领取结果和确认结果用 BFF 的后台身份（角色 `platform-worker`，主体 `worker:bff`）。用户的主体是 UUID，usersrv 也没有这个角色，所以任何用户会话都不能取得它。

## 数据

| 表 | 说明 |
| --- | --- |
| `payments` | 支付单；`(product, reference)` 唯一，所以一件商品只有一次收款；账号注销后 `user_id` 清空 |
| `refunds` | 退款；每个支付单最多一笔未失败的（数据库唯一索引） |
| `provider_events` | 见过的回调事件，只有编号、类型和处理时间，不保存内容 |
| `settlements` | 等产品确认的结果（`paid`、`closed`、`refunded`），每个支付单每种一行 |
| `audit_logs` | 审计；`target` 是 `<类型>:<ID>` |

金额是整数最小货币单位。不保存收银页地址、付款人信息、回调内容和密钥。支付、退款和审计记录不自动清理。

## 状态

| 状态 | 含义 | 可转到 |
| --- | --- | --- |
| `created` | 已登记，收银页还没有交给用户 | `open`、`closed` |
| `open` | 可以付款 | `paid`、`closed` |
| `paid` | 已到账 | `refunded` |
| `closed` | 没有收款就结束：`expired`、`cancelled`、`account_closed`、`failed` 或 `not_opened` | — |
| `refunded` | Stripe 已接受全额退款 | — |

退款：`requested` → `submitted` → `succeeded` 或 `failed`。退款被接受之后仍可能被银行退回，所以 `succeeded` 之后也可能变成 `failed`；此时支付单保持 `refunded`，可以再发起一笔退款。

- **只相信查询结果。** 支付单只根据 Stripe 对查询的回答转为 `paid`、`closed` 或 `refunded`。回调只用来触发一次查询，所以重复、乱序或伪造的回调都不会改变结果；浏览器跳回页面也不触发任何事。
- **核对。** 会话编号、支付单编号、金额、币种和 livemode 有任何一项不符，就不改变支付单，记为 `provider_mismatch` 并告警。只有 `payment_status` 为 `paid` 才算到账。
- **事务内不调用 Stripe。** 先提交状态，再由后台执行，失败后按 10 秒到 15 分钟退避重试；每个支付单同时只有一个后台任务处理（租约）。
- **主动对账。** 未结束的支付单在头 15 分钟每分钟查一次，之后每 5 分钟一次，会话过期后再查一次。未完成的退款从每分钟逐渐放宽到每 6 小时一次。完全收不到回调时也能得到同样的结果。
- **创建会话。** 会话有效期 35 分钟，幂等键取自支付单编号，所以重复请求得到同一个收银页。收银页地址每次向 Stripe 取，不保存。
- **取消。** 先让 Stripe 的会话失效，再关闭支付单。用户抢先付款时以付款为准。Stripe 不可用时记下取消请求，稍后执行，期间不再给出收银页地址。
- **退款。** 发起前总是先列出这笔付款已有的退款，再用取自退款编号的幂等键创建，所以响应丢失、服务重启或有人同时在 Stripe 后台退款都不会退两次。Stripe 接受之后才通知产品收回权益。
- **外部退款与争议。** 在 Stripe 后台全额退款按同样的规则处理；部分退款只记录并告警；争议只记录并告警。

## 管理员退款

在控制台的“支付”分区操作（见[控制台功能描述](../admin/features.md#支付mono-10)），接口是 `bff.billing.v1.BillingAdminService`，每个方法都要求 `billing-admin`。这个角色与其他角色互不包含，只能由 `usersrv-admin` 授予，同时受控制台的来源白名单和 `Origin` 限制。

- **条件。** 只退全额；必须填写原因；15 分钟内验证过 OzID 密码；只能退同一订单最近一次已交付的购买，还没有交付的随时可退。每次操作都写审计。
- **政策期限由产品判断。** BFF 退款前以管理员身份询问产品（`mail.v1.SettlementService.GetRefundTerms`）：新购看交付后是否满 7 天，续费看新周期是否已经开始；到期后才续费的新周期立即开始，所以默认不在期限内。超出期限时必须再确认一次（`confirm_outside_policy`），否则返回 `outside_policy`。产品无法回答时不退款（`terms_unavailable`）。
- **重复点击** 只有一笔退款。失败的退款可以重新发起。

## 把结果交给产品

结果与支付单的变化写在同一个事务里，BFF 后台任务领取（租约 2 分钟）、交给产品、再确认。任一步中断都会重试。产品的回答：

| 回答 | 含义 |
| --- | --- |
| `delivered` | 产品已处理 |
| `rejected` | 无法交付。在确认的同一个事务里登记全额退款 |
| `deferred` | 还没有最终结果，或产品暂时不可用，按 5 秒到 15 分钟退避重试 |
| `mismatch` | 金额、币种或引用不符。不交付也不退款，等管理员处理 |

已退款的支付单，还没送达的 `paid` 结果会作废，只通知退款。

## 账号注销

清空支付单里的用户 ID，仍可付款的会话排队失效；步骤只提交状态，不等待 Stripe。注销后才到账的款项没有用户，产品会拒绝，于是自动全额退款。金额、时间和 Stripe 编号保留，用于对账和退款。

## 安全

- **回调路由** 是 `POST /api/billing/webhooks/stripe`：只接受 POST，不读取 Cookie，不需要 CSRF，请求体最多 256 KB。验签使用原始请求体，时间容差 5 分钟；验签失败返回 400，不写任何数据。落库后立即返回成功，落库失败返回 503 让 Stripe 重发。
- **用户 ID、邮箱地址和域名不发给 Stripe。** 只发送套餐名称、金额、支付单编号和返回地址；返回地址只含引用编号。收据邮箱由用户在收银页自己填写。
- **访问他人的支付单** 与不存在时一样是 `NOT_FOUND`。
- **测试与正式不能混用。** 密钥类型与 `stripe.mode` 不一致时服务拒绝启动。
- **日志** 只有编号、状态和原因代码，没有密钥、签名、回调原文、收银页地址和付款人信息。

## 错误原因

`invalid_product`、`invalid_reference`、`invalid_amount`、`invalid_currency`、`invalid_description`、`invalid_return_url`、`invalid_user_id`、`invalid_outcome`、`invalid_note`、`invalid_page_token`、`invalid_signature`、`invalid_payload`、`livemode_mismatch`、`checkout_window_closed`、`payment_conflict`、`payment_refused`、`provider_unavailable`、`not_refundable`、`already_settled`、`revision_conflict`（带 `current_revision`）、`not_found`。

管理员退款另有由 BFF 返回的 `reauth_required`、`not_latest_purchase`、`outside_policy`、`terms_unavailable`。

## 需要管理员处理的情况

| 代码 | 含义 |
| --- | --- |
| `provider_mismatch` | Stripe 返回的会话与支付单对不上 |
| `provider_unreachable` | 连续 6 次无法查询 Stripe |
| `disputed` | 有未结束的争议 |
| `partial_refund` | 在 Stripe 后台部分退款 |
| `refund_failed` | 退款失败，且没有新的退款 |
| `delivery_mismatch` | 产品不认识这笔付款 |
| `delivery_overdue` | 结果超过 15 分钟没有送达 |

每一项同时写一条以 `billing: ALERT` 开头的错误日志，并可在控制台用“只看需要处理的”筛选出来。`delivery_mismatch` 和 `delivery_overdue` 可以在控制台重新交付。

## 验收场景

| # | 场景 | 自动化测试 |
| --- | --- | --- |
| 1 | 付款后自动开通；只有一个订单和一个邮箱 | `TestChainBillingPurchaseToMailbox`、`TestPaidPurchaseBecomesOneMailbox`、`apps/mail/tests/shop.spec.ts` |
| 2 | 回调重复、乱序或并发，只交付一次 | `TestRepeatedAndUnorderedWebhooksSettleOnce`、`TestChainBillingPurchaseToMailbox` |
| 3 | 完全收不到回调，主动对账仍完成交付 | `TestReconcilingWithoutWebhooks`、`TestChainBillingSurvivesRestarts` |
| 4 | 付款后 BFF、billing 或 mail 任一重启，最终完成且不重复 | `TestChainBillingSurvivesRestarts`、`TestRestartsLoseNothing` |
| 5 | 争抢最后一个名额或同一地址只有一个能付款；管理员发放不占用已预留的名额 | `TestReservationsAndGrantsShareTheLimit`、`TestReservedPlaceIsHonoured` |
| 6 | 过期或取消后释放预留 | `TestUnpaidPurchasesMakeWay`、`TestChainBillingCancelling` |
| 7 | 取消与付款同时发生，只能是已交付，或已关闭且没有扣款 | `TestCancellingAgainstPaying`、`TestCancellingDuringAnOutage`、`TestChainBillingCancelling` |
| 8 | 预留释放后才到账且地址已被占用，自动全额退款，不产生订单 | `TestChainBillingUndeliverableIsRefunded`、`TestAddressTakenAfterPayment`、`TestAddressHeldByAGroup`、`TestLatePayments`、`TestLatePaymentForAFullDomain`、`TestRejectedPaymentsAreRefunded` |
| 9 | 续费从原到期日顺延；已到期的从当前时间起算并恢复；管理员停用的不能续费 | `TestRenewals`、`TestCalendarYears`、`apps/mail/tests/shop.spec.ts` |
| 10 | 改价不影响已创建的购买单；客户端篡改金额无效 | `TestAmountsAreFixedByTheServer`、`apps/mail/tests/shop.spec.ts` |
| 11 | 签名错误、过期、livemode 或金额不符，都不交付 | `TestWebhookSignature`、`TestForgedAndForeignEventsChangeNothing`、`TestMismatchingPagesAreNeverSettled`、`TestMismatchingPaymentsAreNotDelivered`、`TestChainBillingWebhook` |
| 12 | 新购退款后停用、满 30 天才可删除；续费退款后到期日回退；重复点击只退一次 | `TestChainBillingAdminRefund`、`TestRefundsTakeBackWhatWasBought`、`TestRefundingARenewalOfAnExpiredMailbox`、`TestRefundHappensOnce`、`TestRefundSurvivesALostAnswer`、`apps/admin/tests/billing.spec.ts` |
| 13 | 退款失败出现在异常项中并告警 | `TestChainBillingAdminFailedRefund`、`TestFailedRefunds`、`apps/admin/tests/billing.spec.ts` |
| 14 | 别人的购买单是 `NOT_FOUND`；没有 `billing-admin` 不能查询支付或退款 | `TestChainBillingForeignPurchaseIsNotFound`、`TestForeignPurchaseIsNotFound`、`TestChainBillingAdminNeedsTheRole`、`TestEveryAdminMethodNeedsTheBillingRole` |
| 15 | 付款期间注销账号，自动退款、不开通；支付记录保留但没有用户 ID | `TestChainBillingClosingTheAccount`、`TestClosingTheAccount`、`TestClosingTheAccountWithPurchases` |
| 16 | billing 不可用时只影响新购和续费 | `TestChainBillingOutage`、`TestChainWithoutBilling`、`apps/mail/tests/shop.spec.ts` |
| 17 | 升级后已有套餐都不可购买，直到管理员打开 | `TestUpgradeSellsNothing`、`TestSwitches`、`TestRenewingHasItsOwnSwitch`、`apps/admin/tests/billing.spec.ts` |
| 18 | 日志和数据库里没有密钥、回调原文和付款人信息 | `TestNothingSecretIsStoredOrLogged`、`TestChainBillingLogsNothingSecret` |
| 19 | 自有域名套餐不能销售，也不能购买或续费 | `TestSwitches` |
| 20 | 控制台标出退款是否在政策期限内，超出时二次确认 | `TestRefundTerms`、`TestChainBillingAdminRefund`、`apps/admin/tests/billing.spec.ts` |

另外：外部退款和争议 `TestRefundsMadeOutside`、`TestRefundRacesTheDashboard`、`TestDisputesAreReportedOnly`、`TestChainBillingExternalRefundAndDispute`；金额对不上时的重新交付和退款 `TestChainBillingAdminMismatch`；已付款但从未开通成功的邮箱被取消时自动退款 `TestChainBillingCancelledBeforeUseIsRefunded`、`TestCancellingWhatNeverCameIntoUse`；还不能确认是否付款时不说没有扣款 `TestChainBillingOutage`；产品不可用时不退款 `TestChainBillingAdminNeedsTheTerms`；后台身份 `TestChainBillingBackgroundIdentity`、`TestChainBillingUsersCannotSettle`。

Go 测试在 `internal/billing`、`internal/mail/integration` 和 `internal/e2e`，只连本地的假 Stripe 和假 Google。

## 当前限制

- 没有连接过真实的 Stripe，上线前要按[运维说明](operations.md#上线前的手动验证)手动检查。
- 告警只有错误日志和控制台筛选，没有接入通知渠道。
- 退款失败时，已经收回的权益不会自动恢复。
