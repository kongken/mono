import { useCallback, useEffect, useState, type FormEvent } from "react";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { PlanKind, type AdminDomain } from "@kongken/api-client/bff/mail/v1/admin_pb";
import { createEpoch } from "@kongken/account/latest";
import { Field, FORM_CLASS, Notice, TextField, useRunner } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@kongken/ui/dialog";
import { useLoad } from "@kongken/mail-core/load";
import { domainStatusOf } from "@kongken/mail-core/status";
import { Spinner } from "@/components/Layout";
import { ChangeProblem, DomainBadge, Empty, Table, when } from "@/components/mail";
import { Select } from "@/components/metro/ui";
import { Problem } from "@/components/Problem";
import { DOMAIN_LABEL, DOMAIN_STATES, endOfDay, price } from "@/lib/mail-text.ts";
import { Link, navigate } from "@/lib/router";
import { mailAdmin, write } from "@/lib/rpc";
import { mailDomainPathOf } from "@/lib/routes.ts";

type Filters = { query: string; state: string };
const NONE: Filters = { query: "", state: "" };
/** The filter entry for what an administrator may delete now; every other entry is a state. */
const AWAITING = "awaiting";

export default function DomainsPage() {
  const [filters, setFilters] = useState(NONE);
  const [draft, setDraft] = useState(NONE);
  const [rows, setRows] = useState<AdminDomain[]>([]);
  const [next, setNext] = useState("");
  const [view, setView] = useState<{ kind: "loading" | "ready" } | { kind: "failed"; error: unknown }>({ kind: "loading" });
  const [granting, setGranting] = useState(false);
  const [reads] = useState(createEpoch);

  const load = useCallback(
    async (f: Filters, token = "") => {
      const current = reads.begin();
      if (!token) setView({ kind: "loading" });
      try {
        const res = await mailAdmin.listAdminDomains({
          query: f.query.trim(), status: domainStatusOf(f.state), awaitingDeletion: f.state === AWAITING, pageSize: 50, pageToken: token,
        });
        if (!current()) return;
        setRows((cur) => (token ? [...cur, ...res.domains] : res.domains));
        setNext(res.nextPageToken);
        setView({ kind: "ready" });
      } catch (error) {
        if (current()) setView({ kind: "failed", error });
      }
    },
    [reads],
  );
  useEffect(() => {
    void load(filters);
    return () => reads.invalidate();
  }, [load, filters, reads]);

  const search = (e: FormEvent) => {
    e.preventDefault();
    setFilters(draft);
  };

  return (
    <section aria-label="自有域名列表" className="grid gap-4">
      <form role="search" className="grid items-end gap-3 sm:grid-cols-[1fr_12rem_auto_auto]" onSubmit={search}>
        <TextField label="域名或用户 ID" hint="按域名开头查找，或填写完整的用户 ID。" value={draft.query} onChange={(e) => setDraft({ ...draft, query: e.target.value })} autoComplete="off" spellCheck={false} />
        <Field label="状态" hint="默认不显示已删除的。">
          {(a) => (
            <Select {...a} value={draft.state} onChange={(e) => setDraft({ ...draft, state: e.target.value })}>
              <option value="">全部</option>
              <option value={AWAITING}>待确认删除</option>
              {DOMAIN_STATES.map((s) => (
                <option key={s} value={s}>{DOMAIN_LABEL[s]}</option>
              ))}
            </Select>
          )}
        </Field>
        <Button type="submit" variant="outline" className="sm:mb-6">查询</Button>
        <Button type="button" className="sm:mb-6" onClick={() => setGranting(true)}>发放域名</Button>
      </form>
      {view.kind === "loading" ? <Spinner /> : null}
      {view.kind === "failed" ? <Problem error={view.error} retry={() => void load(filters)} /> : null}
      {view.kind === "ready" ? (
        <>
          <Table label="自有域名" head={["域名", "状态", "到期", "用户 ID", "邮箱数"]}>
            {rows.length === 0 ? <Empty span={5}>没有符合条件的域名。</Empty> : null}
            {rows.map((m) => (
              <tr key={m.id} className="border-b last:border-0">
                <th scope="row" className="px-3 py-2 font-medium">
                  <Link to={mailDomainPathOf(m.id)} className="text-primary underline-offset-4 hover:underline">{m.name}</Link>
                </th>
                <td className="whitespace-nowrap px-3 py-2">
                  <DomainBadge status={m.status} />
                  {m.deletable ? <span className="ml-2 text-xs text-destructive">{m.autoDelete ? "即将删除" : "待确认删除"}</span> : null}
                </td>
                <td className="whitespace-nowrap px-3 py-2">{when(m.order?.expiresAt)}</td>
                <td className="max-w-40 truncate px-3 py-2 font-mono text-xs" title={m.userId}>{m.userId || "（账号已注销）"}</td>
                <td className="whitespace-nowrap px-3 py-2">{`${m.mailboxesUsed} / ${m.mailboxesMax}`}</td>
              </tr>
            ))}
          </Table>
          {next ? (
            <div>
              <Button type="button" variant="outline" onClick={() => void load(filters, next)}>加载更多</Button>
            </div>
          ) : null}
        </>
      ) : null}
      <Dialog open={granting} onOpenChange={setGranting}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>发放域名</DialogTitle>
            <DialogDescription>域名会添加到套餐所在的 Workspace，用户按页面提示设置 DNS 记录并通过验证后才能使用。</DialogDescription>
          </DialogHeader>
          {granting ? <GrantForm onDone={(id) => navigate(mailDomainPathOf(id))} /> : null}
        </DialogContent>
      </Dialog>
    </section>
  );
}

