import { useCallback, useEffect, useState, type DependencyList } from "react";
import { createEpoch } from "@kongken/account/latest";

type View = { kind: "loading" | "ready" } | { kind: "failed"; error: unknown };

/** A list that is read page by page. `read` is repeated from the start when `deps` change; an answer to an older question is dropped. */
export function usePaged<T>(read: (pageToken: string) => Promise<{ rows: T[]; next: string }>, deps: DependencyList) {
  const [rows, setRows] = useState<T[]>([]);
  const [next, setNext] = useState("");
  const [view, setView] = useState<View>({ kind: "loading" });
  const [reads] = useState(createEpoch);
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const ask = useCallback(read, deps);
  const load = useCallback(
    async (token = "") => {
      const current = reads.begin();
      if (!token) setView({ kind: "loading" });
      try {
        const res = await ask(token);
        if (!current()) return;
        setRows((cur) => (token ? [...cur, ...res.rows] : res.rows));
        setNext(res.next);
        setView({ kind: "ready" });
      } catch (error) {
        if (current()) setView({ kind: "failed", error });
      }
    },
    [ask, reads],
  );
  useEffect(() => {
    void load();
    return () => reads.invalidate();
  }, [load, reads]);
  return { rows, view, reload: () => void load(), more: next ? () => void load(next) : undefined };
}
