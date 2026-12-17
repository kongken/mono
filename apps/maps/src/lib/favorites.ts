import { MAX_LATITUDE } from "./mapHash.ts";
import { snapPin, type Pin } from "./pinHash.ts";

/**
 * Saved places. They live in this browser's `localStorage` only: nothing about them is sent anywhere, written to
 * the address or put in a share link. Everything here is pure (the storage is passed in), so it is tested without
 * a browser.
 */
export type FavoriteKind = "city" | "airport";

export type Favorite = {
  /** Opaque and unique; never shown. */
  id: string;
  /** The visitor's name for the place (a catalogue place starts with its own name, a plain point with its coordinates). */
  name: string;
  /** Free text, may be empty. */
  note: string;
  /** The group it is filed under; empty is "ungrouped". */
  group: string;
  lat: number;
  lng: number;
  /** Milliseconds since the epoch. */
  createdAt: number;
  /** Set when the place came from the search box, so going back zooms the way the search does. */
  kind?: FavoriteKind;
};

/** The `localStorage` key of the saved places. The `-v1` is the shape of the stored value. */
export const FAVORITES_KEY = "oz-maps-favorites-v1";
/** Where an unreadable value is copied before anything overwrites it, so a bad value is never silently lost. */
export const FAVORITES_BACKUP_KEY = "oz-maps-favorites-v1-unreadable";

export const MAX_FAVORITES = 500;
export const MAX_NAME = 60;
export const MAX_NOTE = 500;
export const MAX_GROUP = 30;

type Store = Pick<Storage, "getItem" | "setItem">;

export type FavoriteFields = { name: string; note: string; group: string };
export type FieldProblem = { field: keyof FavoriteFields; message: string };

/** Names and groups are one line: surrounding space is dropped and inner runs of space collapse. */
function oneLine(text: string): string {
  return text.replace(/\s+/g, " ").trim();
}

/** The fields as they would be stored, or what is wrong with them. */
export function checkFields(input: FavoriteFields): { ok: true; value: FavoriteFields } | ({ ok: false } & FieldProblem) {
  const name = oneLine(input.name);
  const group = oneLine(input.group);
  const note = input.note.replace(/\r\n?/g, "\n").trim();
  if (name === "") return { ok: false, field: "name", message: "名称不能为空。" };
  if ([...name].length > MAX_NAME) return { ok: false, field: "name", message: `名称最多 ${MAX_NAME} 个字。` };
  if ([...group].length > MAX_GROUP) return { ok: false, field: "group", message: `分组名最多 ${MAX_GROUP} 个字。` };
  if ([...note].length > MAX_NOTE) return { ok: false, field: "note", message: `备注最多 ${MAX_NOTE} 个字。` };
  return { ok: true, value: { name, note, group } };
}

/** "39.90420, 116.40740": the name of a point that has none. */
export function coordinateName(pin: Pin): string {
  const { lat, lng } = snapPin(pin);
  return `${lat.toFixed(5)}, ${lng.toFixed(5)}`;
}

function samePoint(a: Pin, b: Pin): boolean {
  const x = snapPin(a);
  const y = snapPin(b);
  return x.lat === y.lat && x.lng === y.lng;
}

/** The saved place at this point, if any (compared as a pin is: to the precision a link carries). */
export function findByPoint(items: readonly Favorite[], pin: Pin): Favorite | undefined {
  return items.find((item) => samePoint(item, pin));
}

export type AddResult =
  | { ok: true; items: Favorite[]; favorite: Favorite }
  | { ok: false; reason: "duplicate"; existing: Favorite }
  | { ok: false; reason: "full" }
  | ({ ok: false; reason: "invalid" } & FieldProblem);

/** Save a point. A point that is already saved is not saved twice; the name falls back to the coordinates. */
export function addFavorite(
  items: readonly Favorite[],
  input: { pin: Pin; name?: string; kind?: FavoriteKind; id: string; now: number },
): AddResult {
  const pin = snapPin(input.pin);
  const existing = findByPoint(items, pin);
  if (existing) return { ok: false, reason: "duplicate", existing };
  if (items.length >= MAX_FAVORITES) return { ok: false, reason: "full" };
  const checked = checkFields({ name: input.name?.trim() ? input.name : coordinateName(pin), note: "", group: "" });
  if (!checked.ok) return { ok: false, reason: "invalid", field: checked.field, message: checked.message };
  const favorite: Favorite = { id: input.id, ...checked.value, lat: pin.lat, lng: pin.lng, createdAt: input.now, ...(input.kind ? { kind: input.kind } : {}) };
  return { ok: true, items: [...items, favorite], favorite };
}

export type UpdateResult = { ok: true; items: Favorite[] } | { ok: false; reason: "missing" } | ({ ok: false; reason: "invalid" } & FieldProblem);

/** Change the name, note and group of one saved place; the point never changes. */
export function updateFavorite(items: readonly Favorite[], id: string, fields: FavoriteFields): UpdateResult {
  if (!items.some((item) => item.id === id)) return { ok: false, reason: "missing" };
  const checked = checkFields(fields);
  if (!checked.ok) return { ok: false, reason: "invalid", field: checked.field, message: checked.message };
  return { ok: true, items: items.map((item) => (item.id === id ? { ...item, ...checked.value } : item)) };
}

export function removeFavorite(items: readonly Favorite[], id: string): Favorite[] {
  return items.filter((item) => item.id !== id);
}

/** What the list filter can select: everything, only the ungrouped, or one named group. */
export type GroupFilter = { kind: "all" } | { kind: "none" } | { kind: "group"; name: string };