function GrantForm({ onDone }: { onDone: (id: string) => void }) {
  // One form is one grant: pressing the button again after a lost answer repeats it, never doubles it.
  const [mutationId, setMutationId] = useState(() => crypto.randomUUID());
  const { state } = useLoad(() => mailAdmin.listPlans({}), []);
  const [f, setF] = useState({ userId: "", planId: "", name: "", expires: "" });
  const [error, setError] = useState<unknown>();
  const [missing, setMissing] = useState(false);
  const { pending, run } = useRunner();
  const set = (k: keyof typeof f, v: string) => {
    setF((cur) => ({ ...cur, [k]: v }));
    setMutationId(crypto.randomUUID());
  };
  if (state.kind === "loading") return <Spinner />;
  if (state.kind === "failed") return <Problem error={state.error} />;
  const plans = state.value.plans.filter((p) => p.active && p.kind === PlanKind.CUSTOM_DOMAIN);
  if (plans.length === 0) return <Notice kind="info">还没有可以发放的自有域名套餐，请先在“套餐”里新建一个。</Notice>;
  const plan = plans.find((p) => p.id === f.planId);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const expires = endOfDay(f.expires);
    if (!f.userId.trim() || !plan || !f.name.trim() || !expires) return setMissing(true);
    setMissing(false);
    void run(async () => {
      setError(undefined);
      try {
        const res = await write(() =>
          mailAdmin.grantDomain({ mutationId, userId: f.userId.trim().toLowerCase(), planId: plan.id, name: f.name.trim(), expiresAt: timestampFromDate(expires) }),
        );
        onDone(res.domain!.id);
      } catch (err) {
        setError(err);
      }
    });
  };
  return (
    <form className={FORM_CLASS} onSubmit={submit} noValidate>
      <TextField label="用户 ID" hint="OzID 账号的 UUID，可以在“用户”分区查到。" value={f.userId} onChange={(e) => set("userId", e.target.value)} autoComplete="off" spellCheck={false} required />
      <Field label="套餐">
        {(a) => (
          <Select {...a} value={f.planId} onChange={(e) => set("planId", e.target.value)} required>
            <option value="">请选择</option>
            {plans.map((p) => (
              <option key={p.id} value={p.id}>{`${p.name}（最多 ${p.maxMailboxes} 个邮箱，${price(p.priceMinor, p.currency)}）`}</option>
            ))}
          </Select>
        )}
      </Field>
      <TextField label="域名" hint="用户自己的完整域名，例如 example.org。" value={f.name} onChange={(e) => set("name", e.target.value)} autoComplete="off" autoCapitalize="none" spellCheck={false} required />
      <TextField label="到期日" hint="这一天结束时到期，域名和其中的邮箱立即停用。" type="date" value={f.expires} onChange={(e) => set("expires", e.target.value)} required />
      {missing ? <Notice kind="error">请填写全部内容。</Notice> : null}
      {error !== undefined ? <ChangeProblem error={error} /> : null}
      <Button type="submit" disabled={pending}>{pending ? "正在发放…" : "发放"}</Button>
    </form>
  );
}
