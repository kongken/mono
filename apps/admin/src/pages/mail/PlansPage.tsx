import { useState, type FormEvent } from "react";
import { PlanKind, type Plan } from "@kongken/api-client/bff/mail/v1/admin_pb";
import { Field, FORM_CLASS, Notice, TextField, useRunner } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@kongken/ui/dialog";
import { useLoad } from "@kongken/mail-core/load";
import { Spinner } from "@/components/Layout";
import { ChangeProblem, Empty, Table } from "@/components/mail";
import { Badge, Select } from "@/components/metro/ui";
import { Problem } from "@/components/Problem";
import { parsePrice, price } from "@/lib/mail-text.ts";
import { Link } from "@/lib/router";
import { mailPathOf } from "@/lib/routes.ts";
import { mailAdmin, write } from "@/lib/rpc";

const KIND: Record<PlanKind, string> = { [PlanKind.UNSPECIFIED]: "", [PlanKind.MAILBOX]: "单个邮箱", [PlanKind.CUSTOM_DOMAIN]: "自有域名" };

export default function PlansPage() {
  const { state, reload } = useLoad(() => mailAdmin.listPlans({}), []);
  const [editing, setEditing] = useState<Plan | "new">();
  if (state.kind === "loading") return <Spinner />;
  if (state.kind === "failed") return <Problem error={state.error} retry={reload} />;
  const { plans, domains } = state.value;
  return (
    <section aria-label="套餐" className="grid gap-4">
      <div>
        <Button type="button" onClick={() => setEditing("new")}>新建套餐</Button>
      </div>
      <Table label="套餐" head={["名称", "类型", "域名", "价格", "邮箱数", "状态", "销售", ""]}>
        {plans.length === 0 ? <Empty span={8}>还没有套餐。</Empty> : null}
        {plans.map((p) => (
          <tr key={p.id} className="border-b last:border-0">
            <th scope="row" className="px-3 py-2 font-medium">{p.name}</th>
            <td className="whitespace-nowrap px-3 py-2">{KIND[p.kind]}</td>
            <td className="px-3 py-2">{p.domain}</td>
            <td className="whitespace-nowrap px-3 py-2">{price(p.priceMinor, p.currency)}</td>
            <td className="px-3 py-2">{p.maxMailboxes}</td>
            <td className="whitespace-nowrap px-3 py-2"><Badge tone={p.active ? "ok" : "muted"}>{p.active ? "可发放" : "已停用"}</Badge></td>
            <td className="whitespace-nowrap px-3 py-2">{[p.purchasable && "可购买", p.renewable && "可续费"].filter(Boolean).join("、") || "不销售"}</td>
            <td className="px-3 py-2 text-right">
              <Button type="button" size="sm" variant="ghost" aria-label={`修改 ${p.name}`} onClick={() => setEditing(p)}>修改</Button>
            </td>
          </tr>
        ))}
      </Table>
      <Dialog open={editing !== undefined} onOpenChange={(o) => !o && setEditing(undefined)}>
        <DialogContent>
          {editing ? (
            <PlanForm
              plan={editing === "new" ? undefined : editing}
              domains={domains}
              onDone={() => {
                setEditing(undefined);
                reload();
              }}
            />
          ) : null}
        </DialogContent>
      </Dialog>
    </section>
  );
}

