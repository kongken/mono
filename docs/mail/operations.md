# OzMail：配置、授权与部署

## 配置

复制 `config.mail.example.yaml` 为 `config.mail.yaml`（已被 Git 忽略）。

- `domains[]`：`domain`、`admin_subject`（目录接口模拟的 Workspace 管理员）、`max_accounts`（账号上限，必填且大于 0，缺失时服务拒绝启动）。
- `google.service_account_file` 或 `google.service_account_json`：service account 的 JSON 密钥，二选一。
- `db_store`、`redis_store`、`key_prefix`、`auto_migrate`、`grpc`、`internal_auth`：与其他服务相同，`audience` 是 `mail`。

Google 的接口地址写死在代码里，配置不能把凭证发到别处。

BFF 侧：`upstreams.mail`、`grpc.services.mail`；如果显式写了 `auth.account_cleanup`，必须把 `mail` 放在 `filesrv` 之前，否则 BFF 拒绝启动；`navigation.apps.mail` 与 `cors_allowed_origins` 登记网页地址。

usersrv 侧：可选的 `auth.apps.mail.origin` 是到期提醒邮件里的链接，填 OzMail 的网页地址；不填时链接到 OzID。

## Google 授权

为 OzMail 单独建一个 service account，不与其他系统共用，开启 domain-wide delegation，只授予下面的 scope。每个 scope 单独申请令牌，缺少某一项只影响对应功能；`admin.directory.user` 是基础权限，缺少时不能开通邮箱，也不能使用已有邮箱。

| Scope | 用途 |
| --- | --- |
| `https://www.googleapis.com/auth/admin.directory.user` | 建号、停用、恢复、设置密码、删除；用户每次使用前核对账号；改姓名、查看别名与两步验证状态 |
| `https://www.googleapis.com/auth/admin.directory.domain` | 添加、查看和移除自有域名 |
| `https://www.googleapis.com/auth/admin.directory.group` | 自有域名的群组和成员 |
| `https://www.googleapis.com/auth/siteverification` | 取得 DNS 验证值并验证自有域名 |
| `https://www.googleapis.com/auth/admin.directory.user.security` | 退出所有设备、查看与撤销第三方应用 |
| `https://www.googleapis.com/auth/admin.reports.usage.readonly` | 存储用量 |
| `https://www.googleapis.com/auth/gmail.settings.basic` | 查看转发、查看与修改自动回复 |
| `https://www.googleapis.com/auth/gmail.settings.sharing` | 登记转发地址、开启与关闭转发 |
| `https://www.googleapis.com/auth/gmail.readonly` | 网页读信与下载。不要授予 `gmail.modify` 或 `gmail.send`，服务也不会申请 |

## 部署

1. 建库，按顺序应用 `migrations/mail/`；usersrv 应用 `20261229140000_mail_admin_role.sql`（允许 `mail-admin` 角色）和 `20261229181000_billing_admin_and_reminders.sql`（允许到期提醒邮件）。先升级 usersrv 再升级 BFF：在那之前提醒会一直重试，不会丢失。
2. 部署 mail 服务（`deploy/mail/Dockerfile`，HTTP 18094、gRPC 18095）。只在内网暴露，出站只需要访问 Google。
3. 更新 BFF 配置并重启，检查 `/readyz/mail`。
4. 用自己的地址构建 `deploy/mail-web/Dockerfile`（`VITE_API_BASE_URL`、`VITE_OZID_ORIGIN`），运行时设置 `API_ORIGIN`。网页、BFF 与 OzID 必须在同一个站点下，全部使用 HTTPS。
5. 授予管理员角色：`usersrv-admin grant-role -email <邮箱> -role mail-admin -operator <操作者> -reason <原因>`。

Compose 示例里 `mail` 和 `mail-web` 在 `mail` profile 下，默认不启动。`deploy/reverse-proxy/Caddyfile.example` 没有包含 OzMail 的站点，参照其中的 Timeline 站点把网页转给 `mail-web:80` 即可。

回滚：先从 BFF 配置里移除 mail，再停服务。回滚 usersrv 的角色迁移之前，先撤销所有 `mail-admin`。

## 日常处理

日志只有邮箱 ID，用控制台按 ID 查找。

| 现象 | 处理 |
| --- | --- |
| `address_taken` | 地址上已有别的账号。换一个地址重新发放，原记录取消即可，不会影响原账号 |
| 日志里的 `ALERT`、`ownership_mismatch` | 删除已停止：Workspace 里的账号被改名、重建，或域名对不上。在 Google 管理控制台核对，处理后在控制台重新确认删除 |
| `domain_taken` | Workspace 里已有这个域名，不是本服务添加的。原域名没有改动；核对后取消这条记录 |
| `waiting_for_mailboxes` | 域名正在等其中的邮箱删除完成，通常不需要处理 |
| 自有域名一直是“即将删除”，错误为 `provider_unavailable` | 域名下还有不是本服务创建的账号，或它仍被 Workspace 的其他设置使用。在 Google 管理控制台处理后会自动完成 |
| `provider_unauthorized` | 缺少 scope 或管理员权限。补授权后任务会自动重试；已经失败的点“重试开通” |
| `unmanaged_domain` | 域名从配置里移除了，但还有邮箱。恢复配置后再处理 |
| BFF 日志里反复出现 `a mailbox reminder waits` | usersrv 不可用，或还没有应用上面的迁移。恢复后自动补发 |

从配置里移除邮箱域名后，由它承载的自有域名也不再受管理。

从配置里移除域名不会停用或删除它的邮箱，只会让服务不再碰它们。应当先取消并删除所有邮箱。

## 上线前的手动验证

自动化测试只连本地假服务，下面几项需要在真实的测试域名上手动确认：

1. 发放一个邮箱，建号成功，能用设置的密码登录 Gmail。
2. 停用、恢复、延期都反映到 Workspace。
3. 对一个已存在的地址发放，开通失败，原账号没有变化。
4. 网页能列出、搜索和打开邮件，下载的附件与原件一致，打开未读邮件后在 Gmail 里仍是未读。
5. 转发到一个外部邮箱：对方收到确认邮件，确认后转发生效；自动回复、退出所有设备、撤销应用和存储用量与 Google 账号里的一致。
6. 发放一个自有域名：验证值与 Google 给出的一致，设置 TXT 后能通过验证，并且 Workspace 里显示为已验证；能新建邮箱、别名和群组；取消并确认删除后域名从 Workspace 移除。
7. 取消并确认删除后账号消失，同一地址可以再次发放（Google 可能需要一段时间才允许重新使用地址，期间会自动重试）。
