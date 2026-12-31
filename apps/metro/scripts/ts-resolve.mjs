const source = new URL("../src/", import.meta.url);

export async function resolve(specifier, context, next) {
  // The app's own `@/` alias (tsconfig.app.json, vite.config.ts), which plain Node does not know.
  const target = specifier.startsWith("@/") ? new URL(specifier.slice(2), source).href : specifier;
  try {
    return await next(target, context);
  } catch (error) {
    if (error?.code === "ERR_MODULE_NOT_FOUND" && /^(\.{1,2}\/|file:)/.test(target) && !/\.[a-z]+$/i.test(target)) {
      return next(`${target}.ts`, context);
    }
    throw error;
  }
}
