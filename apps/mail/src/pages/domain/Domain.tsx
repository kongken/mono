import { timestampDate } from "@bufbuild/protobuf/wkt";
import { DomainStatus, type Domain } from "@kongken/api-client/bff/mail/v1/domain_pb";
import { Notice } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { useLoad } from "@kongken/mail-core/load";
import { domainStateOf } from "@kongken/mail-core/status";
import { Card, useChange } from "@/components/Card";
import { Spinner } from "@/components/Layout";
import { day, DomainBadge, Problem, usePolling } from "@/components/mail";
import { Link } from "@/lib/router";
import { domains, write } from "@/lib/rpc";
import { DOMAINS_PATH } from "@/lib/routes.ts";
import { DOMAIN_HINT, expiryNotice } from "@/lib/text.ts";
import Groups from "./Groups";
import Mailboxes from "./Mailboxes";

export default function DomainPage({ id }: { id: string }) {
  const { state, reload, put } = useLoad(async () => (await domains.getDomain({ domainId: id })).domain!, [id]);
  usePolling(state.kind === "ready" && state.value.status === DomainStatus.PROVISIONING, reload);
  const back = <Link to={DOMAINS_PATH} className="justify-self-start text-sm text-primary underline-offset-4 hover:underline">返回自有域名</Link>;
  if (state.kind === "loading") return <Spinner />;
  if (state.kind === "failed")
    return (
      <div className="grid gap-4">
        {back}
        <Problem error={state.error} retry={reload} texts={{ not_found: "没有找到这个域名。" }} />
      </div>
    );
  const d = state.value;
  const s = domainStateOf(d.status);
  const soon = s === "active" && d.expiresAt ? expiryNotice(timestampDate(d.expiresAt), new Date(), "域名") : undefined;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
      {back}
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="break-all text-xl font-semibold">{d.name}</h1>
        <DomainBadge status={d.status} />
        <span className="text-sm text-muted-foreground">有效期到 {day(d.expiresAt)}</span>
      </div>
      {DOMAIN_HINT[s] ? <Notice kind={s === "failed" ? "error" : "info"}>{DOMAIN_HINT[s]}</Notice> : null}
      {soon ? <Notice kind={soon.urgent ? "error" : "info"}>{soon.text}</Notice> : null}
      {s === "pending_dns" ? <Verify domain={d} onVerified={put} /> : null}
      {s === "active" ? (
        <>
          <Mailboxes domain={d} onChanged={reload} />
          <Groups domain={d} />
          <details className="rounded-lg border bg-card p-4">
            <summary className="cursor-pointer text-sm font-medium">DNS 记录</summary>
            <div className="mt-3 grid grid-cols-[minmax(0,1fr)] gap-3">
              <p className="text-sm text-muted-foreground">MX 记录决定邮件送到哪里，必须一直保留；验证记录也请不要删除。</p>
              <Records domain={d} />
            </div>
          </details>
        </>
      ) : null}
    </div>
  );
}

function Records({ domain: d }: { domain: Domain }) {
  return (
    <div role="region" aria-label="DNS 记录" tabIndex={0} className="relative overflow-x-auto rounded-md border outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">
      <table className="w-full text-left text-sm">
        <caption className="sr-only">需要设置的 DNS 记录</caption>
        <thead className="border-b bg-muted text-xs text-muted-foreground">
          <tr>{["类型", "主机名", "值", "优先级"].map((h) => <th key={h} scope="col" className="whitespace-nowrap px-3 py-2 font-medium">{h}</th>)}</tr>
        </thead>
        <tbody>
          {d.dnsRecords.map((r) => (
            <tr key={r.type} className="border-b last:border-0">
              <th scope="row" className="px-3 py-2 font-medium">{r.type}</th>
              <td className="px-3 py-2">{r.name}</td>
              <td className="px-3 py-2 font-mono text-xs"><span className="select-all break-all">{r.value}</span></td>
              <td className="px-3 py-2">{r.priority || "—"}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Verify({ domain: d, onVerified }: { domain: Domain; onVerified: (d: Domain) => void }) {
  const { pending, error, change } = useChange();
  return (
    <Card title="验证域名" hint="请在域名的 DNS 服务商那里添加下面的记录，“@”表示域名本身。TXT 记录用来证明域名是你的；MX 记录让邮件送到这里，如果这个域名现在用着别的邮箱，请在切换时再修改 MX。">
      <Records domain={d} />
      {error !== undefined ? <Problem error={error} /> : null}
      <div>
        <Button type="button" disabled={pending} onClick={() => change("", async () => onVerified((await write(() => domains.verifyDomain({ domainId: d.id }))).domain!))}>
          {pending ? "正在验证…" : "我已添加，立即验证"}
        </Button>
      </div>
    </Card>
  );
}
