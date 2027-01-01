# OzMail：配置、授权与部署

## 配置

复制 `config.mail.example.yaml` 为 `config.mail.yaml`（已被 Git 忽略）。

- `domains[]`：可选，只用来把旧版本的域名导入数据库，见[从配置迁移托管域名](#从配置迁移托管域名)。新部署不需要填写，启动后在控制台「邮箱 → 托管域名」添加。
- `google.service_account_file` 或 `google.service_account_json`：service account 的 JSON 密钥，二选一。
- `db_store`、`redis_store`、`key_prefix`、`auto_migrate`、`grpc`、`internal_auth`：与其他服务相同，`audience` 是 `mail`。

Google 的接口地址写死在代码里，配置不能把凭证发到别处。

BFF 侧：`upstreams.mail`、`grpc.services.mail`；如果显式写了 `auth.account_cleanup`，必须把 `mail` 放在 `filesrv` 之前，否则 BFF 拒绝启动；`navigation.apps.mail` 与 `cors_allowed_origins` 登记网页地址。

usersrv 侧：可选的 `auth.apps.mail.origin` 是到期提醒邮件里的链接，填 OzMail 的网页地址；不填时链接到 OzID。

## Google 授权

为 OzMail 单独建一个 service account，不与其他系统共用，开启 domain-wide delegation，只授予下面的 scope。每个 scope 单独申请令牌，缺少某一项只影响对应功能；`admin.directory.user` 是基础权限，缺少时不能开通邮箱，也不能使用已有邮箱。多个托管域名可以在不同的 Workspace 里，每个 Workspace 都要给这个 service account 授权。

| Scope | 用途 |
| --- | --- |
| `https://www.googleapis.com/auth/admin.directory.user` | 建号、停用、恢复、设置密码、删除；用户每次使用前核对账号；改姓名、查看别名与两步验证状态 |
| `https://www.googleapis.com/auth/admin.directory.domain` | 添加托管域名前核对归属；添加、查看和移除自有域名 |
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
6. 在控制台「邮箱 → 托管域名」添加域名，填写委派管理员（目录接口模拟的 Workspace 管理员）和账号上限。域名要先在 Google 管理控制台添加并验证。核对只用到 `admin.directory.domain` 和 `admin.directory.user` 的读取，所以开放购买之前先发放一个邮箱，确认能建号、能读信：管理员没有建号权限时域名也能添加，用户付款后才会开通失败。

Compose 示例里 `mail` 和 `mail-web` 在 `mail` profile 下，默认不启动。`deploy/reverse-proxy/Caddyfile.example` 没有包含 OzMail 的站点，参照其中的 Timeline 站点把网页转给 `mail-web:80` 即可。

回滚：先从 BFF 配置里移除 mail，再停服务。回滚 usersrv 的角色迁移之前，先撤销所有 `mail-admin`。

## 从配置迁移托管域名

升级前，托管域名在 mail 配置的 `domains[]` 里；升级后在数据库里。

1. 备份 mail 数据库，应用 `20270101134037_hosted_domains.sql`。它只加列和约束，旧版本可以继续运行。
2. 保留配置里的 `domains[]`，升级 mail 服务。第一个启动的实例把全部域名导入为“已启用”，日志是 `the configured mail domains are in the database now`。导入不向 Google 核对。超过 1000000 的上限按 1000000 导入，日志里有一行警告。
3. **校验。** 与配置逐项比对，`mailboxes` 应当与升级前控制台显示的已用数量一致（不含等待付款的）：

   ```sql
   SELECT h.name, h.status, h.admin_subject, h.max_accounts, count(m.id) AS mailboxes
   FROM hosted_domains h LEFT JOIN mailboxes m ON m.domain = h.name AND m.released_at IS NULL
   WHERE h.status <> 'unmanaged' GROUP BY h.name ORDER BY h.name;
   ```

   下面的查询应当没有结果。有结果的是升级前就不在配置里的域名，它们的邮箱和自有域名仍然不受管理，需要时在控制台添加：

   ```sql
   SELECT used.name FROM (
     SELECT domain AS name FROM mailboxes WHERE released_at IS NULL AND domain_id IS NULL
     UNION SELECT host_domain FROM domains WHERE released_at IS NULL
   ) used WHERE used.name NOT IN (SELECT name FROM hosted_domains WHERE status <> 'unmanaged');
   ```

4. 升级 BFF 和 `admin-web`。全部 mail 实例升级完成之前，不要在控制台修改托管域名：旧实例仍按配置执行。
5. 之后可以从配置里删除 `domains[]`。留着也不会再读取，每次启动会记一行日志。

**回滚。** 旧版本只认配置，所以先用上面第一个查询把当前的域名写回 `domains[]`，再回退 `admin-web`、BFF 和 mail 服务；只回退 mail 时，控制台的「托管域名」页不可用，也看不到用量。停用的域名也要写回，否则它的邮箱会不受管理。旧版本没有停用：回退之前在控制台停用这个域名的全部套餐（单邮箱和自有域名），就不能再用它发放和购买，已有邮箱仍可续费；`max_accounts` 照实写回。只有预留已过期才到账的付款，在还有名额时仍会开通。迁移不需要撤销，新增的列对旧版本没有影响。再次升级时不会重新导入，回滚期间改过的配置要在控制台里补上。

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
| `unmanaged_domain` | 域名不在托管域名里，但还有邮箱（只会发生在旧版本从配置里移除的域名上）。在控制台重新添加后再处理 |
| 添加托管域名时 `workspace_unauthorized` | 目标 Workspace 没有给 service account 授权上表的 scope，或填写的账号不是管理员。新授权可能要过一段时间才生效 |
| 添加托管域名时 `admin_subject_not_found` | 管理员账号不存在或已停用。地址无误时，检查 service account 的密钥是否被删除、服务器时间是否准确：Google 对这几种情况返回同一个错误 |
| 添加托管域名时 `domain_not_in_workspace` | 域名不在这个管理员的 Workspace 里，或只是别名域名。别名域名不能建账号，要作为辅助域名添加 |
| BFF 日志里反复出现 `a mailbox reminder waits` | usersrv 不可用，或还没有应用上面的迁移。恢复后自动补发 |

要停止使用一个托管域名，先在控制台停用它，再停用它的套餐，取消并删除其中的邮箱和自有域名，最后移除。移除不会改动 Google Workspace，域名和其他账号要在 Google 管理控制台处理。

## 上线前的手动验证

自动化测试只连本地假服务，下面几项需要在真实的测试域名上手动确认：

1. 在控制台添加一个托管域名：正确的管理员能通过核对；换成普通账号、不存在的账号或别的 Workspace 里的域名时被拒绝，且提示的原因正确。然后发放一个邮箱，建号成功，能用设置的密码登录 Gmail。
2. 停用、恢复、延期都反映到 Workspace。
3. 对一个已存在的地址发放，开通失败，原账号没有变化。
4. 网页能列出、搜索和打开邮件，下载的附件与原件一致，打开未读邮件后在 Gmail 里仍是未读。
5. 转发到一个外部邮箱：对方收到确认邮件，确认后转发生效；自动回复、退出所有设备、撤销应用和存储用量与 Google 账号里的一致。
6. 发放一个自有域名：验证值与 Google 给出的一致，设置 TXT 后能通过验证，并且 Workspace 里显示为已验证；能新建邮箱、别名和群组；取消并确认删除后域名从 Workspace 移除。
7. 取消并确认删除后账号消失，同一地址可以再次发放（Google 可能需要一段时间才允许重新使用地址，期间会自动重试）。
