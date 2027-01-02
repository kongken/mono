# billing：配置、Stripe 与部署

规则见[规格](spec.md)。

## 配置

复制 `config.billing.example.yaml` 为 `config.billing.yaml`（已被 Git 忽略）。

- `stripe.mode`：`test` 或 `live`，必填。与密钥类型不一致时服务拒绝启动。
- `stripe.secret_key_file` 或 `stripe.secret_key`：API 密钥，二选一。
- `stripe.webhook_secrets_file`（每行一个）或 `stripe.webhook_secrets`（列表）：回调端点的签名密钥。
- `db_store`、`auto_migrate`、`grpc`、`internal_auth`：与其他服务相同，`audience` 是 `billing`。不需要 Redis。

Stripe 的接口地址写死在代码里，配置不能把密钥发到别处。

BFF 侧：`upstreams.billing`、`grpc.services.billing`；如果显式写了 `auth.account_cleanup`，必须把 `billing` 放在 `filesrv` 之前，否则 BFF 拒绝启动。没有配置 billing 时，页面不显示购买入口，管理员发放照常可用。

## Stripe

使用受限密钥即可，需要的权限：Checkout Sessions 写、PaymentIntents 读、Charges and Refunds 写、Disputes 读。

回调端点指向 `<BFF 的公网地址>/api/billing/webhooks/stripe`，订阅：

- `checkout.session.completed`、`checkout.session.expired`、`checkout.session.async_payment_succeeded`、`checkout.session.async_payment_failed`
- `charge.refunded`、`refund.created`、`refund.updated`、`refund.failed`
- `charge.dispute.created`、`charge.dispute.updated`、`charge.dispute.closed`

其他事件会被忽略。同一个 Stripe 账户用于别的系统时，不属于 billing 的事件也会被忽略。

不支持自定义收银页域名：billing 只交出 `checkout.stripe.com` 的地址。单笔最低金额由 Stripe 规定（USD 为 0.50），低于它的付款会被拒绝。

轮换签名密钥：在 Stripe 里轮换并保留旧密钥一段时间，把新旧两个都写进 `webhook_secrets` 并重启，旧密钥失效后再删除。

## 部署

1. usersrv 应用 `20261229181000_billing_admin_and_reminders.sql`（允许 `billing-admin` 角色和到期提醒邮件；部署 OzMail 时已经应用过就跳过），再升级 usersrv。这一步要在更新 BFF 之前完成。
2. 在 Stripe 登记[回调端点](#stripe)，取得签名密钥并写进 billing 配置。没有签名密钥 billing 不能启动；端点要到第 5 步之后才能用。
3. 建库，应用 `migrations/billing/`。
4. 部署 billing 服务（`deploy/billing/Dockerfile`，HTTP 18096、gRPC 18097）。只在内网暴露，出站只需要访问 Stripe。
5. 更新 BFF 配置并重启，检查 `/readyz/billing`。除了上面的 `upstreams` 与 `grpc.services`，还要登记返回路径：
   - `navigation.apps.admin.paths` 加上 `/billing` 和 `/billing/*`，否则验证密码后回不到支付页面。
   - `navigation.apps.mail.paths` 加上 `/plans`、`/plans/*`、`/purchases` 和 `/purchases/*`。收银页要回到 `/purchases/*`，同时配置了 mail 与 billing 而没有允许它时，BFF 拒绝启动；缺少其余路径时，登录后回不到套餐和购买记录页面。
6. 从 Stripe 发送一个测试事件，确认返回 200。
7. 授予管理员角色：`usersrv-admin grant-role -email <邮箱> -role billing-admin -operator <操作者> -reason <原因>`。
8. 手动验证之后，由 `mail-admin` 在控制台的“套餐”里打开销售开关。

Compose 示例里 `billing` 在 `billing` profile 下，默认不启动。

回滚：先从 BFF 配置里移除 billing，再停服务。停用期间到账的款项不会丢失：重新启动后会主动查询。回滚 usersrv 的迁移之前，先撤销所有 `billing-admin`。

## 日常处理

日志只有支付单编号，在控制台“支付”分区按编号查找。“只看需要处理的”列出全部异常，含义见[规格](spec.md#需要管理员处理的情况)。

| 现象 | 处理 |
| --- | --- |
| `the payment processor refused the key` | 密钥失效或缺少权限。更换后自动恢复 |
| `a webhook of the other mode was refused` | 测试环境的端点指向了正式环境，或者反过来。修正 Stripe 里的端点地址 |
| `invalid_signature` 反复出现 | 签名密钥不一致，或代理改动了请求体。支付仍会经主动对账完成 |
| `the checkout page does not match its payment` | 会话被人在 Stripe 后台改动，或密钥指向了别的账户。核对后手动处理，不会自动交付 |
| `the product does not recognize the payment` | 产品登记的金额与实收不同。核对后重新交付或退款 |
| `a result is not delivered` | BFF 或产品服务不可用，或邮箱一直没有开通成功。恢复后会自动送达 |

## 上线前的手动验证

自动化测试只连本地假服务。在 Stripe 测试模式走完：付款、会话过期、取消、退款、在 Stripe 后台退款，再用正式模式做一笔小额付款和退款。