export function filterFavorites(items: readonly Favorite[], filter: GroupFilter): Favorite[] {
  switch (filter.kind) {
    case "all":
      return [...items];
    case "none":
      return items.filter((item) => item.group === "");
    case "group":
      return items.filter((item) => item.group === filter.name);
  }
}

/** The named groups in use, in name order, with how many places each holds. Ungrouped places are not a group. */
export function groupsOf(items: readonly Favorite[]): { name: string; count: number }[] {
  const counts = new Map<string, number>();
  for (const item of items) if (item.group !== "") counts.set(item.group, (counts.get(item.group) ?? 0) + 1);
  return [...counts]
    .map(([name, count]) => ({ name, count }))
    .sort((a, b) => a.name.localeCompare(b.name, "zh-CN"));
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** One stored entry, or null when it cannot be used. Nothing is repaired: a bad entry is left out, not guessed at. */
function readEntry(value: unknown): Favorite | null {
  if (!isRecord(value)) return null;
  const { id, name, note, group, lat, lng, createdAt, kind } = value;
  if (typeof id !== "string" || id === "" || id.length > 80) return null;
  if (typeof name !== "string" || typeof note !== "string" || typeof group !== "string") return null;
  if (typeof lat !== "number" || typeof lng !== "number" || !Number.isFinite(lat) || !Number.isFinite(lng)) return null;
  if (Math.abs(lat) > MAX_LATITUDE || lng < -180 || lng > 180) return null;
  if (typeof createdAt !== "number" || !Number.isFinite(createdAt)) return null;
  if (kind !== undefined && kind !== "city" && kind !== "airport") return null;
  const checked = checkFields({ name, note, group });
  if (!checked.ok) return null;
  return { id, ...checked.value, lat, lng, createdAt, ...(kind ? { kind } : {}) };
}

export type ParsedFavorites = {
  items: Favorite[];
  /** `ok`: all read. `partial`: some entries were unusable and left out. `corrupt`: the whole value was unusable. */
  status: "ok" | "partial" | "corrupt";
  skipped: number;
};

/** Read a stored value. `null` (nothing saved yet) is an empty, healthy list. */
export function parseFavorites(raw: string | null): ParsedFavorites {
  if (raw === null) return { items: [], status: "ok", skipped: 0 };
  let data: unknown;
  try {
    data = JSON.parse(raw);
  } catch {
    return { items: [], status: "corrupt", skipped: 0 };
  }
  if (!isRecord(data) || data.version !== 1 || !Array.isArray(data.items)) return { items: [], status: "corrupt", skipped: 0 };
  const items: Favorite[] = [];
  const seen = new Set<string>();
  let skipped = 0;
  for (const entry of data.items) {
    const favorite = readEntry(entry);
    if (!favorite || seen.has(favorite.id) || items.length >= MAX_FAVORITES) {
      skipped++;
      continue;
    }
    seen.add(favorite.id);
    items.push(favorite);
  }
  return { items, status: skipped > 0 ? "partial" : "ok", skipped };
}

export function serializeFavorites(items: readonly Favorite[]): string {
  return JSON.stringify({ version: 1, items });
}

export type LoadedFavorites = Omit<ParsedFavorites, "status"> & { status: ParsedFavorites["status"] | "unavailable" };

/**
 * The saved places. Storage that cannot be read at all is `unavailable`. A value that cannot be used (all or part)
 * is copied to a backup key first, once, so the next save does not destroy what the visitor might still recover.
 */
export function readFavorites(storage?: Store): LoadedFavorites {
  let store: Store;
  let raw: string | null;
  try {
    store = storage ?? localStorage;
    raw = store.getItem(FAVORITES_KEY);
  } catch {
    return { items: [], status: "unavailable", skipped: 0 };
  }
  const parsed = parseFavorites(raw);
  if (parsed.status !== "ok" && raw !== null) {
    try {
      if (store.getItem(FAVORITES_BACKUP_KEY) === null) store.setItem(FAVORITES_BACKUP_KEY, raw);
    } catch {
      // No backup could be made; the visitor is still told the value was unreadable.
    }
  }
  return parsed;
}

/** Save the list. False when the browser refuses (storage disabled or full). */
export function writeFavorites(items: readonly Favorite[], storage?: Pick<Storage, "setItem">): boolean {
  try {
    (storage ?? localStorage).setItem(FAVORITES_KEY, serializeFavorites(items));
    return true;
  } catch {
    return false;
  }
}

export type Persistence = LoadedFavorites["status"] | "failed";

/** What to tell the visitor about the state of storage, or null when all is well. */
export function persistenceMessage(state: Persistence, skipped = 0): string | null {
  switch (state) {
    case "ok":
      return null;
    case "corrupt":
      return "浏览器里已保存的收藏无法读取，已另存一份备份并从空列表开始。";
    case "partial":
      return `有 ${skipped} 条已保存的收藏无法读取，已忽略，原始数据已另存备份。`;
    case "unavailable":
      return "此浏览器的存储不可用：收藏只在本次打开期间有效，刷新后会丢失。";
    case "failed":
      return "收藏没有保存成功（存储已满或被禁用）：当前改动只在本次打开期间有效，刷新后会丢失。";
  }
}

/** A fresh id: the platform's UUID where it exists (it is missing outside secure contexts), otherwise time and random. */
export function newFavoriteId(): string {
  try {
    if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") return crypto.randomUUID();
  } catch {
    // Fall through.
  }
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}
