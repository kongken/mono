/** Anything that can hand out a drawing context; a canvas element in the browser, a stub in a test. */
export interface ContextSource {
  getContext(contextId: string): unknown;
}

/**
 * Whether this browser can create the WebGL 2 context a vector map needs. The check creates one throw-away
 * canvas and makes no network request. `createCanvas` is injectable so a test can say "no WebGL 2" without a
 * browser; the default needs a DOM and answers `false` where there is none.
 */
export function webgl2Available(createCanvas: () => ContextSource = defaultCanvas): boolean {
  try {
    return Boolean(createCanvas().getContext("webgl2"));
  } catch {
    return false;
  }
}

function defaultCanvas(): ContextSource {
  return document.createElement("canvas");
}
