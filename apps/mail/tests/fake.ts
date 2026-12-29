/**
 * A fake BFF for the OzMail pages (UI only): the shared account fake plus an in-memory
 * `bff.mail.v1`. It is a fixture; the real rules are tested in internal/mail/integration and
 * internal/e2e (TestChainMail*).
 */
import type { Page, Route } from "@playwright/test";
import { create, toBinary } from "@bufbuild/protobuf";
import { createFakeAccounts, installFakeAccounts } from "@kongken/account/testing";
import { ErrorDetailSchema } from "@kongken/api-client/bff/mail/v1/error_pb";

export const OZID = "https://id.example.com";
export const APP_ORIGIN = "http://127.0.0.1:4182";

type Body = Record<string, any>;
type Out = { status: number; body: unknown };

const DAY = 864e5;
export const id = (n: number) => `00000000-0000-4000-8000-0000000000${String(n).padStart(2, "0")}`;
export const iso = (offsetDays: number) => new Date(Date.now() + offsetDays * DAY).toISOString();

export const fail = (status: number, code: string, reason: string): Out => ({
  status,
  body: { code, message: reason, details: [{ type: "bff.mail.v1.ErrorDetail", value: Buffer.from(toBinary(ErrorDetailSchema, create(ErrorDetailSchema, { reason }))).toString("base64") }] },
});

export type Box = { id: string; email: string; status: string; expiresAt: string; passwordSet: boolean; createdAt: string };

export const box = (n: number, local: string, more: Partial<Box> = {}): Box => ({ id: id(n), email: `${local}@mail.example.test`, status: "ACTIVE", expiresAt: iso(90), passwordSet: true, createdAt: iso(-10), ...more });

const READS = new Set(["ListMailboxes", "GetMailbox"]);

export async function setup(page: Page, opts: { signedIn?: boolean; boxes?: Box[] } = {}) {
  const accounts = createFakeAccounts({ navigation: { ozid: { origin: OZID, paths: ["/security"] }, mail: { origin: APP_ORIGIN, paths: ["/mailboxes/*", "/domains", "/domains/*"] } } });
  await installFakeAccounts(page, accounts);
  const account = accounts.addAccount({ email: "owner@example.com", password: "correct horse battery", displayName: "小林", roles: [] });
  if (opts.signedIn !== false) accounts.signIn(account);
  const state = {
    boxes: opts.boxes ?? [box(1, "lin")],
    calls: [] as { method: string; body: Body }[],
    writesWithoutCsrf: [] as string[],
    /** The password check of the session is too old. */
    reauthNeeded: false,
    /** One-shot refusals by method. */
    refuse: new Map<string, Out>(),
  };
  const out = (b: Box) => ({ ...b, status: `MAILBOX_STATUS_${b.status}` });
  const handlers: Record<string, (b: Body) => Out> = {
    ListMailboxes: () => ({ status: 200, body: { mailboxes: state.boxes.map(out) } }),
    GetMailbox: (b) => {
      const m = state.boxes.find((x) => x.id === b.mailboxId);
      return m ? { status: 200, body: { mailbox: out(m) } } : fail(404, "not_found", "not_found");
    },
    SetPassword: (b) => {
      if (state.reauthNeeded) return fail(400, "failed_precondition", "reauth_required");
      const m = state.boxes.find((x) => x.id === b.mailboxId)!;
      m.passwordSet = true;
      return { status: 200, body: { mailbox: out(m) } };
    },
  };
  await page.route("**/api/bff.mail.v1.*/*", async (route: Route) => {
    const req = route.request();
    const method = new URL(req.url()).pathname.split("/").pop()!;
    const body = (req.postDataJSON() ?? {}) as Body;
    state.calls.push({ method, body });
    const answer = (): Out => {
      const me = accounts.state.current;
      if (!me || (req.headers()["x-kongken-user"] && req.headers()["x-kongken-user"] !== me.id)) return { status: 401, body: { code: "unauthenticated", message: "sign in required" } };
      if (!READS.has(method) && !req.headers()["x-csrf-token"]) {
        state.writesWithoutCsrf.push(method);
        return { status: 403, body: { code: "permission_denied", message: "request rejected" } };
      }
      const refusal = state.refuse.get(method);
      if (refusal) {
        state.refuse.delete(method);
        return refusal;
      }
      return handlers[method]?.(body) ?? { status: 501, body: { code: "unimplemented", message: method } };
    };
    const res = answer();
    return route.fulfill({ status: res.status, contentType: "application/json", body: JSON.stringify(res.body) });
  });
  await page.route(`${OZID}/**`, (route) => route.fulfill({ status: 200, contentType: "text/html", body: "<title>OzID stand-in</title>" }));
  return { accounts, account, state, handlers, reads: READS, calls: (...m: string[]) => state.calls.filter((c) => m.includes(c.method)) };
}

export const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
