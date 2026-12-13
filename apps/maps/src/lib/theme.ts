export type Theme = "game" | "standard";

/** The `localStorage` key of the visitor's own theme choice. */
export const THEME_KEY = "oz-maps-theme-v1";

/** The theme of a visitor who has not chosen one. */
export const DEFAULT_THEME: Theme = "standard";

type ReadableStorage = Pick<Storage, "getItem">;
type WritableStorage = Pick<Storage, "setItem">;

/** Only a saved "game" or "standard" counts; anything else (nothing saved, an unknown value) is the default. */
export function parseTheme(raw: string | null | undefined): Theme {
  return raw === "game" || raw === "standard" ? raw : DEFAULT_THEME;
}

/** The saved theme, or the default when nothing valid is saved or the storage cannot be read at all. */
export function readTheme(storage?: ReadableStorage): Theme {
  try {
    return parseTheme((storage ?? localStorage).getItem(THEME_KEY));
  } catch {
    return DEFAULT_THEME;
  }
}

/** Remember the choice; when the storage is unavailable it just is not remembered. */
export function saveTheme(theme: Theme, storage?: WritableStorage) {
  try {
    (storage ?? localStorage).setItem(THEME_KEY, theme);
  } catch {
    // The choice just is not remembered.
  }
}
