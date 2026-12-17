import assert from "node:assert/strict";
import test from "node:test";
import {
  addFavorite,
  checkFields,
  coordinateName,
  FAVORITES_BACKUP_KEY,
  FAVORITES_KEY,
  filterFavorites,
  findByPoint,
  groupsOf,
  MAX_FAVORITES,
  MAX_GROUP,
  MAX_NAME,
  MAX_NOTE,
  parseFavorites,
  persistenceMessage,
  readFavorites,
  removeFavorite,
  serializeFavorites,
  updateFavorite,
  writeFavorites,
  type Favorite,
} from "./favorites.ts";

const BEIJING = { lat: 39.9042, lng: 116.4074 };

function memory(initial: Record<string, string> = {}) {
  const data = new Map(Object.entries(initial));
  return { data, getItem: (key: string) => data.get(key) ?? null, setItem: (key: string, value: string) => void data.set(key, value) };
}

function added(items: Favorite[], id: string, pin = BEIJING, name?: string) {
  const result = addFavorite(items, { pin, name, id, now: 1000 });
  assert.ok(result.ok);
  return result.items;
}

test("a point is saved with its coordinates as the name when it has none", () => {
  const items = added([], "a");
  assert.deepEqual(items, [{ id: "a", name: "39.90420, 116.40740", note: "", group: "", lat: 39.9042, lng: 116.4074, createdAt: 1000 }]);
  assert.equal(coordinateName(BEIJING), "39.90420, 116.40740");
});

test("a place from the search keeps its name and kind", () => {
  const result = addFavorite([], { pin: BEIJING, name: "  北京  ", kind: "city", id: "a", now: 5 });
  assert.ok(result.ok);
  assert.equal(result.favorite.name, "北京");
  assert.equal(result.favorite.kind, "city");
});

test("the saved point is the canonical pin: snapped, with the longitude folded", () => {
  const items = added([], "a", { lat: 90, lng: 190.1234567 });
  assert.equal(items[0].lat, 85.0511);
  assert.equal(items[0].lng, -169.876543);
});

test("saving the same point twice is refused and names the one already saved", () => {
  const items = added([], "a", BEIJING, "北京");
  const again = addFavorite(items, { pin: { lat: 39.90420001, lng: 116.40740002 }, id: "b", now: 2 });
  assert.equal(again.ok, false);
  assert.ok(!again.ok && again.reason === "duplicate" && again.existing.id === "a");
  assert.equal(findByPoint(items, BEIJING)?.name, "北京");
  assert.equal(findByPoint(items, { lat: 39.9043, lng: 116.4074 }), undefined);
});

test("the list is capped", () => {
  let items: Favorite[] = [];
  for (let i = 0; i < MAX_FAVORITES; i++) items = added(items, `id${i}`, { lat: 10 + i * 0.01, lng: 20 });
  const result = addFavorite(items, { pin: { lat: -10, lng: -10 }, id: "extra", now: 1 });
  assert.ok(!result.ok && result.reason === "full");
});

test("rename, note and group change one place and never its point", () => {
  let items = added([], "a", BEIJING, "北京");
  items = added(items, "b", { lat: 31.23, lng: 121.47 }, "上海");
  const result = updateFavorite(items, "a", { name: "  我的  北京 ", note: "  烤鸭\r\n故宫 ", group: " 想去 " });
  assert.ok(result.ok);
  assert.deepEqual(result.items[0], { id: "a", name: "我的 北京", note: "烤鸭\n故宫", group: "想去", lat: 39.9042, lng: 116.4074, createdAt: 1000 });
  assert.equal(result.items[1].name, "上海");
});

test("fields that cannot be stored say which one and why", () => {
  assert.deepEqual(checkFields({ name: "  ", note: "", group: "" }), { ok: false, field: "name", message: "名称不能为空。" });
  const long = (n: number) => "字".repeat(n);
  assert.ok(!checkFields({ name: long(MAX_NAME + 1), note: "", group: "" }).ok);
  assert.ok(checkFields({ name: long(MAX_NAME), note: "", group: "" }).ok);
  const group = checkFields({ name: "a", note: "", group: long(MAX_GROUP + 1) });
  assert.ok(!group.ok && group.field === "group");
  const note = checkFields({ name: "a", note: long(MAX_NOTE + 1), group: "" });
  assert.ok(!note.ok && note.field === "note");
  // Counted in characters, not UTF-16 units.
  assert.ok(checkFields({ name: "😀".repeat(MAX_NAME), note: "", group: "" }).ok);
  assert.equal(updateFavorite([], "x", { name: "a", note: "", group: "" }).ok, false);
  const items = added([], "a");
  const bad = updateFavorite(items, "a", { name: "", note: "", group: "" });
  assert.ok(!bad.ok && bad.reason === "invalid" && bad.field === "name");
});

test("a place is deleted by id and the others stay", () => {
  let items = added([], "a");
  items = added(items, "b", { lat: 1, lng: 2 });
  assert.deepEqual(
    removeFavorite(items, "a").map((item) => item.id),
    ["b"],
  );
  assert.equal(removeFavorite(items, "nope").length, 2);
});

