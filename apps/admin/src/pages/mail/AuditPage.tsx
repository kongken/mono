import { useState } from "react";
import { ActionFilter, AuditRows } from "@/components/audit";
import { auditActions, auditActionText, codeText, reasonText, settingChangeText } from "@/lib/mail-text.ts";
import { usePaged } from "@/lib/paged";
import { Link } from "@/lib/router";
import { mailAdmin } from "@/lib/rpc";
import { mailboxPathOf, mailDomainPathOf } from "@/lib/routes.ts";

export default function AuditPage() {
  const [action, setAction] = useState("");
  return (
    <section aria-label="审计日志" className="grid gap-4">
      <ActionFilter actions={auditActions} value={action} onChange={setAction} />
      <AuditTable target="" action={action} />
    </section>
  );
}

/** The audit records of a target ("" for all), newest first. */
export function AuditTable({ target, action }: { target: string; action: string }) {
  const logs = usePaged(
    async (pageToken) => {
      const res = await mailAdmin.listAuditLogs({ target, action, pageSize: 50, pageToken });
      return { rows: res.logs, next: res.nextPageToken };
    },
    [target, action],
  );
  return (
    <AuditRows
      logs={logs}
      action={auditActionText}
      result={(code) => reasonText(code) || codeText(code)}
      change={settingChangeText}
      target={target ? undefined : (value) => <Target value={value} />}
    />
  );
}

function Target({ value }: { value: string }) {
  const [kind, id = ""] = value.split(":");
  if (kind === "mailbox") return <Link to={mailboxPathOf(id)} className="font-mono text-xs text-primary underline-offset-4 hover:underline">{`邮箱 ${id.slice(0, 8)}`}</Link>;
  if (kind === "domain") return <Link to={mailDomainPathOf(id)} className="font-mono text-xs text-primary underline-offset-4 hover:underline">{`域名 ${id.slice(0, 8)}`}</Link>;
  if (kind === "hosted_domain") return <span className="break-all text-xs">{id}</span>;
  return <span className="font-mono text-xs">{value ? `${{ plan: "套餐", order: "订单", purchase: "购买" }[kind!] ?? kind} ${id.slice(0, 8)}` : "—"}</span>;
}
