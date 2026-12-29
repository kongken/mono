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

export type Box = { id: string; email: string; status: string; expiresAt: string; passwordSet: boolean; createdAt: string; givenName: string; familyName: string; deleteAfter?: string };

/** The made-up price of a year. */
export const PRICE = 4321;
export type Buy = { id: string; kind: "NEW" | "RENEW"; state: string; email: string; years: number; reason: string; mailboxId: string; mailboxStatus: string; reservedUntil: string; createdAt: string; periodEndsAt?: string };
export const buy = (n: number, more: Partial<Buy> = {}): Buy => ({ id: id(n), kind: "NEW", state: "AWAITING_PAYMENT", email: "lin@mail.example.test", years: 1, reason: "", mailboxId: "", mailboxStatus: "UNSPECIFIED", reservedUntil: iso(1 / 24), createdAt: iso(0), ...more });
export const PLAN = id(90);
export const checkoutOf = (purchase: string) => `https://checkout.stripe.com/c/pay/cs_test_fake_${purchase.slice(-2)}`;

export const box = (n: number, local: string, more: Partial<Box> = {}): Box => ({ id: id(n), email: `${local}@mail.example.test`, status: "ACTIVE", expiresAt: iso(90), passwordSet: true, createdAt: iso(-10), givenName: "小林", familyName: "林", ...more });

const READS = new Set(["ListMailboxes", "GetMailbox", "ListLabels", "ListThreads", "GetThread", "ListAliases", "GetForwarding", "GetVacation", "GetTwoStepStatus", "ListAppTokens", "GetStorageUsage", "ListDomains", "GetDomain", "ListDomainMailboxes", "ListMailboxAliases", "ListGroups", "ListGroupMembers", "ListOffers", "GetPurchase", "ListPurchases"]);

export type Mail = { id: string; thread: string; labels: string[]; from: string; subject: string; text?: string; html?: string; files?: { id: string; filename: string; size: number }[]; truncated?: boolean };

export const mail = (n: number, more: Partial<Mail> = {}): Mail => ({ id: `m${n}`, thread: `t${n}`, labels: ["INBOX"], from: "安安", subject: `第 ${n} 封`, text: `正文 ${n}`, ...more });

export type Dom = { id: string; name: string; status: string; expiresAt: string; max: number };
export const dom = (n: number, name: string, more: Partial<Dom> = {}): Dom => ({ id: id(n), name, status: "ACTIVE", expiresAt: iso(90), max: 3, ...more });

