import { useState } from "react";
import { Field } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Spinner } from "@/components/Layout";
import { Empty, Table, when } from "@/components/mail";
import { Select } from "@/components/metro/ui";
import { Problem } from "@/components/Problem";
import { billingActions, billingActionText, billingReasonText } from "@/lib/billing-text.ts";
import { ACTOR_LABEL } from "@/lib/mail-text.ts";
import { usePaged } from "@/lib/paged";
import { Link } from "@/lib/router";
import { billingAdmin } from "@/lib/rpc";
import { paymentPathOf } from "@/lib/routes.ts";

export default function BillingAuditPage() {
  const [action, setAction] = useState("");
  return (
    <section aria-label="审计日志" className="grid gap-4">
      <div className="max-w-xs">
        <Field label="操作">
          {(a) => (
            <Select {...a} value={action} onChange={(e) => setAction(e.target.value)}>
              <option value="">全部</option>
              {billingActions.map(([k, v]) => (
                <option key={k} value={k}>{v}</option>
              ))}
            </Select>
          )}
        </Field>
      </div>
      <BillingAudit target="" action={action} />
    </section>
  );
}

/** The audit records of a target ("" for all), newest first. */
export function BillingAudit({ target, action }: { target: string; action: string }) {
  const { rows, view, reload, more } = usePaged(
    async (pageToken) => {
      const res = await billingAdmin.listAuditLogs({ target, action, pageSize: 50, pageToken });
      return { rows: res.logs, next: res.nextPageToken };
    },
    [target, action],
  );
  if (view.kind === "loading") return <Spinner />;
  if (view.kind === "failed") return <Problem error={view.error} retry={reload} />;
  return (
    <>
      <Table label="审计日志" head={target ? ["时间", "操作", "结果", "执行者"] : ["时间", "操作", "结果", "执行者", "对象"]}>
        {rows.length === 0 ? <Empty span={target ? 4 : 5}>没有记录。</Empty> : null}
        {rows.map((l) => (
          <tr key={l.id} className="border-b last:border-0">
            <td className="whitespace-nowrap px-3 py-2">{when(l.createdAt)}</td>
            <td className="whitespace-nowrap px-3 py-2">{billingActionText(l.action)}</td>
            <td className="px-3 py-2">{l.result === "ok" ? "成功" : billingReasonText(l.result) || l.result}</td>
            <td className="max-w-40 truncate px-3 py-2" title={l.actorId}>{ACTOR_LABEL[l.actorKind] ?? l.actorKind}{l.actorId ? ` ${l.actorId.slice(0, 8)}` : ""}</td>
            {target ? null : <td className="px-3 py-2"><Target value={l.target} /></td>}
          </tr>
        ))}
      </Table>
      {more ? (
        <div>
          <Button type="button" variant="outline" onClick={more}>加载更多</Button>
        </div>
      ) : null}
    </>
  );
}

function Target({ value }: { value: string }) {
  const [kind, id = ""] = value.split(":");
  if (kind === "payment") return <Link to={paymentPathOf(id)} className="font-mono text-xs text-primary underline-offset-4 hover:underline">{`支付单 ${id.slice(0, 8)}`}</Link>;
  return <span className="font-mono text-xs">{value ? `${kind === "settlement" ? "交付" : kind} ${id.slice(0, 8)}` : "—"}</span>;
}
