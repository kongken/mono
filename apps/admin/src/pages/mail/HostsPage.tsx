import { useRef, useState, type FormEvent } from "react";
import { HostedDomainStatus, type HostedDomain } from "@kongken/api-client/bff/mail/v1/admin_pb";
import { FORM_CLASS, Notice, TextField, useFocusFirstInvalid, useRunner } from "@kongken/account/ui";
import { Button } from "@kongken/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@kongken/ui/dialog";
import { useLoad } from "@kongken/mail-core/load";
import { Spinner } from "@/components/Layout";
import { ChangeProblem, Empty, Table } from "@/components/mail";
import { Confirm } from "@/components/mail-actions";
import { Badge } from "@/components/metro/ui";
import { Problem } from "@/components/Problem";
import { hostBlockers, MAX_ACCOUNTS, parseLimit, REMOVE_HOST_TEXT } from "@/lib/mail-text.ts";
import { mailAdmin, write } from "@/lib/rpc";

type Editing = { kind: "add" } | { kind: "change"; host: HostedDomain } | { kind: "remove"; domain: string };

const isEnabled = (d: HostedDomain) => d.status === HostedDomainStatus.ENABLED;

/** The mail domains the operator offers: where they are in Workspace, how full they are, and whether they take anything new. */
export default function HostsPage() {
  const { state, reload } = useLoad(() => mailAdmin.listHostedDomains({}), []);
  const [editing, setEditing] = useState<Editing>();
  if (state.kind === "loading") return <Spinner />;
  if (state.kind === "failed") return <Problem error={state.error} retry={reload} />;
  const { domains } = state.value;
  // An answer can arrive after its dialog was left and another one opened: it closes only its own.
  const close = (changed: boolean) => {
    setEditing((cur) => (cur === editing ? undefined : cur));
    if (changed) reload();
  };
  return (
    <section aria-label="托管域名" className="grid gap-4">
      <p className="text-sm text-muted-foreground">
        平台提供的邮箱域名，改动立即生效。开通中、停用、到期和已取消但未删除的邮箱都占用名额，只有删除完成才会释放；等待付款的购买也占名额，付款页关闭后释放。用户自己的域名在“自有域名”里。
      </p>
      <div>
        <Button type="button" onClick={() => setEditing({ kind: "add" })}>添加域名</Button>
      </div>
      <Table label="托管域名" head={["域名", "状态", "已用", "其中等待付款", "上限", "剩余", "委派管理员", ""]}>
        {domains.length === 0 ? <Empty span={8}>还没有托管域名。添加之后才能新建套餐和发放邮箱。</Empty> : null}
        {domains.map((d) => (
          <tr key={d.domain} className="border-b last:border-0">
            <th scope="row" className="px-3 py-2 font-medium">{d.domain}</th>
            <td className="whitespace-nowrap px-3 py-2"><Badge tone={isEnabled(d) ? "ok" : "muted"}>{isEnabled(d) ? "已启用" : "已停用"}</Badge></td>
            <td className="px-3 py-2">{d.used}</td>
            <td className="px-3 py-2">{d.reserved}</td>
            <td className="px-3 py-2">{d.maxAccounts}</td>
            <td className="px-3 py-2">{Math.max(0, d.maxAccounts - d.used)}</td>
            <td className="px-3 py-2 text-xs">{d.adminSubject}</td>
            <td className="whitespace-nowrap px-3 py-2 text-right">
              <Button type="button" size="sm" variant="ghost" aria-label={`修改 ${d.domain}`} onClick={() => setEditing({ kind: "change", host: d })}>修改</Button>
              <Button type="button" size="sm" variant="ghost" aria-label={`移除 ${d.domain}`} onClick={() => setEditing({ kind: "remove", domain: d.domain })}>移除</Button>
            </td>
          </tr>
        ))}
      </Table>
      <Dialog open={editing !== undefined} onOpenChange={(open) => !open && close(true)}>
        <DialogContent>
          {editing?.kind === "remove" ? <Remove domain={editing.domain} onClose={close} /> : editing ? <HostForm host={editing.kind === "change" ? editing.host : undefined} onDone={() => close(true)} /> : null}
        </DialogContent>
      </Dialog>
    </section>
  );
}

