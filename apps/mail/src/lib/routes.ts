// The pages of OzMail. Pure, so node:test can cover it.

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

export type Route =
  | { name: "home" }
  | { name: "mailbox"; id: string }
  | { name: "renew"; id: string }
  | { name: "mail"; id: string; thread: string }
  | { name: "domains" }
  | { name: "domain"; id: string }
  | { name: "plans" }
  | { name: "plan"; id: string }
  | { name: "purchases" }
  /** `returned`: the checkout page sent the browser back here after a payment. */
  | { name: "purchase"; id: string; returned: boolean }
  | { name: "not-found" };

export function matchRoute(pathname: string): Route {
  const path = pathname.length > 1 ? pathname.replace(/\/+$/, "") : pathname;
  if (path === "/") return { name: "home" };
  const m = /^\/mailboxes\/([^/]+)(\/mail(?:\/([A-Za-z0-9_-]{1,128}))?)?$/.exec(path);
  if (m && UUID.test(m[1]!)) return m[2] ? { name: "mail", id: m[1]!, thread: m[3] ?? "" } : { name: "mailbox", id: m[1]! };
  const renew = /^\/mailboxes\/([^/]+)\/renew$/.exec(path)?.[1];
  if (renew && UUID.test(renew)) return { name: "renew", id: renew };
  if (path === "/plans") return { name: "plans" };
  const plan = /^\/plans\/([^/]+)$/.exec(path)?.[1];
  if (plan && UUID.test(plan)) return { name: "plan", id: plan };
  if (path === "/purchases") return { name: "purchases" };
  const purchase = /^\/purchases\/([^/]+)(\/return)?$/.exec(path);
  if (purchase && UUID.test(purchase[1]!)) return { name: "purchase", id: purchase[1]!, returned: purchase[2] !== undefined };
  if (path === "/domains") return { name: "domains" };
  const domain = /^\/domains\/([^/]+)$/.exec(path)?.[1];
  if (domain && UUID.test(domain)) return { name: "domain", id: domain };
  return { name: "not-found" };
}

export const mailboxPath = (id: string) => `/mailboxes/${id}`;
/** The reader; a conversation is named by its ID. What is searched for is never in the address. */
export const mailPath = (id: string, thread = "") => `/mailboxes/${id}/mail${thread ? `/${thread}` : ""}`;

export const DOMAINS_PATH = "/domains";
export const domainPath = (id: string) => `/domains/${id}`;

export const PLANS_PATH = "/plans";
export const planPath = (id: string) => `/plans/${id}`;
export const renewPath = (id: string) => `/mailboxes/${id}/renew`;
export const PURCHASES_PATH = "/purchases";
/** The page of a purchase; the BFF gives the same addresses to the checkout page (internal/bff/mail). */
export const purchasePath = (id: string, returned = false) => `/purchases/${id}${returned ? "/return" : ""}`;

/** The path OzID is asked to return to: a page of OzMail, or "/" for anything else. */
export function returnPathOf(pathname: string): string {
  const route = matchRoute(pathname);
  if (route.name === "mail") return mailPath(route.id, route.thread);
  if (route.name === "domains") return DOMAINS_PATH;
  if (route.name === "domain") return domainPath(route.id);
  if (route.name === "renew") return renewPath(route.id);
  if (route.name === "plans") return PLANS_PATH;
  if (route.name === "plan") return planPath(route.id);
  if (route.name === "purchases") return PURCHASES_PATH;
  if (route.name === "purchase") return purchasePath(route.id, route.returned);
  return route.name === "mailbox" ? mailboxPath(route.id) : "/";
}
