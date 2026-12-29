import { timestampDate } from "@bufbuild/protobuf/wkt";
import { MailboxStatus } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { Notice } from "@kongken/account/ui";
import { MailboxTabs } from "@/components/MailboxTabs";
import { Spinner } from "@/components/Layout";
import { day, Problem, StateBadge, stateOf, useLoad, usePolling } from "@/components/mail";
import { Link } from "@/lib/router";
import { mailboxes } from "@/lib/rpc";
import { expiryNotice, STATE_HINT } from "@/lib/text.ts";
import PasswordCard from "./PasswordCard";

export default function MailboxPage({ id }: { id: string }) {
  const { state, reload, put } = useLoad(async () => (await mailboxes.getMailbox({ mailboxId: id })).mailbox!, [id]);
  usePolling(state.kind === "ready" && state.value.status === MailboxStatus.PROVISIONING, reload);
  const back = <Link to="/" className="justify-self-start text-sm text-primary underline-offset-4 hover:underline">返回我的邮箱</Link>;
  if (state.kind === "loading") return <Spinner />;
  if (state.kind === "failed")
    return (
      <div className="grid gap-4">
        {back}
        <Problem error={state.error} retry={reload} />
      </div>
    );
  const box = state.value;
  const s = stateOf(box.status);
  const soon = s === "active" && box.expiresAt ? expiryNotice(timestampDate(box.expiresAt), new Date()) : undefined;
  return (
    <div className="grid gap-5">
      {back}
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="break-all text-xl font-semibold">{box.email}</h1>
        <StateBadge status={box.status} />
        <span className="text-sm text-muted-foreground">有效期到 {day(box.expiresAt)}</span>
      </div>
      {s === "active" ? <MailboxTabs id={box.id} current="settings" /> : null}
      {STATE_HINT[s] ? <Notice kind={s === "failed" ? "error" : "info"}>{STATE_HINT[s]}</Notice> : null}
      {soon ? <Notice kind={soon.urgent ? "error" : "info"}>{soon.text}</Notice> : null}
      {s === "active" ? <PasswordCard box={box} onChanged={put} /> : null}
    </div>
  );
}
