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

export type Box = { id: string; email: string; status: string; expiresAt: string; passwordSet: boolean; createdAt: string; givenName: string; familyName: string };

export const box = (n: number, local: string, more: Partial<Box> = {}): Box => ({ id: id(n), email: `${local}@mail.example.test`, status: "ACTIVE", expiresAt: iso(90), passwordSet: true, createdAt: iso(-10), givenName: "小林", familyName: "林", ...more });

const READS = new Set(["ListMailboxes", "GetMailbox", "ListLabels", "ListThreads", "GetThread", "ListAliases", "GetForwarding", "GetVacation", "GetTwoStepStatus", "ListAppTokens", "GetStorageUsage"]);

export type Mail = { id: string; thread: string; labels: string[]; from: string; subject: string; text?: string; html?: string; files?: { id: string; filename: string; size: number }[]; truncated?: boolean };

export const mail = (n: number, more: Partial<Mail> = {}): Mail => ({ id: `m${n}`, thread: `t${n}`, labels: ["INBOX"], from: "安安", subject: `第 ${n} 封`, text: `正文 ${n}`, ...more });

export async function setup(page: Page, opts: { signedIn?: boolean; boxes?: Box[]; mails?: Mail[] } = {}) {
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
    mails: opts.mails ?? [],
    settings: {
      aliases: ["hi@mail.example.test"],
      forwarding: { enabled: false, address: "", disposition: "FORWARDING_DISPOSITION_KEEP", addresses: [] as { email: string; verified: boolean }[] },
      vacation: { enabled: false, subject: "", body: "" } as Body,
      twoStep: { enrolled: false, enforced: true },
      apps: [{ clientId: "cal", name: "日历同步", scopes: ["a", "b"] }],
      storage: { usedBytes: "3221225472", mailBytes: "1073741824", totalBytes: "32212254720", asOf: "2026-12-26" },
    },
    /** Paths of the downloads asked for. */
    downloads: [] as string[],
    /** What the next download answers instead of the file. */
    refuseDownload: undefined as { status: number; reason: string } | undefined,
  };
  const out = (b: Box) => ({ ...b, status: `MAILBOX_STATUS_${b.status}` });
  const handlers: Record<string, (b: Body) => Out> = {
    ListMailboxes: () => ({ status: 200, body: { mailboxes: state.boxes.map(out) } }),
    GetMailbox: (b) => {
      const m = state.boxes.find((x) => x.id === b.mailboxId);
      return m ? { status: 200, body: { mailbox: out(m) } } : fail(404, "not_found", "not_found");
    },
    ListLabels: () => ({
      status: 200,
      body: { labels: [...["INBOX", "SENT", "TRASH"].map((l) => ({ id: l, name: l, system: true })), { id: "Label_1", name: "旅行" }] },
    }),
    ListThreads: (b) => {
      const threads = new Map<string, Mail[]>();
      for (const m of state.mails) threads.set(m.thread, [...(threads.get(m.thread) ?? []), m]);
      const rows = [...threads.entries()].filter(([, ms]) => ms.some((m) => (!b.labelId || m.labels.includes(b.labelId)) && (!b.query || `${m.subject}${m.text}`.includes(b.query))));
      const start = Number(b.pageToken || 0);
      return {
        status: 200,
        body: {
          threads: rows.slice(start, start + 20).map(([t, ms]) => ({
            id: t, subject: ms[0]!.subject, senders: [...new Set(ms.map((m) => m.from))], snippet: ms.at(-1)!.text ?? "", date: iso(-1), unread: ms.some((m) => m.labels.includes("UNREAD")), messageCount: ms.length,
          })),
          nextPageToken: start + 20 < rows.length ? String(start + 20) : "",
        },
      };
    },
    GetThread: (b) => {
      const ms = state.mails.filter((m) => m.thread === b.threadId);
      if (ms.length === 0) return fail(404, "not_found", "not_found");
      return {
        status: 200,
        body: {
          id: b.threadId, subject: ms[0]!.subject,
          messages: ms.map((m) => ({
            id: m.id, from: { name: m.from, email: "sender@example.com" }, to: [{ email: "lin@mail.example.test" }], date: iso(-1), subject: m.subject, unread: m.labels.includes("UNREAD"),
            textBody: m.text ?? "", htmlBody: m.html ?? "", bodyTruncated: m.truncated ?? false, attachments: (m.files ?? []).map((f) => ({ ...f, contentType: "application/pdf", size: String(f.size) })),
          })),
        },
      };
    },
    ListAliases: () => ({ status: 200, body: { aliases: state.settings.aliases } }),
    GetForwarding: () => ({ status: 200, body: { forwarding: state.settings.forwarding } }),
    UpdateForwarding: (b) => {
      const f = state.settings.forwarding;
      if (b.enabled && state.reauthNeeded) return fail(400, "failed_precondition", "reauth_required");
      if (!b.enabled) f.enabled = false;
      else {
        if (!/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(b.address ?? "")) return fail(400, "invalid_argument", "invalid_forwarding_address");
        const known = f.addresses.find((a) => a.email === b.address);
        if (!known) f.addresses.push({ email: b.address, verified: false });
        else if (known.verified) Object.assign(f, { enabled: true, address: b.address, disposition: b.disposition });
      }
      return { status: 200, body: { forwarding: f } };
    },
    GetVacation: () => ({ status: 200, body: { vacation: state.settings.vacation } }),
    UpdateVacation: (b) => {
      if (b.vacation?.enabled && !b.vacation.subject && !b.vacation.body) return fail(400, "invalid_argument", "empty_vacation");
      state.settings.vacation = b.vacation ?? {};
      return { status: 200, body: { vacation: state.settings.vacation } };
    },
    GetTwoStepStatus: () => ({ status: 200, body: state.settings.twoStep }),
    SignOut: () => (state.reauthNeeded ? fail(400, "failed_precondition", "reauth_required") : { status: 200, body: {} }),
    ListAppTokens: () => ({ status: 200, body: { tokens: state.settings.apps } }),
    RevokeAppToken: (b) => {
      state.settings.apps = state.settings.apps.filter((a) => a.clientId !== b.clientId);
      return { status: 200, body: {} };
    },
    GetStorageUsage: () => ({ status: 200, body: state.settings.storage }),
    UpdateName: (b) => {
      const m = state.boxes.find((x) => x.id === b.mailboxId)!;
      Object.assign(m, { givenName: b.givenName, familyName: b.familyName });
      return { status: 200, body: { mailbox: out(m) } };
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
  await page.route("**/api/mail/mailboxes/**", (route) => {
    state.downloads.push(`${route.request().method()} ${new URL(route.request().url()).pathname}`);
    const refusal = state.refuseDownload;
    state.refuseDownload = undefined;
    if (refusal) return route.fulfill({ status: refusal.status, contentType: "application/json", body: JSON.stringify({ reason: refusal.reason }) });
    return route.fulfill({ status: 200, contentType: "application/octet-stream", body: "file content" });
  });
  await page.route(`${OZID}/**`, (route) => route.fulfill({ status: 200, contentType: "text/html", body: "<title>OzID stand-in</title>" }));
  return { accounts, account, state, handlers, reads: READS, calls: (...m: string[]) => state.calls.filter((c) => m.includes(c.method)) };
}

export const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