function HostForm({ host, onDone }: { host?: HostedDomain; onDone: () => void }) {
  // One form is one addition: pressing the button again after a lost answer repeats it, never doubles it.
  const [mutationId, setMutationId] = useState(() => crypto.randomUUID());
  const [f, setF] = useState({ domain: host?.domain ?? "", admin: host?.adminSubject ?? "", max: host ? String(host.maxAccounts) : "", enabled: host ? isEnabled(host) : true });
  const [badLimit, setBadLimit] = useState(false);
  // Counts the refused attempts, so the field is focused and its problem read out each time.
  const [refusals, setRefusals] = useState(0);
  const form = useRef<HTMLFormElement>(null);
  useFocusFirstInvalid(form, refusals);
  const [error, setError] = useState<unknown>();
  const { pending, run } = useRunner();
  const set = (change: Partial<typeof f>) => {
    setF((cur) => ({ ...cur, ...change }));
    setMutationId(crypto.randomUUID());
  };
  const limit = parseLimit(f.max);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (limit === undefined) {
      setBadLimit(true);
      setRefusals((n) => n + 1);
      return;
    }
    void run(async () => {
      setError(undefined);
      try {
        await write<unknown>(() =>
          host
            ? mailAdmin.updateHostedDomain({ domain: host.domain, expectedRevision: host.revision, adminSubject: f.admin.trim(), maxAccounts: limit, enabled: f.enabled })
            : mailAdmin.createHostedDomain({ mutationId, domain: f.domain.trim(), adminSubject: f.admin.trim(), maxAccounts: limit }),
        );
        onDone();
      } catch (err) {
        setError(err);
      }
    });
  };
  const text = { autoComplete: "off", autoCapitalize: "none", autoCorrect: "off", spellCheck: false, required: true } as const;
  return (
    <>
      <DialogHeader>
        <DialogTitle>{host ? `修改 ${host.domain}` : "添加托管域名"}</DialogTitle>
        <DialogDescription>
          {host
            ? "停用或调低上限只影响新增，已有的邮箱、续费和已占名额的购买不受影响。"
            : "域名要先在 Google Workspace 里添加并通过验证。保存时会向 Google 核对域名的归属和读取账号的权限，不会修改 Workspace。能不能新建账号这时还不知道，开放购买之前请先发放一个邮箱确认。"}
        </DialogDescription>
      </DialogHeader>
      <form ref={form} className={FORM_CLASS} onSubmit={submit}>
        {host ? null : <TextField label="域名" hint="完整的邮箱域名，即地址里 @ 后面的部分。" value={f.domain} onChange={(e) => set({ domain: e.target.value })} {...text} />}
        <TextField
          label="委派管理员"
          hint="这个域名所在 Workspace 的管理员地址，要有管理用户的权限。服务以这个身份管理邮箱账号。"
          type="email"
          value={f.admin}
          onChange={(e) => set({ admin: e.target.value })}
          {...text}
        />
        <TextField
          label="账号上限"
          hint={host ? `现在已用 ${host.used} 个。` : "这个域名最多可以有多少个邮箱账号。"}
          error={badLimit ? `请填写 1 到 ${MAX_ACCOUNTS} 之间的整数。` : undefined}
          inputMode="numeric"
          value={f.max}
          onChange={(e) => {
            setBadLimit(false);
            set({ max: e.target.value });
          }}
          {...text}
        />
        {host ? (
          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" checked={f.enabled} onChange={(e) => set({ enabled: e.target.checked })} className="size-4 accent-primary" />
            可以新增（发放、购买、新建套餐和发放自有域名）
          </label>
        ) : null}
        {host && limit !== undefined && limit < host.used ? <Notice kind="info">上限低于已用数量，已有的邮箱照常使用，已用降到上限以下之前不能新增。</Notice> : null}
        {error !== undefined ? <ChangeProblem error={error} /> : null}
        <Button type="submit" disabled={pending}>{pending ? "正在保存…" : host ? "保存" : "核对并添加"}</Button>
      </form>
    </>
  );
}

/** Looks at the domain again when it is opened: reservations end and deletions finish while the list is on the screen. */
function Remove({ domain, onClose }: { domain: string; onClose: (changed: boolean) => void }) {
  const { state, reload } = useLoad(() => mailAdmin.listHostedDomains({}), [domain]);
  const host = state.kind === "ready" ? state.value.domains.find((d) => d.domain === domain) : undefined;
  if (!host)
    return (
      <>
        <DialogHeader>
          <DialogTitle>移除托管域名</DialogTitle>
          <DialogDescription>{state.kind === "ready" ? `${domain} 已经不在托管域名里了。` : `正在查看 ${domain} 还有没有关联的内容。`}</DialogDescription>
        </DialogHeader>
        {state.kind === "loading" ? <Spinner /> : state.kind === "failed" ? <Problem error={state.error} retry={reload} /> : null}
      </>
    );
  const blockers = hostBlockers(host);
  if (blockers.length === 0)
    return (
      <Confirm
        name={host.domain}
        nameLabel="域名"
        text={REMOVE_HOST_TEXT}
        typed={false}
        call={() => mailAdmin.removeHostedDomain({ domain: host.domain, expectedRevision: host.revision })}
        onClose={onClose}
      />
    );
  return (
    <>
      <DialogHeader>
        <DialogTitle>还不能移除</DialogTitle>
        <DialogDescription>{`${host.domain} 还有关联的内容。如果只是不想再新增，可以在“修改”里停用它。`}</DialogDescription>
      </DialogHeader>
      <ul className="list-disc space-y-1 pl-5 text-sm">
        {blockers.map((b) => (
          <li key={b}>{b}</li>
        ))}
      </ul>
      <div className="flex justify-end">
        <Button type="button" variant="outline" onClick={() => onClose(true)}>返回</Button>
      </div>
    </>
  );
}
