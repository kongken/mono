import assert from "node:assert/strict";
import test from "node:test";
import { framePolicy, FRAME_SANDBOX, hasRemoteImages } from "./frame.ts";
import { matchRoute, returnPathOf } from "./routes.ts";
import { dayEnd, dayStart, expiryNotice, fileSize, inputDay, labelText, mailDate, passwordProblem, reasonText } from "./text.ts";

const ID = "00000000-0000-4000-8000-000000000001";
const at = (s: string) => new Date(s);

test("pages are named by mailbox ID, never by address", () => {
  assert.deepEqual(matchRoute("/"), { name: "home" });
  assert.deepEqual(matchRoute(`/mailboxes/${ID}/`), { name: "mailbox", id: ID });
  for (const p of ["/mailboxes", "/mailboxes/me@mail.example.test", "/nope", `/mailboxes/${ID.toUpperCase()}x`]) assert.deepEqual(matchRoute(p), { name: "not-found" }, p);
  assert.equal(returnPathOf(`/mailboxes/${ID}`), `/mailboxes/${ID}`);
  assert.equal(returnPathOf("/nope"), "/");
  assert.deepEqual(matchRoute("/domains"), { name: "domains" });
  assert.deepEqual(matchRoute(`/domains/${ID}`), { name: "domain", id: ID });
  assert.equal(returnPathOf("/domains"), "/domains");
  assert.equal(returnPathOf(`/domains/${ID}`), `/domains/${ID}`);
  assert.deepEqual(matchRoute("/domains/own.example.test"), { name: "not-found" });
  assert.deepEqual(matchRoute(`/mailboxes/${ID}/mail`), { name: "mail", id: ID, thread: "" });
  assert.deepEqual(matchRoute(`/mailboxes/${ID}/mail/18f0a`), { name: "mail", id: ID, thread: "18f0a" });
  assert.deepEqual(matchRoute(`/mailboxes/${ID}/mail/a.b`), { name: "not-found" });
  assert.equal(returnPathOf(`/mailboxes/${ID}/mail/18f0a`), `/mailboxes/${ID}/mail/18f0a`);
});

test("the password rules are the ones Workspace has", () => {
  assert.deepEqual(passwordProblem("long enough", "long enough"), { password: "", repeat: "" });
  for (const bad of ["short", "x".repeat(101), "密码密码密码密码", "tab\tinside"]) assert.notEqual(passwordProblem(bad, bad).password, "", bad);
  assert.notEqual(passwordProblem("long enough", "long enougH").repeat, "");
});

test("the end is announced seven days and one day ahead", () => {
  const end = at("2027-01-31T00:00:00Z");
  assert.equal(expiryNotice(end, at("2027-01-23T23:59:59Z")), undefined);
  assert.deepEqual(expiryNotice(end, at("2027-01-24T00:00:00Z"))?.urgent, false);
  assert.match(expiryNotice(end, at("2027-01-28T12:00:00Z"))!.text, /3 天/);
  assert.equal(expiryNotice(end, at("2027-01-30T00:00:00Z"))?.urgent, true);
  assert.equal(expiryNotice(end, end), undefined);
});

test("an unknown reason is not invented", () => {
  assert.equal(reasonText("something_new"), "");
  assert.match(reasonText("provider_unauthorized"), /授权/);
});

test("the frame of a mail never gets scripts or this page's origin, and images only on request", () => {
  for (const bad of ["allow-scripts", "allow-same-origin", "allow-forms", "allow-top-navigation"]) assert.ok(!FRAME_SANDBOX.includes(bad), bad);
  assert.ok(!framePolicy(false).includes("https:"));
  assert.match(framePolicy(true), /img-src data: https:;/);
  for (const p of [framePolicy(false), framePolicy(true)]) assert.ok(p.startsWith("default-src 'none'") && !p.includes("script-src"));
});

test("remote images are noticed wherever they hide", () => {
  for (const html of ['<img src="https://a.example/x">', "<img src=//a.example/x>", '<td background="http://a.example/x">', '<p style="background:url(https://a.example/x)">', '<img srcset="https://a.example/x 2x">']) assert.ok(hasRemoteImages(html), html);
  for (const html of ["<p>https://a.example</p>", '<img src="data:image/gif;base64,AA">', '<a href="https://a.example">x</a>']) assert.ok(!hasRemoteImages(html), html);
});

test("labels, sizes and dates", () => {
  assert.equal(labelText({ id: "INBOX", name: "INBOX", system: true }), "收件箱");
  assert.equal(labelText({ id: "Label_1", name: "INBOX", system: false }), "INBOX");
  assert.equal(fileSize(900), "900 B");
  assert.equal(fileSize(2048), "2 KB");
  assert.equal(fileSize(25 * 1024 * 1024), "25.0 MB");
  assert.equal(fileSize(30 * 1024 ** 3), "30.0 GB");
  const now = new Date(2026, 11, 29, 20, 0);
  assert.equal(mailDate(new Date(2026, 11, 29, 9, 5), now), "09:05");
  assert.equal(mailDate(new Date(2026, 0, 2), now), "1月2日");
  assert.equal(mailDate(new Date(2025, 0, 2), now), "2025年1月2日");
});

test("an automatic reply covers its last day", () => {
  assert.equal(inputDay(dayStart("2027-02-28")!), "2027-02-28");
  assert.equal(inputDay(dayEnd("2027-02-28")!), "2027-03-01");
  assert.equal(inputDay(new Date(dayEnd("2027-02-28")!.getTime() - 1)), "2027-02-28");
  assert.equal(dayStart(""), undefined);
  assert.equal(dayEnd("nonsense"), undefined);
});

test("the pages of the shop", () => {
  assert.deepEqual(matchRoute("/plans"), { name: "plans" });
  assert.deepEqual(matchRoute(`/plans/${ID}`), { name: "plan", id: ID });
  assert.deepEqual(matchRoute(`/mailboxes/${ID}/renew`), { name: "renew", id: ID });
  assert.deepEqual(matchRoute("/purchases"), { name: "purchases" });
  assert.deepEqual(matchRoute(`/purchases/${ID}`), { name: "purchase", id: ID, returned: false });
  assert.deepEqual(matchRoute(`/purchases/${ID}/return`), { name: "purchase", id: ID, returned: true });
  for (const p of ["/plans/x", "/purchases/x", `/purchases/${ID}/other`, `/mailboxes/x/renew`]) assert.deepEqual(matchRoute(p), { name: "not-found" }, p);
  for (const p of ["/plans", `/plans/${ID}`, `/mailboxes/${ID}/renew`, "/purchases", `/purchases/${ID}`, `/purchases/${ID}/return`]) assert.equal(returnPathOf(p), p);
});
