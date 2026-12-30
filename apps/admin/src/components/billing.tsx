import { ConnectError } from "@connectrpc/connect";
import { ErrorDetailSchema } from "@kongken/api-client/bff/billing/v1/error_pb";
import type { AdminPayment } from "@kongken/api-client/bff/billing/v1/admin_pb";
import { classifyAccountError } from "@kongken/account/errors";
import { Notice } from "@kongken/account/ui";
import { Badge } from "@/components/metro/ui";
import { attentionLabel, billingReasonText, PAY_LABEL, payStateOf } from "@/lib/billing-text.ts";
import { isSessionLevel } from "@/lib/metro-errors";
import { Problem } from "./Problem";

export const billingReasonOf = (e: unknown): string => ConnectError.from(e).findDetails(ErrorDetailSchema)[0]?.reason ?? "";

/** What a refused change of a payment says. Refusals about who is asking have the console's own screen. */
export function BillingProblem({ error }: { error: unknown }) {
  if (isSessionLevel(error)) return <Problem error={error} />;
  return <Notice kind="error">{billingReasonText(billingReasonOf(error)) || classifyAccountError(error).message}</Notice>;
}

export function PaymentBadges({ payment: p }: { payment: AdminPayment }) {
  const state = payStateOf(p.payment!.status);
  return (
    <span className="inline-flex flex-wrap gap-1 whitespace-nowrap">
      <Badge tone={state === "paid" ? "ok" : "muted"}>{PAY_LABEL[state]}</Badge>
      {p.attention.map((a) => (
        <Badge key={a} tone="bad">{attentionLabel(a)}</Badge>
      ))}
      {p.livemode ? null : <Badge>测试</Badge>}
    </span>
  );
}
