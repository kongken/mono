import { timestampDate } from "@bufbuild/protobuf/wkt";
import { MailboxStatus } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { Notice } from "@kongken/account/ui";
import { useLoad } from "@kongken/mail-core/load";
import { stateOf } from "@kongken/mail-core/status";
import { MailboxTabs } from "@/components/MailboxTabs";
import { Spinner } from "@/components/Layout";
import { day, Problem, StateBadge, usePolling } from "@/components/mail";
import { Link } from "@/lib/router";
import { mailboxes, purchases } from "@/lib/rpc";
import { renewPath } from "@/lib/routes.ts";
import { expiredHint, expiryNotice, STATE_HINT } from "@/lib/text.ts";
import PasswordCard from "./PasswordCard";
import ForwardingCard from "./settings/ForwardingCard";
import InfoCard from "./settings/InfoCard";
import NameCard from "./settings/NameCard";
import SecurityCard from "./settings/SecurityCard";
import VacationCard from "./settings/VacationCard";

export default function MailboxPage({ id }: { id: string }) {
  const { state, reload, put } = useLoad(async () => (await mailboxes.getMailbox({ mailboxId: id })).mailbox!, [id]);
  usePolling(state.kind === "ready" && state.value.status === MailboxStatus.PROVISIONING, reload);
  // Whether the owner can renew it, which needs a plan that allows it: not on a custom domain, and not
  // where nothing is sold. While that is unknown the page points to the administrator as before.
  const offers = useLoad(() => purchases.listOffers({ mailboxId: id }), [id]);
  const renewable = offers.state.kind === "ready" && offers.state.value.offers.length > 0;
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
  const soon = s === "active" && box.expiresAt ? expiryNotice(timestampDate(box.expiresAt), new Date(), "邮箱", renewable) : undefined;
  const hint = s === "expired" && renewable ? expiredHint(box.deleteAfter ? day(box.deleteAfter) : "") : STATE_HINT[s];
  return (
    <div className="grid gap-5">
      {back}
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="break-all text-xl font-semibold">{box.email}</h1>
        <StateBadge status={box.status} />
        <span className="text-sm text-muted-foreground">有效期到 {day(box.expiresAt)}</span>
        {renewable && (s === "active" || s === "expired") ? (
          <Link to={renewPath(box.id)} className="inline-flex h-8 items-center rounded-md border bg-background px-3 text-sm font-medium outline-none hover:bg-accent focus-visible:ring-[3px] focus-visible:ring-ring/50">续费</Link>
        ) : null}
      </div>
      {s === "active" ? <MailboxTabs id={box.id} current="settings" /> : null}
      {hint ? <Notice kind={s === "failed" ? "error" : "info"}>{hint}</Notice> : null}
      {soon ? <Notice kind={soon.urgent ? "error" : "info"}>{soon.text}</Notice> : null}
      {s === "active" ? (
        <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 md:grid-cols-2">
          <PasswordCard box={box} onChanged={put} />
          <NameCard box={box} onChanged={put} />
          <ForwardingCard mailboxId={box.id} />
          <VacationCard mailboxId={box.id} />
          <SecurityCard mailboxId={box.id} />
          <InfoCard mailboxId={box.id} />
        </div>
      ) : null}
    </div>
  );
}
