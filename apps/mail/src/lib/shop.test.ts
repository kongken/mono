import assert from "node:assert/strict";
import test from "node:test";
import { checkoutTarget, isMoving, money, refundPolicy, shownStage, STAGE_LABEL, whyText } from "./shop.ts";

test("only Stripe's checkout page over HTTPS is a place to pay", () => {
  assert.equal(checkoutTarget("https://checkout.stripe.com/c/pay/cs_test_fake#x"), "https://checkout.stripe.com/c/pay/cs_test_fake#x");
  for (const bad of [
    "", "/c/pay", "http://checkout.stripe.com/x", "https://stripe.com/x", "https://checkout.stripe.com.example.test/x", "https://xcheckout.stripe.com/x",
    "https://checkout.stripe.com:8443/x", "https://user@checkout.stripe.com/x", "https://example.test/https://checkout.stripe.com/", "javascript:alert(1)", "data:text/html,x",
  ])
    assert.equal(checkoutTarget(bad), undefined, bad);
});

test("coming back from the checkout page is confirming, never waiting for a payment", () => {
  assert.equal(shownStage("waiting", false), "waiting");
  assert.equal(shownStage("waiting", true), "confirming");
  for (const s of ["closed", "completed", "refunded"] as const) assert.equal(shownStage(s, true), s);
  assert.equal(new Set(Object.values(STAGE_LABEL)).size, 7);
  assert.deepEqual(["waiting", "confirming", "provisioning", "completed", "closed", "refunding", "refunded"].filter((s) => isMoving(s as never)), ["confirming", "provisioning", "refunding"]);
});

test("amounts come in the smallest unit", () => {
  assert.equal(money(4321n, "USD"), "US$43.21");
  assert.equal(money(5, "USD"), "US$0.05");
});

test("the refund rules are the ones of the kind of purchase", () => {
  assert.match(refundPolicy(false), /开通后 7 天内/);
  assert.match(refundPolicy(true), /新的周期开始之前/);
  assert.match(refundPolicy(true, true), /默认不能退款/);
  assert.equal(whyText("something_new"), "");
});
