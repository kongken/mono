/**
 * A fake BFF for the OzMail administration screens (UI only): an in-memory
 * `bff.mail.v1.MailAdminService` with the rules a screen can see: perimeter and Origin, the
 * mail-admin role, CSRF on writes, revisions, the account limit, the 30-day retention. It is a
 * fixture; the real rules are tested in internal/mail/integration and internal/e2e (TestChainMail*).
 */
import type { Page, Route } from "@playwright/test";
import { create, toBinary } from "@bufbuild/protobuf";
import { ErrorDetailSchema } from "@kongken/api-client/bff/mail/v1/error_pb";
import type { FakeAccounts } from "@kongken/account/testing";
import { CONSOLE_ORIGIN } from "./fake";

type Body = Record<string, any>;
type Out = { status: number; body: unknown };

const DAY = 864e5;
export const mid = (n: number) => `00000000-0000-4000-8000-0000000000${String(n).padStart(2, "0")}`;
const iso = (offsetDays: number) => new Date(Date.now() + offsetDays * DAY).toISOString();

const fail = (status: number, code: string, reason: string, message = reason): Out => ({
  status,
  body: { code, message, details: [{ type: "bff.mail.v1.ErrorDetail", value: Buffer.from(toBinary(ErrorDetailSchema, create(ErrorDetailSchema, { reason }))).toString("base64") }] },
});

type Plan = { id: string; kind: string; name: string; domain: string; priceMinor: number; currency: string; maxMailboxes: number; active: boolean; revision: number; purchasable?: boolean; renewable?: boolean };
type Box = { id: string; email: string; status: string; userId: string; planId: string; expiresAt: string; suspendedAt?: string; deleteAfter?: string; autoDelete: boolean; lastErrorCode: string; pending: boolean; revision: number; orderStatus: string; orderRevision: number; createdAt: string; domainId?: string };
type Dom = Omit<Box, "email"> & { name: string };
type Change = { field: string; before: string; after: string };
type Log = { id: string; actorId: string; actorKind: string; action: string; target: string; result: string; createdAt: string; changes?: Change[] };
type Host = { domain: string; enabled: boolean; adminSubject: string; maxAccounts: number; revision: number };

const READS = new Set(["ListAdminDomains", "GetAdminDomain", "ListPlans", "ListAdminMailboxes", "GetAdminMailbox", "ListDomainUsage", "ListHostedDomains", "ListAuditLogs"]);

