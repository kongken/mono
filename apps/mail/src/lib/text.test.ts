import assert from "node:assert/strict";
import test from "node:test";
import { matchRoute, returnPathOf } from "./routes.ts";
import { expiryNotice, passwordProblem, reasonText } from "./text.ts";

const ID = "00000000-0000-4000-8000-000000000001";
const at = (s: string) => new Date(s);

test("pages are named by mailbox ID, never by address", () => {
  assert.deepEqual(matchRoute("/"), { name: "home" });
  assert.deepEqual(matchRoute(`/mailboxes/${ID}/`), { name: "mailbox", id: ID });
  for (const p of ["/mailboxes", "/mailboxes/me@mail.example.test", "/nope", `/mailboxes/${ID.toUpperCase()}x`]) assert.deepEqual(matchRoute(p), { name: "not-found" }, p);
  assert.equal(returnPathOf(`/mailboxes/${ID}`), `/mailboxes/${ID}`);
  assert.equal(returnPathOf("/nope"), "/");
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
