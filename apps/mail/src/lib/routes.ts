// The pages of OzMail. Pure, so node:test can cover it.

/** What a registry entry for OzMail allows beside "/" (the BFF's navigation.apps.mail.paths). */
export const RETURN_PATHS_DOC = '["/mailboxes/*"]';

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

export type Route = { name: "home" } | { name: "mailbox"; id: string } | { name: "not-found" };

export function matchRoute(pathname: string): Route {
  const path = pathname.length > 1 ? pathname.replace(/\/+$/, "") : pathname;
  if (path === "/") return { name: "home" };
  const id = /^\/mailboxes\/([^/]+)$/.exec(path)?.[1];
  if (id && UUID.test(id)) return { name: "mailbox", id };
  return { name: "not-found" };
}

export const mailboxPath = (id: string) => `/mailboxes/${id}`;

/** The path OzID is asked to return to: a page of OzMail, or "/" for anything else. */
export function returnPathOf(pathname: string): string {
  const route = matchRoute(pathname);
  return route.name === "mailbox" ? mailboxPath(route.id) : "/";
}