function PlanForm({ plan, domains, onDone }: { plan?: Plan; domains: string[]; onDone: () => void }) {
  const [mutationId] = useState(() => crypto.randomUUID());
  const [f, setF] = useState({
    kind: plan?.kind ?? PlanKind.MAILBOX, name: plan?.name ?? "", domain: plan?.domain ?? domains[0] ?? "", currency: plan?.currency ?? "CNY",
    amount: plan ? price(plan.priceMinor, plan.currency).split(" ")[0]! : "0", max: String(plan?.maxMailboxes ?? 5), active: plan?.active ?? true,
    purchasable: plan?.purchasable ?? false, renewable: plan?.renewable ?? false,
  });
  const [problem, setProblem] = useState("");
  const [error, setError] = useState<unknown>();
  const { pending, run } = useRunner();
  const custom = f.kind === PlanKind.CUSTOM_DOMAIN;
  if (!plan && domains.length === 0)
    return (
      <>
        <DialogHeader>
          <DialogTitle>新建套餐</DialogTitle>
          <DialogDescription>套餐要选一个可以新增的托管域名，现在一个也没有。</DialogDescription>
        </DialogHeader>
        <Link to={mailPathOf("hosts")} className="text-sm text-primary underline-offset-4 hover:underline">去“托管域名”添加</Link>
      </>
    );
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const currency = f.currency.trim().toUpperCase();
    const priceMinor = parsePrice(f.amount, currency);
    if (priceMinor === undefined) return setProblem("价格不是有效的金额。");
    setProblem("");
    const fields = { name: f.name, priceMinor, currency, maxMailboxes: custom ? Number(f.max) || 0 : 1 };
    void run(async () => {
      setError(undefined);
      try {
        await write<unknown>(() =>
          plan
            ? mailAdmin.updatePlan({ planId: plan.id, expectedRevision: plan.revision, active: f.active, purchasable: f.purchasable, renewable: f.renewable, ...fields })
            : mailAdmin.createPlan({ mutationId, kind: f.kind, domain: f.domain, ...fields }),
        );
        onDone();
      } catch (err) {
        setError(err);
      }
    });
  };
  return (
    <>
      <DialogHeader>
        <DialogTitle>{plan ? "修改套餐" : "新建套餐"}</DialogTitle>
        <DialogDescription>{plan ? "类型和域名不能修改。已有订单保留发放时的价格。" : "价格是一年的价格。新套餐不销售，保存后可以在“修改”里打开购买和续费。"}</DialogDescription>
      </DialogHeader>
      <form className={FORM_CLASS} onSubmit={submit}>
        {plan ? null : (
          <>
            <Field label="类型">
              {(a) => (
                <Select {...a} value={f.kind} onChange={(e) => setF({ ...f, kind: Number(e.target.value) as PlanKind })}>
                  <option value={PlanKind.MAILBOX}>{KIND[PlanKind.MAILBOX]}</option>
                  <option value={PlanKind.CUSTOM_DOMAIN}>{KIND[PlanKind.CUSTOM_DOMAIN]}</option>
                </Select>
              )}
            </Field>
            <Field label="域名" hint={custom ? "用户的域名会加到这个域名所在的 Workspace。" : "邮箱开在这个域名下。"}>
              {(a) => (
                <Select {...a} value={f.domain} onChange={(e) => setF({ ...f, domain: e.target.value })}>
                  {domains.map((d) => (
                    <option key={d} value={d}>{d}</option>
                  ))}
                </Select>
              )}
            </Field>
          </>
        )}
        <TextField label="名称" value={f.name} maxLength={40} onChange={(e) => setF({ ...f, name: e.target.value })} required />
        <div className="grid grid-cols-2 gap-3">
          <TextField label="价格" inputMode="decimal" value={f.amount} onChange={(e) => setF({ ...f, amount: e.target.value })} required />
          <TextField label="币种" value={f.currency} maxLength={3} autoCapitalize="characters" spellCheck={false} onChange={(e) => setF({ ...f, currency: e.target.value })} required />
        </div>
        {custom ? <TextField label="最多邮箱数" type="number" min={1} max={1000} value={f.max} onChange={(e) => setF({ ...f, max: e.target.value })} required /> : null}
        {plan ? (
          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" checked={f.active} onChange={(e) => setF({ ...f, active: e.target.checked })} className="size-4 accent-primary" />
            可以发放（取消后不影响已有的邮箱）
          </label>
        ) : null}
        {plan && !custom ? (
          <fieldset className="grid gap-2 text-sm">
            <legend className="mb-1 font-medium">销售</legend>
            <label className="flex items-center gap-2">
              <input type="checkbox" checked={f.purchasable} onChange={(e) => setF({ ...f, purchasable: e.target.checked })} className="size-4 accent-primary" />
              用户可以购买新邮箱
            </label>
            <label className="flex items-center gap-2">
              <input type="checkbox" checked={f.renewable} onChange={(e) => setF({ ...f, renewable: e.target.checked })} className="size-4 accent-primary" />
              用户可以续费
            </label>
            <p className="text-xs text-muted-foreground">只有以 USD 定价、价格大于零的单邮箱套餐可以销售。停止发放后不能购买，续费不受影响。关闭开关不影响已经打开的付款页。</p>
          </fieldset>
        ) : null}
        {problem ? <Notice kind="error">{problem}</Notice> : null}
        {error !== undefined ? <ChangeProblem error={error} /> : null}
        <Button type="submit" disabled={pending}>{pending ? "正在保存…" : "保存"}</Button>
      </form>
    </>
  );
}