test("groups are listed with counts and filter the list", () => {
  let items = added([], "a", { lat: 1, lng: 1 }, "甲");
  items = added(items, "b", { lat: 2, lng: 2 }, "乙");
  items = added(items, "c", { lat: 3, lng: 3 }, "丙");
  const set = (id: string, group: string) => {
    const result = updateFavorite(items, id, { name: items.find((item) => item.id === id)!.name, note: "", group });
    assert.ok(result.ok);
    items = result.items;
  };
  set("a", "美食");
  set("b", "美食");
  set("c", "想去");
  items = added(items, "d", { lat: 4, lng: 4 }, "丁");
  assert.deepEqual(groupsOf(items), [
    { name: "美食", count: 2 },
    { name: "想去", count: 1 },
  ]);
  assert.deepEqual(
    filterFavorites(items, { kind: "group", name: "美食" }).map((item) => item.id),
    ["a", "b"],
  );
  assert.deepEqual(
    filterFavorites(items, { kind: "none" }).map((item) => item.id),
    ["d"],
  );
  assert.equal(filterFavorites(items, { kind: "all" }).length, 4);
  assert.deepEqual(groupsOf([]), []);
});

test("saved places survive a trip through storage unchanged", () => {
  let items = added([], "a", BEIJING, "北京");
  items = added(items, "b", { lat: 31.23, lng: 121.47 }, "上海");
  const updated = updateFavorite(items, "b", { name: "上海", note: "外滩", group: "出差" });
  assert.ok(updated.ok);
  const store = memory();
  assert.equal(writeFavorites(updated.items, store), true);
  const loaded = readFavorites(store);
  assert.equal(loaded.status, "ok");
  assert.deepEqual(loaded.items, updated.items);
  assert.equal(store.data.has(FAVORITES_BACKUP_KEY), false);
});

test("nothing saved is an empty, healthy list", () => {
  assert.deepEqual(readFavorites(memory()), { items: [], status: "ok", skipped: 0 });
  assert.deepEqual(parseFavorites(null), { items: [], status: "ok", skipped: 0 });
});

test("a value that cannot be read is backed up, not forgotten, and reported", () => {
  for (const raw of ["not json", "[]", "null", '{"version":2,"items":[]}', '{"version":1}', '{"version":1,"items":{}}']) {
    const store = memory({ [FAVORITES_KEY]: raw });
    const loaded = readFavorites(store);
    assert.equal(loaded.status, "corrupt", raw);
    assert.deepEqual(loaded.items, []);
    assert.equal(store.data.get(FAVORITES_BACKUP_KEY), raw);
    assert.equal(store.data.get(FAVORITES_KEY), raw, "reading never overwrites");
  }
});

test("an earlier backup is not overwritten by a later bad value", () => {
  const store = memory({ [FAVORITES_KEY]: "second", [FAVORITES_BACKUP_KEY]: "first" });
  readFavorites(store);
  assert.equal(store.data.get(FAVORITES_BACKUP_KEY), "first");
});

test("entries that cannot be used are left out and counted, the rest are kept", () => {
  const good = { id: "a", name: "北京", note: "", group: "", lat: 39.9, lng: 116.4, createdAt: 1 };
  const entries = [
    good,
    { ...good, id: "" },
    { ...good, id: "b", lat: 86 },
    { ...good, id: "c", lng: 181 },
    { ...good, id: "d", name: "" },
    { ...good, id: "e", lat: "39" },
    { ...good, id: "f", kind: "hotel" },
    { ...good, id: "g", createdAt: Number.NaN },
    { ...good, id: "a" },
    "nope",
    null,
  ];
  const parsed = parseFavorites(JSON.stringify({ version: 1, items: entries }));
  assert.equal(parsed.status, "partial");
  assert.equal(parsed.skipped, entries.length - 1);
  assert.deepEqual(parsed.items, [good]);
  const store = memory({ [FAVORITES_KEY]: JSON.stringify({ version: 1, items: entries }) });
  assert.equal(readFavorites(store).status, "partial");
  assert.ok(store.data.has(FAVORITES_BACKUP_KEY));
});

test("storage that cannot be read is unavailable and never throws", () => {
  const broken = {
    getItem: () => {
      throw new Error("denied");
    },
    setItem: () => {
      throw new Error("denied");
    },
  };
  assert.deepEqual(readFavorites(broken), { items: [], status: "unavailable", skipped: 0 });
  assert.equal(writeFavorites(added([], "a"), broken), false);
});

test("a full storage is reported by the failed write, and the list is untouched", () => {
  const full = {
    setItem: () => {
      throw new DOMException("quota", "QuotaExceededError");
    },
  };
  assert.equal(writeFavorites(added([], "a"), full), false);
});

test("what is stored is the shape the reader expects", () => {
  const items = added([], "a", BEIJING, "北京");
  assert.deepEqual(JSON.parse(serializeFavorites(items)), { version: 1, items });
});

test("every state of storage has a message except the healthy one", () => {
  assert.equal(persistenceMessage("ok"), null);
  for (const state of ["corrupt", "partial", "unavailable", "failed"] as const) assert.ok(persistenceMessage(state, 2)?.length);
  assert.match(persistenceMessage("partial", 3) ?? "", /3 条/);
});
