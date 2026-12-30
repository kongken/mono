import { useState } from "react";
import { ActionFilter, AuditRows } from "@/components/audit";
import { billingActions, billingActionText, billingReasonText } from "@/lib/billing-text.ts";
import { usePaged } from "@/lib/paged";
import { Link } from "@/lib/router";
import { billingAdmin } from "@/lib/rpc";
import { paymentPathOf } from "@/lib/routes.ts";

export default function BillingAuditPage() {
  const [action, setAction] = useState("");
  return (
    <section aria-label="审计日志" className="grid gap-4">
      <ActionFilter actions={billingActions} value={action} onChange={setAction} />
      <BillingAudit target="" action={action} />
    </section>
  );
}

/** The audit records of a target ("" for all), newest first. */
export function BillingAudit({ target, action }: { target: string; action: string }) {
  const logs = usePaged(
    async (pageToken) => {
      const res = await billingAdmin.listAuditLogs({ target, action, pageSize: 50, pageToken });
      return { rows: res.logs, next: res.nextPageToken };
    },
    [target, action],
  );
  return <AuditRows logs={logs} action={billingActionText} result={(code) => billingReasonText(code) || code} target={target ? undefined : (value) => <Target value={value} />} />;
}

function Target({ value }: { value: string }) {
  const [kind, id = ""] = value.split(":");
  if (kind === "payment") return <Link to={paymentPathOf(id)} className="font-mono text-xs text-primary underline-offset-4 hover:underline">{`支付单 ${id.slice(0, 8)}`}</Link>;
  return <span className="font-mono text-xs">{value ? `${kind === "settlement" ? "交付" : kind} ${id.slice(0, 8)}` : "—"}</span>;
}
