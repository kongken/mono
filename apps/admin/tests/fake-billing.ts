/**
 * A fake BFF for the payment screens (UI only): an in-memory `bff.billing.v1.BillingAdminService` with the
 * rules a screen can see: perimeter and Origin, the billing-admin role, CSRF on writes, the 15-minute
 * password check, revisions, the refund policy and its confirmation. It is a fixture; the real rules are
 * tested in internal/billing/integration and internal/e2e (TestChainBilling*). All amounts are made up.
 */
import type { Page, Route } from "@playwright/test";
import { create, toBinary } from "@bufbuild/protobuf";
import { ErrorDetailSchema } from "@kongken/api-client/bff/billing/v1/error_pb";
import type { FakeAccounts } from "@kongken/account/testing";
import { CONSOLE_ORIGIN } from "./fake";

type Body = Record<string, any>;
type Out = { status: number; body: unknown };

const DAY = 864e5;
export const pid = (n: number) => `00000000-0000-4000-8000-0000000007${String(n).padStart(2, "0")}`;
const iso = (offsetDays: number) => new Date(Date.now() + offsetDays * DAY).toISOString();

const fail = (status: number, code: string, reason: string, message = reason): Out => ({
  status,
  body: { code, message, details: [{ type: "bff.billing.v1.ErrorDetail", value: Buffer.from(toBinary(ErrorDetailSchema, create(ErrorDetailSchema, { reason }))).toString("base64") }] },
});

type Refund = { id: string; status: string; reasonCode: string; note: string; lastErrorCode: string; createdAt: string };
type Settlement = { id: string; kind: string; result: string; reason: string; attempts: number; ackedAt?: string; nextRunAt: string };
type Terms = { known: boolean; delivered: boolean; renewal: boolean; refundable: boolean; withinPolicy: boolean; policyEndsAt?: string; mailboxId?: string };
type Pay = {
  id: string; status: string; userId: string; amount: number; attention: string[]; closeReason: string; dispute: string; refunds: Refund[]; settlements: Settlement[];
  terms?: Terms; revision: number; createdAt: string; livemode: boolean;
};

const READS = new Set(["ListPayments", "GetPayment", "ListAuditLogs"]);

