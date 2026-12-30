import { useCallback, useEffect, useState } from "react";
import type { AuditLog } from "@kongken/api-client/bff/mail/v1/admin_pb";
import { createEpoch } from "@kongken/account/latest";
import { Field } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Spinner } from "@/components/Layout";
import { Empty, Table, when } from "@/components/mail";
import { Select } from "@/components/metro/ui";
import { Problem } from "@/components/Problem";
import { ACTOR_LABEL, auditActions, auditActionText, codeText, reasonText } from "@/lib/mail-text.ts";
import { Link } from "@/lib/router";
import { mailAdmin } from "@/lib/rpc";
import { mailboxPathOf, mailDomainPathOf } from "@/lib/routes.ts";

export default function AuditPage() {
  const [action, setAction] = useState("");
  return (
    <section aria-label="审计日志" className="grid gap-4">
      <div className="max-w-xs">
        <Field label="操作">
          {(a) => (
            <Select {...a} value={action} onChange={(e) => setAction(e.target.value)}>
              <option value="">全部</option>
              {auditActions.map(([k, v]) => (
                <option key={k} value={k}>{v}</option>
              ))}
            </Select>
          )}
        </Field>
      </div>
      <AuditTable target="" action={action} />
    </section>
  );
}

/** The audit records of a target ("" for all), newest first. */
export function AuditTable({ target, action }: { target: string; action: string }) {
  const [logs, setLogs] = useState<AuditLog[]>([]);
  const [next, setNext] = useState("");
  const [view, setView] = useState<{ kind: "loading" | "ready" } | { kind: "failed"; error: unknown }>({ kind: "loading" });
  const [reads] = useState(createEpoch);
  const load = useCallback(
    async (token = "") => {
      const current = reads.begin();
      if (!token) setView({ kind: "loading" });
      try {
        const res = await mailAdmin.listAuditLogs({ target, action, pageSize: 50, pageToken: token });
        if (!current()) return;
        setLogs((cur) => (token ? [...cur, ...res.logs] : res.logs));
        setNext(res.nextPageToken);
        setView({ kind: "ready" });
      } catch (error) {
        if (current()) setView({ kind: "failed", error });
      }
    },
    [reads, target, action],
  );
  useEffect(() => {
    void load();
    return () => reads.invalidate();
  }, [load, reads]);

  if (view.kind === "loading") return <Spinner />;
  if (view.kind === "failed") return <Problem error={view.error} retry={() => void load()} />;
  return (
    <>
      <Table label="审计日志" head={target ? ["时间", "操作", "结果", "执行者"] : ["时间", "操作", "结果", "执行者", "对象"]}>
        {logs.length === 0 ? <Empty span={target ? 4 : 5}>没有记录。</Empty> : null}
        {logs.map((l) => (
          <tr key={l.id} className="border-b last:border-0">
            <td className="whitespace-nowrap px-3 py-2">{when(l.createdAt)}</td>
            <td className="whitespace-nowrap px-3 py-2">{auditActionText(l.action)}</td>
            <td className="px-3 py-2">{l.result === "ok" ? "成功" : reasonText(l.result) || codeText(l.result)}</td>
            <td className="max-w-40 truncate px-3 py-2" title={l.actorId}>{ACTOR_LABEL[l.actorKind] ?? l.actorKind}{l.actorId ? ` ${l.actorId.slice(0, 8)}` : ""}</td>
            {target ? null : <td className="px-3 py-2"><Target value={l.target} /></td>}
          </tr>
        ))}
      </Table>
      {next ? (
        <div>
          <Button type="button" variant="outline" onClick={() => void load(next)}>加载更多</Button>
        </div>
      ) : null}
    </>
  );
}

function Target({ value }: { value: string }) {
  const [kind, id = ""] = value.split(":");
  if (kind === "mailbox") return <Link to={mailboxPathOf(id)} className="font-mono text-xs text-primary underline-offset-4 hover:underline">{`邮箱 ${id.slice(0, 8)}`}</Link>;
  if (kind === "domain") return <Link to={mailDomainPathOf(id)} className="font-mono text-xs text-primary underline-offset-4 hover:underline">{`域名 ${id.slice(0, 8)}`}</Link>;
  return <span className="font-mono text-xs">{value ? `${{ plan: "套餐", order: "订单", purchase: "购买" }[kind!] ?? kind} ${id.slice(0, 8)}` : "—"}</span>;
}
