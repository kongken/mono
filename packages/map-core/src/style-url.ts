/** Why a style address was refused, or the address to use. */
export type StyleUrlResult = { ok: true; url: string } | { ok: false; error: string };

/** Like {@link StyleUrlResult}, but an address that is not set at all is `url: null` instead of an error. */
export type OptionalStyleUrlResult = { ok: true; url: string | null } | { ok: false; error: string };

export interface StyleUrlOptions {
  /** The build variable the address comes from, named in every error so the refusal tells the reader what to fix. */
  name?: string;
}

const DEFAULT_NAME = "VITE_MAP_STYLE_URL";

/**
 * A vector style address from configuration: an absolute `http:` or `https:` URL without a user name or password
 * and without a query string or fragment (a static build has nowhere to keep an API key, so a key in the address
 * is refused instead of shipped). A value that cannot be used is an error, never a silent fallback. An unset or
 * blank value is an error too; use {@link parseOptionalStyleUrl} where "not configured" is a valid state.
 */
export function parseStyleUrl(raw: string | undefined | null, options: StyleUrlOptions = {}): StyleUrlResult {
  const name = options.name ?? DEFAULT_NAME;
  const text = raw?.trim() ?? "";
  if (text === "") return { ok: false, error: `${name} is required` };
  let url: URL;
  try {
    url = new URL(text);
  } catch {
    return { ok: false, error: `${name} must be an absolute http(s) URL` };
  }
  if (url.protocol !== "https:" && url.protocol !== "http:") {
    return { ok: false, error: `${name} must use http or https` };
  }
  if (url.username !== "" || url.password !== "") {
    return { ok: false, error: `${name} must not carry credentials` };
  }
  // `URL` reports an empty query or fragment ("…/s?") as "", so the text itself is checked as well.
  if (url.search !== "" || url.hash !== "" || /[?#]/.test(text)) {
    return { ok: false, error: `${name} must not carry a query string or fragment (no API keys in a static build)` };
  }
  return { ok: true, url: url.toString() };
}

/**
 * The same checks for a setting that may be left out: unset or blank means the feature is off (`url: null`) and
 * nothing else is inferred; any other value must pass {@link parseStyleUrl}.
 */
export function parseOptionalStyleUrl(raw: string | undefined | null, options: StyleUrlOptions = {}): OptionalStyleUrlResult {
  if ((raw?.trim() ?? "") === "") return { ok: true, url: null };
  return parseStyleUrl(raw, options);
}
