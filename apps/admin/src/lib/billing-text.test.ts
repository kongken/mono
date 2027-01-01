import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { attentionText, billingReasonText, closeText, payStateOf, PAY_STATES, payStatusOf, refundEffect, refundOffer, refundReasonText, refundStateOf, resultText, settlementKind } from "./billing-text.ts";
import { BILLING_SECTIONS, matchRoute, returnPathOf, roleOf, RETURN_PATHS_DOC } from "./routes.ts";
import { BILLING_SECTION, sectionsFor } from "./sections.ts";

const ID = "00000000-0000-4000-8000-000000000001";
// Read as text: node cannot strip the enums of the generated client. The image build has packages/, not proto/.
const contract = readFileSync(new URL("../../../../packages/api-client/src/bff/billing/v1/admin_pb.ts", import.meta.url), "utf8");

test("payments are /billing, one page per section and one per payment", () => {
  assert.deepEqual(matchRoute("/billing"), { name: "billing", section: "payments" });
  for (const s of BILLING_SECTIONS) {
    assert.deepEqual(matchRoute(`/billing/${s}`), { name: "billing", section: s });
    assert.equal(roleOf(matchRoute(`/billing/${s}`)), "billing-admin");
    assert.equal(returnPathOf(`/billing/${s}`), `/billing/${s}`);
  }
  assert.deepEqual(matchRoute(`/billing/payments/${ID}`), { name: "payment", id: ID });
  assert.equal(roleOf(matchRoute(`/billing/payments/${ID}`)), "billing-admin");
  assert.equal(returnPathOf(`/billing/payments/${ID}`), `/billing/payments/${ID}`);
  for (const p of ["/billing/nope", "/billing/payments/cs_1", `/billing/audit/${ID}`]) assert.deepEqual(matchRoute(p), { name: "not-found" });
  assert.match(RETURN_PATHS_DOC, /"\/billing\/\*"/);
});

test("only billing-admin gets the section, and only while the service is deployed", () => {
  assert.deepEqual(sectionsFor(["billing-admin"]), [BILLING_SECTION]);
  assert.deepEqual(sectionsFor(["billing-admin"], true, true, false), []);
  assert.ok(!sectionsFor(["ozid-admin", "metro-admin", "mail-admin"]).includes(BILLING_SECTION));
});

test("the states are the numbers of the contract", () => {
  const values = (name: string) => {
    const body = contract.split(`export enum ${name} {`)[1]!.split("\n}")[0]!;
    return [...body.matchAll(/^  ([A-Z]+) = (\d+),/gm)].map((m) => [m[1]!.toLowerCase(), Number(m[2])] as const).filter(([k]) => k !== "unspecified");
  };
  assert.equal(values("PaymentStatus").length, 5);
  assert.equal(values("RefundStatus").length, 4);
  for (const [k, n] of values("PaymentStatus")) {
    assert.equal(payStateOf(n), k);
    assert.equal(payStatusOf(k), n);
  }
  for (const [k, n] of values("RefundStatus")) assert.equal(refundStateOf(n), k);
  assert.deepEqual([1, 2, 3].map(settlementKind), ["付款", "关闭", "退款"]);
  assert.equal(PAY_STATES.length, values("PaymentStatus").length);
  assert.equal(payStatusOf(""), 0);
  assert.equal(payStateOf(42), "unknown");
});

test("a refund is offered for what is paid, not refunded yet, and the latest of its order", () => {
  const terms = { known: true, delivered: true, renewal: false, refundable: true, withinPolicy: true };
  assert.deepEqual(refundOffer({ state: "paid", refunds: [], terms }), { ok: true, confirm: false });
  assert.deepEqual(refundOffer({ state: "paid", refunds: ["failed"], terms }), { ok: true, confirm: false });
  assert.deepEqual(refundOffer({ state: "paid", refunds: [], terms: { ...terms, withinPolicy: false } }), { ok: true, confirm: true });
  // Accepted by Stripe, sent back by the bank: the money still has to go out.
  assert.deepEqual(refundOffer({ state: "refunded", refunds: ["failed"], terms }), { ok: true, confirm: false });
  for (const state of ["created", "open", "closed", "refunded", "unknown"] as const) assert.equal(refundOffer({ state, refunds: [], terms }).ok, false);
  for (const r of ["requested", "submitted", "succeeded", "unknown"] as const) assert.equal(refundOffer({ state: "paid", refunds: ["failed", r], terms }).ok, false);
  assert.equal(refundOffer({ state: "paid", refunds: [], terms: undefined }).ok, false);
  assert.equal(refundOffer({ state: "paid", refunds: [], terms: { ...terms, refundable: false } }).ok, false);
});

test("what a refund takes back depends on what was delivered", () => {
  const terms = { known: true, delivered: true, renewal: false, refundable: true, withinPolicy: true };
  assert.match(refundEffect(terms, "paid"), /保留 30 天/);
  assert.match(refundEffect({ ...terms, renewal: true }, "paid"), /收回这次续费/);
  assert.match(refundEffect({ ...terms, delivered: false }, "paid"), /不会再开通/);
  assert.match(refundEffect({ ...terms, known: false }, "paid"), /只退钱/);
  assert.match(refundEffect({ ...terms, delivered: false }, "refunded"), /只重新退钱/);
});

test("codes have words; unknown ones are shown as they are, not invented", () => {
  assert.match(attentionText("disputed"), /不会自动停用/);
  assert.match(attentionText("something_new"), /something_new/);
  assert.equal(closeText("something_new"), "something_new");
  assert.equal(resultText("something_new"), "something_new");
  assert.match(refundReasonText("address_taken"), /地址已被占用/);
  for (const reason of ["hosted_domain_disabled", "domain_not_configured"]) assert.match(refundReasonText(reason), /^自动退款：域名已/);
  assert.equal(billingReasonText("something_new"), "");
});
