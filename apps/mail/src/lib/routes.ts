// The pages of OzMail. Pure, so node:test can cover it.

/** What a registry entry for OzMail allows beside "/" (the BFF's navigation.apps.mail.paths). */
export const RETURN_PATHS_DOC = '["/mailboxes/*", "/domains", "/domains/*"]';

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

export type Route = { name: "home" } | { name: "mailbox"; id: string } | { name: "mail"; id: string; thread: string } | { name: "domains" } | { name: "domain"; id: string } | { name: "not-found" };

export function matchRoute(pathname: string): Route {
  const path = pathname.length > 1 ? pathname.replace(/\/+$/, "") : pathname;
  if (path === "/") return { name: "home" };
  const m = /^\/mailboxes\/([^/]+)(\/mail(?:\/([A-Za-z0-9_-]{1,128}))?)?$/.exec(path);
  if (m && UUID.test(m[1]!)) return m[2] ? { name: "mail", id: m[1]!, thread: m[3] ?? "" } : { name: "mailbox", id: m[1]! };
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

/** The path OzID is asked to return to: a page of OzMail, or "/" for anything else. */
export function returnPathOf(pathname: string): string {
  const route = matchRoute(pathname);
  if (route.name === "mail") return mailPath(route.id, route.thread);
  if (route.name === "domains") return DOMAINS_PATH;
  if (route.name === "domain") return domainPath(route.id);
  return route.name === "mailbox" ? mailboxPath(route.id) : "/";
}
