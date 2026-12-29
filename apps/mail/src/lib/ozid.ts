import { ozidUrl, type OzidPage } from "@kongken/account/navigation";
import { returnPathOf } from "./routes.ts";
import { APP_ID, ozidOrigin } from "./rpc";

/** OzID's own account pages. */
export const ozidHome = () => ozidOrigin;

/** Goes to OzID to sign in ("login") or confirm the password ("security") and back to this page. */
export function goToOzid(page: OzidPage, pathname = window.location.pathname) {
  window.location.assign(ozidUrl(ozidOrigin, page, { appId: APP_ID, returnPath: returnPathOf(pathname) }));
}