export function createFakeMail(accounts: FakeAccounts) {
  let seq = 60;
  const box = (n: number, local: string, status: string, more: Partial<Box> = {}): Box => ({
    id: mid(n), email: `${local}@mail.example.test`, status, userId: mid(80), planId: mid(1), expiresAt: iso(60), autoDelete: false, lastErrorCode: "", pending: false,
    revision: 1, orderStatus: "ACTIVE", orderRevision: 1, createdAt: iso(-n), ...more,
  });
  const state = {
    plans: [
      { id: mid(1), kind: "PLAN_KIND_MAILBOX", name: "个人邮箱", domain: "mail.example.test", priceMinor: 990, currency: "CNY", maxMailboxes: 1, active: true, revision: 1 },
      { id: mid(2), kind: "PLAN_KIND_CUSTOM_DOMAIN", name: "自有域名", domain: "mail.example.test", priceMinor: 9900, currency: "CNY", maxMailboxes: 5, active: true, revision: 1 },
    ] as Plan[],
    boxes: [
      box(11, "ada", "ACTIVE"),
      box(12, "ben", "FAILED", { lastErrorCode: "address_taken" }),
      box(13, "cid", "EXPIRED", { expiresAt: iso(-40), suspendedAt: iso(-40), deleteAfter: iso(-10), orderStatus: "EXPIRED" }),
      box(14, "dot", "EXPIRED", { expiresAt: iso(-3), suspendedAt: iso(-3), deleteAfter: iso(27), orderStatus: "EXPIRED" }),
      box(15, "eve", "SUSPENDED", { suspendedAt: iso(-1), deleteAfter: iso(29) }),
      // Active itself, but its domain is suspended: no time of its own.
      box(16, "fay", "SUSPENDED", { email: "fay@one.example.test", planId: mid(2), domainId: mid(31) }),
    ] as Box[],
    domains: [
      { ...box(31, "x", "ACTIVE", { planId: mid(2) }), name: "one.example.test" },
      { ...box(32, "x", "PENDING_DNS", { planId: mid(2) }), name: "two.example.test" },
      { ...box(33, "x", "CANCELLED", { planId: mid(2), orderStatus: "CANCELLED", suspendedAt: iso(-40), deleteAfter: iso(-10) }), name: "old.example.test" },
      { ...box(34, "x", "FAILED", { planId: mid(2), lastErrorCode: "domain_taken" }), name: "taken.example.test" },
    ] as Dom[],
    hosts: [
      { domain: "mail.example.test", enabled: true, adminSubject: "workspace-admin@mail.example.test", maxAccounts: 6, revision: 2 },
      { domain: "other.example.test", enabled: true, adminSubject: "workspace-admin@mail.example.test", maxAccounts: 3, revision: 2 },
    ] as Host[],
    /** The verified domains of the fake Workspace and its one administrator. */
    workspace: { domains: ["mail.example.test", "other.example.test", "new.example.test"], admin: "workspace-admin@mail.example.test" },
    logs: [] as Log[],
    receipts: new Map<string, string>(),
    calls: [] as { method: string; body: Body }[],
    absent: false,
    perimeterClosed: false,
    unavailable: 0,
    writesWithoutCsrf: [] as string[],
    /** The next write is applied and its answer is lost. */
    loseNextResponse: false,
  };
  const log = (action: string, target: string, result = "ok", actorKind = "admin", changes?: Change[]) =>
    state.logs.unshift({ id: mid(++seq), actorId: actorKind === "admin" ? accounts.state.current!.id : "", actorKind, action, target, result, createdAt: new Date().toISOString(), changes });
  const out = (b: Box) => {
    const p = state.plans.find((x) => x.id === b.planId)!;
    return {
      id: b.id, email: b.email, status: `MAILBOX_STATUS_${b.status}`, userId: b.userId, suspendedAt: b.suspendedAt, deleteAfter: b.deleteAfter, autoDelete: b.autoDelete,
      deletable: ["SUSPENDED", "EXPIRED", "CANCELLED"].includes(b.status) && !!b.deleteAfter && new Date(b.deleteAfter).getTime() <= Date.now(),
      lastErrorCode: b.lastErrorCode, domainId: b.domainId, pending: b.pending, revision: String(b.revision), createdAt: b.createdAt,
      order: { id: `${b.id.slice(0, -2)}9${b.id.slice(-1)}`, userId: b.userId, planId: p.id, planName: p.name, kind: p.kind, status: `ORDER_STATUS_${b.orderStatus}`, priceMinor: String(p.priceMinor), currency: p.currency, startsAt: b.createdAt, expiresAt: b.expiresAt, revision: String(b.orderRevision) },
    };
  };
  const domainOut = (d: Dom) => {
    const { email: _e, status: _s, ...rest } = out({ ...d, email: "" });
    return { ...rest, name: d.name, status: `DOMAIN_STATUS_${d.status}`, hostDomain: "mail.example.test", verifiedAt: ["PROVISIONING", "PENDING_DNS", "FAILED"].includes(d.status) ? undefined : d.createdAt, mailboxesUsed: 2, mailboxesMax: 5 };
  };
  const planOut = (p: Plan) => ({ ...p, priceMinor: String(p.priceMinor), revision: String(p.revision) });
  const used = () => state.boxes.filter((b) => b.status !== "DELETED" && !b.domainId).length;
  const main = (h: Host) => h.domain === "mail.example.test";
  const hostOut = (h: Host) => ({
    domain: h.domain, status: `HOSTED_DOMAIN_STATUS_${h.enabled ? "ENABLED" : "DISABLED"}`, adminSubject: h.adminSubject, maxAccounts: h.maxAccounts, revision: String(h.revision),
    used: main(h) ? used() : 0, reserved: main(h) ? 1 : 0, customDomains: main(h) ? state.domains.filter((d) => d.status !== "DELETED").length : 0,
    activePlans: state.plans.filter((p) => p.active && p.domain === h.domain).length, activeOrders: main(h) ? state.boxes.filter((b) => b.orderStatus === "ACTIVE").length : 0,
  });
  /** What Google says about a domain and an administrator. */
  const refusedByGoogle = (domain: string, admin: string): Out | undefined => {
    if (admin !== state.workspace.admin) return fail(400, "failed_precondition", "admin_subject_not_found");
    return state.workspace.domains.includes(domain) ? undefined : fail(400, "failed_precondition", "domain_not_in_workspace");
  };
  const short = (address: string) => address && `${address[0]}***@${address.split("@")[1]}`;
  const changed = (before: Partial<Host>, after: Partial<Host>): Change[] =>
    [
      { field: "status", before: before.enabled === undefined ? "unmanaged" : before.enabled ? "enabled" : "disabled", after: after.enabled === undefined ? "unmanaged" : after.enabled ? "enabled" : "disabled" },
      { field: "admin_subject", before: short(before.adminSubject ?? ""), after: short(after.adminSubject ?? "") },
      { field: "max_accounts", before: String(before.maxAccounts ?? 0), after: String(after.maxAccounts ?? 0) },
    ].filter((c) => c.before !== c.after);

  function reads(method: string, b: Body): Out {
    switch (method) {
      case "ListPlans":
        return { status: 200, body: { plans: state.plans.map(planOut), domains: state.hosts.filter((h) => h.enabled).map((h) => h.domain) } };
      case "ListDomainUsage":
        return { status: 200, body: { domains: state.hosts.map(hostOut).map(({ domain, used, reserved, maxAccounts }) => ({ domain, used, reserved, maxAccounts })) } };
      case "ListHostedDomains":
        return { status: 200, body: { domains: state.hosts.map(hostOut) } };
      case "GetAdminDomain": {
        const d = state.domains.find((x) => x.id === b.domainId);
        return d ? { status: 200, body: { domain: domainOut(d) } } : fail(404, "not_found", "not_found");
      }
      case "ListAdminDomains": {
        const want = String(b.status ?? "").replace("DOMAIN_STATUS_", "");
        let rows = state.domains.filter((d) => (want ? d.status === want : d.status !== "DELETED"));
        if (b.query) rows = rows.filter((d) => d.name.startsWith(b.query));
        if (b.awaitingDeletion) rows = rows.filter((d) => domainOut(d).deletable && !d.autoDelete);
        return { status: 200, body: { domains: rows.map(domainOut), nextPageToken: "" } };
      }
      case "GetAdminMailbox": {
        const m = state.boxes.find((x) => x.id === b.mailboxId);
        return m ? { status: 200, body: { mailbox: out(m) } } : fail(404, "not_found", "not_found");
      }
      case "ListAdminMailboxes": {
        const want = String(b.status ?? "").replace("MAILBOX_STATUS_", "");
        let rows = state.boxes.filter((m) => (want ? m.status === want : m.status !== "DELETED"));
        if (b.query) rows = rows.filter((m) => m.email.startsWith(b.query) || m.userId === b.query);
        if (b.domain) rows = rows.filter((m) => m.email.endsWith(`@${b.domain}`));
        if (b.awaitingDeletion) rows = rows.filter((m) => out(m).deletable && !m.autoDelete);
        const start = Number(b.pageToken || 0);
        return { status: 200, body: { mailboxes: rows.slice(start, start + 50).map(out), nextPageToken: start + 50 < rows.length ? String(start + 50) : "" } };
      }
      default: {
        const rows = state.logs.filter((l) => (!b.target || l.target === b.target) && (!b.action || l.action === b.action));
        return { status: 200, body: { logs: rows, nextPageToken: "" } };
      }
    }
  }

  function hostWrites(method: string, b: Body): Out {
    // As the BFF does before it asks the mail service.
    if (Date.now() - accounts.state.authenticatedAt > 15 * 60_000) return fail(400, "failed_precondition", "reauth_required", "enter your password again to continue");
    const target = `hosted_domain:${b.domain}`;
    if (method === "CreateHostedDomain") {
      const seen = state.receipts.get(b.mutationId);
      if (seen) return { status: 200, body: { domain: hostOut(state.hosts.find((h) => h.domain === seen)!) } };
      if (state.hosts.some((h) => h.domain === b.domain)) return fail(409, "already_exists", "hosted_domain_exists");
      const refused = refusedByGoogle(b.domain, b.adminSubject);
      if (refused) return refused;
      const h: Host = { domain: b.domain, enabled: true, adminSubject: b.adminSubject, maxAccounts: b.maxAccounts, revision: 2 };
      state.hosts.push(h);
      state.receipts.set(b.mutationId, h.domain);
      log("hosted_domain.create", target, "ok", "admin", changed({}, h));
      return { status: 200, body: { domain: hostOut(h) } };
    }
    const h = state.hosts.find((x) => x.domain === b.domain);
    if (!h) return fail(404, "not_found", "not_found");
    if (String(h.revision) !== String(b.expectedRevision)) return fail(400, "failed_precondition", "revision_conflict");
    if (method === "RemoveHostedDomain") {
      const d = hostOut(h);
      if (d.used + d.customDomains + d.activePlans + d.activeOrders > 0) return fail(400, "failed_precondition", "hosted_domain_in_use");
      state.hosts = state.hosts.filter((x) => x !== h);
      log("hosted_domain.remove", target, "ok", "admin", changed(h, {}));
      return { status: 200, body: {} };
    }
    const next = { ...h, enabled: !!b.enabled, adminSubject: b.adminSubject, maxAccounts: b.maxAccounts };
    const refused = next.adminSubject !== h.adminSubject || (next.enabled && !h.enabled) ? refusedByGoogle(h.domain, next.adminSubject) : undefined;
    if (refused) return refused;
    log("hosted_domain.update", target, "ok", "admin", changed(h, next));
    Object.assign(h, next, { revision: h.revision + 1 });
    return { status: 200, body: { domain: hostOut(h) } };
  }

  function writes(method: string, b: Body): Out {
    if (method.endsWith("HostedDomain")) return hostWrites(method, b);
    if (method === "CreatePlan") {
      const p: Plan = { id: mid(++seq), kind: b.kind, name: b.name, domain: b.domain, priceMinor: Number(b.priceMinor ?? 0), currency: b.currency, maxMailboxes: b.maxMailboxes ?? 1, active: true, revision: 1 };
      state.plans.push(p);
      return { status: 200, body: { plan: planOut(p) } };
    }
    if (method === "UpdatePlan") {
      const p = state.plans.find((x) => x.id === b.planId)!;
      if (String(p.revision) !== String(b.expectedRevision)) return fail(400, "failed_precondition", "revision_conflict");
      if ((b.purchasable || b.renewable) && (p.kind !== "PLAN_KIND_MAILBOX" || b.currency !== "USD" || !Number(b.priceMinor))) return fail(400, "invalid_argument", "plan_not_sellable");
      Object.assign(p, { purchasable: !!b.purchasable, renewable: !!b.renewable, name: b.name, priceMinor: Number(b.priceMinor ?? 0), currency: b.currency, maxMailboxes: b.maxMailboxes, active: b.active ?? false, revision: p.revision + 1 });
      return { status: 200, body: { plan: planOut(p) } };
    }
    if (method === "GrantMailbox") {
      const seen = state.receipts.get(b.mutationId);
      if (seen) return { status: 200, body: { mailbox: out(state.boxes.find((x) => x.id === seen)!) } };
      if (b.userId === mid(79)) return fail(404, "not_found", "user_not_found");
      const host = state.hosts.find(main)!;
      if (!host.enabled) return fail(400, "failed_precondition", "hosted_domain_disabled");
      if (used() >= host.maxAccounts) return fail(429, "resource_exhausted", "domain_full");
      const email = `${b.localPart}@mail.example.test`;
      if (state.boxes.some((m) => m.email === email && m.status !== "DELETED")) return fail(409, "already_exists", "address_in_use");
      const m = box(++seq, b.localPart, "PROVISIONING", { userId: b.userId, planId: b.planId, expiresAt: b.expiresAt, pending: true, createdAt: new Date().toISOString() });
      state.boxes.unshift(m);
      state.receipts.set(b.mutationId, m.id);
      log("mailbox.grant", `mailbox:${m.id}`);
      return { status: 200, body: { mailbox: out(m) } };
    }
    if (method === "GrantDomain") {
      if (state.domains.some((d) => d.name === b.name && d.status !== "DELETED")) return fail(409, "already_exists", "domain_in_use");
      const d: Dom = { ...box(++seq, "x", "PROVISIONING", { userId: b.userId, planId: b.planId, expiresAt: b.expiresAt, pending: true }), name: b.name };
      state.domains.unshift(d);
      return { status: 200, body: { domain: domainOut(d) } };
    }
    if (b.domainId) {
      const d = state.domains.find((x) => x.id === b.domainId)!;
      if (String(d.revision) !== String(b.expectedRevision)) return fail(400, "failed_precondition", "revision_conflict");
      const next = { SuspendDomain: "SUSPENDED", ResumeDomain: "ACTIVE", CancelDomain: "CANCELLED", ConfirmDeleteDomain: "CANCELLED", RetryDomain: "PROVISIONING" }[method]!;
      Object.assign(d, { status: next, revision: d.revision + 1, lastErrorCode: "", pending: method === "ConfirmDeleteDomain" || method === "RetryDomain", autoDelete: method === "ConfirmDeleteDomain" });
      if (next === "CANCELLED") Object.assign(d, { orderStatus: "CANCELLED", suspendedAt: d.suspendedAt ?? iso(0), deleteAfter: d.deleteAfter ?? iso(30) });
      return { status: 200, body: { domain: domainOut(d) } };
    }
    if (method === "ExtendOrder") {
      const m = state.boxes.find((x) => out(x).order.id === b.orderId)!;
      if (String(m.orderRevision) !== String(b.expectedRevision)) return fail(400, "failed_precondition", "revision_conflict");
      if (new Date(b.expiresAt).getTime() <= Math.max(Date.now(), new Date(m.expiresAt).getTime())) return fail(400, "invalid_argument", "invalid_expiry");
      m.expiresAt = b.expiresAt;
      m.orderRevision += 1;
      m.orderStatus = "ACTIVE";
      if (m.status === "EXPIRED") Object.assign(m, { status: "ACTIVE", suspendedAt: undefined, deleteAfter: undefined, revision: m.revision + 1 });
      return { status: 200, body: { order: out(m).order } };
    }
    const m = state.boxes.find((x) => x.id === b.mailboxId);
    if (!m) return fail(404, "not_found", "not_found");
    if (String(m.revision) !== String(b.expectedRevision)) return fail(400, "failed_precondition", "revision_conflict");
    const stop = { suspendedAt: m.suspendedAt ?? iso(0), deleteAfter: m.deleteAfter ?? iso(30) };
    if (method === "SuspendMailbox") Object.assign(m, { status: "SUSPENDED", ...stop });
    if (method === "ResumeMailbox") Object.assign(m, { status: "ACTIVE", suspendedAt: undefined, deleteAfter: undefined });
    if (method === "CancelMailbox") Object.assign(m, { status: "CANCELLED", orderStatus: "CANCELLED", ...stop });
    if (method === "RetryProvision") Object.assign(m, { status: "PROVISIONING", lastErrorCode: "", pending: true });
    if (method === "ConfirmDeleteMailbox") {
      if (!out(m).deletable) return fail(400, "failed_precondition", "retention_not_over");
      Object.assign(m, { status: "CANCELLED", orderStatus: "CANCELLED", autoDelete: true, pending: true });
    }
    m.revision += 1;
    log({ SuspendMailbox: "mailbox.suspend", ResumeMailbox: "mailbox.resume", CancelMailbox: "mailbox.cancel", RetryProvision: "mailbox.retry", ConfirmDeleteMailbox: "mailbox.confirm_delete" }[method]!, `mailbox:${m.id}`);
    return { status: 200, body: { mailbox: out(m) } };
  }

  function decide(method: string, body: Body, headers: Record<string, string>): Out {
    const refused = { status: 403, body: { code: "permission_denied", message: "request rejected" } };
    if (state.perimeterClosed || headers["origin"] !== CONSOLE_ORIGIN) return refused;
    const me = accounts.state.current;
    if (!me) return { status: 401, body: { code: "unauthenticated", message: "sign in required" } };
    if (!me.roles.includes("mail-admin")) return { status: 403, body: { code: "permission_denied", message: "required role missing" } };
    if (state.unavailable > 0) {
      state.unavailable -= 1;
      return { status: 503, body: { code: "unavailable", message: "service unavailable" } };
    }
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
    install: (page: Page) => page.route("**/api/bff.mail.v1.MailAdminService/*", answer),
    calls: (...methods: string[]) => state.calls.filter((c) => methods.includes(c.method)),
    /** The worker finishes what waits for Workspace. */
    settle() {
      for (const m of state.boxes) {
        if (m.status === "PROVISIONING") Object.assign(m, { status: "ACTIVE", revision: m.revision + 1 });
        if (m.autoDelete && m.pending) Object.assign(m, { status: "DELETED", revision: m.revision + 1 });
        m.pending = false;
      }
      for (const d of state.domains) {
        if (d.status === "PROVISIONING") Object.assign(d, { status: "PENDING_DNS", revision: d.revision + 1 });
        if (d.autoDelete && d.pending) Object.assign(d, { status: "DELETED", revision: d.revision + 1 });
        d.pending = false;
      }
    },
  };
}
