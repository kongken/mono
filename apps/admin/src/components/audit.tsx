import type { ReactNode } from "react";
import type { Timestamp } from "@bufbuild/protobuf/wkt";
import { Field } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Spinner } from "@/components/Layout";
import { Empty, Table, when } from "@/components/mail";
import { Select } from "@/components/metro/ui";
import { Problem } from "@/components/Problem";
import { ACTOR_LABEL } from "@/lib/mail-text.ts";
import type { usePaged } from "@/lib/paged";

type Change = { field: string; before: string; after: string };
type Log = { id: string; actorId: string; actorKind: string; action: string; target: string; result: string; createdAt?: Timestamp; changes?: Change[] };

/** Narrows the audit of a service to one action. */
export function ActionFilter({ actions, value, onChange }: { actions: [string, string][]; value: string; onChange: (action: string) => void }) {
  return (
    <div className="max-w-xs">
      <Field label="操作">
        {(a) => (
          <Select {...a} value={value} onChange={(e) => onChange(e.target.value)}>
            <option value="">全部</option>
            {actions.map(([k, v]) => (
              <option key={k} value={k}>{v}</option>
            ))}
          </Select>
        )}
      </Field>
    </div>
  );
}

/**
 * The audit records of a service, newest first. Without `target` they are about one record, and the column is left out.
 * `change` words the settings a record says were changed.
 */
export function AuditRows({ logs, action, result, change, target }: {
  logs: ReturnType<typeof usePaged<Log>>;
  action: (code: string) => string;
  result: (code: string) => string;
  change?: (change: Change) => string;
  target?: (value: string) => ReactNode;
}) {
  if (logs.view.kind === "loading") return <Spinner />;
  if (logs.view.kind === "failed") return <Problem error={logs.view.error} retry={logs.reload} />;
  const head = ["时间", "操作", "结果", "执行者", ...(target ? ["对象"] : [])];
  return (
    <>
      <Table label="审计日志" head={head}>
        {logs.rows.length === 0 ? <Empty span={head.length}>没有记录。</Empty> : null}
        {logs.rows.map((l) => (
          <tr key={l.id} className="border-b last:border-0">
            <td className="whitespace-nowrap px-3 py-2">{when(l.createdAt)}</td>
            <td className="whitespace-nowrap px-3 py-2">{action(l.action)}</td>
            <td className="px-3 py-2">
              {l.result === "ok" ? "成功" : result(l.result)}
              {change && l.changes?.length ? (
                <ul className="mt-1 text-xs text-muted-foreground">
                  {l.changes.map((c) => (
                    <li key={c.field} className="break-words">{change(c)}</li>
                  ))}
                </ul>
              ) : null}
            </td>
            <td className="max-w-40 truncate px-3 py-2" title={l.actorId}>{ACTOR_LABEL[l.actorKind] ?? l.actorKind}{l.actorId ? ` ${l.actorId.slice(0, 8)}` : ""}</td>
            {target ? <td className="px-3 py-2">{target(l.target)}</td> : null}
          </tr>
        ))}
      </Table>
      {logs.more ? (
        <div>
          <Button type="button" variant="outline" onClick={logs.more}>加载更多</Button>
        </div>
      ) : null}
    </>
  );
}
