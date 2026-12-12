/** Whether this browser can create the WebGL 2 context MapLibre GL needs. */
export function webglAvailable(): boolean {
  try {
    return Boolean(document.createElement("canvas").getContext("webgl2"));
  } catch {
    return false;
  }
}
