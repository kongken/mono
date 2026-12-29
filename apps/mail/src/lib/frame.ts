// The document an HTML mail is shown in. The markup is the sender's and is not trusted. What keeps it
// harmless is the frame: a sandbox without scripts and without this page's origin, and the policy below.
// Cleaning the markup is a second layer, not the one that counts.

/** The sandbox of the frame. It must never get allow-scripts, allow-same-origin, allow-forms or allow-top-navigation. */
export const FRAME_SANDBOX = "allow-popups allow-popups-to-escape-sandbox";

/** The policy inside the frame: inline styles and data: images; remote images only when the reader asked for them. */
export function framePolicy(remoteImages: boolean): string {
  return `default-src 'none'; img-src data:${remoteImages ? " https:" : ""}; style-src 'unsafe-inline'; form-action 'none'; base-uri 'none'`;
}

const DROPPED = "script,noscript,template,iframe,frame,frameset,object,embed,applet,link,meta,base,title,form,input,button,select,textarea,audio,video,dialog,portal,svg script";

/** Whether the mail would fetch images from somewhere, so there is something to offer to load. */
export function hasRemoteImages(html: string): boolean {
  return /\b(?:src|srcset|background)\s*=\s*["']?\s*(?:https?:)?\/\//i.test(html) || /url\(\s*["']?\s*(?:https?:)?\/\//i.test(html);
}

function clean(doc: Document) {
  // A form's content stays readable, the controls go.
  for (const form of doc.querySelectorAll("form")) form.replaceWith(...form.childNodes);
  for (const el of doc.querySelectorAll(DROPPED)) el.remove();
  for (const el of doc.querySelectorAll("*")) {
    for (const { name } of [...el.attributes]) if (/^on/i.test(name) || name === "ping" || name === "target") el.removeAttribute(name);
    for (const name of ["href", "xlink:href", "action", "formaction"]) {
      const value = el.getAttribute(name);
      if (value !== null && !/^(?:https?:|mailto:|tel:|#)/i.test(value.trim())) el.removeAttribute(name);
    }
    if (el.localName === "a" && el.hasAttribute("href")) {
      el.setAttribute("target", "_blank");
      el.setAttribute("rel", "noopener noreferrer");
    }
  }
}

/** Builds the srcdoc of the frame. The parser is inert: nothing in the mail runs or loads while it is cleaned. */
export function frameDocument(html: string, remoteImages: boolean): string {
  const doc = new DOMParser().parseFromString(html, "text/html");
  clean(doc);
  const styles = [...doc.head.querySelectorAll("style")].map((s) => s.outerHTML).join("");
  return (
    `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${framePolicy(remoteImages)}">` +
    `<meta name="referrer" content="no-referrer"><style>body{margin:12px;font:14px/1.6 system-ui,sans-serif;color:#1b2330;background:#fff;overflow-wrap:anywhere}img{max-width:100%;height:auto}table{max-width:100%}</style>` +
    `${styles}</head><body>${doc.body.innerHTML}</body></html>`
  );
}
