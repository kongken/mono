import { timestampDate } from "@bufbuild/protobuf/wkt";
import { DomainStatus } from "@kongken/api-client/bff/mail/v1/domain_pb";
import { Notice } from "@kongken/account/ui";
import { useLoad } from "@kongken/mail-core/load";
import { domainStateOf } from "@kongken/mail-core/status";
import { Spinner } from "@/components/Layout";
import { day, DomainBadge, Problem, usePolling } from "@/components/mail";
import { Link } from "@/lib/router";
import { domains } from "@/lib/rpc";
import { domainPath } from "@/lib/routes.ts";
import { DOMAIN_HINT, expiryNotice } from "@/lib/text.ts";

export default function DomainsPage() {
  const { state, reload } = useLoad(async () => (await domains.listDomains({})).domains, []);
  usePolling(state.kind === "ready" && state.value.some((d) => d.status === DomainStatus.PROVISIONING), reload);
  return (
    <section className="grid gap-4" aria-labelledby="domains-title">
      <h1 id="domains-title" className="text-xl font-semibold">自有域名</h1>
      {state.kind === "loading" ? <Spinner /> : null}
      {state.kind === "failed" ? <Problem error={state.error} retry={reload} /> : null}
      {state.kind === "ready" && state.value.length === 0 ? <Notice kind="info">你还没有自有域名。自有域名由管理员发放，发放后会出现在这里。</Notice> : null}
      {state.kind === "ready" && state.value.length > 0 ? (
        <ul className="grid gap-3 sm:grid-cols-2" data-testid="domains">
          {state.value.map((d) => {
            const s = domainStateOf(d.status);
            const soon = s === "active" && d.expiresAt ? expiryNotice(timestampDate(d.expiresAt), new Date(), "域名") : undefined;
            return (
              <li key={d.id} className="grid content-start gap-2 rounded-lg border bg-card p-4">
                <div className="flex items-start justify-between gap-3">
                  <h2 className="min-w-0 break-all font-medium">
                    <Link to={domainPath(d.id)} className="rounded-sm text-primary underline-offset-4 outline-none hover:underline focus-visible:ring-[3px] focus-visible:ring-ring/50">{d.name}</Link>
                  </h2>
                  <DomainBadge status={d.status} />
                </div>
                <p className="text-sm text-muted-foreground">
                  {s === "active" ? `${d.mailboxesUsed} / ${d.mailboxesMax} 个邮箱，有效期到 ${day(d.expiresAt)}` : s === "pending_dns" ? "设置 DNS 记录并通过验证后就可以使用。" : DOMAIN_HINT[s]}
                </p>
                {soon ? <p className={soon.urgent ? "text-sm text-destructive" : "text-sm"}>{soon.text}</p> : null}
              </li>
            );
          })}
        </ul>
      ) : null}
    </section>
  );
}
