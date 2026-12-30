import { createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { createAccountApi } from "@kongken/account/api";
import { csrfRetry } from "@kongken/account/csrf-retry";
import { parseApiBase, parseOrigin } from "@kongken/account/navigation";
import { DomainService } from "@kongken/api-client/bff/mail/v1/domain_pb";
import { MailboxService } from "@kongken/api-client/bff/mail/v1/mailbox_pb";
import { MessageService } from "@kongken/api-client/bff/mail/v1/message_pb";
import { PurchaseService } from "@kongken/api-client/bff/mail/v1/purchase_pb";
import { AuthService } from "@kongken/api-client/bff/v1/auth_pb";

/** The stable app ID of OzMail in the BFF's navigation registry. Not a host name. */
export const APP_ID = "mail";

const api = parseApiBase(import.meta.env.VITE_API_BASE_URL as string | undefined);
const ozid = parseOrigin(import.meta.env.VITE_OZID_ORIGIN as string | undefined, "VITE_OZID_ORIGIN");

/** Set when a public build setting is missing or malformed; the app then renders only this. */
export const configError = !api.ok ? api.error : !ozid.ok ? ozid.error : null;

/** The BFF's canonical public RPC base. OzMail never talks to its own origin for the API. */
export const apiBase = api.ok ? api.value : "https://invalid.invalid";

/** OzID's origin: where sign-in and password confirmation happen. */
export const ozidOrigin = ozid.ok ? ozid.value : "https://invalid.invalid";

let csrf: string | undefined;
let owner: string | undefined;

/**
 * Names the account whose page is on the screen. The BFF refuses a call when the browser's session
 * has become another account meanwhile, so a page never shows or changes somebody else's mailbox.
 */
export const setOwner = (userId: string | undefined) => (owner = userId);

// The session Cookie belongs to the API host and is HttpOnly. CSRF is the BFF's double submit: the
// token comes in a response body and goes back in a header.
const transport = createConnectTransport({
  baseUrl: apiBase,
  fetch: (input, init) => fetch(input, { ...init, credentials: "include" }),
  interceptors: [
    csrfRetry(ensureCsrf),
    (next) => (req) => {
      if (csrf) req.header.set("X-CSRF-Token", csrf);
      if (owner && req.service.typeName.startsWith("bff.mail.")) req.header.set("X-Kongken-User", owner);
      return next(req);
    },
  ],
});

const auth = createClient(AuthService, transport);

async function ensureCsrf() {
  csrf = (await auth.issueCSRFToken({})).token;
}

/** The shared account client. OzMail only uses Me and sign-out. */
export const account = createAccountApi({ transport, appId: APP_ID, ensureCsrf });

export const mailboxes = createClient(MailboxService, transport);

/** The owner's custom domains and what lies on them. */
export const domains = createClient(DomainService, transport);

/** Reading mail. The service has no method that changes anything. */
export const messages = createClient(MessageService, transport);

/** Buying and renewing. Nothing here makes a purchase paid; the server learns that from Stripe. */
export const purchases = createClient(PurchaseService, transport);

/** A download the server refused; `reason` is its machine-readable reason, "" when there is none. */
export class DownloadError extends Error {
  readonly status: number;
  readonly reason: string;
  constructor(status: number, reason: string) {
    super("download refused");
    this.status = status;
    this.reason = reason;
  }
}

/**
 * Fetches a file of a message and hands it to the browser to save. `path` is "raw" for the .eml or
 * "attachments/<id>". It is fetched, not linked: a refusal can then be explained on the page, and a
 * connection that breaks leaves no half a file.
 */
export async function saveFile(mailboxId: string, messageId: string, path: string, filename: string): Promise<void> {
  const res = await fetch(`${apiBase}/mail/mailboxes/${mailboxId}/messages/${encodeURIComponent(messageId)}/${path}`, {
    credentials: "include",
    headers: owner ? { "X-Kongken-User": owner } : {},
  });
  if (!res.ok) {
    const body = (await res.json().catch(() => ({}))) as { reason?: string };
    throw new DownloadError(res.status, body.reason ?? "");
  }
  const url = URL.createObjectURL(await res.blob());
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 60_000);
}

/** Runs a state-changing call with a CSRF token fetched at that moment. Reads never need one. */
export async function write<T>(call: () => Promise<T>): Promise<T> {
  await ensureCsrf();
  return call();
}