export async function setup(page: Page, opts: { signedIn?: boolean; domains?: Dom[]; boxes?: Box[]; mails?: Mail[] } = {}) {
  const accounts = createFakeAccounts({ navigation: { ozid: { origin: OZID, paths: ["/security"] }, mail: { origin: APP_ORIGIN, paths: ["/mailboxes/*", "/domains", "/domains/*", "/plans", "/plans/*", "/purchases", "/purchases/*"] } } });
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
    domains: opts.domains ?? [],
    /** The DNS records of the domains are visible. */
    dnsReady: false,
    boxesOf: new Map<string, Box[]>(),
    aliasesOf: new Map<string, string[]>(),
    groups: [] as { id: string; email: string; name: string; members: { id: string; email: string }[] }[],
    seq: 60,
    settings: {
      aliases: ["hi@mail.example.test"],
      forwarding: { enabled: false, address: "", disposition: "FORWARDING_DISPOSITION_KEEP", addresses: [] as { email: string; verified: boolean }[] },
      vacation: { enabled: false, subject: "", body: "" } as Body,
      twoStep: { enrolled: false, enforced: true },
      apps: [{ clientId: "cal", name: "日历同步", scopes: ["a", "b"] }],
      storage: { usedBytes: "3221225472", mailBytes: "1073741824", totalBytes: "32212254720", asOf: "2026-12-26" },
    },
    /** Nothing is sold unless a test opens the shop. */
    shop: { enabled: false, paymentsAvailable: true, price: PRICE, full: false, renewable: true, list: [] as Buy[] },
    /** What the next checkout page's address is, when it is not Stripe's. */
    checkoutUrl: undefined as string | undefined,
    /** Paths of the downloads asked for. */
    downloads: [] as string[],
    /** What the next download answers instead of the file. */
    refuseDownload: undefined as { status: number; reason: string } | undefined,
  };
  const inYears = (from: string, years: number) => {
    const at = new Date(from);
    at.setUTCFullYear(at.getUTCFullYear() + years);
    return at.toISOString();
  };
  const offer = (from: string, more: Body = {}) => ({
    planId: PLAN, name: "单个邮箱", domain: "mail.example.test", priceMinor: String(state.shop.price), currency: "USD", available: true,
    terms: [1, 2, 3].map((years) => ({ years, amountMinor: String(state.shop.price * years), expiresAt: inYears(from, years) })), ...more,
  });
  const purchaseOut = (p: Buy) => ({ ...p, kind: `PURCHASE_KIND_${p.kind}`, state: `PURCHASE_STATE_${p.state}`, mailboxStatus: `MAILBOX_STATUS_${p.mailboxStatus}`, planId: PLAN, planName: "单个邮箱", amountMinor: String(PRICE * p.years), currency: "USD" });
  const onPurchase = (b: Body, f: (p: Buy) => Body): Out => {
    const p = state.shop.list.find((x) => x.id === b.purchaseId);
    return p ? { status: 200, body: f(p) } : fail(404, "not_found", "not_found");
  };
  const out = (b: Box) => ({ ...b, status: `MAILBOX_STATUS_${b.status}` });
  const boxesOf = (d: Dom) => state.boxesOf.get(d.id) ?? [];
  const domainOut = (d: Dom) => ({
    id: d.id, name: d.name, status: `DOMAIN_STATUS_${d.status}`, expiresAt: d.expiresAt, mailboxesUsed: boxesOf(d).length, mailboxesMax: d.max,
    dnsRecords: ["PENDING_DNS", "ACTIVE"].includes(d.status) ? [{ type: "TXT", name: "@", value: "google-site-verification=abc" }, { type: "MX", name: "@", value: "smtp.google.com", priority: 1 }] : [],
  });
  const groupOut = (g: { id: string; email: string; name: string; members: unknown[] }) => ({ id: g.id, email: g.email, name: g.name, memberCount: g.members.length });
  /** Answers for one domain; a handler may return a refusal instead of a body. */
  const onDomain = (b: Body, f: (d: Dom) => Body | Out): Out => {
    const d = state.domains.find((x) => x.id === b.domainId);
    if (!d) return fail(404, "not_found", "not_found");
    const res = f(d);
    return "body" in res && "status" in res && typeof res.status === "number" ? (res as Out) : { status: 200, body: res };
  };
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
    ListDomains: () => ({ status: 200, body: { domains: state.domains.map(domainOut) } }),
    GetDomain: (b) => onDomain(b, (d) => ({ domain: domainOut(d) })),
    VerifyDomain: (b) =>
      state.dnsReady ? onDomain(b, (d) => ((d.status = "ACTIVE"), { domain: domainOut(d) })) : fail(400, "failed_precondition", "dns_not_found"),
    ListDomainMailboxes: (b) => onDomain(b, (d) => ({ mailboxes: boxesOf(d).map(out) })),
    CreateDomainMailbox: (b) =>
      onDomain(b, (d) => {
        if (boxesOf(d).some((m) => m.email === `${b.localPart}@${d.name}`)) return fail(409, "already_exists", "address_in_use");
        const m = box(++state.seq, "x", { email: `${b.localPart}@${d.name}`, status: "PROVISIONING", passwordSet: false, givenName: b.givenName, familyName: b.familyName });
        state.boxesOf.set(d.id, [...boxesOf(d), m]);
        return { mailbox: out(m) };
      }),
    DeleteDomainMailbox: (b) => onDomain(b, (d) => {
      const m = boxesOf(d).find((x) => x.id === b.mailboxId)!;
      m.status = "CANCELLED";
      return { mailbox: out(m) };
    }),
    ListMailboxAliases: (b) => ({ status: 200, body: { aliases: state.aliasesOf.get(b.mailboxId) ?? [] } }),
    CreateMailboxAlias: (b) =>
      onDomain(b, (d) => {
        const alias = `${b.localPart}@${d.name}`;
        state.aliasesOf.set(b.mailboxId, [...(state.aliasesOf.get(b.mailboxId) ?? []), alias]);
        return { alias };
      }),
    DeleteMailboxAlias: (b) => {
      state.aliasesOf.set(b.mailboxId, (state.aliasesOf.get(b.mailboxId) ?? []).filter((a) => a !== b.alias));
      return { status: 200, body: {} };
    },
    ListGroups: () => ({ status: 200, body: { groups: state.groups.map(groupOut), maxGroups: 50 } }),
    CreateGroup: (b) =>
      onDomain(b, (d) => {
        const g = { id: `g${++state.seq}`, email: `${b.localPart}@${d.name}`, name: b.name, members: [] };
        state.groups.push(g);
        return { group: groupOut(g) };
      }),
    DeleteGroup: (b) => {
      state.groups = state.groups.filter((g) => g.id !== b.groupId);
      return { status: 200, body: {} };
    },
    ListGroupMembers: (b) => ({ status: 200, body: { members: state.groups.find((g) => g.id === b.groupId)?.members ?? [] } }),
    AddGroupMember: (b) => {
      if (!String(b.email).includes("@")) return fail(400, "invalid_argument", "invalid_member");
      const member = { id: `m${++state.seq}`, email: b.email };
      state.groups.find((g) => g.id === b.groupId)!.members.push(member);
      return { status: 200, body: { member } };
    },
    RemoveGroupMember: (b) => {
      const g = state.groups.find((x) => x.id === b.groupId)!;
      g.members = g.members.filter((m) => m.id !== b.memberId);
      return { status: 200, body: {} };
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
    ListOffers: (b) => {
      if (!state.shop.enabled) return { status: 200, body: {} };
      const top = { enabled: true, paymentsAvailable: state.shop.paymentsAvailable };
      if (!b.mailboxId) return { status: 200, body: { ...top, offers: [offer(iso(0), state.shop.full ? { available: false, unavailableReason: "domain_full" } : {})] } };
      const m = state.boxes.find((x) => x.id === b.mailboxId);
      if (!m || !state.shop.renewable || !["ACTIVE", "EXPIRED"].includes(m.status)) return { status: 200, body: { ...top, offers: [] } };
      const pending = state.shop.list.some((p) => p.kind === "RENEW" && p.mailboxId === m.id && p.state === "AWAITING_PAYMENT");
      return { status: 200, body: { ...top, offers: [offer(m.status === "EXPIRED" ? iso(0) : m.expiresAt, pending ? { available: false, unavailableReason: "purchase_pending" } : {})] } };
    },
    CreatePurchase: (b) => {
      if (Number(b.expectedAmountMinor) !== state.shop.price * b.years) return fail(400, "failed_precondition", "price_changed");
      const renewal = b.kind === "PURCHASE_KIND_RENEW";
      const m = state.boxes.find((x) => x.id === b.mailboxId);
      const p = buy(++state.seq, { kind: renewal ? "RENEW" : "NEW", years: b.years, email: renewal ? m!.email : `${b.localPart}@mail.example.test`, mailboxId: renewal ? m!.id : "" });
      state.shop.list.unshift(p);
      return { status: 200, body: { purchase: purchaseOut(p), checkoutUrl: state.checkoutUrl ?? checkoutOf(p.id) } };
    },
    GetPurchase: (b) => onPurchase(b, (p) => ({ purchase: purchaseOut(p) })),
    ListPurchases: (b) => {
      const start = Number(b.pageToken || 0);
      return { status: 200, body: { purchases: state.shop.list.slice(start, start + b.pageSize).map(purchaseOut), nextPageToken: start + b.pageSize < state.shop.list.length ? String(start + b.pageSize) : "" } };
    },
    ResumeCheckout: (b) => onPurchase(b, (p) => ({ purchase: purchaseOut(p), checkoutUrl: p.state === "AWAITING_PAYMENT" ? (state.checkoutUrl ?? checkoutOf(p.id)) : "" })),
    CancelPurchase: (b) => onPurchase(b, (p) => {
      if (p.state === "AWAITING_PAYMENT") Object.assign(p, { state: "CLOSED", reason: "cancelled" });
      return { purchase: purchaseOut(p) };
    }),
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
  await page.route("https://checkout.stripe.com/**", (route) => route.fulfill({ status: 200, contentType: "text/html", body: "<title>checkout stand-in</title>" }));
  await page.route(`${OZID}/**`, (route) => route.fulfill({ status: 200, contentType: "text/html", body: "<title>OzID stand-in</title>" }));
  return { accounts, account, state, handlers, reads: READS, calls: (...m: string[]) => state.calls.filter((c) => m.includes(c.method)) };
}

export const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