export function createFakeBilling(accounts: FakeAccounts) {
  let seq = 60;
  const settled = (n: number): Settlement => ({ id: pid(n + 40), kind: "PAID", result: "delivered", reason: "", attempts: 1, ackedAt: iso(-1), nextRunAt: iso(-1) });
  const terms = (more: Partial<Terms> = {}): Terms => ({ known: true, delivered: true, renewal: false, refundable: true, withinPolicy: true, policyEndsAt: iso(6), mailboxId: "00000000-0000-4000-8000-000000000011", ...more });
  const pay = (n: number, status: string, more: Partial<Pay> = {}): Pay => ({
    id: pid(n), status, userId: "00000000-0000-4000-8000-000000000081", amount: 4321 + n, attention: [], closeReason: "", dispute: "", refunds: [],
    settlements: status === "PAID" ? [settled(n)] : [], terms: terms(), revision: 1, createdAt: iso(-n), livemode: true, ...more,
  });
  const state = {
    payments: [
      pay(1, "PAID"),
      pay(2, "PAID", { terms: terms({ withinPolicy: false, policyEndsAt: iso(-3) }) }),
      pay(3, "PAID", { terms: terms({ refundable: false, withinPolicy: false }) }),
      pay(4, "PAID", { attention: ["delivery_mismatch"], terms: terms({ delivered: false, mailboxId: undefined, policyEndsAt: undefined }), settlements: [{ id: pid(44), kind: "PAID", result: "mismatch", reason: "amount_mismatch", attempts: 3, nextRunAt: iso(0.04) }] }),
      pay(5, "PAID", { attention: ["refund_failed"], refunds: [{ id: pid(50), status: "FAILED", reasonCode: "admin", note: "工单 12", lastErrorCode: "charge_disputed", createdAt: iso(-1) }] }),
      pay(6, "PAID", { attention: ["disputed"], dispute: "needs_response", terms: undefined }),
      pay(7, "CLOSED", { closeReason: "expired", userId: "", terms: terms({ delivered: false }) }),
      pay(8, "OPEN", { livemode: false, terms: terms({ delivered: false }) }),
      pay(9, "REFUNDED", { attention: ["refund_failed"], terms: terms({ delivered: false, policyEndsAt: undefined }), refunds: [{ id: pid(51), status: "FAILED", reasonCode: "admin", note: "工单 13", lastErrorCode: "refund_failed", createdAt: iso(-20) }] }),
    ] as Pay[],
    logs: [{ id: pid(59), actorId: "", actorKind: "system", action: "payment.paid", target: `payment:${pid(1)}`, result: "ok", createdAt: iso(-1) }] as Body[],
    calls: [] as { method: string; body: Body }[],
    absent: false,
    perimeterClosed: false,
    writesWithoutCsrf: [] as string[],
    /** The next write is applied and its answer is lost. */
    loseNextResponse: false,
  };
  const log = (action: string, target: string) =>
    state.logs.unshift({ id: pid(++seq), actorId: accounts.state.current!.id, actorKind: "admin", action, target, result: "ok", createdAt: new Date().toISOString() });
  const out = (p: Pay) => ({
    payment: { id: p.id, product: "mail", reference: p.id.replace("0007", "0008"), amountMinor: String(p.amount), currency: "USD", status: `PAYMENT_STATUS_${p.status}`, expiresAt: iso(0), paidAt: ["PAID", "REFUNDED"].includes(p.status) ? p.createdAt : undefined },
    userId: p.userId, providerSessionId: `cs_fake_${p.id.slice(-2)}`, providerPaymentId: `pi_fake_${p.id.slice(-2)}`, livemode: p.livemode, closeReason: p.closeReason,
    refundedMinor: String(p.status === "REFUNDED" ? p.amount : 0), disputeStatus: p.dispute, attention: p.attention, revision: String(p.revision), createdAt: p.createdAt,
    refunds: p.refunds.map((r) => ({ ...r, amountMinor: String(p.amount), status: `REFUND_STATUS_${r.status}`, updatedAt: r.createdAt })),
    settlements: p.settlements.map((s) => ({ ...s, kind: `SETTLEMENT_KIND_${s.kind}`, createdAt: p.createdAt })),
  });

  function reads(method: string, b: Body): Out {
    if (method === "GetPayment") {
      const p = state.payments.find((x) => x.id === b.paymentId);
      return p ? { status: 200, body: { payment: out(p), terms: p.terms } } : fail(404, "not_found", "not_found");
    }
    if (method === "ListAuditLogs") return { status: 200, body: { logs: state.logs.filter((l) => (!b.target || l.target === b.target) && (!b.action || l.action === b.action)), nextPageToken: "" } };
    const want = String(b.status ?? "").replace("PAYMENT_STATUS_", "");
    let rows = state.payments.filter((p) => (!want || p.status === want) && (!b.needsAttention || p.attention.length > 0));
    if (b.query) rows = rows.filter((p) => [p.id, p.userId, out(p).payment.reference, out(p).providerSessionId, out(p).providerPaymentId].includes(b.query));
    const size = Math.min(b.pageSize || 50, 100);
    const start = Number(b.pageToken || 0);
    return { status: 200, body: { payments: rows.slice(start, start + size).map(out), nextPageToken: start + size < rows.length ? String(start + size) : "" } };
  }

  function writes(method: string, b: Body): Out {
    if (method === "RetrySettlement") {
      const p = state.payments.find((x) => x.settlements.some((s) => s.id === b.settlementId))!;
      const s = p.settlements.find((x) => x.id === b.settlementId)!;
      if (s.ackedAt) return fail(400, "failed_precondition", "already_settled");
      Object.assign(s, { result: "delivered", reason: "", attempts: s.attempts + 1, ackedAt: iso(0) });
      p.attention = [];
      p.terms = terms();
      log("settlement.retry", `settlement:${s.id}`);
      return { status: 200, body: { payment: out(p) } };
    }
    if (Date.now() - accounts.state.authenticatedAt > 15 * 60_000) return fail(400, "failed_precondition", "reauth_required", "enter your password again to continue");
    const p = state.payments.find((x) => x.id === b.paymentId)!;
    if (!p.terms) return fail(503, "unavailable", "terms_unavailable");
    if (!p.terms.refundable) return fail(400, "failed_precondition", "not_latest_purchase");
    if (!p.terms.withinPolicy && !b.confirmOutsidePolicy) return fail(400, "failed_precondition", "outside_policy");
    if (!String(b.note ?? "").trim()) return fail(400, "invalid_argument", "invalid_note");
    if (p.refunds.some((r) => r.status !== "FAILED")) return { status: 200, body: { payment: out(p) } };
    if (String(p.revision) !== String(b.expectedRevision)) return fail(400, "failed_precondition", "revision_conflict");
    p.refunds.unshift({ id: pid(++seq), status: "REQUESTED", reasonCode: "admin", note: b.note, lastErrorCode: "", createdAt: iso(0) });
    p.attention = p.attention.filter((a) => a !== "refund_failed");
    p.revision += 1;
    log("payment.refund", `payment:${p.id}`);
    return { status: 200, body: { payment: out(p) } };
  }

  function decide(method: string, body: Body, headers: Record<string, string>): Out {
    const refused = { status: 403, body: { code: "permission_denied", message: "request rejected" } };
    if (state.perimeterClosed || headers["origin"] !== CONSOLE_ORIGIN) return refused;
    const me = accounts.state.current;
    if (!me) return { status: 401, body: { code: "unauthenticated", message: "sign in required" } };
    if (!me.roles.includes("billing-admin")) return { status: 403, body: { code: "permission_denied", message: "required role missing" } };
    if (READS.has(method)) return reads(method, body);
    if (!headers["x-csrf-token"]) {
      state.writesWithoutCsrf.push(method);
      return refused;
    }
    return writes(method, body);
  }

  async function answer(route: Route) {
    const req = route.request();
    const method = new URL(req.url()).pathname.split("/").pop()!;
    const body = (req.postDataJSON() ?? {}) as Body;
    state.calls.push({ method, body });
    if (state.absent) return route.fulfill({ status: 404, contentType: "text/plain", body: "404 page not found" });
    const res = decide(method, body, req.headers());
    if (state.loseNextResponse && !READS.has(method)) {
      state.loseNextResponse = false;
      return route.abort("failed");
    }
    return route.fulfill({ status: res.status, contentType: "application/json", body: JSON.stringify(res.body) });
  }

  return {
    state,
    install: (page: Page) => page.route("**/api/bff.billing.v1.BillingAdminService/*", answer),
    calls: (...methods: string[]) => state.calls.filter((c) => methods.includes(c.method)),
    /** The worker submits what was requested, and the product takes it back. */
    settle() {
      for (const p of state.payments)
        for (const r of p.refunds)
          if (r.status === "REQUESTED") {
            r.status = "SUCCEEDED";
            const first = p.status !== "REFUNDED";
            Object.assign(p, { status: "REFUNDED", revision: p.revision + 1 });
            if (first) p.settlements.push({ ...settled(++seq - 40), kind: "REFUNDED" });
          }
    },
  };
}
