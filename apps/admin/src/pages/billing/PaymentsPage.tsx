import { useState, type FormEvent } from "react";
import { Field, TextField } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { PaymentBadges } from "@/components/billing";
import { Spinner } from "@/components/Layout";
import { Empty, Table, when } from "@/components/mail";
import { Select } from "@/components/metro/ui";
import { Problem } from "@/components/Problem";
import { PAY_LABEL, PAY_STATES, payStatusOf } from "@/lib/billing-text.ts";
import { price } from "@/lib/mail-text.ts";
import { usePaged } from "@/lib/paged";
import { Link } from "@/lib/router";
import { billingAdmin } from "@/lib/rpc";
import { paymentPathOf } from "@/lib/routes.ts";

const NONE = { query: "", state: "", attention: false };

export default function PaymentsPage() {
  const [filters, setFilters] = useState(NONE);
  const [draft, setDraft] = useState(NONE);
  const { rows, view, reload, more } = usePaged(
    async (pageToken) => {
      const res = await billingAdmin.listPayments({ query: filters.query.trim(), status: payStatusOf(filters.state), needsAttention: filters.attention, pageSize: 50, pageToken });
      return { rows: res.payments, next: res.nextPageToken };
    },
    [filters],
  );
  const search = (e: FormEvent) => {
    e.preventDefault();
    setFilters({ ...draft });
  };
  return (
    <section aria-label="支付单" className="grid gap-4">
      <form role="search" className="grid items-end gap-3 sm:grid-cols-[1fr_10rem_auto_auto]" onSubmit={search}>
        <TextField label="编号" hint="完整的支付单、购买单、用户 ID，或 Stripe 的会话、付款编号。" value={draft.query} onChange={(e) => setDraft({ ...draft, query: e.target.value })} autoComplete="off" autoCapitalize="none" spellCheck={false} />
        <Field label="状态" hint="默认显示全部。">
          {(a) => (
            <Select {...a} value={draft.state} onChange={(e) => setDraft({ ...draft, state: e.target.value })}>
              <option value="">全部</option>
              {PAY_STATES.map((s) => (
                <option key={s} value={s}>{PAY_LABEL[s]}</option>
              ))}
            </Select>
          )}
        </Field>
        <label className="flex items-center gap-2 text-sm sm:mb-8">
          <input type="checkbox" checked={draft.attention} onChange={(e) => setDraft({ ...draft, attention: e.target.checked })} className="size-4 accent-primary" />
          只看需要处理的
        </label>
        <Button type="submit" variant="outline" className="sm:mb-6">查询</Button>
      </form>
      {view.kind === "loading" ? <Spinner /> : null}
      {view.kind === "failed" ? <Problem error={view.error} retry={reload} /> : null}
      {view.kind === "ready" ? (
        <>
          <Table label="支付单" head={["支付单", "状态", "金额", "登记时间", "用户 ID"]}>
            {rows.length === 0 ? <Empty span={5}>没有符合条件的支付单。</Empty> : null}
            {rows.map((p) => (
              <tr key={p.payment!.id} className="border-b last:border-0">
                <th scope="row" className="px-3 py-2 font-medium">
                  <Link to={paymentPathOf(p.payment!.id)} className="font-mono text-xs text-primary underline-offset-4 hover:underline">{p.payment!.id.slice(0, 8)}</Link>
                </th>
                <td className="px-3 py-2"><PaymentBadges payment={p} /></td>
                <td className="whitespace-nowrap px-3 py-2">{price(p.payment!.amountMinor, p.payment!.currency)}</td>
                <td className="whitespace-nowrap px-3 py-2">{when(p.createdAt)}</td>
                <td className="max-w-40 truncate px-3 py-2 font-mono text-xs" title={p.userId}>{p.userId || "（账号已注销）"}</td>
              </tr>
            ))}
          </Table>
          {more ? (
            <div>
              <Button type="button" variant="outline" onClick={more}>加载更多</Button>
            </div>
          ) : null}
        </>
      ) : null}
    </section>
  );
}
