import assert from "node:assert/strict";
import test from "node:test";
import { boxActions, codeText, domainActions, endOfDay, hostBlockers, parseLimit, parsePrice, price, reasonText, settingChangeText } from "./mail-text.ts";
import { MAIL_SECTIONS, matchRoute, returnPathOf, roleOf, RETURN_PATHS_DOC } from "./routes.ts";
import { MAIL_SECTION, sectionsFor } from "./sections.ts";

const ID = "00000000-0000-4000-8000-000000000001";

test("the mail administration is /mail, one page per section and one per mailbox", () => {
  assert.deepEqual(matchRoute("/mail"), { name: "mail", section: "mailboxes" });
  for (const s of MAIL_SECTIONS) {
    assert.deepEqual(matchRoute(`/mail/${s}`), { name: "mail", section: s });
    assert.equal(roleOf(matchRoute(`/mail/${s}`)), "mail-admin");
    assert.equal(returnPathOf(`/mail/${s}`), `/mail/${s}`);
  }
  assert.deepEqual(matchRoute(`/mail/mailboxes/${ID}`), { name: "mailbox", id: ID });
  assert.equal(roleOf(matchRoute(`/mail/mailboxes/${ID}`)), "mail-admin");
  assert.equal(returnPathOf(`/mail/mailboxes/${ID}`), `/mail/mailboxes/${ID}`);
  for (const p of ["/mail/nope", "/mail/mailboxes/a@mail.example.test", "/mail/plans/x"]) assert.deepEqual(matchRoute(p), { name: "not-found" });
  assert.match(RETURN_PATHS_DOC, /"\/mail\/\*"/);
});

test("only mail-admin gets the section, and only while the service is deployed", () => {
  assert.ok(sectionsFor(["mail-admin"]).includes(MAIL_SECTION));
  assert.ok(!sectionsFor(["mail-admin"], true, false).includes(MAIL_SECTION));
  assert.ok(!sectionsFor(["ozid-admin", "metro-admin"]).includes(MAIL_SECTION));
});

test("a mailbox offers what its state allows", () => {
  const of = (status: Parameters<typeof boxActions>[0]["status"], deletable = false, orderCancelled = false) => boxActions({ status, deletable, orderCancelled });
  assert.deepEqual(of("provisioning"), ["extend"]);
  assert.deepEqual(of("failed"), ["retry", "extend", "cancel"]);
  assert.deepEqual(of("active"), ["suspend", "extend", "cancel"]);
  assert.deepEqual(of("suspended", true), ["resume", "extend", "cancel", "delete"]);
  // Stopped with its domain: the server would refuse to resume it on its own.
  assert.deepEqual(boxActions({ status: "suspended", deletable: false, orderCancelled: false, withDomain: true }), ["extend", "cancel"]);
  assert.deepEqual(of("expired"), ["extend", "cancel"]);
  assert.deepEqual(of("cancelled", false, true), []);
  assert.deepEqual(of("cancelled", true, true), ["delete"]);
  assert.deepEqual(of("deleted", false, true), []);
});

test("a domain offers what its state allows", () => {
  const of = (status: Parameters<typeof domainActions>[0]["status"], deletable = false, orderCancelled = false) => domainActions({ status, deletable, orderCancelled });
  assert.deepEqual(of("pending_dns"), ["extend", "cancel"]);
  assert.deepEqual(of("active"), ["suspend", "extend", "cancel"]);
  assert.deepEqual(of("cancelled", true, true), ["delete"]);
  assert.deepEqual(matchRoute(`/mail/domains/${ID}`), { name: "mail-domain", id: ID });
  assert.equal(roleOf(matchRoute(`/mail/domains/${ID}`)), "mail-admin");
  assert.equal(returnPathOf(`/mail/domains/${ID}`), `/mail/domains/${ID}`);
});

test("amounts are whole minor units", () => {
  assert.equal(price(1200n, "CNY"), "12.00 CNY");
  assert.equal(price(5n, "USD"), "0.05 USD");
  assert.equal(price(300n, "JPY"), "300 JPY");
  assert.equal(parsePrice("12.5", "CNY"), 1250n);
  assert.equal(parsePrice("0", "CNY"), 0n);
  assert.equal(parsePrice("300", "JPY"), 300n);
  for (const bad of ["", "-1", "1.234", "1e3", "abc", "1,200"]) assert.equal(parsePrice(bad, "CNY"), undefined, bad);
  assert.equal(parsePrice("1.5", "JPY"), undefined);
});

test("reasons and codes have words; unknown ones are not invented", () => {
  assert.match(reasonText("domain_full"), /上限/);
  assert.equal(reasonText("something_new"), "");
  assert.equal(codeText(""), "");
  assert.match(codeText("something_new"), /something_new/);
});

test("an account limit is a whole number the server takes", () => {
  assert.equal(parseLimit(" 50 "), 50);
  assert.equal(parseLimit("1000000"), 1_000_000);
  for (const bad of ["", "0", "-1", "1.5", "1e3", "1000001", "99999999", "五"]) assert.equal(parseLimit(bad), undefined, bad);
});

test("a hosted domain is removable only when nothing depends on it, and everything that does is named", () => {
  const free = { used: 0, reserved: 0, activePlans: 0, activeOrders: 0, customDomains: 0 };
  assert.deepEqual(hostBlockers(free), []);
  assert.equal(hostBlockers({ used: 3, reserved: 1, activePlans: 2, activeOrders: 4, customDomains: 5 }).length, 5);
  // A reservation counts as used, but it is not a mailbox.
  const held = hostBlockers({ ...free, used: 1, reserved: 1 });
  assert.equal(held.length, 1);
  assert.match(held[0]!, /^1 个等待付款的购买/);
});

test("an audited setting says what it was and what it is", () => {
  assert.equal(settingChangeText({ field: "max_accounts", before: "3", after: "5" }), "账号上限：3 → 5");
  assert.equal(settingChangeText({ field: "status", before: "enabled", after: "disabled" }), "状态：已启用 → 已停用");
  assert.equal(settingChangeText({ field: "admin_subject", before: "", after: "w***@mail.example.test" }), "委派管理员：无 → w***@mail.example.test");
});

test("an order ends at the end of the chosen day", () => {
  assert.equal(endOfDay("2027-01-31")?.getHours(), 23);
  assert.equal(endOfDay(""), undefined);
});
