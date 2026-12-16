import { useCallback, useRef, useState } from "react";
import {
  addFavorite,
  newFavoriteId,
  readFavorites,
  removeFavorite,
  updateFavorite,
  writeFavorites,
  type AddResult,
  type Favorite,
  type FavoriteFields,
  type FavoriteKind,
  type Persistence,
  type UpdateResult,
} from "./lib/favorites.ts";
import type { Pin } from "./lib/pinHash.ts";

/** What a change did: whether it was applied and whether the browser kept it. A change that is not kept still shows. */
export type Saved = { saved: boolean };

/**
 * The saved places and what state their storage is in. The list is kept in memory and written through on every
 * change; when the browser refuses the write the list still works for this visit and `persistence` says so.
 */
export function useFavorites() {
  const [loaded] = useState(() => readFavorites());
  const [items, setItems] = useState<Favorite[]>(loaded.items);
  const [persistence, setPersistence] = useState<Persistence>(loaded.status);
  const [skipped] = useState(loaded.skipped);
  const current = useRef(items);

  const commit = useCallback((next: Favorite[]): Saved => {
    current.current = next;
    setItems(next);
    const saved = writeFavorites(next);
    // Storage that could not even be read stays "unavailable" so the wording keeps saying why.
    setPersistence((state) => (saved ? "ok" : state === "unavailable" ? state : "failed"));
    return { saved };
  }, []);

  const add = useCallback(
    (pin: Pin, name?: string, kind?: FavoriteKind): AddResult & Partial<Saved> => {
      const result = addFavorite(current.current, { pin, name, kind, id: newFavoriteId(), now: Date.now() });
      return result.ok ? { ...result, ...commit(result.items) } : result;
    },
    [commit],
  );

  const update = useCallback(
    (id: string, fields: FavoriteFields): UpdateResult & Partial<Saved> => {
      const result = updateFavorite(current.current, id, fields);
      return result.ok ? { ...result, ...commit(result.items) } : result;
    },
    [commit],
  );

  const remove = useCallback((id: string): Saved => commit(removeFavorite(current.current, id)), [commit]);

  return { items, persistence, skipped, add, update, remove };
}

export type Favorites = ReturnType<typeof useFavorites>;
